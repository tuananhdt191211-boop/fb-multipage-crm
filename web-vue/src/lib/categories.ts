// Danh mục sản phẩm: liên kết category:<id>, bản dịch, sắp xếp.
// Danh mục là dữ liệu sống (như sản phẩm): trang chủ trả danh sách danh mục đang hiện và mỗi sản phẩm mang category_ids,
// nên trang /c/<slug> chỉ cần lọc danh sách sản phẩm đã tải — không có API riêng cho từng danh mục.
import { locale, localizeBlocks, type SiteI18n } from './i18n'
import type { CategorySort } from './shopPages'
import type { PublicCategory, PublicProduct, StoreBlock } from '../types/store'

// Liên kết tới danh mục trong ô liên kết của section / menu: category:<id> (theo id nên đổi đường dẫn không làm gãy liên kết)
export const CATEGORY_LINK_RE = /^category:(\d{1,10})$/i

// Dòng danh mục trong trình quản lý (chủ shop thấy cả danh mục đang ẩn)
export interface AdminCategory {
  id: number
  slug: string
  name: string
  description: string
  image_url: string
  position: number
  is_active: boolean
  product_ids: number[]
}

export const MAX_CATEGORIES = 100

// Danh mục của website đang xem (đặt khi tải website) — để đổi category:<id> thành /c/<slug> ở mọi chỗ có ô liên kết
const known = { slug: '', list: [] as PublicCategory[] }

export function setSiteCategories(slug: string, list: PublicCategory[]) {
  known.slug = slug
  known.list = list
}

export function categorySlugById(siteSlug: string, id: number): string {
  return known.slug === siteSlug ? known.list.find((c) => c.id === id)?.slug || '' : ''
}

// Gợi ý liên kết danh mục trong ô nhập link của trình chỉnh sửa
export function categoryLinkOptions(cats: Pick<AdminCategory, 'id' | 'name' | 'is_active'>[]): { value: string; label: string }[] {
  return cats.map((c) => ({ value: `category:${c.id}`, label: c.is_active ? c.name : `${c.name} (đang ẩn)` }))
}

// Bản dịch gắn theo id section: mỗi danh mục là một "section giả" cat-<id> (tên + mô tả)
export function categoryPseudoBlocks(cats: { id: number; name: string; description?: string }[]): StoreBlock[] {
  return cats.map((c) => ({
    id: 'cat-' + c.id,
    type: 'category' as unknown as StoreBlock['type'],
    enabled: true,
    data: { name: c.name, description: c.description || '' }
  }))
}

// Danh mục đã dịch theo ngôn ngữ đang chọn
export function localizeCategories<T extends { id: number; name: string; description: string }>(cats: T[], lang = locale.lang, i18n: SiteI18n = locale.i18n): T[] {
  if (!cats.length || lang === 'vi') return cats
  const loc = localizeBlocks(categoryPseudoBlocks(cats), lang, i18n)
  return cats.map((c, i) => ({ ...c, name: String(loc[i]!.data.name ?? c.name), description: String(loc[i]!.data.description ?? c.description) }))
}

// Sắp xếp sản phẩm trong trang danh mục. manual = thứ tự chủ shop đặt (giữ nguyên); newest = mới thêm trước (id lớn trước)
export function sortProducts(list: PublicProduct[], mode: CategorySort): PublicProduct[] {
  const out = [...list]
  if (mode === 'newest') out.sort((a, b) => b.id - a.id)
  else if (mode === 'price_asc') out.sort((a, b) => a.price - b.price || a.id - b.id)
  else if (mode === 'price_desc') out.sort((a, b) => b.price - a.price || a.id - b.id)
  return out
}
