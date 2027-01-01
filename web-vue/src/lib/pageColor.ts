// Mỗi Fanpage có một màu riêng, cố định theo Page ID: nhìn màu là biết tin của Page nào ở Tổng quan, Hộp thư, Fanpage.
// Nền nhạt + chữ đậm cùng tông, chữ đạt tương phản AA trên nền.
const PAGE_COLORS = [
  { bg: '#fde7d9', fg: '#8a3d12', bar: '#e07a3f' },
  { bg: '#dbeafb', fg: '#1b4e85', bar: '#4a8fd6' },
  { bg: '#fbe3ea', fg: '#8c2747', bar: '#d9638a' },
  { bg: '#e2efd2', fg: '#41611a', bar: '#82ad45' },
  { bg: '#ebe4fa', fg: '#57398f', bar: '#9478d0' },
  { bg: '#fbefc9', fg: '#6f5208', bar: '#d3a423' },
  { bg: '#d5eff0', fg: '#135a60', bar: '#37a0a8' },
  { bg: '#f1e4da', fg: '#6b4526', bar: '#a97b55' }
]

export function pageColor(pageId: string) {
  let h = 0
  for (const ch of String(pageId || '')) h = (h * 31 + ch.charCodeAt(0)) >>> 0
  return PAGE_COLORS[h % PAGE_COLORS.length]!
}

/** Hai chữ cái đầu của tên Page, vd. "Nội Thất Tùng Thuỷ" → "NT" */
export function pageInitials(name: string) {
  const parts = String(name || '').trim().split(/\s+/).filter(Boolean)
  return ((parts[0]?.[0] || 'P') + (parts[1]?.[0] || '')).toUpperCase()
}
