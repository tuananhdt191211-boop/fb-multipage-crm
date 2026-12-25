<script setup lang="ts">
// Tạo bài tự động: hệ thống tạo sẵn ảnh AI, ảnh thường, video cho cả ngày; chủ shop chỉ duyệt.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { AlertTriangle, CalendarClock, Check, CopyCheck, Loader2, Pencil, Play, Plus, Trash2, Upload, X } from 'lucide-vue-next'
import PlanDialog from '../components/content/PlanDialog.vue'
import ReviewCard from '../components/content/ReviewCard.vue'
import { contentApi, type ContentItem, type ContentOverview, type ContentPhoto, type ContentPlan, type ItemStatus, type Pick } from '../lib/autoContent'
import { uiLocaleTag } from '../lib/uiI18n'

type Tab = 'review' | 'making' | 'approved' | 'failed' | 'plans' | 'photos'
const data = ref<ContentOverview | null>(null)
const tab = ref<Tab>('review')
const loading = ref(true)
const errorMsg = ref('')
const flash = ref('')
const busy = ref('')
const dialog = ref<{ plan: ContentPlan | null } | null>(null)

const rows = ref<ContentItem[]>([])
const total = ref(0)
const size = ref(24)
const maxId = ref(0)
const page = ref(1)
const kind = ref('')
const plan = ref(0)
const picked = ref<number[]>([])
const uploading = ref('')

const tabs = computed(() => {
  const c = data.value?.counts || {}
  return [
    { v: 'review' as Tab, label: 'Chờ duyệt', n: c.review || 0 },
    { v: 'making' as Tab, label: 'Đang tạo', n: c.making || 0 },
    { v: 'approved' as Tab, label: 'Đã duyệt', n: c.approved || 0 },
    ...(c.failed ? [{ v: 'failed' as Tab, label: 'Lỗi', n: c.failed }] : []),
    { v: 'plans' as Tab, label: 'Kế hoạch', n: data.value?.plans.length || 0 },
    { v: 'photos' as Tab, label: 'Kho ảnh', n: data.value?.photos.length || 0 }
  ]
})
const isList = computed(() => tab.value !== 'plans' && tab.value !== 'photos')
const working = computed(() => !!data.value && ((data.value.counts.making || 0) > 0 || data.value.plans.some((p) => p.running || p.run_now)))
const pages = computed(() => Math.max(1, Math.ceil(total.value / size.value)))
const apiErr = (e: any, fb: string) => e?.response?.data?.error || fb

let flashTimer: ReturnType<typeof setTimeout> | undefined
function say(msg: string) {
  flash.value = msg
  errorMsg.value = ''
  clearTimeout(flashTimer)
  flashTimer = setTimeout(() => (flash.value = ''), 8000)
}

let alive = true
let timer: ReturnType<typeof setTimeout> | undefined
let turn = 0
async function loadItems() {
  if (!isList.value) return
  const me = ++turn
  const r = await contentApi.items({ status: tab.value as ItemStatus, kind: kind.value, plan: plan.value, page: page.value })
  if (me !== turn || !alive) return
  // Danh sách ngắn lại sau khi duyệt: lùi về trang còn bài
  if (!r.items.length && page.value > 1) {
    page.value--
    return
  }
  rows.value = r.items
  total.value = r.total
  size.value = r.page_size
  maxId.value = r.max_id
  picked.value = picked.value.filter((id) => r.items.some((i) => i.id === id))
}
// Đang gõ dở ở một thẻ thì không thay danh sách dưới tay người dùng
const typing = () => tab.value === 'review' && /^(INPUT|TEXTAREA)$/.test(document.activeElement?.tagName || '')
async function load(quiet = false) {
  clearTimeout(timer)
  try {
    data.value = await contentApi.overview()
    if (!quiet || !typing()) await loadItems()
  } catch (e) {
    if (!data.value) errorMsg.value = apiErr(e, 'Không tải được dữ liệu.')
  } finally {
    loading.value = false
  }
  const again = () => (timer = setTimeout(() => (document.hidden ? again() : void load(true)), working.value ? 5000 : 60000))
  if (alive) again()
}
onMounted(() => load())
onBeforeUnmount(() => {
  alive = false
  clearTimeout(timer)
  clearTimeout(flashTimer)
})
watch([tab, kind, plan], () => {
  rows.value = []
  total.value = 0
  picked.value = []
  if (page.value !== 1) page.value = 1
  else void loadItems()
})
watch(page, () => void loadItems())

async function act(key: string, fn: () => Promise<{ message: string }>, fb: string) {
  if (busy.value) return false
  busy.value = key
  try {
    say((await fn()).message)
    return true
  } catch (e) {
    errorMsg.value = apiErr(e, fb)
    return false
  } finally {
    busy.value = ''
    await load()
  }
}

const every = (): Pick => ({ all: true, max_id: maxId.value, kind: kind.value, plan: plan.value })
const approve = (pick: Pick) => act('items', () => contentApi.approve(pick), 'Không duyệt được bài.')
const reject = (pick: Pick) => act('items', () => contentApi.reject(pick), 'Không bỏ được bài.')
function approveAll() {
  if (window.confirm(`Duyệt cả ${total.value} bài? Hệ thống sẽ tự đăng các bài này đúng giờ.`)) void approve(every())
}
const toggle = (id: number) => (picked.value = picked.value.includes(id) ? picked.value.filter((x) => x !== id) : [...picked.value, id])

async function saved(msg: string, ran: boolean) {
  dialog.value = null
  say(msg)
  if (ran) tab.value = 'review'
  await load()
}
async function removePlan(p: ContentPlan) {
  if (window.confirm('Xoá kế hoạch này và các bài chưa duyệt? Bài đã duyệt vẫn đăng theo lịch.')) await act(`plan-${p.id}`, () => contentApi.deletePlan(p.id), 'Không xoá được kế hoạch.')
}

async function upload(e: Event) {
  const input = e.target as HTMLInputElement
  const files = Array.from(input.files || [])
  input.value = ''
  errorMsg.value = ''
  for (const [i, f] of files.entries()) {
    uploading.value = `${i + 1}/${files.length}`
    try {
      data.value?.photos.unshift(await contentApi.uploadPhoto(f))
    } catch (err: any) {
      errorMsg.value = err?.message === 'not-image' ? 'Trình duyệt không đọc được ảnh này (chỉ nhận JPG, PNG, WEBP).' : apiErr(err, 'Tải lên thất bại, hãy thử lại.')
    }
  }
  uploading.value = ''
}
async function removePhoto(p: ContentPhoto) {
  if (window.confirm('Xoá ảnh này khỏi kho? Các bài đã làm xong không bị ảnh hưởng.')) await act(`photo-${p.id}`, () => contentApi.deletePhoto(p.id), 'Không xoá được ảnh.')
}

const when = (iso: string | null) => (iso ? new Date(iso).toLocaleString(uiLocaleTag(), { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' }) : '')
const btn = 'inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-bold text-slate-700 hover:bg-slate-50 disabled:opacity-50'
const primary = 'inline-flex items-center justify-center gap-2 rounded-xl bg-emerald-600 px-4 py-2 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-50'
</script>

<template>
  <div class="min-h-screen bg-slate-50 text-slate-900">
    <div class="mx-auto max-w-6xl space-y-5 px-4 py-8">
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div class="max-w-2xl">
          <h1 class="flex items-center gap-2 text-xl font-extrabold"><CopyCheck class="h-6 w-6 text-emerald-600" /> Tạo bài tự động</h1>
          <p class="mt-1 text-sm text-slate-500">Mỗi ngày hệ thống tạo sẵn ảnh và video kèm chú thích, giờ đăng. Bạn chỉ cần duyệt, bài chưa duyệt không bao giờ được đăng.</p>
        </div>
        <button type="button" :class="primary" :disabled="!data" data-testid="new-plan" @click="dialog = { plan: null }"><Plus class="h-4 w-4" /> <span>Kế hoạch mới</span></button>
      </div>

      <p v-if="errorMsg" class="rounded-xl bg-rose-50 px-4 py-2 text-sm font-semibold text-rose-700" data-testid="content-error">{{ errorMsg }}</p>
      <p v-if="flash" class="rounded-xl bg-emerald-50 px-4 py-2 text-sm font-semibold text-emerald-700" data-testid="content-flash">{{ flash }}</p>
      <p v-if="data && !data.storage_ready" class="flex items-start gap-2 rounded-xl border border-amber-200 bg-amber-50 px-4 py-3 text-xs leading-relaxed text-amber-900"><AlertTriangle class="mt-0.5 h-3.5 w-3.5 shrink-0" /> <span>Chưa có kho lưu trữ (Cloudflare R2 / S3): mỗi ngày tối đa 50 ảnh và 20 video, và video sẽ mất khi máy chủ khởi động lại.</span></p>

      <div v-if="loading" class="flex items-center justify-center gap-2 py-24 text-sm text-slate-500"><Loader2 class="h-5 w-5 animate-spin text-emerald-600" /> Đang tải...</div>

      <template v-else-if="data">
        <div class="flex flex-wrap gap-2">
          <button v-for="t in tabs" :key="t.v" type="button" class="inline-flex items-center gap-1.5 rounded-xl px-4 py-2 text-sm font-bold" :class="tab === t.v ? 'bg-slate-900 text-white' : 'border border-slate-200 bg-white text-slate-600 hover:bg-slate-50'" :aria-pressed="tab === t.v" :data-testid="`tab-${t.v}`" @click="tab = t.v"><span>{{ t.label }}</span> <span v-if="t.n" class="text-xs opacity-70">{{ t.n }}</span></button>
        </div>

        <!-- Danh sách bài -->
        <template v-if="isList">
          <div class="flex flex-wrap items-center gap-2">
            <select v-model="kind" class="rounded-lg border border-slate-200 bg-white px-2 py-1.5 text-xs font-bold" aria-label="Loại bài"><option value="">Mọi loại</option><option value="ai">Ảnh AI</option><option value="image">Ảnh thường</option><option value="video">Video</option></select>
            <select v-if="data.plans.length > 1" v-model.number="plan" class="max-w-52 rounded-lg border border-slate-200 bg-white px-2 py-1.5 text-xs font-bold" aria-label="Kế hoạch"><option :value="0">Mọi kế hoạch</option><option v-for="p in data.plans" :key="p.id" :value="p.id" data-i18n="skip">{{ p.name }}</option></select>
            <template v-if="tab === 'review' && rows.length">
              <span class="flex-1" />
              <template v-if="picked.length">
                <button type="button" :class="btn" class="text-rose-600" :disabled="!!busy" @click="reject({ ids: picked })"><X class="h-3.5 w-3.5" /> <span>Bỏ {{ picked.length }} bài</span></button>
                <button type="button" :class="primary" :disabled="!!busy" data-testid="approve-picked" @click="approve({ ids: picked })"><Check class="h-4 w-4" /> <span>Duyệt {{ picked.length }} bài</span></button>
              </template>
              <button v-else type="button" :class="primary" :disabled="!!busy" data-testid="approve-all" @click="approveAll"><Loader2 v-if="busy === 'items'" class="h-4 w-4 animate-spin" /><Check v-else class="h-4 w-4" /> <span>Duyệt tất cả {{ total }} bài</span></button>
            </template>
          </div>
          <div v-if="!rows.length" class="space-y-3 rounded-2xl border border-dashed border-slate-300 bg-white py-14 text-center text-sm text-slate-500">
            <p v-if="working" class="flex items-center justify-center gap-2"><Loader2 class="h-4 w-4 animate-spin text-emerald-600" /> <span>Hệ thống đang tạo bài, xong sẽ hiện ở mục Chờ duyệt.</span></p>
            <p v-else-if="!data.plans.length">Chưa có kế hoạch nào. Tải ảnh sản phẩm vào Kho ảnh, rồi tạo kế hoạch đầu tiên.</p>
            <p v-else>Không có bài nào ở mục này.</p>
          </div>
          <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-3" data-testid="items">
            <ReviewCard v-for="i in rows" :key="i.id" :item="i" :pages="data.pages" :busy="!!busy" :checked="picked.includes(i.id)" @toggle="toggle(i.id)" @approve="approve({ ids: [i.id] })" @reject="reject({ ids: [i.id] })" @redo="act('items', () => contentApi.redo(i.id), 'Không làm lại được bài.')" @undo="act('items', () => contentApi.undo(i.id), 'Không huỷ duyệt được.')" @save="(b) => act('items', () => contentApi.update(i.id, b), 'Không lưu được.')" />
          </div>
          <div v-if="pages > 1" class="flex items-center justify-center gap-2">
            <button type="button" :class="btn" :disabled="page <= 1" @click="page--">Trang trước</button>
            <span class="text-xs text-slate-500">{{ page }}/{{ pages }}</span>
            <button type="button" :class="btn" :disabled="page >= pages" @click="page++">Trang sau</button>
          </div>
        </template>

        <!-- Kế hoạch -->
        <section v-else-if="tab === 'plans'" class="space-y-3">
          <p v-if="!data.plans.length" class="rounded-2xl border border-dashed border-slate-300 bg-white py-14 text-center text-sm text-slate-500">Chưa có kế hoạch nào. Tải ảnh sản phẩm vào Kho ảnh, rồi tạo kế hoạch đầu tiên.</p>
          <article v-for="p in data.plans" :key="p.id" class="space-y-3 rounded-2xl border border-slate-200 bg-white p-4" :data-testid="`plan-${p.id}`">
            <div class="flex flex-wrap items-center gap-2">
              <p class="min-w-0 flex-1 truncate font-extrabold" data-i18n="skip">{{ p.name }}</p>
              <label class="flex cursor-pointer items-center gap-2 text-xs font-bold text-slate-600"><input type="checkbox" class="h-4 w-4 accent-emerald-600" :checked="p.active" :disabled="!!busy" @change="act(`plan-${p.id}`, () => contentApi.setActive(p.id, !p.active), 'Không đổi được trạng thái.')" /><span>Tự chạy mỗi ngày</span></label>
            </div>
            <div class="flex flex-wrap gap-x-4 gap-y-1 text-xs text-slate-600">
              <span v-if="p.ai_images">{{ p.ai_images }} ảnh AI</span><span v-if="p.images">{{ p.images }} ảnh thường</span><span v-if="p.videos">{{ p.videos }} video</span>
              <span>{{ p.page_ids.length }} Fanpage</span><span>Đăng từ {{ p.from_hour }}:00 đến {{ p.to_hour }}:00</span>
              <span v-if="p.active && p.next_run_at" class="inline-flex items-center gap-1 font-bold text-emerald-700"><CalendarClock class="h-3.5 w-3.5" /> <span>Lần tạo kế tiếp {{ when(p.next_run_at) }}</span></span>
            </div>
            <p v-if="p.last_error" class="text-xs font-semibold text-amber-700">{{ p.last_error }}</p>
            <div class="flex flex-wrap gap-2">
              <button type="button" :class="btn" :disabled="!!busy || p.running || p.run_now || p.making > 0" data-testid="plan-run-now" @click="act(`plan-${p.id}`, () => contentApi.run(p.id), 'Không tạo được bài.')"><Loader2 v-if="p.running || p.run_now || p.making" class="h-3.5 w-3.5 animate-spin" /><Play v-else class="h-3.5 w-3.5" /> <span>{{ p.running || p.run_now || p.making ? 'Đang tạo bài' : 'Tạo thêm bài ngay' }}</span></button>
              <button type="button" :class="btn" @click="dialog = { plan: p }"><Pencil class="h-3.5 w-3.5" /> <span>Sửa</span></button>
              <button type="button" :class="btn" class="text-rose-600" :disabled="!!busy" @click="removePlan(p)"><Trash2 class="h-3.5 w-3.5" /> <span>Xoá</span></button>
            </div>
          </article>
        </section>

        <!-- Kho ảnh -->
        <section v-else class="space-y-4 rounded-2xl border border-slate-200 bg-white p-4 sm:p-5">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <p class="text-sm text-slate-500">Ảnh sản phẩm dùng để làm ảnh thường và làm mẫu cho AI. Càng nhiều ảnh, bài càng ít lặp lại.</p>
            <label class="cursor-pointer" :class="[primary, uploading ? 'pointer-events-none opacity-60' : '']"><Loader2 v-if="uploading" class="h-4 w-4 animate-spin" /><Upload v-else class="h-4 w-4" /> <span>Tải ảnh lên</span> <span v-if="uploading">{{ uploading }}</span><input type="file" accept="image/jpeg,image/png,image/webp" multiple class="hidden" data-testid="upload-photo" @change="upload" /></label>
          </div>
          <ul class="grid grid-cols-3 gap-3 sm:grid-cols-6" data-testid="photos">
            <li v-for="p in data.photos" :key="p.id" class="relative aspect-square overflow-hidden rounded-xl bg-slate-100">
              <img :src="p.url" alt="" loading="lazy" class="h-full w-full object-cover" />
              <button type="button" class="absolute right-1.5 top-1.5 rounded-lg bg-white/90 p-1 text-rose-600 hover:bg-white" title="Xoá ảnh" @click="removePhoto(p)"><Trash2 class="h-3.5 w-3.5" /></button>
            </li>
          </ul>
        </section>
      </template>
    </div>
    <PlanDialog v-if="dialog && data" :data="data" :plan="dialog.plan" @close="dialog = null" @saved="saved" />
  </div>
</template>
