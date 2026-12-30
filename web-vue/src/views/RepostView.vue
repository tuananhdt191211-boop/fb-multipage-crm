<script setup lang="ts">
// Quét bài để đăng: đọc bài của Fanpage qua API chính thức, lọc, chọn bài rồi sửa chữ và lên lịch (xem docs/quet-bai.md).
import { computed, onMounted, ref } from 'vue'
import { ExternalLink, Loader2, MessageCircle, Plus, ScanSearch, Share2, ThumbsUp } from 'lucide-vue-next'
import { safeHref, safeImg } from '../lib/safeUrl'
import { fmtTime } from '../lib/autopost'
import { apiErr, kindLabel, mediaSrc, repostApi, type RepostItem, type RepostPage } from '../lib/reposts'
import RepostDialog from '../components/RepostDialog.vue'
import RepostManualDialog from '../components/RepostManualDialog.vue'

const pages = ref<RepostPage[]>([])
const aiReady = ref(false)
const loading = ref(true)
const loadErr = ref('')

const LINKS_KEY = 'pp_repost_links'
const picked = ref<string[]>([])
const links = ref('')
const days = ref(30)

interface Source {
  source: string
  name: string
  next: string
  error: string
  busy: boolean
  count: number
}
const sources = ref<Source[]>([])
const scanning = computed(() => sources.value.some((s) => s.busy))
const items = ref<RepostItem[]>([])
const selected = ref<string[]>([])

onMounted(async () => {
  try {
    links.value = localStorage.getItem(LINKS_KEY) || ''
  } catch {
    /* bỏ qua */
  }
  try {
    const o = await repostApi.overview()
    pages.value = o.pages
    aiReady.value = o.ai_ready
    if (o.pages.length === 1) picked.value = [o.pages[0]!.page_id]
  } catch (e) {
    loadErr.value = apiErr(e, 'Không tải được danh sách Fanpage.')
  } finally {
    loading.value = false
  }
})

const linkList = computed(() => [...new Set(links.value.split(/[\s,]+/).filter(Boolean))].slice(0, 20))
const allPicked = computed(() => pages.value.length > 0 && picked.value.length === pages.value.length)
const togglePick = () => (picked.value = allPicked.value ? [] : pages.value.map((p) => p.page_id))

async function read(s: Source) {
  s.busy = true
  s.error = ''
  try {
    const r = await repostApi.scan(s.source, days.value, s.next)
    s.name = r.page_name
    s.next = r.next
    s.count += r.items.length
    const have = new Set(items.value.map((i) => i.key))
    items.value.push(...r.items.filter((i) => !have.has(i.key)))
  } catch (e) {
    s.error = apiErr(e, 'Không quét được. Hãy thử lại.')
  } finally {
    s.busy = false
  }
}

async function scan() {
  try {
    localStorage.setItem(LINKS_KEY, links.value)
  } catch {
    /* bỏ qua */
  }
  const nameOf = (id: string) => pages.value.find((p) => p.page_id === id)?.name || id
  items.value = items.value.filter((i) => !i.source_id) // giữ bài thêm bằng tay
  selected.value = selected.value.filter((k) => items.value.some((i) => i.key === k))
  sources.value = [...picked.value, ...linkList.value].map((source) => ({ source, name: nameOf(source), next: '', error: '', busy: true, count: 0 }))
  // Đọc 3 nguồn một lúc: đủ nhanh với 20 Fanpage mà không dồn lượt gọi Facebook
  const queue = [...sources.value]
  await Promise.all(Array.from({ length: 3 }, async () => {
    for (let s = queue.shift(); s; s = queue.shift()) await read(s)
  }))
}
const hasMore = computed(() => sources.value.some((s) => s.next && !s.error))
async function more() {
  await Promise.all(sources.value.filter((s) => s.next && !s.error).map(read))
}

// ---- Lọc
const kind = ref('')
const minLikes = ref(0)
const keyword = ref('')
const sort = ref<'new' | 'likes'>('new')
const hideUsed = ref(true)
const shown = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  return items.value
    .filter((i) => (!kind.value || i.kind === kind.value) && i.likes >= (minLikes.value || 0) && (!kw || i.text.toLowerCase().includes(kw)) && !(hideUsed.value && i.used && i.used !== 'failed'))
    .sort((a, b) => (sort.value === 'likes' ? b.likes - a.likes : b.published_at - a.published_at))
})
const allShown = computed(() => shown.value.length > 0 && shown.value.every((i) => selected.value.includes(i.key)))
function toggleShown() {
  const keys = shown.value.map((i) => i.key)
  selected.value = allShown.value ? selected.value.filter((k) => !keys.includes(k)) : [...new Set([...selected.value, ...keys])]
}
const chosen = computed(() => items.value.filter((i) => selected.value.includes(i.key)))

// ---- Hộp thoại
const showManual = ref(false)
const showEdit = ref(false)
function addManual(i: RepostItem) {
  items.value.unshift(i)
  selected.value.push(i.key)
  showManual.value = false
}
function drop(key: string) {
  selected.value = selected.value.filter((k) => k !== key)
  if (!selected.value.length) showEdit.value = false
}
const result = ref<{ count: number; first: string; last: string } | null>(null)
function done(r: { count: number; first: string; last: string; keys: string[] }) {
  result.value = r
  for (const i of items.value) if (r.keys.includes(i.key)) i.used = 'pending'
  items.value = items.value.filter((i) => i.source_id || !r.keys.includes(i.key))
  selected.value = []
  showEdit.value = false
  window.scrollTo({ top: 0, behavior: 'smooth' })
}

const inp = 'rounded-lg border border-slate-200 bg-white px-3 py-2 text-sm focus:border-emerald-500 focus:outline-none'
</script>

<template>
  <div class="min-h-screen bg-slate-50 text-slate-900">
    <div class="mx-auto min-h-screen max-w-6xl space-y-5 px-4 py-8">
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div class="max-w-2xl">
          <h1 class="flex items-center gap-2 text-xl font-extrabold"><ScanSearch class="h-6 w-6 text-emerald-600" /> Quét bài để đăng</h1>
          <p class="mt-1 text-sm text-slate-500">Quét bài có sẵn trên Fanpage, chọn bài hay, sửa chữ rồi đăng lên các Fanpage của bạn theo lịch.</p>
        </div>
        <button class="inline-flex items-center gap-2 rounded-xl border border-slate-200 bg-white px-4 py-2 text-sm font-bold hover:bg-slate-50" data-testid="open-manual" @click="showManual = true"><Plus class="h-4 w-4" /> Thêm bài bằng tay</button>
      </div>

      <p v-if="loadErr" class="rounded-xl bg-rose-50 px-4 py-2 text-sm font-semibold text-rose-600">{{ loadErr }}</p>
      <div v-if="result" class="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-xl bg-emerald-50 px-4 py-3 text-sm font-semibold text-emerald-800" data-testid="repost-done">
        <span>Đã lên lịch {{ result.count }} bài.</span>
        <span>Bài đầu {{ fmtTime(result.first) }}, bài cuối {{ fmtTime(result.last) }}.</span>
        <router-link to="/posts" class="underline">Xem lịch đăng</router-link>
      </div>

      <!-- Nguồn -->
      <section class="space-y-4 rounded-2xl border border-slate-200 bg-white p-4">
        <div class="space-y-2">
          <div class="flex items-center justify-between">
            <span class="text-sm font-extrabold">Fanpage của bạn</span>
            <button v-if="pages.length > 1" class="text-xs font-bold text-emerald-700 hover:underline" data-testid="pick-all" @click="togglePick">{{ allPicked ? 'Bỏ chọn tất cả' : 'Chọn tất cả' }}</button>
          </div>
          <p v-if="loading" class="text-sm text-slate-500">Đang tải...</p>
          <p v-else-if="!pages.length && !loadErr" class="text-sm font-semibold text-amber-700">Chưa có Fanpage nào đang kết nối. Hãy kết nối ở mục Fanpage trước.</p>
          <div class="flex max-h-40 flex-wrap gap-2 overflow-y-auto">
            <label v-for="p in pages" :key="p.page_id" class="flex max-w-full cursor-pointer items-center gap-2 rounded-full border px-3 py-1.5 text-sm font-semibold" :class="picked.includes(p.page_id) ? 'border-emerald-500 bg-emerald-50' : 'border-slate-200'">
              <input v-model="picked" type="checkbox" :value="p.page_id" :data-testid="`pick-${p.page_id}`" />
              <span class="truncate" data-i18n="skip">{{ p.name }}</span>
            </label>
          </div>
        </div>
        <label class="block space-y-1">
          <span class="text-sm font-extrabold">Fanpage của người khác</span>
          <textarea v-model="links" rows="2" class="w-full" :class="inp" placeholder="Dán link Fanpage, mỗi dòng một link" data-testid="scan-links" />
          <span class="block text-xs leading-relaxed text-slate-500">Chỉ quét được khi app Meta của bạn đã được duyệt quyền Page Public Content Access. Bài trong nhóm thì Facebook không cho app nào quét, hãy thêm bằng tay.</span>
        </label>
        <div class="flex flex-wrap items-center gap-3">
          <select v-model.number="days" :class="inp" aria-label="Khoảng thời gian">
            <option :value="7">7 ngày gần đây</option>
            <option :value="30">30 ngày gần đây</option>
            <option :value="90">90 ngày gần đây</option>
            <option :value="365">1 năm gần đây</option>
            <option :value="0">Mọi thời gian</option>
          </select>
          <button class="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-5 py-2 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-50" :disabled="scanning || (!picked.length && !linkList.length)" data-testid="scan" @click="scan">
            <Loader2 v-if="scanning" class="h-4 w-4 animate-spin" /><ScanSearch v-else class="h-4 w-4" /> Quét bài
          </button>
        </div>
        <ul v-if="sources.length" class="space-y-1 text-xs">
          <li v-for="s in sources" :key="s.source" class="flex flex-wrap items-center gap-x-2" data-testid="scan-source">
            <strong class="break-all" data-i18n="skip">{{ s.name }}</strong>
            <span v-if="s.busy" class="text-slate-500">Đang quét...</span>
            <span v-else-if="s.error" class="font-semibold text-rose-600">{{ s.error }}</span>
            <span v-else class="text-slate-500">{{ s.count }} bài</span>
          </li>
        </ul>
      </section>

      <!-- Kết quả -->
      <template v-if="items.length">
        <div class="flex flex-wrap items-center gap-2">
          <select v-model="kind" :class="inp" aria-label="Loại bài" data-testid="f-kind">
            <option value="">Mọi loại bài</option>
            <option v-for="(label, k) in kindLabel" :key="k" :value="k">{{ label }}</option>
          </select>
          <select v-model="sort" :class="inp" aria-label="Sắp xếp" data-testid="f-sort">
            <option value="new">Mới nhất trước</option>
            <option value="likes">Nhiều cảm xúc trước</option>
          </select>
          <label class="flex items-center gap-2 text-sm">Từ <input v-model.number="minLikes" type="number" min="0" class="w-20" :class="inp" aria-label="Số cảm xúc tối thiểu" data-testid="f-likes" /> cảm xúc</label>
          <input v-model="keyword" :class="inp" placeholder="Từ khoá trong bài" data-testid="f-keyword" />
          <label class="flex items-center gap-2 text-sm"><input v-model="hideUsed" type="checkbox" data-testid="f-used" /> <span>Ẩn bài đã đăng lại</span></label>
          <button class="ml-auto text-sm font-bold text-emerald-700 hover:underline disabled:opacity-50" :disabled="!shown.length" data-testid="select-shown" @click="toggleShown">{{ allShown ? 'Bỏ chọn' : `Chọn cả ${shown.length} bài` }}</button>
        </div>

        <p v-if="!shown.length" class="rounded-2xl border border-dashed border-slate-300 bg-white py-10 text-center text-sm text-slate-500">Không có bài nào khớp bộ lọc.</p>
        <ul class="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
          <li v-for="i in shown" :key="i.key" class="flex flex-col overflow-hidden rounded-2xl border bg-white" :class="selected.includes(i.key) ? 'border-emerald-500 ring-2 ring-emerald-200' : 'border-slate-200'" data-testid="scan-item">
            <label class="flex flex-1 cursor-pointer flex-col">
              <span class="flex items-center gap-2 px-3 py-2.5 text-xs">
                <input v-model="selected" type="checkbox" :value="i.key" class="h-4 w-4" />
                <strong class="truncate" data-i18n="skip">{{ i.page_name }}</strong>
                <span class="ml-auto shrink-0 text-slate-500" data-i18n="skip">{{ fmtTime(new Date(i.published_at * 1000).toISOString()) }}</span>
              </span>
              <img v-if="safeImg(mediaSrc(i.thumb))" :src="safeImg(mediaSrc(i.thumb))" alt="" loading="lazy" referrerpolicy="no-referrer" class="h-48 w-full bg-slate-100 object-cover" />
              <span class="line-clamp-4 whitespace-pre-line break-words px-3 pt-3 text-sm" data-i18n="skip">{{ i.text }}</span>
              <span class="mt-auto flex flex-wrap items-center gap-2 px-3 py-3 text-xs text-slate-500">
                <span class="rounded-full bg-slate-100 px-2 py-0.5 font-bold text-slate-700">{{ kindLabel[i.kind] }}</span>
                <span v-if="i.media.length > 1">{{ i.media.length }} ảnh</span>
                <span v-if="i.used" class="rounded-full px-2 py-0.5 font-bold" :class="i.used === 'failed' ? 'bg-rose-100 text-rose-700' : 'bg-indigo-100 text-indigo-700'">{{ i.used === 'failed' ? 'Đăng lại bị lỗi' : i.used === 'pending' || i.used === 'processing' ? 'Đã lên lịch' : 'Đã đăng lại' }}</span>
              </span>
            </label>
            <div class="flex items-center gap-3 border-t border-slate-100 px-3 py-2 text-xs text-slate-500">
              <span class="inline-flex items-center gap-1" title="Cảm xúc"><ThumbsUp class="h-3.5 w-3.5" /> {{ i.likes }}</span>
              <span class="inline-flex items-center gap-1" title="Bình luận"><MessageCircle class="h-3.5 w-3.5" /> {{ i.comments }}</span>
              <span class="inline-flex items-center gap-1" title="Chia sẻ"><Share2 class="h-3.5 w-3.5" /> {{ i.shares }}</span>
              <a v-if="i.url" :href="safeHref(i.url)" target="_blank" rel="noopener noreferrer" class="ml-auto inline-flex items-center gap-1 font-bold hover:text-emerald-700"><ExternalLink class="h-3.5 w-3.5" /> Xem gốc</a>
            </div>
          </li>
        </ul>
        <div v-if="hasMore" class="text-center">
          <button class="rounded-xl border border-slate-200 bg-white px-5 py-2 text-sm font-bold hover:bg-slate-50 disabled:opacity-50" :disabled="scanning" data-testid="scan-more" @click="more">Quét thêm bài cũ hơn</button>
        </div>
      </template>
      <p v-else-if="sources.length && !scanning" class="rounded-2xl border border-dashed border-slate-300 bg-white py-10 text-center text-sm text-slate-500">Chưa có bài nào trong khoảng thời gian này.</p>
    </div>

    <div v-if="chosen.length" class="sticky bottom-0 z-40 border-t border-slate-200 bg-white px-4 py-3 shadow-lg">
      <div class="mx-auto flex max-w-6xl items-center justify-between gap-3">
        <span class="text-sm font-bold">Đã chọn {{ chosen.length }} bài</span>
        <button class="rounded-xl bg-emerald-600 px-5 py-2.5 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-50" :disabled="chosen.length > 100 || !pages.length" :title="chosen.length > 100 ? 'Mỗi lần tối đa 100 bài' : undefined" data-testid="open-edit" @click="showEdit = true">Sửa và lên lịch</button>
      </div>
    </div>

    <RepostManualDialog v-if="showManual" @close="showManual = false" @add="addManual" />
    <RepostDialog v-if="showEdit" :items="chosen" :pages="pages" :ai-ready="aiReady" @close="showEdit = false" @drop="drop" @done="done" />
  </div>
</template>
