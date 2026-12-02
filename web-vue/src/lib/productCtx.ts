// Ngữ cảnh sản phẩm cho các section của MẪU TRANG SẢN PHẨM (product_main, product_description, product_related):
// ô màu (swatch), dữ liệu xem thử trong trình chỉnh sửa (sản phẩm thật hoặc sản phẩm mẫu).
import type { AdminProduct, PublicProduct, PublicVariant, StoreBlock } from '../types/store'

// Tên màu phổ biến (tiếng Việt không dấu / tiếng Anh) → mã màu. Giá trị phân loại chứa "#rrggbb" thì dùng luôn mã đó.
const COLORS: Record<string, string> = {
  den: '#111827', black: '#111827',
  trang: '#ffffff', white: '#ffffff', 'trang nga': '#f4f1ea', ivory: '#f4f1ea', 'off white': '#f4f1ea', offwhite: '#f4f1ea',
  do: '#dc2626', red: '#dc2626', 'do do': '#b91c1c', 'do tuoi': '#ef4444', 'do ruou': '#7f1d1d', burgundy: '#7f1d1d',
  'xanh duong': '#2563eb', blue: '#2563eb', 'xanh navy': '#1e3a8a', navy: '#1e3a8a', 'xanh den': '#1e3a8a', 'xanh bien': '#0ea5e9', 'xanh da troi': '#38bdf8', 'xanh coban': '#1d4ed8',
  'xanh la': '#16a34a', green: '#16a34a', 'xanh reu': '#4d7c0f', olive: '#4d7c0f', 'xanh mint': '#6ee7b7', mint: '#6ee7b7', 'xanh ngoc': '#14b8a6', teal: '#14b8a6',
  vang: '#eab308', yellow: '#eab308', 'vang kim': '#d4af37', gold: '#d4af37',
  cam: '#f97316', orange: '#f97316',
  hong: '#ec4899', pink: '#ec4899', 'hong phan': '#f9a8d4', 'hong pastel': '#fbcfe8',
  tim: '#9333ea', purple: '#9333ea', violet: '#7c3aed', 'tim than': '#6b21a8',
  nau: '#92400e', brown: '#92400e', 'nau cafe': '#78350f', coffee: '#78350f',
  xam: '#6b7280', gray: '#6b7280', grey: '#6b7280', 'xam nhat': '#d1d5db', 'xam dam': '#374151', 'xam tro': '#9ca3af',
  be: '#d6c7a1', beige: '#d6c7a1', kem: '#f5f0e1', cream: '#f5f0e1',
  bac: '#cbd5e1', silver: '#cbd5e1', 'ghi': '#9ca3af', 'ghi sang': '#d1d5db', 'ghi dam': '#4b5563'
}

const strip = (s: string) =>
  s
    .toLowerCase()
    .normalize('NFD')
    .replace(/[̀-ͯ]/g, '')
    .replace(/đ/g, 'd')
    .replace(/[^a-z0-9#\s]/g, ' ')
    .replace(/\s+/g, ' ')
    .trim()

// Nhóm phân loại là "màu"? (Màu, Màu sắc, Color, Colour...)
export function isColorGroup(name: string): boolean {
  const k = strip(name)
  return /^(mau|color|colour)\b/.test(k) || k.includes(' mau') || k.includes('color')
}

// Mã màu của một giá trị (vd. "Đen" → #111827); không nhận ra thì ''
export function colorOf(value: string): string {
  const hex = /#([0-9a-f]{6}|[0-9a-f]{3})\b/i.exec(value)
  if (hex) return '#' + hex[1]
  const k = strip(value.replace(/#[0-9a-f]{3,6}/gi, ''))
  if (COLORS[k]) return COLORS[k]!
  // "Đen nhám", "Áo đen", "Black / M": thử từng cụm 2 rồi 1 từ
  const w = k.split(' ')
  for (let n = Math.min(2, w.length); n >= 1; n--) {
    for (let i = 0; i + n <= w.length; i++) {
      const c = COLORS[w.slice(i, i + n).join(' ')]
      if (c) return c
    }
  }
  return ''
}

export interface Swatch {
  image?: string
  color?: string
}

// Ô chọn của một giá trị: ảnh của biến thể đầu tiên có giá trị đó (nếu có), không thì màu theo tên, không có thì null (hiện nút chữ)
export function swatchOf(variants: PublicVariant[], p: number, value: string): Swatch | null {
  const v = variants.find((x) => x.option_values[p] === value && x.image_url)
  if (v?.image_url) return { image: v.image_url, color: colorOf(value) || undefined }
  const color = colorOf(value)
  return color ? { color } : null
}

// ---- Bố cục bên trong section "Thông tin sản phẩm" (kéo thả từng phần) ----
// Mỗi phần nằm ở một trong hai cột: 'info' (cột thông tin) hoặc 'gallery' (bên dưới ảnh). Thứ tự lưu ở data.info_order / data.gallery_order.
// flag: công tắc ẩn / hiện của phần đó (không có = luôn hiện, vd. phân loại và nút mua là bắt buộc để mua được).
export interface ProductPart {
  k: string
  label: string
  flag?: string
  def?: boolean // giá trị mặc định của công tắc khi chưa đặt
}
export const PRODUCT_PARTS: ProductPart[] = [
  { k: 'title', label: 'Tên sản phẩm', flag: 'show_title' },
  { k: 'rating', label: 'Điểm đánh giá ★', flag: 'show_rating' },
  { k: 'price', label: 'Giá', flag: 'show_price' },
  { k: 'summary', label: 'Tóm tắt', flag: 'show_summary', def: false },
  { k: 'options', label: 'Chọn phân loại (Màu, Size...)' },
  { k: 'stock', label: 'Còn hàng / hết hàng', flag: 'show_stock' },
  { k: 'buy', label: 'Số lượng + nút mua' },
  { k: 'trust', label: 'Dòng cam kết', flag: 'show_trust' },
  { k: 'sku', label: 'Mã SKU', flag: 'show_sku' },
  { k: 'description', label: 'Mô tả sản phẩm', flag: 'show_description', def: false }
]
const PART_KEYS = new Set(PRODUCT_PARTS.map((p) => p.k))

// Thứ tự hai cột từ dữ liệu section: bỏ khoá lạ / trùng, phần chưa xếp (dữ liệu cũ) nối vào cuối cột thông tin theo thứ tự mặc định
export function productPartLayout(data: Record<string, any> | undefined): { info: string[]; gallery: string[] } {
  const seen = new Set<string>()
  const clean = (v: unknown) =>
    (Array.isArray(v) ? v : []).filter((k): k is string => typeof k === 'string' && PART_KEYS.has(k) && !seen.has(k) && !!seen.add(k))
  const gallery = clean(data?.gallery_order)
  const info = clean(data?.info_order)
  for (const p of PRODUCT_PARTS) if (!seen.has(p.k)) info.push(p.k)
  return { info, gallery }
}

export function partOn(data: Record<string, any> | undefined, k: string): boolean {
  const p = PRODUCT_PARTS.find((x) => x.k === k)
  if (!p?.flag) return true
  if (k === 'trust' && data?.trust_mode === 'none') return false
  const v = data?.[p.flag]
  return v === undefined ? p.def !== false : v !== false
}

// Bố cục trang sản phẩm khi website CHƯA có mẫu nào (cùng các section như mẫu "product-default" ở máy chủ, site_product_templates.go)
export const DEFAULT_PRODUCT_BLOCKS: StoreBlock[] = [
  {
    id: 'default-product-main',
    type: 'product_main',
    enabled: true,
    data: { show_breadcrumb: true, color_swatches: true, gallery_zoom: true, gallery_sticky: true, gallery_style: 'thumbs_bottom', trust_mode: 'default' }
  },
  { id: 'default-product-description', type: 'product_description', enabled: true, data: { heading: '', layout: 'plain' } },
  {
    id: 'default-product-reviews',
    type: 'reviews',
    enabled: true,
    data: { heading: '', source: 'auto', product_id: 0, layout: 'list', per_page: 6, sort: 'featured', show_summary: true, show_filters: true, show_media: true, show_variant: true, show_source: true, show_product: true }
  },
  { id: 'default-product-related', type: 'product_related', enabled: true, data: { count: 4 } }
]

// ---- Dữ liệu xem thử trong trình chỉnh sửa ----

const stripTags = (h: string) => h.replace(/<[^>]*>/g, ' ').replace(/\s+/g, ' ').trim()

// Sản phẩm của chủ shop (admin) → dạng khách thấy
export function adminToPublicProduct(p: AdminProduct): PublicProduct {
  const opts = (p.options || []).filter((o) => o.name && o.values?.length)
  const variants: PublicVariant[] = opts.length
    ? (p.variants || []).map((v) => ({
        id: v.id,
        title: v.title,
        option_values: [v.option1, v.option2, v.option3].slice(0, opts.length),
        price: v.price,
        compare_price: v.compare_price,
        in_stock: v.stock !== 0,
        image_url: v.image_url || '',
        sku: v.sku || ''
      }))
    : []
  return {
    id: p.id,
    name: p.name,
    description: p.description,
    summary: stripTags(p.description || '').slice(0, 200),
    price: p.price,
    price_max: p.price_max || p.price,
    variant_count: variants.length,
    compare_price: p.compare_price,
    image_url: p.image_url,
    in_stock: p.stock !== 0,
    media: p.media,
    sku: p.sku,
    options: variants.length ? opts : [],
    variants,
    tags: (p.tags || '').split(',').map((s) => s.trim()).filter(Boolean)
  }
}

// Sản phẩm mẫu (website chưa có sản phẩm nào): có Màu + Size để xem thử ô màu, nút chọn size
export function sampleProduct(): PublicProduct {
  const colors = ['Đen', 'Trắng', 'Đỏ']
  const sizes = ['S', 'M', 'L']
  const variants: PublicVariant[] = []
  let id = 1
  for (const c of colors) {
    for (const s of sizes) {
      variants.push({ id: id++, title: `${c} / ${s}`, option_values: [c, s], price: 299000, compare_price: 399000, in_stock: !(c === 'Đỏ' && s === 'L'), image_url: '', sku: `MAU-${c[0]}${s}` })
    }
  }
  return {
    id: 0,
    name: 'Sản phẩm mẫu (xem thử)',
    description:
      '<p>Đây là sản phẩm mẫu để bạn xem thử bố cục. Khi website có sản phẩm thật, hãy chọn một sản phẩm ở ô "Xem thử với" phía trên khung trang.</p><ul><li>Chất liệu mềm, thoáng khí</li><li>Form rộng thoải mái</li><li>Giặt máy được</li></ul>',
    summary: 'Sản phẩm mẫu để xem thử bố cục trang sản phẩm.',
    price: 299000,
    price_max: 299000,
    variant_count: variants.length,
    compare_price: 399000,
    image_url: '',
    in_stock: true,
    media: [],
    sku: 'MAU-001',
    options: [
      { name: 'Màu', values: colors },
      { name: 'Size', values: sizes }
    ],
    variants,
    tags: []
  }
}
