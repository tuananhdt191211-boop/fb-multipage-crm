// Quét bài Facebook để đăng lại: kiểu dữ liệu và gọi API (xem docs/quet-bai.md).
import { api } from './api'

export interface RepostPage {
  page_id: string
  name: string
  avatar_url: string
}

export interface RepostMedia {
  type: 'image' | 'video'
  url: string
  id?: string
}

export type RepostKind = 'image' | 'video' | 'link' | 'text'

export interface RepostItem {
  key: string
  source_id: string // rỗng = thêm bằng tay
  page_id: string
  page_name: string
  own: boolean
  kind: RepostKind
  text: string
  link: string
  url: string
  thumb: string
  media: RepostMedia[]
  likes: number
  comments: number
  shares: number
  published_at: number
  used: string
}

export interface ScanResult {
  page_id: string
  page_name: string
  own: boolean
  items: RepostItem[]
  next: string
}

export interface ScheduleReq {
  items: { source_id: string; page_name: string; caption: string; media: RepostMedia[] }[]
  page_ids: string[]
  spread: boolean
  allow_source: boolean
  rights: boolean
  credit: boolean
  append_text: string
  start_at: string
  from_hour: number
  to_hour: number
  gap_min: number
  daily_limit: number
}

export const kindLabel: Record<RepostKind, string> = { image: 'Ảnh', video: 'Video', link: 'Liên kết', text: 'Chỉ có chữ' }

export const apiErr = (e: any, fallback: string): string => e?.response?.data?.error || fallback

// Ảnh tải lên có đường dẫn /uploads/... trên máy chủ API, không phải trên trang web
export const mediaSrc = (url: string) => (url.startsWith('/uploads/') ? String(api.defaults.baseURL || '').replace(/\/api\/v1\/?$/, '') + url : url)

export const repostApi = {
  async overview(): Promise<{ pages: RepostPage[]; ai_ready: boolean }> {
    return (await api.get('/reposts')).data
  },
  async scan(source: string, days: number, after = ''): Promise<ScanResult> {
    const { data } = await api.post<ScanResult>('/reposts/scan', { source, days, after })
    return { ...data, items: data.items.map((i) => ({ ...i, key: i.source_id })) }
  },
  async rewrite(text: string, style: string): Promise<string> {
    return (await api.post<{ caption: string }>('/reposts/rewrite', { text, style })).data.caption
  },
  async schedule(req: ScheduleReq): Promise<{ count: number; first: string; last: string }> {
    return (await api.post('/reposts/schedule', req)).data
  },
  async upload(kind: 'images' | 'videos', files: File[]): Promise<string[]> {
    const fd = new FormData()
    for (const f of files) fd.append(kind, f)
    const { data } = await api.post<{ urls?: string[] }>(`/posts/upload-${kind}`, fd, { headers: { 'Content-Type': 'multipart/form-data' }, timeout: 600000 })
    return data.urls || []
  }
}
