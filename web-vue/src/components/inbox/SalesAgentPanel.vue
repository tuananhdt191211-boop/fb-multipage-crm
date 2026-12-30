<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { Bot, ChevronDown, Loader2, RefreshCw, ShieldCheck } from 'lucide-vue-next'
import { api } from '../../lib/api'
import { useAuthStore } from '../../stores/auth.stores'
import type { AdminProductLite, Site } from '../../types/store'

type Setting = { page_id: string; site_id: number; enabled: boolean; auto_draft: boolean; revision: number }
type Fact = { id: number; name: string; price: number; price_max: number; available: boolean; has_variants: boolean; variants: { id: number; title: string; price: number; available: boolean }[]; url?: string }
type Draft = { id: number; trigger_message_id: number; preferred_product_id: number; product_id: number; variant_id: number; reply: string; intent: string; lead_suggestion: string; handoff_reason?: string; status: string; attempt: number; revision: number; error_code?: string }
type Status = { available: boolean; send_available: boolean; auto_available: boolean; legacy_auto_active?: boolean; setting: Setting; draft: Draft | null; fact: Fact | null; latest_message_id?: number; can_generate: boolean; can_send: boolean; verified: boolean; stale?: boolean; daily_limit: number; audit?: { id: number; action: string; created_at: string }[] }
type SentMessage = { id: number; conversation_id: number; fb_message_id: string; sender_type: 'page' | 'customer'; sender_name: string; content: string; sent_at: string }

const props = defineProps<{ conversationId: number; pageId: string; lastMessageId: number }>()
const emit = defineEmits<{ (e: 'sent', message: SentMessage): void }>()
const auth = useAuthStore()
const open = ref(false)
const configOpen = ref(false)
const loading = ref(false)
const busy = ref(false)
const error = ref('')
const state = ref<Status | null>(null)
const sites = ref<Site[]>([])
const products = ref<AdminProductLite[]>([])
const chosenSite = ref(0)
const enable = ref(false)
const autoDraft = ref(false)
const preferred = ref(0)
const reply = ref('')
const baseline = ref('')
const confirmed = ref(false)
const editorKey = ref('')
const editorConflict = ref(false)
let stopped = false
let requestVersion = 0
let productsVersion = 0
let timer: ReturnType<typeof setInterval> | undefined
let polling = false
let autoWaitUntil = 0

const path = computed(() => '/inbox/conversations/' + props.conversationId + '/sales')
const draft = computed(() => state.value?.draft || null)
const fact = computed(() => state.value?.fact || null)
const dirty = computed(() => reply.value !== baseline.value)
const writable = computed(() => !auth.viewing && !!state.value?.available)
const sameTrigger = computed(() => !!draft.value && draft.value.trigger_message_id === state.value?.latest_message_id)
const currentDraft = computed(() => sameTrigger.value && !state.value?.stale)
const canRegenerate = computed(() => !!draft.value && sameTrigger.value && ['ready','handoff','failed','stale','discarded'].includes(draft.value.status) && draft.value.attempt < 2)
const canGenerate = computed(() => writable.value && !!state.value?.can_generate && (!sameTrigger.value || canRegenerate.value))
const canDiscard = computed(() => writable.value && !!draft.value && ['queued','generating','ready','handoff','failed','stale'].includes(draft.value.status))
const canSend = computed(() => writable.value && !!state.value?.can_send && !editorConflict.value && confirmed.value && !!reply.value.trim() && (!fact.value || !!fact.value.url))
const statuses: Record<string, string> = { queued: 'Chờ xử lý', generating: 'Đang tạo nội dung', ready: 'Chờ duyệt', handoff: 'Cần nhân viên tiếp quản', failed: 'Thất bại', stale: 'Bản nháp đã hết hiệu lực', discarded: 'Đã bỏ bản nháp', sending: 'Đang gửi', sent: 'Đã gửi', rejected: 'Meta từ chối gửi', uncertain: 'Cần đối soát kết quả gửi' }
const intents: Record<string, string> = { price: 'Hỏi giá', availability: 'Hỏi tồn kho', product: 'Hỏi sản phẩm', buy: 'Muốn mua', shipping: 'Hỏi vận chuyển', complaint: 'Khiếu nại', other: 'Khác' }
const leads: Record<string, string> = { new: 'Khách mới', hesitant: 'Khách đang phân vân', follow_up: 'Cần theo dõi' }
const handoffs: Record<string, string> = { uncertain: 'Chưa đủ dữ liệu để tư vấn.', policy: 'Cần xác minh chính sách của shop.', complaint: 'Cần nhân viên xử lý khiếu nại.', sensitive: 'Tin nhắn có dấu hiệu thông tin nhạy cảm; không gửi tới AI.', opt_out: 'Khách yêu cầu ngừng liên hệ.', external_link: 'Tin nhắn có liên kết bên ngoài; cần nhân viên kiểm tra.' }
const actionNames: Record<string, string> = { queued: 'Xếp hàng tạo nháp', generation_started: 'Bắt đầu tạo nội dung', generation_ready: 'Tạo bản nháp thành công', generation_handoff: 'Chuyển nhân viên', generation_stale: 'Bản nháp hết hiệu lực', generation_failed: 'Tạo bản nháp thất bại', regenerated: 'Tạo lại bản nháp', discarded: 'Đã bỏ bản nháp', approved: 'Đã duyệt gửi', sent: 'Đã gửi', send_rejected: 'Meta từ chối gửi', send_uncertain: 'Cần đối soát kết quả gửi', send_stale: 'Dừng trước khi gửi' }
const errors: Record<string, string> = {
  sales_disabled: 'Sales Agent chưa được bật trên máy chủ hoặc Fanpage.',
  sales_send_disabled: 'Chế độ gửi của Sales Agent chưa được bật.',
  sales_page_unavailable: 'Fanpage không còn kết nối.',
  sales_site_unavailable: 'Website phải được xuất bản và có đường dẫn HTTPS khi gửi link.',
  sales_setting_changed: 'Cài đặt Sales Agent đã thay đổi.',
  sales_product_changed: 'Thông tin sản phẩm đã thay đổi. Hãy tạo lại bản nháp.',
  sales_stale: 'Tin nhắn đã thay đổi. Hãy tải lại bản nháp.',
  sales_handoff: 'Hãy để nhân viên tiếp quản hội thoại này.',
  sales_unverified_window: 'Chưa có tin nhắn webhook xác thực còn trong khung 24 giờ.',
  sales_webhook_unconfigured: 'Máy chủ chưa cấu hình xác thực webhook.',
  sales_legacy_auto_active: 'AI Auto hoặc tin nhắn mẫu tự động cũ đang bật.',
  sales_attempt_limit: 'Đã hết lượt tạo lại cho tin nhắn này.',
  sales_daily_limit: 'Đã đạt giới hạn Sales Agent trong 24 giờ.',
  sales_lease_expired: 'Tiến trình hết thời gian xử lý.',
  sales_send_uncertain: 'Chưa xác nhận kết quả gửi. Hãy đối soát Inbox trước khi gửi thêm.',
  sales_send_rejected: 'Meta từ chối gửi. Kiểm tra hội thoại trên Meta.',
  invalid_sales_draft: 'Bản nháp không hợp lệ hoặc chứa liên kết, thông tin liên hệ.',
  invalid_input: 'Thông tin chưa hợp lệ.',
  agent_forbidden: 'Bạn không có quyền thực hiện thao tác này.',
  resource_not_found: 'Không tìm thấy dữ liệu trong workspace.',
  conflict: 'Dữ liệu đã thay đổi. Vui lòng tải lại.',
  ai_failed: 'Nhà cung cấp AI chưa phản hồi thành công.',
  ai_unconfigured: 'Chưa cấu hình nhà cung cấp AI.'
}
const suffix = computed(() => {
  const f = fact.value
  if (!f) return ''
  const v = f.variants.find(item => item.id === draft.value?.variant_id)
  const title = v ? f.name + ' - ' + v.title : f.name
  const price = v ? v.price + ' VND' : f.has_variants
    ? (f.price_max !== f.price ? f.price + ' - ' + f.price_max : String(f.price)) + ' VND (theo phân loại)'
    : f.price + ' VND'
  const available = v ? v.available : f.available
  return title + '\nGiá: ' + price + '\n' + (available ? 'Còn hàng' : 'Hết hàng') + '\nXem sản phẩm: ' + (f.url || '—')
})
function messageError(e: any) {
  error.value = errors[e?.response?.data?.code] || 'Không thể hoàn tất thao tác. Vui lòng thử lại.'
}
function syncEditor(next: Status, force: boolean) {
  const d = next.draft
  const key = d ? [d.id,d.revision,d.status].join(':') : ''
  if (key !== editorKey.value || force) {
    if (!force && dirty.value) {
      editorConflict.value = true
      confirmed.value = false
    } else {
      editorKey.value = key
      reply.value = d?.reply || ''
      baseline.value = reply.value
      editorConflict.value = false
      confirmed.value = false
    }
  }
  if (next.stale || !next.can_send) confirmed.value = false
}
async function loadProducts(siteId: number) {
  const version = ++productsVersion
  preferred.value = 0
  products.value = []
  if (!siteId) return
  try {
    const { data } = await api.get<{ products: AdminProductLite[] }>('/storefront/sites/' + siteId + '/products', { params: { lite: 1 } })
    if (!stopped && version === productsVersion) products.value = (data.products || []).filter(p => p.is_active)
  } catch (e) { if (!stopped && version === productsVersion) messageError(e) }
}
async function refresh(force = false, settings = false) {
  if (stopped) return
  const version = ++requestVersion
  const { data } = await api.get<Status>(path.value)
  if (stopped || version !== requestVersion) return
  const previousSite = state.value?.setting.site_id || 0
  state.value = data
  syncEditor(data, force)
  if (settings) {
    chosenSite.value = data.setting.site_id || 0
    enable.value = data.setting.enabled
    autoDraft.value = data.setting.auto_draft
  }
  if (previousSite !== data.setting.site_id || (settings && !products.value.length && data.setting.enabled)) {
    if (data.available && data.setting.enabled) await loadProducts(data.setting.site_id)
    else { products.value = []; preferred.value = 0 }
  }
}
async function show() {
  if (open.value) { open.value = false; return }
  open.value = true; loading.value = true; error.value = ''
  try { await refresh(false, true); if (state.value?.setting.auto_draft) autoWaitUntil = Date.now() + 30000 } catch (e) { messageError(e) } finally { loading.value = false }
  if (!timer) timer = setInterval(() => {
    if (!open.value || document.visibilityState !== 'visible' || busy.value || polling ||
      (!['queued','generating','sending'].includes(draft.value?.status || '') && !(state.value?.setting.auto_draft && !sameTrigger.value && Date.now() < autoWaitUntil))) return
    polling = true
    refresh().catch(() => {}).finally(() => { polling = false })
  }, 3000)
}
async function run(fn: () => Promise<void>) {
  if (busy.value || stopped) return
  busy.value = true; error.value = ''; ++requestVersion
  try { await fn() } catch (e) { messageError(e) } finally { busy.value = false }
}
async function showConfig() {
  configOpen.value = !configOpen.value
  if (!configOpen.value || sites.value.length || !auth.isOwner) return
  await run(async () => { sites.value = ((await api.get<{ sites: Site[] }>('/storefront/sites')).data.sites || []).filter(s => s.is_published) })
}
async function saveSetting() {
  if (!auth.isOwner || !writable.value || (enable.value && !chosenSite.value)) return
  if (dirty.value && !window.confirm('Bỏ các chỉnh sửa chưa lưu?')) return
  if (!window.confirm('Lưu cấu hình Sales Agent cho Fanpage này? Các bản nháp cũ có thể hết hiệu lực.')) return
  await run(async () => {
    await api.put('/inbox/sales/pages/' + encodeURIComponent(props.pageId), { enabled: enable.value, auto_draft: enable.value && autoDraft.value, site_id: chosenSite.value })
    await refresh(true,true)
  })
}
async function generate() {
  if (!canGenerate.value) return
  if (dirty.value && !window.confirm('Bỏ các chỉnh sửa chưa lưu?')) return
  await run(async () => {
    await api.post(path.value + '/generate', { message_id: state.value!.latest_message_id, product_id: preferred.value, regenerate: canRegenerate.value })
    await refresh(true)
  })
}
async function discard() {
  if (!canDiscard.value || !draft.value || !window.confirm('Bỏ bản nháp Sales Agent này?')) return
  await run(async () => {
    await api.post(path.value + '/discard', { id: draft.value!.id, revision: draft.value!.revision })
    await refresh(true)
  })
}
async function reload() {
  if (dirty.value && !window.confirm('Bỏ các chỉnh sửa chưa lưu?')) return
  await run(() => refresh(true,true))
}
async function send() {
  if (!canSend.value || !draft.value || !window.confirm('Gửi đúng nội dung đã duyệt cho khách hàng này qua Messenger?')) return
  const id = draft.value.id
  const revision = draft.value.revision
  const text = reply.value.trim()
  await run(async () => {
    try {
      const { data } = await api.post<{ message: SentMessage }>(path.value + '/send', { id, revision, reply: text, confirmed: true })
      if (!stopped && data.message?.conversation_id === props.conversationId) emit('sent', data.message)
    } finally {
      // Kể cả lỗi timeout, đọc lại trạng thái để không tạo request gửi lại mù.
      if (!stopped) await refresh(true).catch(() => {})
    }
  })
}
watch(reply, () => { confirmed.value = false })
watch(enable, value => { if (!value) autoDraft.value = false })
watch(() => props.lastMessageId, () => {
  confirmed.value = false
  autoWaitUntil = Date.now() + 30000
  if (open.value && !busy.value && !polling) refresh().catch(() => {})
})
onUnmounted(() => { stopped = true; ++requestVersion; ++productsVersion; if (timer) clearInterval(timer) })
</script>

<template>
  <section class="rounded-xl border border-emerald-200 bg-white text-xs" data-testid="sales-agent-panel">
    <button type="button" class="flex w-full items-center gap-2 px-3 py-2 text-left font-bold text-slate-800" :aria-expanded="open" @click="show">
      <Bot class="h-4 w-4 text-emerald-600" />
      <span>AI Sales Agent</span>
      <span v-if="state?.draft" class="ml-auto text-[11px] font-medium text-emerald-700">{{ statuses[state.draft.status] || state.draft.status }}</span>
      <ChevronDown class="h-4 w-4 shrink-0 text-slate-400" :class="open ? 'rotate-180' : ''" />
    </button>
    <div v-if="open" class="max-h-[45vh] space-y-3 overflow-y-auto border-t border-emerald-100 p-3">
      <p v-if="loading" class="flex items-center gap-2 text-slate-500"><Loader2 class="h-4 w-4 animate-spin" /> Đang tải...</p>
      <p v-if="error" role="alert" class="rounded-lg bg-rose-50 p-2 text-rose-700">{{ error }}</p>
      <template v-if="state && !loading">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="font-semibold" :class="state.setting.enabled && state.available ? 'text-emerald-700' : 'text-slate-500'">{{ state.setting.enabled && state.available ? 'Đang bật' : 'Đang tắt' }}</span>
          <div class="flex gap-2">
            <button v-if="auth.isOwner && !auth.viewing && state.available" type="button" class="font-semibold text-emerald-700" :disabled="busy" @click="showConfig">Cài đặt Sales Agent</button>
            <button type="button" class="flex items-center gap-1 font-semibold text-slate-600" :disabled="busy" @click="reload"><RefreshCw class="h-3 w-3" /> Tải lại</button>
          </div>
        </div>
        <p v-if="!state.available" class="rounded-lg bg-amber-50 p-2 text-amber-800">Sales Agent chưa được bật trên máy chủ hoặc Fanpage.</p>
        <div v-if="configOpen && auth.isOwner && !auth.viewing" class="space-y-2 rounded-lg border border-slate-200 p-3">
          <label class="block font-medium">Website sản phẩm
            <select v-model="chosenSite" :disabled="busy" class="mt-1 block w-full rounded-lg border border-slate-300 p-2">
              <option :value="0">Chọn website</option>
              <option v-for="s in sites" :key="s.id" :value="s.id" data-i18n="skip">{{ s.site_title }}</option>
            </select>
          </label>
          <label class="flex items-center gap-2"><input v-model="enable" type="checkbox" :disabled="busy" /> Bật Sales Agent cho Fanpage này</label>
          <label class="flex items-start gap-2"><input v-model="autoDraft" type="checkbox" :disabled="busy || !enable || !state.auto_available" /> Tự tạo nháp khi khách nhắn qua webhook đã xác thực</label>
          <p v-if="!state.auto_available" class="text-amber-700">Máy chủ chưa cấu hình xác thực webhook.</p>
          <p class="text-[11px] text-slate-500">AI nhận tin nhắn đã lọc và dữ liệu sản phẩm công khai. Không gửi thông tin hồ sơ khách; bộ lọc không đảm bảo phát hiện mọi dữ liệu cá nhân.</p>
          <button type="button" :disabled="busy || (enable && !chosenSite)" class="rounded-lg bg-emerald-600 px-3 py-2 font-bold text-white disabled:opacity-50" @click="saveSetting">Lưu cài đặt</button>
        </div>
        <template v-if="state.setting.enabled && state.available">
          <div v-if="state.legacy_auto_active" class="rounded-lg bg-amber-50 p-2 text-amber-800">AI Auto hoặc tin nhắn mẫu tự động cũ đang bật. Sales Agent chỉ tạo nháp, không thay đổi cài đặt cũ.</div>
          <p v-if="!state.send_available" class="rounded-lg bg-slate-50 p-2 text-slate-600">Chế độ bản nháp: chưa được phép gửi tin thật.</p>
          <div class="flex flex-wrap items-end gap-2">
            <label class="min-w-0 flex-1 font-medium">Sản phẩm tư vấn
              <select v-model="preferred" :disabled="busy" class="mt-1 block w-full rounded-lg border border-slate-300 p-2">
                <option :value="0">Tự nhận diện sản phẩm</option>
                <option v-for="p in products" :key="p.id" :value="p.id" data-i18n="skip">{{ p.name }}</option>
              </select>
            </label>
            <button type="button" :disabled="!canGenerate || busy" class="rounded-lg bg-emerald-600 px-3 py-2 font-bold text-white disabled:opacity-50" @click="generate">{{ canRegenerate ? 'Tạo lại bản nháp' : 'Tạo nháp tư vấn' }}</button>
          </div>
          <p v-if="!state.can_generate && !draft" class="text-slate-500">Cần tin nhắn văn bản mới nhất của khách trong khung 24 giờ.</p>
        </template>
        <div v-if="draft" class="space-y-2 rounded-lg bg-slate-50 p-3">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="font-bold text-slate-800">{{ statuses[draft.status] || draft.status }}</span>
            <button v-if="canDiscard" type="button" :disabled="busy" class="font-semibold text-rose-700" @click="discard">Bỏ bản nháp</button>
          </div>
          <p v-if="!currentDraft && ['queued','generating','ready','handoff'].includes(draft.status)" class="text-amber-700">Tin nhắn hoặc cài đặt đã thay đổi. Không thể gửi bản nháp cũ.</p>
          <p v-if="editorConflict" class="text-amber-700">Bản nháp đã thay đổi ở máy chủ. Hãy tải lại trước khi tiếp tục.</p>
          <p v-if="draft.error_code" class="text-rose-700">{{ errors[draft.error_code] || draft.error_code }}</p>
          <p v-if="['queued','generating'].includes(draft.status)" class="flex items-center gap-1.5 text-slate-600"><Loader2 class="h-4 w-4 animate-spin" /> Agent đang xử lý. Bạn có thể quay lại sau.</p>
          <div v-if="draft.intent" class="flex flex-wrap gap-2">
            <span class="rounded-full bg-white px-2 py-1 text-slate-700">{{ intents[draft.intent] || draft.intent }}</span>
            <span v-if="draft.lead_suggestion" class="rounded-full bg-white px-2 py-1 text-slate-700">{{ leads[draft.lead_suggestion] || draft.lead_suggestion }}</span>
          </div>
          <p v-if="draft.handoff_reason" class="rounded-lg bg-amber-100 p-2 text-amber-900">{{ handoffs[draft.handoff_reason] || 'Hãy để nhân viên tiếp quản hội thoại này.' }}</p>
          <label v-if="draft.reply || draft.status === 'ready'" class="block font-medium">Nội dung tư vấn đề xuất
            <textarea v-model="reply" data-i18n="skip" :disabled="busy || !currentDraft || draft.status !== 'ready' || auth.viewing" maxlength="700" rows="3" class="mt-1 w-full rounded-lg border border-slate-300 bg-white p-2 font-normal" />
          </label>
          <div v-if="fact" class="rounded-lg border border-slate-200 bg-white p-2">
            <p class="mb-1 font-semibold">Thông tin sản phẩm đính kèm khi gửi</p>
            <p data-i18n="skip" class="whitespace-pre-wrap break-all text-slate-700">{{ suffix }}</p>
            <p v-if="!fact.url" class="mt-1 text-amber-700">Website phải được xuất bản và có đường dẫn HTTPS khi gửi link.</p>
          </div>
          <p v-if="draft.lead_suggestion" class="text-[11px] text-slate-500">Gợi ý trạng thái khách, không tự sửa CRM hoặc tạo đơn hàng.</p>
          <div v-if="draft.status === 'ready' && currentDraft && !auth.viewing" class="space-y-2">
            <p v-if="!state.verified" class="text-amber-700">Chưa có tin nhắn webhook xác thực còn trong khung 24 giờ.</p>
            <label class="flex items-start gap-2 font-medium"><input v-model="confirmed" type="checkbox" class="mt-0.5" :disabled="!state.can_send || busy || editorConflict" /> Tôi đã kiểm tra nội dung và thông tin sản phẩm, đồng ý gửi.</label>
            <button type="button" :disabled="!canSend || busy" class="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 px-3 py-2 font-bold text-white disabled:opacity-50" @click="send"><ShieldCheck class="h-4 w-4" /> Duyệt và gửi Sales Agent</button>
          </div>
          <details v-if="state.audit?.length">
            <summary class="cursor-pointer font-semibold text-slate-600">Nhật ký hoạt động</summary>
            <p v-for="a in state.audit" :key="a.id" class="mt-1 text-[11px] text-slate-500">{{ new Date(a.created_at).toLocaleString() }} · {{ actionNames[a.action] || a.action }}</p>
          </details>
        </div>
        <p class="text-[11px] text-slate-500">Giới hạn {{ state.daily_limit }} bản nháp / 24 giờ mỗi workspace. AI không tự gửi, thu tiền hoặc xác nhận đơn.</p>
      </template>
    </div>
  </section>
</template>
