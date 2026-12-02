// Tự động đăng từ kênh nguồn: kiểu dữ liệu, gọi API và các hàm hiển thị (xem docs/auto-post.md).
import { api } from './api'

export type AutoStatus = 'queued' | 'processing' | 'scheduled' | 'published' | 'failed' | 'skipped'

export interface AutoSource {
  id: number
  platform: 'facebook' | 'youtube' | 'tiktok'
  page_id: string
  name: string
  page_url: string
  avatar_url: string
}

export interface AutoPage {
  page_id: string
  name: string
  avatar_url: string
}

export interface AutoRule {
  id: number
  name: string
  source_id: number
  page_ids: string[]
  is_active: boolean
  caption_mode: 'ai' | 'original'
  caption_style: string
  append_text: string
  credit_source: boolean
  daily_limit: number
  window_start: number
  window_end: number
  min_gap_min: number
  check_every_min: number
  timezone: string
  min_views: number
  start_from: string
  backfill_left: number
  next_check_at: string
  last_sync_at: string | null
  last_error: string
  consec_fails: number
  total_posted: number
  total_failed: number
  source: AutoSource | null
  page_names: string[]
  today: number
  queued: number
  scheduled: number
  published: number
  failed: number
}

export interface AutoItem {
  id: number
  rule_id: number
  rule_name: string
  source_post_id: string
  source_url: string
  title: string
  cover: string
  views: number
  source_time: string
  status: AutoStatus
  error: string
  note: string
  attempts: number
  next_try_at: string
  caption: string
  scheduled_post_id: number
  scheduled_for: string | null
  post_urls: string[]
  updated_at: string
}

export interface AutoOverview {
  rules: AutoRule[]
  sources: AutoSource[]
  pages: AutoPage[]
  timezones: string[]
  ai_ready: boolean
  ytdlp_ready: boolean
  max_rules: number
}

// Dữ liệu form tạo / sửa luật
export interface AutoRuleForm {
  name: string
  source_id: number
  page_ids: string[]
  caption_mode: 'ai' | 'original'
  caption_style: string
  append_text: string
  credit_source: boolean
  daily_limit: number
  window_start: number
  window_end: number
  min_gap_min: number
  check_every_min: number
  timezone: string
  min_views: number
  backfill_latest: number
}

export const defaultRuleForm = (): AutoRuleForm => ({
  name: '',
  source_id: 0,
  page_ids: [],
  caption_mode: 'ai',
  caption_style: '',
  append_text: '',
  credit_source: true,
  daily_limit: 3,
  window_start: 8,
  window_end: 22,
  min_gap_min: 120,
  check_every_min: 30,
  timezone: 'Asia/Ho_Chi_Minh',
  min_views: 0,
  backfill_latest: 0
})

export const autoApi = {
  async overview(): Promise<AutoOverview> {
    const { data } = await api.get<AutoOverview>('/autopost')
    return data
  },
  async items(params: { rule_id?: number; status?: string; limit?: number } = {}): Promise<AutoItem[]> {
    const { data } = await api.get<{ items: AutoItem[] }>('/autopost/items', { params })
    return data.items || []
  },
  async createRule(form: AutoRuleForm) {
    const { data } = await api.post('/autopost/rules', form)
    return data
  },
  async updateRule(id: number, form: Partial<AutoRuleForm>) {
    const { data } = await api.put(`/autopost/rules/${id}`, form)
    return data
  },
  async deleteRule(id: number) {
    const { data } = await api.delete(`/autopost/rules/${id}`)
    return data
  },
  async setActive(id: number, active: boolean): Promise<{ message: string }> {
    const { data } = await api.post(`/autopost/rules/${id}/active`, { active })
    return data
  },
  async runNow(id: number): Promise<{ message: string }> {
    const { data } = await api.post(`/autopost/rules/${id}/run`)
    return data
  },
  async pauseAll(): Promise<{ message: string }> {
    const { data } = await api.post('/autopost/pause-all')
    return data
  },
  async retryItem(id: number): Promise<{ message: string }> {
    const { data } = await api.post(`/autopost/items/${id}/retry`)
    return data
  },
  async skipItem(id: number): Promise<{ message: string }> {
    const { data } = await api.post(`/autopost/items/${id}/skip`)
    return data
  },
  // Thêm kênh nguồn mới (dùng chung với mục Phân tích đối thủ)
  async addSource(pageInput: string) {
    const { data } = await api.post('/competitors', { page_input: pageInput })
    return data
  }
}

export const platformLabel = (p: string) => (p === 'tiktok' ? 'TikTok' : p === 'youtube' ? 'YouTube' : 'Fanpage')

export const platformClass = (p: string) =>
  p === 'tiktok' ? 'bg-slate-900 text-white' : p === 'youtube' ? 'bg-rose-600 text-white' : 'bg-blue-600 text-white'

export function statusInfo(s: AutoStatus): { label: string; cls: string } {
  switch (s) {
    case 'queued':
      return { label: 'Đang chờ', cls: 'bg-slate-100 text-slate-700' }
    case 'processing':
      return { label: 'Đang xử lý', cls: 'bg-sky-100 text-sky-700' }
    case 'scheduled':
      return { label: 'Đã lên lịch', cls: 'bg-indigo-100 text-indigo-700' }
    case 'published':
      return { label: 'Đã đăng', cls: 'bg-emerald-100 text-emerald-700' }
    case 'failed':
      return { label: 'Lỗi', cls: 'bg-rose-100 text-rose-700' }
    default:
      return { label: 'Bỏ qua', cls: 'bg-slate-100 text-slate-500' }
  }
}

// Giờ hiển thị theo múi giờ của luật (không phải múi giờ trình duyệt) để khớp khung giờ khách đã đặt
export function fmtTime(iso: string | null | undefined, tz = 'Asia/Ho_Chi_Minh'): string {
  if (!iso || iso.startsWith('0001')) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  try {
    const parts = new Intl.DateTimeFormat('en-GB', { timeZone: tz, day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).formatToParts(d)
    const get = (t: string) => parts.find((p) => p.type === t)?.value || ''
    return `${get('day')}/${get('month')} ${get('hour')}:${get('minute')}`
  } catch {
    return d.toLocaleString('vi-VN')
  }
}

export const tzLabels: Record<string, string> = {
  'Asia/Ho_Chi_Minh': 'Việt Nam (GMT+7)',
  'Asia/Bangkok': 'Bangkok (GMT+7)',
  'Asia/Singapore': 'Singapore (GMT+8)',
  'Asia/Tokyo': 'Tokyo (GMT+9)',
  'Europe/London': 'London',
  'America/New_York': 'Mỹ — miền Đông (New York)',
  'America/Chicago': 'Mỹ — miền Trung (Chicago)',
  'America/Denver': 'Mỹ — miền núi (Denver)',
  'America/Los_Angeles': 'Mỹ — miền Tây (Los Angeles)',
  UTC: 'UTC'
}

export const gapOptions = [
  { v: 30, label: '30 phút' },
  { v: 60, label: '1 giờ' },
  { v: 120, label: '2 giờ' },
  { v: 180, label: '3 giờ' },
  { v: 360, label: '6 giờ' },
  { v: 720, label: '12 giờ' }
]

export const checkOptions = [
  { v: 15, label: '15 phút' },
  { v: 30, label: '30 phút' },
  { v: 60, label: '1 giờ' },
  { v: 180, label: '3 giờ' },
  { v: 360, label: '6 giờ' },
  { v: 1440, label: '1 ngày' }
]
