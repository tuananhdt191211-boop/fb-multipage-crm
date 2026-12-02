// Đa ngôn ngữ + đa tiền tệ cho website bán hàng công khai.
// - UI_VI: chữ cố định của giao diện (bản gốc tiếng Việt). Bản dịch nằm trong i18n.tr[lang].ui.
// - Nội dung trang (block) và sản phẩm: bản dịch trong i18n.tr[lang].b / .p, áp lên bản sao dữ liệu.
// - Tiền: giá gốc VND, đổi theo tỉ giá (ExchangeRate-API qua backend) và định dạng theo nước.
import { reactive } from 'vue'
import { api } from './api'
import { MARKET_BY_CODE, type Market } from './markets'
import { summaryFromHtml } from './richHtml'
import type { ProductOption, PublicProduct, PublicVariant, StoreBlock } from '../types/store'
import { UI_EN } from './i18nEn'
import { setMarketCtx, track } from './analytics'

export const UI_VI = {
  loading: 'Đang tải...',
  loading_store: 'Đang tải cửa hàng...',
  loading_order: 'Đang tải đơn hàng...',
  store_not_found: 'Không tìm thấy trang bán hàng đã xuất bản.',
  shop_not_found: 'Không tìm thấy cửa hàng.',
  page_not_found: 'Không tìm thấy trang này.',
  size_guide: 'Bảng size',
  home: 'Trang chủ',
  back_home: 'Về trang chủ',
  continue_shopping: 'Tiếp tục mua sắm',
  close: 'Đóng',
  decrease: 'Giảm',
  increase: 'Tăng',
  remove: 'Xoá',
  prev: 'Trước',
  next: 'Sau',
  search: 'Tìm kiếm',
  search_placeholder: 'Tìm sản phẩm...',
  search_close: 'Đóng tìm kiếm',
  search_empty: 'Không tìm thấy sản phẩm phù hợp',
  open_menu: 'Mở menu',
  cart: 'Giỏ hàng',
  cart_title: 'Giỏ hàng ({n})',
  cart_empty: 'Giỏ hàng đang trống',
  cart_empty_long: 'Giỏ hàng của bạn đang trống.',
  subtotal: 'Tạm tính',
  shipping_at_checkout: 'Phí vận chuyển tính ở bước thanh toán.',
  checkout: 'Thanh toán',
  // Tài khoản
  login: 'Đăng nhập',
  register: 'Đăng ký',
  logout: 'Đăng xuất',
  account: 'Tài khoản',
  account_of: 'Tài khoản của {name}',
  login_register: 'Đăng nhập / Đăng ký',
  my_orders: 'Đơn hàng của tôi',
  account_info: 'Thông tin tài khoản',
  create_account: 'Tạo tài khoản',
  auth_sub: '{shop} · theo dõi đơn hàng, đặt hàng nhanh hơn',
  login_id: 'Số điện thoại hoặc email',
  full_name: 'Họ và tên',
  phone: 'Số điện thoại',
  email_optional: 'Email (không bắt buộc)',
  password: 'Mật khẩu',
  password_new: 'Mật khẩu (ít nhất 6 ký tự)',
  show_password: 'Hiện mật khẩu',
  hide_password: 'Ẩn mật khẩu',
  no_account: 'Chưa có tài khoản?',
  register_now: 'Đăng ký ngay',
  have_account: 'Đã có tài khoản?',
  login_failed: 'Đăng nhập thất bại.',
  register_failed: 'Đăng ký thất bại.',
  your_account: 'Tài khoản của bạn',
  account_intro: 'Đăng nhập để xem đơn hàng đã đặt và lưu thông tin giao hàng cho lần sau.',
  hello: 'Xin chào, {name}',
  delivery_info: 'Thông tin giao hàng',
  no_orders: 'Bạn chưa có đơn hàng nào.',
  shop_now: 'Mua sắm ngay',
  email: 'Email',
  not_required: 'Không bắt buộc',
  save_info: 'Lưu thông tin',
  saved: 'Đã lưu thông tin.',
  save_failed: 'Không lưu được thông tin.',
  orders_failed: 'Không tải được đơn hàng.',
  items_count: '{n} sản phẩm',
  paid: 'Đã thanh toán',
  // Section mặc định
  cta_default: 'Đặt mua ngay',
  explore: 'Khám phá ngay',
  contact_now: 'Liên hệ ngay',
  buy: 'Đặt mua',
  add_to_cart: 'Thêm vào giỏ',
  out_of_stock: 'Hết hàng',
  products_heading: 'Sản phẩm nổi bật',
  products_soon: 'Sản phẩm sắp ra mắt.',
  features_heading: 'Cam kết dịch vụ',
  testimonials_heading: 'Khách hàng nói gì',
  // Đánh giá sản phẩm + video khách review
  reviews_heading: 'Đánh giá của khách hàng',
  reviews_count: '{n} đánh giá',
  reviews_rating_aria: '{n} trên 5 sao',
  reviews_empty: 'Chưa có đánh giá nào.',
  reviews_filter_all: 'Tất cả',
  reviews_filter_photo: 'Có ảnh / video',
  reviews_filter_star: '{n} sao',
  reviews_sort_featured: 'Nổi bật',
  reviews_sort_newest: 'Mới nhất',
  reviews_sort_top: 'Điểm cao nhất',
  reviews_more: 'Xem thêm đánh giá',
  reviews_loading: 'Đang tải đánh giá...',
  reviews_failed: 'Không tải được đánh giá, vui lòng thử lại.',
  reviews_from: 'Đánh giá từ {source}',
  reviews_variant: 'Phân loại: {variant}',
  reviews_product: 'Sản phẩm: {name}',
  reviews_featured: 'Nổi bật',
  video_reviews_heading: 'Khách hàng trải nghiệm thực tế',
  video_play: 'Phát video',
  call: 'Gọi điện',
  message: 'Nhắn tin',
  chat_zalo: 'Chat Zalo',
  address: 'Địa chỉ',
  subscribe: 'Đăng ký',
  your_email: 'Email của bạn',
  subscribe_thanks: 'Cảm ơn bạn đã đăng ký!',
  email_invalid: 'Email chưa đúng định dạng',
  subscribe_failed: 'Đăng ký chưa thành công, vui lòng thử lại',
  slide_prev: 'Ảnh trước',
  slide_next: 'Ảnh sau',
  slide_n: 'Ảnh {n}',
  page_n: 'Trang {n}',
  // Trang sản phẩm
  product: 'Sản phẩm',
  product_missing: 'Sản phẩm không tồn tại hoặc đã ngừng bán.',
  save_amount: 'Tiết kiệm {amount}',
  in_stock: '● Còn hàng',
  sold_out: '● Tạm hết hàng',
  quantity: 'Số lượng',
  buy_now: 'Mua ngay',
  ship_nationwide: 'Giao hàng toàn quốc',
  check_on_delivery: 'Kiểm tra hàng khi nhận',
  description: 'Mô tả sản phẩm',
  related: 'Có thể bạn cũng thích',
  price_from: 'Từ {price}',
  choose_options: 'Chọn phân loại',
  cart_items_removed: 'Một số sản phẩm trong giỏ đã hết hàng hoặc không còn bán nên đã được bỏ khỏi giỏ.',
  // Thanh toán
  checkout_failed_load: 'Không tải được trang thanh toán.',
  fill_required: 'Vui lòng nhập đủ họ tên, số điện thoại và địa chỉ.',
  cart_is_empty: 'Giỏ hàng đang trống.',
  order_failed: 'Đặt hàng chưa thành công, vui lòng thử lại.',
  shipping_info: 'Thông tin nhận hàng',
  full_name_req: 'Họ và tên *',
  phone_req: 'Số điện thoại *',
  address_req: 'Địa chỉ nhận hàng *',
  address_ph: 'Số nhà, đường, phường/xã, quận/huyện, tỉnh/thành',
  note: 'Ghi chú',
  note_ph: 'Thời gian nhận hàng, yêu cầu đặc biệt...',
  payment_method: 'Phương thức thanh toán',
  cod: 'Thanh toán khi nhận hàng (COD)',
  cod_desc: 'Kiểm tra hàng rồi trả tiền cho shipper',
  vnpay: 'Thanh toán online qua VNPay',
  vnpay_desc: 'Thẻ ATM, Visa/Master, QR ngân hàng',
  order_summary: 'Đơn hàng ({n} sản phẩm)',
  shipping_fee: 'Phí vận chuyển',
  free: 'Miễn phí',
  free_ship_more: 'Mua thêm {amount} để được miễn phí vận chuyển',
  total: 'Tổng cộng',
  pay_vnpay: 'Thanh toán qua VNPay',
  place_order: 'Đặt hàng',
  privacy_note: 'Thông tin của bạn chỉ dùng để giao hàng.',
  card_intl: 'Thẻ quốc tế (Visa, Mastercard, Amex)',
  card_intl_desc: 'Thanh toán an toàn qua Stripe, trả bằng tiền tệ bạn đang xem',
  paypal_desc: 'Tài khoản PayPal hoặc thẻ, trả bằng tiền tệ bạn đang xem',
  pay_paypal: 'Thanh toán qua PayPal',
  pay_card: 'Thanh toán bằng thẻ',
  charged_in_currency: 'Bạn sẽ thanh toán {amount} (đã quy đổi theo tỉ giá hôm nay).',
  retry_pay: 'Thanh toán lại',
  paid_via: 'Đã thanh toán qua {method}',
  amount_charged: 'Số tiền đã trả',
  charged_in_vnd: 'Giá quy đổi để tham khảo. Đơn hàng được thanh toán bằng VND: {amount}.',
  // Zelle / Venmo / Check: khách chuyển tiền thủ công, nhập tên của mình và gửi ảnh chuyển khoản / ảnh check 2 mặt
  method_zelle: 'Zelle',
  method_venmo: 'Venmo',
  method_check: 'Check (séc)',
  zelle_desc: 'Chuyển tiền bằng QR hoặc tài khoản Zelle của shop, rồi gửi ảnh chuyển khoản',
  venmo_desc: 'Chuyển tiền bằng QR hoặc tài khoản Venmo của shop, rồi gửi ảnh chuyển khoản',
  check_desc: 'Viết và ký check, rồi gửi ảnh 2 mặt của check',
  mp_step_send: 'Bước 1: Chuyển đúng số tiền bên dưới tới tài khoản {method} của shop',
  mp_step_send_check: 'Bước 1: Viết và ký check đúng số tiền bên dưới, theo thông tin của shop',
  mp_step_confirm: 'Bước 2: Nhập tên của bạn và gửi ảnh xác nhận',
  mp_amount: 'Số tiền cần trả',
  mp_usd_note: 'Thanh toán bằng USD, quy đổi theo tỉ giá hôm nay.',
  mp_scan_qr: 'Quét mã QR của shop',
  mp_tap_zoom: 'Bấm vào ảnh để phóng to',
  mp_check_sample: 'Check mẫu: xem cách điền và chụp ảnh 2 mặt',
  mp_sample_front: 'Mặt trước (mẫu)',
  mp_sample_back: 'Mặt sau (mẫu)',
  mp_account_name: 'Tên tài khoản',
  mp_zelle_contact: 'Số điện thoại hoặc Gmail Zelle',
  mp_payable_to: 'Ghi check trả cho',
  mp_copy: 'Sao chép',
  mp_copied: 'Đã sao chép',
  mp_name_zv: 'Tên trên tài khoản {method} của bạn *',
  mp_name_check: 'Tên in trên check của bạn *',
  mp_name_ph: 'Đúng như tên hiển thị khi bạn chuyển tiền',
  mp_proof_zv: 'Ảnh chụp màn hình chuyển tiền thành công *',
  mp_proof_front: 'Ảnh check đã ký: mặt trước *',
  mp_proof_back: 'Ảnh check: mặt sau *',
  mp_choose_photo: 'Chọn ảnh',
  mp_replace_photo: 'Đổi ảnh',
  mp_uploading: 'Đang tải ảnh...',
  mp_upload_failed: 'Tải ảnh lên không thành công, vui lòng thử lại.',
  mp_not_image: 'Vui lòng chọn file ảnh (JPG, PNG hoặc WEBP).',
  mp_err_name_zv: 'Vui lòng nhập tên trên tài khoản {method} của bạn.',
  mp_err_name_check: 'Vui lòng nhập tên in trên check của bạn.',
  mp_err_proof_zv: 'Vui lòng gửi ảnh chụp màn hình chuyển tiền thành công.',
  mp_err_proof_check: 'Vui lòng gửi ảnh check đã ký, đủ mặt trước và mặt sau.',
  mp_err_busy: 'Vui lòng đợi ảnh tải lên xong.',
  mp_privacy: 'Ảnh chỉ dùng để shop đối chiếu thanh toán, không hiển thị công khai.',
  mp_place_order: 'Gửi đơn hàng & xác nhận thanh toán',
  mp_received: 'Shop đã nhận được ảnh xác nhận của bạn và sẽ kiểm tra, xác nhận đơn hàng trong thời gian sớm nhất.',
  mp_payer: 'Tên trên giao dịch',
  // Mã giảm giá (trang thanh toán + trang cảm ơn)
  discount_code: 'Mã giảm giá',
  discount_ph: 'Nhập mã giảm giá',
  discount_apply: 'Áp dụng',
  discount_remove: 'Bỏ mã',
  discount_applied: 'Đã áp dụng mã {code}',
  discount_line: 'Giảm giá ({code})',
  dr_not_found: 'Mã giảm giá không tồn tại.',
  dr_paused: 'Mã giảm giá đang tạm dừng.',
  dr_not_started: 'Mã giảm giá chưa đến thời gian áp dụng.',
  dr_expired: 'Mã giảm giá đã hết hạn.',
  dr_used_up: 'Mã giảm giá đã hết lượt sử dụng.',
  dr_min_subtotal: 'Đơn hàng cần tối thiểu {amount} để dùng mã này.',
  dr_no_shipping: 'Đơn này đã được miễn phí vận chuyển nên không cần mã.',
  dr_invalid: 'Mã giảm giá không hợp lệ.',
  dr_too_many: 'Bạn thử mã quá nhiều lần, vui lòng thử lại sau ít phút.',
  zero_total_cod: 'Đơn 0đ chỉ đặt được với thanh toán khi nhận hàng (COD).',
  // Đếm ngược flash sale + popup mã giảm giá
  cd_days: 'Ngày',
  cd_hours: 'Giờ',
  cd_minutes: 'Phút',
  cd_seconds: 'Giây',
  cd_ended: 'Chương trình đã kết thúc',
  cd_no_deadline: 'Chưa đặt thời gian kết thúc',
  pp_get_code: 'Nhận mã giảm giá',
  pp_your_code: 'Mã của bạn',
  pp_saved: 'Mã {code} sẽ tự áp dụng khi bạn thanh toán.',
  pp_no_thanks: 'Để sau',
  pp_continue: 'Tiếp tục mua sắm',
  // Đơn hàng
  order_not_found: 'Không tìm thấy đơn hàng.',
  pay_link_failed: 'Không tạo được liên kết thanh toán.',
  order_success: 'Đặt hàng thành công!',
  payment_failed: 'Thanh toán chưa thành công',
  payment_pending: 'Đang chờ xác nhận thanh toán',
  order_code: 'Mã đơn hàng:',
  will_call: 'Cửa hàng sẽ gọi cho bạn qua số {phone} để xác nhận và giao hàng.',
  order_kept: 'Đơn hàng vẫn được giữ. Bạn có thể thử thanh toán lại.',
  auto_update: 'Nếu bạn đã thanh toán, trang sẽ tự cập nhật trong giây lát.',
  redirecting: 'Đang chuyển...',
  retry_vnpay: 'Thanh toán lại qua VNPay',
  payment: 'Thanh toán',
  pay_on_delivery: 'Khi nhận hàng (COD)',
  paid_vnpay: 'Đã thanh toán qua VNPay',
  st_new: 'Chờ xác nhận',
  st_confirmed: 'Đã xác nhận',
  st_shipping: 'Đang giao',
  st_completed: 'Hoàn tất',
  st_cancelled: 'Đã huỷ',
  // Chọn thị trường
  choose_market: 'Quốc gia / ngôn ngữ',
  rates_note: 'Tỉ giá cập nhật hằng ngày',
  // Trang giỏ hàng
  view_cart: 'Xem giỏ hàng',
  unit_price: 'Đơn giá',
  line_total: 'Thành tiền',
  free_ship_reached: 'Đơn hàng của bạn được miễn phí vận chuyển.',
  // Trang danh mục
  categories: 'Danh mục',
  all_products: 'Tất cả sản phẩm',
  sort_by: 'Sắp xếp',
  sort_manual: 'Nổi bật',
  sort_newest: 'Mới nhất',
  sort_price_asc: 'Giá thấp đến cao',
  sort_price_desc: 'Giá cao đến thấp',
  category_empty: 'Danh mục này chưa có sản phẩm.',
  category_not_found: 'Không tìm thấy danh mục này.',
  // Trang cảm ơn
  thanks_title: 'Cảm ơn bạn đã đặt hàng!',
  thanks_default_message: 'Chúng tôi đã nhận được đơn hàng của bạn và sẽ xử lý ngay.',
  what_next: 'Bước tiếp theo',
  next_confirm: 'Cửa hàng xác nhận đơn hàng với bạn',
  next_ship: 'Đơn hàng được đóng gói và giao đi',
  next_receive: 'Bạn nhận hàng tại địa chỉ đã cung cấp',
  keep_order_code: 'Hãy lưu lại mã đơn hàng để tra cứu khi cần.',
  order_details: 'Chi tiết đơn hàng',
  cookie_text: 'Chúng tôi dùng cookie để đo lường quảng cáo và cải thiện trải nghiệm mua sắm của bạn.',
  cookie_accept: 'Đồng ý',
  cookie_decline: 'Từ chối'
} as const

export type UiKey = keyof typeof UI_VI

// p[id].o: bản dịch tên nhóm phân loại và giá trị (Màu, Đen, Size...) lưu theo CHỮ GỐC → bản dịch
export interface ProductTr {
  name?: string
  description?: string
  o?: Record<string, string>
}

export interface SiteI18n {
  markets: string[]
  default?: string
  tr: Record<string, { b?: Record<string, Record<string, string>>; p?: Record<string, ProductTr>; ui?: Record<string, string> }>
}

export function parseI18n(raw?: string | null): SiteI18n {
  try {
    const v = JSON.parse(raw || '{}')
    return { markets: Array.isArray(v.markets) ? v.markets : [], default: v.default, tr: v.tr && typeof v.tr === 'object' ? v.tr : {} }
  } catch {
    return { markets: [], tr: {} }
  }
}

// ----------------------------------------------------------------- Trạng thái ngôn ngữ / tiền tệ

export const locale = reactive({
  slug: '',
  market: 'vn',
  lang: 'vi',
  currency: 'VND',
  tag: 'vi-VN',
  markets: ['vn'] as string[],
  i18n: { markets: [], tr: {} } as SiteI18n,
  rates: {} as Record<string, number>,
  ratesUpdated: ''
})

let ratesLoading: Promise<void> | null = null
// Trang thanh toán Zelle / Venmo / Check cần tỉ giá USD kể cả khi khách đang xem bằng VND
export function ensureRates(): Promise<void> {
  return loadRates()
}
function loadRates() {
  if (ratesLoading) return ratesLoading
  ratesLoading = api
    .get('/storefront/public/rates')
    .then(({ data }) => {
      locale.rates = data.rates || {}
      locale.ratesUpdated = data.updated_at || ''
    })
    .catch(() => {
      ratesLoading = null // thử lại lần sau
    })
  return ratesLoading
}

const mkKey = (slug: string) => `pp_mk_${slug}`

function applyMarket(code: string) {
  const mk = MARKET_BY_CODE.get(code) || MARKET_BY_CODE.get('vn')!
  locale.market = mk.code
  locale.lang = mk.lang
  locale.currency = mk.currency
  locale.tag = mk.locale
  setMarketCtx(mk.lang, mk.code)
  if (typeof document !== 'undefined') document.documentElement.lang = mk.lang
  if (mk.currency !== 'VND') loadRates()
}

// Gọi khi tải website: chọn thị trường đã lưu, hoặc theo ngôn ngữ trình duyệt, hoặc mặc định
export function initLocale(slug: string, i18n: SiteI18n) {
  const enabled = ['vn', ...i18n.markets.filter((c) => c !== 'vn' && MARKET_BY_CODE.has(c))]
  locale.markets = enabled
  locale.i18n = i18n
  if (locale.slug === slug && enabled.includes(locale.market)) return
  locale.slug = slug
  let pick = ''
  try {
    pick = localStorage.getItem(mkKey(slug)) || ''
  } catch {
    /* bỏ qua */
  }
  if (!enabled.includes(pick)) {
    pick = ''
    const nav = typeof navigator !== 'undefined' ? navigator.languages || [navigator.language] : []
    for (const l of nav) {
      const [lang, country] = String(l).toLowerCase().split('-')
      const cands = enabled.map((c) => MARKET_BY_CODE.get(c)!).filter((m) => m.lang === lang || (lang === 'no' && m.lang === 'nb'))
      const exact = cands.find((m) => country && (m.code === country || m.code.startsWith(country + '-') || m.locale.toLowerCase().endsWith('-' + country)))
      const found = exact || cands[0]
      if (found) {
        pick = found.code
        break
      }
    }
  }
  if (!pick) pick = i18n.default && enabled.includes(i18n.default) ? i18n.default : 'vn'
  applyMarket(pick)
}

export function setMarket(code: string) {
  if (!locale.markets.includes(code)) return
  applyMarket(code)
  track('market_change', { l: code })
  try {
    localStorage.setItem(mkKey(locale.slug), code)
  } catch {
    /* bỏ qua */
  }
}

export function currentMarket(): Market {
  return MARKET_BY_CODE.get(locale.market) || MARKET_BY_CODE.get('vn')!
}

// ----------------------------------------------------------------- Chữ & tiền

// Bản dịch chữ cố định của một ngôn ngữ: bản của chủ shop / AI trước, rồi bản dựng sẵn (tiếng Anh), cuối cùng mới là tiếng Việt
export function uiText(lang: string, key: UiKey, i18n: SiteI18n = locale.i18n): string {
  if (lang === 'vi') return UI_VI[key] || key
  return i18n.tr[lang]?.ui?.[key] || (lang === 'en' ? UI_EN[key] : '') || UI_VI[key] || key
}

export function t(key: UiKey, vars?: Record<string, string | number>): string {
  let s: string = uiText(locale.lang, key)
  if (vars) for (const [k, v] of Object.entries(vars)) s = s.split(`{${k}}`).join(String(v))
  return s
}

export function formatVndPlain(n: number): string {
  return new Intl.NumberFormat('vi-VN').format(Math.max(0, Math.round(n || 0))) + 'đ'
}

// Giá (gốc VND) theo tiền tệ đang chọn
export function money(vnd: number): string {
  const cur = locale.currency
  const rate = locale.rates[cur]
  if (cur === 'VND' || !rate) return formatVndPlain(vnd)
  try {
    return new Intl.NumberFormat(locale.tag, { style: 'currency', currency: cur }).format(Math.max(0, vnd || 0) * rate)
  } catch {
    return formatVndPlain(vnd)
  }
}

// Giá hiển thị trên thẻ sản phẩm: sản phẩm có biến thể khác giá hiện "Từ <giá thấp nhất>"
export function priceLabel(p: { price: number; price_max?: number; variant_count?: number }): string {
  if ((p.variant_count || 0) > 0 && (p.price_max || 0) > p.price) return t('price_from', { price: money(p.price) })
  return money(p.price)
}

export function isForeignCurrency(): boolean {
  return locale.currency !== 'VND' && !!locale.rates[locale.currency]
}

export function formatDate(s: string): string {
  const d = new Date(s)
  return isNaN(d.getTime()) ? '' : d.toLocaleString(locale.tag, { day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit' })
}

// ----------------------------------------------------------------- Áp bản dịch lên nội dung

function setPath(obj: any, path: string, value: string) {
  const parts = path.split('.')
  let cur = obj
  for (let i = 0; i < parts.length - 1; i++) {
    const k = /^\d+$/.test(parts[i]!) ? Number(parts[i]) : parts[i]!
    if (cur == null || typeof cur !== 'object') return
    cur = cur[k as any]
  }
  const last = parts[parts.length - 1]!
  const k = /^\d+$/.test(last) ? Number(last) : last
  if (cur && typeof cur === 'object' && typeof cur[k as any] === 'string') cur[k as any] = value
}

export function localizeBlocks(blocks: StoreBlock[], lang = locale.lang, i18n = locale.i18n): StoreBlock[] {
  const tb = lang !== 'vi' ? i18n.tr[lang]?.b : undefined
  if (!tb) return blocks
  return blocks.map((b) => {
    const tr = tb[b.id]
    if (!tr) return b
    const copy: StoreBlock = { ...b, data: JSON.parse(JSON.stringify(b.data || {})) }
    for (const [path, text] of Object.entries(tr)) if (text) setPath(copy.data, path, text)
    return copy
  })
}

// Tên nhóm phân loại / giá trị theo ngôn ngữ đang chọn (không có bản dịch thì giữ chữ gốc)
export function optionText(pid: number, text: string, lang = locale.lang, i18n = locale.i18n): string {
  const o = lang !== 'vi' ? i18n.tr[lang]?.p?.[String(pid)]?.o : undefined
  return (o && o[text]) || text
}

// "Đen / L" → từng phần được dịch riêng
export function variantLabel(pid: number, title: string | undefined): string {
  return (title || '')
    .split(' / ')
    .map((s) => optionText(pid, s))
    .join(' / ')
}

export function localizeProducts<
  T extends { id: number; name: string; description?: string; summary?: string; options?: ProductOption[]; variants?: PublicVariant[] }
>(products: T[], lang = locale.lang, i18n = locale.i18n): T[] {
  const tp = lang !== 'vi' ? i18n.tr[lang]?.p : undefined
  if (!tp) return products
  return products.map((p) => {
    const tr = tp[String(p.id)]
    if (!tr) return p
    const o = tr.o
    const tx = (s: string) => (o && o[s]) || s
    return {
      ...p,
      name: tr.name || p.name,
      description: tr.description ?? p.description,
      summary: tr.description ? summaryFromHtml(tr.description) : p.summary,
      // phân loại: dịch tên nhóm, giá trị và tên biến thể (id không đổi nên lựa chọn của khách được giữ)
      ...(o && p.options ? { options: p.options.map((g) => ({ name: tx(g.name), values: g.values.map(tx) })) } : {}),
      ...(o && p.variants ? { variants: p.variants.map((v) => ({ ...v, title: v.option_values.map(tx).join(' / '), option_values: v.option_values.map(tx) })) } : {})
    }
  })
}

// ----------------------------------------------------------------- Thu thập chữ cần dịch (trình chỉnh sửa)

const SKIP_KEYS = new Set([
  'style', '_text', 'layout', 'type', 'icon', 'source', 'buy_mode', 'right_mode', 'account_style', 'brand_size', 'height',
  'image_side', 'align', 'html', 'embed', 'pad', 'bg', 'text_color', 'color', 'css', 'id', 'socials', 'price', 'compare_price',
  'phone', 'email', 'url', 'link', 'href', 'video', 'map', 'map_embed', 'logo_height', 'columns_count',
  'bg_focus', 'speed', // lựa chọn dạng chữ của banner nền ảnh / carousel: không dịch
  'tags', // thẻ lọc sản phẩm của section Sản phẩm: so khớp với thẻ gốc của sản phẩm nên không dịch
  'default_sort', // kiểu sắp xếp mặc định của trang danh mục (manual / newest / price_asc / price_desc)
  'kind', 'src', 'sort', 'ratio', // section đánh giá / video review: loại video, địa chỉ phát, kiểu sắp xếp, tỉ lệ khung — không phải chữ cho khách đọc
  'end_at', 'expired_mode', 'trigger', 'code', // đếm ngược / popup mã giảm giá: hạn kết thúc, kiểu hết hạn, thời điểm hiện, MÃ giảm giá (dịch thì khách gõ sai mã)
  // tên riêng / địa chỉ: giữ nguyên
  'brand_name', 'company', 'address'
])

function isTranslatable(key: string, v: string): boolean {
  if (SKIP_KEYS.has(key) || /(_url|_link|_embed|_id|_color)$/.test(key)) return false
  const s = v.trim()
  if (!s || s.length > 4000) return false
  if (/^(https?:|mailto:|tel:|#|\/)/i.test(s)) return false
  if (/^#[0-9a-f]{3,8}$/i.test(s)) return false
  return /\p{L}/u.test(s)
}

// {blockId: {path: text}}
export function collectBlockTexts(blocks: StoreBlock[]): Record<string, Record<string, string>> {
  const out: Record<string, Record<string, string>> = {}
  const walk = (v: any, path: string[], blockId: string, key: string) => {
    if (typeof v === 'string') {
      if (isTranslatable(key, v)) (out[blockId] ||= {})[path.join('.')] = v
    } else if (Array.isArray(v)) {
      v.forEach((x, i) => walk(x, [...path, String(i)], blockId, key))
    } else if (v && typeof v === 'object') {
      for (const [k, x] of Object.entries(v)) {
        if (SKIP_KEYS.has(k)) continue
        walk(x, [...path, k], blockId, k)
      }
    }
  }
  for (const b of blocks) walk(b.data || {}, [], b.id, '')
  return out
}

export function collectProductTexts(products: PublicProduct[]): Record<string, { name?: string; description?: string; options?: string[] }> {
  const out: Record<string, { name?: string; description?: string; options?: string[] }> = {}
  for (const p of products) {
    const e: { name?: string; description?: string; options?: string[] } = {}
    if (p.name?.trim()) e.name = p.name
    if ((p as any).description?.trim()) e.description = (p as any).description
    // Tên nhóm phân loại + giá trị (Màu, Đen, Size, XL...): mỗi chữ gốc dịch một lần
    const opts = [...new Set((p.options || []).flatMap((o) => [o.name, ...o.values]).map((s) => s.trim()).filter((s) => /\p{L}/u.test(s)))]
    if (opts.length) e.options = opts
    if (e.name || e.description || e.options) out[String(p.id)] = e
  }
  return out
}

// Trình chỉnh sửa: xem trước website bằng một ngôn ngữ (tiền tệ = thị trường đầu tiên dùng ngôn ngữ đó)
export function previewLocale(lang: string, i18n: SiteI18n) {
  locale.i18n = i18n
  locale.lang = lang
  const mk = [...i18n.markets, 'vn'].map((c) => MARKET_BY_CODE.get(c)).find((x) => x && x.lang === lang)
  locale.market = mk?.code || 'vn'
  locale.currency = mk?.currency || 'VND'
  locale.tag = mk?.locale || 'vi-VN'
  if (locale.currency !== 'VND') loadRates()
}
