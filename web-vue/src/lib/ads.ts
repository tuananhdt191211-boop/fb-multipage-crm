// Quản lý quảng cáo Facebook / Google: kiểu dữ liệu, gọi API và các hàm hiển thị (xem docs/ads-manager.md).
import { api } from './api'

export type AdPlatform = 'meta' | 'google'
export type AdState = 'active' | 'paused' | 'review' | 'issues' | 'limited' | 'ended' | 'archived'
export type AdKind = 'campaign' | 'group'

export interface AdAccount {
  id: number
  platform: AdPlatform
  external_id: string
  name: string
  currency: string
  timezone: string
  token_expires_at: string | null
  limit_amount: number // hạn mức PagePilot canh, 0 = không đặt
  limit_level: number // 0 | 80 | 99 | 100
  limit_error: string
}

export interface AdFound {
  id: string
  name: string
  currency: string
  timezone: string
  usable: boolean
  connected: boolean
}

export interface AdMetrics {
  spend: number
  impressions: number
  clicks: number
  messages: number
  conversions: number
  value: number
  link_clicks: number
  leads: number
  carts: number
}

export interface AdEntity {
  id: string
  name: string
  active: boolean
  state: AdState
  budget: number | null
  budget_kind: 'daily' | 'total' | 'shared' | ''
  metrics: AdMetrics
  groups?: AdEntity[]
}

export interface AdReport {
  campaigns: AdEntity[]
  totals: AdMetrics
  truncated: boolean
  fetched_at: string
}

export interface AdChange {
  id: number
  platform: AdPlatform
  account_name: string
  currency: string
  target_name: string
  action: 'status' | 'budget' | 'create' | 'delete' | 'limit' | 'limit_zero'
  old_value: string
  new_value: string
  error: string
  user_name: string
  created_at: string
}

export interface AdScore {
  platform: AdPlatform
  account: string
  currency: string
  id: string
  name: string
  verdict: 'good' | 'bad' | 'watch'
  reason: string
  tip: string
}

export interface AdAnalysis {
  from: string
  to: string
  items: AdScore[]
  errors: string[]
  ai: string
  ai_tips: string[]
  ai_error: string
}

export type AdGoal = 'messages' | 'post' | 'traffic' | 'sales' | 'clicks' | 'conversions'

export interface AdPlace {
  id: string
  name: string
  type: string
}

export interface AdPost {
  id: string
  text: string
  image: string
  created: string
}

export interface AdDraft {
  goal: AdGoal
  name: string
  budget: number
  end_date: string
  places: AdPlace[]
  url: string
  page_id: string
  post_id: string
  pixel_id: string
  text: string
  headline: string
  cta: string
  image: string | null
  age_min: number
  age_max: number
  gender: string
  headlines: string[]
  descriptions: string[]
  keywords: string[]
  match: string
}

/** Hạn mức chi tiêu của một tài khoản. null = không đọc được, hoặc nền tảng không có */
export interface AdLimit {
  amount: number
  period: 'day' | 'month' | ''
  pause: boolean
  level: number
  watch_error: string
  platform: { cap: number; spent: number } | null
  spent_day: number | null
  spent_month: number | null
  error: string
  can_notify: boolean
}

/** Loại tiền để xem ('' = theo từng tài khoản) và tỉ giá */
export interface AdCurrency {
  currency: string
  custom: Record<string, number> // 1 đơn vị tiền tài khoản = ? tiền để xem
  rates: Record<string, number> // tự động: 1 VND = ? ngoại tệ
  updated_at: string
}

export type AlertChannel = 'telegram' | 'zalo'

export interface AdAlert {
  zalo_bot_name: string
  zalo_chat_id: string
  zalo_chat_title: string
  bot_name: string
  chat_id: string
  chat_title: string
  enabled: boolean
  send_hour: number
  timezone: string
  days: number
  use_ai: boolean
  target_roas: number
  target_currency: string
  target_message_cost: number
  target_result_cost: number
  next_run_at: string
  last_sent_at: string | null
  last_error: string
}

export interface AdAlertInfo {
  alert: AdAlert
  timezones: string[]
  ai_ready: boolean
}

export const adsApi = {
  async accounts() {
    const { data } = await api.get<{ accounts: AdAccount[] }>('/ads/accounts')
    return data.accounts
  },
  async preview(platform: AdPlatform, credential: string) {
    const { data } = await api.post<{ accounts: AdFound[] }>('/ads/accounts/preview', { platform, credential })
    return data.accounts
  },
  async connect(platform: AdPlatform, credential: string, ids: string[]) {
    await api.post('/ads/accounts', { platform, credential, ids })
  },
  async disconnect(id: number) {
    await api.delete(`/ads/accounts/${id}`)
  },
  async campaigns(id: number, from: string, to: string, refresh: boolean) {
    const { data } = await api.get<AdReport>(`/ads/accounts/${id}/campaigns`, { params: { from, to, refresh: refresh ? 1 : undefined } })
    return data
  },
  async setStatus(account: number, kind: AdKind, id: string, active: boolean) {
    const { data } = await api.post<{ item: AdEntity }>(`/ads/accounts/${account}/status`, { kind, id, active })
    return data.item
  },
  async setBudget(account: number, kind: AdKind, id: string, amount: number, confirm_big: boolean) {
    const { data } = await api.post<{ item: AdEntity }>(`/ads/accounts/${account}/budget`, { kind, id, amount, confirm_big })
    return data.item
  },
  async createOptions(account: number) {
    return (await api.get<{ pages: { id: string; name: string }[]; pixels: { id: string; name: string }[] }>(`/ads/accounts/${account}/create-options`)).data
  },
  async locations(account: number, q: string) {
    return (await api.get<{ places: AdPlace[] }>(`/ads/accounts/${account}/locations`, { params: { q } })).data.places
  },
  async posts(account: number, page_id: string) {
    return (await api.get<{ posts: AdPost[] }>(`/ads/accounts/${account}/posts`, { params: { page_id } })).data.posts
  },
  async create(account: number, draft: AdDraft) {
    return (await api.post<{ item: AdEntity }>(`/ads/accounts/${account}/create`, draft, { timeout: 200000 })).data.item
  },
  async remove(account: number, kind: AdKind, id: string) {
    await api.post(`/ads/accounts/${account}/delete`, { kind, id })
  },
  async limit(account: number) {
    return (await api.get<AdLimit>(`/ads/accounts/${account}/limit`, { timeout: 60000 })).data
  },
  async saveLimit(account: number, amount: number, period: 'day' | 'month', pause: boolean) {
    await api.put(`/ads/accounts/${account}/limit`, { amount, period, pause })
  },
  async savePlatformLimit(account: number, action: 'set' | 'reset' | 'remove', amount = 0) {
    return (await api.put<{ platform: { cap: number; spent: number } }>(`/ads/accounts/${account}/limit/platform`, { action, amount }, { timeout: 60000 })).data.platform
  },
  async currency() {
    return (await api.get<AdCurrency>('/ads/currency')).data
  },
  async saveCurrency(currency: string, custom: Record<string, number>) {
    return (await api.put<AdCurrency>('/ads/currency', { currency, custom })).data
  },
  async changes() {
    const { data } = await api.get<{ changes: AdChange[] }>('/ads/changes')
    return data.changes
  },
  async analysis(ai: boolean) {
    const { data } = await api.get<AdAnalysis>('/ads/analysis', { params: { ai: ai ? 1 : undefined }, timeout: 180000 })
    return data
  },
  async alert() {
    return (await api.get<AdAlertInfo>('/ads/alert')).data
  },
  async saveAlert(a: AdAlert) {
    return (await api.put<AdAlertInfo>('/ads/alert', a)).data
  },
  async connectBot(channel: AlertChannel, token: string) {
    return (await api.post<AdAlertInfo>('/ads/alert/bot', { channel, token })).data
  },
  async removeBot(channel: AlertChannel) {
    return (await api.delete<AdAlertInfo>('/ads/alert/bot', { params: { channel } })).data
  },
  async findChats(channel: AlertChannel) {
    return (await api.post<{ chats: { id: string; title: string }[] }>('/ads/alert/chats', undefined, { params: { channel } })).data.chats
  },
  async sendAlert() {
    await api.post('/ads/alert/send', undefined, { timeout: 180000 })
  }
}

export const platformName = (p: AdPlatform) => (p === 'meta' ? 'Facebook Ads' : 'Google Ads')
export const platformBadge = (p: AdPlatform) => (p === 'meta' ? 'bg-blue-50 text-blue-700' : 'bg-amber-50 text-amber-800')

const states: Record<AdState, { label: string; cls: string }> = {
  active: { label: 'Đang chạy', cls: 'bg-emerald-100 text-emerald-700' },
  paused: { label: 'Đang tắt', cls: 'bg-slate-200 text-slate-600' },
  review: { label: 'Đang xét duyệt', cls: 'bg-indigo-100 text-indigo-700' },
  issues: { label: 'Có vấn đề', cls: 'bg-rose-100 text-rose-700' },
  limited: { label: 'Bị hạn chế', cls: 'bg-amber-100 text-amber-800' },
  ended: { label: 'Đã kết thúc', cls: 'bg-slate-200 text-slate-600' },
  archived: { label: 'Đã xoá / lưu trữ', cls: 'bg-slate-100 text-slate-500' }
}
export const stateInfo = (s: AdState) => states[s] || states.paused

export function money(v: number, currency: string): string {
  try {
    return new Intl.NumberFormat('vi-VN', { style: 'currency', currency }).format(v)
  } catch {
    return `${count(v)} ${currency}`
  }
}
export const count = (v: number) => new Intl.NumberFormat('vi-VN', { maximumFractionDigits: 1 }).format(v)

/** 1 `from` = ? `to` theo tỉ giá tự động; 0 = chưa có tỉ giá */
export function autoRate(perVnd: Record<string, number>, from: string, to: string): number {
  const get = (c: string) => (c === 'VND' ? 1 : perVnd[c] || 0)
  return get(from) > 0 ? get(to) / get(from) : 0
}
export const rateText = (v: number) => new Intl.NumberFormat('vi-VN', { maximumSignificantDigits: 6 }).format(v)

/** Một chỉ số trong bảng và ô tổng. fbOnly: Google không có số này, hiện dấu gạch thay vì 0. */
export interface AdMetricCol {
  key: string
  label: string
  fbOnly?: boolean
  show: (m: AdMetrics, currency: string) => string
}
const per = (a: number, b: number, cur: string) => (a > 0 && b > 0 ? money(a / b, cur) : '—')
const rate = (a: number, b: number) => (b > 0 ? `${new Intl.NumberFormat('vi-VN', { maximumFractionDigits: 2 }).format((a / b) * 100)}%` : '—')

export const metricCols: AdMetricCol[] = [
  { key: 'spend', label: 'Chi phí', show: (m, c) => money(m.spend, c) },
  { key: 'impressions', label: 'Hiển thị', show: (m) => count(m.impressions) },
  { key: 'cpm', label: 'Giá / 1.000 lần hiển thị (CPM)', show: (m, c) => per(m.spend * 1000, m.impressions, c) },
  { key: 'clicks', label: 'Lượt nhấp', show: (m) => count(m.clicks) },
  { key: 'ctr', label: 'Tỷ lệ nhấp (CTR)', show: (m) => rate(m.clicks, m.impressions) },
  { key: 'cpc', label: 'Giá / nhấp', show: (m, c) => per(m.spend, m.clicks, c) },
  { key: 'link_clicks', label: 'Nhấp vào đường dẫn', fbOnly: true, show: (m) => count(m.link_clicks) },
  { key: 'messages', label: 'Tin nhắn', fbOnly: true, show: (m) => count(m.messages) },
  { key: 'cost_message', label: 'Giá / tin nhắn', fbOnly: true, show: (m, c) => per(m.spend, m.messages, c) },
  { key: 'leads', label: 'Khách tiềm năng', fbOnly: true, show: (m) => count(m.leads) },
  { key: 'cost_lead', label: 'Giá / khách tiềm năng', fbOnly: true, show: (m, c) => per(m.spend, m.leads, c) },
  { key: 'carts', label: 'Thêm vào giỏ', fbOnly: true, show: (m) => count(m.carts) },
  { key: 'conversions', label: 'Mua / chuyển đổi', show: (m) => count(m.conversions) },
  { key: 'cost_conversion', label: 'Giá / chuyển đổi', show: (m, c) => per(m.spend, m.conversions, c) },
  { key: 'conversion_rate', label: 'Tỷ lệ chuyển đổi', show: (m) => rate(m.conversions, m.clicks) },
  { key: 'value', label: 'Doanh thu từ quảng cáo', show: (m, c) => money(m.value, c) },
  { key: 'aov', label: 'Giá trị mỗi đơn', show: (m, c) => per(m.value, m.conversions, c) },
  { key: 'roas', label: 'ROAS', show: (m) => (m.spend > 0 && m.value > 0 ? `${count(m.value / m.spend)}x` : '—') }
]
export const metricPresets: { label: string; keys: string[] }[] = [
  { label: 'Mặc định', keys: ['spend', 'impressions', 'clicks', 'cpc', 'messages', 'conversions', 'roas'] },
  { label: 'Bán qua tin nhắn', keys: ['spend', 'cpm', 'ctr', 'messages', 'cost_message'] },
  { label: 'Bán trên website', keys: ['spend', 'cpm', 'ctr', 'cpc', 'carts', 'conversions', 'cost_conversion', 'value', 'roas'] }
]

/** Ngày YYYY-MM-DD theo giờ của trình duyệt, lùi `back` ngày so với hôm nay */
export function dayBack(back: number): string {
  const d = new Date()
  d.setDate(d.getDate() - back)
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}
