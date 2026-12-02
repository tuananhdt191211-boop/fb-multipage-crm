<script setup lang="ts">
// Section "Đánh giá sản phẩm": điểm trung bình + phân bố số sao, lọc (ảnh / số sao), sắp xếp, phân trang "Xem thêm",
// ảnh & video khách gửi kèm (bấm để xem lớn). Đánh giá là dữ liệu sống: lấy từ máy chủ, không nằm trong bản nháp của trang.
//   - Trang sản phẩm (source = auto): đánh giá của sản phẩm đang xem; trang khác: cả cửa hàng (kèm tên sản phẩm).
//   - Trong trình chỉnh sửa (editable + siteId): đọc đánh giá thật bằng API quản lý nên xem trước được cả khi chưa xuất bản.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ChevronLeft, ChevronRight, Loader2, Play, X } from 'lucide-vue-next'
import ReviewStars from './ReviewStars.vue'
import { locale, t } from '../../lib/i18n'
import { safeImg } from '../../lib/safeUrl'
import {
  EMBED_OK,
  emptySummary,
  loadPublicReviews,
  publicSourceNames,
  reviewApi,
  type PublicReview,
  type ReviewFilter,
  type ReviewMedia,
  type ReviewSort,
  type ReviewSummary
} from '../../lib/reviews'
import type { PublicProduct, StoreBlock } from '../../types/store'

const props = defineProps<{ blk: StoreBlock; product: PublicProduct | null; accent: string; siteSlug?: string; siteId?: number; editable?: boolean }>()
const d = computed(() => props.blk.data || {})

const pid = computed(() => {
  if (d.value.source === 'site') return 0
  if (d.value.source === 'product') return Number(d.value.product_id) || 0
  return props.product?.id || 0 // auto
})
const perPage = computed(() => [6, 10, 20].includes(Number(d.value.per_page)) ? Number(d.value.per_page) : 6)
const layout = computed(() => (d.value.layout === 'grid' || d.value.layout === 'carousel' ? (d.value.layout as string) : 'list'))
const heading = computed(() => String(d.value.heading || '').trim() || t('reviews_heading'))
const showSummary = computed(() => d.value.show_summary !== false)
const showFilters = computed(() => d.value.show_filters !== false)
const showMedia = computed(() => d.value.show_media !== false)
const showVariant = computed(() => d.value.show_variant !== false)
const showSource = computed(() => d.value.show_source !== false)
const showProduct = computed(() => d.value.show_product !== false && pid.value === 0)

const summary = ref<ReviewSummary>(emptySummary())
const reviews = ref<PublicReview[]>([])
const total = ref(0)
const page = ref(1)
const loading = ref(false)
const failed = ref(false)
const loaded = ref(false)
const filter = ref<ReviewFilter>('all')
const sort = ref<ReviewSort>((['newest', 'top'] as string[]).includes(String(d.value.sort)) ? (d.value.sort as ReviewSort) : 'featured')

let seq = 0
async function fetchPage(p: number) {
  const my = ++seq
  loading.value = true
  failed.value = false
  try {
    let res: { summary: ReviewSummary; reviews: PublicReview[]; total: number }
    if (props.editable) {
      if (!props.siteId) {
        res = { summary: emptySummary(), reviews: [], total: 0 }
      } else {
        const r = await reviewApi.list(props.siteId, { status: 'visible', product_id: pid.value > 0 ? pid.value : undefined, page: p, limit: perPage.value })
        res = {
          summary: r.stats,
          total: r.total,
          reviews: r.reviews.map((x) => ({
            id: x.id, name: x.author_name, country: x.country, rating: x.rating, title: x.title, body: x.body, variant: x.variant, media: x.media,
            source: x.source, date: x.reviewed_at, featured: x.is_featured, product_id: x.product_id, product_name: x.product_name
          }))
        }
      }
    } else if (props.siteSlug) {
      const r = await loadPublicReviews(props.siteSlug, { pid: pid.value || undefined, page: p, limit: perPage.value, filter: filter.value, sort: sort.value })
      res = r
    } else {
      res = { summary: emptySummary(), reviews: [], total: 0 }
    }
    if (my !== seq) return // đã có yêu cầu mới hơn
    summary.value = res.summary
    total.value = res.total
    reviews.value = p === 1 ? res.reviews : [...reviews.value, ...res.reviews]
    page.value = p
    loaded.value = true
  } catch {
    if (my === seq) failed.value = true
  } finally {
    if (my === seq) loading.value = false
  }
}

function reload() {
  void fetchPage(1)
}
// Đổi bộ lọc / sắp xếp / sản phẩm / số đánh giá mỗi trang → tải lại từ trang đầu
watch([pid, perPage, filter, sort, () => props.siteSlug, () => props.siteId], reload)
// Chủ shop đổi kiểu sắp xếp mặc định trong cài đặt section
watch(
  () => d.value.sort,
  (s) => {
    if (s === 'newest' || s === 'top' || s === 'featured') sort.value = s
  }
)
onMounted(reload)

const canMore = computed(() => !props.editable && reviews.value.length < total.value)
const hasAny = computed(() => summary.value.count > 0)
// Công khai: không có đánh giá nào thì ẩn hẳn section (không để khoảng trống). Trình chỉnh sửa luôn hiện để còn cấu hình.
const visible = computed(() => props.editable || hasAny.value)

const filterChips = computed(() => {
  const s = summary.value
  const chips: { key: ReviewFilter; label: string; n: number }[] = [{ key: 'all', label: t('reviews_filter_all'), n: s.count }]
  if (s.with_media > 0) chips.push({ key: 'photo', label: t('reviews_filter_photo'), n: s.with_media })
  for (let star = 5; star >= 1; star--) {
    const n = s.dist[star - 1] || 0
    if (n > 0) chips.push({ key: String(star) as ReviewFilter, label: t('reviews_filter_star', { n: star }), n })
  }
  return chips
})
function pickFilter(k: ReviewFilter) {
  if (!props.editable) filter.value = filter.value === k ? 'all' : k
}
const bars = computed(() =>
  [5, 4, 3, 2, 1].map((star) => {
    const n = summary.value.dist[star - 1] || 0
    return { star, n, pct: summary.value.count ? Math.round((n / summary.value.count) * 100) : 0 }
  })
)

function initial(name: string) {
  const n = (name || '').trim()
  return n ? Array.from(n)[0]!.toUpperCase() : '★'
}
function fmtDate(s: string) {
  const dt = new Date(`${(s || '').slice(0, 10)}T00:00:00`)
  return isNaN(dt.getTime()) ? '' : dt.toLocaleDateString(locale.tag, { year: 'numeric', month: 'short', day: 'numeric' })
}
const sourceName = (s: string) => publicSourceNames[s] || ''

// ----------------------------------------------------------------- Xem ảnh / video khách gửi
const viewer = ref<{ items: ReviewMedia[]; i: number } | null>(null)
const cur = computed(() => (viewer.value ? viewer.value.items[viewer.value.i] : undefined))
function openMedia(items: ReviewMedia[], i: number) {
  viewer.value = { items, i }
}
function step(dir: number) {
  const v = viewer.value
  if (v && v.items.length > 1) v.i = (v.i + dir + v.items.length) % v.items.length
}
function onKey(e: KeyboardEvent) {
  if (!viewer.value) return
  if (e.key === 'Escape') viewer.value = null
  else if (e.key === 'ArrowLeft') step(-1)
  else if (e.key === 'ArrowRight') step(1)
}
onMounted(() => window.addEventListener('keydown', onKey))
onBeforeUnmount(() => window.removeEventListener('keydown', onKey))
const thumbOf = (m: ReviewMedia) => safeImg(m.type === 'image' ? m.url : m.poster || '')
const embedOf = (u: string) => (EMBED_OK.test(u) ? u : '')

function scrollTrack(ev: MouseEvent, dir: 1 | -1) {
  const tr = (ev.currentTarget as HTMLElement).closest('[data-reviews-carousel]')?.querySelector('[data-track]') as HTMLElement | null
  if (tr) tr.scrollBy({ left: dir * tr.clientWidth * 0.85, behavior: 'smooth' })
}
</script>

<template>
  <section v-if="visible" class="py-12 @3xl:py-16" data-testid="reviews-section">
    <!-- Tiêu đề do StoreRenderer cấp (sửa chữ ngay trên trang); không cấp thì dùng tiêu đề thường -->
    <slot name="heading" :text="heading">
      <h2 class="text-2xl font-extrabold tracking-tight text-slate-900 @3xl:text-3xl">{{ heading }}</h2>
    </slot>

    <!-- Chưa có đánh giá (chỉ trong trình chỉnh sửa) -->
    <div v-if="!hasAny && !loading" data-i18n="on" class="mt-6 rounded-2xl border-2 border-dashed border-slate-300 p-8 text-center text-sm text-slate-500">
      <template v-if="failed">Không tải được đánh giá để xem trước.</template>
      <template v-else-if="!siteId">Lưu website để xem trước đánh giá.</template>
      <template v-else>
        <p class="font-semibold text-slate-700">{{ pid ? 'Sản phẩm này chưa có đánh giá nào đang hiện.' : 'Cửa hàng chưa có đánh giá nào đang hiện.' }}</p>
        <p class="mt-1 text-xs">Khách chỉ thấy section này khi có ít nhất một đánh giá. Thêm tay hoặc nhập từ AliExpress / 1688 ở trang Đánh giá.</p>
        <a :href="`/sites/${siteId}/reviews`" target="_blank" rel="noopener" class="mt-3 inline-block rounded-xl bg-indigo-600 px-4 py-2 text-xs font-bold text-white hover:bg-indigo-700">Mở trang Đánh giá</a>
      </template>
    </div>

    <template v-else>
      <!-- Tổng quan: điểm trung bình + phân bố số sao -->
      <div v-if="showSummary && hasAny" class="mt-6 grid gap-6 rounded-2xl bg-slate-50 p-5 @3xl:grid-cols-[220px_1fr] @3xl:p-6" data-testid="reviews-summary">
        <div class="flex flex-col items-center justify-center text-center">
          <div class="text-5xl font-extrabold text-slate-900">{{ summary.avg.toFixed(1) }}</div>
          <ReviewStars :value="summary.avg" class="mt-2 text-xl" />
          <div class="mt-1 text-sm text-slate-500">{{ t('reviews_count', { n: summary.count }) }}</div>
        </div>
        <div class="space-y-1.5 self-center">
          <button
            v-for="b in bars"
            :key="b.star"
            type="button"
            class="flex w-full items-center gap-3 text-sm"
            :class="editable ? 'cursor-default' : 'hover:opacity-80'"
            :disabled="!b.n"
            @click="pickFilter(String(b.star) as ReviewFilter)"
          >
            <span class="w-12 shrink-0 text-right text-slate-600">{{ t('reviews_filter_star', { n: b.star }) }}</span>
            <span class="h-2 flex-1 overflow-hidden rounded-full bg-slate-200"><span class="block h-full rounded-full bg-amber-400" :style="{ width: b.pct + '%' }" /></span>
            <span class="w-8 shrink-0 text-left tabular-nums text-slate-500">{{ b.n }}</span>
          </button>
        </div>
      </div>

      <!-- Lọc + sắp xếp -->
      <div v-if="showFilters && hasAny" class="mt-5 flex flex-wrap items-center gap-2" data-testid="reviews-filters">
        <button
          v-for="c in filterChips"
          :key="c.key"
          type="button"
          class="rounded-full border px-3 py-1.5 text-xs font-semibold transition"
          :class="filter === c.key ? 'text-white' : 'border-slate-300 bg-white text-slate-700 hover:border-slate-400'"
          :style="filter === c.key ? { backgroundColor: accent, borderColor: accent } : undefined"
          :data-testid="'reviews-filter-' + c.key"
          @click="pickFilter(c.key)"
        >
          {{ c.label }} <span class="opacity-70">({{ c.n }})</span>
        </button>
        <select
          v-model="sort"
          :disabled="editable"
          class="ml-auto rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs text-slate-700"
          data-testid="reviews-sort"
        >
          <option value="featured">{{ t('reviews_sort_featured') }}</option>
          <option value="newest">{{ t('reviews_sort_newest') }}</option>
          <option value="top">{{ t('reviews_sort_top') }}</option>
        </select>
      </div>

      <!-- Danh sách -->
      <div :class="layout === 'carousel' ? 'relative' : ''" data-reviews-carousel class="mt-5">
        <div v-if="layout === 'carousel' && reviews.length > 1" class="mb-3 flex justify-end gap-2">
          <button type="button" class="flex h-9 w-9 items-center justify-center rounded-full border border-slate-300 bg-white text-slate-700 hover:bg-slate-50" :aria-label="t('prev')" @click.stop="scrollTrack($event, -1)"><ChevronLeft class="h-5 w-5" /></button>
          <button type="button" class="flex h-9 w-9 items-center justify-center rounded-full border border-slate-300 bg-white text-slate-700 hover:bg-slate-50" :aria-label="t('next')" @click.stop="scrollTrack($event, 1)"><ChevronRight class="h-5 w-5" /></button>
        </div>
        <div
          data-track
          :class="
            layout === 'carousel'
              ? 'flex snap-x snap-mandatory gap-4 overflow-x-auto pb-2 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden'
              : layout === 'grid'
                ? 'grid grid-cols-1 gap-4 @3xl:grid-cols-2 @5xl:grid-cols-3'
                : 'divide-y divide-slate-200 rounded-2xl border border-slate-200 bg-white'
          "
        >
          <article
            v-for="r in reviews"
            :key="r.id"
            class="flex flex-col gap-2.5 p-5"
            :class="
              layout === 'carousel'
                ? 'w-[88%] shrink-0 snap-start rounded-2xl border border-slate-200 bg-white @3xl:w-[calc(50%-8px)] @5xl:w-[calc(33.333%-11px)]'
                : layout === 'grid'
                  ? 'rounded-2xl border border-slate-200 bg-white'
                  : ''
            "
            data-testid="review-card"
          >
            <header class="flex items-center gap-3">
              <span class="flex h-10 w-10 shrink-0 items-center justify-center rounded-full text-sm font-bold text-white" :style="{ backgroundColor: accent }">{{ initial(r.name) }}</span>
              <div class="min-w-0">
                <div class="truncate text-sm font-bold text-slate-900">{{ r.name }}<span v-if="r.country" class="ml-1.5 text-xs font-medium text-slate-400">· {{ r.country }}</span></div>
                <div class="text-xs text-slate-400">{{ fmtDate(r.date) }}</div>
              </div>
              <span v-if="r.featured" class="ml-auto shrink-0 rounded-full bg-amber-50 px-2 py-0.5 text-[10px] font-bold text-amber-700">{{ t('reviews_featured') }}</span>
            </header>
            <ReviewStars :value="r.rating" class="text-base" />
            <h3 v-if="r.title" class="text-[15px] font-bold text-slate-900">{{ r.title }}</h3>
            <p v-if="r.body" class="whitespace-pre-line break-words text-[15px] leading-relaxed text-slate-700">{{ r.body }}</p>
            <div v-if="showMedia && r.media.length" class="flex flex-wrap gap-2">
              <button
                v-for="(m, mi) in r.media"
                :key="mi"
                type="button"
                class="relative h-20 w-20 overflow-hidden rounded-lg bg-slate-900/90 ring-1 ring-slate-900/10"
                data-testid="review-media"
                @click.stop="openMedia(r.media, mi)"
              >
                <img v-if="thumbOf(m)" :src="thumbOf(m)" alt="" loading="lazy" referrerpolicy="no-referrer" class="h-full w-full object-cover" />
                <span v-if="m.type !== 'image'" class="absolute inset-0 flex items-center justify-center bg-black/30 text-white"><Play class="h-6 w-6 fill-white" /></span>
              </button>
            </div>
            <div class="mt-auto space-y-0.5 pt-1 text-xs text-slate-500">
              <div v-if="showVariant && r.variant">{{ t('reviews_variant', { variant: r.variant }) }}</div>
              <div v-if="showProduct && r.product_name">{{ t('reviews_product', { name: r.product_name }) }}</div>
              <div v-if="showSource && sourceName(r.source)" class="text-slate-400">{{ t('reviews_from', { source: sourceName(r.source) }) }}</div>
            </div>
          </article>
        </div>
      </div>

      <p v-if="failed" class="mt-4 text-center text-sm text-rose-600">{{ t('reviews_failed') }}</p>
      <div v-if="canMore || (loading && loaded)" class="mt-6 text-center">
        <button
          type="button"
          class="inline-flex items-center gap-2 rounded-full border border-slate-300 bg-white px-6 py-2.5 text-sm font-bold text-slate-800 hover:bg-slate-50 disabled:opacity-60"
          :disabled="loading"
          data-testid="reviews-more"
          @click="fetchPage(page + 1)"
        >
          <Loader2 v-if="loading" class="h-4 w-4 animate-spin" />{{ t('reviews_more') }}
        </button>
      </div>
      <div v-if="loading && !loaded" class="mt-6 flex items-center justify-center gap-2 text-sm text-slate-500"><Loader2 class="h-4 w-4 animate-spin" />{{ t('reviews_loading') }}</div>
    </template>

    <!-- Xem lớn ảnh / video của khách -->
    <Teleport to="body">
      <div v-if="viewer && cur" class="fixed inset-0 z-[100] flex items-center justify-center bg-black/85 p-4" role="dialog" aria-modal="true" data-testid="review-viewer" @click.self="viewer = null">
        <button type="button" class="absolute right-4 top-4 rounded-full bg-white/15 p-2 text-white hover:bg-white/25" :aria-label="t('close')" @click="viewer = null"><X class="h-6 w-6" /></button>
        <button v-if="viewer.items.length > 1" type="button" class="absolute left-3 rounded-full bg-white/15 p-2 text-white hover:bg-white/25" :aria-label="t('prev')" @click="step(-1)"><ChevronLeft class="h-6 w-6" /></button>
        <button v-if="viewer.items.length > 1" type="button" class="absolute right-3 rounded-full bg-white/15 p-2 text-white hover:bg-white/25" :aria-label="t('next')" @click="step(1)"><ChevronRight class="h-6 w-6" /></button>
        <img v-if="cur.type === 'image'" :src="safeImg(cur.url)" alt="" referrerpolicy="no-referrer" class="max-h-[88vh] max-w-full rounded-lg object-contain" />
        <video v-else-if="cur.type === 'video'" :key="cur.url" :src="cur.url" controls autoplay playsinline class="max-h-[88vh] max-w-full rounded-lg bg-black" />
        <iframe
          v-else-if="embedOf(cur.url)"
          :key="cur.url"
          :src="embedOf(cur.url)"
          class="h-[80vh] w-full max-w-md rounded-lg bg-black"
          allow="autoplay; encrypted-media; picture-in-picture; fullscreen"
          allowfullscreen
          referrerpolicy="strict-origin-when-cross-origin"
          sandbox="allow-scripts allow-same-origin allow-presentation allow-popups"
        />
      </div>
    </Teleport>
  </section>
</template>
