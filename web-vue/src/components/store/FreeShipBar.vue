<script setup lang="ts">
// Thanh tiến độ "mua thêm X để được miễn phí vận chuyển" (giỏ hàng trượt, trang giỏ hàng, trang thanh toán). freeFrom = 0 thì không hiện.
import { computed } from 'vue'
import { Truck } from 'lucide-vue-next'
import { money, t } from '../../lib/i18n'

const props = defineProps<{ subtotal: number; freeFrom: number; accent: string }>()
const missing = computed(() => Math.max(0, props.freeFrom - props.subtotal))
const pct = computed(() => (props.freeFrom > 0 ? Math.min(100, Math.round((props.subtotal / props.freeFrom) * 100)) : 0))
</script>

<template>
  <div v-if="freeFrom > 0" class="space-y-1.5" data-testid="free-ship-bar">
    <div class="flex items-center gap-1.5 text-xs font-semibold" :class="missing > 0 ? 'text-slate-600' : 'text-emerald-700'">
      <Truck class="h-3.5 w-3.5 shrink-0" />
      <span data-testid="free-ship-text">{{ missing > 0 ? t('free_ship_more', { amount: money(missing) }) : t('free_ship_reached') }}</span>
    </div>
    <div class="h-2 overflow-hidden rounded-full bg-slate-200" role="progressbar" :aria-valuenow="pct" aria-valuemin="0" aria-valuemax="100">
      <div class="h-full rounded-full transition-all duration-500" :style="{ width: pct + '%', backgroundColor: missing > 0 ? accent : '#059669' }" data-testid="free-ship-fill" />
    </div>
  </div>
</template>
