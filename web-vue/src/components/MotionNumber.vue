<script setup lang="ts">
// Chỉ làm mượt cách hiển thị số; giá trị chính xác luôn có sẵn cho trình đọc màn hình.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'

const props = defineProps<{ value: number; format?: (value: number) => string }>()
const visible = ref(props.value)
const formatted = computed(() => props.format ? props.format(visible.value) : String(Math.round(visible.value)))
const finalText = computed(() => props.format ? props.format(props.value) : String(Math.round(props.value)))
let frame: number | undefined
let preference: MediaQueryList | undefined

function stop() {
  if (frame !== undefined) cancelAnimationFrame(frame)
  frame = undefined
}

function refresh() {
  stop()
  const target = props.value
  if (!preference || preference.matches || !Number.isFinite(target) || !Number.isFinite(visible.value)) {
    visible.value = target
    return
  }
  const start = visible.value
  if (start === target) return
  const since = performance.now()
  const step = (now: number) => {
    const t = Math.min(1, Math.max(0, (now - since) / 420))
    visible.value = t === 1 ? target : start + (target - start) * (1 - (1 - t) ** 3)
    if (t < 1) frame = requestAnimationFrame(step)
    else frame = undefined
  }
  frame = requestAnimationFrame(step)
}

const preferenceChanged = () => { if (preference?.matches) { stop(); visible.value = props.value } }
onMounted(() => {
  preference = window.matchMedia('(prefers-reduced-motion: reduce)')
  preference.addEventListener('change', preferenceChanged)
  if (!preference.matches && Number.isFinite(props.value)) {
    visible.value = 0
    refresh()
  }
})
watch(() => props.value, refresh)
onBeforeUnmount(() => {
  stop()
  preference?.removeEventListener('change', preferenceChanged)
})
</script>
<template>
  <span class="tabular-nums" data-i18n="skip" role="group" :aria-label="finalText"><span aria-hidden="true">{{ formatted }}</span></span>
</template>
