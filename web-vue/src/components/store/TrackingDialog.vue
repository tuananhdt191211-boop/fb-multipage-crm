<script setup lang="ts">
// Theo dõi quảng cáo của một website: Meta Pixel + Conversions API, GA4 + Google Ads, đồng ý cookie, mã tuỳ chỉnh,
// và công cụ tạo link quảng cáo có UTM. Máy chủ: backend-go/internal/handlers/site_tracking.go
import { computed, onMounted, reactive, ref } from 'vue'
import { CheckCircle2, Copy, Loader2, Megaphone, Send, X, XCircle } from 'lucide-vue-next'
import { api } from '../../lib/api'
import type { Site } from '../../types/store'

interface Recent {
  code: string
  state: string
  log: string
  created_at: string
}
interface Info {
  settings: {
    meta_pixel_id: string
    meta_test_code: string
    ga4_id: string
    gads_id: string
    gads_label: string
    consent_mode: 'auto' | 'always' | 'off'
    head_code: string
  }
  meta_token_set: boolean
  ga4_secret_set: boolean
  custom_domain: boolean
  domain: string
  recent: Recent[]
}

const props = defineProps<{ site: Site; siteUrl: string }>()
const emit = defineEmits<{ close: [] }>()

const tab = ref<'settings' | 'links'>('settings')
const info = ref<Info | null>(null)
const loading = ref(true)
const saving = ref(false)
const testing = ref(false)
const errorMsg = ref('')
const okMsg = ref('')
const testResult = ref<{ meta?: { ok: boolean; message: string }; ga4?: { ok: boolean; message: string } } | null>(null)

const form = reactive({
  meta_pixel_id: '',
  meta_capi_token: '',
  meta_test_code: '',
  ga4_id: '',
  ga4_secret: '',
  gads_id: '',
  gads_label: '',
  consent_mode: 'auto' as 'auto' | 'always' | 'off',
  head_code: ''
})

function apiError(err: any, fallback: string) {
  return err?.response?.data?.error || fallback
}

function apply(d: Info) {
  info.value = d
  const s = d.settings
  form.meta_pixel_id = s.meta_pixel_id || ''
  form.meta_test_code = s.meta_test_code || ''
  form.ga4_id = s.ga4_id || ''
  form.gads_id = s.gads_id || ''
  form.gads_label = s.gads_label || ''
  form.consent_mode = s.consent_mode || 'auto'
  form.head_code = s.head_code || ''
  form.meta_capi_token = ''
  form.ga4_secret = ''
}

async function load() {
  loading.value = true
  errorMsg.value = ''
  try {
    const { data } = await api.get<Info>(`/storefront/sites/${props.site.id}/tracking`)
    apply(data)
  } catch (e) {
    errorMsg.value = apiError(e, 'Không tải được cài đặt theo dõi quảng cáo.')
  } finally {
    loading.value = false
  }
}

async function save(extra: Record<string, unknown> = {}) {
  saving.value = true
  errorMsg.value = ''
  okMsg.value = ''
  testResult.value = null
  try {
    const { data } = await api.put<Info>(`/storefront/sites/${props.site.id}/tracking`, { ...form, ...extra })
    apply(data)
    okMsg.value = 'Đã lưu cài đặt theo dõi quảng cáo.'
  } catch (e) {
    errorMsg.value = apiError(e, 'Không lưu được cài đặt.')
  } finally {
    saving.value = false
  }
}

async function sendTest() {
  testing.value = true
  errorMsg.value = ''
  okMsg.value = ''
  testResult.value = null
  try {
    const { data } = await api.post(`/storefront/sites/${props.site.id}/tracking/test`)
    testResult.value = data
  } catch (e) {
    errorMsg.value = apiError(e, 'Không gửi thử được.')
  } finally {
    testing.value = false
  }
}

function stateView(s: string) {
  switch (s) {
    case 'done':
      return { text: 'Đã gửi', cls: 'bg-emerald-100 text-emerald-700' }
    case 'failed':
      return { text: 'Lỗi', cls: 'bg-rose-100 text-rose-700' }
    case 'skipped':
      return { text: 'Bỏ qua', cls: 'bg-slate-100 text-slate-600' }
    default:
      return { text: 'Đang gửi', cls: 'bg-amber-100 text-amber-700' }
  }
}

// ---------------------------------------------------------------- Tạo link quảng cáo
const platform = ref<'facebook' | 'google' | 'tiktok'>('facebook')
const landing = ref(props.siteUrl)

// Tên chiến dịch của Facebook ({{campaign.name}}) khớp với chi phí nhập tay ở trang Thống kê;
// Google không có tham số tên chiến dịch nên dùng mã {campaignid}.
const PARAMS: Record<string, string> = {
  facebook: 'utm_source=facebook&utm_medium=paid&utm_campaign={{campaign.name}}&utm_content={{ad.name}}&utm_term={{adset.name}}',
  google: 'utm_source=google&utm_medium=cpc&utm_campaign={campaignid}&utm_content={adgroupid}&utm_term={keyword}',
  tiktok: 'utm_source=tiktok&utm_medium=paid&utm_campaign=__CAMPAIGN_NAME__&utm_content=__CID_NAME__&utm_term=__AID_NAME__'
}
const params = computed(() => PARAMS[platform.value] || '')
const fullUrl = computed(() => {
  const base = landing.value.trim() || props.siteUrl
  const sep = base.includes('?') ? '&' : '?'
  return platform.value === 'google' ? `{lpurl}?${params.value}` : `${base}${sep}${params.value}`
})
const copied = ref('')
function copy(text: string, key: string) {
  navigator.clipboard?.writeText(text)
  copied.value = key
  setTimeout(() => {
    if (copied.value === key) copied.value = ''
  }, 1800)
}

onMounted(load)
</script>

<template>
  <div class="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/40 p-4" data-testid="tracking-dialog">
    <div class="flex max-h-[92vh] w-full max-w-2xl flex-col rounded-2xl bg-white p-6 shadow-xl">
      <div class="flex shrink-0 items-start justify-between gap-3">
        <div>
          <h2 class="flex items-center gap-2 text-base font-extrabold"><Megaphone class="h-5 w-5 text-emerald-600" /> Theo dõi quảng cáo</h2>
          <p class="mt-0.5 text-xs text-slate-500">Gửi đơn hàng thật về Facebook / Google để quảng cáo tối ưu đúng người mua. Website “{{ site.site_title }}”.</p>
        </div>
        <button class="rounded-lg p-1.5 hover:bg-slate-100" aria-label="Đóng" @click="emit('close')"><X class="h-5 w-5" /></button>
      </div>

      <div class="mt-4 flex shrink-0 gap-1 rounded-xl bg-slate-100 p-1 text-xs font-bold">
        <button class="flex-1 rounded-lg px-3 py-1.5" :class="tab === 'settings' ? 'bg-white shadow-sm' : 'text-slate-500'" @click="tab = 'settings'">Cài đặt</button>
        <button class="flex-1 rounded-lg px-3 py-1.5" :class="tab === 'links' ? 'bg-white shadow-sm' : 'text-slate-500'" @click="tab = 'links'">Tạo link quảng cáo</button>
      </div>

      <div v-if="loading" class="flex items-center justify-center gap-2 py-12 text-sm text-slate-500">
        <Loader2 class="h-5 w-5 animate-spin text-emerald-600" /> Đang tải...
      </div>

      <div v-else-if="tab === 'settings'" class="mt-4 min-h-0 flex-1 space-y-5 overflow-y-auto pr-1">
        <p v-if="errorMsg" class="rounded-xl bg-rose-50 px-3 py-2 text-xs font-semibold text-rose-600">{{ errorMsg }}</p>
        <p v-if="okMsg" class="rounded-xl bg-emerald-50 px-3 py-2 text-xs font-semibold text-emerald-700">{{ okMsg }}</p>

        <section class="space-y-3 rounded-xl border border-slate-200 p-4">
          <h3 class="text-sm font-extrabold">Facebook (Meta)</h3>
          <label class="block space-y-1">
            <span class="text-xs font-bold text-slate-600">Pixel ID</span>
            <input v-model="form.meta_pixel_id" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm outline-none focus:border-emerald-500" placeholder="VD: 123456789012345" autocomplete="off" />
          </label>
          <label class="block space-y-1">
            <span class="text-xs font-bold text-slate-600">Access Token của Conversions API</span>
            <input
              v-model="form.meta_capi_token"
              type="password"
              class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm outline-none focus:border-emerald-500"
              :placeholder="info?.meta_token_set ? 'Đã lưu — để trống để giữ nguyên' : 'EAA...'"
              autocomplete="off"
            />
            <span class="block text-[11px] text-slate-500">Lấy ở Events Manager → chọn Pixel → Cài đặt → Conversions API → Tạo access token.</span>
          </label>
          <button v-if="info?.meta_token_set" type="button" class="text-xs font-semibold text-rose-600 hover:underline" @click="save({ clear_meta_token: true })">Xoá token đã lưu</button>
          <label class="block space-y-1">
            <span class="text-xs font-bold text-slate-600">Test Event Code (chỉ dùng khi bấm “Gửi thử”)</span>
            <input v-model="form.meta_test_code" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm outline-none focus:border-emerald-500" placeholder="VD: TEST12345" autocomplete="off" />
          </label>
        </section>

        <section class="space-y-3 rounded-xl border border-slate-200 p-4">
          <h3 class="text-sm font-extrabold">Google</h3>
          <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <label class="block space-y-1">
              <span class="text-xs font-bold text-slate-600">GA4 Measurement ID</span>
              <input v-model="form.ga4_id" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm outline-none focus:border-emerald-500" placeholder="G-XXXXXXXXXX" autocomplete="off" />
            </label>
            <label class="block space-y-1">
              <span class="text-xs font-bold text-slate-600">GA4 API secret</span>
              <input
                v-model="form.ga4_secret"
                type="password"
                class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm outline-none focus:border-emerald-500"
                :placeholder="info?.ga4_secret_set ? 'Đã lưu — để trống để giữ nguyên' : 'Measurement Protocol API secret'"
                autocomplete="off"
              />
            </label>
          </div>
          <button v-if="info?.ga4_secret_set" type="button" class="text-xs font-semibold text-rose-600 hover:underline" @click="save({ clear_ga4_secret: true })">Xoá API secret đã lưu</button>
          <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <label class="block space-y-1">
              <span class="text-xs font-bold text-slate-600">Google Ads ID</span>
              <input v-model="form.gads_id" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm outline-none focus:border-emerald-500" placeholder="AW-123456789" autocomplete="off" />
            </label>
            <label class="block space-y-1">
              <span class="text-xs font-bold text-slate-600">Nhãn chuyển đổi “Mua hàng”</span>
              <input v-model="form.gads_label" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm outline-none focus:border-emerald-500" placeholder="VD: AbCdEf_123" autocomplete="off" />
            </label>
          </div>
        </section>

        <section class="space-y-2 rounded-xl border border-slate-200 p-4">
          <h3 class="text-sm font-extrabold">Đồng ý cookie của khách</h3>
          <label class="flex items-start gap-2 text-sm"><input v-model="form.consent_mode" type="radio" value="auto" class="mt-1" /><span><b>Tự động</b> — hỏi khách ở châu Âu / Anh / Thuỵ Sĩ (hoặc khi không đoán được nước), khách nơi khác chạy luôn. Phù hợp bán cả trong nước và quốc tế.</span></label>
          <label class="flex items-start gap-2 text-sm"><input v-model="form.consent_mode" type="radio" value="always" class="mt-1" /><span><b>Luôn hỏi</b> — mọi khách đều thấy banner.</span></label>
          <label class="flex items-start gap-2 text-sm"><input v-model="form.consent_mode" type="radio" value="off" class="mt-1" /><span><b>Không hỏi</b> — chỉ nên dùng khi bán hoàn toàn trong nước.</span></label>
          <p class="text-[11px] text-slate-500">Khách chưa đồng ý (hoặc bật “Do Not Track”) thì không nạp pixel và không gửi đơn của họ về Facebook / Google.</p>
        </section>

        <section class="space-y-2 rounded-xl border border-slate-200 p-4">
          <h3 class="text-sm font-extrabold">Mã tuỳ chỉnh (Google Tag Manager, TikTok Pixel...)</h3>
          <textarea
            v-model="form.head_code"
            rows="4"
            :disabled="!info?.custom_domain"
            class="w-full rounded-xl border border-slate-200 px-3 py-2 font-mono text-xs outline-none focus:border-emerald-500 disabled:bg-slate-50"
            placeholder="<script>...</script>"
            spellcheck="false"
          />
          <p v-if="!info?.custom_domain" class="rounded-lg bg-amber-50 px-3 py-2 text-[11px] font-semibold text-amber-800">
            Mã tuỳ chỉnh chỉ chạy khi website có tên miền riêng, vì lý do an toàn. Hãy gắn tên miền ở nút “Tên miền”. Meta Pixel, GA4 và Google Ads ở trên thì dùng được ngay.
          </p>
        </section>

        <section v-if="info?.recent?.length" class="space-y-2 rounded-xl border border-slate-200 p-4">
          <h3 class="text-sm font-extrabold">Đơn hàng gửi gần đây</h3>
          <ul class="space-y-1.5 text-xs">
            <li v-for="r in info.recent" :key="r.code" class="flex flex-wrap items-center gap-2">
              <span class="font-mono font-bold">{{ r.code }}</span>
              <span class="rounded-full px-2 py-0.5 text-[10px] font-bold" :class="stateView(r.state).cls">{{ stateView(r.state).text }}</span>
              <span class="min-w-0 flex-1 truncate text-slate-500" data-i18n="skip">{{ r.log }}</span>
            </li>
          </ul>
        </section>

        <div v-if="testResult" class="space-y-1 rounded-xl border border-slate-200 p-3 text-xs">
          <div v-if="testResult.meta" class="flex items-start gap-2">
            <CheckCircle2 v-if="testResult.meta.ok" class="h-4 w-4 shrink-0 text-emerald-600" /><XCircle v-else class="h-4 w-4 shrink-0 text-rose-600" />
            <span><b>Meta:</b> <span data-i18n="skip">{{ testResult.meta.message }}</span></span>
          </div>
          <div v-if="testResult.ga4" class="flex items-start gap-2">
            <CheckCircle2 v-if="testResult.ga4.ok" class="h-4 w-4 shrink-0 text-emerald-600" /><XCircle v-else class="h-4 w-4 shrink-0 text-rose-600" />
            <span><b>GA4:</b> <span data-i18n="skip">{{ testResult.ga4.message }}</span></span>
          </div>
          <p class="text-slate-500">Sự kiện thử hiện ở Events Manager → Test events (Meta). Lưu cài đặt trước khi gửi thử.</p>
        </div>

        <p class="rounded-lg bg-slate-50 px-3 py-2 text-[11px] text-slate-500">
          Khi bạn đang đăng nhập quản trị trên cùng trình duyệt, pixel không bắn (để không tính lượt xem của bạn). Hãy thử bằng cửa sổ ẩn danh.
        </p>

        <div class="flex flex-wrap justify-end gap-2 border-t border-slate-100 pt-3">
          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 px-4 py-2 text-sm font-bold hover:bg-slate-50 disabled:opacity-50"
            :disabled="testing || saving"
            @click="sendTest"
          >
            <Loader2 v-if="testing" class="h-4 w-4 animate-spin" /><Send v-else class="h-4 w-4" /> Gửi thử
          </button>
          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-xl bg-emerald-600 px-5 py-2 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-50"
            :disabled="saving"
            data-testid="tracking-save"
            @click="save()"
          >
            <Loader2 v-if="saving" class="h-4 w-4 animate-spin" /> Lưu cài đặt
          </button>
        </div>
      </div>

      <div v-else class="mt-4 min-h-0 flex-1 space-y-4 overflow-y-auto pr-1">
        <p class="text-xs text-slate-600">
          Gắn tham số UTM vào mọi quảng cáo để trang Thống kê biết đơn hàng đến từ chiến dịch nào. Facebook / Google sẽ tự điền tên chiến dịch, quảng cáo thay cho phần trong ngoặc.
        </p>
        <div class="flex gap-1 rounded-xl bg-slate-100 p-1 text-xs font-bold">
          <button class="flex-1 rounded-lg px-3 py-1.5" :class="platform === 'facebook' ? 'bg-white shadow-sm' : 'text-slate-500'" @click="platform = 'facebook'">Facebook</button>
          <button class="flex-1 rounded-lg px-3 py-1.5" :class="platform === 'google' ? 'bg-white shadow-sm' : 'text-slate-500'" @click="platform = 'google'">Google Ads</button>
          <button class="flex-1 rounded-lg px-3 py-1.5" :class="platform === 'tiktok' ? 'bg-white shadow-sm' : 'text-slate-500'" @click="platform = 'tiktok'">TikTok</button>
        </div>
        <label v-if="platform !== 'google'" class="block space-y-1">
          <span class="text-xs font-bold text-slate-600">Trang đích</span>
          <input v-model="landing" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm outline-none focus:border-emerald-500" placeholder="https://" spellcheck="false" />
        </label>

        <div class="space-y-1.5">
          <span class="text-xs font-bold text-slate-600">{{ platform === 'google' ? 'Mẫu theo dõi (Tracking template) của Google Ads' : platform === 'facebook' ? 'Dán vào ô “Tham số URL” của quảng cáo' : 'Tham số URL của quảng cáo TikTok' }}</span>
          <div class="flex items-start gap-2">
            <code class="min-w-0 flex-1 break-all rounded-xl bg-slate-900 px-3 py-2 text-[11px] leading-relaxed text-emerald-300" data-i18n="skip">{{ platform === 'google' ? fullUrl : params }}</code>
            <button class="inline-flex shrink-0 items-center gap-1 rounded-xl border border-slate-200 px-3 py-2 text-xs font-bold hover:bg-slate-50" @click="copy(platform === 'google' ? fullUrl : params, 'a')">
              <CheckCircle2 v-if="copied === 'a'" class="h-4 w-4 text-emerald-600" /><Copy v-else class="h-4 w-4" /> Sao chép
            </button>
          </div>
        </div>

        <div v-if="platform !== 'google'" class="space-y-1.5">
          <span class="text-xs font-bold text-slate-600">Hoặc link đầy đủ</span>
          <div class="flex items-start gap-2">
            <code class="min-w-0 flex-1 break-all rounded-xl bg-slate-100 px-3 py-2 text-[11px] leading-relaxed text-slate-700" data-i18n="skip">{{ fullUrl }}</code>
            <button class="inline-flex shrink-0 items-center gap-1 rounded-xl border border-slate-200 px-3 py-2 text-xs font-bold hover:bg-slate-50" @click="copy(fullUrl, 'b')">
              <CheckCircle2 v-if="copied === 'b'" class="h-4 w-4 text-emerald-600" /><Copy v-else class="h-4 w-4" /> Sao chép
            </button>
          </div>
        </div>

        <p v-if="platform === 'facebook'" class="rounded-lg bg-amber-50 px-3 py-2 text-[11px] text-amber-800">
          Tên chiến dịch Facebook được điền vào utm_campaign, nên khi nhập chi phí ở trang Thống kê hãy gõ đúng tên chiến dịch đó để tính được ROAS.
        </p>
        <p v-if="platform === 'google'" class="rounded-lg bg-amber-50 px-3 py-2 text-[11px] text-amber-800">
          Google Ads không có tham số tên chiến dịch nên utm_campaign là mã chiến dịch ({campaignid}). Hãy bật “Tự động gắn thẻ” (auto-tagging) để Google còn gắn thêm gclid.
        </p>
      </div>
    </div>
  </div>
</template>
