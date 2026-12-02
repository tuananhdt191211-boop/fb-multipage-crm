// Kiểu chữ toàn trang (Typography) -> CSS áp dụng trong khung .pp-store
import { fontStack, isKnownFont } from './fonts'
import type { SiteTheme, StoreBlock, ThemeNeutral, ThemeRadius, ThemeTag, ThemeTypo } from '../types/store'

// Bảng xám trung tính: website chỉ dùng họ màu "slate" của Tailwind (nền, viền, chữ phụ) nên đổi 11 sắc độ này là đổi cả "tông" website.
// Giá trị chữ (500+) đủ tương phản trên nền trắng (≥ 4.5:1). Phải khớp allowedThemeNeutral ở backend (site_theme.go).
export const NEUTRALS: Record<ThemeNeutral, { label: string; shades: Record<string, string> }> = {
  zinc: { label: 'Xám trung tính', shades: { 50: '#fafafa', 100: '#f4f4f5', 200: '#e4e4e7', 300: '#d4d4d8', 400: '#a1a1aa', 500: '#71717a', 600: '#52525b', 700: '#3f3f46', 800: '#27272a', 900: '#18181b', 950: '#09090b' } },
  stone: { label: 'Xám đá ấm', shades: { 50: '#fafaf9', 100: '#f5f5f4', 200: '#e7e5e4', 300: '#d6d3d1', 400: '#a8a29e', 500: '#78716c', 600: '#57534e', 700: '#44403c', 800: '#292524', 900: '#1c1917', 950: '#0c0a09' } },
  sand: { label: 'Cát / kem', shades: { 50: '#fcf9f4', 100: '#f6efe3', 200: '#eaddc6', 300: '#d9c6a3', 400: '#b9a27b', 500: '#7f6e50', 600: '#66573f', 700: '#564936', 800: '#3b3225', 900: '#281f15', 950: '#17110a' } },
  sage: { label: 'Xanh lá nhạt', shades: { 50: '#f6f8f5', 100: '#eaf0e8', 200: '#d4e0d1', 300: '#b3c8ae', 400: '#86a381', 500: '#5f7b5a', 600: '#4a6247', 700: '#3a4e38', 800: '#293829', 900: '#1b261c', 950: '#0f170f' } },
  rose: { label: 'Hồng phấn', shades: { 50: '#fff7f8', 100: '#fdecef', 200: '#f8d6dc', 300: '#efb7c2', 400: '#d98a99', 500: '#94606c', 600: '#7a4d59', 700: '#5f3b45', 800: '#432a31', 900: '#2d1c21', 950: '#1a0f12' } },
  ocean: { label: 'Xanh biển nhạt', shades: { 50: '#f5f9fc', 100: '#e7f0f7', 200: '#cfe0ee', 300: '#aac5dc', 400: '#7aa0c1', 500: '#547a9e', 600: '#416080', 700: '#324b66', 800: '#223548', 900: '#15222f', 950: '#0b1219' } }
}

// Bo góc: thay các biến --radius-* mà rounded-md … rounded-3xl của Tailwind đọc (rounded-full vẫn tròn hẳn: ảnh đại diện, nhãn, chấm)
export const RADII: Record<ThemeRadius, { label: string; vars: Record<string, string> }> = {
  sharp: { label: 'Sắc cạnh', vars: { sm: '0', md: '0', lg: '0', xl: '0', '2xl': '0', '3xl': '0' } },
  slight: { label: 'Bo nhẹ', vars: { sm: '0.125rem', md: '0.1875rem', lg: '0.25rem', xl: '0.375rem', '2xl': '0.5rem', '3xl': '0.75rem' } },
  round: { label: 'Bo tròn', vars: { sm: '0.375rem', md: '0.5rem', lg: '0.75rem', xl: '1.125rem', '2xl': '1.5rem', '3xl': '2.25rem' } }
}

export const HEX_RE = /^#[0-9a-f]{6}$/i

export const themeTags: { tag: ThemeTag; label: string; sample: string }[] = [
  { tag: 'h1', label: 'Tiêu đề H1', sample: 'Tiêu đề lớn nhất' },
  { tag: 'h2', label: 'Tiêu đề H2', sample: 'Tiêu đề mục' },
  { tag: 'h3', label: 'Tiêu đề H3', sample: 'Tiêu đề nhỏ' },
  { tag: 'h4', label: 'Tiêu đề H4', sample: 'Tiêu đề phụ' },
  { tag: 'p', label: 'Đoạn văn P', sample: 'Đoạn văn mô tả sản phẩm, giới thiệu cửa hàng.' }
]

export const themePresets: { name: string; desc: string; theme: SiteTheme }[] = [
  { name: 'Mặc định', desc: 'Be Vietnam Pro', theme: {} },
  { name: 'Hiện đại', desc: 'Montserrat · Inter', theme: { heading_font: 'Montserrat', body_font: 'Inter', tags: { h1: { weight: '800' }, h2: { weight: '800' } } } },
  { name: 'Sang trọng', desc: 'Playfair Display · Lora', theme: { heading_font: 'Playfair Display', body_font: 'Lora', tags: { h1: { weight: '700' }, h2: { weight: '700' } } } },
  { name: 'Mỹ phẩm', desc: 'Cormorant · Be Vietnam Pro', theme: { heading_font: 'Cormorant Garamond', body_font: 'Be Vietnam Pro', tags: { h1: { weight: '600', ls: 0.5 }, h2: { weight: '600', ls: 0.5 } } } },
  { name: 'Thân thiện', desc: 'Nunito · Nunito', theme: { heading_font: 'Nunito', body_font: 'Nunito', tags: { h1: { weight: '900' }, h2: { weight: '800' } } } },
  { name: 'Mạnh mẽ', desc: 'Oswald · Roboto', theme: { heading_font: 'Oswald', body_font: 'Roboto', tags: { h1: { weight: '700', upper: true }, h2: { weight: '600', upper: true } } } },
  { name: 'Cổ điển', desc: 'Merriweather · Open Sans', theme: { heading_font: 'Merriweather', body_font: 'Open Sans' } }
]

function decls(t: ThemeTypo | undefined, withSize: boolean): string[] {
  if (!t) return []
  const out: string[] = []
  if (isKnownFont(t.font)) out.push(`font-family: ${fontStack(t.font)}`)
  if (withSize && t.size) out.push(`font-size: ${t.size}px`)
  if (t.weight) out.push(`font-weight: ${t.weight}`)
  if (t.lh) out.push(`line-height: ${t.lh}`)
  if (t.ls !== undefined && t.ls !== null && Number.isFinite(Number(t.ls))) out.push(`letter-spacing: ${t.ls}px`)
  if (t.upper) out.push('text-transform: uppercase')
  if (t.color && /^#[0-9a-f]{6}$/i.test(t.color)) out.push(`color: ${t.color}`)
  return out
}

// Selector cho từng thẻ. Đoạn văn bỏ qua nhãn nhỏ (text-xs / chữ in hoa) để không làm vỡ bố cục.
const sel: Record<ThemeTag, string> = {
  h1: '.pp-store h1',
  h2: '.pp-store h2',
  h3: '.pp-store h3',
  h4: '.pp-store h4',
  p: '.pp-store p:not(.text-xs):not(.uppercase)'
}

export function themeCss(theme?: SiteTheme | null): string {
  if (!theme) return ''
  const parts: string[] = []
  // Tông màu + bo góc + nền trang: ghi đè biến CSS ngay trên .pp-store nên mọi lớp Tailwind bên trong tự đổi theo
  const vars: string[] = []
  const neutral = theme.neutral ? NEUTRALS[theme.neutral] : undefined
  if (neutral) for (const [k, v] of Object.entries(neutral.shades)) vars.push(`--color-slate-${k}: ${v}`)
  const radius = theme.radius ? RADII[theme.radius] : undefined
  if (radius) for (const [k, v] of Object.entries(radius.vars)) vars.push(`--radius-${k}: ${v}`)
  if (vars.length) parts.push(`.pp-store {\n  ${vars.join(';\n  ')};\n}`)
  if (theme.bg && HEX_RE.test(theme.bg)) parts.push(`.pp-store { background-color: ${theme.bg}; }`)
  if (isKnownFont(theme.body_font)) parts.push(`.pp-store { font-family: ${fontStack(theme.body_font)}; }`)
  if (isKnownFont(theme.heading_font)) parts.push(`.pp-store :is(h1, h2, h3, h4), .pp-store .pp-hfont { font-family: ${fontStack(theme.heading_font)}; }`)
  const mobile: string[] = []
  for (const { tag } of themeTags) {
    const t = theme.tags?.[tag]
    const d = decls(t, true)
    if (d.length) parts.push(`${sel[tag]} {\n  ${d.join(';\n  ')};\n}`)
    const m = t?.size_m || (t?.size && t.size > 28 ? Math.round(t.size * 0.75) : t?.size)
    if (m && m !== t?.size) mobile.push(`  ${sel[tag]} { font-size: ${m}px; }`)
  }
  if (mobile.length) parts.push(`/* Điện thoại */\n@container (max-width: 47.98rem) {\n${mobile.join('\n')}\n}`)
  return parts.join('\n\n')
}

export function parseTheme(raw?: string | null): SiteTheme {
  try {
    const v = JSON.parse(raw || '{}')
    return v && typeof v === 'object' && !Array.isArray(v) ? (v as SiteTheme) : {}
  } catch {
    return {}
  }
}

// Mọi font đang dùng (toàn trang + kiểu chữ riêng từng đoạn) để tải từ Google Fonts
export function usedFonts(theme: SiteTheme | null | undefined, blocks: StoreBlock[]): Set<string> {
  const s = new Set<string>()
  if (theme?.heading_font) s.add(theme.heading_font)
  if (theme?.body_font) s.add(theme.body_font)
  for (const t of Object.values(theme?.tags || {})) if (t?.font) s.add(t.font)
  for (const b of blocks) {
    for (const ts of Object.values((b.data?._text || {}) as Record<string, { font?: string }>)) if (ts?.font) s.add(ts.font)
  }
  return s
}
