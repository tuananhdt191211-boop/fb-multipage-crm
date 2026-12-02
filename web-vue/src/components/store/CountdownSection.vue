<script setup lang="ts">
// Section "Đếm ngược flash sale": đồng hồ chạy tới hạn kết thúc THẬT do chủ shop đặt (data.end_at, giờ chuẩn UTC; không có kiểu "hết giờ lại reset").
// Hết giờ: expired_mode = message → hiện dòng "đã kết thúc"; hide → khách không thấy section (trình chỉnh sửa vẫn thấy để sửa).
import { computed, onBeforeUnmount, ref } from 'vue'
import { t } from '../../lib/i18n'
import EditableText from './EditableText.vue'
import type { StoreBlock } from '../../types/store'

const props = defineProps<{ blk: StoreBlock; editable?: boolean; accent: string; href?: string }>()
const emit = defineEmits<{ (e: 'edit', path: (string | number)[], v: string): void }>()

// Đồng hồ chạy mỗi giây (dùng giờ máy khách; hạn là mốc tuyệt đối UTC nên không phụ thuộc múi giờ)
const nowMs = ref(Date.now())
const tick = window.setInterval(() => (nowMs.value = Date.now()), 1000)
onBeforeUnmount(() => clearInterval(tick))
const endMs = computed(() => Date.parse(String(props.blk.data.end_at || '')))
const hasEnd = computed(() => Number.isFinite(endMs.value))
const left = computed(() => (hasEnd.value ? Math.max(0, endMs.value - nowMs.value) : 0))
const ended = computed(() => hasEnd.value && left.value <= 0)
const showDays = computed(() => props.blk.data.show_days !== false)

const units = computed(() => {
  const s = Math.floor(left.value / 1000)
  const list = showDays.value ? [{ k: 'd', v: Math.floor(s / 86400), label: t('cd_days') }] : []
  list.push({ k: 'h', v: showDays.value ? Math.floor((s % 86400) / 3600) : Math.floor(s / 3600), label: t('cd_hours') })
  list.push({ k: 'm', v: Math.floor((s % 3600) / 60), label: t('cd_minutes') })
  list.push({ k: 's', v: s % 60, label: t('cd_seconds') })
  return list
})
const pad = (n: number) => String(n).padStart(2, '0')

// Khách chỉ thấy khi có hạn, và (hết giờ + chế độ ẩn) thì không thấy; người chỉnh sửa luôn thấy
const visible = computed(() => props.editable || (hasEnd.value && !(ended.value && props.blk.data.expired_mode === 'hide')))
const textColor = computed(() => props.blk.data.text_color || '#ffffff')
</script>

<template>
  <section
    v-if="visible"
    class="px-4 py-10 text-center @3xl:py-14"
    :class="editable && ended ? 'opacity-70' : ''"
    :style="{ color: textColor, background: blk.data.style?.bg ? undefined : `linear-gradient(135deg, ${accent} 0%, color-mix(in srgb, ${accent} 65%, black) 100%)` }"
    data-testid="countdown"
  >
    <div class="mx-auto max-w-3xl space-y-4">
      <EditableText tag="h2" :model-value="blk.data.heading" :editable="editable" placeholder="Tiêu đề" class="block text-2xl font-extrabold tracking-tight @3xl:text-4xl" @update:model-value="emit('edit', ['heading'], $event)" />
      <EditableText tag="p" multiline :model-value="blk.data.subtitle" :editable="editable" placeholder="Mô tả" class="block text-base opacity-90 @3xl:text-lg" @update:model-value="emit('edit', ['subtitle'], $event)" />

      <p v-if="!hasEnd" class="inline-block rounded-full bg-white/20 px-4 py-2 text-sm font-semibold" data-testid="countdown-nodeadline">{{ t('cd_no_deadline') }}</p>
      <div v-else-if="ended" class="text-xl font-extrabold" data-testid="countdown-ended">{{ blk.data.expired_text || t('cd_ended') }}</div>
      <div v-else class="flex justify-center gap-2.5 pt-1 @xl:gap-4" role="timer" data-testid="countdown-timer">
        <div v-for="u in units" :key="u.k" class="min-w-[3.6rem] @xl:min-w-[5.2rem]">
          <div class="rounded-2xl bg-white/15 px-2 py-2.5 text-3xl font-extrabold tabular-nums leading-none ring-1 ring-white/20 @xl:py-4 @xl:text-5xl" :data-testid="'cd-' + u.k">{{ pad(u.v) }}</div>
          <div class="mt-1.5 text-[11px] font-semibold uppercase tracking-wider opacity-80 @xl:text-xs">{{ u.label }}</div>
        </div>
      </div>

      <div v-if="(blk.data.button_text || editable) && !ended" class="pt-2">
        <a :href="href || '#'" class="inline-flex items-center justify-center rounded-full bg-white px-7 py-3.5 text-base font-bold shadow-lg transition hover:-translate-y-0.5" :style="{ color: accent }">
          <EditableText :model-value="blk.data.button_text" :editable="editable" placeholder="Chữ trên nút" @update:model-value="emit('edit', ['button_text'], $event)" />
        </a>
      </div>
    </div>
  </section>
</template>
