<script setup lang="ts">
// Section "Thông tin sản phẩm" của MẪU TRANG SẢN PHẨM: ảnh / video, tên, giá, phân loại (Màu / Size... dạng nút, ô màu hoặc danh sách thả),
// số lượng, thêm vào giỏ / mua ngay, cam kết, bảng size, thanh mua cố định trên điện thoại.
// Dùng cả ở web công khai (có giỏ hàng) và ở trình chỉnh sửa (xem thử: bấm chọn được nhưng không thêm giỏ).
//
// Bố cục bên trong section kéo thả được (chỉ trong trình chỉnh sửa): mỗi phần (tên, giá, phân loại, nút mua, mô tả...) là một khối có tay cầm;
// kéo để đổi thứ tự, hoặc kéo sang cột ảnh để đặt BÊN DƯỚI ẢNH (vd. mô tả dưới ảnh). Kéo ảnh sang cột kia = đổi bên ảnh / thông tin.
// Thứ tự lưu ở data.info_order / data.gallery_order (lib/productCtx.ts › productPartLayout); thay đổi gửi lên bằng sự kiện `patch`.
// Trên điện thoại (một cột) thứ tự là: ảnh → cột thông tin → các phần đặt dưới ảnh.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ArrowLeftRight, ChevronRight, Eye, EyeOff, GripVertical, Minus, Plus, Ruler, ShieldCheck, ShoppingBag, Truck, X } from 'lucide-vue-next'
import ProductGallery from './ProductGallery.vue'
import ReviewStars from './ReviewStars.vue'
import StoreIcon from './StoreIcon.vue'
import { money, t } from '../../lib/i18n'
import { storePath } from '../../lib/storeHost'
import { useCart } from '../../lib/cart'
import { toRichHtml } from '../../lib/richHtml'
import { findVariant, pickValue, valueState } from '../../lib/variants'
import { isColorGroup, partOn, PRODUCT_PARTS, productPartLayout, swatchOf } from '../../lib/productCtx'
import { safeImg } from '../../lib/safeUrl'
import type { PublicProduct, StoreBlock } from '../../types/store'

// rawProduct: bản CHƯA dịch (giỏ hàng lưu chữ gốc của tên và phân loại, khi hiển thị mới dịch theo ngôn ngữ khách chọn)
const props = defineProps<{ blk: StoreBlock; product: PublicProduct | null; rawProduct?: PublicProduct | null; accent: string; siteSlug?: string; editable?: boolean }>()
const emit = defineEmits<{ (e: 'patch', data: Record<string, unknown>): void }>()

const router = useRouter()
const d = computed(() => props.blk.data || {})
const on = (k: string, def = true) => (d.value[k] === undefined ? def : d.value[k] !== false)

const p = computed(() => props.product)
const options = computed(() => p.value?.options || [])
const variants = computed(() => p.value?.variants || [])
const hasVariants = computed(() => options.value.length > 0 && variants.value.length > 0)
const variantId = ref(0)
const variant = computed(() => (hasVariants.value ? variants.value.find((v) => v.id === variantId.value) : undefined))
const selection = computed(() => variant.value?.option_values || [])
watch(
  variants,
  (vs) => {
    if (vs.length && !vs.some((v) => v.id === variantId.value)) variantId.value = (vs.find((v) => v.in_stock) || vs[0])!.id
  },
  { immediate: true }
)
function choose(i: number, val: string) {
  const next = findVariant(variants.value, pickValue(variants.value, selection.value, i, val))
  if (next) variantId.value = next.id
}

const qty = ref(1)
// Đổi sang sản phẩm khác: về số lượng 1. KHÔNG đặt lại variantId ở đây — bộ theo dõi `variants` phía trên tự chọn biến thể mặc định
// cho sản phẩm mới (nếu đặt lại ở đây, nó chạy SAU và làm mất lựa chọn mặc định)
watch(
  () => p.value?.id,
  () => {
    qty.value = 1
  }
)

const unitPrice = computed(() => variant.value?.price ?? p.value?.price ?? 0)
const unitCompare = computed(() => (variant.value ? variant.value.compare_price : p.value?.compare_price) || 0)
const inStock = computed(() => (variant.value ? variant.value.in_stock : !!p.value?.in_stock))
const skuShown = computed(() => variant.value?.sku || p.value?.sku || '')
const discount = computed(() => (unitCompare.value > unitPrice.value ? Math.round((1 - unitPrice.value / unitCompare.value) * 100) : 0))
const descriptionHtml = computed(() => toRichHtml(p.value?.description || ''))
const summary = computed(() => (p.value?.summary || '').trim())

// ---- Hiển thị phân loại ----
const colorSwatches = computed(() => on('color_swatches'))
const asSelect = computed(() => d.value.option_style === 'dropdown')
const swatch = (gi: number, val: string) => (colorSwatches.value && isColorGroup(options.value[gi]?.name || '') ? swatchOf(variants.value, gi, val) : null)
const state = (gi: number, val: string) => valueState(variants.value, selection.value, gi, val)

// ---- Cam kết ----
const trustMode = computed<'default' | 'custom' | 'none'>(() => (d.value.trust_mode === 'custom' ? 'custom' : d.value.trust_mode === 'none' ? 'none' : 'default'))
const trustItems = computed<{ icon: string; text: string }[]>(() => (Array.isArray(d.value.trust_items) ? d.value.trust_items.filter((x: any) => String(x?.text || '').trim()) : []))

// ---- Bảng size ----
const sizeOpen = ref(false)
const sizeBody = computed(() => String(d.value.size_guide_body || '').trim())

// ---- Bộ sưu tập ảnh: giá trị lưu là thumbs_bottom / thumbs_left / stack ----
const galleryThumbs = computed<'bottom' | 'left' | 'stack'>(() => {
  const s = String(d.value.gallery_style || '')
  return s === 'stack' ? 'stack' : s === 'thumbs_left' || s === 'left' ? 'left' : 'bottom'
})

// ---- Bố cục: hai cột (ảnh / thông tin), độ rộng cột ảnh, ảnh dính khi cuộn ----
const layout = computed(() => productPartLayout(d.value))
const galleryRight = computed(() => d.value.layout === 'gallery_right')
// Phần có nội dung để hiện (phần trống như "tóm tắt" khi sản phẩm không có tóm tắt thì khách không thấy khung trống)
function hasContent(k: string): boolean {
  switch (k) {
    case 'rating':
      return !!(p.value?.rating && p.value.rating.count > 0)
    case 'summary':
      return !!summary.value
    case 'options':
      return hasVariants.value
    case 'buy':
      return inStock.value
    case 'trust':
      return trustMode.value === 'default' || (trustMode.value === 'custom' && trustItems.value.length > 0)
    case 'sku':
      return !!skuShown.value
    case 'description':
      return !!descriptionHtml.value
    default:
      return true
  }
}
// Khách: chỉ phần đang bật và có nội dung. Trình chỉnh sửa: mọi phần (phần ẩn hiện mờ để bật lại được)
const shown = (k: string) => (props.editable ? true : partOn(d.value, k) && hasContent(k))
const infoParts = computed(() => layout.value.info.filter(shown))
const galleryParts = computed(() => layout.value.gallery.filter(shown))
// Trình chỉnh sửa luôn có vùng "dưới ảnh" (khung nét đứt) để thấy là kéo phần vào đó được
const hasGalleryParts = computed(() => galleryParts.value.length > 0 || !!props.editable)
const gridCols = computed(() => {
  const w = String(d.value.gallery_width || 'half')
  const wide = (w === 'wide') !== galleryRight.value // cột bên trái rộng hơn?
  if (w === 'half') return '@3xl:grid-cols-2'
  return wide ? '@3xl:grid-cols-[7fr_5fr]' : '@3xl:grid-cols-[5fr_7fr]'
})
const sticky = computed(() => on('gallery_sticky') && !galleryParts.value.length && galleryThumbs.value !== 'stack')

// ---- Giỏ hàng ----
function addToCart(go = false) {
  if (props.editable || !props.siteSlug || !p.value || !inStock.value) return
  if (hasVariants.value && !variant.value) return
  const cart = useCart(props.siteSlug)
  // Giỏ lưu chữ GỐC của tên và phân loại (chưa dịch): khi hiển thị mới dịch theo ngôn ngữ khách đang chọn
  const raw = props.rawProduct && props.rawProduct.id === p.value.id ? props.rawProduct : p.value
  const rawVariant = variant.value ? (raw.variants?.find((v) => v.id === variant.value!.id) ?? variant.value) : undefined
  cart.add(raw, qty.value, rawVariant)
  if (go) {
    cart.state.open = false
    router.push({ name: 'public-checkout', params: { slug: props.siteSlug } })
  }
}

// ---- Thanh mua cố định (điện thoại): hiện khi nút mua chính đã cuộn khỏi màn hình ----
const buyRef = ref<HTMLElement | null>(null)
const buyVisible = ref(true)
let io: IntersectionObserver | null = null
const stickyOn = computed(() => d.value.sticky_mobile === true && !props.editable && inStock.value && !!p.value)
onMounted(() => {
  if (typeof IntersectionObserver === 'undefined') return
  io = new IntersectionObserver((es) => (buyVisible.value = !!es[0]?.isIntersecting), { threshold: 0 })
  watch(buyRef, (el, old) => {
    if (old) io?.unobserve(old)
    if (el) io?.observe(el)
  }, { immediate: true })
})
onBeforeUnmount(() => io?.disconnect())

// ================================================================ Kéo thả bố cục (trình chỉnh sửa)
type Zone = 'info' | 'gallery'
const partLabel = (k: string) => PRODUCT_PARTS.find((x) => x.k === k)?.label || k
const partFlag = (k: string) => PRODUCT_PARTS.find((x) => x.k === k)?.flag
const dragKey = ref<string | null>(null) // phần đang kéo; '__gallery' = khối ảnh
const drop = ref<{ zone: Zone; index: number } | null>(null)
const hoverPart = ref<string | null>(null)

function onPartDragStart(k: string, e: DragEvent) {
  if (!props.editable) return
  e.stopPropagation()
  dragKey.value = k
  if (e.dataTransfer) {
    e.dataTransfer.effectAllowed = 'move'
    e.dataTransfer.setData('application/x-pp-part', k)
    // Hình kéo gọn: một thẻ nhỏ ghi tên phần
    const pill = document.createElement('div')
    pill.textContent = k === '__gallery' ? 'Ảnh sản phẩm' : partLabel(k)
    pill.style.cssText = 'position:fixed;top:-100px;left:-100px;padding:6px 12px;border-radius:9999px;background:#4f46e5;color:#fff;font:600 12px system-ui'
    document.body.appendChild(pill)
    e.dataTransfer.setDragImage(pill, 10, 10)
    setTimeout(() => pill.remove(), 0)
  }
}
function onDragEnd() {
  dragKey.value = null
  drop.value = null
}
// Rê qua một phần: thả phía trên hay phía dưới phần đó
function onPartOver(zone: Zone, index: number, e: DragEvent) {
  if (!dragKey.value || dragKey.value === '__gallery') return
  e.preventDefault()
  e.stopPropagation()
  const r = (e.currentTarget as HTMLElement).getBoundingClientRect()
  drop.value = { zone, index: e.clientY < r.top + r.height / 2 ? index : index + 1 }
}
// Rê vào khoảng trống của một cột: thả vào cuối cột
function onZoneOver(zone: Zone, e: DragEvent) {
  if (!dragKey.value) return
  e.preventDefault()
  e.stopPropagation()
  if (dragKey.value === '__gallery') {
    drop.value = zone === 'info' ? { zone: 'info', index: -1 } : null // thả ảnh vào cột thông tin = đổi bên
    return
  }
  if (!drop.value || drop.value.zone !== zone) drop.value = { zone, index: (zone === 'info' ? infoParts.value : galleryParts.value).length }
}
function onDrop(e: DragEvent) {
  const k = dragKey.value
  const at = drop.value
  onDragEnd()
  if (!k || !at) return
  e.preventDefault()
  e.stopPropagation()
  if (k === '__gallery') {
    emit('patch', { layout: galleryRight.value ? 'gallery_left' : 'gallery_right' })
    return
  }
  // Danh sách đầy đủ (kể cả phần đang ẩn) — vị trí thả tính trên danh sách đang hiển thị
  const lists: Record<Zone, string[]> = { info: [...layout.value.info], gallery: [...layout.value.gallery] }
  const visible = at.zone === 'info' ? infoParts.value : galleryParts.value
  const anchor = visible[at.index] // thả trước phần này (undefined = cuối cột)
  for (const z of ['info', 'gallery'] as Zone[]) lists[z] = lists[z].filter((x) => x !== k)
  const target = lists[at.zone]
  const pos = anchor && anchor !== k ? target.indexOf(anchor) : -1
  if (pos >= 0) target.splice(pos, 0, k)
  else if (anchor === k) {
    // thả lại đúng chỗ cũ: không đổi
    return
  } else target.push(k)
  emit('patch', { info_order: lists.info, gallery_order: lists.gallery })
}
function togglePart(k: string) {
  const f = partFlag(k)
  if (!f) return
  const now = partOn(d.value, k)
  const patch: Record<string, unknown> = { [f]: !now }
  if (k === 'trust' && !now && d.value.trust_mode === 'none') patch.trust_mode = 'default'
  emit('patch', patch)
}
// Chuyển phần sang cột kia (nút bấm, cho ai không quen kéo thả)
function movePart(k: string, from: Zone) {
  const lists: Record<Zone, string[]> = { info: layout.value.info.filter((x) => x !== k), gallery: layout.value.gallery.filter((x) => x !== k) }
  lists[from === 'info' ? 'gallery' : 'info'].push(k)
  emit('patch', { info_order: lists.info, gallery_order: lists.gallery })
}
const dimmed = (k: string) => props.editable && partOn(d.value, k) && !hasContent(k)
const lineAt = (zone: Zone, i: number) => !!dragKey.value && drop.value?.zone === zone && drop.value.index === i
</script>

<template>
  <div v-if="p" data-testid="product-main" @dragend="onDragEnd" @drop="onDrop">
    <nav v-if="on('show_breadcrumb')" class="mb-6 flex items-center gap-1 text-sm text-slate-500">
      <router-link v-if="siteSlug && !editable" :to="storePath(siteSlug)" class="hover:underline">{{ t('home') }}</router-link>
      <span v-else>{{ t('home') }}</span>
      <ChevronRight class="h-4 w-4" />
      <span class="truncate text-slate-800">{{ p.name || t('product') }}</span>
    </nav>

    <div class="grid grid-cols-1 gap-x-14 gap-y-8 @3xl:gap-y-10" :class="gridCols">
      <!-- ===== Ảnh ===== -->
      <div
        class="relative min-w-0 @3xl:row-start-1"
        :class="[galleryRight ? '@3xl:col-start-2' : '@3xl:col-start-1', sticky ? '@3xl:sticky @3xl:top-6 @3xl:self-start' : '', editable ? 'group/gal' : '']"
        data-testid="pm-gallery-col"
        @dragover="onZoneOver('gallery', $event)"
      >
        <div v-if="editable" data-i18n="on" class="absolute left-2 top-2 z-20 flex items-center gap-0.5 rounded-lg bg-slate-900/80 px-1 py-0.5 text-white opacity-0 shadow transition group-hover/gal:opacity-100" @click.stop>
          <span class="flex cursor-grab items-center gap-1 rounded px-1 py-0.5 text-[11px] font-bold hover:bg-white/15" draggable="true" title="Kéo sang cột kia để đổi bên" data-testid="pm-gallery-grip" @dragstart="onPartDragStart('__gallery', $event)" @dragend="onDragEnd">
            <GripVertical class="h-3.5 w-3.5" /> Ảnh sản phẩm
          </span>
          <button type="button" class="rounded p-1 hover:bg-white/15" title="Đổi bên ảnh / thông tin" data-testid="pm-swap" @click="emit('patch', { layout: galleryRight ? 'gallery_left' : 'gallery_right' })"><ArrowLeftRight class="h-3.5 w-3.5" /></button>
        </div>
        <ProductGallery
          :media="p.media"
          :fallback="p.image_url"
          :name="p.name"
          :accent="accent"
          :focus="variant?.image_url"
          :thumbs="galleryThumbs"
          :ratio="(d.gallery_ratio as any) || 'square'"
          :zoom="on('gallery_zoom')"
        >
          <span v-if="discount && on('show_badge')" class="absolute left-4 top-4 rounded-full bg-rose-500 px-3 py-1 text-sm font-bold text-white" :class="editable ? 'top-10' : ''">-{{ discount }}%</span>
        </ProductGallery>
      </div>

      <!-- ===== Hai vùng chứa các phần: cột thông tin và vùng dưới ảnh ===== -->
      <template v-for="zone in (['info', 'gallery'] as const)" :key="zone">
        <div
          v-if="zone === 'info' || hasGalleryParts"
          class="min-w-0 space-y-5"
          :class="[
            zone === 'info'
              ? [galleryRight ? '@3xl:col-start-1' : '@3xl:col-start-2', '@3xl:row-start-1', hasGalleryParts ? '@3xl:row-span-2' : '']
              : [galleryRight ? '@3xl:col-start-2' : '@3xl:col-start-1', '@3xl:row-start-2'],
            editable && dragKey ? 'min-h-[64px] rounded-2xl outline-2 outline-dashed outline-indigo-200' : '',
            editable && dragKey === '__gallery' && zone === 'info' && drop?.zone === 'info' ? 'bg-indigo-50/60 outline-indigo-500' : ''
          ]"
          :data-testid="'pm-zone-' + zone"
          @dragover="onZoneOver(zone, $event)"
        >
          <p
            v-if="editable && zone === 'gallery' && !galleryParts.length"
            data-i18n="on"
            class="rounded-xl border-2 border-dashed px-3 text-center text-xs font-semibold transition-all"
            :class="dragKey && dragKey !== '__gallery' ? 'border-indigo-400 bg-indigo-50 py-5 text-indigo-700' : 'border-slate-200 py-2 text-slate-400'"
          >
            {{ dragKey && dragKey !== '__gallery' ? 'Thả vào đây để đặt bên dưới ảnh' : 'Kéo một phần (vd. Mô tả) vào đây để đặt bên dưới ảnh' }}
          </p>
          <p v-if="editable && dragKey === '__gallery' && zone === 'info'" data-i18n="on" class="rounded-xl bg-indigo-600 px-3 py-2 text-center text-xs font-bold text-white">Thả vào đây để đổi bên ảnh ⇄ thông tin</p>

          <div
            v-for="(k, i) in zone === 'info' ? infoParts : galleryParts"
            :key="k"
            class="relative"
            :class="editable ? ['group/part -mx-2 rounded-xl px-2', hoverPart === k && !dragKey ? 'outline-1 outline-dashed outline-indigo-400' : '', dragKey === k ? 'opacity-30' : '', dimmed(k) ? 'opacity-40' : ''] : ''"
            :data-part="k"
            @mouseenter="editable && (hoverPart = k)"
            @mouseleave="hoverPart === k && (hoverPart = null)"
            @dragover="onPartOver(zone, i, $event)"
          >
            <!-- Vạch báo vị trí thả -->
            <div v-if="lineAt(zone, i)" class="pointer-events-none absolute inset-x-0 -top-3 z-30 h-1 rounded-full bg-indigo-500" data-testid="pm-drop-line" />
            <div v-if="lineAt(zone, i + 1) && i === (zone === 'info' ? infoParts : galleryParts).length - 1" class="pointer-events-none absolute inset-x-0 -bottom-3 z-30 h-1 rounded-full bg-indigo-500" data-testid="pm-drop-line" />

            <!-- Thanh công cụ của phần (trình chỉnh sửa) -->
            <div
              v-if="editable"
              data-i18n="on"
              class="absolute -top-3 right-1 z-20 flex items-center gap-0.5 rounded-lg bg-indigo-600 px-1 py-0.5 text-white shadow transition"
              :class="hoverPart === k && !dragKey ? 'opacity-100' : 'pointer-events-none opacity-0'"
              @click.stop
            >
              <span class="flex cursor-grab items-center gap-1 rounded px-1 py-0.5 text-[11px] font-bold hover:bg-white/15 active:cursor-grabbing" draggable="true" title="Kéo để đổi vị trí" :data-testid="'pm-grip-' + k" @dragstart="onPartDragStart(k, $event)" @dragend="onDragEnd">
                <GripVertical class="h-3.5 w-3.5" /> {{ partLabel(k) }}
              </span>
              <span v-if="!partOn(d, k)" class="rounded bg-white/20 px-1 text-[10px]">Đang ẩn</span>
              <span v-else-if="!hasContent(k)" class="rounded bg-white/20 px-1 text-[10px]" title="Sản phẩm đang xem thử không có nội dung cho phần này nên khách không thấy">Trống</span>
              <button type="button" class="rounded p-1 hover:bg-white/15" :title="zone === 'info' ? 'Đưa xuống dưới ảnh' : 'Đưa sang cột thông tin'" :data-testid="'pm-move-' + k" @click="movePart(k, zone)"><ArrowLeftRight class="h-3 w-3" /></button>
              <button v-if="partFlag(k)" type="button" class="rounded p-1 hover:bg-white/15" :title="partOn(d, k) ? 'Ẩn phần này' : 'Hiện phần này'" :data-testid="'pm-toggle-' + k" @click="togglePart(k)">
                <EyeOff v-if="partOn(d, k)" class="h-3 w-3" /><Eye v-else class="h-3 w-3" />
              </button>
            </div>

            <!-- ===== Nội dung từng phần ===== -->
            <!-- Phần đang ẩn (chỉ trình chỉnh sửa thấy): một nhãn gọn để bật lại hoặc kéo đi chỗ khác -->
            <div v-if="editable && !partOn(d, k)" data-i18n="on" class="flex items-center justify-between gap-2 rounded-xl border border-dashed border-slate-300 px-3 py-2 text-xs text-slate-500" :data-testid="'pm-hidden-' + k">
              <span><b>{{ partLabel(k) }}</b> — đang ẩn với khách</span>
              <button type="button" class="font-bold text-indigo-700 hover:underline" @click.stop="togglePart(k)">Hiện</button>
            </div>
            <h1 v-else-if="k === 'title'" class="text-2xl font-extrabold leading-tight tracking-tight text-slate-900 @3xl:text-3xl">{{ p.name }}</h1>

            <!-- Điểm đánh giá trung bình + số đánh giá; bấm cuộn tới section Đánh giá -->
            <template v-else-if="k === 'rating'">
              <a v-if="p.rating && p.rating.count > 0" href="#reviews" class="flex items-center gap-2 text-sm text-slate-600 hover:underline" data-testid="product-rating">
                <ReviewStars :value="p.rating.avg" class="text-base" />
                <span class="font-semibold">{{ p.rating.avg.toFixed(1) }}</span>
                <span class="text-slate-400">({{ t('reviews_count', { n: p.rating.count }) }})</span>
              </a>
              <div v-else-if="editable" class="flex items-center gap-2 text-sm text-slate-400"><ReviewStars :value="5" class="text-base opacity-40" /> (điểm ★ — hiện khi sản phẩm có đánh giá)</div>
            </template>

            <div v-else-if="k === 'price'" class="flex flex-wrap items-baseline gap-3" data-testid="price">
              <span class="text-3xl font-extrabold" :style="{ color: accent }">{{ money(unitPrice) }}</span>
              <span v-if="discount" class="text-lg text-slate-400 line-through">{{ money(unitCompare) }}</span>
              <span v-if="discount" class="rounded-full bg-rose-50 px-2.5 py-0.5 text-sm font-bold text-rose-600">{{ t('save_amount', { amount: money(unitCompare - unitPrice) }) }}</span>
            </div>

            <p v-else-if="k === 'summary'" class="text-[15px] leading-relaxed text-slate-600" data-testid="summary">{{ summary || (editable ? 'Tóm tắt sản phẩm' : '') }}</p>

            <!-- Phân loại (Màu, Size...) -->
            <template v-else-if="k === 'options'">
              <div v-if="hasVariants" class="space-y-4" data-testid="options">
                <div v-for="(o, gi) in options" :key="o.name + gi" class="space-y-2">
                  <div class="flex items-center justify-between gap-3">
                    <div class="text-sm font-semibold text-slate-600">{{ o.name }}: <span class="text-slate-900">{{ selection[gi] }}</span></div>
                    <button v-if="sizeBody && gi === options.length - 1 && !isColorGroup(o.name)" type="button" class="inline-flex items-center gap-1 text-xs font-semibold underline" :style="{ color: accent }" data-testid="size-guide-open" @click="sizeOpen = true">
                      <Ruler class="h-3.5 w-3.5" /> {{ d.size_guide_title || t('size_guide') }}
                    </button>
                  </div>

                  <select
                    v-if="asSelect"
                    class="w-full rounded-xl border-2 border-slate-200 bg-white px-3.5 py-2.5 text-sm font-semibold text-slate-800"
                    :value="selection[gi]"
                    :data-option="gi"
                    @change="choose(gi, ($event.target as HTMLSelectElement).value)"
                  >
                    <option v-for="val in o.values" :key="val" :value="val">{{ val }}{{ state(gi, val) === 'soldout' ? ' — ' + t('out_of_stock') : '' }}</option>
                  </select>

                  <div v-else class="flex flex-wrap gap-2">
                    <button
                      v-for="val in o.values"
                      :key="val"
                      type="button"
                      :class="[
                        swatch(gi, val) ? 'relative h-10 w-10 overflow-hidden rounded-full border-2 p-0' : 'rounded-xl border-2 px-3.5 py-2 text-sm font-semibold transition',
                        selection[gi] === val ? '' : swatch(gi, val) ? 'border-slate-200 hover:border-slate-400' : 'border-slate-200 text-slate-700 hover:border-slate-400',
                        state(gi, val) === 'soldout' ? (swatch(gi, val) ? 'opacity-40' : 'line-through opacity-50') : '',
                        state(gi, val) === 'missing' ? 'border-dashed opacity-40' : ''
                      ]"
                      :style="selection[gi] === val ? (swatch(gi, val) ? { borderColor: accent, boxShadow: '0 0 0 2px #fff inset' } : { borderColor: accent, color: accent, backgroundColor: accent + '14' }) : undefined"
                      :aria-pressed="selection[gi] === val"
                      :aria-label="val"
                      :title="state(gi, val) === 'soldout' ? t('out_of_stock') : val"
                      :data-option="gi"
                      :data-value="val"
                      :data-swatch="swatch(gi, val) ? (swatch(gi, val)!.image ? 'image' : 'color') : undefined"
                      @click="choose(gi, val)"
                    >
                      <template v-if="swatch(gi, val)">
                        <img v-if="swatch(gi, val)!.image && safeImg(swatch(gi, val)!.image)" :src="safeImg(swatch(gi, val)!.image)" :alt="val" referrerpolicy="no-referrer" class="h-full w-full object-cover" />
                        <span v-else class="block h-full w-full rounded-full" :style="{ backgroundColor: swatch(gi, val)!.color }" />
                        <span v-if="state(gi, val) === 'soldout'" class="absolute inset-0 flex items-center justify-center"><span class="h-px w-full rotate-45 bg-slate-500" /></span>
                      </template>
                      <template v-else>{{ val }}</template>
                    </button>
                  </div>
                </div>
              </div>
              <p v-else-if="editable" class="rounded-xl border border-dashed border-slate-200 px-3 py-2 text-xs text-slate-400">Chọn phân loại (sản phẩm đang xem thử không có Màu / Size)</p>
            </template>

            <p v-else-if="k === 'stock'" class="text-sm font-semibold" :class="inStock ? 'text-emerald-600' : 'text-rose-600'" data-testid="stock">{{ inStock ? t('in_stock') : t('sold_out') }}</p>

            <template v-else-if="k === 'buy'">
              <div v-if="inStock" :ref="(el) => (buyRef = el as HTMLElement | null)" class="space-y-3 pt-1">
                <div v-if="on('show_quantity')" class="flex items-center gap-3">
                  <span class="text-sm font-semibold text-slate-600">{{ t('quantity') }}</span>
                  <div class="flex items-center rounded-full border border-slate-300">
                    <button class="p-2.5" :aria-label="t('decrease')" @click="qty = Math.max(1, qty - 1)"><Minus class="h-4 w-4" /></button>
                    <input v-model.number="qty" type="number" min="1" max="99" class="w-12 bg-transparent text-center font-semibold outline-none [appearance:textfield] [&::-webkit-inner-spin-button]:appearance-none" />
                    <button class="p-2.5" :aria-label="t('increase')" @click="qty = Math.min(99, qty + 1)"><Plus class="h-4 w-4" /></button>
                  </div>
                </div>
                <div class="flex flex-col gap-3 @xl:flex-row">
                  <button class="flex flex-1 items-center justify-center gap-2 rounded-full border-2 py-3.5 text-sm font-bold transition hover:bg-slate-50" :style="{ borderColor: accent, color: accent }" data-testid="add-to-cart" @click="addToCart(false)">
                    <ShoppingBag class="h-4 w-4" /> {{ d.buy_label || t('add_to_cart') }}
                  </button>
                  <button v-if="on('show_buy_now')" class="flex-1 rounded-full py-3.5 text-sm font-bold text-white shadow-lg transition hover:brightness-110" :style="{ backgroundColor: accent }" data-testid="buy-now" @click="addToCart(true)">{{ d.buy_now_label || t('buy_now') }}</button>
                </div>
              </div>
            </template>

            <!-- Cam kết -->
            <template v-else-if="k === 'trust'">
              <div v-if="trustMode === 'custom' && trustItems.length" class="grid grid-cols-1 gap-2 rounded-2xl bg-slate-50 p-4 text-sm text-slate-600 @xl:grid-cols-2" data-testid="trust">
                <span v-for="(it, ti) in trustItems" :key="ti" class="flex items-center gap-2"><StoreIcon :name="it.icon" class="h-4 w-4 shrink-0" :style="{ color: accent }" /> {{ it.text }}</span>
              </div>
              <div v-else-if="trustMode !== 'custom'" class="grid grid-cols-1 gap-2 rounded-2xl bg-slate-50 p-4 text-sm text-slate-600 @xl:grid-cols-2" data-testid="trust">
                <span class="flex items-center gap-2"><Truck class="h-4 w-4" :style="{ color: accent }" /> {{ t('ship_nationwide') }}</span>
                <span class="flex items-center gap-2"><ShieldCheck class="h-4 w-4" :style="{ color: accent }" /> {{ t('check_on_delivery') }}</span>
              </div>
            </template>

            <p v-else-if="k === 'sku'" class="text-xs text-slate-400">SKU: {{ skuShown }}</p>

            <div v-else-if="k === 'description'" class="border-t border-slate-100 pt-5" data-testid="pm-description">
              <h2 class="mb-2 text-base font-bold text-slate-900">{{ t('description') }}</h2>
              <div class="pp-prose" v-html="descriptionHtml" />
            </div>
          </div>

          <div v-if="editable && dragKey && dragKey !== '__gallery' && drop?.zone === zone && drop.index === (zone === 'info' ? infoParts : galleryParts).length && !(zone === 'info' ? infoParts : galleryParts).length" class="h-1 rounded-full bg-indigo-500" data-testid="pm-drop-line" />
        </div>
      </template>
    </div>

    <!-- Thanh mua cố định trên điện thoại -->
    <template v-if="stickyOn">
      <div class="h-20 @3xl:hidden" />
      <div v-show="!buyVisible" class="fixed inset-x-0 bottom-0 z-40 flex items-center gap-3 border-t border-slate-200 bg-white/95 px-4 py-3 shadow-[0_-4px_20px_rgba(0,0,0,0.08)] backdrop-blur @3xl:hidden" data-testid="sticky-bar">
        <div class="min-w-0 flex-1">
          <div class="truncate text-xs text-slate-500">{{ p.name }}</div>
          <div class="font-extrabold" :style="{ color: accent }">{{ money(unitPrice) }}</div>
        </div>
        <button class="shrink-0 rounded-full px-6 py-3 text-sm font-bold text-white shadow-lg" :style="{ backgroundColor: accent }" data-testid="sticky-buy" @click="addToCart(false)">{{ d.buy_label || t('add_to_cart') }}</button>
      </div>
    </template>

    <!-- Bảng size -->
    <Teleport to="body">
      <div v-if="sizeOpen" class="fixed inset-0 z-[110] flex items-center justify-center bg-black/50 p-4" data-testid="size-guide" role="dialog" aria-modal="true" @click.self="sizeOpen = false">
        <div class="max-h-[85vh] w-full max-w-lg overflow-y-auto rounded-2xl bg-white p-6 shadow-2xl">
          <div class="mb-3 flex items-center justify-between gap-3">
            <h3 class="text-lg font-extrabold text-slate-900">{{ d.size_guide_title || t('size_guide') }}</h3>
            <button type="button" class="rounded-full p-1.5 hover:bg-slate-100" :aria-label="t('close')" @click="sizeOpen = false"><X class="h-5 w-5" /></button>
          </div>
          <p class="whitespace-pre-line text-sm leading-relaxed text-slate-700">{{ sizeBody }}</p>
        </div>
      </div>
    </Teleport>
  </div>
</template>
