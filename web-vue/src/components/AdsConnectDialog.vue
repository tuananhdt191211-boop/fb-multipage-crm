<script setup lang="ts">
// Kết nối tài khoản quảng cáo: chọn nền tảng → dán một hay nhiều token / tệp khoá → chọn tài khoản. Khoá chỉ gửi lên máy chủ, không lưu ở trình duyệt.
import { computed, ref } from 'vue'
import { Copy, ExternalLink, Loader2, X } from 'lucide-vue-next'
import { adsApi, platforms, type AdFound, type AdPlatform } from '../lib/ads'

const props = defineProps<{ tiktokCode?: string }>() // mã TikTok vừa chuyển về trang này
const emit = defineEmits<{ close: []; saved: [all: boolean] }>()

const platform = ref<AdPlatform>(props.tiktokCode ? 'tiktok' : 'meta')
const business = ref(false) // chỉ đổi phần hướng dẫn: token cá nhân và token doanh nghiệp dán chung một ô
const credential = ref(props.tiktokCode || '')
const appId = ref('')
const secret = ref('')
const files = ref<{ name: string; text: string }[]>([])
const found = ref<AdFound[] | null>(null)
const badOnes = ref<{ index: number; error: string }[]>([])
const picked = ref<string[]>([])
const busy = ref(false)
const error = ref('')

const lines = computed(() => credential.value.split('\n').map((x) => x.trim()).filter(Boolean))
// Mỗi phần tử là một mã / khoá, máy chủ kiểm tra riêng từng cái
const credentials = computed<string[]>(() => {
  if (platform.value === 'meta') return lines.value
  if (platform.value === 'tiktok') return appId.value.trim() && secret.value.trim() ? lines.value.map((code) => JSON.stringify({ app_id: appId.value.trim(), secret: secret.value.trim(), code })) : []
  // Có thể dán nhiều tệp JSON nối tiếp nhau; tệp khoá không có ngoặc lồng nhau
  return [...files.value.map((f) => f.text), ...(credential.value.trim() ? credential.value.split(/(?<=\})\s*(?=\{)/) : [])]
})
const canCheck = computed(() => !!credentials.value.length && !busy.value)

const redirectUrl = `${window.location.origin}/ads`
const copied = ref(false)
async function copyRedirect() {
  try {
    await navigator.clipboard.writeText(redirectUrl)
    copied.value = true
  } catch {
    /* trình duyệt chặn: khách tự bôi đen để chép */
  }
}

function pick(p: AdPlatform) {
  platform.value = p
  credential.value = p === 'tiktok' ? props.tiktokCode || '' : ''
  files.value = []
  found.value = null
  error.value = ''
}

async function readFiles(e: Event) {
  const input = e.target as HTMLInputElement
  for (const f of input.files || []) if (f.size < 50_000 && !files.value.some((x) => x.name === f.name)) files.value.push({ name: f.name, text: await f.text() })
  input.value = ''
}

async function run(fn: () => Promise<void>, fallback: string) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    await fn()
  } catch (e: any) {
    error.value = e?.response?.data?.error || (e?.response ? fallback : 'Máy chủ PagePilot chưa trả lời, có thể đang khởi động lại. Hãy đợi 1–2 phút rồi thử lại.')
  } finally {
    busy.value = false
  }
}

const check = () =>
  run(async () => {
    const { accounts: list, errors } = await adsApi.preview(platform.value, credentials.value)
    found.value = list
    badOnes.value = errors || []
    picked.value = list.filter((a) => a.usable && (a.connected || list.length === 1 || credentials.value.length > 1)).map((a) => a.id)
  }, 'Không kiểm tra được. Hãy thử lại.')

const save = () =>
  run(async () => {
    const n = await adsApi.connect(platform.value, credentials.value, picked.value)
    emit('saved', n >= picked.value.length)
  }, 'Không lưu được. Hãy thử lại.')

const tab = (on: boolean) => (on ? 'border-emerald-600 bg-emerald-50 text-emerald-800' : 'border-slate-200 text-slate-600 hover:bg-slate-50')
const link = 'inline-flex items-center gap-1 font-bold text-emerald-700 hover:underline'
</script>

<template>
  <div class="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/50 p-4" @click.self="emit('close')" @keydown.esc="emit('close')">
    <div role="dialog" aria-modal="true" aria-label="Kết nối tài khoản quảng cáo" class="max-h-[90vh] w-full max-w-lg space-y-4 overflow-y-auto rounded-2xl bg-white p-5">
      <div class="flex items-center justify-between">
        <h2 class="text-base font-extrabold">Kết nối tài khoản quảng cáo</h2>
        <button class="rounded-lg p-1.5 text-slate-500 hover:bg-slate-100" aria-label="Đóng" @click="emit('close')"><X class="h-4 w-4" /></button>
      </div>

      <div class="grid grid-cols-3 gap-2">
        <button v-for="p in platforms" :key="p.key" class="rounded-xl border px-2 py-2.5 text-sm font-bold" :class="tab(platform === p.key)" :data-testid="`pick-${p.key}`" :disabled="busy" @click="pick(p.key)"><span data-i18n="skip">{{ p.name }}</span></button>
      </div>

      <template v-if="!found">
        <template v-if="platform === 'meta'">
          <div class="grid grid-cols-2 gap-2">
            <button type="button" class="rounded-xl border px-2 py-2 text-xs font-bold" :class="tab(!business)" data-testid="meta-personal" @click="business = false">Tài khoản cá nhân</button>
            <button type="button" class="rounded-xl border px-2 py-2 text-xs font-bold" :class="tab(business)" data-testid="meta-business" @click="business = true">Tài khoản doanh nghiệp</button>
          </div>
          <ol v-if="!business" class="list-decimal space-y-1.5 pl-5 text-sm leading-relaxed text-slate-600">
            <li>Trong app Facebook của hệ thống, mở mục Vai trò trong ứng dụng, thêm từng tài khoản rồi dùng tài khoản đó chấp nhận lời mời.</li>
            <li>Đăng nhập từng tài khoản, mở Graph API Explorer, chọn đúng app đó, tick ads_read, ads_management, pages_show_list, pages_read_engagement và pages_manage_ads rồi bấm tạo token.</li>
            <li>Dán token của tất cả tài khoản vào ô dưới, mỗi dòng một token.</li>
          </ol>
          <ol v-else class="list-decimal space-y-1.5 pl-5 text-sm leading-relaxed text-slate-600">
            <li>Mở phần Người dùng hệ thống trong Cài đặt doanh nghiệp Meta và tạo một người dùng hệ thống.</li>
            <li>Gán tài khoản quảng cáo và Trang Facebook cho người dùng đó, chọn quyền quản lý chiến dịch và quyền quảng cáo.</li>
            <li>Bấm tạo mã, chọn app của bạn, thời hạn “Không bao giờ”. Tick ads_read, ads_management, pages_show_list, pages_read_engagement và pages_manage_ads.</li>
            <li>Dán mã vào ô dưới đây.</li>
          </ol>
          <p v-if="!business" class="text-xs text-slate-500">Token cá nhân thường dùng được khoảng 60 ngày, sau đó cần dán token mới.</p>
        </template>
        <ol v-else-if="platform === 'tiktok'" class="list-decimal space-y-1.5 pl-5 text-sm leading-relaxed text-slate-600">
          <li>Đăng ký nhà phát triển ở TikTok API for Business và chờ TikTok duyệt.</li>
          <li>Tạo app, chọn các quyền Ad Account Management, Ads Management, Creative Management, Pixel Management và Reporting.</li>
          <li>
            <span>Ở ô địa chỉ chuyển hướng (redirect URL) của app, dán địa chỉ này:</span>
            <span class="mt-1 flex items-center gap-2"><code class="min-w-0 flex-1 truncate rounded-lg bg-slate-100 px-2 py-1 text-xs" data-i18n="skip" data-testid="tiktok-redirect">{{ redirectUrl }}</code><button type="button" class="inline-flex shrink-0 items-center gap-1 rounded-lg px-2 py-1 text-xs font-bold text-emerald-700 hover:bg-emerald-50" @click="copyRedirect"><Copy class="h-3 w-3" /> <span>{{ copied ? 'Đã chép' : 'Chép' }}</span></button></span>
          </li>
          <li>App được duyệt thì mở địa chỉ uỷ quyền (advertiser authorization URL) trong trang app, chọn các tài khoản quảng cáo rồi đồng ý. TikTok đưa bạn về đây với mã điền sẵn.</li>
          <li>Nhập App ID và Secret của app, rồi bấm Kiểm tra trong vòng 1 giờ.</li>
        </ol>
        <ol v-else class="list-decimal space-y-1.5 pl-5 text-sm leading-relaxed text-slate-600">
          <li>Trong Google Cloud Console, bật Google Ads API rồi xin quyền Explorer ở trang tổng quan của API này.</li>
          <li>Tạo một tài khoản dịch vụ và tải tệp khoá dạng JSON.</li>
          <li>Trong Google Ads, vào Quản trị → Quyền truy cập và bảo mật, thêm email của tài khoản dịch vụ với quyền Standard.</li>
          <li>Chọn tệp JSON hoặc dán nội dung tệp vào ô dưới đây.</li>
        </ol>
        <p v-if="platform === 'tiktok'" class="text-xs text-slate-500">Chiến dịch GMV Max của TikTok Shop chưa xem được ở đây.</p>
        <p class="flex flex-wrap gap-x-4 gap-y-1 text-xs">
          <a v-if="platform === 'meta' && !business" :class="link" href="https://developers.facebook.com/tools/explorer/" target="_blank" rel="noopener noreferrer"><ExternalLink class="h-3 w-3" /> <span>Mở Graph API Explorer</span></a>
          <a v-else-if="platform === 'meta'" :class="link" href="https://business.facebook.com/settings/system-users" target="_blank" rel="noopener noreferrer"><ExternalLink class="h-3 w-3" /> Mở Cài đặt doanh nghiệp Meta</a>
          <a v-else-if="platform === 'tiktok'" :class="link" href="https://business-api.tiktok.com/portal" target="_blank" rel="noopener noreferrer"><ExternalLink class="h-3 w-3" /> Mở TikTok API for Business</a>
          <template v-else>
            <a :class="link" href="https://console.cloud.google.com/apis/library/googleads.googleapis.com" target="_blank" rel="noopener noreferrer"><ExternalLink class="h-3 w-3" /> Mở Google Ads API</a>
            <a :class="link" href="https://ads.google.com/aw/accountaccess/users" target="_blank" rel="noopener noreferrer"><ExternalLink class="h-3 w-3" /> Mở phần quyền truy cập Google Ads</a>
          </template>
        </p>
        <div v-if="platform === 'tiktok'" class="grid gap-3 sm:grid-cols-2">
          <label class="block space-y-1.5 text-sm font-bold"><span data-i18n="skip">App ID</span><input v-model="appId" inputmode="numeric" autocomplete="off" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm font-normal" data-testid="tiktok-app" /></label>
          <label class="block space-y-1.5 text-sm font-bold"><span data-i18n="skip">Secret</span><input v-model="secret" type="password" autocomplete="new-password" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm font-normal" data-testid="tiktok-secret" /></label>
        </div>
        <label class="block space-y-1.5 text-sm font-bold">
          <span>{{ platform === 'meta' ? 'Mã truy cập (access token), mỗi dòng một mã' : platform === 'google' ? 'Tệp khoá JSON' : 'Địa chỉ TikTok chuyển về hoặc access token, mỗi dòng một mã' }}</span>
          <textarea v-model="credential" rows="4" autocomplete="off" spellcheck="false" class="w-full rounded-xl border border-slate-200 px-3 py-2 font-mono text-xs font-normal" data-testid="credential" />
        </label>
        <template v-if="platform === 'google'">
          <input type="file" multiple accept=".json,application/json" aria-label="Chọn tệp JSON" class="block text-xs" data-testid="key-files" @change="readFiles" />
          <ul v-if="files.length" class="flex flex-wrap gap-1.5">
            <li v-for="f in files" :key="f.name" class="inline-flex items-center gap-1 rounded-full bg-slate-100 py-1 pl-3 pr-1.5 text-xs font-bold"><span data-i18n="skip">{{ f.name }}</span><button type="button" class="rounded-full p-0.5 hover:bg-slate-200" aria-label="Bỏ tệp" @click="files = files.filter((x) => x !== f)"><X class="h-3 w-3" /></button></li>
          </ul>
        </template>
        <p class="text-xs text-slate-500">Có nhiều tài khoản ở nhiều nơi khác nhau thì thêm hết vào đây, tối đa 20 mã mỗi lần.</p>
        <p class="text-xs text-slate-500">Khoá được mã hoá trên máy chủ và không bao giờ hiện lại.</p>
      </template>

      <template v-else>
        <ul v-if="badOnes.length" class="space-y-1 rounded-xl bg-amber-50 px-4 py-3 text-sm text-amber-900" data-testid="bad-credentials">
          <li v-for="b in badOnes" :key="b.index"><strong data-i18n="skip">#{{ b.index }}</strong> <span>{{ b.error }}</span></li>
        </ul>
        <p v-if="!found.length" class="rounded-xl bg-amber-50 px-4 py-3 text-sm text-amber-900">Khoá hợp lệ nhưng chưa được cấp tài khoản quảng cáo nào. Hãy gán tài khoản quảng cáo rồi kiểm tra lại.</p>
        <div v-else class="space-y-2">
          <p class="text-sm font-bold">Chọn tài khoản muốn quản lý</p>
          <label v-for="a in found" :key="a.id" class="flex items-center gap-3 rounded-xl border border-slate-200 px-3 py-2.5" :class="a.usable ? 'cursor-pointer hover:bg-slate-50' : 'opacity-60'">
            <input v-model="picked" type="checkbox" :value="a.id" :disabled="!a.usable" class="h-4 w-4 accent-emerald-600" :data-testid="`found-${a.id}`" />
            <span class="min-w-0 flex-1">
              <span class="block truncate text-sm font-bold" data-i18n="skip">{{ a.name }}</span>
              <span class="block text-xs text-slate-500" data-i18n="skip">{{ a.id }} · {{ a.currency }}</span>
            </span>
            <span v-if="!a.usable" class="text-xs font-bold text-rose-600">Bị khoá hoặc đã đóng</span>
            <span v-else-if="a.connected" class="text-xs font-bold text-emerald-700">Đã kết nối</span>
          </label>
        </div>
      </template>

      <p v-if="error" role="alert" class="rounded-xl bg-rose-50 px-4 py-2 text-sm font-semibold text-rose-600" data-testid="connect-error">{{ error }}</p>

      <div class="flex justify-end gap-2">
        <button v-if="found" class="rounded-xl border border-slate-200 px-4 py-2 text-sm font-bold hover:bg-slate-50" :disabled="busy" @click="found = null">Quay lại</button>
        <button v-if="!found" class="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-4 py-2 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-50" :disabled="!canCheck" data-testid="check" @click="check"><Loader2 v-if="busy" class="h-4 w-4 animate-spin" /> Kiểm tra</button>
        <button v-else-if="found.length" class="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-4 py-2 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-50" :disabled="busy || !picked.length" data-testid="save-accounts" @click="save"><Loader2 v-if="busy" class="h-4 w-4 animate-spin" /> Kết nối</button>
      </div>
    </div>
  </div>
</template>
