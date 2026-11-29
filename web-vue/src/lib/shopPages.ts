// Trang mua hàng của website: giỏ hàng (/cart), trang cảm ơn sau khi đặt hàng, trang danh mục (/c/<slug>).
// Bố cục cố định; chủ shop chỉ chỉnh vài ô (xem backend site_shop_pages.go). Các chữ trong cài đặt được dịch như mọi chữ khác:
// bản dịch gắn theo id section nên mỗi trang được coi như một "section giả" (sys-cart, sys-thanks).
import { locale, localizeBlocks, type SiteI18n } from './i18n'
import type { StoreBlock } from '../types/store'

export type CategorySort = 'manual' | 'newest' | 'price_asc' | 'price_desc'

export interface ShopPages {
  cart: { title: string; note: string; hide_related: boolean }
  thanks: { title: string; message: string; cta_label: string; cta_link: string; hide_related: boolean }
  category: { default_sort: CategorySort }
}

export const CATEGORY_SORTS: CategorySort[] = ['manual', 'newest', 'price_asc', 'price_desc']

export function defaultShopPages(): ShopPages {
  return {
    cart: { title: '', note: '', hide_related: false },
    thanks: { title: '', message: '', cta_label: '', cta_link: '', hide_related: false },
    category: { default_sort: 'manual' }
  }
}

const str = (v: unknown) => (typeof v === 'string' ? v : '')

export function parseShopPages(raw: string | undefined | null): ShopPages {
  const d = defaultShopPages()
  try {
    const v = JSON.parse(raw || '{}')
    if (!v || typeof v !== 'object') return d
    const sort = str(v.category?.default_sort) as CategorySort
    return {
      cart: { title: str(v.cart?.title), note: str(v.cart?.note), hide_related: !!v.cart?.hide_related },
      thanks: {
        title: str(v.thanks?.title),
        message: str(v.thanks?.message),
        cta_label: str(v.thanks?.cta_label),
        cta_link: str(v.thanks?.cta_link),
        hide_related: !!v.thanks?.hide_related
      },
      category: { default_sort: CATEGORY_SORTS.includes(sort) ? sort : 'manual' }
    }
  } catch {
    return d
  }
}

// Phần chữ của cài đặt dưới dạng "section giả" để dùng chung bộ thu thập / áp bản bản dịch
export function shopPseudoBlocks(s: ShopPages): StoreBlock[] {
  const mk = (id: string, data: Record<string, unknown>) => ({ id, type: 'shop_page' as unknown as StoreBlock['type'], enabled: true, data })
  return [mk('sys-cart', { title: s.cart.title, note: s.cart.note }), mk('sys-thanks', { title: s.thanks.title, message: s.thanks.message, cta_label: s.thanks.cta_label })]
}

// Cài đặt đã dịch theo ngôn ngữ đang chọn
export function localizeShop(s: ShopPages, lang = locale.lang, i18n: SiteI18n = locale.i18n): ShopPages {
  if (lang === 'vi') return s
  const [cart, thanks] = localizeBlocks(shopPseudoBlocks(s), lang, i18n)
  return {
    ...s,
    cart: { ...s.cart, title: str(cart!.data.title), note: str(cart!.data.note) },
    thanks: { ...s.thanks, title: str(thanks!.data.title), message: str(thanks!.data.message), cta_label: str(thanks!.data.cta_label) }
  }
}
