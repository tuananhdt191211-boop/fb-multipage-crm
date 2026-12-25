<script setup lang="ts">
// Kết nối tài khoản quảng cáo: chọn nền tảng → dán token / tệp khoá → chọn tài khoản. Khoá chỉ gửi lên máy chủ, không lưu ở trình duyệt.
import { computed, ref } from 'vue'
import { ExternalLink, Loader2, X } from 'lucide-vue-next'
import { adsApi, type AdFound, type AdPlatform } from '../lib/ads'

const emit = defineEmits<{ close: []; saved: [] }>()

const platform = ref<AdPlatform>('meta')
const credential = ref('')
const found = ref<AdFound[] | null>(null)
const picked = ref<string[]>([])
const busy = ref(false)
const error = ref('')

const canCheck = computed(() => !!credential.value.trim() && !busy.value)

function pick(p: AdPlatform) {
  platform.value = p
  credential.value = ''
  found.value = null
  error.value = ''
}

async function readFile(e: Event) {
  const input = e.target as HTMLInputElement
  const f = input.files?.[0]
  if (f && f.size < 50_000) credential.value = await f.text()
  input.value = ''
}

async function run(fn: () => Promise<void>, fallback: string) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    await fn()
  } catch (e: any) {
    error.value = e?.response?.data?.error || fallback
  } finally {
    busy.value = false
  }
}

const check = () =>
  run(async () => {
    const list = await adsApi.preview(platform.value, credential.value)
    found.value = list
    picked.value = list.filter((a) => a.usable && (a.connected || list.length === 1)).map((a) => a.id)
  }, 'Không kiểm tra được. Hãy thử lại.')

const save = () =>
  run(async () => {
    await adsApi.connect(platform.value, credential.value, picked.value)
    emit('saved')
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

      <div class="grid grid-cols-2 gap-2">
        <button class="rounded-xl border px-3 py-2.5 text-sm font-bold" :class="tab(platform === 'meta')" data-testid="pick-meta" :disabled="busy" @click="pick('meta')"><span data-i18n="skip">Facebook Ads</span></button>
        <button class="rounded-xl border px-3 py-2.5 text-sm font-bold" :class="tab(platform === 'google')" data-testid="pick-google" :disabled="busy" @click="pick('google')"><span data-i18n="skip">Google Ads</span></button>
      </div>

      <template v-if="!found">
        <ol v-if="platform === 'meta'" class="list-decimal space-y-1.5 pl-5 text-sm leading-relaxed text-slate-600">
          <li>Mở phần Người dùng hệ thống trong Cài đặt doanh nghiệp Meta và tạo một người dùng hệ thống.</li>
          <li>Gán tài khoản quảng cáo và Trang Facebook cho người dùng đó, chọn quyền quản lý chiến dịch và quyền quảng cáo.</li>
          <li>Bấm tạo mã, chọn app của bạn, thời hạn “Không bao giờ”. Tick ads_read, ads_management, pages_show_list, pages_read_engagement và pages_manage_ads.</li>
          <li>Dán mã vào ô dưới đây.</li>
        </ol>
        <ol v-else class="list-decimal space-y-1.5 pl-5 text-sm leading-relaxed text-slate-600">
          <li>Trong Google Cloud Console, bật Google Ads API rồi xin quyền Explorer ở trang tổng quan của API này.</li>
          <li>Tạo một tài khoản dịch vụ và tải tệp khoá dạng JSON.</li>
          <li>Trong Google Ads, vào Quản trị → Quyền truy cập và bảo mật, thêm email của tài khoản dịch vụ với quyền Standard.</li>
          <li>Chọn tệp JSON hoặc dán nội dung tệp vào ô dưới đây.</li>
        </ol>
        <p class="flex flex-wrap gap-x-4 gap-y-1 text-xs">
          <a v-if="platform === 'meta'" :class="link" href="https://business.facebook.com/settings/system-users" target="_blank" rel="noopener noreferrer"><ExternalLink class="h-3 w-3" /> Mở Cài đặt doanh nghiệp Meta</a>
          <template v-else>
            <a :class="link" href="https://console.cloud.google.com/apis/library/googleads.googleapis.com" target="_blank" rel="noopener noreferrer"><ExternalLink class="h-3 w-3" /> Mở Google Ads API</a>
            <a :class="link" href="https://ads.google.com/aw/accountaccess/users" target="_blank" rel="noopener noreferrer"><ExternalLink class="h-3 w-3" /> Mở phần quyền truy cập Google Ads</a>
          </template>
        </p>
        <label class="block space-y-1.5 text-sm font-bold">
          <span>{{ platform === 'meta' ? 'Mã truy cập (access token)' : 'Tệp khoá JSON' }}</span>
          <textarea v-model="credential" rows="4" autocomplete="off" spellcheck="false" class="w-full rounded-xl border border-slate-200 px-3 py-2 font-mono text-xs font-normal" data-testid="credential" />
        </label>
        <input v-if="platform === 'google'" type="file" accept=".json,application/json" aria-label="Chọn tệp JSON" class="block text-xs" @change="readFile" />
        <p class="text-xs text-slate-500">Khoá được mã hoá trên máy chủ và không bao giờ hiện lại.</p>
      </template>

      <template v-else>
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
