<script setup lang="ts">
import { currentSlug, storePath } from '../lib/storeHost'
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Check, Copy, CreditCard, FileText, Globe, ImagePlus, Loader2, Lock, Minus, Plus, Smartphone, Tag, Trash2, Truck, Wallet, X, Zap, ZoomIn } from 'lucide-vue-next'
import PublicShell from '../components/store/PublicShell.vue'
import FreeShipBar from '../components/store/FreeShipBar.vue'
import { clearDiscount, saveDiscount, savedDiscount } from '../lib/discountCode'
import ImageZoom from '../components/store/ImageZoom.vue'
import { api } from '../lib/api'
import { flushNow, track, trackSid, type TrackType } from '../lib/analytics'
import { getOrderAttr } from '../lib/adTracking'
import { prepareProofImage } from '../lib/imageCompress'
import { loadPublicProduct, loadPublicSite, localizeSite } from '../lib/publicSite'
import { applyPublicSeo } from '../lib/seoHead'
import { ensureRates, formatVndPlain, isForeignCurrency, locale, money, t, variantLabel } from '../lib/i18n'
import { lineKey, useCart } from '../lib/cart'
import { customerHeaders, useCustomer } from '../lib/customer'
import { safeImg } from '../lib/safeUrl'
import type { PublicSiteData } from '../types/store'

const route = useRoute()
const router = useRouter()
const slug = computed(() => currentSlug(route.params.slug))
const cart = useCart(slug.value)

const rawSite = ref<PublicSiteData | null>(null)
const site = computed(() => (rawSite.value ? localizeSite(rawSite.value) : null))
// Tên sản phẩm theo ngôn ngữ đang chọn
function nameOf(l: { product_id: number; name: string }) {
  return site.value?.products.find((p) => p.id === l.product_id)?.name || l.name
}
const loading = ref(true)
const submitting = ref(false)
const errorMsg = ref('')
const cartNote = ref('') // giỏ vừa được làm mới: có dòng đã hết hàng / không còn bán
// Zelle / Venmo / Check: null nếu chủ shop chưa bật; có thì kèm QR, tài khoản nhận tiền và lời nhắn của shop
// account = tên tài khoản nhận tiền (Check: tên ghi ở dòng "trả cho"); contact = số điện thoại / Gmail nhận tiền, chỉ Zelle có
// qr_url = ảnh QR / ảnh hướng dẫn (hiện to, bấm để phóng to); sample_front / sample_back = 2 ảnh check mẫu (chỉ Check)
type ManualCfg = { qr_url: string; account: string; contact: string; note: string; sample_front?: string; sample_back?: string } | null
const config = ref({
  cod: true, vnpay: false, paypal: false, stripe: false, shipping_fee: 0, free_ship_from: 0,
  zelle: null as ManualCfg, venmo: null as ManualCfg, check: null as ManualCfg
})
type PayMethod = 'cod' | 'vnpay' | 'paypal' | 'stripe' | 'zelle' | 'venmo' | 'check'
type ManualMethod = 'zelle' | 'venmo' | 'check'
const intlMethod = computed(() => form.value.payment_method === 'paypal' || form.value.payment_method === 'stripe')
const manualMethod = computed<ManualMethod | ''>(() => {
  const m = form.value.payment_method
  return m === 'zelle' || m === 'venmo' || m === 'check' ? m : ''
})
const manualCfg = computed(() => (manualMethod.value ? config.value[manualMethod.value] : null))
const manualOptions = computed(() =>
  ([{ m: 'zelle', icon: Zap }, { m: 'venmo', icon: Smartphone }, { m: 'check', icon: FileText }] as const).filter((o) => config.value[o.m])
)

const form = ref({ customer_name: '', phone: '', email: '', address: '', note: '', payment_method: 'cod' as PayMethod, payer_name: '' })

// ----- Zelle / Venmo / Check: khách chuyển tiền xong thì bắt buộc nhập tên của mình + gửi ảnh chuyển khoản (check: ảnh 2 mặt) -----
// Ảnh được tải lên ngay khi chọn (máy chủ trả về mã ảnh); đơn hàng chỉ gửi mã ảnh, máy chủ kiểm tra lại khi tạo đơn.
type ProofSlot = 'proof' | 'front' | 'back'
const emptySlot = () => ({ ref: '', preview: '', busy: false, error: '' })
const proofs = reactive<Record<ProofSlot, ReturnType<typeof emptySlot>>>({ proof: emptySlot(), front: emptySlot(), back: emptySlot() })
const methodName = computed(() => (manualMethod.value ? t(`method_${manualMethod.value}` as 'method_zelle') : ''))
const proofSlots = computed<ProofSlot[]>(() => (manualMethod.value === 'check' ? ['front', 'back'] : manualMethod.value ? ['proof'] : []))
const proofBusy = computed(() => proofSlots.value.some((s) => proofs[s].busy))
const proofLabel: Record<ProofSlot, 'mp_proof_zv' | 'mp_proof_front' | 'mp_proof_back'> = { proof: 'mp_proof_zv', front: 'mp_proof_front', back: 'mp_proof_back' }

function resetProofs() {
  for (const s of ['proof', 'front', 'back'] as ProofSlot[]) {
    if (proofs[s].preview) URL.revokeObjectURL(proofs[s].preview)
    Object.assign(proofs[s], emptySlot())
  }
}
// Đổi giữa Zelle / Venmo / Check: ảnh của cách cũ không dùng lại được
watch(
  () => form.value.payment_method,
  (m, old) => {
    if (m !== old) resetProofs()
    if (m === 'zelle' || m === 'venmo' || m === 'check') void ensureRates() // cần tỉ giá USD kể cả khi đang xem bằng VND
  }
)
onBeforeUnmount(resetProofs)

async function pickProof(slot: ProofSlot, ev: Event) {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  const s = proofs[slot]
  s.error = ''
  s.busy = true
  try {
    const prepared = await prepareProofImage(file)
    const fd = new FormData()
    fd.append('slug', slug.value)
    fd.append('side', slot)
    fd.append('file', prepared)
    if (s.ref) fd.append('replace', s.ref) // ảnh cũ chưa dùng thì máy chủ xoá luôn
    const { data } = await api.post('/storefront/public/payment-proofs', fd, { headers: { 'Content-Type': 'multipart/form-data' }, timeout: 60000 })
    if (s.preview) URL.revokeObjectURL(s.preview)
    s.ref = data.ref
    s.preview = URL.createObjectURL(prepared)
  } catch (e: any) {
    s.error = e?.message === 'not-image' ? t('mp_not_image') : t('mp_upload_failed')
  } finally {
    s.busy = false
  }
}
function removeProof(slot: ProofSlot) {
  if (proofs[slot].preview) URL.revokeObjectURL(proofs[slot].preview)
  Object.assign(proofs[slot], emptySlot())
}

// Số tiền khách phải chuyển, bằng USD theo tỉ giá hôm nay (cùng tỉ giá máy chủ dùng khi chốt đơn)
const usdAmount = computed(() => {
  const rate = locale.rates['USD']
  if (!rate) return ''
  try {
    return new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD' }).format(total.value * rate)
  } catch {
    return ''
  }
})
// Các dòng thông tin nhận tiền hiện cho khách, mỗi dòng có nút sao chép: tên tài khoản (Check: "trả cho") + số điện thoại / Gmail (Zelle)
const manualRows = computed(() => {
  const c = manualCfg.value
  const m = manualMethod.value
  if (!c || !m) return []
  const rows: { key: string; label: string; value: string; testid: string }[] = []
  if (c.account) rows.push({ key: 'account', label: m === 'check' ? t('mp_payable_to') : t('mp_account_name'), value: c.account, testid: 'manual-account' })
  if (m === 'zelle' && c.contact) rows.push({ key: 'contact', label: t('mp_zelle_contact'), value: c.contact, testid: 'manual-contact' })
  return rows
})
// Ảnh check mẫu (mặt trước, mặt sau) chủ shop đã tải lên: khách xem để biết cách điền và chụp
const sampleImgs = computed(() => {
  const c = manualCfg.value
  if (manualMethod.value !== 'check' || !c) return []
  return [
    { key: 'front', src: safeImg(c.sample_front), label: t('mp_sample_front') },
    { key: 'back', src: safeImg(c.sample_back), label: t('mp_sample_back') }
  ].filter((s) => s.src)
})
const zoom = ref('') // ảnh đang xem phóng to (rỗng = đóng)
const copied = ref('')
async function copyText(key: string, text: string) {
  try {
    await navigator.clipboard.writeText(text)
    copied.value = key
    setTimeout(() => {
      if (copied.value === key) copied.value = ''
    }, 1500)
  } catch {
    /* trình duyệt chặn: khách tự chọn chữ để sao chép */
  }
}
const accent = computed(() => site.value?.primary_color || '#059669')

const shipping = computed(() => {
  const c = config.value
  if (c.shipping_fee <= 0) return 0
  if (c.free_ship_from > 0 && cart.subtotal.value >= c.free_ship_from) return 0
  return c.shipping_fee
})
// ----- Mã giảm giá: nhập tay hoặc tự áp dụng mã đã lưu (từ popup / link ?discount=MÃ). Máy chủ tính lại số tiền giảm khi đặt hàng. -----
const discountInput = ref('')
const applied = ref<{ code: string; discount: number } | null>(null)
const discountMsg = ref('')
const discountBusy = ref(false)
const discountAmount = computed(() => applied.value?.discount ?? 0)
const total = computed(() => Math.max(0, cart.subtotal.value + shipping.value - discountAmount.value))

function reasonText(reason: string, minSubtotal = 0): string {
  switch (reason) {
    case 'not_found': return t('dr_not_found')
    case 'paused': return t('dr_paused')
    case 'not_started': return t('dr_not_started')
    case 'expired': return t('dr_expired')
    case 'used_up': return t('dr_used_up')
    case 'min_subtotal': return t('dr_min_subtotal', { amount: money(minSubtotal) })
    case 'no_shipping': return t('dr_no_shipping')
    default: return t('dr_invalid')
  }
}

// silent: tự áp dụng mã đã lưu lúc mở trang / đổi giỏ: không báo lỗi trừ khi chỉ thiếu điều kiện mà khách có thể bù (đơn tối thiểu, chưa đến ngày)
// discountSeq: mỗi lần kiểm tra mã tăng 1; khách bấm "Bỏ mã" thì tăng thêm để phản hồi của lần kiểm tra cũ (đang bay) không áp lại mã vừa bỏ
let discountSeq = 0
async function checkCode(raw: string, silent = false) {
  const code = raw.trim()
  if (!code) return
  const seq = ++discountSeq
  discountBusy.value = true
  try {
    const { data } = await api.get('/storefront/public/discount', { params: { slug: slug.value, code, subtotal: cart.subtotal.value, shipping: shipping.value } })
    if (seq !== discountSeq) return
    if (data.valid) {
      applied.value = { code: data.code, discount: Number(data.discount) || 0 }
      discountInput.value = data.code
      discountMsg.value = ''
      saveDiscount(slug.value, data.code)
    } else {
      applied.value = null
      const fixable = data.reason === 'min_subtotal' || data.reason === 'not_started'
      if (!fixable) clearDiscount(slug.value) // mã hết hạn / không có / hết lượt: quên luôn, khỏi hỏi lại lần sau
      if (!silent || fixable) discountMsg.value = reasonText(data.reason, Number(data.min_subtotal) || 0)
    }
  } catch (e: any) {
    if (seq !== discountSeq) return
    applied.value = null
    discountMsg.value = e?.response?.status === 429 ? t('dr_too_many') : t('dr_invalid')
  } finally {
    if (seq === discountSeq) discountBusy.value = false
  }
}
function applyTyped() {
  discountMsg.value = ''
  void checkCode(discountInput.value)
}
function removeCode() {
  discountSeq++ // bỏ qua phản hồi của lần kiểm tra đang chờ
  clearTimeout(revalidateTimer) // và huỷ lượt "kiểm tra lại khi giỏ hàng đổi" đang hẹn giờ, nếu không mã vừa bỏ sẽ tự áp lại
  discountBusy.value = false
  applied.value = null
  discountMsg.value = ''
  discountInput.value = ''
  clearDiscount(slug.value)
}
// Giỏ hàng / phí ship đổi: tính lại số tiền giảm (mã không còn đủ điều kiện thì gỡ; mã đã lưu mà trước đó thiếu đơn tối thiểu thì tự áp lại)
let revalidateTimer = 0
watch([() => cart.subtotal.value, shipping], () => {
  const code = applied.value?.code || savedDiscount(slug.value)
  if (!code) return
  clearTimeout(revalidateTimer)
  revalidateTimer = window.setTimeout(() => checkCode(code, true), 300)
})
onBeforeUnmount(() => clearTimeout(revalidateTimer))

// ----- Thống kê: nhận biết khách đang ở bước nào của thanh toán (không gửi họ tên / số điện thoại / địa chỉ) -----
const reached = new Set<string>()
function once(type: TrackType, props: { l?: string; v?: number } = {}) {
  if (reached.has(type)) return
  reached.add(type)
  track(type, { ...props, path: '/checkout' })
}
function infoComplete() {
  const f = form.value
  return f.customer_name.trim().length > 1 && f.phone.replace(/\D/g, '').length >= 8 && f.address.trim().length > 3
}
// Khách gõ vào ô thông tin: bắt đầu nhập → đã điền đủ
function onInfoInput() {
  once('checkout_info')
  if (infoComplete()) once('checkout_info_done')
}
// Khách chọn phương thức thanh toán
async function onPay() {
  await nextTick()
  reached.add('checkout_payment')
  track('checkout_payment', { l: form.value.payment_method, path: '/checkout' })
}

// Ghi nhớ thông tin giao hàng cho lần sau (chỉ trên máy của khách)
const infoKey = 'pp_checkout_info'
function restoreInfo() {
  try {
    const saved = JSON.parse(localStorage.getItem(infoKey) || '{}')
    for (const k of ['customer_name', 'phone', 'email', 'address'] as const) if (typeof saved[k] === 'string') form.value[k] = saved[k]
  } catch {
    /* bỏ qua */
  }
}
function rememberInfo() {
  try {
    const { customer_name, phone, email, address } = form.value
    localStorage.setItem(infoKey, JSON.stringify({ customer_name, phone, email, address }))
  } catch {
    /* bỏ qua */
  }
}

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
    document.title = `${t('checkout')} – ${rawSite.value.site_title}`
    void applyPublicSeo(rawSite.value.slug, '/checkout') // giỏ hàng / thanh toán: noindex
    const { data } = await api.get('/storefront/public/checkout-config', { params: { slug: slug.value } })
    config.value = data
    // Khách đang xem bằng ngoại tệ -> ưu tiên thẻ quốc tế / PayPal / Zelle / Venmo / Check
    const firstManual: PayMethod | '' = data.zelle ? 'zelle' : data.venmo ? 'venmo' : data.check ? 'check' : ''
    const intlFirst: PayMethod | '' = data.stripe ? 'stripe' : data.paypal ? 'paypal' : ''
    if (locale.currency !== 'VND' && (intlFirst || firstManual)) form.value.payment_method = (intlFirst || firstManual) as PayMethod
    else form.value.payment_method = data.cod ? 'cod' : data.vnpay ? 'vnpay' : ((intlFirst || firstManual || 'cod') as PayMethod)
    if (manualMethod.value) void ensureRates()
    restoreInfo()
    if (cart.state.lines.length) once('checkout_start', { v: cart.subtotal.value })
    // Mã khách đã nhận (popup / link quảng cáo): tự áp dụng
    const saved = savedDiscount(slug.value)
    if (saved && cart.state.lines.length) {
      discountInput.value = saved
      await checkCode(saved, true)
    }
    // Đã đăng nhập: điền thông tin tài khoản vào ô còn trống
    const c = useCustomer(slug.value).state.customer
    if (c) {
      if (!form.value.customer_name) form.value.customer_name = c.name
      if (!form.value.phone) form.value.phone = c.phone
      if (!form.value.email) form.value.email = c.email
      if (!form.value.address) form.value.address = c.address
    }
  } catch (e: any) {
    errorMsg.value = e?.response?.data?.error || t('checkout_failed_load')
  } finally {
    loading.value = false
  }
}

async function submit() {
  errorMsg.value = ''
  const f = form.value
  if (!f.customer_name.trim() || !f.phone.trim() || !f.address.trim()) {
    errorMsg.value = t('fill_required')
    track('checkout_error', { l: 'validation', path: '/checkout' })
    return
  }
  if (!cart.state.lines.length) {
    errorMsg.value = t('cart_is_empty')
    return
  }
  // Zelle / Venmo / Check: bắt buộc có tên của khách trên giao dịch + ảnh chuyển khoản (check: đủ 2 mặt)
  const manual = manualMethod.value
  if (manual) {
    const isCheck = manual === 'check'
    const fail = (msg: string) => {
      errorMsg.value = msg
      track('checkout_error', { l: 'validation', path: '/checkout' })
    }
    if (f.payer_name.trim().length < 2) return fail(isCheck ? t('mp_err_name_check') : t('mp_err_name_zv', { method: methodName.value }))
    if (proofBusy.value) return fail(t('mp_err_busy'))
    if (!proofSlots.value.every((s) => proofs[s].ref)) return fail(isCheck ? t('mp_err_proof_check') : t('mp_err_proof_zv'))
  }
  if (total.value <= 0 && f.payment_method !== 'cod') {
    errorMsg.value = t('zero_total_cod')
    return
  }
  submitting.value = true
  // Bù các bước khách đã qua mà không gõ (thông tin điền sẵn, phương thức mặc định) rồi báo "đang đặt hàng"
  once('checkout_info')
  once('checkout_info_done')
  once('checkout_payment', { l: f.payment_method })
  track('checkout_submit', { l: f.payment_method, v: total.value, path: '/checkout' })
  try {
    const { data } = await api.post('/storefront/public/orders', {
      slug: slug.value,
      items: cart.state.lines.map((l) => ({ product_id: l.product_id, variant_id: l.variant_id || 0, qty: l.qty })),
      ...f,
      payer_name: manual ? f.payer_name.trim() : '',
      proof_refs: manual ? proofSlots.value.map((s) => proofs[s].ref) : [],
      discount_code: applied.value?.code || '',
      return_base: window.location.origin,
      currency: locale.currency,
      track_sid: trackSid(),
      attr: getOrderAttr() // mã click quảng cáo + đã đồng ý cookie chưa → máy chủ gửi "Purchase" về Meta / Google
    }, { headers: customerHeaders(slug.value) })
    rememberInfo()
    flushNow()
    if (data.payment_url) {
      // Giữ giỏ hàng tới khi VNPay báo thành công (khách có thể quay lại)
      window.location.href = data.payment_url
      return
    }
    cart.clear()
    router.replace({ name: 'public-order', params: { slug: slug.value, code: data.code }, query: { t: data.token } })
  } catch (e: any) {
    const de = e?.response?.data?.discount_error
    if (de) {
      // Mã vừa hết hạn / hết lượt / không đủ điều kiện: gỡ mã, báo bằng ngôn ngữ của khách để khách đặt lại
      applied.value = null
      clearDiscount(slug.value)
      discountMsg.value = errorMsg.value = reasonText(String(de))
    } else {
      errorMsg.value = e?.response?.data?.error || t('order_failed')
    }
    track('checkout_error', { l: 'order_failed', path: '/checkout' })
  } finally {
    submitting.value = false
  }
}

onMounted(load)
</script>

<template>
  <div v-if="loading" class="flex min-h-screen items-center justify-center gap-2 text-sm text-slate-500"><Loader2 class="h-5 w-5 animate-spin" /> {{ t('loading') }}</div>
  <div v-else-if="!site" class="py-24 text-center text-sm font-semibold text-rose-600">{{ errorMsg }}</div>
  <PublicShell v-else :site="site">
    <div class="mx-auto max-w-6xl px-5 py-8 sm:px-8 sm:py-12">
      <h1 class="mb-8 text-2xl font-extrabold tracking-tight text-slate-900 sm:text-3xl">{{ t('checkout') }}</h1>
      <p v-if="cartNote" class="mb-6 rounded-xl bg-amber-50 px-4 py-3 text-sm font-semibold text-amber-800" data-testid="cart-note">{{ cartNote }}</p>

      <div v-if="!cart.state.lines.length" class="rounded-3xl bg-slate-50 py-16 text-center">
        <p class="font-semibold text-slate-700">{{ t('cart_empty_long') }}</p>
        <router-link :to="storePath(site.slug)" class="mt-4 inline-block rounded-full px-6 py-3 text-sm font-bold text-white" :style="{ backgroundColor: accent }">{{ t('continue_shopping') }}</router-link>
      </div>

      <form v-else class="grid grid-cols-1 gap-8 lg:grid-cols-[1fr_420px]" @submit.prevent="submit">
        <!-- Thông tin giao hàng -->
        <div class="space-y-6">
          <section class="space-y-4 rounded-3xl border border-slate-200 p-5 sm:p-6">
            <h2 class="text-lg font-bold text-slate-900">{{ t('shipping_info') }}</h2>
            <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <label class="space-y-1">
                <span class="text-sm font-semibold text-slate-700">{{ t('full_name_req') }}</span>
                <input v-model="form.customer_name" @input="onInfoInput" autocomplete="name" required class="w-full rounded-xl border border-slate-300 px-4 py-3 text-[15px] outline-none focus:border-slate-500" />
              </label>
              <label class="space-y-1">
                <span class="text-sm font-semibold text-slate-700">{{ t('phone_req') }}</span>
                <input v-model="form.phone" @input="onInfoInput" type="tel" autocomplete="tel" inputmode="tel" required class="w-full rounded-xl border border-slate-300 px-4 py-3 text-[15px] outline-none focus:border-slate-500" />
              </label>
            </div>
            <label class="block space-y-1">
              <span class="text-sm font-semibold text-slate-700">{{ t('address_req') }}</span>
              <textarea v-model="form.address" @input="onInfoInput" rows="2" autocomplete="street-address" required :placeholder="t('address_ph')" class="w-full rounded-xl border border-slate-300 px-4 py-3 text-[15px] outline-none focus:border-slate-500" />
            </label>
            <label class="block space-y-1">
              <span class="text-sm font-semibold text-slate-700">{{ t('email_optional') }}</span>
              <input v-model="form.email" @input="onInfoInput" type="email" autocomplete="email" class="w-full rounded-xl border border-slate-300 px-4 py-3 text-[15px] outline-none focus:border-slate-500" />
            </label>
            <label class="block space-y-1">
              <span class="text-sm font-semibold text-slate-700">{{ t('note') }}</span>
              <textarea v-model="form.note" @input="onInfoInput" rows="2" :placeholder="t('note_ph')" class="w-full rounded-xl border border-slate-300 px-4 py-3 text-[15px] outline-none focus:border-slate-500" />
            </label>
          </section>

          <section class="space-y-3 rounded-3xl border border-slate-200 p-5 sm:p-6">
            <h2 class="text-lg font-bold text-slate-900">{{ t('payment_method') }}</h2>
            <label v-if="config.cod" class="flex cursor-pointer items-center gap-3 rounded-2xl border-2 p-4 transition" :style="form.payment_method === 'cod' ? { borderColor: accent } : undefined" :class="form.payment_method === 'cod' ? '' : 'border-slate-200'">
              <input v-model="form.payment_method" type="radio" value="cod" class="h-4 w-4" @change="onPay" />
              <Truck class="h-5 w-5 text-slate-500" />
              <span><span class="block font-semibold text-slate-900">{{ t('cod') }}</span><span class="block text-xs text-slate-500">{{ t('cod_desc') }}</span></span>
            </label>
            <label v-if="config.vnpay" class="flex cursor-pointer items-center gap-3 rounded-2xl border-2 p-4 transition" :style="form.payment_method === 'vnpay' ? { borderColor: accent } : undefined" :class="form.payment_method === 'vnpay' ? '' : 'border-slate-200'">
              <input v-model="form.payment_method" type="radio" value="vnpay" class="h-4 w-4" @change="onPay" />
              <CreditCard class="h-5 w-5 text-slate-500" />
              <span><span class="block font-semibold text-slate-900">{{ t('vnpay') }}</span><span class="block text-xs text-slate-500">{{ t('vnpay_desc') }}</span></span>
            </label>
            <label v-if="config.stripe" class="flex cursor-pointer items-center gap-3 rounded-2xl border-2 p-4 transition" :style="form.payment_method === 'stripe' ? { borderColor: accent } : undefined" :class="form.payment_method === 'stripe' ? '' : 'border-slate-200'">
              <input v-model="form.payment_method" type="radio" value="stripe" class="h-4 w-4" @change="onPay" />
              <Globe class="h-5 w-5 text-slate-500" />
              <span><span class="block font-semibold text-slate-900">{{ t('card_intl') }}</span><span class="block text-xs text-slate-500">{{ t('card_intl_desc') }}</span></span>
            </label>
            <label v-if="config.paypal" class="flex cursor-pointer items-center gap-3 rounded-2xl border-2 p-4 transition" :style="form.payment_method === 'paypal' ? { borderColor: accent } : undefined" :class="form.payment_method === 'paypal' ? '' : 'border-slate-200'">
              <input v-model="form.payment_method" type="radio" value="paypal" class="h-4 w-4" @change="onPay" />
              <Wallet class="h-5 w-5 text-slate-500" />
              <span><span class="block font-semibold text-slate-900">PayPal</span><span class="block text-xs text-slate-500">{{ t('paypal_desc') }}</span></span>
            </label>
            <label v-for="o in manualOptions" :key="o.m" class="flex cursor-pointer items-center gap-3 rounded-2xl border-2 p-4 transition" :style="form.payment_method === o.m ? { borderColor: accent } : undefined" :class="form.payment_method === o.m ? '' : 'border-slate-200'" :data-testid="'pay-' + o.m">
              <input v-model="form.payment_method" type="radio" :value="o.m" class="h-4 w-4" @change="onPay" />
              <component :is="o.icon" class="h-5 w-5 text-slate-500" />
              <span><span class="block font-semibold text-slate-900">{{ t(`method_${o.m}`) }}</span><span class="block text-xs text-slate-500">{{ t(`${o.m}_desc`) }}</span></span>
            </label>
          </section>

          <!-- Zelle / Venmo / Check: hướng dẫn chuyển tiền + bắt buộc nhập tên của khách và gửi ảnh chuyển khoản (check: 2 mặt) -->
          <section v-if="manualMethod && manualCfg" class="space-y-5 rounded-3xl border-2 p-5 sm:p-6" :style="{ borderColor: accent }" data-testid="manual-pay">
            <div class="space-y-3">
              <h2 class="text-base font-bold text-slate-900">{{ manualMethod === 'check' ? t('mp_step_send_check') : t('mp_step_send', { method: methodName }) }}</h2>
              <div class="rounded-2xl bg-slate-50 p-4">
                <div class="text-xs font-semibold uppercase tracking-wide text-slate-500">{{ t('mp_amount') }}</div>
                <div class="text-3xl font-extrabold" :style="{ color: accent }" data-testid="manual-amount">{{ usdAmount || money(total) }}</div>
                <p class="mt-1 text-xs text-slate-500">{{ t('mp_usd_note') }}</p>
              </div>
              <div class="space-y-4">
                <!-- Ảnh QR / ảnh hướng dẫn: hiện to và rõ ở trên cùng (tối đa ~430px), bấm vào để phóng to toàn màn hình -->
                <button v-if="safeImg(manualCfg.qr_url)" type="button" class="mx-auto block w-full max-w-md overflow-hidden rounded-2xl border border-slate-200 bg-white p-2" :title="t('mp_tap_zoom')" data-testid="manual-qr-btn" @click="zoom = safeImg(manualCfg.qr_url)">
                  <img :src="safeImg(manualCfg.qr_url)" :alt="t('mp_scan_qr')" class="mx-auto h-auto max-h-[32rem] w-full object-contain" data-testid="manual-qr" />
                  <span class="mt-1 flex items-center justify-center gap-1 text-xs font-semibold text-slate-500"><ZoomIn class="h-3.5 w-3.5" /> {{ t('mp_tap_zoom') }}</span>
                </button>
                <div class="min-w-0 space-y-3 text-sm">
                  <div v-for="r in manualRows" :key="r.key">
                    <div class="text-xs font-semibold uppercase tracking-wide text-slate-500">{{ r.label }}</div>
                    <div class="mt-1 flex items-start gap-2">
                      <p class="min-w-0 flex-1 break-words text-base font-semibold text-slate-900" :data-testid="r.testid">{{ r.value }}</p>
                      <button type="button" class="inline-flex shrink-0 items-center gap-1 rounded-full border border-slate-300 px-3 py-1 text-xs font-bold text-slate-600 hover:bg-slate-50" @click="copyText(r.key, r.value)">
                        <Check v-if="copied === r.key" class="h-3.5 w-3.5" /><Copy v-else class="h-3.5 w-3.5" /> {{ copied === r.key ? t('mp_copied') : t('mp_copy') }}
                      </button>
                    </div>
                  </div>
                  <p v-if="manualCfg.note" class="whitespace-pre-line rounded-xl bg-amber-50 px-3 py-2 text-amber-900">{{ manualCfg.note }}</p>
                </div>
              </div>
              <!-- Check mẫu (2 mặt) do chủ shop tải lên: khách xem để biết cách điền và chụp ảnh -->
              <div v-if="sampleImgs.length" class="space-y-2" data-testid="check-samples">
                <div class="text-xs font-semibold uppercase tracking-wide text-slate-500">{{ t('mp_check_sample') }}</div>
                <!-- xếp dọc, mỗi ảnh full chiều ngang: chữ trên tờ check mẫu đủ lớn để đọc -->
                <div class="grid grid-cols-1 gap-4">
                  <figure v-for="s in sampleImgs" :key="s.key" class="space-y-1">
                    <button type="button" class="block w-full overflow-hidden rounded-2xl border border-slate-200 bg-white" :title="t('mp_tap_zoom')" :data-testid="'check-sample-' + s.key" @click="zoom = s.src">
                      <img :src="s.src" :alt="s.label" class="h-auto w-full object-contain" />
                    </button>
                    <figcaption class="flex items-center justify-center gap-1 text-xs font-semibold text-slate-600"><ZoomIn class="h-3.5 w-3.5" /> {{ s.label }}</figcaption>
                  </figure>
                </div>
              </div>
            </div>

            <div class="space-y-4 border-t border-slate-200 pt-5">
              <h2 class="text-base font-bold text-slate-900">{{ t('mp_step_confirm') }}</h2>
              <label class="block space-y-1">
                <span class="text-sm font-semibold text-slate-700">{{ manualMethod === 'check' ? t('mp_name_check') : t('mp_name_zv', { method: methodName }) }}</span>
                <input v-model="form.payer_name" required minlength="2" maxlength="120" autocomplete="off" :placeholder="t('mp_name_ph')" class="w-full rounded-xl border border-slate-300 px-4 py-3 text-[15px] outline-none focus:border-slate-500" data-testid="payer-name" />
              </label>
              <div class="grid grid-cols-1 gap-4" :class="proofSlots.length > 1 ? 'sm:grid-cols-2' : ''">
                <div v-for="s in proofSlots" :key="s" class="space-y-1.5">
                  <span class="text-sm font-semibold text-slate-700">{{ t(proofLabel[s]) }}</span>
                  <div v-if="proofs[s].preview" class="relative overflow-hidden rounded-2xl border border-slate-200 bg-slate-50" :data-testid="'proof-preview-' + s">
                    <img :src="proofs[s].preview" alt="" class="max-h-56 w-full object-contain" />
                    <div v-if="proofs[s].busy" class="absolute inset-0 flex items-center justify-center bg-white/70"><Loader2 class="h-6 w-6 animate-spin text-slate-500" /></div>
                    <div class="absolute right-2 top-2 flex gap-1.5">
                      <label class="cursor-pointer rounded-full bg-white/90 px-3 py-1 text-xs font-bold text-slate-700 shadow hover:bg-white">{{ t('mp_replace_photo') }}<input type="file" accept="image/*" class="sr-only" :disabled="proofs[s].busy" @change="pickProof(s, $event)" /></label>
                      <button type="button" class="rounded-full bg-white/90 p-1.5 text-slate-600 shadow hover:bg-white" :aria-label="t('remove')" @click="removeProof(s)"><X class="h-3.5 w-3.5" /></button>
                    </div>
                  </div>
                  <label v-else class="flex h-32 cursor-pointer flex-col items-center justify-center gap-1.5 rounded-2xl border-2 border-dashed border-slate-300 text-sm font-semibold text-slate-500 hover:border-slate-400">
                    <Loader2 v-if="proofs[s].busy" class="h-5 w-5 animate-spin" />
                    <ImagePlus v-else class="h-5 w-5" />
                    {{ proofs[s].busy ? t('mp_uploading') : t('mp_choose_photo') }}
                    <input type="file" accept="image/*" class="sr-only" :disabled="proofs[s].busy" :data-testid="'proof-input-' + s" @change="pickProof(s, $event)" />
                  </label>
                  <p v-if="proofs[s].error" class="text-xs font-semibold text-rose-600">{{ proofs[s].error }}</p>
                </div>
              </div>
              <p class="text-xs text-slate-400">{{ t('mp_privacy') }}</p>
            </div>
          </section>
        </div>

        <!-- Tóm tắt đơn hàng -->
        <aside class="h-fit space-y-4 rounded-3xl bg-slate-50 p-5 sm:p-6 lg:sticky lg:top-24">
          <h2 class="text-lg font-bold text-slate-900">{{ t('order_summary', { n: cart.count.value }) }}</h2>
          <ul class="divide-y divide-slate-200">
            <li v-for="l in cart.state.lines" :key="lineKey(l)" class="flex gap-3 py-3" data-testid="checkout-line">
              <div class="h-16 w-16 shrink-0 overflow-hidden rounded-xl bg-white">
                <img v-if="safeImg(l.image_url)" :src="safeImg(l.image_url)" :alt="nameOf(l)" class="h-full w-full object-cover" />
              </div>
              <div class="min-w-0 flex-1">
                <div class="line-clamp-2 text-sm font-semibold text-slate-800">{{ nameOf(l) }}</div>
                <div v-if="l.variant_title" class="text-xs text-slate-500">{{ variantLabel(l.product_id, l.variant_title) }}</div>
                <div class="mt-1.5 flex items-center justify-between">
                  <div class="flex items-center rounded-full border border-slate-300 bg-white">
                    <button type="button" class="p-1.5" :aria-label="t('decrease')" @click="cart.setQty(l, l.qty - 1)"><Minus class="h-3 w-3" /></button>
                    <span class="w-6 text-center text-xs font-semibold">{{ l.qty }}</span>
                    <button type="button" class="p-1.5" :aria-label="t('increase')" @click="cart.setQty(l, l.qty + 1)"><Plus class="h-3 w-3" /></button>
                  </div>
                  <span class="text-sm font-bold">{{ money(l.price * l.qty) }}</span>
                </div>
              </div>
              <button type="button" class="self-start p-1 text-slate-400 hover:text-rose-600" :aria-label="t('remove')" @click="cart.remove(l)"><Trash2 class="h-4 w-4" /></button>
            </li>
          </ul>
          <!-- Mã giảm giá -->
          <div class="space-y-2 border-t border-slate-200 pt-4" data-testid="discount-box">
            <label class="block text-sm font-semibold text-slate-700" for="pp-discount">{{ t('discount_code') }}</label>
            <div v-if="applied" class="flex items-center justify-between gap-2 rounded-xl bg-emerald-50 px-3 py-2 text-sm font-semibold text-emerald-800" data-testid="discount-applied">
              <span class="flex min-w-0 items-center gap-1.5"><Tag class="h-4 w-4 shrink-0" /> <span class="truncate">{{ t('discount_applied', { code: applied.code }) }}</span></span>
              <button type="button" class="shrink-0 text-xs font-bold underline" data-testid="discount-remove" @click="removeCode">{{ t('discount_remove') }}</button>
            </div>
            <div v-else class="flex gap-2">
              <input
                id="pp-discount"
                v-model="discountInput"
                :placeholder="t('discount_ph')"
                autocomplete="off"
                autocapitalize="characters"
                maxlength="32"
                class="min-w-0 flex-1 rounded-xl border border-slate-300 bg-white px-3 py-2.5 text-sm uppercase outline-none placeholder:normal-case focus:border-slate-500"
                data-testid="discount-input"
                @keydown.enter.prevent="applyTyped"
              />
              <button type="button" :disabled="discountBusy || !discountInput.trim()" class="rounded-xl border-2 px-4 py-2.5 text-sm font-bold disabled:opacity-50" :style="{ borderColor: accent, color: accent }" data-testid="discount-apply" @click="applyTyped">
                <Loader2 v-if="discountBusy" class="h-4 w-4 animate-spin" /><template v-else>{{ t('discount_apply') }}</template>
              </button>
            </div>
            <p v-if="discountMsg" class="text-xs font-semibold text-rose-600" data-testid="discount-msg">{{ discountMsg }}</p>
          </div>
          <FreeShipBar v-if="config.shipping_fee > 0" :subtotal="cart.subtotal.value" :free-from="config.free_ship_from" :accent="accent" />
          <div class="space-y-2 border-t border-slate-200 pt-4 text-sm">
            <div class="flex justify-between"><span class="text-slate-600">{{ t('subtotal') }}</span><span class="font-semibold">{{ money(cart.subtotal.value) }}</span></div>
            <div class="flex justify-between">
              <span class="text-slate-600">{{ t('shipping_fee') }}</span>
              <span class="font-semibold">{{ shipping ? money(shipping) : t('free') }}</span>
            </div>
            <div v-if="applied" class="flex justify-between text-emerald-700" data-testid="discount-line">
              <span>{{ t('discount_line', { code: applied.code }) }}</span><span class="font-semibold">−{{ money(applied.discount) }}</span>
            </div>
            <div class="flex items-baseline justify-between border-t border-slate-200 pt-3">
              <span class="font-bold text-slate-900">{{ t('total') }}</span>
              <span class="text-2xl font-extrabold" :style="{ color: accent }" data-testid="checkout-total">{{ money(total) }}</span>
            </div>
          </div>
          <!-- Đang xem bằng ngoại tệ: ghi rõ số tiền VND thực thu -->
          <p v-if="isForeignCurrency() && intlMethod" class="rounded-xl bg-emerald-50 px-3 py-2 text-xs leading-relaxed text-emerald-800">{{ t('charged_in_currency', { amount: money(total) }) }}</p>
          <p v-else-if="isForeignCurrency() && !manualMethod" class="rounded-xl bg-amber-50 px-3 py-2 text-xs leading-relaxed text-amber-800">{{ t('charged_in_vnd', { amount: formatVndPlain(total) }) }}</p>
          <p v-if="errorMsg" class="rounded-xl bg-rose-50 px-3 py-2 text-sm font-semibold text-rose-700">{{ errorMsg }}</p>
          <button type="submit" :disabled="submitting || proofBusy" class="flex w-full items-center justify-center gap-2 rounded-full py-4 text-base font-bold text-white shadow-lg transition hover:brightness-110 disabled:opacity-60" :style="{ backgroundColor: accent }" data-testid="place-order">
            <Loader2 v-if="submitting" class="h-5 w-5 animate-spin" />
            <Lock v-else class="h-4 w-4" />
            {{ form.payment_method === 'vnpay' ? t('pay_vnpay') : form.payment_method === 'paypal' ? t('pay_paypal') : form.payment_method === 'stripe' ? t('pay_card') : manualMethod ? t('mp_place_order') : t('place_order') }}
          </button>
          <p class="text-center text-xs text-slate-400">{{ t('privacy_note') }}</p>
        </aside>
      </form>
    </div>
    <ImageZoom v-if="zoom" :src="zoom" @close="zoom = ''" />
  </PublicShell>
</template>
