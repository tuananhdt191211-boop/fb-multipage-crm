<script setup lang="ts">
// Nhập đánh giá từ nơi khác — luôn 2 bước: (1) máy chủ lấy / đọc đánh giá, CHƯA lưu gì; (2) bạn xem, bỏ bớt, sửa rồi mới lưu.
//  - AliExpress: dán link sản phẩm, máy chủ lấy từ API đánh giá công khai (số sao, nội dung, ảnh khách, phân loại).
//  - 1688 / Taobao / Shopee / trang bất kỳ: các trang này chặn máy chủ (xác thực trượt, bắt đăng nhập) nên bạn mở trang đánh giá
//    bằng trình duyệt của mình, Ctrl+A → Ctrl+C rồi dán vào đây; AI tách thành từng đánh giá (và dịch sang tiếng Việt nếu bạn chọn).
//  - File CSV: Judge.me, Shopify, Excel... tự nhận cột (tên, số sao, nội dung, ngày, ảnh...).
import { computed, ref } from 'vue'
import { AlertTriangle, CheckCircle2, ClipboardPaste, FileSpreadsheet, Link2, Loader2, Pencil, Sparkles, Star, X } from 'lucide-vue-next'
import { fetchMediaConfig, importImagesToLibrary } from '../../lib/productMedia'
import { reviewApi, type ImportPreview, type ReviewDraft } from '../../lib/reviews'
import { safeImg } from '../../lib/safeUrl'

const props = defineProps<{ siteId: number | string; products: { id: number; name: string }[]; defaultProductId?: number }>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'done', created: number): void }>()

type Tab = 'aliexpress' | 'paste' | 'csv'
const tab = ref<Tab>('aliexpress')
const productId = ref(props.defaultProductId || 0)

// AliExpress
const aeUrl = ref('')
const aeCount = ref(30)
const aeMin = ref(1)
const aeOnlyPhotos = ref(false)
// Dán nội dung
const pasteSource = ref('1688')
const pasteText = ref('')
const pasteNote = ref('')
// CSV
const csvText = ref('')
const csvName = ref('')
const csvSource = ref('other')

const translate = ref(true)
const rehost = ref(false)
const s3 = ref(false)
fetchMediaConfig()
  .then((c) => {
    s3.value = c.storage === 's3'
    rehost.value = s3.value // ảnh vào PostgreSQL bị giới hạn 600 ảnh / website — chỉ bật sẵn khi có kho R2 / S3
  })
  .catch(() => {})

const loading = ref(false)
const saving = ref(false)
const savingMsg = ref('')
const error = ref('')
const preview = ref<ImportPreview | null>(null)
const drafts = ref<ReviewDraft[]>([])
const selected = ref<Set<number>>(new Set())
const editing = ref(-1)
const result = ref<{ created: number; skipped: number; errors: string[] } | null>(null)

// ----------------------------------------------------------------- Dán nội dung trang
const MAX_PASTE = 45000 // máy chủ đọc tối đa ~5 đoạn × 9.000 ký tự
function htmlToReviewText(html: string): string {
  const doc = new DOMParser().parseFromString(html, 'text/html')
  doc.querySelectorAll('script,style,noscript,svg,iframe').forEach((n) => n.remove())
  const BLOCK = /^(P|DIV|LI|UL|OL|TR|TABLE|SECTION|ARTICLE|H[1-6]|BR|HR|DL|DT|DD|HEADER|FOOTER)$/
  const out: string[] = []
  const walk = (n: Node) => {
    if (n.nodeType === Node.TEXT_NODE) {
      out.push((n.textContent || '').replace(/\s+/g, ' '))
      return
    }
    if (n.nodeType !== Node.ELEMENT_NODE) return
    const el = n as HTMLElement
    if (el.tagName === 'IMG') {
      let src = el.getAttribute('src') || el.getAttribute('data-src') || ''
      if (src.startsWith('//')) src = 'https:' + src
      const w = Number(el.getAttribute('width')) || 0
      // Ảnh khách gửi nằm ngay cạnh chữ của đúng đánh giá đó; bỏ avatar / logo / biểu tượng nhỏ
      if (/^https?:\/\//i.test(src) && !/avatar|logo|icon|sprite|emoji|head/i.test(src) && !(w && w < 60)) out.push(' [ảnh: ' + src + '] ')
      return
    }
    const block = BLOCK.test(el.tagName)
    if (block) out.push('\n')
    el.childNodes.forEach(walk)
    if (block) out.push('\n')
  }
  walk(doc.body)
  return out
    .join('')
    .replace(/[ \t]+\n/g, '\n')
    .replace(/\n{3,}/g, '\n\n')
    .trim()
}
function onPaste(e: ClipboardEvent) {
  const cd = e.clipboardData
  if (!cd) return
  const html = cd.getData('text/html')
  const plain = cd.getData('text/plain')
  const text = html ? htmlToReviewText(html) : plain.trim()
  if (!text) return
  e.preventDefault()
  let joined = pasteText.value ? pasteText.value + '\n\n' + text : text
  pasteNote.value = ''
  if (joined.length > MAX_PASTE) {
    joined = joined.slice(0, MAX_PASTE)
    pasteNote.value = `Nội dung dài quá nên chỉ giữ ${MAX_PASTE.toLocaleString()} ký tự đầu. Nhiều đánh giá thì dán và nhập từng phần.`
  }
  pasteText.value = joined
}

// ----------------------------------------------------------------- File CSV
async function onPickCsv(e: Event) {
  const input = e.target as HTMLInputElement
  const f = input.files?.[0]
  input.value = ''
  if (!f) return
  if (f.size > 600 * 1024) {
    error.value = 'File quá lớn (tối đa ~600KB). Hãy tách thành nhiều file.'
    return
  }
  error.value = ''
  csvText.value = await f.text()
  csvName.value = f.name
}

// ----------------------------------------------------------------- Bước 1: lấy đánh giá
const canRun = computed(() => (tab.value === 'aliexpress' ? !!aeUrl.value.trim() : tab.value === 'paste' ? pasteText.value.trim().length >= 40 : !!csvText.value))
async function run() {
  error.value = ''
  preview.value = null
  loading.value = true
  try {
    const base = { product_id: productId.value, translate: translate.value }
    const body =
      tab.value === 'aliexpress'
        ? { ...base, mode: 'aliexpress' as const, url: aeUrl.value.trim(), count: aeCount.value, min_rating: aeMin.value, only_photos: aeOnlyPhotos.value }
        : tab.value === 'paste'
          ? { ...base, mode: 'paste' as const, source: pasteSource.value, text: pasteText.value }
          : { ...base, mode: 'csv' as const, source: csvSource.value, csv: csvText.value }
    const p = await reviewApi.preview(props.siteId, body)
    preview.value = p
    drafts.value = p.reviews.map((d) => ({ ...d }))
    selected.value = new Set(drafts.value.map((d, i) => (d.duplicate ? -1 : i)).filter((i) => i >= 0))
    editing.value = -1
  } catch (e: any) {
    error.value = e?.response?.data?.error || e?.message || 'Không lấy được đánh giá.'
  } finally {
    loading.value = false
  }
}

const inReview = computed(() => !!preview.value && drafts.value.length > 0)
const allOn = computed(() => drafts.value.length > 0 && selected.value.size === drafts.value.length)
function toggle(i: number) {
  const s = new Set(selected.value)
  if (s.has(i)) s.delete(i)
  else s.add(i)
  selected.value = s
}
function selectAll(on: boolean) {
  selected.value = new Set(on ? drafts.value.map((_, i) => i) : [])
}
function selectMinStars(min: number) {
  selected.value = new Set(drafts.value.map((d, i) => (d.rating >= min && !d.duplicate ? i : -1)).filter((i) => i >= 0))
}
const stats = computed(() => {
  const sel = [...selected.value].map((i) => drafts.value[i]).filter(Boolean) as ReviewDraft[]
  const avg = sel.length ? sel.reduce((a, d) => a + d.rating, 0) / sel.length : 0
  return { n: sel.length, avg: Math.round(avg * 10) / 10, photos: sel.filter((d) => (d.media || []).length).length }
})

// ----------------------------------------------------------------- Bước 2: lưu
async function save() {
  const picked = [...selected.value].sort((a, b) => a - b).map((i) => ({ ...drafts.value[i]! }))
  if (!picked.length) {
    error.value = 'Hãy chọn ít nhất một đánh giá để lưu.'
    return
  }
  saving.value = true
  error.value = ''
  try {
    if (rehost.value) {
      const urls = [...new Set(picked.flatMap((d) => (d.media || []).filter((m) => m.type === 'image' && /^https?:\/\//i.test(m.url)).map((m) => m.url)))]
      if (urls.length) {
        savingMsg.value = `Đang tải ${urls.length} ảnh khách về thư viện...`
        const { map } = await importImagesToLibrary(props.siteId, urls)
        for (const d of picked) d.media = (d.media || []).map((m) => (m.type === 'image' && map[m.url] ? { ...m, url: map[m.url]! } : m)) // ảnh lỗi: giữ link gốc
      }
    }
    savingMsg.value = 'Đang lưu đánh giá...'
    result.value = await reviewApi.bulkCreate(props.siteId, productId.value, picked)
  } catch (e: any) {
    error.value = e?.response?.data?.error || e?.message || 'Không lưu được đánh giá.'
  } finally {
    saving.value = false
    savingMsg.value = ''
  }
}
function backToInput() {
  preview.value = null
  drafts.value = []
  error.value = ''
}
const imgs = (d: ReviewDraft) => (d.media || []).filter((m) => m.type === 'image')
</script>

<template>
  <div class="fixed inset-0 z-[60] flex items-start justify-center overflow-auto bg-black/50 p-4" @click.self="emit('close')">
    <div class="my-6 w-full max-w-3xl rounded-2xl bg-white shadow-2xl" data-testid="review-import-dialog">
      <div class="flex items-center justify-between border-b border-slate-100 px-6 py-4">
        <div>
          <h2 class="text-base font-extrabold">Nhập đánh giá từ AliExpress / 1688 / file CSV</h2>
          <p class="text-xs text-slate-500">Bạn xem và chọn đánh giá trước khi lưu. Đánh giá nhập về luôn ghi rõ nguồn.</p>
        </div>
        <button type="button" class="rounded-lg p-1.5 hover:bg-slate-100" @click="emit('close')"><X class="h-4 w-4" /></button>
      </div>

      <!-- Đã lưu xong -->
      <div v-if="result" class="space-y-4 p-6 text-center" data-testid="ri-result">
        <CheckCircle2 class="mx-auto h-10 w-10 text-emerald-600" />
        <p class="text-base font-extrabold text-slate-900">Đã thêm {{ result.created }} đánh giá</p>
        <p v-if="result.skipped" class="text-sm text-slate-500">{{ result.skipped }} đánh giá bị bỏ qua vì đã có trong cửa hàng.</p>
        <ul v-if="result.errors.length" class="mx-auto max-w-md space-y-1 rounded-xl bg-amber-50 p-3 text-left text-xs text-amber-900">
          <li v-for="(er, i) in result.errors" :key="i">{{ er }}</li>
        </ul>
        <button type="button" class="rounded-xl bg-emerald-600 px-6 py-2 text-sm font-bold text-white hover:bg-emerald-700" data-testid="ri-done" @click="emit('done', result.created)">Xong</button>
      </div>

      <!-- Bước 1: lấy đánh giá -->
      <div v-else-if="!inReview" class="space-y-4 p-6">
        <label class="block space-y-1">
          <span class="block text-xs font-bold text-slate-600">Thêm đánh giá vào</span>
          <select v-model.number="productId" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm" data-testid="ri-product">
            <option :value="0">Cả cửa hàng (đánh giá chung)</option>
            <option v-for="p in products" :key="p.id" :value="p.id">{{ p.name }}</option>
          </select>
        </label>

        <div class="inline-flex flex-wrap rounded-xl bg-slate-100 p-1 text-xs font-bold">
          <button type="button" class="inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5" :class="tab === 'aliexpress' ? 'bg-white text-emerald-700 shadow-sm' : 'text-slate-500'" data-testid="ri-tab-ae" @click="tab = 'aliexpress'"><Link2 class="h-3.5 w-3.5" /> Link AliExpress</button>
          <button type="button" class="inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5" :class="tab === 'paste' ? 'bg-white text-emerald-700 shadow-sm' : 'text-slate-500'" data-testid="ri-tab-paste" @click="tab = 'paste'"><ClipboardPaste class="h-3.5 w-3.5" /> Dán từ 1688 / Taobao / khác</button>
          <button type="button" class="inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5" :class="tab === 'csv' ? 'bg-white text-emerald-700 shadow-sm' : 'text-slate-500'" data-testid="ri-tab-csv" @click="tab = 'csv'"><FileSpreadsheet class="h-3.5 w-3.5" /> File CSV</button>
        </div>

        <div v-if="tab === 'aliexpress'" class="space-y-3">
          <input v-model="aeUrl" class="w-full rounded-xl border border-slate-200 px-3 py-2.5 text-sm" placeholder="https://www.aliexpress.com/item/1005001234567890.html" data-testid="ri-ae-url" @keydown.enter="canRun && run()" />
          <div class="grid gap-3 sm:grid-cols-3">
            <label class="space-y-1">
              <span class="block text-xs font-bold text-slate-600">Số đánh giá cần lấy</span>
              <select v-model.number="aeCount" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm"><option :value="20">20</option><option :value="30">30</option><option :value="50">50</option><option :value="100">100</option><option :value="200">200</option></select>
            </label>
            <label class="space-y-1">
              <span class="block text-xs font-bold text-slate-600">Số sao</span>
              <select v-model.number="aeMin" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm"><option :value="1">Tất cả</option><option :value="3">Từ 3 sao trở lên</option><option :value="4">Từ 4 sao trở lên</option><option :value="5">Chỉ 5 sao</option></select>
            </label>
            <label class="flex items-end gap-2 pb-2 text-xs font-bold text-slate-600"><input v-model="aeOnlyPhotos" type="checkbox" /> Chỉ đánh giá có ảnh</label>
          </div>
          <p class="rounded-lg bg-slate-50 px-3 py-2 text-[11px] leading-relaxed text-slate-500">
            Máy chủ lấy từ trang đánh giá công khai của AliExpress: số sao, nội dung, ngày, phân loại và ảnh khách gửi. Nếu AliExpress chặn máy chủ (đôi khi xảy ra), hãy dùng tab “Dán từ 1688 / Taobao / khác”.
          </p>
        </div>

        <div v-else-if="tab === 'paste'" class="space-y-3">
          <ol class="list-decimal space-y-1 pl-5 text-xs leading-relaxed text-slate-600">
            <li>Mở trang sản phẩm trên <strong>1688 / Taobao / Shopee...</strong> bằng trình duyệt của bạn, bấm xem <strong>tất cả đánh giá</strong> và cuộn để đánh giá hiện ra.</li>
            <li>Nhấn <kbd class="rounded border bg-slate-50 px-1">Ctrl</kbd>+<kbd class="rounded border bg-slate-50 px-1">A</kbd> rồi <kbd class="rounded border bg-slate-50 px-1">Ctrl</kbd>+<kbd class="rounded border bg-slate-50 px-1">C</kbd>.</li>
            <li>Bấm vào khung dưới đây, nhấn <kbd class="rounded border bg-slate-50 px-1">Ctrl</kbd>+<kbd class="rounded border bg-slate-50 px-1">V</kbd>. AI sẽ tách từng đánh giá (không bịa thêm).</li>
          </ol>
          <label class="block space-y-1">
            <span class="block text-xs font-bold text-slate-600">Nguồn</span>
            <select v-model="pasteSource" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm sm:w-64"><option value="1688">1688</option><option value="taobao">Taobao</option><option value="shopee">Shopee</option><option value="aliexpress">AliExpress</option><option value="other">Nguồn khác</option></select>
          </label>
          <textarea v-model="pasteText" rows="7" class="w-full rounded-xl border-2 border-dashed border-slate-300 px-3 py-2 text-xs focus:border-emerald-500 focus:outline-none" placeholder="Dán nội dung phần đánh giá vào đây (Ctrl+V)" data-testid="ri-paste" @paste="onPaste" />
          <p class="text-[11px] text-slate-400">{{ pasteText.length.toLocaleString() }} / {{ MAX_PASTE.toLocaleString() }} ký tự<template v-if="pasteText"> · <button type="button" class="font-bold text-slate-500 hover:underline" @click="pasteText = ''; pasteNote = ''">Xoá</button></template></p>
          <p v-if="pasteNote" class="text-xs font-semibold text-amber-700">{{ pasteNote }}</p>
        </div>

        <div v-else class="space-y-3">
          <p class="text-xs leading-relaxed text-slate-600">Chọn file CSV xuất từ Judge.me, Shopify, Loox, Excel... Dòng đầu là tiêu đề cột; hệ thống tự nhận cột <em>tên, số sao, nội dung, ngày, phân loại, ảnh</em> (tiếng Anh hoặc tiếng Việt).</p>
          <div class="flex flex-wrap items-center gap-3">
            <label class="inline-flex cursor-pointer items-center gap-2 rounded-xl border border-slate-200 px-4 py-2 text-sm font-bold text-slate-700 hover:border-emerald-400 hover:text-emerald-700">
              <FileSpreadsheet class="h-4 w-4" /> Chọn file CSV
              <input type="file" accept=".csv,.tsv,.txt,text/csv" class="hidden" data-testid="ri-csv-file" @change="onPickCsv" />
            </label>
            <span v-if="csvName" class="text-xs font-semibold text-emerald-700">{{ csvName }} ({{ csvText.length.toLocaleString() }} ký tự)</span>
          </div>
          <label class="block space-y-1">
            <span class="block text-xs font-bold text-slate-600">Nguồn đánh giá</span>
            <select v-model="csvSource" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm sm:w-64"><option value="other">Nguồn khác</option><option value="aliexpress">AliExpress</option><option value="1688">1688</option><option value="taobao">Taobao</option><option value="shopee">Shopee</option></select>
          </label>
        </div>

        <div class="flex flex-wrap items-center gap-x-5 gap-y-2 rounded-xl border border-slate-200 px-3 py-2.5 text-xs font-semibold text-slate-600">
          <label class="inline-flex items-center gap-2"><input v-model="translate" type="checkbox" data-testid="ri-translate" /> <Sparkles class="h-3.5 w-3.5 text-emerald-600" /> Dịch sang tiếng Việt bằng AI</label>
          <label class="inline-flex items-center gap-2"><input v-model="rehost" type="checkbox" /> Tải ảnh khách về thư viện của tôi</label>
          <span v-if="!s3 && rehost" class="text-[11px] font-normal text-amber-700">Chưa có kho R2/S3: ảnh lưu trong database (tối đa 600 ảnh / website).</span>
        </div>

        <div v-if="preview && !drafts.length" class="space-y-1.5 rounded-xl border px-3.5 py-3 text-xs" :class="preview.blocked ? 'border-amber-200 bg-amber-50 text-amber-900' : 'border-slate-200 bg-slate-50 text-slate-700'" data-testid="ri-empty">
          <p class="flex items-center gap-1.5 font-bold"><AlertTriangle class="h-4 w-4" /> {{ preview.blocked ? 'Chưa lấy được đánh giá' : 'Không có đánh giá nào' }}</p>
          <p v-for="w in preview.warnings" :key="w" class="leading-relaxed">{{ w }}</p>
        </div>
        <p v-if="error" class="rounded-lg bg-rose-50 px-3 py-2 text-sm font-semibold text-rose-600" data-testid="ri-error">{{ error }}</p>

        <div class="flex justify-end gap-2 pt-1">
          <button type="button" class="rounded-xl border border-slate-200 px-4 py-2 text-sm font-bold text-slate-600 hover:bg-slate-50" @click="emit('close')">Huỷ</button>
          <button type="button" class="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-5 py-2 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-60" :disabled="loading || !canRun" data-testid="ri-run" @click="run">
            <Loader2 v-if="loading" class="h-4 w-4 animate-spin" /> {{ loading ? 'Đang lấy đánh giá...' : 'Xem trước đánh giá' }}
          </button>
        </div>
      </div>

      <!-- Bước 2: chọn rồi lưu -->
      <div v-else class="space-y-3 p-6">
        <div v-if="preview?.warnings?.length" class="space-y-1 rounded-xl border border-amber-200 bg-amber-50 px-3.5 py-2.5 text-xs text-amber-900" data-testid="ri-warnings">
          <p v-for="w in preview.warnings" :key="w" class="leading-relaxed">{{ w }}</p>
        </div>
        <div class="flex flex-wrap items-center gap-2 text-xs">
          <span class="font-extrabold text-slate-900">Đã chọn {{ stats.n }}/{{ drafts.length }}</span>
          <span v-if="stats.n" class="text-slate-500">· trung bình {{ stats.avg }}★ · {{ stats.photos }} có ảnh</span>
          <span v-if="preview?.total_available" class="text-slate-400">· sản phẩm có {{ preview.total_available }} đánh giá{{ preview.source_avg ? `, ${preview.source_avg}★ trên sàn` : '' }}</span>
          <span class="ml-auto inline-flex gap-1">
            <button type="button" class="rounded-lg border border-slate-200 px-2.5 py-1 font-bold text-slate-600 hover:bg-slate-50" @click="selectAll(!allOn)">{{ allOn ? 'Bỏ chọn hết' : 'Chọn hết' }}</button>
            <button type="button" class="rounded-lg border border-slate-200 px-2.5 py-1 font-bold text-slate-600 hover:bg-slate-50" @click="selectMinStars(4)">Chỉ từ 4★</button>
          </span>
        </div>

        <ul class="max-h-[52vh] space-y-2 overflow-auto pr-1" data-testid="ri-list">
          <li v-for="(d, i) in drafts" :key="i" class="rounded-xl border p-3 text-sm" :class="selected.has(i) ? 'border-emerald-300 bg-emerald-50/30' : 'border-slate-200 bg-white opacity-70'">
            <div class="flex items-start gap-3">
              <input type="checkbox" class="mt-1" :checked="selected.has(i)" :data-testid="'ri-pick-' + i" @change="toggle(i)" />
              <div class="min-w-0 flex-1 space-y-1">
                <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
                  <span class="inline-flex text-amber-400"><Star v-for="n in 5" :key="n" class="h-3.5 w-3.5" :class="n <= d.rating ? 'fill-amber-400' : 'text-slate-300'" /></span>
                  <span class="font-bold text-slate-900">{{ d.author_name || 'Khách hàng' }}</span>
                  <span v-if="d.country" class="text-xs text-slate-400">· {{ d.country }}</span>
                  <span v-if="d.reviewed_at" class="text-xs text-slate-400">· {{ d.reviewed_at.slice(0, 10) }}</span>
                  <span v-if="d.duplicate" class="rounded-full bg-slate-200 px-2 py-0.5 text-[10px] font-bold text-slate-600">Đã có trong cửa hàng</span>
                  <span v-if="d.translated" class="rounded-full bg-sky-50 px-2 py-0.5 text-[10px] font-bold text-sky-700">Đã dịch</span>
                  <span v-if="d.rating_guess" class="rounded-full bg-amber-100 px-2 py-0.5 text-[10px] font-bold text-amber-800">Chưa rõ số sao — tạm 5★, hãy kiểm tra</span>
                  <button type="button" class="ml-auto inline-flex items-center gap-1 text-xs font-bold text-slate-500 hover:text-emerald-700" @click="editing = editing === i ? -1 : i"><Pencil class="h-3 w-3" /> Sửa</button>
                </div>
                <template v-if="editing === i">
                  <div class="grid gap-2 sm:grid-cols-3">
                    <input v-model="d.author_name" class="rounded-lg border border-slate-200 px-2 py-1 text-xs sm:col-span-2" placeholder="Tên" />
                    <select v-model.number="d.rating" class="rounded-lg border border-slate-200 px-2 py-1 text-xs"><option v-for="n in [5, 4, 3, 2, 1]" :key="n" :value="n">{{ n }} sao</option></select>
                  </div>
                  <textarea v-model="d.body" rows="3" class="w-full rounded-lg border border-slate-200 px-2 py-1 text-xs" />
                  <input v-model="d.variant" class="w-full rounded-lg border border-slate-200 px-2 py-1 text-xs" placeholder="Phân loại" />
                </template>
                <template v-else>
                  <p v-if="d.title" class="font-semibold text-slate-800">{{ d.title }}</p>
                  <p class="line-clamp-3 whitespace-pre-line break-words text-[13px] leading-relaxed text-slate-600">{{ d.body }}</p>
                  <p v-if="d.variant" class="text-xs text-slate-400">{{ d.variant }}</p>
                </template>
                <div v-if="imgs(d).length" class="flex flex-wrap gap-1.5 pt-1">
                  <img v-for="(m, mi) in imgs(d).slice(0, 6)" :key="mi" :src="safeImg(m.url)" alt="" loading="lazy" referrerpolicy="no-referrer" class="h-12 w-12 rounded-md object-cover ring-1 ring-slate-200" />
                </div>
              </div>
            </div>
          </li>
        </ul>

        <p v-if="error" class="rounded-lg bg-rose-50 px-3 py-2 text-sm font-semibold text-rose-600" data-testid="ri-error">{{ error }}</p>
        <div class="flex flex-wrap items-center justify-between gap-2 border-t border-slate-100 pt-3">
          <button type="button" class="rounded-xl border border-slate-200 px-4 py-2 text-sm font-bold text-slate-600 hover:bg-slate-50" :disabled="saving" @click="backToInput">← Quay lại</button>
          <div class="flex items-center gap-3">
            <span v-if="savingMsg" class="text-xs text-slate-500">{{ savingMsg }}</span>
            <button type="button" class="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-5 py-2 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-60" :disabled="saving || !stats.n" data-testid="ri-save" @click="save">
              <Loader2 v-if="saving" class="h-4 w-4 animate-spin" /> Lưu {{ stats.n }} đánh giá
            </button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
