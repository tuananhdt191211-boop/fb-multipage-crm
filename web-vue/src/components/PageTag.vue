<script setup lang="ts">
// Nhãn màu của một Fanpage (màu cố định theo Page ID, xem lib/pageColor.ts)
import { computed } from 'vue'
import { pageColor, pageInitials } from '../lib/pageColor'

const props = withDefaults(defineProps<{ pageId: string; name: string; size?: 'sm' | 'md' | 'lg' }>(), { size: 'md' })
const color = computed(() => pageColor(props.pageId))
const box = { sm: 'h-5 w-5 rounded text-[10px]', md: 'h-8 w-8 rounded-lg text-xs', lg: 'h-12 w-12 rounded-xl text-sm' }
</script>

<template>
  <span
    class="inline-flex shrink-0 items-center justify-center font-semibold"
    :class="box[size]"
    :style="{ background: color.bg, color: color.fg }"
    :title="name"
    data-i18n="skip"
    aria-hidden="true"
    >{{ pageInitials(name) }}</span
  >
</template>
