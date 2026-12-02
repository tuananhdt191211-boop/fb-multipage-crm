<script setup lang="ts">
// Quản lý đánh giá sản phẩm của một website: thêm tay, nhập từ AliExpress / 1688 / CSV, lọc, ẩn / hiện, ghim, xoá hàng loạt.
// Đánh giá là dữ liệu "sống": sửa xong khách thấy ngay (không cần Xuất bản). Hiện ra web qua section "Đánh giá sản phẩm".
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowLeft, Download, Eye, EyeOff, Loader2, Pencil, Pin, PinOff, Play, Plus, Search, Star, Trash2 } from 'lucide-vue-next'
import { api } from '../lib/api'
import { reviewApi, sourceLabel, sourceOptions, type AdminReview, type AdminReviewList } from '../lib/reviews'
import { safeImg } from '../lib/safeUrl'
import ReviewEditDialog from '../components/store/ReviewEditDialog.vue'
import ReviewImportDialog from '../components/store/ReviewImportDialog.vue'
import type { AdminProductLite, Site } from '../types/store'

const route = useRoute()
const router = useRouter()
const siteId = computed(() => String(route.params.id || ''))

const site = ref<Site | null>(null)
const products = ref<{ id: number; name: string }[]>([])
const data = ref<AdminReviewList | null>(null)
const loading = ref(true)
const errorMsg = ref('')
const okMsg = ref('')

const productFilter = ref<string>('') // '' = tất cả, '0' = đánh giá chung, 'N' = sản phẩm N
const status = ref('')
const rating = ref('')
const source = ref('')
const q = ref('')
const page = ref(1)
const LIMIT = 30

const selected = ref<Set<number>>(new Set())
const editing = ref<AdminReview | null>(null)
const showEdit = ref(false)
const showImport = ref(false)

async function loadMeta() {
  try {
    const [s, p] = await Promise.all([
      api.get<{ site: Site }>(`/storefront/sites/${siteId.value}`),
      api.get<{ products: AdminProductLite[] }>(`/storefront/sites/${siteId.value}/products`, { params: { lite: 1 } })
    ])
    site.value = s.data.site
    products.value = (p.data.products || []).map((x) => ({ id: x.id, name: x.name }))
  } catch (e: any) {
    errorMsg.value = e?.response?.data?.error || 'Không tải được dữ liệu website.'
  }
}

async function load() {
  loading.value = true
  errorMsg.value = ''
  try {
    data.value = await reviewApi.list(siteId.value, {
      product_id: productFilter.value === '' ? undefined : Number(productFilter.value),
      status: status.value || undefined,
      rating: rating.value || undefined,
      source: source.value || undefined,
      q: q.value.trim() || undefined,
      page: page.value,
      limit: LIMIT
    })
    selected.value = new Set()
  } catch (e: any) {
    errorMsg.value = e?.response?.data?.error || 'Không tải được đánh giá.'
  } finally {
    loading.value = false
  }
}

let timer: ReturnType<typeof setTimeout> | undefined
watch([productFilter, status, rating, source], () => {
  page.value = 1
  void load()
})
watch(q, () => {
  clearTimeout(timer)
  timer = setTimeout(() => {
    page.value = 1
    void load()
  }, 300)
})
onMounted(async () => {
  await loadMeta()
  await load()
})

const pages = computed(() => Math.max(1, Math.ceil((data.value?.total || 0) / LIMIT)))
const reviews = computed(() => data.value?.reviews || [])
const allOn = computed(() => reviews.value.length > 0 && selected.value.size === reviews.value.length)
function toggle(id: number) {
  const s = new Set(selected.value)
  if (s.has(id)) s.delete(id)
  else s.add(id)
  selected.value = s
}
function toggleAll() {
  selected.value = allOn.value ? new Set() : new Set(reviews.value.map((r) => r.id))
}
function flash(msg: string) {
  okMsg.value = msg
  setTimeout(() => (okMsg.value === msg ? (okMsg.value = '') : null), 3500)
}

async function bulk(action: 'show' | 'hide' | 'delete' | 'feature' | 'unfeature', ids = [...selected.value]) {
  if (!ids.length) return
  if (action === 'delete' && !window.confirm(`Xoá ${ids.length} đánh giá? Không thể hoàn tác.`)) return
  try {
    await reviewApi.bulk(siteId.value, ids, action)
    await load()
    flash(action === 'delete' ? `Đã xoá ${ids.length} đánh giá.` : 'Đã cập nhật.')
  } catch (e: any) {
    errorMsg.value = e?.response?.data?.error || 'Không cập nhật được.'
  }
}

function openCreate() {
  editing.value = null
  showEdit.value = true
}
function openEdit(r: AdminReview) {
  editing.value = r
  showEdit.value = true
}
async function onSaved() {
  showEdit.value = false
  await load()
  flash('Đã lưu đánh giá.')
}
async function onImported(n: number) {
  showImport.value = false
  await load()
  flash(`Đã thêm ${n} đánh giá.`)
}

const defaultProduct = computed(() => (productFilter.value && Number(productFilter.value) > 0 ? Number(productFilter.value) : 0))
const hiddenTotal = computed(() => (data.value?.products || []).reduce((a, p) => a + p.hidden, 0))
const fmt = (s: string) => (s ? s.slice(0, 10).split('-').reverse().join('/') : '')
const sourceClass = (s: string) => (s === 'manual' ? 'bg-emerald-50 text-emerald-700' : 'bg-sky-50 text-sky-700')
</script>

<template>
  <div class="min-h-screen bg-slate-50 text-slate-900">
    <div class="mx-auto max-w-5xl space-y-5 px-4 py-8">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="flex items-center gap-3">
          <button class="rounded-xl border border-slate-200 bg-white p-2 hover:bg-slate-100" @click="router.push('/sites')"><ArrowLeft class="h-4 w-4" /></button>
          <div>
            <h1 class="text-xl font-extrabold">Đánh giá sản phẩm</h1>
            <p class="text-xs text-slate-500">{{ site?.site_title }} · {{ data?.stats.count ?? 0 }} đánh giá đang hiện<template v-if="hiddenTotal"> · {{ hiddenTotal }} đang ẩn</template></p>
          </div>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <button class="inline-flex items-center gap-2 rounded-xl border border-emerald-200 bg-white px-4 py-2 text-sm font-bold text-emerald-700 hover:bg-emerald-50" data-testid="open-import" @click="showImport = true">
            <Download class="h-4 w-4" /> Nhập từ AliExpress / 1688 / CSV
          </button>
          <button class="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-4 py-2 text-sm font-bold text-white hover:bg-emerald-700" data-testid="open-create" @click="openCreate">
            <Plus class="h-4 w-4" /> Thêm đánh giá
          </button>
        </div>
      </div>

      <p v-if="errorMsg" class="rounded-xl bg-rose-50 px-4 py-2 text-sm font-semibold text-rose-600">{{ errorMsg }}</p>
      <p v-if="okMsg" class="rounded-xl bg-emerald-50 px-4 py-2 text-sm font-semibold text-emerald-700" data-testid="rv-flash">{{ okMsg }}</p>

      <p class="rounded-xl border border-slate-200 bg-white px-4 py-3 text-xs leading-relaxed text-slate-500">
        Đánh giá hiện trên web qua section <strong>“Đánh giá sản phẩm”</strong> (thêm trong trình chỉnh sửa; mẫu trang sản phẩm mặc định đã có sẵn). Sửa ở đây khách thấy ngay, không cần Xuất bản.
        Đánh giá lấy từ sàn khác được ghi rõ nguồn trên web để khách không hiểu nhầm là khách đã mua ở cửa hàng bạn.
      </p>

      <!-- Bộ lọc -->
      <div class="flex flex-wrap items-center gap-2">
        <div class="relative min-w-[200px] flex-1">
          <Search class="pointer-events-none absolute left-3 top-2.5 h-4 w-4 text-slate-400" />
          <input v-model="q" class="w-full rounded-xl border border-slate-200 bg-white py-2 pl-9 pr-3 text-sm" placeholder="Tìm theo tên, nội dung..." data-testid="rv-search" />
        </div>
        <select v-model="productFilter" class="rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-bold text-slate-600" data-testid="rv-product-filter">
          <option value="">Mọi sản phẩm</option>
          <option value="0">Đánh giá chung của cửa hàng</option>
          <option v-for="p in data?.products.filter((x) => x.product_id > 0) || []" :key="p.product_id" :value="String(p.product_id)">{{ p.name }} ({{ p.count }})</option>
        </select>
        <select v-model="status" class="rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-bold text-slate-600">
          <option value="">Hiện + ẩn</option>
          <option value="visible">Đang hiện</option>
          <option value="hidden">Đang ẩn</option>
        </select>
        <select v-model="rating" class="rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-bold text-slate-600">
          <option value="">Mọi số sao</option>
          <option v-for="n in [5, 4, 3, 2, 1]" :key="n" :value="String(n)">{{ n }} sao</option>
        </select>
        <select v-model="source" class="rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-bold text-slate-600">
          <option value="">Mọi nguồn</option>
          <option v-for="s in sourceOptions" :key="s.key" :value="s.key">{{ s.label }}</option>
        </select>
      </div>

      <!-- Thao tác hàng loạt -->
      <div v-if="selected.size" class="flex flex-wrap items-center gap-2 rounded-xl bg-indigo-50 px-4 py-2 text-xs font-bold text-indigo-900" data-testid="rv-bulkbar">
        <span>Đã chọn {{ selected.size }}</span>
        <button class="rounded-lg bg-white px-2.5 py-1 hover:bg-indigo-100" @click="bulk('show')">Hiện</button>
        <button class="rounded-lg bg-white px-2.5 py-1 hover:bg-indigo-100" @click="bulk('hide')">Ẩn</button>
        <button class="rounded-lg bg-white px-2.5 py-1 hover:bg-indigo-100" @click="bulk('feature')">Ghim</button>
        <button class="rounded-lg bg-white px-2.5 py-1 hover:bg-indigo-100" @click="bulk('unfeature')">Bỏ ghim</button>
        <button class="rounded-lg bg-rose-600 px-2.5 py-1 text-white hover:bg-rose-700" data-testid="rv-bulk-delete" @click="bulk('delete')">Xoá</button>
      </div>

      <div v-if="loading" class="flex items-center justify-center gap-2 py-20 text-sm text-slate-500"><Loader2 class="h-5 w-5 animate-spin text-emerald-600" /> Đang tải...</div>
      <div v-else-if="!reviews.length" class="rounded-2xl border border-dashed border-slate-300 bg-white py-16 text-center text-sm text-slate-500" data-testid="rv-empty">
        {{ data?.stats.count || data?.total ? 'Không có đánh giá nào khớp bộ lọc.' : 'Chưa có đánh giá nào. Bấm “Nhập từ AliExpress / 1688 / CSV” hoặc “Thêm đánh giá”.' }}
      </div>

      <template v-else>
        <label class="flex items-center gap-2 px-1 text-xs font-bold text-slate-500"><input type="checkbox" :checked="allOn" @change="toggleAll" /> Chọn tất cả trang này ({{ data?.total }} đánh giá)</label>
        <ul class="space-y-2.5" data-testid="rv-list">
          <li v-for="r in reviews" :key="r.id" class="flex gap-3 rounded-2xl border bg-white p-4" :class="r.is_visible ? 'border-slate-200' : 'border-slate-200 opacity-60'" data-testid="rv-row">
            <input type="checkbox" class="mt-1 shrink-0" :checked="selected.has(r.id)" @change="toggle(r.id)" />
            <div class="min-w-0 flex-1 space-y-1.5">
              <div class="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm">
                <span class="inline-flex"><Star v-for="n in 5" :key="n" class="h-4 w-4" :class="n <= r.rating ? 'fill-amber-400 text-amber-400' : 'text-slate-300'" /></span>
                <span class="font-bold text-slate-900">{{ r.author_name }}</span>
                <span v-if="r.country" class="text-xs text-slate-400">· {{ r.country }}</span>
                <span class="text-xs text-slate-400">· {{ fmt(r.reviewed_at) }}</span>
                <span class="rounded-full px-2 py-0.5 text-[10px] font-bold" :class="sourceClass(r.source)">{{ sourceLabel(r.source) }}</span>
                <span v-if="!r.is_visible" class="rounded-full bg-slate-200 px-2 py-0.5 text-[10px] font-bold text-slate-600">Đang ẩn</span>
                <span v-if="r.is_featured" class="rounded-full bg-amber-50 px-2 py-0.5 text-[10px] font-bold text-amber-700">Ghim</span>
              </div>
              <p v-if="r.title" class="text-sm font-semibold text-slate-800">{{ r.title }}</p>
              <p class="line-clamp-3 whitespace-pre-line break-words text-[13px] leading-relaxed text-slate-600">{{ r.body }}</p>
              <p class="text-xs text-slate-400">
                {{ r.product_id ? r.product_name || 'Sản phẩm #' + r.product_id : 'Đánh giá chung' }}<template v-if="r.variant"> · {{ r.variant }}</template>
              </p>
              <div v-if="r.media.length" class="flex flex-wrap gap-1.5">
                <span v-for="(m, i) in r.media" :key="i" class="relative h-12 w-12 overflow-hidden rounded-md bg-slate-900 ring-1 ring-slate-200">
                  <img v-if="safeImg(m.type === 'image' ? m.url : m.poster || '')" :src="safeImg(m.type === 'image' ? m.url : m.poster || '')" alt="" loading="lazy" referrerpolicy="no-referrer" class="h-full w-full object-cover" />
                  <span v-if="m.type !== 'image'" class="absolute inset-0 flex items-center justify-center bg-black/40 text-white"><Play class="h-4 w-4 fill-white" /></span>
                </span>
              </div>
            </div>
            <div class="flex shrink-0 flex-col items-end gap-1">
              <button class="rounded-lg p-1.5 text-slate-500 hover:bg-slate-100 hover:text-emerald-700" title="Sửa" data-testid="rv-edit" @click="openEdit(r)"><Pencil class="h-4 w-4" /></button>
              <button class="rounded-lg p-1.5 text-slate-500 hover:bg-slate-100" :title="r.is_visible ? 'Ẩn' : 'Hiện'" data-testid="rv-toggle" @click="bulk(r.is_visible ? 'hide' : 'show', [r.id])">
                <Eye v-if="!r.is_visible" class="h-4 w-4" /><EyeOff v-else class="h-4 w-4" />
              </button>
              <button class="rounded-lg p-1.5 text-slate-500 hover:bg-slate-100" :title="r.is_featured ? 'Bỏ ghim' : 'Ghim lên đầu'" @click="bulk(r.is_featured ? 'unfeature' : 'feature', [r.id])">
                <PinOff v-if="r.is_featured" class="h-4 w-4" /><Pin v-else class="h-4 w-4" />
              </button>
              <button class="rounded-lg p-1.5 text-rose-500 hover:bg-rose-50" title="Xoá" @click="bulk('delete', [r.id])"><Trash2 class="h-4 w-4" /></button>
            </div>
          </li>
        </ul>

        <div v-if="pages > 1" class="flex items-center justify-center gap-3 text-sm">
          <button class="rounded-lg border border-slate-200 bg-white px-3 py-1.5 font-bold disabled:opacity-40" :disabled="page <= 1" @click="page--; load()">← Trước</button>
          <span class="text-slate-500">Trang {{ page }}/{{ pages }}</span>
          <button class="rounded-lg border border-slate-200 bg-white px-3 py-1.5 font-bold disabled:opacity-40" :disabled="page >= pages" @click="page++; load()">Sau →</button>
        </div>
      </template>
    </div>

    <ReviewEditDialog v-if="showEdit" :site-id="siteId" :review="editing" :products="products" :default-product-id="defaultProduct" @close="showEdit = false" @saved="onSaved" />
    <ReviewImportDialog v-if="showImport" :site-id="siteId" :products="products" :default-product-id="defaultProduct" @close="showImport = false" @done="onImported" />
  </div>
</template>
