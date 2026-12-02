<script setup lang="ts">
// Trang kết quả đặt hàng = trang cảm ơn khi đặt thành công (cũng là trang VNPay / PayPal / Stripe chuyển khách về sau khi thanh toán).
// Lời cảm ơn, nút phụ và gợi ý sản phẩm do chủ shop chỉnh ở tab "Mua hàng" (site.shop.thanks); địa chỉ: /order/<mã>?t=<token>.
import { currentSlug, storePath } from '../lib/storeHost'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { CheckCircle2, Clock, Loader2, Package, PhoneCall, Truck, XCircle } from 'lucide-vue-next'
import PublicShell from '../components/store/PublicShell.vue'
import ProductGrid from '../components/store/ProductGrid.vue'
import { api } from '../lib/api'
import { isExternalLink, resolveSiteLink } from '../lib/siteLinks'
import { loadPublicSite, localizeSite } from '../lib/publicSite'
import { locale, money, t, variantLabel } from '../lib/i18n'
import { useCart } from '../lib/cart'
import { adPurchase } from '../lib/adTracking'
import type { PublicSiteData, ShopOrder } from '../types/store'

const route = useRoute()
const slug = computed(() => currentSlug(route.params.slug))
const code = computed(() => String(route.params.code || ''))
const token = computed(() => String(route.query.t || ''))

const rawSite = ref<PublicSiteData | null>(null)
const site = computed(() => (rawSite.value ? localizeSite(rawSite.value) : null))
function nameOf(it: { product_id: number; name: string }) {
  return site.value?.products.find((p) => p.id === it.product_id)?.name || it.name
}
const order = ref<ShopOrder | null>(null)
const loading = ref(true)
const errorMsg = ref('')
const vnpResult = ref<{ valid: boolean; success: boolean } | null>(null)
const retrying = ref(false)
const accent = computed(() => site.value?.primary_color || '#059669')

let pollTimer: ReturnType<typeof setTimeout> | null = null
let polls = 0

async function fetchOrder() {
  const { data } = await api.get<{ order: ShopOrder }>(`/storefront/public/orders/${code.value}`, { params: { t: token.value } })
  order.value = data.order
  if (order.value.payment_status === 'paid' || order.value.payment_method === 'cod') {
    useCart(slug.value).clear()
    // Đơn thật (COD ngay khi đặt; trả trước thì khi đã thanh toán): bắn "Purchase" cho Meta / Google — mỗi đơn chỉ một lần
    const o = order.value
    adPurchase({
      code: o.code, total: o.total, currency: o.currency, foreign_minor: o.foreign_minor, foreign_decimals: o.foreign_decimals, email: o.email,
      items: o.items.map((i) => ({ product_id: i.product_id, name: i.name, price: i.price, qty: i.qty }))
    })
  }
  // VNPay báo kết quả cho máy chủ (IPN) có thể chậm vài giây -> hỏi lại
  if (order.value.payment_method === 'vnpay' && order.value.payment_status === 'pending' && vnpResult.value?.success && polls < 10) {
    polls++
    pollTimer = setTimeout(fetchOrder, 3000)
  }
}

async function load() {
  loading.value = true
  try {
    rawSite.value = await loadPublicSite({ slug: slug.value })
    const vnp: Record<string, string> = {}
    for (const [k, v] of Object.entries(route.query)) if (k.startsWith('vnp_') && typeof v === 'string') vnp[k] = v
    if (Object.keys(vnp).length) {
      const { data } = await api.get('/storefront/public/vnpay-return', { params: vnp })
      vnpResult.value = data
    }
    await fetchOrder()
    // Quay về từ PayPal / Stripe (hoặc đơn ngoại tệ đang chờ): nhờ máy chủ kiểm tra & ghi nhận thanh toán
    const o = order.value
    if (o && (o.payment_method === 'paypal' || o.payment_method === 'stripe') && o.payment_status !== 'paid') {
      if (route.query.cancel === '1') intlCancelled.value = true
      else await confirmIntl()
    }
  } catch (e: any) {
    errorMsg.value = e?.response?.data?.error || t('order_not_found')
  } finally {
    loading.value = false
  }
}

const intlCancelled = ref(false)
const confirming = ref(false)
async function confirmIntl() {
  confirming.value = true
  try {
    const { data } = await api.post(`/storefront/public/orders/${code.value}/confirm`, null, { params: { t: token.value } })
    if (data.payment_status === 'paid') await fetchOrder()
  } catch (e: any) {
    errorMsg.value = e?.response?.data?.error || ''
  } finally {
    confirming.value = false
  }
}

// Số tiền khách đã/ sẽ trả bằng ngoại tệ (PayPal / Stripe)
const foreignPaid = computed(() => {
  const o = order.value
  if (!o || !o.currency || !o.foreign_minor) return ''
  try {
    return new Intl.NumberFormat(locale.tag, { style: 'currency', currency: o.currency }).format(o.foreign_minor / Math.pow(10, o.foreign_decimals ?? 2))
  } catch {
    return `${o.foreign_minor / 100} ${o.currency}`
  }
})
// Zelle / Venmo / Check: khách đã gửi ảnh chuyển khoản, chờ chủ shop xem và xác nhận (không có nút "thanh toán lại")
const isManual = computed(() => ['zelle', 'venmo', 'check'].includes(order.value?.payment_method || ''))
const methodLabel = computed(() => {
  const o = order.value
  if (!o) return ''
  if (o.payment_method === 'cod') return t('pay_on_delivery')
  const name =
    o.payment_method === 'paypal' ? 'PayPal'
    : o.payment_method === 'stripe' ? t('card_intl')
    : o.payment_method === 'zelle' ? t('method_zelle')
    : o.payment_method === 'venmo' ? t('method_venmo')
    : o.payment_method === 'check' ? t('method_check')
    : 'VNPay'
  return o.payment_status === 'paid' ? t('paid_via', { method: name }) : name
})

async function retryPay() {
  retrying.value = true
  try {
    const { data } = await api.post(`/storefront/public/orders/${code.value}/pay`, null, { params: { t: token.value, return_base: window.location.origin, currency: locale.currency } })
    window.location.href = data.payment_url
  } catch (e: any) {
    errorMsg.value = e?.response?.data?.error || t('pay_link_failed')
    retrying.value = false
  }
}

const state = computed<'ok' | 'pending' | 'failed'>(() => {
  const o = order.value
  if (!o) return 'pending'
  if (o.payment_method === 'cod' || o.payment_status === 'paid') return 'ok'
  if (o.payment_status === 'failed' || (vnpResult.value && !vnpResult.value.success) || intlCancelled.value) return 'failed'
  return 'pending'
})

// ----- Trang cảm ơn: nút phụ + gợi ý sản phẩm (chỉ khi đặt hàng thành công) -----
const thanks = computed(() => site.value?.shop.thanks)
const ctaHref = computed(() => (site.value && thanks.value?.cta_label ? resolveSiteLink(site.value.slug, thanks.value.cta_link) : ''))
const suggestions = computed(() => {
  const s = site.value
  if (!s || !order.value || state.value !== 'ok' || s.shop.thanks.hide_related) return []
  const bought = new Set(order.value.items.map((i) => i.product_id))
  const boughtProducts = s.products.filter((p) => bought.has(p.id))
  const tags = new Set(boughtProducts.flatMap((p) => (p.tags || []).map((x) => x.toLowerCase())))
  const cats = new Set(boughtProducts.flatMap((p) => p.category_ids || []))
  const others = s.products.filter((p) => !bought.has(p.id) && p.in_stock)
  const near = others.filter((p) => (p.category_ids || []).some((c) => cats.has(c)) || (p.tags || []).some((x) => tags.has(x.toLowerCase())))
  return [...near, ...others.filter((p) => !near.includes(p))].slice(0, 4)
})

onMounted(load)
onBeforeUnmount(() => pollTimer && clearTimeout(pollTimer))
</script>

<template>
  <div v-if="loading" class="flex min-h-screen items-center justify-center gap-2 text-sm text-slate-500"><Loader2 class="h-5 w-5 animate-spin" /> {{ t('loading_order') }}</div>
  <div v-else-if="!site" class="py-24 text-center text-sm font-semibold text-rose-600">{{ errorMsg }}</div>
  <PublicShell v-else :site="site">
    <div class="mx-auto max-w-2xl px-5 py-10 sm:py-16">
      <p v-if="!order" class="text-center font-semibold text-rose-600">{{ errorMsg }}</p>
      <template v-else>
        <div class="space-y-3 text-center">
          <CheckCircle2 v-if="state === 'ok'" class="mx-auto h-16 w-16" :style="{ color: accent }" />
          <XCircle v-else-if="state === 'failed'" class="mx-auto h-16 w-16 text-rose-500" />
          <Clock v-else class="mx-auto h-16 w-16 text-amber-500" />
          <h1 class="text-2xl font-extrabold text-slate-900 sm:text-3xl" data-testid="thanks-title">
            {{ state === 'ok' ? thanks?.title || t('thanks_title') : state === 'failed' ? t('payment_failed') : t('payment_pending') }}
          </h1>
          <p v-if="state === 'ok'" class="font-semibold" :style="{ color: accent }">{{ t('order_success') }}</p>
          <p class="text-slate-600">
            {{ t('order_code') }} <b class="text-slate-900">{{ order.code }}</b>
          </p>
          <p v-if="state === 'ok'" class="mx-auto max-w-lg whitespace-pre-line text-slate-600" data-testid="thanks-message">{{ thanks?.message || t('thanks_default_message') }}</p>
          <p class="text-sm text-slate-500">
            <template v-if="state === 'ok'">{{ t('will_call', { phone: order.phone }) }}</template>
            <template v-else-if="state === 'failed'">{{ t('order_kept') }}</template>
            <template v-else-if="isManual"><span data-testid="manual-received">{{ t('mp_received') }}</span></template>
            <template v-else>{{ t('auto_update') }}</template>
          </p>
          <p v-if="state === 'ok'" class="text-xs text-slate-400">{{ t('keep_order_code') }}</p>
          <button
            v-if="state !== 'ok' && order.payment_method !== 'cod' && !isManual && !confirming"
            :disabled="retrying"
            class="mt-2 rounded-full px-6 py-3 text-sm font-bold text-white disabled:opacity-60"
            :style="{ backgroundColor: accent }"
            @click="retryPay"
          >
            {{ retrying ? t('redirecting') : order.payment_method === 'vnpay' ? t('retry_vnpay') : t('retry_pay') }}
          </button>
        </div>

        <!-- Bước tiếp theo (chỉ khi đặt hàng thành công) -->
        <div v-if="state === 'ok'" class="mt-10 rounded-3xl border border-slate-200 p-5 sm:p-6" data-testid="thanks-steps">
          <h2 class="mb-4 text-base font-bold text-slate-900">{{ t('what_next') }}</h2>
          <ol class="space-y-3 text-sm text-slate-700">
            <li class="flex items-center gap-3"><span class="flex h-9 w-9 shrink-0 items-center justify-center rounded-full text-white" :style="{ backgroundColor: accent }"><PhoneCall class="h-4 w-4" /></span>{{ t('next_confirm') }}</li>
            <li class="flex items-center gap-3"><span class="flex h-9 w-9 shrink-0 items-center justify-center rounded-full text-white" :style="{ backgroundColor: accent }"><Package class="h-4 w-4" /></span>{{ t('next_ship') }}</li>
            <li class="flex items-center gap-3"><span class="flex h-9 w-9 shrink-0 items-center justify-center rounded-full text-white" :style="{ backgroundColor: accent }"><Truck class="h-4 w-4" /></span>{{ t('next_receive') }}</li>
          </ol>
        </div>

        <div class="mt-6 space-y-3 rounded-3xl bg-slate-50 p-5 sm:p-6">
          <h2 v-if="state === 'ok'" class="text-base font-bold text-slate-900">{{ t('order_details') }}</h2>
          <div v-for="it in order.items" :key="`${it.product_id}:${it.variant_id || 0}`" class="flex justify-between gap-3 text-sm" data-testid="order-line">
            <span class="text-slate-700">{{ nameOf(it) }}<span v-if="it.variant_title" class="text-slate-500"> ({{ variantLabel(it.product_id, it.variant_title) }})</span> <span class="text-slate-400">× {{ it.qty }}</span></span>
            <span class="font-semibold">{{ money(it.line_total) }}</span>
          </div>
          <div class="space-y-1.5 border-t border-slate-200 pt-3 text-sm">
            <div class="flex justify-between"><span class="text-slate-500">{{ t('shipping_fee') }}</span><span>{{ order.shipping_fee ? money(order.shipping_fee) : t('free') }}</span></div>
            <div v-if="order.discount_amount" class="flex justify-between text-emerald-700" data-testid="order-discount"><span>{{ t('discount_line', { code: order.discount_code || '' }) }}</span><span class="font-semibold">−{{ money(order.discount_amount) }}</span></div>
            <div class="flex justify-between text-base"><span class="font-bold">{{ t('total') }}</span><span class="font-extrabold" :style="{ color: accent }">{{ money(order.total) }}</span></div>
            <div class="flex justify-between"><span class="text-slate-500">{{ t('payment') }}</span><span>{{ methodLabel }}</span></div>
            <div v-if="foreignPaid" class="flex justify-between"><span class="text-slate-500">{{ isManual ? t('mp_amount') : t('amount_charged') }}</span><span class="font-semibold">{{ foreignPaid }}</span></div>
            <div v-if="isManual && order.payer_name" class="flex justify-between gap-3"><span class="shrink-0 text-slate-500">{{ t('mp_payer') }}</span><span class="break-words text-right font-semibold" data-testid="order-payer">{{ order.payer_name }}</span></div>
          </div>
          <div class="border-t border-slate-200 pt-3 text-sm text-slate-600">
            <div class="font-semibold text-slate-800">{{ order.customer_name }} · {{ order.phone }}</div>
            <div>{{ order.address }}</div>
          </div>
        </div>

        <div class="mt-8 flex flex-wrap items-center justify-center gap-3">
          <router-link :to="storePath(site.slug)" class="inline-block rounded-full border-2 px-6 py-3 text-sm font-bold" :style="{ borderColor: accent, color: accent }">{{ t('continue_shopping') }}</router-link>
          <template v-if="state === 'ok' && ctaHref">
            <a v-if="isExternalLink(ctaHref)" :href="ctaHref" target="_blank" rel="noopener noreferrer" class="inline-block rounded-full px-6 py-3 text-sm font-bold text-white" :style="{ backgroundColor: accent }" data-testid="thanks-cta">{{ thanks?.cta_label }}</a>
            <router-link v-else :to="ctaHref" class="inline-block rounded-full px-6 py-3 text-sm font-bold text-white" :style="{ backgroundColor: accent }" data-testid="thanks-cta">{{ thanks?.cta_label }}</router-link>
          </template>
        </div>

        <section v-if="suggestions.length" class="mt-12 space-y-5" data-testid="thanks-related">
          <h2 class="text-xl font-extrabold text-slate-900">{{ t('related') }}</h2>
          <ProductGrid :products="suggestions" :slug="site.slug" :accent="accent" />
        </section>
      </template>
    </div>
  </PublicShell>
</template>
