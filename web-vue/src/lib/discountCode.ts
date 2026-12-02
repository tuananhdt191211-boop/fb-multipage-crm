// Mã giảm giá khách đã nhận (từ popup, hoặc từ link quảng cáo dạng ?discount=MÃ): lưu trên máy khách và tự áp dụng ở trang thanh toán.
// Chỉ là gợi ý đã lưu: số tiền giảm luôn do máy chủ tính lại khi đặt hàng (xem backend shop_discounts.go).
const CODE_RE = /^[A-Za-z0-9][A-Za-z0-9_-]{2,31}$/
const key = (slug: string) => `pp_disc_${slug}`

export function savedDiscount(slug: string): string {
  try {
    return localStorage.getItem(key(slug)) || ''
  } catch {
    return ''
  }
}

export function saveDiscount(slug: string, code: string) {
  const c = code.trim().toUpperCase()
  if (!CODE_RE.test(c)) return
  try {
    localStorage.setItem(key(slug), c)
  } catch {
    /* bỏ qua */
  }
}

export function clearDiscount(slug: string) {
  try {
    localStorage.removeItem(key(slug))
  } catch {
    /* bỏ qua */
  }
}

// Link quảng cáo / chia sẻ dạng https://cuahang.vn/?discount=SALE10 (hoặc ?coupon=SALE10): nhớ mã để tự áp dụng khi thanh toán
export function captureDiscountFromUrl(slug: string) {
  if (typeof window === 'undefined') return
  const q = new URLSearchParams(window.location.search)
  const code = q.get('discount') || q.get('coupon')
  if (code) saveDiscount(slug, code)
}
