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
  action: 'status' | 'budget'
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

export interface AdAlert {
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
  async connectBot(token: string) {
    return (await api.post<AdAlertInfo>('/ads/alert/bot', { token })).data
  },
  async removeBot() {
    return (await api.delete<AdAlertInfo>('/ads/alert/bot')).data
  },
  async findChats() {
    return (await api.post<{ chats: { id: string; title: string }[] }>('/ads/alert/chats')).data.chats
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

/** Ngày YYYY-MM-DD theo giờ của trình duyệt, lùi `back` ngày so với hôm nay */
export function dayBack(back: number): string {
  const d = new Date()
  d.setDate(d.getDate() - back)
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}
