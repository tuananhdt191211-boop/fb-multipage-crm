// "Tạo video": kiểu dữ liệu, gọi API, vẽ chữ lên video (xem docs/video-studio.md).
import { api } from './api'

export type Ratio = '9:16' | '1:1' | '4:5' | '16:9'

export interface VideoClip {
  id: number
  kind: 'upload' | 'ai' | 'music'
  status: 'ready' | 'generating' | 'failed'
  file_name: string
  size: number
  duration_ms: number
  width: number
  height: number
  has_audio: boolean
  prompt: string
  error: string
  url: string
}

export interface VideoPart {
  clip_id: number
  start: number
  end: number
  speed: number
  mute: boolean
  text: string
  text_pos: 'top' | 'middle' | 'bottom'
  role?: string
  style?: 'classic' | 'gold' | 'box'
}

export interface VideoSpec {
  ratio: Ratio
  fit: 'blur' | 'cover'
  clips: VideoPart[]
  fade: boolean
  cut_silence: boolean
  enhance: boolean
  loudness: boolean
  voice_id?: number
  voice_volume?: number
  script?: string
  music_id: number
  music_volume: number
}

export type PostMode = 'none' | 'now' | 'schedule'

export interface VideoProject {
  id: number
  title: string
  status: 'queued' | 'rendering' | 'ready' | 'failed'
  progress: number
  error: string
  size: number
  duration_ms: number
  caption: string
  post_mode: PostMode
  scheduled_at: string | null
  scheduled_post_id: number
  created_at: string
  spec: VideoSpec
  page_ids: string[]
  url: string
  post_status: '' | 'pending' | 'processing' | 'published' | 'partial' | 'failed'
  post_error: string
}

/** Một lần tạo hàng loạt, kèm số video theo trạng thái */
export interface VideoBatch {
  id: number
  title: string
  count: number
  post_mode: PostMode
  created_at: string
  waiting: number
  ready: number
  failed: number
  scheduled: number
  published: number
  post_failed: number
}

export interface BatchRequest {
  title: string
  ratio: Ratio
  fit: 'blur' | 'cover'
  enhance: boolean
  loudness: boolean
  mute: boolean
  pool: VideoPart[]
  hooks: string[]
  overlays: Record<string, string>
  captions: string[]
  seconds: number
  count: number
  music_ids: number[]
  music_volume: number
  post_mode: 'none' | 'schedule'
  page_ids: string[]
  per_day: number
  start_at: string
  from_hour: number
  to_hour: number
}

export interface VideoOverview {
  clips: VideoClip[]
  batches: VideoBatch[]
  projects: VideoProject[]
  pages: { page_id: string; name: string }[]
  mac_online?: boolean
  omnivoice_ready?: boolean
  tts_ready?: boolean
  ai_ready: boolean
  ai_video_ready: boolean
  ai_video_left: number
  ai_video_limit: number
  ffmpeg_ready: boolean
  storage_ready: boolean
  max_seconds: number
}

/** Bản nháp do AI tự cắt ghép */
export interface EditPlan {
  script?: string
  id: string
  status: 'working' | 'ready' | 'failed'
  error: string
  title: string
  caption: string
  summary: string
  note: string
  cut_silence: boolean
  clips: VideoPart[]
  hooks?: string[]
  captions?: string[]
}

export interface PostPlan {
  post_mode: PostMode
  page_ids: string[]
  scheduled_at: string
  caption: string
}

export const RATIOS: Record<Ratio, [number, number]> = { '9:16': [720, 1280], '1:1': [720, 720], '4:5': [720, 900], '16:9': [1280, 720] }

export const defaultSpec = (): VideoSpec => ({
  ratio: '9:16',
  fit: 'blur',
  clips: [],
  fade: true,
  cut_silence: false,
  enhance: true,
  loudness: true,
  voice_id: 0, voice_volume: 100, script: '',
  music_id: 0,
  music_volume: 25
})

type Msg = { message: string }

export const videoApi = {
  async voice(script: string, voice = "", language = "") {
    return (await api.post<{clip: VideoClip}>('/videos/voice',voice ? {script,voice,language} : {script},{timeout:100000})).data.clip
  },
  async overview() {
    return (await api.get<VideoOverview>('/videos')).data
  },
  async upload(file: File, kind: 'upload' | 'music' | 'voice', onProgress: (pct: number) => void) {
    const fd = new FormData()
    fd.append('file', file)
    const { data } = await api.post<{ clip: VideoClip }>('/videos/clips', fd, {
      params: { kind },
      timeout: 0, // video lớn trên mạng chậm có thể mất nhiều phút
      headers: { 'Content-Type': 'multipart/form-data' },
      onUploadProgress: (e) => e.total && onProgress(Math.min(99, Math.round((e.loaded * 100) / e.total)))
    })
    return data.clip
  },
  async deleteClip(id: number) {
    return (await api.delete<Msg>(`/videos/clips/${id}`)).data
  },
  async aiClip(body: { prompt: string; ratio: string; seconds: number; image: string }) {
    return (await api.post<Msg>('/videos/ai-clip', body)).data
  },
  async aiText(brief: string, count: number) {
    return (await api.post<{ title: string; caption: string; texts: string[] }>('/videos/ai-text', { brief, count })).data
  },
  async startEdit(body: { clip_ids: number[]; seconds: number; brief: string; batch?: boolean; transcript?: boolean }) {
    return (await api.post<{ plan: EditPlan }>('/videos/ai-edit', body)).data.plan
  },
  async getEdit(id: string) {
    return (await api.get<{ plan: EditPlan }>(`/videos/ai-edit/${id}`)).data.plan
  },
  async createBatch(body: BatchRequest) {
    return (await api.post<Msg>('/videos/batches', body, { timeout: 60000 })).data
  },
  async batch(id: number, page: number) {
    return (await api.get<{ projects: VideoProject[]; total: number; page_size: number }>(`/videos/batches/${id}`, { params: { page } })).data
  },
  async removeBatch(id: number) {
    return (await api.delete<Msg>(`/videos/batches/${id}`)).data
  },
  async create(body: PostPlan & { title: string; spec: VideoSpec; overlays: Record<string, string> }) {
    return (await api.post<Msg>('/videos/projects', body)).data
  },
  async retry(id: number) {
    return (await api.post<Msg>(`/videos/projects/${id}/retry`)).data
  },
  async publish(id: number, plan: PostPlan) {
    return (await api.post<Msg>(`/videos/projects/${id}/publish`, plan)).data
  },
  async remove(id: number) {
    return (await api.delete<Msg>(`/videos/projects/${id}`)).data
  }
}

/** Hỏi lại tới khi AI xem xong video (hoặc trang đã đóng: alive() = false) */
export async function waitForEdit(plan: EditPlan, alive: () => boolean): Promise<EditPlan> {
  let misses = 0
  while (alive() && plan.status === 'working') {
    await new Promise((r) => setTimeout(r, 2000))
    try {
      plan = await videoApi.getEdit(plan.id)
      misses = 0
    } catch (e: any) {
      if (e?.response || ++misses > 5) throw e // mạng chập chờn thì hỏi lại vài lần
    }
  }
  return plan
}

/** Địa chỉ xem được trong trình duyệt: tệp trên máy chủ nằm ở tên miền của backend, không phải của web */
export function mediaSrc(url: string): string {
  if (!url || /^https?:/i.test(url)) return url
  return String(api.defaults.baseURL || '').replace(/\/api\/v1\/?$/, '') + url
}

export const partSeconds = (p: VideoPart) => Math.max(0, p.end - p.start) / (p.speed || 1)

export function fmtSeconds(s: number): string {
  const m = Math.floor(s / 60)
  const r = s - m * 60
  return m ? `${m}:${String(Math.floor(r)).padStart(2, '0')}` : `${r.toFixed(1)}s`
}

/** Vẽ chữ (trắng, viền đen, tự xuống dòng) lên canvas trong suốt đúng cỡ video. Dùng chung cho xem trước và bản gửi đi dựng nên hai bên giống hệt nhau. */
export function drawText(canvas: HTMLCanvasElement, text: string, pos: VideoPart['text_pos'], ratio: Ratio, style?: VideoPart['style']) {
  const [w, h] = RATIOS[ratio]
  canvas.width = w
  canvas.height = h
  const ctx = canvas.getContext('2d')
  const clean = text.trim()
  if (!ctx || !clean) return
  const maxW = w * 0.84
  const maxH = h * 0.4
  let size = Math.round(Math.min(w, h) * 0.085)
  let lines: string[] = []
  for (; size >= 20; size -= 2) {
    ctx.font = `800 ${size}px "Be Vietnam Pro", "Segoe UI", system-ui, -apple-system, Roboto, sans-serif`
    lines = []
    for (const para of clean.split('\n')) {
      let line = ''
      for (const word of para.split(/\s+/)) {
        const next = line ? `${line} ${word}` : word
        if (line && ctx.measureText(next).width > maxW) {
          lines.push(line)
          line = word
        } else line = next
      }
      lines.push(line)
    }
    if (lines.length * size * 1.28 <= maxH && lines.every((l) => ctx.measureText(l).width <= maxW)) break
  }
  const lh = size * 1.28
  const block = lines.length * lh
  // Chừa mép dưới nhiều hơn: Facebook Reels che phần này bằng tên trang và chú thích
  const top = pos === 'top' ? h * 0.1 : pos === 'middle' ? (h - block) / 2 : h * 0.8 - block
  ctx.textAlign = 'center'
  ctx.textBaseline = 'middle'
  ctx.lineJoin = 'round'
  ctx.lineWidth = size * 0.2
  ctx.strokeStyle = 'rgba(0,0,0,.85)'
  ctx.fillStyle = '#fff'
  lines.forEach((l, i) => {
    const y = top + lh * (i + 0.5)
    if (style === 'box') {
      const width = ctx.measureText(l).width + size * .65
      ctx.fillStyle = 'rgba(8, 16, 28, .86)'
      ctx.fillRect((w-width)/2, y-lh/2, width, lh)
    } else ctx.strokeText(l, w / 2, y)
    ctx.fillStyle = style === 'gold' ? '#ffdc54' : '#fff'
    ctx.fillText(l, w / 2, y)
  })
}

function textPng(text: string, pos: VideoPart['text_pos'], ratio: Ratio, style?: VideoPart['style']): string {
  const c = document.createElement('canvas')
  drawText(c, text, pos, ratio, style)
  return c.toDataURL('image/png').split(',')[1] || ''
}

/** Mỗi câu mở đầu vẽ một lần, dùng chung cho cả loạt video */
export const buildHookOverlays = (hooks: string[], ratio: Ratio): Record<string, string> => Object.fromEntries(hooks.map((t, i) => [i, textPng(t, 'bottom', ratio)]))

export function buildOverlays(spec: VideoSpec): Record<string, string> {
  const out: Record<string, string> = {}
  spec.clips.forEach((p, i) => {
    if (p.text.trim()) out[i] = textPng(p.text, p.text_pos, spec.ratio, p.style)
  })
  return out
}

/** Ảnh gửi cho AI: thu nhỏ và mã hoá lại thành JPEG base64 (không kèm tiền tố data:) */
export async function imageToJpegBase64(file: File): Promise<string> {
  const bmp = await createImageBitmap(file)
  const k = Math.min(1, 1280 / Math.max(bmp.width, bmp.height))
  const c = document.createElement('canvas')
  c.width = Math.round(bmp.width * k)
  c.height = Math.round(bmp.height * k)
  const ctx = c.getContext('2d')
  if (!ctx) throw new Error('no canvas')
  ctx.fillStyle = '#fff'
  ctx.fillRect(0, 0, c.width, c.height)
  ctx.drawImage(bmp, 0, 0, c.width, c.height)
  return c.toDataURL('image/jpeg', 0.9).split(',')[1] || ''
}
