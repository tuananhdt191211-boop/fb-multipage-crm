<script setup lang="ts">
// Hàng 5 ngôi sao (hỗ trợ số lẻ, vd. 4.7): lớp xám bên dưới, lớp vàng phía trên cắt theo phần trăm.
import { computed } from 'vue'
import { t } from '../../lib/i18n'

const props = defineProps<{ value: number }>()
const pct = computed(() => Math.max(0, Math.min(100, (Number(props.value) / 5) * 100)))
</script>

<template>
  <span class="relative inline-block whitespace-nowrap leading-none tracking-[0.08em]" role="img" :aria-label="t('reviews_rating_aria', { n: Math.round(value * 10) / 10 })">
    <span class="text-slate-300" aria-hidden="true">★★★★★</span>
    <span class="absolute inset-y-0 left-0 overflow-hidden text-amber-400" :style="{ width: pct + '%' }" aria-hidden="true">★★★★★</span>
  </span>
</template>
