// "Tạo bài tự động": kiểu dữ liệu và gọi API (xem docs/auto-content.md).
import { api } from './api'
import { prepareProofImage } from './imageCompress'
import type { VideoClip } from './videoStudio'

export type AiEngine = 'gemini' | 'muse'
export type ItemKind = 'ai' | 'image' | 'video'
export type ItemStatus = 'making' | 'review' | 'approved' | 'failed'

export interface ContentPhoto {
  id: number
  file_name: string
  width: number
  height: number
  url: string
}

export interface PlanForm {
  name: string
  brief: string
  samples: string
  cta: string
  color: string
  ai_images: number
  images: number
  videos: number
  styles: string[]
  photo_ids: number[]
  use_ref: boolean
  ai_engine: '' | AiEngine // rỗng = tự chọn
  ratio: '1:1' | '4:5' | '9:16'
  clip_ids: number[]
  video_seconds: number
  video_mute: boolean
  music: number
  page_ids: string[]
  spread: boolean
  from_hour: number
  to_hour: number
  make_hour: number
  active: boolean
  notify: boolean
  run_now: boolean
}

export interface ContentPlan extends PlanForm {
  id: number
  running: boolean
  next_run_at: string | null
  last_run_at: string | null
  last_error: string
  making: number
  review: number
}

export interface ContentItem {
  id: number
  plan_id: number
  plan_name: string
  kind: ItemKind
  status: ItemStatus | 'rejected' | 'expired'
  headline: string
  caption: string
  note: string
  error: string
  page_ids: string[]
  scheduled_at: string
  url: string
  post_status: '' | 'pending' | 'processing' | 'published' | 'partial' | 'failed'
  post_error: string
  seconds: number
  progress: number
}

export interface ContentOverview {
  plans: ContentPlan[]
  photos: ContentPhoto[]
  clips: VideoClip[]
  pages: { page_id: string; name: string }[]
  counts: Partial<Record<ItemStatus, number>>
  ai_image_engines: AiEngine[] // dịch vụ tạo ảnh AI đã có khoá; rỗng = chưa bật
  ai_image_left: number
  ai_image_limit: number
  storage_ready: boolean
  telegram_ready: boolean
}

export const STYLES: { v: string; label: string }[] = [
  { v: 'plain', label: 'Giữ nguyên ảnh' },
  { v: 'overlay', label: 'Chữ trên ảnh' },
  { v: 'panel', label: 'Dải màu dưới ảnh' },
  { v: 'frame', label: 'Khung màu' },
  { v: 'collage', label: 'Ghép nhiều ảnh' }
]

export const defaultPlan = (): PlanForm => ({
  name: '',
  brief: '',
  samples: '',
  cta: '',
  color: '#059669',
  ai_images: 0,
  images: 5,
  videos: 0,
  styles: STYLES.map((s) => s.v),
  photo_ids: [],
  use_ref: true,
  ai_engine: '',
  ratio: '4:5',
  clip_ids: [],
  video_seconds: 20,
  video_mute: false,
  music: 0,
  page_ids: [],
  spread: true,
  from_hour: 8,
  to_hour: 22,
  make_hour: 20,
  active: true,
  notify: false,
  run_now: true
})

export function planForm(p: ContentPlan): PlanForm {
  const d = defaultPlan() as unknown as Record<string, unknown>
  const src = p as unknown as Record<string, unknown>
  const out = Object.fromEntries(Object.keys(d).map((k) => [k, src[k]])) as unknown as PlanForm
  if (!out.styles.length) out.styles = STYLES.map((s) => s.v)
  return JSON.parse(JSON.stringify({ ...out, run_now: false }))
}

type Msg = { message: string }
export type Pick = { ids: number[] } | { all: true; max_id: number; kind: string; plan: number }

export const contentApi = {
  async overview() {
    return (await api.get<ContentOverview>('/content')).data
  },
  async uploadPhoto(file: File) {
    const small = await prepareProofImage(file) // thu nhỏ tối đa 1600px, JPEG
    const fd = new FormData()
    fd.append('file', small, file.name)
    return (await api.post<{ photo: ContentPhoto }>('/content/photos', fd, { timeout: 120000, headers: { 'Content-Type': 'multipart/form-data' } })).data.photo
  },
  async deletePhoto(id: number) {
    return (await api.delete<Msg>(`/content/photos/${id}`)).data
  },
  async savePlan(id: number, body: PlanForm) {
    return (await (id ? api.put<Msg>(`/content/plans/${id}`, body) : api.post<Msg>('/content/plans', body))).data
  },
  async deletePlan(id: number) {
    return (await api.delete<Msg>(`/content/plans/${id}`)).data
  },
  async setActive(id: number, active: boolean) {
    return (await api.post<Msg>(`/content/plans/${id}/active`, { active })).data
  },
  async run(id: number) {
    return (await api.post<Msg>(`/content/plans/${id}/run`)).data
  },
  async items(params: { status: ItemStatus; kind: string; plan: number; page: number }) {
    return (await api.get<{ items: ContentItem[]; total: number; page_size: number; max_id: number }>('/content/items', { params })).data
  },
  async approve(pick: Pick) {
    return (await api.post<Msg>('/content/items/approve', pick, { timeout: 120000 })).data
  },
  async reject(pick: Pick) {
    return (await api.post<Msg>('/content/items/reject', pick, { timeout: 120000 })).data
  },
  async update(id: number, body: { caption?: string; headline?: string; scheduled_at?: string }) {
    return (await api.put<Msg & { item: ContentItem }>(`/content/items/${id}`, body)).data
  },
  async redo(id: number) {
    return (await api.post<Msg>(`/content/items/${id}/redo`)).data
  },
  async undo(id: number) {
    return (await api.post<Msg>(`/content/items/${id}/undo`)).data
  }
}
