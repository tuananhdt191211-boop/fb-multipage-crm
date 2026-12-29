<script setup lang="ts">
// Chọn loại tiền để xem và tỉ giá quy đổi. Lưu trên máy chủ vì báo cáo Telegram / Zalo cũng dùng.
import { computed, ref, watch } from 'vue'
import { Loader2 } from 'lucide-vue-next'
import { adsApi, autoRate, rateText, type AdCurrency } from '../lib/ads'
import { UI_CURRENCIES, currencyName } from '../lib/uiI18n'

const props = defineProps<{ settings: AdCurrency; used: string[]; readOnly: boolean }>()
const emit = defineEmits<{ close: []; saved: [AdCurrency] }>()

const currency = ref(props.settings.currency)
const options = computed(() => [...new Set([...UI_CURRENCIES.filter((c) => c === 'VND' || props.settings.rates[c]), ...props.used, ...(currency.value ? [currency.value] : [])])])

// Viết tỉ giá theo chiều dễ đọc (1 USD = 25.500 VND, không phải 1 VND = 0,000039 USD); lúc lưu mới đổi về chiều máy chủ cần
const rows = computed(() =>
  props.used
    .filter((c) => currency.value && c !== currency.value)
    .map((from) => {
      const auto = autoRate(props.settings.rates, from, currency.value)
      const flip = auto > 0 && auto < 1
      return { from, left: flip ? currency.value : from, right: flip ? from : currency.value, flip, auto: flip ? 1 / auto : auto }
    })
)
const typed = ref<Record<string, number | '' | null>>({})
const tidy = (v: number) => Number(v.toPrecision(10))
watch(
  currency,
  (cur) => {
    typed.value = {}
    if (cur !== props.settings.currency) return // tỉ giá tự nhập chỉ đúng với loại tiền đã lưu
    for (const r of rows.value) {
      const v = props.settings.custom[r.from]
      if (v) typed.value[r.from] = tidy(r.flip ? 1 / v : v)
    }
  },
  { immediate: true }
)

const busy = ref(false)
const error = ref('')
async function save() {
  if (busy.value) return
  const custom: Record<string, number> = {}
  error.value = ''
  for (const r of rows.value) {
    const v = typed.value[r.from]
    if (v === '' || v === null || v === undefined) {
      if (!r.auto) return void (error.value = 'Chưa có tỉ giá tự động. Hãy nhập tỉ giá.')
      continue
    }
    if (!(Number(v) > 0)) return void (error.value = 'Tỉ giá không hợp lệ. Hãy nhập số lớn hơn 0.')
    custom[r.from] = r.flip ? 1 / Number(v) : Number(v)
  }
  busy.value = true
  try {
    emit('saved', await adsApi.saveCurrency(currency.value, custom))
  } catch (e: any) {
    error.value = e?.response?.data?.error || 'Không lưu được. Hãy thử lại.'
  } finally {
    busy.value = false
  }
}
const input = 'rounded-xl border border-slate-200 bg-white px-3 py-2 text-sm disabled:bg-slate-50'
</script>

<template>
  <form class="space-y-4 rounded-2xl border border-slate-200 bg-white p-4" data-testid="currency-panel" @submit.prevent="save">
    <label class="block space-y-1.5 text-sm font-bold">
      <span>Xem số tiền bằng</span>
      <select v-model="currency" class="block w-full max-w-sm font-normal" :class="input" :disabled="readOnly" data-testid="currency-select">
        <option value="">Theo tiền của từng tài khoản</option>
        <option v-for="c in options" :key="c" :value="c" data-i18n="skip">{{ c }} · {{ currencyName(c) }}</option>
      </select>
    </label>

    <div v-if="rows.length" class="space-y-2">
      <div class="text-sm font-bold">Tỉ giá</div>
      <div v-for="r in rows" :key="r.from" class="flex flex-wrap items-center gap-2 text-sm">
        <span class="tabular-nums" data-i18n="skip">1 {{ r.left }} =</span>
        <input v-model.number="typed[r.from]" type="number" min="0" step="any" class="w-40 tabular-nums" :class="input" :disabled="readOnly" :placeholder="r.auto ? rateText(r.auto) : ''" :aria-label="`1 ${r.left} = ? ${r.right}`" :data-testid="`rate-${r.from}`" />
        <span data-i18n="skip">{{ r.right }}</span>
        <span v-if="r.auto" class="text-xs text-slate-600"><span>Tự động:</span> <span data-i18n="skip">{{ rateText(r.auto) }}</span></span>
      </div>
      <p class="text-xs text-slate-600">Để trống thì dùng tỉ giá tự động, cập nhật mỗi ngày.</p>
    </div>
    <p v-else-if="currency" class="text-sm text-slate-600">Các tài khoản đang dùng đúng loại tiền này nên không cần quy đổi.</p>

    <p class="text-xs text-slate-600">Chỉ đổi số tiền khi xem và trong báo cáo Telegram, Zalo. Ngân sách trên nền tảng quảng cáo vẫn theo tiền của tài khoản.</p>
    <p v-if="error" role="alert" class="rounded-xl bg-rose-50 px-4 py-2 text-sm font-semibold text-rose-600" data-testid="currency-error">{{ error }}</p>
    <div class="flex gap-2">
      <button v-if="!readOnly" class="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-4 py-2 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-50" :disabled="busy" data-testid="currency-save"><Loader2 v-if="busy" class="h-4 w-4 animate-spin" /> Lưu</button>
      <button type="button" class="rounded-xl border border-slate-200 px-4 py-2 text-sm font-bold hover:bg-slate-50" @click="emit('close')">Đóng</button>
    </div>
  </form>
</template>
