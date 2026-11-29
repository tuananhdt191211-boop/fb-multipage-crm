// Dịch tin nhắn trong Hộp thư (khách nói ngôn ngữ khác ↔ nhân viên). Gọi POST /inbox/translate (AI dùng chung, có bộ nhớ ở máy chủ).
import { api } from './api'

export interface TrItem {
  text: string // bản dịch (hoặc văn bản gốc nếu đã đúng ngôn ngữ đích)
  detected: string // ngôn ngữ của văn bản gốc ('' = không rõ)
  same: boolean // văn bản gốc đã là ngôn ngữ đích: không cần hiện bản dịch
  failed: boolean // AI không dịch được câu này
}

export async function translateTexts(texts: string[], target: string, opts: { convId?: number; role?: 'customer' | 'staff' } = {}): Promise<TrItem[]> {
  const { data } = await api.post('/inbox/translate', { target, texts, conversation_id: opts.convId || 0, role: opts.role || '' })
  return (data.translations || []) as TrItem[]
}

// Bỏ qua tin không có chữ để dịch (ảnh / tệp đính kèm hiện dạng "[Hình ảnh / Đính kèm]", tin quá ngắn)
export const isTranslatable = (s?: string) => !!s && s.trim().length > 1 && !/^\[[^\]]*\]$/.test(s.trim())
