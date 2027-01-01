<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { api } from '../lib/api'
import { useAuthStore } from '../stores/auth.stores'
import type { Site, AdminProductLite } from '../types/store'
import type { FacebookPageItem } from '../types/page'

type Campaign = { id: number; product_name: string; product_id: number; site_id: number; status: string; revision: number; attempts: number; error_code?: string; created_at: string; creative_enabled?: boolean; approved_at?: string }
type Draft = { description: string; seo_title: string; seo_description: string; posts: string[]; faq: { question: string; answer: string }[]; video_script: string }
type Creative = { image_url?: string; video_url?: string; image_generated?: boolean; video_generated?: boolean; warning?: string; ai_image?: boolean; ai_video?: boolean; ai_warning?: string }
type MediaKind = "none" | "image" | "video"
type Detail = { campaign: Campaign; draft: Draft | null; creative?: Creative; posts: { id: number; content: string; scheduled_at: string; status: string; media_type?: string; success_count: number; failed_count: number }[]; audit: { id: number; action: string; created_at: string }[] }
type Profile = { enabled: boolean; brand_voice: string; auto_draft: boolean; auto_creative?: boolean }
type RuntimeSettings = { product_enabled: boolean; publish_enabled: boolean; sales_enabled: boolean; send_enabled: boolean; revision: number }
type RuntimeResponse = { settings: RuntimeSettings; product_ready: boolean; sales_ready: boolean; emergency_stop: boolean }
const auth = useAuthStore()
const route = useRoute()
const runtime = ref<RuntimeResponse | null>(null)
const runtimeDraft = ref<RuntimeSettings | null>(null)
const runtimeError = ref('')
const runtimeSaved = ref(false)
const runtimeLoading = ref(false)
const profile = ref<Profile>({ enabled: false, brand_voice: '', auto_draft: false })
const voice = ref('')
const autoDraft = ref(false)
const autoCreative = ref(false)
const createCreative = ref(true)
const generativeAvailable = ref(false)
const generative = ref(false)
watch(createCreative, enabled => { if (!enabled) generative.value = false })
type Metrics = { visits: number; cart_sessions: number; order_sessions: number; orders: number; paid_orders: number; order_value: number; paid_value: number }
const metrics = ref<Metrics | null>(null)
const metricsLoading = ref(false)
const metricsError = ref(false)
const conversion = computed(() => metrics.value?.visits ? (100 * metrics.value.order_sessions / metrics.value.visits).toFixed(1) + '%' : '—')
const money = (value: number) => new Intl.NumberFormat('vi-VN', { style: 'currency', currency: 'VND' }).format(value)
async function loadMetrics() {
  const id = selected.value
  if (!id || metricsLoading.value) return
  metricsLoading.value = true; metricsError.value = false; metrics.value = null
  try {
    const { data } = await api.get<{ metrics: Metrics | null }>('/agents/campaigns/' + id + '/metrics')
    if (selected.value === id) metrics.value = data.metrics
  } catch { if (selected.value === id) metricsError.value = true }
  finally { metricsLoading.value = false }
}
const aiWarnings: Record<string,string> = {
  generative_unavailable: "Dịch vụ sinh ảnh/video AI chưa sẵn sàng. Agent dùng nội dung gốc nếu có.",
  generative_partial: "Một phần nội dung AI không tạo được. Agent giữ ảnh/video gốc hoặc bản dựng nếu có; yêu cầu AI có thể vẫn phát sinh phí.",
  generative_not_retried: "Agent không tự gửi lại yêu cầu AI đã bắt đầu để tránh tính phí trùng.",
  creative_no_photos: "Cần ảnh sản phẩm hợp lệ để AI tạo nội dung."
}
const postMedia = ref<MediaKind[]>([])
const creative = computed(() => detail.value?.creative || {})
const creativeWarnings: Record<string, string> = { creative_storage_missing: "Chưa cấu hình R2/S3. Agent chỉ dùng ảnh hoặc video gốc có sẵn.", creative_no_photos: "Không đọc được ảnh sản phẩm. Hãy thêm ảnh JPG hoặc PNG rồi tạo chiến dịch mới.", creative_upload_failed: "Không lưu được ảnh hoặc video vào kho. Kiểm tra R2/S3.", creative_video_failed: "Không dựng được video. Kiểm tra FFmpeg hoặc ảnh sản phẩm." }
const mediaLabels: Record<string,string> = { none: "Chỉ văn bản", image: "Ảnh sản phẩm", video: "Video sản phẩm" }
const available = ref(false)
const publishAvailable = ref(false)
const dailyLimit = ref(3)
const sites = ref<Site[]>([])
const products = ref<AdminProductLite[]>([])
const pages = ref<FacebookPageItem[]>([])
const campaigns = ref<Campaign[]>([])
const detail = ref<Detail | null>(null)
const draft = ref<Draft | null>(null)
const snapshot = ref('')
const site = ref(Number(route.query.site) || 0)
const product = ref(Number(route.query.product) || 0)
const goal = ref('sales')
const selectedPages = ref<string[]>([])
const schedule = ref('')
const gap = ref(1440)
const applySEO = ref(false)
const reviewed = ref(false)
const busy = ref(false)
const loading = ref(true)
const error = ref('')
const selected = ref(0)
let requestKey = ''
let requestSignature = ''
let productVersion = 0
let detailVersion = 0
let timer: ReturnType<typeof setInterval> | undefined
let stopped = false
let polling = false
const canManageRuntime = computed(() => auth.isAdmin && !auth.viewing)
const runtimeDirty = computed(() => !!runtime.value && !!runtimeDraft.value && JSON.stringify(runtime.value.settings) !== JSON.stringify(runtimeDraft.value))
watch(() => runtimeDraft.value?.product_enabled, enabled => { if (!enabled && runtimeDraft.value) runtimeDraft.value.publish_enabled = false })
watch(() => runtimeDraft.value?.sales_enabled, enabled => { if (!enabled && runtimeDraft.value) runtimeDraft.value.send_enabled = false })
const write = computed(() => auth.isOwner && !auth.viewing && available.value)
const dirty = computed(() => !!draft.value && JSON.stringify(draft.value) !== snapshot.value)
const canEdit = computed(() => write.value && profile.value.enabled && detail.value?.campaign.status === 'ready')
const canApprove = computed(() => canEdit.value && auth.can('posts') && publishAvailable.value && !dirty.value && selectedPages.value.length > 0 && selectedPages.value.length <= 5 && reviewed.value && !!schedule.value)
const statuses: Record<string, string> = { queued: 'Chờ xử lý', generating: 'Đang tạo nội dung', ready: 'Chờ duyệt', failed: 'Thất bại', scheduled: 'Đã lên lịch', cancelled: 'Đã hủy', pending: 'Chờ đăng', processing: 'Đang đăng', published: 'Đã đăng', partial: 'Thành công một phần' }
const errors: Record<string, string> = {
  agent_disabled: 'AI Agent chưa được bật trên máy chủ.', agent_forbidden: 'Agent đã tắt hoặc không có quyền.',
  publishing_disabled: 'Chế độ đăng tự động chưa được bật.', resource_not_found: 'Không tìm thấy dữ liệu trong workspace.',
  generative_unavailable: 'Dịch vụ sinh ảnh/video AI chưa sẵn sàng. Agent dùng nội dung gốc nếu có.', invalid_input: 'Thông tin chưa hợp lệ.', invalid_draft: 'Bản nháp chưa hợp lệ. Hãy kiểm tra nội dung và độ dài.',
  conflict: 'Dữ liệu đã thay đổi. Vui lòng tải lại.', daily_limit: 'Đã đạt giới hạn chiến dịch trong 24 giờ.',
  stale_product: 'Sản phẩm đã thay đổi. Hãy tạo chiến dịch mới.', invalid_pages: 'Fanpage không hợp lệ hoặc đã mất kết nối.',
  invalid_schedule: 'Lịch đăng không hợp lệ.', invalid_media: 'Ảnh hoặc video được chọn không còn hợp lệ.', site_unavailable: 'Website phải được xuất bản, có HTTPS và sản phẩm còn bán.',
  ai_failed: 'Nhà cung cấp AI chưa phản hồi thành công.', ai_unconfigured: 'Chưa cấu hình nhà cung cấp AI.',
  lease_expired: 'Tiến trình hết thời gian xử lý.'
}
const actions: Record<string, string> = { auto_created: 'Tự động tạo chiến dịch', workflow_created: 'Tiếp nhận từ quy trình Agent', created: 'Tạo chiến dịch', generation_started: 'Bắt đầu tạo nội dung', generation_ready: 'Tạo bản nháp thành công', generation_failed: 'Tạo bản nháp thất bại', generation_cancelled: 'Đã dừng tạo nội dung', draft_edited: 'Lưu bản nháp', approved_scheduled: 'Duyệt và lên lịch', retry_requested: 'Yêu cầu thử lại', cancelled: 'Đã hủy' }
const statusText = (s: string) => statuses[s] || s
const dateText = (s: string) => new Date(s).toLocaleString()
function showError(e: any) { error.value = errors[e?.response?.data?.code] || 'Không thể hoàn tất thao tác. Vui lòng thử lại.' }
async function perform(fn: () => Promise<void>) {
  if (busy.value) return
  busy.value = true; error.value = ''
  try { await fn() } catch (e) { showError(e) } finally { busy.value = false }
}
async function loadProfile() {
  const { data } = await api.get('/agents/profile')
  profile.value = data.profile; voice.value = data.profile.brand_voice || ''; autoDraft.value = !!data.profile.auto_draft; autoCreative.value = !!data.profile.auto_creative
  available.value = data.available; publishAvailable.value = data.publish_available; dailyLimit.value = data.daily_limit; generativeAvailable.value = !!data.generative_available; if (!generativeAvailable.value) generative.value = false
}
async function loadRuntime() {
  if (!canManageRuntime.value) return
  runtimeLoading.value = true; runtimeError.value = ''; runtimeSaved.value = false
  try {
    const { data } = await api.get<RuntimeResponse>('/admin/agent-runtime')
    runtime.value = data; runtimeDraft.value = { ...data.settings }
  } catch { runtimeError.value = 'Không tải được cấu hình hệ thống Agent. Kiểm tra backend rồi tải lại.' }
  finally { runtimeLoading.value = false }
}
async function loadAgentData() {
  await loadProfile()
  if (available.value) {
    await list()
    sites.value = (await api.get('/storefront/sites')).data.sites || []
    await loadProducts(true)
    if (auth.can('posts')) pages.value = ((await api.get('/posts')).data.pages || []).filter((p: FacebookPageItem) => p.is_connected)
  } else {
    await list().catch(() => {})
  }
}
async function saveRuntime() {
  if (!canManageRuntime.value || busy.value || !runtime.value || !runtimeDraft.value || !runtimeDirty.value || runtime.value.emergency_stop) return
  if (dirty.value && !window.confirm('Bỏ các chỉnh sửa chưa lưu?')) return
  const next = { ...runtimeDraft.value }
  const previous = runtime.value.settings
  const enableLive = (!previous.publish_enabled && next.publish_enabled) || (!previous.send_enabled && next.send_enabled)
  if (!window.confirm(enableLive
    ? 'Cho phép đăng hoặc gửi tin thật trên toàn hệ thống? Các lịch Agent đã duyệt còn chờ có thể tiếp tục khi bật. Nội dung mới vẫn phải được duyệt.'
    : 'Áp dụng thay đổi cho toàn hệ thống? Các tác vụ đã bắt đầu có thể hoàn tất; tác vụ đang chờ có thể tiếp tục khi bật lại.')) return
  busy.value = true; runtimeError.value = ''; runtimeSaved.value = false
  try {
    const { data } = await api.put<RuntimeResponse>('/admin/agent-runtime', { ...next, confirm_live: enableLive })
    runtime.value = data; runtimeDraft.value = { ...data.settings }
    runtimeSaved.value = true
    reviewed.value = false
    await loadAgentData()
    if (selected.value) await fetchDetail(selected.value, true)
  } catch (e: any) {
    const code = e?.response?.data?.code
    runtimeError.value = code === 'conflict' ? 'Cấu hình đã thay đổi ở nơi khác. Tải lại trước khi lưu.'
      : code === 'agent_emergency_stop' ? 'Máy chủ đang khóa Agent khẩn cấp.'
      : 'Không lưu được hoặc chưa xác minh được cấu hình hệ thống Agent. Hãy tải lại.'
  } finally { busy.value = false }
}
async function list() { campaigns.value = (await api.get('/agents/campaigns')).data.campaigns || [] }
async function loadProducts(keep = false) {
  const current = ++productVersion
  const wanted = keep ? product.value : 0
  product.value = 0; products.value = []
  if (!site.value) return
  try {
    const { data } = await api.get('/storefront/sites/' + site.value + '/products', { params: { lite: 1 } })
    if (current !== productVersion || stopped) return
    products.value = data.products || []
    if (products.value.some(p => p.id === wanted)) product.value = wanted
  } catch (e) { if (current === productVersion) showError(e) }
}
watch(site, () => { void loadProducts() })
watch(dirty, () => { reviewed.value = false })
watch([selectedPages, schedule, gap, applySEO, postMedia], () => { reviewed.value = false }, { deep: true })
async function fetchDetail(id: number, replaceDraft = false) {
  const version = ++detailVersion
  const { data } = await api.get<Detail>('/agents/campaigns/' + id)
  if (selected.value !== id || stopped || version !== detailVersion) return
  const changed = detail.value?.campaign.revision !== data.campaign.revision
  // Giữ nội dung đang nhập; nếu revision đổi ở tab khác, server từ chối duyệt/lưu cũ.
  if (replaceDraft || (!dirty.value && (changed || !draft.value))) {
    reviewed.value = false
    draft.value = data.draft
    snapshot.value = JSON.stringify(data.draft)
    const prior = postMedia.value
    postMedia.value = (data.draft?.posts || []).map((_, i) => {
      const old = prior[i]
      if (old === 'none' || (old === 'image' && data.creative?.image_url) || (old === 'video' && data.creative?.video_url)) return old
      return i === 0 && data.creative?.image_url ? 'image' : i === 1 && data.creative?.video_url ? 'video' : 'none'
    })
  }
  if (dirty.value && changed && detail.value) {
    detail.value = { ...data, campaign: { ...data.campaign, revision: detail.value.campaign.revision } }
  } else detail.value = data
}
async function open(id: number) {
  if (dirty.value && !window.confirm('Bỏ các chỉnh sửa chưa lưu?')) return
  selected.value = id; metrics.value = null; metricsError.value = false; detail.value = null; draft.value = null; snapshot.value = ''; postMedia.value = []
  reviewed.value = false; selectedPages.value = []; applySEO.value = false
  await fetchDetail(id, true)
}
async function refresh() {
  if (busy.value || polling || dirty.value || stopped) return
  polling = true
  try {
    await list()
    if (selected.value && !dirty.value && !busy.value) await fetchDetail(selected.value)
  } catch { /* Không ghi đè lỗi của thao tác người dùng */ } finally { polling = false }
}
async function setProfile(enabled: boolean) {
  if (!write.value) return
  if (dirty.value && !window.confirm('Bỏ các chỉnh sửa chưa lưu?')) return
  if (!enabled && !window.confirm('Tắt Agent sẽ hủy các chiến dịch và bài chưa đăng. Bài đang gửi có thể đã được đăng. Tiếp tục?')) return
  await perform(async () => {
    const { data } = await api.put('/agents/profile', { enabled, brand_voice: voice.value, auto_draft: autoDraft.value, auto_creative: autoCreative.value })
    profile.value = data.profile; await list(); if (selected.value) await fetchDetail(selected.value, true)
  })
}
async function create() {
  if (!write.value || !profile.value.enabled || !site.value || !product.value) return
  if (dirty.value && !window.confirm('Bỏ các chỉnh sửa chưa lưu?')) return
  const signature = JSON.stringify([site.value, product.value, goal.value, createCreative.value, generative.value])
  if (signature !== requestSignature || !requestKey) {
    requestKey = globalThis.crypto?.randomUUID?.() || Date.now() + '-' + Math.random().toString(36).slice(2)
    requestSignature = signature
  }
  await perform(async () => {
    const { data } = await api.post('/agents/campaigns', { site_id: site.value, product_id: product.value, goal: goal.value, creative: createCreative.value, generative: generative.value, request_key: requestKey })
    requestKey = ''; requestSignature = ''; generative.value = false
    snapshot.value = JSON.stringify(draft.value)
    await open(data.campaign.id); await list()
  })
}
async function save() {
  if (!canEdit.value || !draft.value || !detail.value) return
  await perform(async () => {
    await api.put('/agents/campaigns/' + selected.value + '/draft', { revision: detail.value!.campaign.revision, draft: draft.value })
    reviewed.value = false; await fetchDetail(selected.value, true)
  })
}
async function approve() {
  if (!canApprove.value || !detail.value || !draft.value) return
  const at = new Date(schedule.value)
  if (!Number.isFinite(at.getTime())) { error.value = errors.invalid_schedule!; return }
  if (!window.confirm('Duyệt nội dung đã lưu và tạo lịch đăng thật trên các Fanpage được chọn?')) return
  await perform(async () => {
    await api.post('/agents/campaigns/' + selected.value + '/approve', { revision: detail.value!.campaign.revision, page_ids: selectedPages.value, start_at: at.toISOString(), gap_minutes: Number(gap.value), apply_seo: applySEO.value, media: draft.value!.posts.map((_, i) => postMedia.value[i] || "none") })
    reviewed.value = false; await fetchDetail(selected.value, true); await list()
  })
}
async function action(name: 'cancel' | 'retry') {
  if (!selected.value) return
  if (name === 'cancel' && !window.confirm('Hủy chiến dịch và các bài đang chờ đăng? Không thể thu hồi bài đã gửi.')) return
  await perform(async () => {
    await api.post('/agents/campaigns/' + selected.value + '/' + name)
    await fetchDetail(selected.value, true); await list()
  })
}
onMounted(async () => {
  const d = new Date(Date.now() + 60 * 60 * 1000)
  d.setMinutes(d.getMinutes() - d.getTimezoneOffset())
  schedule.value = d.toISOString().slice(0, 16)
  try {
    if (canManageRuntime.value) await loadRuntime()
    await loadAgentData()
    const wanted = Number(route.query.campaign)
    if (Number.isSafeInteger(wanted) && wanted > 0) await open(wanted)
  } catch (e) { showError(e) } finally { loading.value = false }
  if (!stopped) timer = setInterval(() => {
    const active = campaigns.value.some(c => c.status === 'queued' || c.status === 'generating')
    const upcoming = detail.value?.posts.some(p => p.status === 'processing' || (p.status === 'pending' && new Date(p.scheduled_at).getTime() <= Date.now() + 60000))
    if (active || upcoming) void refresh()
  }, 6000)
})
onUnmounted(() => { stopped = true; if (timer) clearInterval(timer) })
</script>

<template>
  <main class="min-h-dvh bg-slate-50 p-4 text-slate-900 md:p-8">
    <header class="mb-6 flex flex-wrap items-center justify-between gap-3">
      <div><router-link to="/" class="text-sm text-slate-500 hover:underline">← Tổng quan</router-link><h1 class="mt-2 text-2xl font-extrabold">AI Agent</h1><p class="mt-1 text-sm text-slate-500">Tạo chiến dịch sản phẩm với nội dung, ảnh, video và lịch đăng sau khi duyệt.</p></div>
      <div class="flex flex-wrap items-center gap-3">
        <router-link v-if="auth.can('posts')" to="/agents/social-video" class="rounded-xl bg-emerald-700 px-4 py-2.5 text-sm font-bold text-white">Video Autopilot</router-link>
        <router-link to="/agents/business" class="rounded-xl bg-emerald-700 px-4 py-2.5 text-sm font-bold text-white">AI Business OS</router-link>
        <router-link to="/agents/workflow" class="rounded-lg bg-emerald-600 px-3 py-2 text-xs font-bold text-white hover:bg-emerald-700">Quy trình AI Agent</router-link>
        <router-link :to="{ name: 'guide', query: { topic: 'agents' } }" class="rounded-lg border border-slate-200 bg-white px-3 py-2 text-xs font-bold text-emerald-700 hover:bg-emerald-50">Hướng dẫn sử dụng</router-link>
        <span class="rounded-full px-3 py-1 text-xs font-bold" :class="profile.enabled && available ? 'bg-emerald-100 text-emerald-700' : 'bg-slate-200 text-slate-600'">{{ profile.enabled && available ? 'Đang bật' : 'Đang tắt' }}</span>
      </div>
    </header>
    <p v-if="error" role="alert" class="mb-4 rounded-lg bg-rose-50 p-3 text-sm text-rose-700">{{ error }}</p>
    <p v-if="loading" class="text-sm text-slate-500">Đang tải...</p>
    <div v-else class="pp-motion-stagger space-y-5">
      <section v-if="canManageRuntime" class="rounded-2xl border border-emerald-200 bg-white p-5">
        <div class="flex flex-wrap items-start justify-between gap-3">
          <div>
            <h2 class="font-bold">Bật/tắt Agent toàn hệ thống</h2>
            <p class="mt-1 text-sm text-slate-500">Chỉ Admin. Cài đặt áp dụng cho mọi workspace; từng chủ shop vẫn phải bật Agent của mình.</p>
          </div>
          <button class="rounded-lg border border-slate-200 px-3 py-2 text-sm font-semibold" :disabled="runtimeLoading || busy" @click="loadRuntime">Tải lại cấu hình</button>
        </div>
        <p v-if="runtimeError" role="alert" class="mt-3 rounded-lg bg-rose-50 p-3 text-sm text-rose-700">{{ runtimeError }}</p>
        <p v-if="runtimeSaved" role="status" class="mt-3 text-sm font-semibold text-emerald-700">Đã lưu cấu hình hệ thống Agent.</p>
        <p v-if="runtimeLoading" class="mt-3 text-sm text-slate-500">Đang tải...</p>
        <template v-else-if="runtime && runtimeDraft">
          <p v-if="runtime.emergency_stop" class="mt-3 rounded-lg bg-amber-50 p-3 text-sm text-amber-800">Máy chủ đang khóa Agent khẩn cấp.</p>
          <div class="mt-4 grid gap-3 lg:grid-cols-2">
            <div class="rounded-xl border border-slate-200 p-4">
              <h3 class="mb-3 text-sm font-bold">AI Agent sản phẩm</h3>
              <label class="flex items-center justify-between gap-3 text-sm font-semibold">
                <span>Bật tạo bản nháp sản phẩm</span>
                <input v-model="runtimeDraft.product_enabled" type="checkbox" role="switch" class="h-5 w-5 accent-emerald-600" :disabled="busy || runtime.emergency_stop || (!runtime.product_ready && !runtimeDraft.product_enabled)" />
              </label>
              <p v-if="!runtime.product_ready" class="mt-2 text-xs text-amber-700">Agent sản phẩm chưa sẵn sàng trên máy chủ.</p>
              <label class="mt-4 flex items-center justify-between gap-3 border-t border-slate-100 pt-3 text-sm">
                <span>Cho phép duyệt và đăng Fanpage thật</span>
                <input v-model="runtimeDraft.publish_enabled" type="checkbox" role="switch" class="h-5 w-5 accent-emerald-600" :disabled="busy || runtime.emergency_stop || !runtimeDraft.product_enabled || !runtime.product_ready" />
              </label>
            </div>
            <div class="rounded-xl border border-slate-200 p-4">
              <h3 class="mb-3 text-sm font-bold">AI Sales Agent</h3>
              <label class="flex items-center justify-between gap-3 text-sm font-semibold">
                <span>Bật tạo bản nháp tư vấn khách hàng</span>
                <input v-model="runtimeDraft.sales_enabled" type="checkbox" role="switch" class="h-5 w-5 accent-emerald-600" :disabled="busy || runtime.emergency_stop || (!runtime.sales_ready && !runtimeDraft.sales_enabled)" />
              </label>
              <p v-if="!runtime.sales_ready" class="mt-2 text-xs text-amber-700">Sales Agent chưa sẵn sàng trên máy chủ.</p>
              <label class="mt-4 flex items-center justify-between gap-3 border-t border-slate-100 pt-3 text-sm">
                <span>Cho phép duyệt và gửi tin thật</span>
                <input v-model="runtimeDraft.send_enabled" type="checkbox" role="switch" class="h-5 w-5 accent-emerald-600" :disabled="busy || runtime.emergency_stop || !runtimeDraft.sales_enabled || !runtime.sales_ready" />
              </label>
            </div>
          </div>
          <p class="mt-3 text-xs text-slate-500">Bản nháp không tự đăng hoặc tự gửi. Khi bật lại, các tác vụ còn chờ có thể tiếp tục; tác vụ đã bắt đầu có thể hoàn tất.</p>
          <button class="mt-4 rounded-lg bg-emerald-600 px-4 py-2 text-sm font-bold text-white disabled:opacity-50" :disabled="busy || !runtimeDirty || runtime.emergency_stop" @click="saveRuntime">Lưu cấu hình hệ thống</button>
        </template>
      </section>
      <section class="rounded-2xl border border-slate-200 bg-white p-5">
        <h2 class="font-bold">Cài đặt Agent</h2>
        <p v-if="!available" class="mt-2 text-sm text-amber-700">AI Agent chưa được bật trên máy chủ.</p>
        <p v-if="available && !publishAvailable" class="mt-2 text-sm text-amber-700">Chế độ bản nháp: chưa được phép đăng Fanpage.</p>
        <label class="mt-4 block text-sm font-semibold">Giọng thương hiệu
          <textarea v-model="voice"  :disabled="!write || busy" maxlength="1000" rows="2" class="mt-1 w-full rounded-lg border border-slate-300 p-2 text-sm" placeholder="Ví dụ: thân thiện, ngắn gọn, trung thực." />
        </label>
        <label class="mt-3 flex items-start gap-2 text-sm"><input v-model="autoDraft" type="checkbox" class="mt-1" :disabled="!write || busy" /> Tự tạo bản nháp khi thêm sản phẩm đang bán hoặc bật sản phẩm trên website đã xuất bản.</label>
        <label class="mt-3 flex items-start gap-2 text-sm"><input v-model="autoCreative" type="checkbox" class="mt-1" :disabled="!write || busy" /> Tự chuẩn bị ảnh và video cho chiến dịch tự động.</label>
        <div class="mt-3 flex flex-wrap gap-2">
          <button :disabled="!write || busy" class="rounded-lg bg-emerald-600 px-4 py-2 text-sm font-bold text-white disabled:opacity-50" @click="setProfile(true)">{{ profile.enabled ? 'Lưu cài đặt' : 'Bật Agent' }}</button>
          <button v-if="profile.enabled" :disabled="!write || busy" class="rounded-lg border border-rose-300 px-4 py-2 text-sm font-bold text-rose-700 disabled:opacity-50" @click="setProfile(false)">Tắt Agent và hủy lịch</button>
        </div>
      </section>
      <section class="rounded-2xl border border-slate-200 bg-white p-5">
        <h2 class="font-bold">Tạo chiến dịch sản phẩm</h2>
        <p class="mt-1 text-xs text-slate-500">Giới hạn {{ dailyLimit }} chiến dịch / 24 giờ.</p>
        <div class="mt-4 grid gap-3 md:grid-cols-3">
          <label class="text-sm font-semibold">Website
            <select v-model="site" :disabled="busy" class="mt-1 block w-full rounded-lg border border-slate-300 p-2 font-normal"><option :value="0">Chọn website</option><option v-for="s in sites" :key="s.id" :value="s.id" data-i18n="skip">{{ s.site_title }}</option></select>
          </label>
          <label class="text-sm font-semibold">Sản phẩm
            <select v-model="product" :disabled="busy || !site" class="mt-1 block w-full rounded-lg border border-slate-300 p-2 font-normal"><option :value="0">Chọn sản phẩm</option><option v-for="p in products" :key="p.id" :value="p.id" data-i18n="skip">{{ p.name }}</option></select>
          </label>
          <label class="text-sm font-semibold">Mục tiêu
            <select v-model="goal" :disabled="busy" class="mt-1 block w-full rounded-lg border border-slate-300 p-2 font-normal"><option value="sales">Bán hàng</option><option value="awareness">Nhận diện thương hiệu</option><option value="messages">Tăng tin nhắn</option></select>
          </label>
        </div>
        <label class="mt-4 flex items-start gap-2 text-sm font-semibold"><input v-model="createCreative" type="checkbox" class="mt-1" :disabled="busy" /> Tạo ảnh quảng cáo và video ngắn từ ảnh sản phẩm.</label>
        <p v-if="createCreative" class="mt-1 text-xs text-slate-500">Agent giữ nguyên hình ảnh sản phẩm, dựng video tự động không nhạc; cần kho R2/S3 để lưu thành phẩm.</p>
        <label v-if="createCreative" class="mt-3 flex items-start gap-2 text-sm font-semibold"><input v-model="generative" type="checkbox" class="mt-1" :disabled="busy || !generativeAvailable" /> Sinh ảnh và video bằng Gemini AI (có thể tính phí).</label>
        <p v-if="createCreative && !generativeAvailable" class="mt-1 text-xs text-slate-500">Quản trị viên cần bật dịch vụ sinh nội dung AI và cấu hình khóa API.</p>
        <router-link :to="{ name: 'guide', query: { topic: 'agent-media' } }" class="mt-2 inline-flex text-xs font-semibold text-emerald-700 hover:underline">Hướng dẫn tạo video bằng AI Agent</router-link>
        <p v-if="generative" class="mt-1 text-xs text-amber-800">Cho phép gửi ảnh sản phẩm đến Gemini và phát sinh phí cho tối đa một ảnh và một cảnh video mỗi chiến dịch. Cần duyệt lại hình ảnh trước khi đăng.</p>
        <button :disabled="!write || !profile.enabled || !product || busy" class="pp-motion-action mt-4 rounded-lg bg-emerald-600 px-4 py-2 text-sm font-bold text-white disabled:opacity-50" @click="create">Tạo chiến dịch bằng AI</button>
      </section>
      <div class="grid items-start gap-5 xl:grid-cols-[280px_minmax(0,1fr)]">
        <section class="rounded-2xl border border-slate-200 bg-white p-4">
          <div class="mb-3 flex items-center justify-between gap-2"><h2 class="font-bold">Chiến dịch</h2><button :disabled="dirty || busy" class="text-xs font-semibold text-emerald-700 disabled:opacity-50" @click="refresh">Tải lại</button></div>
          <p v-if="!campaigns.length" class="text-sm text-slate-500">Chưa có chiến dịch.</p>
          <button v-for="c in campaigns" :key="c.id" :disabled="busy" class="mb-2 block w-full rounded-lg border p-3 text-left text-sm" :class="selected === c.id ? 'border-emerald-500 bg-emerald-50' : 'border-slate-200'" @click="perform(() => open(c.id))">
            <span data-i18n="skip" class="block font-bold">{{ c.product_name }}</span><span class="mt-1 block text-xs text-slate-600">{{ statusText(c.status) }} · #{{ c.id }}</span>
          </button>
        </section>
        <section v-if="detail" class="min-w-0 rounded-2xl border border-slate-200 bg-white p-5">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div><h2 data-i18n="skip" class="font-bold">{{ detail.campaign.product_name }}</h2><p class="text-xs text-slate-500">{{ statusText(detail.campaign.status) }} · #{{ detail.campaign.id }}</p></div>
            <div class="flex gap-2">
              <button v-if="write && profile.enabled && detail.campaign.status === 'failed' && detail.campaign.attempts < 2" :disabled="busy" class="rounded-lg border border-slate-300 px-3 py-2 text-xs font-bold" @click="action('retry')">Thử lại</button>
              <button v-if="auth.isOwner && !auth.viewing && ['queued','generating','ready','scheduled','failed'].includes(detail.campaign.status)" :disabled="busy" class="rounded-lg border border-rose-200 px-3 py-2 text-xs font-bold text-rose-700" @click="action('cancel')">Hủy chiến dịch</button>
            </div>
          </div>
          <p v-if="detail.campaign.error_code" class="mt-3 text-sm text-rose-600">{{ errors[detail.campaign.error_code] || detail.campaign.error_code }}</p>
          <p v-if="['queued','generating'].includes(detail.campaign.status)" class="mt-4 rounded-lg bg-slate-50 p-3 text-sm">Agent đang xử lý. Bạn có thể quay lại sau.</p>
          <div v-if="draft" class="mt-5 space-y-4">
            <h3 class="font-bold">Bản nháp cần kiểm tra</h3>
            <RouterLink v-if="write && auth.can('posts')" to="/extension" target="_blank"
              data-pp-source="group" :data-pp-text="draft.posts[0]" :data-pp-posts="JSON.stringify(draft.posts)"
              :data-pp-image="creative.image_url" :data-pp-video="creative.video_url" :data-pp-label="detail.campaign.product_name"
              class="block text-sm font-bold text-emerald-700">Đăng hội nhóm · Tiện ích Facebook ↗</RouterLink>
            <section v-if="detail.campaign.creative_enabled || creative.image_url || creative.video_url" class="rounded-xl border border-slate-200 p-4">
              <h4 class="text-sm font-bold">Ảnh và video chiến dịch</h4>
              <p v-if="creative.ai_warning" class="mt-2 rounded-lg bg-amber-50 p-2 text-xs text-amber-800">{{ aiWarnings[creative.ai_warning] || creative.ai_warning }}</p>
              <p v-if="creative.warning && !(creative.ai_image && creative.ai_video)" class="mt-2 rounded-lg bg-amber-50 p-2 text-xs text-amber-800">{{ creativeWarnings[creative.warning] || creative.warning }}</p>
              <div class="mt-3 grid gap-3 sm:grid-cols-2">
                <div v-if="creative.image_url" class="min-w-0 rounded-lg border border-slate-200 p-2">
                  <img :src="creative.image_url" alt="Ảnh sản phẩm" referrerpolicy="no-referrer" class="mx-auto max-h-80 w-full rounded-md bg-slate-100 object-contain" />
                  <p class="mt-2 text-xs font-semibold">{{ creative.ai_image ? 'Ảnh sinh bằng Gemini AI' : creative.image_generated ? 'Ảnh Agent đã tạo' : 'Ảnh gốc sản phẩm' }}</p>
                </div>
                <div v-if="creative.video_url" class="min-w-0 rounded-lg border border-slate-200 p-2">
                  <video :src="creative.video_url" controls playsinline preload="metadata" class="mx-auto max-h-80 w-full rounded-md bg-slate-900"></video>
                  <p class="mt-2 text-xs font-semibold">{{ creative.ai_video ? 'Video sinh bằng Gemini AI' : creative.video_generated ? 'Video Agent đã dựng' : 'Video gốc sản phẩm' }}</p>
                </div>
              </div>
              <p v-if="!creative.image_url && !creative.video_url" class="mt-2 text-sm text-slate-500">Chưa có ảnh hoặc video sử dụng được cho chiến dịch.</p>
            </section>
            <fieldset :disabled="!canEdit || busy" class="space-y-3">
              <label class="block text-sm font-semibold">Mô tả sản phẩm<textarea v-model="draft.description" data-i18n="skip" maxlength="4000" rows="4" class="mt-1 block w-full rounded-lg border border-slate-300 p-2 font-normal" /></label>
              <label class="block text-sm font-semibold">Tiêu đề SEO<input v-model="draft.seo_title" data-i18n="skip" maxlength="160" class="mt-1 block w-full rounded-lg border border-slate-300 p-2 font-normal" /></label>
              <label class="block text-sm font-semibold">Mô tả SEO<textarea v-model="draft.seo_description" data-i18n="skip" maxlength="320" rows="2" class="mt-1 block w-full rounded-lg border border-slate-300 p-2 font-normal" /></label>
              <label v-for="(_, i) in draft.posts" :key="i" class="block text-sm font-semibold">Bài đăng {{ i + 1 }}<textarea v-model="draft.posts[i]" data-i18n="skip" maxlength="2000" rows="4" class="mt-1 block w-full rounded-lg border border-slate-300 p-2 font-normal" /></label>
              <h4 class="text-sm font-semibold">Câu hỏi thường gặp (FAQ)</h4>
              <div v-for="(f, i) in draft.faq" :key="i" class="space-y-2 rounded-lg bg-slate-50 p-3">
                <input v-model="f.question" aria-label="Câu hỏi" maxlength="300" class="block w-full rounded-lg border border-slate-300 p-2 text-sm" />
                <textarea v-model="f.answer" aria-label="Câu trả lời" maxlength="900" rows="2" class="block w-full rounded-lg border border-slate-300 p-2 text-sm" />
              </div>
              <label class="block text-sm font-semibold">Kịch bản video<textarea v-model="draft.video_script" data-i18n="skip" maxlength="3000" rows="5" class="mt-1 block w-full rounded-lg border border-slate-300 p-2 font-normal" /></label>
            </fieldset>
            <button v-if="canEdit" :disabled="busy || !dirty" class="rounded-lg border border-emerald-700 px-4 py-2 text-sm font-bold text-emerald-700 disabled:opacity-50" @click="save">Lưu bản nháp</button>
            <div v-if="canEdit" class="space-y-3 rounded-xl border border-slate-200 p-4">
              <h3 class="font-bold">Duyệt và lên lịch</h3>
              <p class="text-xs text-slate-500">Chỉ các bài đăng, ảnh hoặc video và SEO được chọn có hiệu lực. FAQ, mô tả và kịch bản vẫn là bản nháp.</p>
              <p v-if="!publishAvailable || !auth.can('posts')" class="text-sm text-amber-700">Chế độ đăng tự động chưa được bật.</p>
              <fieldset :disabled="busy || !publishAvailable || !auth.can('posts')" class="space-y-3">
                <div v-if="draft.posts.length" class="space-y-2">
                  <h4 class="text-sm font-semibold">Định dạng từng bài đăng</h4>
                  <label v-for="(_, i) in draft.posts" :key="i" class="flex items-center justify-between gap-3 text-sm">
                    <span>Bài {{ i + 1 }}</span>
                    <select v-model="postMedia[i]" class="rounded-lg border border-slate-300 p-2">
                      <option value="none">Chỉ văn bản</option>
                      <option value="image" :disabled="!creative.image_url">Ảnh sản phẩm</option>
                      <option value="video" :disabled="!creative.video_url">Video sản phẩm</option>
                    </select>
                  </label>
                </div>
                <div class="text-sm font-semibold">Fanpage (tối đa 5)</div>
                <p v-if="!pages.length" class="text-sm text-slate-500">Chưa có Fanpage kết nối.</p>
                <label v-for="p in pages" :key="p.page_id" class="flex items-center gap-2 text-sm">
                  <input v-model="selectedPages" type="checkbox" :value="p.page_id" :disabled="selectedPages.length >= 5 && !selectedPages.includes(p.page_id)" /><span data-i18n="skip">{{ p.name }}</span>
                </label>
                <label class="block text-sm font-semibold">Thời điểm đăng đầu tiên (giờ máy bạn)<input v-model="schedule" type="datetime-local" class="mt-1 block w-full rounded-lg border border-slate-300 p-2" /></label>
                <label class="block text-sm font-semibold">Khoảng cách giữa các bài (phút)<input v-model.number="gap" type="number" min="60" max="1440" class="mt-1 block w-full rounded-lg border border-slate-300 p-2" /></label>
                <label class="flex items-center gap-2 text-sm"><input v-model="applySEO" type="checkbox" /> Cập nhật tiêu đề và mô tả SEO sản phẩm</label>
                <label class="flex items-start gap-2 text-sm"><input v-model="reviewed" class="mt-1" type="checkbox" :disabled="dirty" /> Tôi đã kiểm tra nội dung, Fanpage, thời gian và đồng ý đăng.</label>
              </fieldset>
              <button :disabled="!canApprove || busy" class="rounded-lg bg-emerald-600 px-4 py-2 text-sm font-bold text-white disabled:opacity-50" @click="approve">Xác nhận lên lịch</button>
            </div>
          </div>
          <section v-if="detail.campaign.approved_at" class="mt-5 space-y-3 rounded-xl border border-slate-200 p-4">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <h3 class="font-bold">Hiệu quả chiến dịch</h3>
              <button :disabled="metricsLoading" class="rounded-lg border border-emerald-200 px-3 py-2 text-xs font-bold text-emerald-700 disabled:opacity-50" @click="loadMetrics">{{ metricsLoading ? 'Đang tải...' : 'Xem báo cáo' }}</button>
            </div>
            <p class="text-xs text-slate-500">Ghi nhận theo phiên truy cập Facebook có UTM của chiến dịch từ lúc duyệt, tối đa theo thời gian lưu phiên (180 ngày). Không đo lượt hiển thị Facebook hoặc ROAS.</p>
            <p v-if="metricsError" class="text-sm text-rose-700">Không tải được báo cáo. Hãy thử lại.</p>
            <div v-if="metrics" class="pp-motion-stagger grid grid-cols-2 gap-3 md:grid-cols-3">
              <div class="rounded-lg bg-slate-50 p-3"><p class="text-xs text-slate-600">Phiên truy cập</p><p class="text-xl font-bold">{{ metrics.visits }}</p></div>
              <div class="rounded-lg bg-slate-50 p-3"><p class="text-xs text-slate-600">Phiên thêm giỏ</p><p class="text-xl font-bold">{{ metrics.cart_sessions }}</p></div>
              <div class="rounded-lg bg-slate-50 p-3"><p class="text-xs text-slate-600">Tỷ lệ phiên đặt hàng</p><p class="text-xl font-bold">{{ conversion }}</p></div>
              <div class="rounded-lg bg-slate-50 p-3"><p class="text-xs text-slate-600">Đơn chưa hủy</p><p class="text-xl font-bold">{{ metrics.orders }}</p></div>
              <div class="rounded-lg bg-slate-50 p-3"><p class="text-xs text-slate-600">Đơn đã thanh toán</p><p class="text-xl font-bold">{{ metrics.paid_orders }}</p></div>
              <div class="rounded-lg bg-slate-50 p-3"><p class="text-xs text-slate-600">Giá trị đơn chưa hủy</p><p class="break-words text-lg font-bold">{{ money(metrics.order_value) }}</p></div>
              <div class="rounded-lg bg-emerald-50 p-3"><p class="text-xs text-emerald-800">Giá trị đơn đã thanh toán</p><p class="break-words text-lg font-bold text-emerald-900">{{ money(metrics.paid_value) }}</p></div>
            </div>
            <p v-if="metrics && !metrics.visits" class="text-xs text-amber-800">Chưa ghi nhận phiên phù hợp. Kiểm tra tính năng theo dõi website và link UTM.</p>
          </section>
          <div v-if="detail.posts.length" class="mt-5 space-y-2 border-t border-slate-200 pt-4">
            <h3 class="font-bold">Lịch đăng Fanpage</h3>
            <div v-for="p in detail.posts" :key="p.id" class="rounded-lg border border-slate-200 p-3 text-sm">
              <p class="font-semibold">{{ dateText(p.scheduled_at) }} · {{ statusText(p.status) }} · {{ mediaLabels[p.media_type || "none"] }}</p>
              <p class="text-xs text-slate-500">Thành công: {{ p.success_count }} · Lỗi: {{ p.failed_count }}</p>
              <p data-i18n="skip" class="mt-2 whitespace-pre-wrap break-words">{{ p.content }}</p>
            </div>
          </div>
          <div v-if="detail.audit.length" class="mt-5 space-y-2 border-t border-slate-200 pt-4">
            <h3 class="font-bold">Nhật ký hoạt động</h3>
            <p v-for="a in detail.audit" :key="a.id" class="text-xs text-slate-600">{{ dateText(a.created_at) }} · {{ actions[a.action] || a.action }}</p>
          </div>
        </section>
        <section v-else class="rounded-2xl border border-dashed border-slate-300 p-8 text-center text-sm text-slate-500">Chọn một chiến dịch để xem tiến trình và duyệt nội dung.</section>
      </div>
    </div>
  </main>
</template>
