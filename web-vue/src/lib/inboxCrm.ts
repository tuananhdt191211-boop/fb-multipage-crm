// Hộp thư: thẻ khách, chia khách cho nhân viên, cài đặt chia khách (dùng chung cho các thành phần trong Hộp thư).
// Trạng thái nằm ở mức module (một bản duy nhất) nên không phải truyền qua nhiều tầng; nạp một lần khi mở Hộp thư
// và chỉ nạp lại khi chính mình đổi, hoặc khi thấy thẻ lạ (người khác vừa tạo).
import { reactive } from 'vue'
import { api } from './api'

export interface InboxTagItem {
  id: number
  name: string
  color: string
  count: number
}
export interface AssigneeItem {
  id: number
  name: string
  avatar_url: string
  role: 'owner' | 'staff'
  open_count: number
}
export interface InboxSettings {
  staff_only_assigned: boolean
  auto_assign: boolean
  auto_assign_user_ids: number[]
  auto_hide_phone: boolean
  auto_hide_links: boolean
  auto_hide_keywords: string
}

export const inboxMeta = reactive({
  loaded: false,
  tags: [] as InboxTagItem[],
  assignees: [] as AssigneeItem[],
  me: { id: 0, name: '', is_owner: false, role: '' },
  settings: {
    staff_only_assigned: false,
    auto_assign: false,
    auto_assign_user_ids: [] as number[],
    auto_hide_phone: false,
    auto_hide_links: false,
    auto_hide_keywords: ''
  } as InboxSettings
})

// Tên màu → lớp CSS (viết đủ chuỗi để Tailwind nhận ra)
export const TAG_COLORS = ['slate', 'red', 'orange', 'amber', 'lime', 'emerald', 'teal', 'sky', 'blue', 'violet', 'pink'] as const
export const TAG_STYLE: Record<string, { chip: string; dot: string }> = {
  slate: { chip: 'bg-slate-100 text-slate-700 border-slate-200', dot: 'bg-slate-400' },
  red: { chip: 'bg-red-50 text-red-700 border-red-200', dot: 'bg-red-500' },
  orange: { chip: 'bg-orange-50 text-orange-700 border-orange-200', dot: 'bg-orange-500' },
  amber: { chip: 'bg-amber-50 text-amber-800 border-amber-200', dot: 'bg-amber-500' },
  lime: { chip: 'bg-lime-50 text-lime-800 border-lime-200', dot: 'bg-lime-500' },
  emerald: { chip: 'bg-emerald-50 text-emerald-700 border-emerald-200', dot: 'bg-emerald-500' },
  teal: { chip: 'bg-teal-50 text-teal-700 border-teal-200', dot: 'bg-teal-500' },
  sky: { chip: 'bg-sky-50 text-sky-700 border-sky-200', dot: 'bg-sky-500' },
  blue: { chip: 'bg-blue-50 text-blue-700 border-blue-200', dot: 'bg-blue-500' },
  violet: { chip: 'bg-violet-50 text-violet-700 border-violet-200', dot: 'bg-violet-500' },
  pink: { chip: 'bg-pink-50 text-pink-700 border-pink-200', dot: 'bg-pink-500' }
}
export const tagStyle = (color: string) => TAG_STYLE[color] || TAG_STYLE.slate!

export const apiMessage = (e: any, fallback: string): string => e?.response?.data?.error || fallback

let loading: Promise<void> | null = null
export function loadInboxMeta(force = false): Promise<void> {
  if (loading) return loading
  if (inboxMeta.loaded && !force) return Promise.resolve()
  loading = api
    .get('/inbox/meta')
    .then(({ data }) => {
      inboxMeta.tags = data.tags || []
      inboxMeta.assignees = data.assignees || []
      inboxMeta.me = data.me || inboxMeta.me
      if (data.settings) {
        inboxMeta.settings = { ...inboxMeta.settings, ...data.settings, auto_assign_user_ids: data.settings.auto_assign_user_ids || [] }
      }
      inboxMeta.loaded = true
    })
    .catch(() => {
      /* lần sau thử lại */
    })
    .finally(() => {
      loading = null
    })
  return loading
}

export const tagById = (id: number) => inboxMeta.tags.find((t) => t.id === id)
export const assigneeById = (id?: number | null) => (id ? inboxMeta.assignees.find((a) => a.id === id) : undefined)

export async function createTag(name: string, color: string): Promise<InboxTagItem> {
  const { data } = await api.post('/inbox/tags', { name, color })
  const tag = { ...data.tag, count: 0 } as InboxTagItem
  inboxMeta.tags = [...inboxMeta.tags, tag].sort((a, b) => a.name.localeCompare(b.name))
  return tag
}

export async function updateTag(id: number, name: string, color: string) {
  const { data } = await api.put(`/inbox/tags/${id}`, { name, color })
  const t = tagById(id)
  if (t) Object.assign(t, { name: data.tag.name, color: data.tag.color })
}

export async function deleteTag(id: number) {
  await api.delete(`/inbox/tags/${id}`)
  inboxMeta.tags = inboxMeta.tags.filter((t) => t.id !== id)
}

export async function setConversationTags(convId: number, tagIds: number[]): Promise<number[]> {
  const { data } = await api.put(`/inbox/conversations/${convId}/tags`, { tag_ids: tagIds })
  return data.tag_ids || []
}

export async function assignConversation(convId: number, userId: number | null): Promise<number | null> {
  const { data } = await api.put(`/inbox/conversations/${convId}/assign`, { user_id: userId })
  return data.assigned_user_id ?? null
}

export async function saveInboxSettings(s: InboxSettings) {
  const { data } = await api.put('/inbox/settings', s)
  inboxMeta.settings = { ...inboxMeta.settings, ...data.settings, auto_assign_user_ids: data.settings.auto_assign_user_ids || [] }
}
