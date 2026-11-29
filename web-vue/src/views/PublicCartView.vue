<script setup lang="ts">
// Trang giỏ hàng đầy đủ — /s/:slug/cart (tên miền riêng: /cart). Ngăn giỏ trượt ra ở đầu trang vẫn dùng để xem nhanh.
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { Loader2, Minus, Plus, ShoppingBag, Trash2 } from 'lucide-vue-next'
import PublicShell from '../components/store/PublicShell.vue'
import ProductGrid from '../components/store/ProductGrid.vue'
import { api } from '../lib/api'
import { track } from '../lib/analytics'
import { currentSlug, storePath } from '../lib/storeHost'
import { loadPublicProduct, loadPublicSite, localizeSite } from '../lib/publicSite'
import { applyPublicSeo } from '../lib/seoHead'
import { money, t, variantLabel } from '../lib/i18n'
import { lineKey, useCart } from '../lib/cart'
import { safeImg } from '../lib/safeUrl'
import type { PublicSiteData } from '../types/store'

const route = useRoute()
const slug = computed(() => currentSlug(route.params.slug))
const cart = useCart(slug.value)

const rawSite = ref<PublicSiteData | null>(null)
const site = computed(() => (rawSite.value ? localizeSite(rawSite.value) : null))
const loading = ref(true)
const errorMsg = ref('')
const cartNote = ref('') // giỏ vừa được làm mới: có dòng đã hết hàng / không còn bán
const freeShipFrom = ref(0)
const accent = computed(() => site.value?.primary_color || '#059669')

// Tên sản phẩm theo ngôn ngữ đang chọn (giỏ hàng lưu tên lúc thêm vào)
function nameOf(l: { product_id: number; name: string }) {
  return site.value?.products.find((p) => p.id === l.product_id)?.name || l.name
}

const title = computed(() => site.value?.shop.cart.title || t('cart'))

// Miễn phí vận chuyển: còn thiếu bao nhiêu (chỉ hiện khi cửa hàng có đặt mức miễn phí)
const freeShipMissing = computed(() => (freeShipFrom.value > 0 ? Math.max(0, freeShipFrom.value - cart.subtotal.value) : 0))
const freeShipPct = computed(() => (freeShipFrom.value > 0 ? Math.min(100, Math.round((cart.subtotal.value / freeShipFrom.value) * 100)) : 0))

// Gợi ý: sản phẩm còn hàng chưa có trong giỏ, ưu tiên cùng thẻ / danh mục với món khách đã chọn
const suggestions = computed(() => {
  const s = site.value
  if (!s || s.shop.cart.hide_related) return []
  const inCart = new Set(cart.state.lines.map((l) => l.product_id))
  const picked = s.products.filter((p) => inCart.has(p.id))
  const tags = new Set(picked.flatMap((p) => (p.tags || []).map((x) => x.toLowerCase())))
  const cats = new Set(picked.flatMap((p) => p.category_ids || []))
  const others = s.products.filter((p) => !inCart.has(p.id) && p.in_stock)
  const near = others.filter((p) => (p.category_ids || []).some((c) => cats.has(c)) || (p.tags || []).some((x) => tags.has(x.toLowerCase())))
  return [...near, ...others.filter((p) => !near.includes(p))].slice(0, 4)
})

async function load() {
  loading.value = true
  try {
    rawSite.value = await loadPublicSite({ slug: slug.value })
    let removed = cart.syncWith(rawSite.value.products)
    // Dòng có biến thể: lấy giá / tồn kho mới nhất từ chi tiết sản phẩm (bỏ dòng đã hết hàng hoặc bị gỡ)
    removed += await cart.syncVariants(async (pid) => {
      try {
        return await loadPublicProduct(slug.value, pid)
      } catch (e: any) {
        if (e?.response?.status === 404) return null
        throw e
      }
    })
    if (removed > 0) cartNote.value = t('cart_items_removed')
    document.title = `${title.value} – ${rawSite.value.site_title}`
    void applyPublicSeo(rawSite.value.slug, '/cart') // giỏ hàng: noindex
    if (cart.state.lines.length) track('cart_open', { v: cart.subtotal.value, path: '/cart' })
    try {
      const { data } = await api.get('/storefront/public/checkout-config', { params: { slug: slug.value } })
      freeShipFrom.value = Number(data.free_ship_from) > 0 && Number(data.shipping_fee) > 0 ? Number(data.free_ship_from) : 0
    } catch {
      /* không có mức miễn phí vận chuyển để hiện: bỏ qua */
    }
  } catch (e: any) {
    errorMsg.value = e?.response?.data?.error || t('shop_not_found')
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>

<template>
  <div v-if="loading" class="flex min-h-screen items-center justify-center gap-2 text-sm text-slate-500"><Loader2 class="h-5 w-5 animate-spin" /> {{ t('loading') }}</div>
  <div v-else-if="!site" class="py-24 text-center text-sm font-semibold text-rose-600">{{ errorMsg }}</div>
  <PublicShell v-else :site="site">
    <div class="mx-auto max-w-6xl px-5 py-8 sm:px-8 sm:py-12" data-testid="cart-page">
      <h1 class="mb-8 text-2xl font-extrabold tracking-tight text-slate-900 sm:text-3xl">
        {{ title }}<span v-if="cart.count.value" class="ml-2 text-lg font-semibold text-slate-400">({{ cart.count.value }})</span>
      </h1>
      <p v-if="cartNote" class="mb-6 rounded-xl bg-amber-50 px-4 py-3 text-sm font-semibold text-amber-800" data-testid="cart-note">{{ cartNote }}</p>

      <div v-if="!cart.state.lines.length" class="rounded-3xl bg-slate-50 py-16 text-center" data-testid="cart-empty">
        <ShoppingBag class="mx-auto mb-3 h-12 w-12 text-slate-300" />
        <p class="font-semibold text-slate-700">{{ t('cart_empty_long') }}</p>
        <router-link :to="storePath(site.slug)" class="mt-4 inline-block rounded-full px-6 py-3 text-sm font-bold text-white" :style="{ backgroundColor: accent }">{{ t('continue_shopping') }}</router-link>
      </div>

      <div v-else class="grid grid-cols-1 gap-8 lg:grid-cols-[1fr_380px]">
        <!-- Các dòng trong giỏ -->
        <ul class="divide-y divide-slate-200 rounded-3xl border border-slate-200 px-4 sm:px-6">
          <li v-for="l in cart.state.lines" :key="lineKey(l)" class="flex gap-4 py-5" data-testid="cart-page-line">
            <router-link :to="storePath(site.slug, `/p/${l.product_id}`)" class="h-24 w-24 shrink-0 overflow-hidden rounded-2xl bg-slate-100 sm:h-28 sm:w-28">
              <img v-if="safeImg(l.image_url)" :src="safeImg(l.image_url)" :alt="nameOf(l)" class="h-full w-full object-cover" />
            </router-link>
            <div class="flex min-w-0 flex-1 flex-col">
              <div class="flex items-start justify-between gap-3">
                <router-link :to="storePath(site.slug, `/p/${l.product_id}`)" class="line-clamp-2 text-sm font-semibold text-slate-900 hover:underline sm:text-base">{{ nameOf(l) }}</router-link>
                <button type="button" class="shrink-0 rounded-lg p-1.5 text-slate-400 hover:bg-rose-50 hover:text-rose-600" :aria-label="t('remove')" @click="cart.remove(l)"><Trash2 class="h-4 w-4" /></button>
              </div>
              <div v-if="l.variant_title" class="text-xs text-slate-500">{{ variantLabel(l.product_id, l.variant_title) }}</div>
              <div class="mt-1 text-sm text-slate-500">{{ t('unit_price') }}: <span class="font-semibold text-slate-700">{{ money(l.price) }}</span></div>
              <div class="mt-auto flex items-center justify-between pt-3">
                <div class="flex items-center rounded-full border border-slate-300">
                  <button type="button" class="p-2" :aria-label="t('decrease')" @click="cart.setQty(l, l.qty - 1)"><Minus class="h-3.5 w-3.5" /></button>
                  <span class="w-9 text-center text-sm font-semibold">{{ l.qty }}</span>
                  <button type="button" class="p-2" :aria-label="t('increase')" @click="cart.setQty(l, l.qty + 1)"><Plus class="h-3.5 w-3.5" /></button>
                </div>
                <div class="text-right">
                  <div class="text-[11px] uppercase tracking-wide text-slate-400">{{ t('line_total') }}</div>
                  <div class="text-base font-extrabold" :style="{ color: accent }">{{ money(l.price * l.qty) }}</div>
                </div>
              </div>
            </div>
          </li>
        </ul>

        <!-- Tóm tắt -->
        <aside class="h-fit space-y-4 rounded-3xl bg-slate-50 p-5 sm:p-6 lg:sticky lg:top-24">
          <h2 class="text-lg font-bold text-slate-900">{{ t('order_summary', { n: cart.count.value }) }}</h2>
          <div class="flex items-baseline justify-between">
            <span class="text-slate-600">{{ t('subtotal') }}</span>
            <span class="text-2xl font-extrabold" :style="{ color: accent }" data-testid="cart-page-subtotal">{{ money(cart.subtotal.value) }}</span>
          </div>
          <div v-if="freeShipFrom > 0" class="space-y-1.5" data-testid="cart-free-ship">
            <div class="h-2 overflow-hidden rounded-full bg-slate-200"><div class="h-full rounded-full transition-all" :style="{ width: freeShipPct + '%', backgroundColor: accent }" /></div>
            <p class="text-xs text-slate-600">{{ freeShipMissing > 0 ? t('free_ship_more', { amount: money(freeShipMissing) }) : t('free_ship_reached') }}</p>
          </div>
          <p class="text-xs text-slate-400">{{ t('shipping_at_checkout') }}</p>
          <p v-if="site.shop.cart.note" class="whitespace-pre-line rounded-xl bg-white px-3 py-2.5 text-sm leading-relaxed text-slate-600" data-testid="cart-shop-note">{{ site.shop.cart.note }}</p>
          <router-link :to="{ name: 'public-checkout', params: { slug: site.slug } }" class="flex w-full items-center justify-center rounded-full py-4 text-base font-bold text-white shadow-lg transition hover:brightness-110" :style="{ backgroundColor: accent }" data-testid="cart-checkout">
            {{ t('checkout') }}
          </router-link>
          <router-link :to="storePath(site.slug)" class="block text-center text-sm font-semibold text-slate-600 hover:underline">{{ t('continue_shopping') }}</router-link>
        </aside>
      </div>

      <section v-if="suggestions.length" class="mt-14 space-y-5" data-testid="cart-related">
        <h2 class="text-xl font-extrabold text-slate-900">{{ t('related') }}</h2>
        <ProductGrid :products="suggestions" :slug="site.slug" :accent="accent" />
      </section>
    </div>
  </PublicShell>
</template>
