<script setup lang="ts">
// Hạn mức chi tiêu của một tài khoản: hạn mức do Facebook giữ, và hạn mức ngày / tháng do PagePilot canh (docs/ads-manager.md).
import { computed, onMounted, ref } from 'vue'
import { Loader2, X } from 'lucide-vue-next'
import { adsApi, money, platformName, type AdAccount, type AdLimit } from '../lib/ads'

const props = defineProps<{ account: AdAccount }>()
const emit = defineEmits<{ close: []; changed: [] }>()

const info = ref<AdLimit | null>(null)
const busy = ref('')
const error = ref('')
const done = ref('')
const cap = ref<number | ''>('')
const amount = ref<number | ''>('')
const period = ref<'day' | 'month'>('day')
const pause = ref(true)

const cur = computed(() => props.account.currency)
const show = (v: number) => money(v, cur.value)
const spent = computed(() => (period.value === 'day' ? info.value?.spent_day : info.value?.spent_month) ?? null)
const percent = (a: number, b: number) => Math.min(100, Math.round((a / b) * 100))

onMounted(async () => {
  try {
    const v = await adsApi.limit(props.account.id)
    info.value = v
    cap.value = v.platform?.cap || ''
    amount.value = v.amount || ''
    period.value = v.period || 'day'
    pause.value = v.amount ? v.pause : true
  } catch (e: any) {
    error.value = e?.response?.data?.error || 'Không tải được hạn mức.'
  }
})

async function run(key: string, job: () => Promise<string>) {
  if (busy.value) return
  busy.value = key
  error.value = done.value = ''
  try {
    done.value = await job()
  } catch (e: any) {
    error.value = e?.response?.data?.error || 'Không lưu được hạn mức.'
  } finally {
    busy.value = ''
    emit('changed')
  }
}

function platform(action: 'set' | 'reset' | 'remove') {
  if (action === 'reset' && !window.confirm('Tính lại số đã tiêu từ 0? Quảng cáo đang dừng vì chạm hạn mức có thể chạy và tiêu tiền tiếp.')) return
  if (action === 'remove' && !window.confirm('Gỡ hạn mức trên Facebook? Quảng cáo đang dừng vì chạm hạn mức có thể chạy và tiêu tiền tiếp.')) return
  void run(action, async () => {
    const v = await adsApi.savePlatformLimit(props.account.id, action, Number(cap.value) || 0)
    if (info.value) info.value.platform = v
    cap.value = v.cap || ''
    return action === 'remove' ? 'Đã gỡ hạn mức trên Facebook.' : action === 'reset' ? 'Đã tính lại số đã tiêu.' : 'Đã đặt hạn mức trên Facebook.'
  })
}

function watchLimit(value: number) {
  if (value && pause.value && spent.value !== null && spent.value >= value && !window.confirm('Số đã tiêu đang cao hơn hạn mức này nên các chiến dịch sẽ bị tắt ngay. Vẫn lưu?')) return
  void run(value ? 'watch' : 'unwatch', async () => {
    await adsApi.saveLimit(props.account.id, value, period.value, pause.value)
    if (info.value) Object.assign(info.value, { amount: value, period: period.value, pause: pause.value, level: 0, watch_error: '' })
    if (!value) amount.value = ''
    return value ? 'Đã lưu. PagePilot bắt đầu canh hạn mức này.' : 'Đã tắt hạn mức PagePilot canh.'
  })
}

const input = 'w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-sm font-normal tabular-nums'
const primary = 'inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-4 py-2 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-50'
const plain = 'inline-flex items-center gap-2 rounded-xl border border-slate-200 px-4 py-2 text-sm font-bold hover:bg-slate-50 disabled:opacity-50'
</script>

<template>
  <div class="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/50 p-4" @click.self="emit('close')" @keydown.esc="emit('close')">
    <div role="dialog" aria-modal="true" aria-label="Hạn mức chi tiêu" class="max-h-[90vh] w-full max-w-lg space-y-5 overflow-y-auto rounded-2xl bg-white p-5" data-testid="limit-dialog">
      <div class="flex items-start justify-between gap-3">
        <div class="min-w-0">
          <h2 class="text-base font-extrabold">Hạn mức chi tiêu</h2>
          <p class="break-words text-sm text-slate-600" data-i18n="skip">{{ account.name }} · {{ platformName(account.platform) }} · {{ cur }}</p>
        </div>
        <button class="rounded-lg p-1.5 text-slate-500 hover:bg-slate-100" aria-label="Đóng" @click="emit('close')"><X class="h-4 w-4" /></button>
      </div>

      <div v-if="!info && !error" class="flex items-center justify-center gap-2 py-10 text-sm text-slate-600"><Loader2 class="h-5 w-5 animate-spin text-emerald-600" /> Đang tải...</div>

      <template v-if="info">
        <p v-if="info.error" class="rounded-xl bg-amber-50 px-4 py-2 text-sm text-amber-900">{{ info.error }}</p>

        <form v-if="info.platform" class="space-y-3" data-testid="platform-limit" @submit.prevent="platform('set')">
          <div>
            <h3 class="text-sm font-extrabold">Hạn mức trên Facebook</h3>
            <p class="mt-0.5 text-sm text-slate-600">Tiêu tới mức này thì Facebook tự dừng mọi quảng cáo của tài khoản. Tính cộng dồn, không theo ngày.</p>
          </div>
          <div v-if="info.platform.cap" class="space-y-1.5">
            <div class="h-2 overflow-hidden rounded-full bg-slate-100"><div class="h-full rounded-full" :class="info.platform.spent >= info.platform.cap ? 'bg-rose-500' : 'bg-emerald-500'" :style="{ width: `${percent(info.platform.spent, info.platform.cap)}%` }" /></div>
            <p class="text-sm"><span>Đã tiêu</span> <strong class="tabular-nums" data-i18n="skip" data-testid="platform-spent">{{ show(info.platform.spent) }} / {{ show(info.platform.cap) }}</strong></p>
            <p v-if="info.platform.spent >= info.platform.cap" class="text-sm font-semibold text-rose-700">Đã chạm hạn mức nên Facebook đang dừng quảng cáo.</p>
          </div>
          <p v-else class="text-sm font-semibold">Hiện không giới hạn.</p>
          <label class="block space-y-1.5 text-sm font-bold">
            <span>Hạn mức mới</span>
            <input v-model.number="cap" type="number" min="0" step="any" :class="input" data-testid="platform-input" />
            <span v-if="cap" class="block text-xs font-normal text-slate-600" data-i18n="skip">{{ show(Number(cap)) }}</span>
          </label>
          <div class="flex flex-wrap gap-2">
            <button :class="primary" :disabled="!!busy || !cap" data-testid="platform-save"><Loader2 v-if="busy === 'set'" class="h-4 w-4 animate-spin" /> Đặt trên Facebook</button>
            <template v-if="info.platform.cap">
              <button type="button" :class="plain" :disabled="!!busy" data-testid="platform-reset" @click="platform('reset')">Tính lại từ 0</button>
              <button type="button" :class="plain" :disabled="!!busy" data-testid="platform-remove" @click="platform('remove')">Gỡ hạn mức</button>
            </template>
          </div>
        </form>

        <form class="space-y-3" :class="info.platform && 'border-t border-slate-200 pt-5'" @submit.prevent="watchLimit(Number(amount) || 0)">
          <div>
            <h3 class="text-sm font-extrabold">Hạn mức theo ngày hoặc tháng</h3>
            <p class="mt-0.5 text-sm text-slate-600">PagePilot kiểm tra khoảng 15 phút một lần, nên có thể tiêu lố một ít trước khi dừng.</p>
            <p v-if="account.platform === 'tiktok'" class="mt-1 text-sm text-amber-800">Chiến dịch GMV Max của TikTok Shop chưa được PagePilot đọc và tắt được. Hãy đặt ngân sách cho loại này ngay trong TikTok.</p>
          </div>
          <p v-if="info.watch_error" class="rounded-xl bg-amber-50 px-4 py-2 text-sm text-amber-900"><span>Lần kiểm tra gần nhất bị lỗi:</span> <span>{{ info.watch_error }}</span></p>
          <div class="grid gap-3 sm:grid-cols-2">
            <label class="block space-y-1.5 text-sm font-bold">
              <span>Tính theo</span>
              <select v-model="period" :class="input" data-testid="watch-period">
                <option value="day">Mỗi ngày</option>
                <option value="month">Mỗi tháng</option>
              </select>
            </label>
            <label class="block space-y-1.5 text-sm font-bold">
              <span>Số tiền tối đa</span>
              <input v-model.number="amount" type="number" min="0" step="any" :class="input" data-testid="watch-input" />
              <span v-if="amount" class="block text-xs font-normal text-slate-600" data-i18n="skip">{{ show(Number(amount)) }}</span>
            </label>
          </div>
          <p v-if="spent !== null" class="text-sm"><span>{{ period === 'day' ? 'Hôm nay đã tiêu' : 'Tháng này đã tiêu' }}</span> <strong class="tabular-nums" data-i18n="skip" data-testid="watch-spent">{{ show(spent) }}</strong></p>
          <fieldset class="space-y-2 text-sm">
            <legend class="mb-1.5 font-bold">Khi chạm hạn mức</legend>
            <label class="flex items-start gap-2"><input v-model="pause" type="radio" :value="true" class="mt-0.5 h-4 w-4 accent-emerald-600" /> <span>Tắt mọi chiến dịch đang bật và báo cho tôi. Tôi sẽ tự bật lại.</span></label>
            <label class="flex items-start gap-2"><input v-model="pause" type="radio" :value="false" class="mt-0.5 h-4 w-4 accent-emerald-600" data-testid="watch-only" /> <span>Chỉ báo, quảng cáo vẫn chạy.</span></label>
          </fieldset>
          <p v-if="info.can_notify" class="text-xs text-slate-600">PagePilot nhắn qua Telegram, Zalo khi tiêu tới 80% và 100%.</p>
          <p v-else class="rounded-xl bg-amber-50 px-4 py-2 text-sm text-amber-900">Chưa có nơi nhận tin. Hãy nối bot ở nút “Báo cáo Telegram, Zalo” để được báo khi sắp chạm hạn mức.</p>
          <div class="flex flex-wrap gap-2">
            <button :class="primary" :disabled="!!busy || !amount" data-testid="watch-save"><Loader2 v-if="busy === 'watch'" class="h-4 w-4 animate-spin" /> Lưu hạn mức</button>
            <button v-if="info.amount" type="button" :class="plain" :disabled="!!busy" data-testid="watch-off" @click="watchLimit(0)">Tắt hạn mức</button>
          </div>
        </form>
      </template>

      <p v-if="error" role="alert" class="rounded-xl bg-rose-50 px-4 py-2 text-sm font-semibold text-rose-600" data-testid="limit-error">{{ error }}</p>
      <p v-if="done" role="status" class="rounded-xl bg-emerald-50 px-4 py-2 text-sm font-semibold text-emerald-700" data-testid="limit-done">{{ done }}</p>
    </div>
  </div>
</template>
