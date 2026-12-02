// Mức miễn phí vận chuyển của cửa hàng (0 = không có), lấy từ cài đặt thanh toán; nhớ 60 giây để giỏ hàng trượt mở nhiều lần không gọi lại
import { api } from './api'

const cache = new Map<string, { at: number; freeFrom: number }>()

export async function loadFreeShipFrom(slug: string): Promise<number> {
  const hit = cache.get(slug)
  if (hit && Date.now() - hit.at < 60_000) return hit.freeFrom
  try {
    const { data } = await api.get('/storefront/public/checkout-config', { params: { slug } })
    const freeFrom = Number(data.free_ship_from) > 0 && Number(data.shipping_fee) > 0 ? Number(data.free_ship_from) : 0
    cache.set(slug, { at: Date.now(), freeFrom })
    return freeFrom
  } catch {
    return 0
  }
}
