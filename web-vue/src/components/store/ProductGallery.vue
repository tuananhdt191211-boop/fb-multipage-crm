<script setup lang="ts">
// Bộ sưu tập ảnh / video của sản phẩm trên web công khai: khung xem lớn + dải ảnh nhỏ, phát video tải lên, YouTube / Vimeo nhúng.
// Kiểu hiển thị theo mẫu trang sản phẩm: thumbs = dải ảnh nhỏ bên dưới / bên trái, hoặc xếp dọc tất cả ảnh (stack);
// ratio = tỉ lệ khung; zoom = bấm ảnh để phóng to toàn màn hình (có mũi tên / phím ← → / Esc).
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { ChevronLeft, ChevronRight, Play, X, ZoomIn } from 'lucide-vue-next'
import { safeImg } from '../../lib/safeUrl'
import { t } from '../../lib/i18n'
import type { ProductMedia } from '../../lib/productMedia'

// focus: ảnh của biến thể đang chọn — bộ sưu tập nhảy tới ảnh đó (chưa có trong bộ sưu tập thì thêm vào đầu)
const props = defineProps<{
  media?: ProductMedia[]
  fallback?: string
  name: string
  accent?: string
  focus?: string
  thumbs?: 'bottom' | 'left' | 'stack'
  ratio?: 'square' | 'portrait' | 'landscape'
  zoom?: boolean
}>()

const index = ref(0)
const items = computed<ProductMedia[]>(() => {
  const base: ProductMedia[] = props.media?.length ? props.media : props.fallback ? [{ type: 'image', url: props.fallback }] : []
  if (props.focus && !base.some((m) => m.type === 'image' && m.url === props.focus)) return [{ type: 'image', url: props.focus }, ...base]
  return base
})
const stack = computed(() => props.thumbs === 'stack')
const ratioClass = computed(() => (props.ratio === 'portrait' ? 'aspect-[4/5]' : props.ratio === 'landscape' ? 'aspect-[4/3]' : 'aspect-square'))

const stackEls = ref<HTMLElement[]>([])
watch(items, () => (index.value = 0))
watch(
  () => props.focus,
  (f) => {
    const i = f ? items.value.findIndex((m) => m.type === 'image' && m.url === f) : -1
    if (i >= 0) {
      index.value = i
      if (stack.value) nextTick(() => stackEls.value[i]?.scrollIntoView({ behavior: 'smooth', block: 'center' }))
    }
  },
  { immediate: true }
)
const current = computed(() => items.value[index.value])

// Chỉ nhúng đúng 2 nguồn đã chuẩn hoá ở máy chủ (phòng thủ lớp hai)
const EMBED_OK = /^https:\/\/(www\.youtube-nocookie\.com\/embed\/[\w-]+|player\.vimeo\.com\/video\/\d+)(\?.*)?$/
const embedSrc = (u: string) => (EMBED_OK.test(u) ? u : '')
const thumb = (m: ProductMedia) => safeImg(m.type === 'image' ? m.url : m.poster)

function go(d: number) {
  const n = items.value.length
  if (n > 1) index.value = (index.value + d + n) % n
}

let touchX = 0
function onTouchStart(e: TouchEvent) {
  touchX = e.changedTouches[0]?.clientX ?? 0
}
function onTouchEnd(e: TouchEvent) {
  const dx = (e.changedTouches[0]?.clientX ?? 0) - touchX
  if (Math.abs(dx) > 50) go(dx < 0 ? 1 : -1)
}

// ---- Phóng to ----
const lightbox = ref(false)
const imageIdx = computed(() => items.value.map((m, i) => (m.type === 'image' && safeImg(m.url) ? i : -1)).filter((i) => i >= 0))
function openZoom(i: number) {
  if (!props.zoom || items.value[i]?.type !== 'image') return
  index.value = i
  lightbox.value = true
}
function zoomStep(d: number) {
  const list = imageIdx.value
  const pos = list.indexOf(index.value)
  if (list.length > 1 && pos >= 0) index.value = list[(pos + d + list.length) % list.length]!
}
function onKey(e: KeyboardEvent) {
  if (!lightbox.value) return
  if (e.key === 'Escape') lightbox.value = false
  else if (e.key === 'ArrowRight') zoomStep(1)
  else if (e.key === 'ArrowLeft') zoomStep(-1)
}
watch(lightbox, (on) => {
  if (on) window.addEventListener('keydown', onKey)
  else window.removeEventListener('keydown', onKey)
  document.body.style.overflow = on ? 'hidden' : ''
})
onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKey)
  document.body.style.overflow = ''
})
</script>

<template>
  <!-- Xếp dọc: mọi ảnh / video nối tiếp nhau (hợp trang bán hàng dài) -->
  <div v-if="stack" class="space-y-3" data-testid="gallery-stack">
    <div
      v-for="(m, i) in items"
      :key="m.url + i"
      :ref="(el) => { if (el) stackEls[i] = el as HTMLElement }"
      class="relative overflow-hidden rounded-3xl bg-slate-100"
      :class="[ratioClass, zoom && m.type === 'image' ? 'cursor-zoom-in' : '']"
      @click="openZoom(i)"
    >
      <img v-if="m.type === 'image' && safeImg(m.url)" :src="safeImg(m.url)" :alt="m.alt || name" :loading="i ? 'lazy' : 'eager'" referrerpolicy="no-referrer" class="h-full w-full object-cover" />
      <video v-else-if="m.type === 'video' && safeImg(m.url)" :src="safeImg(m.url)" :poster="safeImg(m.poster) || undefined" controls playsinline preload="metadata" class="h-full w-full bg-black object-contain" />
      <iframe v-else-if="m.type === 'embed' && embedSrc(m.url)" :src="embedSrc(m.url)" :title="name" class="h-full w-full" loading="lazy" allowfullscreen referrerpolicy="strict-origin-when-cross-origin" allow="accelerometer; autoplay; clipboard-write; encrypted-media; gyroscope; picture-in-picture" />
      <slot v-if="i === 0" />
    </div>
    <div v-if="!items.length" class="relative overflow-hidden rounded-3xl bg-slate-100" :class="ratioClass"><slot /></div>
  </div>

  <div v-else class="flex flex-col gap-3" :class="thumbs === 'left' ? '@3xl:flex-row-reverse' : ''" data-testid="gallery">
    <div class="relative min-w-0 overflow-hidden rounded-3xl bg-slate-100" :class="[ratioClass, thumbs === 'left' ? '@3xl:flex-1' : '', zoom && current?.type === 'image' ? 'cursor-zoom-in' : '']" @touchstart.passive="onTouchStart" @touchend.passive="onTouchEnd" @click="openZoom(index)">
      <img v-if="current?.type === 'image' && safeImg(current.url)" :key="current.url" :src="safeImg(current.url)" :alt="current.alt || name" referrerpolicy="no-referrer" class="h-full w-full object-cover" />
      <video
        v-else-if="current?.type === 'video' && safeImg(current.url)"
        :key="current.url"
        :src="safeImg(current.url)"
        :poster="safeImg(current.poster) || undefined"
        controls
        playsinline
        preload="metadata"
        class="h-full w-full bg-black object-contain"
      />
      <iframe
        v-else-if="current?.type === 'embed' && embedSrc(current.url)"
        :key="current.url"
        :src="embedSrc(current.url)"
        :title="name"
        class="h-full w-full"
        loading="lazy"
        allowfullscreen
        referrerpolicy="strict-origin-when-cross-origin"
        allow="accelerometer; autoplay; clipboard-write; encrypted-media; gyroscope; picture-in-picture"
      />
      <slot />
      <span v-if="zoom && current?.type === 'image'" class="pointer-events-none absolute bottom-3 right-3 rounded-full bg-white/85 p-1.5 shadow"><ZoomIn class="h-4 w-4" /></span>
      <template v-if="items.length > 1">
        <button type="button" class="absolute left-3 top-1/2 -translate-y-1/2 rounded-full bg-white/85 p-2 shadow hover:bg-white" :aria-label="t('slide_prev')" @click.stop="go(-1)">
          <ChevronLeft class="h-5 w-5" />
        </button>
        <button type="button" class="absolute right-3 top-1/2 -translate-y-1/2 rounded-full bg-white/85 p-2 shadow hover:bg-white" :aria-label="t('slide_next')" @click.stop="go(1)">
          <ChevronRight class="h-5 w-5" />
        </button>
      </template>
    </div>

    <div v-if="items.length > 1" class="flex gap-2 overflow-x-auto pb-1" :class="thumbs === 'left' ? '@3xl:max-h-[560px] @3xl:flex-col @3xl:overflow-y-auto @3xl:overflow-x-hidden @3xl:pb-0' : ''">
      <button
        v-for="(m, i) in items"
        :key="m.url + i"
        type="button"
        class="relative h-16 w-16 shrink-0 overflow-hidden rounded-xl border-2 bg-slate-100 sm:h-[72px] sm:w-[72px]"
        :style="i === index ? { borderColor: accent || '#059669' } : undefined"
        :class="i === index ? '' : 'border-transparent opacity-70 hover:opacity-100'"
        :aria-label="t('slide_n', { n: i + 1 })"
        @click="index = i"
      >
        <img v-if="thumb(m)" :src="thumb(m)" alt="" loading="lazy" referrerpolicy="no-referrer" class="h-full w-full object-cover" />
        <span v-if="m.type !== 'image'" class="absolute inset-0 flex items-center justify-center bg-black/30 text-white"><Play class="h-5 w-5" /></span>
      </button>
    </div>
  </div>

  <!-- Phóng to toàn màn hình -->
  <Teleport to="body">
    <div v-if="lightbox && current?.type === 'image'" class="fixed inset-0 z-[120] flex items-center justify-center bg-black/90 p-4" data-testid="lightbox" role="dialog" aria-modal="true" @click.self="lightbox = false">
      <img :src="safeImg(current.url)" :alt="current.alt || name" referrerpolicy="no-referrer" class="max-h-full max-w-full object-contain" />
      <button type="button" class="absolute right-4 top-4 rounded-full bg-white/90 p-2 shadow" data-testid="lightbox-close" :aria-label="t('close')" @click="lightbox = false"><X class="h-5 w-5" /></button>
      <template v-if="imageIdx.length > 1">
        <button type="button" class="absolute left-4 top-1/2 -translate-y-1/2 rounded-full bg-white/90 p-2.5 shadow" :aria-label="t('slide_prev')" @click="zoomStep(-1)"><ChevronLeft class="h-6 w-6" /></button>
        <button type="button" class="absolute right-4 top-1/2 -translate-y-1/2 rounded-full bg-white/90 p-2.5 shadow" :aria-label="t('slide_next')" @click="zoomStep(1)"><ChevronRight class="h-6 w-6" /></button>
      </template>
    </div>
  </Teleport>
</template>
