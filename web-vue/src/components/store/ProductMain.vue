<script setup lang="ts">
// Section "Thông tin sản phẩm" của MẪU TRANG SẢN PHẨM: ảnh / video, tên, giá, phân loại (Màu / Size... dạng nút, ô màu hoặc danh sách thả),
// số lượng, thêm vào giỏ / mua ngay, cam kết, bảng size, thanh mua cố định trên điện thoại.
// Dùng cả ở web công khai (có giỏ hàng) và ở trình chỉnh sửa (xem thử: bấm chọn được nhưng không thêm giỏ).
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ChevronRight, Minus, Plus, Ruler, ShieldCheck, ShoppingBag, Truck, X } from 'lucide-vue-next'
import ProductGallery from './ProductGallery.vue'
import ReviewStars from './ReviewStars.vue'
import StoreIcon from './StoreIcon.vue'
import { money, t } from '../../lib/i18n'
import { storePath } from '../../lib/storeHost'
import { useCart } from '../../lib/cart'
import { toRichHtml } from '../../lib/richHtml'
import { findVariant, pickValue, valueState } from '../../lib/variants'
import { isColorGroup, swatchOf } from '../../lib/productCtx'
import { safeImg } from '../../lib/safeUrl'
import type { PublicProduct, StoreBlock } from '../../types/store'

// rawProduct: bản CHƯA dịch (giỏ hàng lưu chữ gốc của tên và phân loại, khi hiển thị mới dịch theo ngôn ngữ khách chọn)
const props = defineProps<{ blk: StoreBlock; product: PublicProduct | null; rawProduct?: PublicProduct | null; accent: string; siteSlug?: string; editable?: boolean }>()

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
</script>

<template>
  <div v-if="p" data-testid="product-main">
    <nav v-if="on('show_breadcrumb')" class="mb-6 flex items-center gap-1 text-sm text-slate-500">
      <router-link v-if="siteSlug && !editable" :to="storePath(siteSlug)" class="hover:underline">{{ t('home') }}</router-link>
      <span v-else>{{ t('home') }}</span>
      <ChevronRight class="h-4 w-4" />
      <span class="truncate text-slate-800">{{ p.name || t('product') }}</span>
    </nav>

    <div class="grid grid-cols-1 gap-10 @3xl:grid-cols-2 @3xl:gap-14">
      <div :class="d.layout === 'gallery_right' ? '@3xl:order-2' : ''">
        <ProductGallery
          :media="p.media"
          :fallback="p.image_url"
          :name="p.name"
          :accent="accent"
          :focus="variant?.image_url"
          :thumbs="(d.gallery_style as any) || 'bottom'"
          :ratio="(d.gallery_ratio as any) || 'square'"
          :zoom="on('gallery_zoom')"
        >
          <span v-if="discount && on('show_badge')" class="absolute left-4 top-4 rounded-full bg-rose-500 px-3 py-1 text-sm font-bold text-white">-{{ discount }}%</span>
        </ProductGallery>
      </div>

      <div class="space-y-5">
        <h1 class="text-2xl font-extrabold leading-tight tracking-tight text-slate-900 @3xl:text-3xl">{{ p.name }}</h1>
        <!-- Điểm đánh giá trung bình + số đánh giá (chỉ khi sản phẩm có đánh giá đang hiện); bấm cuộn tới section Đánh giá -->
        <a v-if="on('show_rating') && p.rating && p.rating.count > 0" href="#reviews" class="flex items-center gap-2 text-sm text-slate-600 hover:underline" data-testid="product-rating">
          <ReviewStars :value="p.rating.avg" class="text-base" />
          <span class="font-semibold">{{ p.rating.avg.toFixed(1) }}</span>
          <span class="text-slate-400">({{ t('reviews_count', { n: p.rating.count }) }})</span>
        </a>
        <div class="flex flex-wrap items-baseline gap-3" data-testid="price">
          <span class="text-3xl font-extrabold" :style="{ color: accent }">{{ money(unitPrice) }}</span>
          <span v-if="discount" class="text-lg text-slate-400 line-through">{{ money(unitCompare) }}</span>
          <span v-if="discount" class="rounded-full bg-rose-50 px-2.5 py-0.5 text-sm font-bold text-rose-600">{{ t('save_amount', { amount: money(unitCompare - unitPrice) }) }}</span>
        </div>

        <p v-if="on('show_summary', false) && summary" class="text-[15px] leading-relaxed text-slate-600" data-testid="summary">{{ summary }}</p>

        <!-- Phân loại (Màu, Size...) -->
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

        <p v-if="on('show_stock')" class="text-sm font-semibold" :class="inStock ? 'text-emerald-600' : 'text-rose-600'" data-testid="stock">{{ inStock ? t('in_stock') : t('sold_out') }}</p>

        <div v-if="inStock" ref="buyRef" class="space-y-3 pt-1">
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

        <!-- Cam kết -->
        <div v-if="trustMode === 'default'" class="grid grid-cols-1 gap-2 rounded-2xl bg-slate-50 p-4 text-sm text-slate-600 @xl:grid-cols-2" data-testid="trust">
          <span class="flex items-center gap-2"><Truck class="h-4 w-4" :style="{ color: accent }" /> {{ t('ship_nationwide') }}</span>
          <span class="flex items-center gap-2"><ShieldCheck class="h-4 w-4" :style="{ color: accent }" /> {{ t('check_on_delivery') }}</span>
        </div>
        <div v-else-if="trustMode === 'custom' && trustItems.length" class="grid grid-cols-1 gap-2 rounded-2xl bg-slate-50 p-4 text-sm text-slate-600 @xl:grid-cols-2" data-testid="trust">
          <span v-for="(it, i) in trustItems" :key="i" class="flex items-center gap-2"><StoreIcon :name="it.icon" class="h-4 w-4 shrink-0" :style="{ color: accent }" /> {{ it.text }}</span>
        </div>

        <p v-if="on('show_sku') && skuShown" class="text-xs text-slate-400">SKU: {{ skuShown }}</p>

        <div v-if="on('show_description', false) && descriptionHtml" class="border-t border-slate-100 pt-5">
          <h2 class="mb-2 text-base font-bold text-slate-900">{{ t('description') }}</h2>
          <div class="pp-prose" v-html="descriptionHtml" />
        </div>
      </div>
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
