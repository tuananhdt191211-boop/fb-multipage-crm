// Đánh giá sản phẩm + video khách hàng review: kiểu dữ liệu, gọi API công khai / quản lý, nhận diện link video.
// Đánh giá là dữ liệu "sống" (như sản phẩm): sửa xong khách thấy ngay, không qua bản nháp / xuất bản.
import { api } from './api'

export interface ReviewMedia {
  type: 'image' | 'video' | 'embed'
  url: string
  poster?: string
}

export interface ReviewSummary {
  count: number
  avg: number
  dist: number[] // dist[0] = số đánh giá 1 sao ... dist[4] = 5 sao
  with_media: number
}

// Một đánh giá khách thấy trên web công khai
export interface PublicReview {
  id: number
  name: string
  country: string
  rating: number
  title: string
  body: string
  variant: string
  media: ReviewMedia[]
  source: string
  date: string // YYYY-MM-DD
  featured: boolean
  product_id: number
  product_name?: string // chỉ có khi xem đánh giá của cả cửa hàng
}

export interface ReviewPage {
  summary: ReviewSummary
  reviews: PublicReview[]
  total: number
  page: number
  limit: number
}

export type ReviewFilter = 'all' | 'photo' | '5' | '4' | '3' | '2' | '1'
export type ReviewSort = 'featured' | 'newest' | 'top'

export function emptySummary(): ReviewSummary {
  return { count: 0, avg: 0, dist: [0, 0, 0, 0, 0], with_media: 0 }
}

export async function loadPublicReviews(
  slug: string,
  opts: { pid?: number; page?: number; limit?: number; filter?: ReviewFilter; sort?: ReviewSort } = {}
): Promise<ReviewPage> {
  const { data } = await api.get<ReviewPage>('/storefront/public/reviews', {
    params: { slug, pid: opts.pid || undefined, page: opts.page || 1, limit: opts.limit || 10, filter: opts.filter || 'all', sort: opts.sort || 'featured' }
  })
  return { ...data, summary: { ...emptySummary(), ...data.summary }, reviews: data.reviews || [] }
}

// ----------------------------------------------------------------- Nguồn đánh giá

// Nhãn nguồn hiện cho khách (chỉ các sàn có tên riêng; "manual" / "other" không cần ghi nguồn)
export const publicSourceNames: Record<string, string> = { aliexpress: 'AliExpress', '1688': '1688', taobao: 'Taobao', shopee: 'Shopee' }

export const sourceOptions: { key: string; label: string }[] = [
  { key: 'manual', label: 'Khách của shop (tự thêm)' },
  { key: 'aliexpress', label: 'AliExpress' },
  { key: '1688', label: '1688' },
  { key: 'taobao', label: 'Taobao' },
  { key: 'shopee', label: 'Shopee' },
  { key: 'other', label: 'Nguồn khác' }
]

export function sourceLabel(key: string): string {
  return sourceOptions.find((s) => s.key === key)?.label || key
}

// ----------------------------------------------------------------- Quản lý (chủ shop)

export interface AdminReview {
  id: number
  product_id: number
  product_name: string
  author_name: string
  country: string
  rating: number
  title: string
  body: string
  variant: string
  media: ReviewMedia[]
  source: string
  source_url: string
  reviewed_at: string
  is_visible: boolean
  is_featured: boolean
}

export interface ReviewProductRow {
  product_id: number
  name: string
  count: number
  hidden: number
  avg: number
}

export interface AdminReviewList {
  reviews: AdminReview[]
  total: number
  page: number
  limit: number
  products: ReviewProductRow[]
  stats: ReviewSummary
  max_per_site: number
  max_per_product: number
}

// Dữ liệu gửi lên khi thêm / sửa (máy chủ tự làm sạch)
export interface ReviewInput {
  product_id?: number
  author_name: string
  country?: string
  rating: number
  title?: string
  body: string
  variant?: string
  media?: ReviewMedia[]
  source?: string
  source_id?: string
  source_url?: string
  reviewed_at?: string
  is_visible?: boolean
  is_featured?: boolean
}

// Một đánh giá nhập từ nguồn ngoài, đang chờ chủ shop chọn
export interface ReviewDraft extends ReviewInput {
  duplicate?: boolean
  translated?: boolean
  rating_guess?: boolean
}

export interface ImportRequest {
  mode: 'aliexpress' | 'paste' | 'csv'
  product_id: number
  source?: string
  url?: string
  text?: string
  csv?: string
  count?: number
  min_rating?: number
  only_photos?: boolean
  translate?: boolean
}

export interface ImportPreview {
  reviews: ReviewDraft[]
  warnings: string[]
  total_available?: number
  source_avg?: number
  blocked?: boolean
}

export const reviewApi = {
  list: (siteId: number | string, params: Record<string, string | number | undefined>) =>
    api.get<AdminReviewList>(`/storefront/sites/${siteId}/reviews`, { params }).then((r) => r.data),
  create: (siteId: number | string, body: ReviewInput) => api.post<{ review: AdminReview }>(`/storefront/sites/${siteId}/reviews`, body).then((r) => r.data.review),
  update: (siteId: number | string, id: number, body: Partial<ReviewInput>) =>
    api.put<{ review: AdminReview }>(`/storefront/sites/${siteId}/reviews/${id}`, body).then((r) => r.data.review),
  remove: (siteId: number | string, id: number) => api.delete(`/storefront/sites/${siteId}/reviews/${id}`),
  bulk: (siteId: number | string, ids: number[], action: 'show' | 'hide' | 'delete' | 'feature' | 'unfeature') =>
    api.post<{ affected: number }>(`/storefront/sites/${siteId}/reviews/bulk`, { ids, action }).then((r) => r.data.affected),
  preview: (siteId: number | string, body: ImportRequest) =>
    api.post<ImportPreview>(`/storefront/sites/${siteId}/reviews/import/preview`, body, { timeout: 180000 }).then((r) => r.data),
  bulkCreate: (siteId: number | string, productId: number, reviews: ReviewDraft[]) =>
    api
      .post<{ created: number; skipped: number; errors: string[] }>(`/storefront/sites/${siteId}/reviews/bulk-create`, { product_id: productId, reviews }, { timeout: 120000 })
      .then((r) => r.data)
}

// Nguồn đánh giá theo link sản phẩm gốc (aliexpress / 1688 / taobao / shopee), không nhận ra thì ''
export function reviewSourceOf(link: string): string {
  let host = ''
  try {
    host = new URL((link || '').trim()).hostname.toLowerCase()
  } catch {
    return ''
  }
  if (/(^|\.)aliexpress\.(com|us|ru)$/.test(host) || host.endsWith('.aliexpress.com')) return 'aliexpress'
  if (host === '1688.com' || host.endsWith('.1688.com')) return '1688'
  if (/(^|\.)(taobao|tmall)\.com$/.test(host)) return 'taobao'
  if (/(^|\.)shopee\./.test(host)) return 'shopee'
  return ''
}

// Mã sản phẩm AliExpress trong link (…/item/1005….html) — có thì máy chủ lấy được đánh giá trực tiếp
export function aliexpressItemId(link: string): string {
  const m = /\/(?:item|i)\/(\d{8,20})/.exec(link || '') || /[?&]productId=(\d{8,20})/.exec(link || '')
  return m ? m[1]! : ''
}

// HTML dán từ trang (1688, Taobao...) → chữ thuần, giữ xuống dòng theo khối và đánh dấu ảnh khách gửi bằng [ảnh: URL] ngay cạnh
// chữ của đúng đánh giá đó (để AI gắn ảnh vào đúng đánh giá). Bỏ avatar / logo / biểu tượng nhỏ.
export function htmlToReviewText(html: string): string {
  const doc = new DOMParser().parseFromString(html, 'text/html')
  doc.querySelectorAll('script,style,noscript,svg,iframe').forEach((n) => n.remove())
  const BLOCK = /^(P|DIV|LI|UL|OL|TR|TABLE|SECTION|ARTICLE|H[1-6]|BR|HR|DL|DT|DD|HEADER|FOOTER)$/
  const out: string[] = []
  const walk = (n: Node) => {
    if (n.nodeType === Node.TEXT_NODE) {
      out.push((n.textContent || '').replace(/\s+/g, ' '))
      return
    }
    if (n.nodeType !== Node.ELEMENT_NODE) return
    const el = n as HTMLElement
    if (el.tagName === 'IMG') {
      let src = el.getAttribute('src') || el.getAttribute('data-src') || ''
      if (src.startsWith('//')) src = 'https:' + src
      const w = Number(el.getAttribute('width')) || 0
      if (/^https?:\/\//i.test(src) && !/avatar|logo|icon|sprite|emoji|head/i.test(src) && !(w && w < 60)) out.push(' [ảnh: ' + src + '] ')
      return
    }
    const block = BLOCK.test(el.tagName)
    if (block) out.push('\n')
    el.childNodes.forEach(walk)
    if (block) out.push('\n')
  }
  walk(doc.body)
  return out
    .join('')
    .replace(/[ \t]+\n/g, '\n')
    .replace(/\n{3,}/g, '\n\n')
    .trim()
}

// Cả trang sản phẩm đã dán thường rất dài (menu, mô tả, gợi ý...) còn đánh giá nằm ở một đoạn: cắt từ chỗ bắt đầu phần đánh giá
// (từ khoá tiếng Trung / Anh / Việt) cho vừa giới hạn máy chủ đọc (~45.000 ký tự). Không thấy từ khoá thì lấy phần đầu.
export const MAX_REVIEW_PASTE = 45000
const REVIEW_MARK = /(买家评价|宝贝评价|商品评价|累计评价|用户评价|评价详情|Customer Reviews|Reviews \(|Ratings? (&|and) Reviews|Feedback \(|Đánh giá sản phẩm|Đánh giá \()/i
export function reviewSlice(text: string, max = MAX_REVIEW_PASTE): string {
  if (text.length <= max) return text
  const m = REVIEW_MARK.exec(text)
  const start = m ? Math.max(0, m.index - 200) : 0
  return text.slice(start, start + max)
}

// ----------------------------------------------------------------- Video review

export interface ResolvedVideo {
  kind: 'file' | 'embed'
  src: string
  poster: string
}

const YT_ID = /^[A-Za-z0-9_-]{6,20}$/
const VIDEO_EXT = /\.(mp4|webm|mov|m4v|ogv)$/i

// Nhận diện link video: YouTube / Vimeo / TikTok / Facebook / Instagram (nhúng) hoặc file .mp4 (phát trực tiếp).
// Máy chủ cũng làm đúng việc này khi lưu (và là bên quyết định); đây để trình chỉnh sửa xem trước ngay khi vừa dán link.
export function resolveVideo(raw: string): ResolvedVideo | null {
  let u: URL
  try {
    u = new URL((raw || '').trim())
  } catch {
    return null
  }
  if (u.protocol !== 'https:' && u.protocol !== 'http:') return null
  const host = u.hostname.toLowerCase().replace(/^www\./, '')
  const segs = u.pathname.split('/').filter(Boolean)
  const yt = (id: string) => (YT_ID.test(id) ? { kind: 'embed' as const, src: `https://www.youtube-nocookie.com/embed/${id}`, poster: `https://i.ytimg.com/vi/${id}/hqdefault.jpg` } : null)
  if (host === 'youtube.com' || host === 'm.youtube.com' || host === 'music.youtube.com' || host === 'youtube-nocookie.com') {
    const id = u.searchParams.get('v') || (['embed', 'shorts', 'live', 'v'].includes(segs[0] || '') ? segs[1] || '' : '')
    const r = yt(id)
    if (r) return r
  } else if (host === 'youtu.be') {
    const r = yt(segs[0] || '')
    if (r) return r
  } else if (host === 'vimeo.com' || host === 'player.vimeo.com') {
    const id = segs[0] === 'video' ? segs[1] : segs[segs.length - 1]
    if (id && /^\d{5,12}$/.test(id)) return { kind: 'embed', src: `https://player.vimeo.com/video/${id}`, poster: '' }
  } else if (host === 'tiktok.com' || host === 'm.tiktok.com') {
    const i = segs.indexOf('video')
    if (i >= 0 && /^\d{8,25}$/.test(segs[i + 1] || '')) return { kind: 'embed', src: `https://www.tiktok.com/embed/v2/${segs[i + 1]}`, poster: '' }
  } else if (host === 'instagram.com') {
    if (['reel', 'reels', 'p', 'tv'].includes(segs[0] || '') && /^[A-Za-z0-9_-]{5,20}$/.test(segs[1] || '')) {
      return { kind: 'embed', src: `https://www.instagram.com/reel/${segs[1]}/embed`, poster: '' }
    }
  } else if (host === 'facebook.com' || host === 'm.facebook.com' || host === 'web.facebook.com') {
    let canon = ''
    const v = u.searchParams.get('v') || ''
    if (segs[0] === 'watch' && /^\d{5,25}$/.test(v)) canon = `https://www.facebook.com/watch/?v=${v}`
    else if (segs[0] === 'reel' && /^\d{5,25}$/.test(segs[1] || '')) canon = `https://www.facebook.com/reel/${segs[1]}`
    else if (segs.length >= 3 && segs[1] === 'videos' && /^\d{5,25}$/.test(segs[2] || '')) canon = `https://www.facebook.com/${segs[0]}/videos/${segs[2]}`
    if (canon) return { kind: 'embed', src: `https://www.facebook.com/plugins/video.php?show_text=false&href=${encodeURIComponent(canon)}`, poster: '' }
  }
  if (VIDEO_EXT.test(u.pathname)) return { kind: 'file', src: u.toString(), poster: '' }
  return null
}

// Phần tử của section "Video khách hàng review". Máy chủ ghi thêm kind + src khi lưu; chưa lưu thì tự nhận diện từ url.
export interface VideoReviewItem {
  name?: string
  caption?: string
  url?: string
  kind?: string
  src?: string
  poster_url?: string
  link?: string
  link_label?: string
}

export function videoOf(item: VideoReviewItem): ResolvedVideo | null {
  if ((item.kind === 'file' || item.kind === 'embed') && item.src) return { kind: item.kind, src: item.src, poster: item.poster_url || '' }
  const r = item.url ? resolveVideo(item.url) : null
  return r ? { ...r, poster: item.poster_url || r.poster } : null
}

// Khung nhúng chỉ được trỏ tới các nhà cung cấp đã biết (phòng khi dữ liệu bị sửa tay)
export const EMBED_OK =
  /^https:\/\/(www\.youtube-nocookie\.com\/embed\/[\w-]+|player\.vimeo\.com\/video\/\d+|www\.tiktok\.com\/embed\/v2\/\d+|www\.instagram\.com\/reel\/[\w-]+\/embed|www\.facebook\.com\/plugins\/video\.php\?[^\s"'<>]+)$/

// Tỉ lệ khung hình của video (dạng "9:16") → lớp CSS aspect
export function aspectClass(ratio: unknown): string {
  return ratio === '16:9' ? 'aspect-video' : ratio === '1:1' ? 'aspect-square' : 'aspect-[9/16]'
}
