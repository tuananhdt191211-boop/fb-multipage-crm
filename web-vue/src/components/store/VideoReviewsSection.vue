<script setup lang="ts">
// Section "Video khách review": video khách hàng dùng thử / trải nghiệm sản phẩm (TikTok, Reels, YouTube, Facebook, file mp4).
// Bấm vào khung mới tải trình phát (trang không nặng khi có nhiều video), mỗi lúc chỉ phát một video.
// Khách chỉ thấy các video có link hợp lệ; trong trình chỉnh sửa thấy đủ cả mục chưa điền / link sai để sửa.
import { computed, ref } from 'vue'
import { ChevronLeft, ChevronRight, Play } from 'lucide-vue-next'
import { t } from '../../lib/i18n'
import { safeImg } from '../../lib/safeUrl'
import { EMBED_OK, aspectClass, videoOf, type VideoReviewItem } from '../../lib/reviews'
import type { StoreBlock } from '../../types/store'

const props = defineProps<{ blk: StoreBlock; accent: string; editable?: boolean; href?: (raw?: string) => string }>()
const d = computed(() => props.blk.data || {})
const layout = computed(() => (d.value.layout === 'grid' ? 'grid' : 'carousel'))
const aspect = computed(() => aspectClass(d.value.ratio))
const vertical = computed(() => !d.value.ratio || d.value.ratio === '9:16')
const showName = computed(() => d.value.show_name !== false)
const showCaption = computed(() => d.value.show_caption !== false)
const heading = computed(() => String(d.value.heading || '').trim() || t('video_reviews_heading'))

interface Tile {
  idx: number
  item: VideoReviewItem
  video: ReturnType<typeof videoOf>
}
const tiles = computed<Tile[]>(() => {
  const arr = (Array.isArray(d.value.items) ? d.value.items : []) as VideoReviewItem[]
  const all = arr.map((item, idx) => ({ idx, item, video: videoOf(item) }))
  return props.editable ? all : all.filter((x) => x.video)
})
const visible = computed(() => props.editable || tiles.value.length > 0)

const playing = ref<number | null>(null)
function play(tile: Tile) {
  if (props.editable || !tile.video) return
  playing.value = tile.idx
}
// Trình phát nhúng: chỉ nhận đúng nhà cung cấp đã biết; YouTube / Vimeo tự phát sau khi bấm
function embedUrl(src: string): string {
  if (!EMBED_OK.test(src)) return ''
  if (/youtube-nocookie\.com|player\.vimeo\.com/.test(src)) return src + (src.includes('?') ? '&' : '?') + 'autoplay=1&rel=0'
  return src
}
const link = (raw?: string) => (props.href ? props.href(raw) : '#')

function scrollTrack(ev: MouseEvent, dir: 1 | -1) {
  const tr = (ev.currentTarget as HTMLElement).closest('[data-video-carousel]')?.querySelector('[data-track]') as HTMLElement | null
  if (tr) tr.scrollBy({ left: dir * tr.clientWidth * 0.85, behavior: 'smooth' })
}
</script>

<template>
  <section v-if="visible" class="py-12 @3xl:py-16" data-testid="video-reviews-section">
    <div class="space-y-2 text-center">
      <slot name="heading" :text="heading">
        <h2 class="text-2xl font-extrabold tracking-tight text-slate-900 @3xl:text-3xl">{{ heading }}</h2>
      </slot>
      <slot name="subtitle" :text="String(d.subtitle || '')">
        <p v-if="d.subtitle" class="text-slate-500">{{ d.subtitle }}</p>
      </slot>
    </div>

    <div data-video-carousel class="mt-8">
      <div v-if="layout === 'carousel' && tiles.length > 2" class="mb-3 flex justify-end gap-2">
        <button type="button" class="flex h-9 w-9 items-center justify-center rounded-full border border-slate-300 bg-white text-slate-700 hover:bg-slate-50" :aria-label="t('prev')" @click.stop="scrollTrack($event, -1)"><ChevronLeft class="h-5 w-5" /></button>
        <button type="button" class="flex h-9 w-9 items-center justify-center rounded-full border border-slate-300 bg-white text-slate-700 hover:bg-slate-50" :aria-label="t('next')" @click.stop="scrollTrack($event, 1)"><ChevronRight class="h-5 w-5" /></button>
      </div>
      <div
        data-track
        :class="
          layout === 'carousel'
            ? 'flex snap-x snap-mandatory gap-4 overflow-x-auto pb-2 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden'
            : vertical
              ? 'grid grid-cols-2 gap-4 @3xl:grid-cols-3 @5xl:grid-cols-4'
              : 'grid grid-cols-1 gap-4 @3xl:grid-cols-2 @5xl:grid-cols-3'
        "
      >
        <figure
          v-for="tile in tiles"
          :key="tile.idx"
          class="flex flex-col gap-2.5"
          :class="layout === 'carousel' ? (vertical ? 'w-[62%] shrink-0 snap-start @3xl:w-[calc(33.333%-11px)] @5xl:w-[calc(25%-12px)]' : 'w-[88%] shrink-0 snap-start @3xl:w-[calc(50%-8px)] @5xl:w-[calc(33.333%-11px)]') : ''"
          data-testid="video-review-tile"
        >
          <div class="relative w-full overflow-hidden rounded-2xl bg-slate-900" :class="aspect">
            <!-- Đang phát -->
            <template v-if="playing === tile.idx && tile.video">
              <video v-if="tile.video.kind === 'file'" :src="tile.video.src" controls autoplay playsinline class="h-full w-full bg-black object-contain" />
              <iframe
                v-else-if="embedUrl(tile.video.src)"
                :src="embedUrl(tile.video.src)"
                class="h-full w-full bg-black"
                allow="autoplay; encrypted-media; picture-in-picture; fullscreen"
                allowfullscreen
                referrerpolicy="strict-origin-when-cross-origin"
                sandbox="allow-scripts allow-same-origin allow-presentation allow-popups"
                :title="tile.item.name || heading"
              />
            </template>
            <!-- Khung chờ bấm -->
            <button v-else-if="tile.video" type="button" class="group absolute inset-0 block h-full w-full" :aria-label="t('video_play')" data-testid="video-review-play" @click="play(tile)">
              <img v-if="safeImg(tile.video.poster)" :src="safeImg(tile.video.poster)" alt="" loading="lazy" referrerpolicy="no-referrer" class="h-full w-full object-cover" />
              <span v-else class="absolute inset-0" :style="{ background: `linear-gradient(160deg, ${accent}, #0f172a)` }" />
              <span class="absolute inset-0 flex items-center justify-center bg-black/20 transition group-hover:bg-black/30">
                <span class="flex h-14 w-14 items-center justify-center rounded-full bg-white/95 shadow-lg"><Play class="ml-0.5 h-6 w-6" :style="{ color: accent }" :fill="accent" /></span>
              </span>
            </button>
            <!-- Chỉ trong trình chỉnh sửa: mục chưa có link / link không hỗ trợ -->
            <div v-else data-i18n="on" class="absolute inset-0 flex items-center justify-center p-4 text-center text-xs text-slate-300">
              {{ tile.item.url ? 'Link video chưa hỗ trợ (dùng YouTube, TikTok, Facebook, Instagram, Vimeo hoặc file .mp4).' : 'Chưa có video — dán link ở cột cài đặt bên phải.' }}
            </div>
          </div>
          <figcaption v-if="(showName && tile.item.name) || (showCaption && tile.item.caption) || (tile.item.link && tile.item.link_label)" class="space-y-1 px-1">
            <div v-if="showName && tile.item.name" class="text-sm font-bold text-slate-900">{{ tile.item.name }}</div>
            <p v-if="showCaption && tile.item.caption" class="text-sm leading-snug text-slate-600">{{ tile.item.caption }}</p>
            <a
              v-if="tile.item.link && tile.item.link_label"
              :href="link(tile.item.link)"
              class="inline-block text-sm font-bold hover:underline"
              :style="{ color: accent }"
              @click="editable && $event.preventDefault()"
            >{{ tile.item.link_label }} →</a>
          </figcaption>
        </figure>
      </div>
    </div>
  </section>
</template>
