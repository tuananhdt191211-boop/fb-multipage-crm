<script setup lang="ts">
// So sánh các tài khoản quảng cáo trong cùng khoảng ngày. Bấm một dòng để chỉ xem tài khoản đó, bấm lần nữa để bỏ lọc.
import { computed, ref } from 'vue'
import { ChevronDown, ChevronRight, Loader2 } from 'lucide-vue-next'
import { hasMetric, platformBadge, platformName, type AdAccount, type AdMetricCol, type AdMetrics } from '../lib/ads'

interface Row {
  account: AdAccount
  loading: boolean
  error: string
  running: number
  metrics: AdMetrics | null
  currency: string
}
const props = defineProps<{ rows: Row[]; cols: AdMetricCol[] }>()
const filter = defineModel<string>({ required: true })
const open = ref(true)

const sorted = computed(() => [...props.rows].sort((a, b) => (b.metrics?.spend ?? -1) - (a.metrics?.spend ?? -1)))
const picked = (r: Row) => filter.value === String(r.account.id)
const num = 'whitespace-nowrap px-3 py-2.5 text-right tabular-nums'
</script>

<template>
  <section class="space-y-2" data-testid="account-table">
    <button class="inline-flex items-center gap-1.5 text-sm font-extrabold" :aria-expanded="open" @click="open = !open"><component :is="open ? ChevronDown : ChevronRight" class="h-4 w-4" /> So sánh tài khoản</button>
    <div v-if="open" class="overflow-x-auto rounded-2xl border border-slate-200 bg-white">
      <table class="w-full text-xs">
        <thead class="border-b border-slate-200 text-slate-500">
          <tr>
            <th class="px-3 py-2.5 text-left font-bold">Tài khoản</th>
            <th class="px-3 py-2.5 text-right font-bold">Đang bật</th>
            <th v-for="c in cols" :key="c.key" class="min-w-20 px-3 py-2.5 text-right font-bold">{{ c.label }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="r in sorted" :key="r.account.id" class="border-b border-slate-100 last:border-0" :class="picked(r) ? 'bg-emerald-50' : 'hover:bg-slate-50'" :data-testid="`compare-${r.account.id}`">
            <td class="min-w-52 px-3 py-2.5">
              <button class="flex flex-wrap items-center gap-1.5 text-left" :aria-pressed="picked(r)" :title="picked(r) ? 'Xem lại mọi tài khoản' : 'Chỉ xem tài khoản này'" @click="filter = picked(r) ? '' : String(r.account.id)">
                <span class="rounded-full px-2 py-0.5 text-[10px] font-bold" :class="platformBadge(r.account.platform)" data-i18n="skip">{{ platformName(r.account.platform) }}</span>
                <span class="break-words text-[13px] font-bold underline-offset-2 hover:underline" data-i18n="skip">{{ r.account.name }}</span>
              </button>
            </td>
            <td v-if="r.error" :colspan="cols.length + 1" class="px-3 py-2.5 text-right font-semibold text-amber-800">Không tải được số liệu quảng cáo.</td>
            <td v-else-if="!r.metrics" :colspan="cols.length + 1" class="px-3 py-2.5 text-right"><Loader2 class="ml-auto h-3.5 w-3.5 animate-spin text-slate-400" /></td>
            <template v-else>
              <td :class="num" data-i18n="skip">{{ r.running }}</td>
              <td v-for="c in cols" :key="c.key" :class="[num, c.key === 'spend' && 'font-bold']" data-i18n="skip">{{ hasMetric(c, r.account.platform) ? c.show(r.metrics, r.currency) : '—' }}</td>
            </template>
          </tr>
        </tbody>
      </table>
    </div>
  </section>
</template>
