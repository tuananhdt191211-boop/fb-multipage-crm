<script setup lang="ts">
// Quản lý bình luận trên bài viết của Fanpage: trả lời công khai, nhắn riêng cho người bình luận, ẩn / hiện, thích, xoá,
// giao cho nhân viên, đánh dấu đã xử lý, dịch bình luận nước ngoài. Dữ liệu nhận qua webhook "feed" hoặc bấm "Kéo bình luận".
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { CheckCircle2, EyeOff, Eye, ExternalLink, Languages, Loader2, MessageCircle, MessageSquare, RefreshCw, Search, Send, ThumbsUp, Trash2, UserCheck } from 'lucide-vue-next'
import { api } from '../../lib/api'
import { apiMessage, assigneeById, inboxMeta, loadInboxMeta } from '../../lib/inboxCrm'
import { isTranslatable, translateTexts, type TrItem } from '../../lib/inboxTranslate'
import { ui } from '../../lib/uiI18n'

interface CommentItem {
  id: number
  page_id: string
  post_id: string
  comment_id: string
  parent_id: string
  from_id: string
  from_name: string
  message: string
  attachment_url: string
  is_page: boolean
  is_hidden: boolean
  auto_hidden: boolean
  status: 'new' | 'replied' | 'done'
  assigned_user_id: number | null
  conversation_id: number | null
  post_message: string
  post_url: string
  created_time: string
  replies: CommentItem[]
}
interface PageLite {
  page_id: string
  name: string
}

const props = defineProps<{ pages: PageLite[] }>()
const emit = defineEmits<{ openConversation: [id: number]; counts: [n: number] }>()

type Tab = 'new' | 'replied' | 'done' | 'hidden'
const tab = ref<Tab>('new')
const pageFilter = ref('all')
const search = ref('')
const comments = ref<CommentItem[]>([])
const counts = ref<Record<string, number>>({ new: 0, replied: 0, done: 0, hidden: 0 })
const loading = ref(false)
const syncing = ref(false)
const errorMsg = ref('')
const notice = ref('')
const busy = ref<Record<number, boolean>>({})
const composer = ref<{ id: number; mode: 'reply' | 'private'; text: string } | null>(null)
const translations = ref<Record<number, TrItem>>({})

const tabs: { v: Tab; l: string }[] = [
  { v: 'new', l: 'Cần trả lời' },
  { v: 'replied', l: 'Đã trả lời' },
  { v: 'done', l: 'Đã xử lý' },
  { v: 'hidden', l: 'Đã ẩn' }
]

let seq = 0
async function load(silent = false) {
  const mine = ++seq
  if (!silent) loading.value = true
  errorMsg.value = ''
  try {
    const { data } = await api.get('/inbox/comments', { params: { status: tab.value, page_id: pageFilter.value, q: search.value.trim() || undefined } })
    if (mine !== seq) return // đã có lần tải mới hơn
    comments.value = (data.comments || []).map((c: CommentItem) => ({ ...c, replies: c.replies || [] }))
    counts.value = { new: 0, replied: 0, done: 0, hidden: 0, ...(data.counts || {}) }
    emit('counts', counts.value.new || 0)
  } catch (e) {
    if (mine === seq) errorMsg.value = apiMessage(e, 'Không tải được bình luận.')
  } finally {
    if (mine === seq) loading.value = false
  }
}

async function syncNow() {
  syncing.value = true
  errorMsg.value = ''
  notice.value = ''
  try {
    const { data } = await api.post('/inbox/comments/sync', { page_id: pageFilter.value })
    notice.value = `Đã kéo ${data.synced} bình luận từ Facebook.`
    await load(true)
  } catch (e) {
    errorMsg.value = apiMessage(e, 'Không kéo được bình luận.')
  } finally {
    syncing.value = false
  }
}

let timer: number | null = null
let searchTimer: number | null = null
onMounted(() => {
  void loadInboxMeta()
  void load()
  timer = window.setInterval(() => document.visibilityState === 'visible' && load(true), 45000)
})
onBeforeUnmount(() => {
  if (timer) clearInterval(timer)
  if (searchTimer) clearTimeout(searchTimer)
})
watch([tab, pageFilter], () => void load())
watch(search, () => {
  if (searchTimer) clearTimeout(searchTimer)
  searchTimer = window.setTimeout(() => void load(), 350)
})

// ----- Thao tác
async function run(c: CommentItem, fn: () => Promise<void>, okMsg = '') {
  if (busy.value[c.id]) return
  busy.value = { ...busy.value, [c.id]: true }
  errorMsg.value = ''
  notice.value = ''
  try {
    await fn()
    if (okMsg) notice.value = okMsg
    await load(true)
  } catch (e) {
    errorMsg.value = apiMessage(e, 'Thao tác không thành công.')
  } finally {
    busy.value = { ...busy.value, [c.id]: false }
  }
}

const startComposer = (c: CommentItem, mode: 'reply' | 'private') => {
  composer.value = composer.value?.id === c.id && composer.value.mode === mode ? null : { id: c.id, mode, text: '' }
}

async function sendComposer(c: CommentItem) {
  const cp = composer.value
  if (!cp || !cp.text.trim()) return
  const text = cp.text.trim()
  await run(
    c,
    async () => {
      if (cp.mode === 'reply') {
        await api.post(`/inbox/comments/${c.id}/reply`, { message: text })
      } else {
        const { data } = await api.post(`/inbox/comments/${c.id}/private-reply`, { message: text })
        c.conversation_id = data.conversation_id || c.conversation_id
      }
      composer.value = null
    },
    cp.mode === 'reply' ? 'Đã trả lời bình luận.' : 'Đã nhắn riêng cho khách. Cuộc trò chuyện đã mở trong tab Tin nhắn.'
  )
}

const toggleHidden = (c: CommentItem) => run(c, async () => void (await api.post(`/inbox/comments/${c.id}/hide`, { hidden: !c.is_hidden })))
const like = (c: CommentItem) => run(c, async () => void (await api.post(`/inbox/comments/${c.id}/like`)), 'Đã thích bình luận.')
const setStatus = (c: CommentItem, status: 'new' | 'done') => run(c, async () => void (await api.put(`/inbox/comments/${c.id}`, { status })))
const assign = (c: CommentItem, v: string) =>
  run(c, async () => void (await api.put(`/inbox/comments/${c.id}`, v ? { assigned_user_id: Number(v) } : { clear_assignee: true })))
const remove = (c: CommentItem) => {
  if (!window.confirm('Xoá bình luận này trên Facebook? Không khôi phục được.')) return Promise.resolve()
  return run(c, async () => void (await api.delete(`/inbox/comments/${c.id}`)), 'Đã xoá bình luận.')
}

async function translate(c: CommentItem) {
  if (!isTranslatable(c.message)) return
  try {
    const [it] = await translateTexts([c.message], ui.lang || 'vi')
    if (it) translations.value = { ...translations.value, [c.id]: it }
  } catch (e) {
    errorMsg.value = apiMessage(e, 'Không dịch được lúc này.')
  }
}

// ----- Hiển thị
const pageName = (id: string) => props.pages.find((p) => p.page_id === id)?.name || id
function ago(iso: string): string {
  const s = Math.max(0, Math.round((Date.now() - new Date(iso).getTime()) / 1000))
  if (s < 60) return 'vừa xong'
  if (s < 3600) return `${Math.round(s / 60)} phút trước`
  if (s < 86400) return `${Math.round(s / 3600)} giờ trước`
  return `${Math.round(s / 86400)} ngày trước`
}
const initials = (n: string) => (n || '?').trim().split(/\s+/).slice(-2).map((w) => w[0] || '').join('').toUpperCase() || '?'
const assigneeOptions = computed(() => inboxMeta.assignees)
const staffRestricted = computed(() => inboxMeta.me.role === 'staff' && inboxMeta.settings.staff_only_assigned)
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col bg-slate-50" data-testid="comments-pane">
    <!-- Bộ lọc -->
    <div class="shrink-0 space-y-2 border-b border-slate-200 bg-white px-3 py-2.5 sm:px-5">
      <div class="flex flex-wrap items-center gap-2">
        <div class="flex rounded-xl bg-slate-100 p-1" data-testid="comment-tabs">
          <button
            v-for="t in tabs"
            :key="t.v"
            type="button"
            class="rounded-lg px-3 py-1 text-xs font-semibold transition cursor-pointer"
            :class="tab === t.v ? 'bg-white text-emerald-700 shadow-2xs' : 'text-slate-600 hover:text-slate-900'"
            :data-tab="t.v"
            @click="tab = t.v"
          >
            {{ t.l }}
            <span class="ml-1 rounded-full px-1.5 text-[10px] font-bold" :class="t.v === 'new' && counts.new ? 'bg-rose-600 text-white' : 'bg-slate-200 text-slate-600'">{{ counts[t.v] || 0 }}</span>
          </button>
        </div>
        <select v-model="pageFilter" class="rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-semibold text-slate-800 outline-none focus:border-emerald-600">
          <option value="all">Tất cả Fanpage</option>
          <option v-for="p in pages" :key="p.page_id" :value="p.page_id">{{ p.name }}</option>
        </select>
        <div class="relative min-w-[160px] flex-1 sm:max-w-xs">
          <Search class="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
          <input v-model="search" placeholder="Tìm nội dung, tên khách, bài viết..." class="w-full rounded-xl border border-slate-200 bg-white py-1.5 pl-8 pr-3 text-xs outline-none focus:border-emerald-600" />
        </div>
        <button type="button" class="ml-auto inline-flex items-center gap-1.5 rounded-xl bg-emerald-600 px-3 py-1.5 text-xs font-semibold text-white hover:bg-emerald-700 disabled:opacity-60 cursor-pointer" :disabled="syncing" data-testid="comments-sync" @click="syncNow">
          <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': syncing }" />
          <span>{{ syncing ? 'Đang kéo...' : 'Kéo bình luận từ FB' }}</span>
        </button>
      </div>
      <p v-if="errorMsg" class="rounded-lg bg-red-50 px-3 py-1.5 text-xs font-semibold text-red-700" data-testid="comments-error">{{ errorMsg }}</p>
      <p v-else-if="notice" class="flex items-center gap-1.5 rounded-lg bg-emerald-50 px-3 py-1.5 text-xs font-semibold text-emerald-800" data-testid="comments-notice"><CheckCircle2 class="h-3.5 w-3.5" /> {{ notice }}</p>
    </div>

    <!-- Danh sách -->
    <div class="min-h-0 flex-1 overflow-y-auto px-3 py-3 sm:px-5">
      <div v-if="loading && !comments.length" class="flex items-center justify-center gap-2 py-16 text-sm text-slate-500"><Loader2 class="h-5 w-5 animate-spin text-emerald-600" /> Đang tải...</div>
      <div v-else-if="!comments.length" class="mx-auto max-w-md py-16 text-center text-sm text-slate-500" data-testid="comments-empty">
        <MessageCircle class="mx-auto h-10 w-10 text-slate-300" />
        <p class="mt-3 font-semibold text-slate-700">Chưa có bình luận nào ở mục này.</p>
        <p class="mt-1 text-xs">Bình luận mới tự về khi đã bật webhook "feed" cho Fanpage.</p>
        <p class="mt-1 text-xs">Hoặc bấm nút "Kéo bình luận từ FB" ở trên để lấy các bình luận gần đây.</p>
      </div>

      <ul class="mx-auto max-w-3xl space-y-3">
        <li v-for="c in comments" :key="c.id" class="rounded-2xl border bg-white p-4 shadow-sm" :class="c.status === 'new' ? 'border-emerald-300' : 'border-slate-200'" data-testid="comment">
          <div class="flex items-start gap-3">
            <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-gradient-to-br from-sky-500 to-indigo-600 text-xs font-bold text-white" data-i18n="skip">{{ initials(c.from_name) }}</div>
            <div class="min-w-0 flex-1">
              <div class="flex flex-wrap items-center gap-x-2 gap-y-0.5">
                <b class="text-sm text-slate-900" data-i18n="skip">{{ c.from_name || 'Khách' }}</b>
                <span class="text-[11px] text-slate-400">{{ ago(c.created_time) }}</span>
                <span class="rounded-md bg-slate-100 px-1.5 py-0.5 text-[10px] font-medium text-slate-600" data-i18n="skip">{{ pageName(c.page_id) }}</span>
                <span v-if="c.is_hidden" class="inline-flex items-center gap-1 rounded-md bg-amber-100 px-1.5 py-0.5 text-[10px] font-bold text-amber-800" data-testid="comment-hidden"><EyeOff class="h-3 w-3" /> {{ c.auto_hidden ? 'Tự ẩn' : 'Đã ẩn' }}</span>
                <span v-if="c.status === 'replied'" class="rounded-md bg-emerald-100 px-1.5 py-0.5 text-[10px] font-bold text-emerald-800">Đã trả lời</span>
                <span v-if="c.assigned_user_id && assigneeById(c.assigned_user_id)" class="inline-flex items-center gap-1 rounded-md bg-slate-800 px-1.5 py-0.5 text-[10px] font-bold text-white" data-i18n="skip"><UserCheck class="h-2.5 w-2.5" /> {{ assigneeById(c.assigned_user_id)!.name }}</span>
              </div>
              <p class="mt-1 whitespace-pre-wrap break-words text-[13.5px] leading-relaxed text-slate-800" data-i18n="skip" data-testid="comment-text">{{ c.message }}</p>
              <img v-if="c.attachment_url" :src="c.attachment_url" class="mt-2 max-h-40 rounded-lg border border-slate-200 object-contain" alt="" referrerpolicy="no-referrer" />
              <p v-if="translations[c.id] && !translations[c.id]!.same && !translations[c.id]!.failed" class="mt-1.5 whitespace-pre-wrap border-t border-slate-100 pt-1.5 text-[12.5px] italic text-emerald-800" data-i18n="skip" data-testid="comment-translation">{{ translations[c.id]!.text }}</p>
              <p v-if="c.post_message" class="mt-2 flex items-center gap-1.5 truncate text-[11px] text-slate-400">
                <span class="shrink-0">Bài viết:</span>
                <a v-if="c.post_url" :href="c.post_url" target="_blank" rel="noopener noreferrer" class="inline-flex min-w-0 items-center gap-1 text-sky-700 hover:underline" data-i18n="skip"><span class="truncate">{{ c.post_message }}</span><ExternalLink class="h-3 w-3 shrink-0" /></a>
                <span v-else class="truncate" data-i18n="skip">{{ c.post_message }}</span>
              </p>

              <!-- Các trả lời -->
              <ul v-if="c.replies.length" class="mt-3 space-y-2 border-l-2 border-slate-100 pl-3">
                <li v-for="r in c.replies" :key="r.id" class="text-xs" data-testid="comment-reply">
                  <b :class="r.is_page ? 'text-emerald-700' : 'text-slate-700'" data-i18n="skip">{{ r.from_name }}</b>
                  <span class="ml-1 text-[10px] text-slate-400">{{ ago(r.created_time) }}</span>
                  <p class="whitespace-pre-wrap break-words text-slate-700" data-i18n="skip">{{ r.message }}</p>
                </li>
              </ul>

              <!-- Thao tác -->
              <div class="mt-3 flex flex-wrap items-center gap-1.5" :class="busy[c.id] ? 'opacity-60' : ''">
                <button type="button" class="inline-flex items-center gap-1 rounded-lg bg-emerald-600 px-2.5 py-1 text-[11px] font-bold text-white hover:bg-emerald-700 cursor-pointer" data-testid="act-reply" @click="startComposer(c, 'reply')"><MessageSquare class="h-3 w-3" /> Trả lời</button>
                <button v-if="!c.is_page" type="button" class="inline-flex items-center gap-1 rounded-lg border border-sky-300 bg-sky-50 px-2.5 py-1 text-[11px] font-bold text-sky-800 hover:bg-sky-100 cursor-pointer" data-testid="act-private" @click="startComposer(c, 'private')"><Send class="h-3 w-3" /> Nhắn riêng</button>
                <button v-if="c.conversation_id" type="button" class="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-[11px] font-semibold text-slate-700 hover:bg-slate-50 cursor-pointer" data-testid="act-open-conv" @click="emit('openConversation', c.conversation_id!)">Mở hội thoại</button>
                <button type="button" class="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2 py-1 text-[11px] font-semibold text-slate-600 hover:bg-slate-50 cursor-pointer" data-testid="act-hide" @click="toggleHidden(c)">
                  <component :is="c.is_hidden ? Eye : EyeOff" class="h-3 w-3" /> {{ c.is_hidden ? 'Hiện lại' : 'Ẩn' }}
                </button>
                <button type="button" class="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2 py-1 text-[11px] font-semibold text-slate-600 hover:bg-slate-50 cursor-pointer" @click="like(c)"><ThumbsUp class="h-3 w-3" /> Thích</button>
                <button v-if="isTranslatable(c.message) && !translations[c.id]" type="button" class="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2 py-1 text-[11px] font-semibold text-slate-600 hover:bg-slate-50 cursor-pointer" data-testid="act-translate" @click="translate(c)"><Languages class="h-3 w-3" /> Dịch</button>
                <button type="button" class="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2 py-1 text-[11px] font-semibold text-slate-600 hover:bg-slate-50 cursor-pointer" data-testid="act-status" @click="setStatus(c, c.status === 'done' ? 'new' : 'done')">
                  <CheckCircle2 class="h-3 w-3" /> {{ c.status === 'done' ? 'Mở lại' : 'Xong' }}
                </button>
                <select v-if="!staffRestricted" class="rounded-lg border border-slate-200 bg-white px-1.5 py-1 text-[11px] font-semibold text-slate-600 outline-none" :value="c.assigned_user_id || ''" data-i18n="skip" data-testid="act-assign" @change="assign(c, ($event.target as HTMLSelectElement).value)">
                  <option value="">—</option>
                  <option v-for="a in assigneeOptions" :key="a.id" :value="a.id">{{ a.name }}</option>
                </select>
                <button type="button" class="ml-auto inline-flex items-center gap-1 rounded-lg px-2 py-1 text-[11px] font-semibold text-rose-600 hover:bg-rose-50 cursor-pointer" data-testid="act-delete" @click="remove(c)"><Trash2 class="h-3 w-3" /> Xoá</button>
              </div>

              <!-- Ô soạn trả lời / nhắn riêng -->
              <div v-if="composer && composer.id === c.id" class="mt-3 space-y-2 rounded-xl bg-slate-50 p-3" data-testid="comment-composer">
                <p class="text-[11px] font-bold" :class="composer.mode === 'private' ? 'text-sky-800' : 'text-emerald-800'">
                  {{ composer.mode === 'private' ? 'Nhắn riêng (chỉ một tin, trong 7 ngày kể từ lúc bình luận)' : 'Trả lời công khai dưới bình luận' }}
                </p>
                <textarea v-model="composer.text" rows="3" maxlength="4000" class="w-full resize-y rounded-lg border border-slate-200 bg-white px-3 py-2 text-sm outline-none focus:border-emerald-600" data-testid="comment-composer-text" :placeholder="composer.mode === 'private' ? 'Nội dung tin nhắn gửi riêng cho khách...' : 'Nội dung trả lời công khai...'" />
                <div class="flex justify-end gap-2">
                  <button type="button" class="rounded-lg px-3 py-1.5 text-xs font-semibold text-slate-500 hover:bg-white cursor-pointer" @click="composer = null">Hủy</button>
                  <button type="button" class="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 px-3 py-1.5 text-xs font-bold text-white hover:bg-emerald-700 disabled:opacity-50 cursor-pointer" :disabled="busy[c.id] || !composer.text.trim()" data-testid="comment-composer-send" @click="sendComposer(c)">
                    <Loader2 v-if="busy[c.id]" class="h-3.5 w-3.5 animate-spin" /><Send v-else class="h-3.5 w-3.5" /> Gửi
                  </button>
                </div>
              </div>
            </div>
          </div>
        </li>
      </ul>
    </div>
  </div>
</template>
