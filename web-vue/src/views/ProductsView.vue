<script setup lang="ts">
// Quản lý sản phẩm của website: danh sách, trình sửa kiểu Shopify / ShopBase (mô tả định dạng, ảnh + video, giá nhập & lợi nhuận,
// SKU, thẻ, nguồn hàng), nhân bản, nhập từ AliExpress / 1688 / link bất kỳ.
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowLeft, Copy, ExternalLink, FileSpreadsheet, Film, LayoutTemplate, Loader2, PackageSearch, Pencil, Plus, Search, Star, Tags, Trash2, X } from 'lucide-vue-next'
import { api } from '../lib/api'
import { adminMoney, adminMoneyTitle } from '../lib/uiI18n'
import { formatVnd } from '../lib/format'
import { summaryFromHtml } from '../lib/richHtml'
import { fetchMediaConfig, type MediaConfig, type ProductMedia } from '../lib/productMedia'
import { storePath } from '../lib/storeHost'
import { safeImg } from '../lib/safeUrl'
import RichTextEditor from '../components/store/RichTextEditor.vue'
import ProductMediaManager from '../components/store/ProductMediaManager.vue'
import ProductImportDialog, { type ImportResult } from '../components/store/ProductImportDialog.vue'
import ProductSheetDialog from '../components/store/ProductSheetDialog.vue'
import ExportMenu from '../components/ExportMenu.vue'
import ProductVariantsEditor from '../components/store/ProductVariantsEditor.vue'
import CategoryManager from '../components/store/CategoryManager.vue'
import ReviewImportDialog from '../components/store/ReviewImportDialog.vue'
import { reviewApi, type ReviewDraft } from '../lib/reviews'
import type { AdminCategory } from '../lib/categories'
import { fromRows, rebuildVariants, toPayload, validateVariants, type VariantDefaults } from '../lib/variants'
import type { AdminProduct, AdminProductLite, AdminVariant, ProductOption, Site } from '../types/store'

import { useAuthStore } from '../stores/auth.stores'
const auth = useAuthStore()
const route = useRoute()
const router = useRouter()
const siteId = computed(() => String(route.params.id || ''))

const loading = ref(true)
const saving = ref(false)
const opening = ref(false)
const errorMsg = ref('')
const site = ref<Site | null>(null)
const products = ref<AdminProductLite[]>([])
const maxProducts = ref(200)
const mediaCfg = ref<MediaConfig | null>(null)

const search = ref('')
const statusFilter = ref<'all' | 'active' | 'hidden'>('all')
// Danh mục sản phẩm (quản lý ở CategoryManager); categoryFilter 0 = mọi danh mục
const categories = ref<AdminCategory[]>([])
const showCategories = ref(false)
const categoryFilter = ref(0)

const showForm = ref(false)
const showImport = ref(false)
const showSheet = ref(false) // nhập nhiều sản phẩm từ Google Sheet / Excel
const editingId = ref<number | null>(null)
const importedFrom = ref('')

interface ProductForm {
  name: string
  description: string
  price: number
  compare_price: number
  cost_price: number
  media: ProductMedia[]
  stock: number
  unlimited: boolean
  is_active: boolean
  sort_order: number
  sku: string
  barcode: string
  source_url: string
  tags: string[]
  category_ids: number[] // danh mục chứa sản phẩm (lưu bằng API riêng sau khi lưu sản phẩm)
  page_template_id: number // mẫu trang sản phẩm (0 = mẫu mặc định của website)
  options: ProductOption[] // nhóm phân loại (Màu, Size...)
  variants: AdminVariant[] // thẳng hàng với options
}
const emptyForm = (): ProductForm => ({
  name: '', description: '', price: 0, compare_price: 0, cost_price: 0, media: [], stock: 0, unlimited: true, is_active: true,
  sort_order: 0, sku: '', barcode: '', source_url: '', tags: [], category_ids: [], page_template_id: 0, options: [], variants: []
})
const form = ref<ProductForm>(emptyForm())
const tagInput = ref('')
let snapshot = ''

function apiError(err: any, fallback: string) {
  return err?.response?.data?.error || fallback
}

function toLite(p: AdminProduct): AdminProductLite {
  const media = p.media || []
  const vs = p.variants || []
  return {
    id: p.id, name: p.name, summary: summaryFromHtml(p.description || ''), price: p.price, compare_price: p.compare_price,
    image_url: p.image_url, stock: p.stock, is_active: p.is_active, sort_order: p.sort_order, sku: p.sku || '',
    cost_price: p.cost_price || 0, source_url: p.source_url || '', tags: p.tags || '', media_count: media.length,
    has_video: media.some((m) => m.type !== 'image'),
    variant_count: vs.length, price_max: Math.max(p.price, ...vs.map((v) => v.price))
  }
}

async function load() {
  loading.value = true
  errorMsg.value = ''
  try {
    const [siteRes, prodRes, catRes] = await Promise.all([
      api.get<{ site: Site }>(`/storefront/sites/${siteId.value}`),
      api.get<{ products: AdminProductLite[]; max_products: number }>(`/storefront/sites/${siteId.value}/products`, { params: { lite: 1 } }),
      api.get<{ categories: AdminCategory[] }>(`/storefront/sites/${siteId.value}/categories`).catch(() => null) // máy chủ cũ chưa có danh mục: bỏ qua
    ])
    site.value = siteRes.data.site
    products.value = prodRes.data.products || []
    maxProducts.value = prodRes.data.max_products || 200
    categories.value = catRes?.data.categories || []
  } catch (err) {
    errorMsg.value = apiError(err, 'Không tải được dữ liệu.')
  } finally {
    loading.value = false
  }
  fetchMediaConfig().then((c) => (mediaCfg.value = c)).catch(() => (mediaCfg.value = null))
}

const filtered = computed(() => {
  const q = search.value.trim().toLowerCase()
  return products.value.filter((p) => {
    if (statusFilter.value === 'active' && !p.is_active) return false
    if (statusFilter.value === 'hidden' && p.is_active) return false
    if (categoryFilter.value && !categories.value.find((c) => c.id === categoryFilter.value)?.product_ids.includes(p.id)) return false
    return !q || p.name.toLowerCase().includes(q) || p.sku.toLowerCase().includes(q) || p.tags.toLowerCase().includes(q)
  })
})

function formFrom(p: AdminProduct): ProductForm {
  const options = (p.options || []).map((o) => ({ name: o.name, values: [...o.values] }))
  return {
    options,
    variants: fromRows(options, p.variants || []),
    name: p.name,
    description: p.description || '',
    price: p.price,
    compare_price: p.compare_price,
    cost_price: p.cost_price || 0,
    media: (p.media || []).map((m) => ({ ...m })),
    stock: p.stock === -1 ? 0 : p.stock,
    unlimited: p.stock === -1,
    is_active: p.is_active,
    sort_order: p.sort_order,
    sku: p.sku || '',
    barcode: p.barcode || '',
    source_url: p.source_url || '',
    tags: (p.tags || '').split(',').map((t) => t.trim()).filter(Boolean),
    category_ids: categories.value.filter((c) => c.product_ids.includes(p.id)).map((c) => c.id),
    page_template_id: p.page_template_id || 0
  }
}

function toggleFormCategory(id: number) {
  const ids = form.value.category_ids
  form.value.category_ids = ids.includes(id) ? ids.filter((x) => x !== id) : [...ids, id]
}

function openForm(f: ProductForm, id: number | null, note = '', reviews: ReviewDraft[] = []) {
  editingId.value = id
  form.value = f
  importedFrom.value = note
  tagInput.value = ''
  errorMsg.value = ''
  snapshot = JSON.stringify(f)
  pendingReviews.value = reviews
  reviewStats.value = null
  showForm.value = true
  if (id) void loadReviewStats(id)
}

// ----- Đánh giá của sản phẩm -----
// pendingReviews: đánh giá đã chọn (nhập kèm sản phẩm / lấy từ nguồn) nhưng CHƯA lưu — lưu ngay sau khi lưu sản phẩm
const pendingReviews = ref<ReviewDraft[]>([])
const reviewStats = ref<{ count: number; avg: number } | null>(null)
const showReviewImport = ref(false)
async function loadReviewStats(pid: number) {
  try {
    const r = await reviewApi.list(siteId.value, { product_id: pid, limit: 1 })
    if (editingId.value === pid) reviewStats.value = { count: r.total, avg: r.stats?.avg || 0 }
  } catch {
    reviewStats.value = null
  }
}
function onReviewsPicked(list: ReviewDraft[]) {
  showReviewImport.value = false
  pendingReviews.value = [...pendingReviews.value, ...list]
}
function onReviewsSaved() {
  showReviewImport.value = false
  if (editingId.value) void loadReviewStats(editingId.value)
}
const pendingAvg = computed(() => {
  const l = pendingReviews.value
  return l.length ? Math.round((l.reduce((a, r) => a + r.rating, 0) / l.length) * 10) / 10 : 0
})

function openCreate() {
  openForm(emptyForm(), null)
}

async function fetchFull(id: number): Promise<AdminProduct | null> {
  try {
    const { data } = await api.get<{ product: AdminProduct }>(`/storefront/sites/${siteId.value}/products/${id}`)
    return data.product
  } catch (err) {
    errorMsg.value = apiError(err, 'Không tải được sản phẩm.')
    return null
  }
}

async function openEdit(p: AdminProductLite) {
  opening.value = true
  const full = await fetchFull(p.id)
  opening.value = false
  if (full) openForm(formFrom(full), p.id)
}

async function duplicate(p: AdminProductLite) {
  opening.value = true
  const full = await fetchFull(p.id)
  opening.value = false
  if (!full) return
  const f = formFrom(full)
  f.name = `${f.name} (bản sao)`
  f.sku = ''
  f.variants = f.variants.map((v) => ({ ...v, id: undefined, sku: '' })) // bản sao là sản phẩm mới: không dùng lại id / SKU của biến thể cũ
  f.is_active = false
  openForm(f, null, '')
}

function onImported(r: ImportResult) {
  showImport.value = false
  const f = emptyForm()
  f.name = r.name
  f.description = r.description
  f.media = r.media
  f.price = r.price
  f.compare_price = r.compare_price
  f.cost_price = r.cost_price
  f.sku = r.sku
  f.source_url = r.source_url
  f.is_active = false // nhập xong để ẩn, xem lại rồi mới bật bán
  // Phân loại tìm thấy → biến thể (giá = giá bán đã tính, tồn kho không giới hạn); chủ shop chỉnh giá từng biến thể sau
  f.options = r.options.map((o) => ({ name: o.name, values: [...o.values] }))
  f.variants = rebuildVariants(f.options, [], { price: f.price, compare_price: f.compare_price, cost_price: f.cost_price, stock: -1 })
  openForm(
    f,
    null,
    (f.variants.length
      ? `Đã nhập dữ liệu và tạo ${f.variants.length} biến thể — hãy xem lại tên, ảnh, mô tả, giá và tồn kho từng biến thể rồi bấm Lưu. Sản phẩm đang ở trạng thái ẨN cho tới khi bạn bật bán.`
      : 'Đã nhập dữ liệu — hãy xem lại tên, giá, ảnh, mô tả rồi bấm Lưu. Sản phẩm đang ở trạng thái ẨN cho tới khi bạn bật bán.') +
      (r.reviews.length ? ` ${r.reviews.length} đánh giá sẽ được thêm vào trang sản phẩm khi bạn bấm Lưu.` : ''),
    r.reviews
  )
}

const dirty = computed(() => showForm.value && (JSON.stringify(form.value) !== snapshot || pendingReviews.value.length > 0))

function closeForm() {
  if (dirty.value && !window.confirm('Bạn có thay đổi chưa lưu. Đóng và bỏ các thay đổi?')) return
  showForm.value = false
}

function addTag() {
  for (const t of tagInput.value.split(',').map((s) => s.trim()).filter(Boolean)) {
    if (!form.value.tags.some((x) => x.toLowerCase() === t.toLowerCase()) && form.value.tags.length < 20) form.value.tags.push(t.slice(0, 40))
  }
  tagInput.value = ''
}

function onTagKey(e: KeyboardEvent) {
  if (e.key === 'Enter' || e.key === ',') {
    e.preventDefault()
    addTag()
  }
}

// Đặt danh mục của sản phẩm (chỉ gọi máy chủ khi có thay đổi). Trả về false nếu lưu lỗi.
async function syncCategories(pid: number, ids: number[]): Promise<boolean> {
  const cur = categories.value.filter((c) => c.product_ids.includes(pid)).map((c) => c.id).sort()
  const want = [...ids].sort()
  if (cur.length === want.length && cur.every((v, i) => v === want[i])) return true
  try {
    const { data } = await api.put<{ categories: AdminCategory[] }>(`/storefront/sites/${siteId.value}/products/${pid}/categories`, { category_ids: ids })
    categories.value = data.categories
    return true
  } catch (err) {
    errorMsg.value = apiError(err, 'Đã lưu sản phẩm nhưng chưa lưu được danh mục. Bấm Lưu lại để thử lần nữa.')
    return false
  }
}

async function save() {
  if (!form.value.name.trim()) {
    errorMsg.value = 'Hãy nhập tên sản phẩm.'
    return
  }
  if (tagInput.value.trim()) addTag()
  const vErr = validateVariants(form.value.options, form.value.variants)
  if (vErr) {
    errorMsg.value = vErr
    return
  }
  saving.value = true
  errorMsg.value = ''
  const f = form.value
  const payload = {
    ...toPayload(f.options, f.variants), // options + variants (rỗng = sản phẩm không có biến thể)
    name: f.name.trim(),
    description: f.description,
    price: Number(f.price) || 0,
    compare_price: Number(f.compare_price) || 0,
    cost_price: Number(f.cost_price) || 0,
    media: f.media,
    stock: f.unlimited ? -1 : Math.max(0, Number(f.stock) || 0),
    is_active: f.is_active,
    sort_order: f.sort_order,
    sku: f.sku,
    barcode: f.barcode,
    source_url: f.source_url,
    tags: f.tags.join(', '),
    page_template_id: f.page_template_id
  }
  try {
    let savedId = editingId.value
    if (savedId) {
      const { data } = await api.put<{ product: AdminProduct }>(`/storefront/sites/${siteId.value}/products/${savedId}`, payload)
      const idx = products.value.findIndex((x) => x.id === savedId)
      if (idx >= 0) products.value[idx] = toLite(data.product)
    } else {
      const { data } = await api.post<{ product: AdminProduct }>(`/storefront/sites/${siteId.value}/products`, payload)
      products.value.push(toLite(data.product))
      savedId = data.product.id
    }
    // Danh mục lưu bằng API riêng; lỗi thì giữ form mở (và coi là đang sửa sản phẩm vừa tạo để bấm Lưu lại không tạo trùng)
    if (!(await syncCategories(savedId, f.category_ids))) {
      editingId.value = savedId
      return
    }
    // Đánh giá chờ lưu (nhập kèm sản phẩm): lỗi thì giữ form mở, coi như đang sửa sản phẩm vừa tạo để bấm Lưu lại không tạo trùng
    if (pendingReviews.value.length) {
      try {
        await reviewApi.bulkCreate(siteId.value, savedId, pendingReviews.value)
        pendingReviews.value = []
      } catch (err) {
        editingId.value = savedId
        snapshot = JSON.stringify(form.value)
        errorMsg.value = apiError(err, 'Đã lưu sản phẩm nhưng chưa lưu được đánh giá. Bấm Lưu lại để thử lần nữa.')
        return
      }
    }
    snapshot = JSON.stringify(form.value)
    showForm.value = false
  } catch (err) {
    errorMsg.value = apiError(err, 'Lưu sản phẩm thất bại.')
  } finally {
    saving.value = false
  }
}

async function toggleActive(p: AdminProductLite) {
  try {
    const { data } = await api.patch<{ product: AdminProductLite }>(`/storefront/sites/${siteId.value}/products/${p.id}`, { is_active: !p.is_active })
    Object.assign(p, data.product)
  } catch (err) {
    errorMsg.value = apiError(err, 'Cập nhật thất bại.')
  }
}

async function remove(p: AdminProductLite) {
  if (!window.confirm(`Xóa sản phẩm "${p.name}"?`)) return
  try {
    await api.delete(`/storefront/sites/${siteId.value}/products/${p.id}`)
    products.value = products.value.filter((x) => x.id !== p.id)
  } catch (err) {
    errorMsg.value = apiError(err, 'Xóa sản phẩm thất bại.')
  }
}

function stockLabel(p: { stock: number }) {
  if (p.stock === -1) return 'Không giới hạn'
  if (p.stock === 0) return 'Hết hàng'
  return `${p.stock} cái`
}

// Có biến thể: giá / giá gốc / giá nhập / tồn kho nhập theo từng biến thể (số của sản phẩm chỉ là tổng hợp)
const hasVariants = computed(() => form.value.variants.length > 0)
// Giá trị mặc định cho biến thể mới = giá / kho đang nhập ở sản phẩm
const variantDefaults = computed<VariantDefaults>(() => ({
  price: Number(form.value.price) || 0,
  compare_price: Number(form.value.compare_price) || 0,
  cost_price: Number(form.value.cost_price) || 0,
  stock: form.value.unlimited ? -1 : Math.max(0, Number(form.value.stock) || 0)
}))

const discount = computed(() => (form.value.compare_price > form.value.price && form.value.price > 0 ? Math.round((1 - form.value.price / form.value.compare_price) * 100) : 0))
const profit = computed(() => (Number(form.value.price) || 0) - (Number(form.value.cost_price) || 0))
const margin = computed(() => (form.value.price > 0 && form.value.cost_price > 0 ? Math.round((profit.value / form.value.price) * 100) : null))

// Các mẫu trang sản phẩm của website (để chọn mẫu riêng cho từng sản phẩm)
const productTemplates = ref<{ id: number; title: string }[]>([])
async function loadTemplates() {
  try {
    const { data } = await api.get<{ pages: { id: number; title: string; kind: string }[] }>(`/storefront/sites/${siteId.value}/pages`)
    productTemplates.value = (data.pages || []).filter((p) => p.kind === 'product').map((p) => ({ id: p.id, title: p.title }))
  } catch {
    productTemplates.value = []
  }
}

// Mở trình chỉnh sửa ở trang chi tiết sản phẩm (kéo thả bố cục), xem thử với sản phẩm đang sửa; tab mới để không mất form đang mở
function editProductLayout(previewId?: number | null) {
  const href = router.resolve({ path: `/sites/${siteId.value}/edit`, query: { page: 'product', ...(previewId ? { preview: String(previewId) } : {}) } }).href
  window.open(href, '_blank', 'noopener')
}

function viewOnSite(p: AdminProductLite) {
  if (site.value) window.open(window.location.origin + storePath(site.value.slug, `/p/${p.id}`), '_blank', 'noopener')
}

onMounted(() => {
  load()
  void loadTemplates()
})
</script>

<template>
  <div class="min-h-screen bg-slate-50 text-slate-900">
    <div class="mx-auto max-w-5xl space-y-5 px-4 py-8">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="flex items-center gap-3">
          <button class="rounded-xl border border-slate-200 bg-white p-2 hover:bg-slate-100" @click="router.push('/sites')">
            <ArrowLeft class="h-4 w-4" />
          </button>
          <div>
            <h1 class="text-xl font-extrabold">Sản phẩm</h1>
            <p class="text-xs text-slate-500">{{ site?.site_title }} · {{ products.length }}/{{ maxProducts }} sản phẩm</p>
          </div>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <button
            class="inline-flex items-center gap-2 rounded-xl border border-slate-200 bg-white px-4 py-2 text-sm font-bold text-slate-700 hover:bg-slate-50"
            data-testid="open-categories"
            @click="showCategories = true"
          >
            <Tags class="h-4 w-4" /> Danh mục<span v-if="categories.length" class="text-slate-400">({{ categories.length }})</span>
          </button>
          <button
            class="inline-flex items-center gap-2 rounded-xl border border-slate-200 bg-white px-4 py-2 text-sm font-bold text-slate-700 hover:bg-slate-50"
            data-testid="edit-product-layout"
            title="Kéo thả bố cục trang chi tiết sản phẩm trong trình chỉnh sửa website"
            @click="editProductLayout(products[0]?.id)"
          >
            <LayoutTemplate class="h-4 w-4" /> Bố cục trang sản phẩm
          </button>
          <button
            class="inline-flex items-center gap-2 rounded-xl border border-emerald-200 bg-white px-4 py-2 text-sm font-bold text-emerald-700 hover:bg-emerald-50"
            @click="showImport = true"
          >
            <PackageSearch class="h-4 w-4" /> Nhập từ AliExpress / 1688 / link
          </button>
          <button
            class="inline-flex items-center gap-2 rounded-xl border border-emerald-200 bg-white px-4 py-2 text-sm font-bold text-emerald-700 hover:bg-emerald-50"
            data-testid="open-sheet-import"
            @click="showSheet = true"
          >
            <FileSpreadsheet class="h-4 w-4" /> Nhập từ Sheet / Excel
          </button>
          <ExportMenu v-if="products.length" :path="`/storefront/sites/${siteId}/products/export`" name="Sản phẩm" />
          <button class="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-4 py-2 text-sm font-bold text-white hover:bg-emerald-700" @click="openCreate">
            <Plus class="h-4 w-4" /> Thêm sản phẩm
          </button>
        </div>
      </div>

      <p v-if="errorMsg && !showForm" class="rounded-xl bg-rose-50 px-4 py-2 text-sm font-semibold text-rose-600">{{ errorMsg }}</p>

      <div v-if="products.length > 3" class="flex flex-wrap items-center gap-3">
        <div class="relative min-w-[220px] flex-1">
          <Search class="pointer-events-none absolute left-3 top-2.5 h-4 w-4 text-slate-400" />
          <input v-model="search" class="w-full rounded-xl border border-slate-200 bg-white py-2 pl-9 pr-3 text-sm" placeholder="Tìm theo tên, SKU, thẻ..." />
        </div>
        <select v-if="categories.length" v-model="categoryFilter" class="rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-bold text-slate-600" data-testid="category-filter">
          <option :value="0">Mọi danh mục</option>
          <option v-for="c in categories" :key="c.id" :value="c.id">{{ c.name }}</option>
        </select>
        <div class="inline-flex rounded-xl bg-white p-1 text-xs font-bold ring-1 ring-slate-200">
          <button v-for="o in [['all', 'Tất cả'], ['active', 'Đang bán'], ['hidden', 'Đã ẩn']]" :key="o[0]" class="rounded-lg px-3 py-1.5" :class="statusFilter === o[0] ? 'bg-emerald-600 text-white' : 'text-slate-500'" @click="statusFilter = o[0] as any">{{ o[1] }}</button>
        </div>
      </div>

      <div v-if="loading" class="flex items-center justify-center gap-2 py-20 text-sm text-slate-500">
        <Loader2 class="h-5 w-5 animate-spin text-emerald-600" /> Đang tải...
      </div>

      <div v-else-if="!products.length" class="rounded-2xl border border-dashed border-slate-300 bg-white py-16 text-center text-sm text-slate-500">
        Chưa có sản phẩm nào. Bấm “Thêm sản phẩm” để bắt đầu, hoặc nhập nhanh từ AliExpress / 1688.
      </div>

      <p v-else-if="!filtered.length" class="rounded-2xl border border-dashed border-slate-300 bg-white py-10 text-center text-sm text-slate-500">Không có sản phẩm nào khớp.</p>

      <ul v-else class="space-y-3">
        <li
          v-for="p in filtered"
          :key="p.id"
          class="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-slate-200 bg-white p-3"
          :class="{ 'opacity-60': !p.is_active }"
        >
          <div class="flex min-w-0 items-center gap-3">
            <div class="relative h-16 w-16 shrink-0 overflow-hidden rounded-xl bg-slate-100">
              <img v-if="safeImg(p.image_url)" :src="safeImg(p.image_url)" :alt="p.name" referrerpolicy="no-referrer" class="h-full w-full object-cover" />
              <span v-if="p.has_video" class="absolute bottom-1 left-1 rounded bg-black/65 p-0.5 text-white"><Film class="h-3 w-3" /></span>
              <span v-if="p.media_count > 1" class="absolute bottom-1 right-1 rounded bg-black/65 px-1 text-[10px] font-bold text-white">{{ p.media_count }}</span>
            </div>
            <div class="min-w-0">
              <div class="truncate text-sm font-extrabold">{{ p.name }}</div>
              <div class="text-xs text-slate-500">
                <span :title="adminMoneyTitle(p.price)">{{ adminMoney(p.price) }}</span>
                <span v-if="p.variant_count > 0 && p.price_max > p.price" :title="adminMoneyTitle(p.price_max)"> – {{ adminMoney(p.price_max) }}</span>
                <span v-else-if="p.compare_price > p.price" class="ml-1 line-through text-slate-400" :title="adminMoneyTitle(p.compare_price)">{{ adminMoney(p.compare_price) }}</span>
                · Tồn kho: {{ stockLabel(p) }}
                <span v-if="p.variant_count > 0" class="ml-1 rounded-full bg-indigo-50 px-2 py-0.5 text-[10px] font-bold text-indigo-700" data-testid="variant-badge">{{ p.variant_count }} biến thể</span>
                <template v-if="p.sku"> · SKU: {{ p.sku }}</template>
              </div>
              <div v-if="p.cost_price > 0" class="text-[11px] text-slate-400">
                Giá nhập {{ formatVnd(p.cost_price) }} · Lợi nhuận
                <span :class="p.price - p.cost_price >= 0 ? 'text-emerald-600' : 'text-rose-500'">{{ formatVnd(p.price - p.cost_price) }}</span>
              </div>
            </div>
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <router-link v-if="auth.isOwner && !auth.viewing && auth.can('agents') && auth.can('ai') && auth.can('sites')" :to="{ path: '/agents', query: { site: siteId, product: p.id } }" class="rounded-xl bg-emerald-50 px-3 py-1.5 text-xs font-bold text-emerald-700 hover:bg-emerald-100">AI Agent</router-link>
            <button class="rounded-xl border border-slate-200 px-3 py-1.5 text-xs font-bold hover:bg-slate-50" @click="toggleActive(p)">
              {{ p.is_active ? 'Đang bán' : 'Đã ẩn' }}
            </button>
            <button v-if="site?.is_published && p.is_active" class="rounded-xl border border-slate-200 p-1.5 text-slate-500 hover:bg-slate-50" title="Xem trên website" @click="viewOnSite(p)">
              <ExternalLink class="h-4 w-4" />
            </button>
            <button class="rounded-xl border border-slate-200 p-1.5 text-slate-500 hover:bg-slate-50" title="Nhân bản" @click="duplicate(p)">
              <Copy class="h-4 w-4" />
            </button>
            <button class="inline-flex items-center gap-1 rounded-xl border border-slate-200 px-3 py-1.5 text-xs font-bold hover:bg-slate-50" @click="openEdit(p)">
              <Pencil class="h-3.5 w-3.5" /> Sửa
            </button>
            <button class="rounded-xl border border-rose-200 p-1.5 text-rose-600 hover:bg-rose-50" @click="remove(p)">
              <Trash2 class="h-4 w-4" />
            </button>
          </div>
        </li>
      </ul>
    </div>

    <div v-if="opening" class="fixed inset-0 z-40 flex items-center justify-center bg-black/20"><Loader2 class="h-7 w-7 animate-spin text-emerald-600" /></div>

    <CategoryManager v-if="showCategories && site" v-model="categories" :site-id="site.id" :site-slug="site.slug" :products="products" @close="showCategories = false" />

    <!-- Trình sửa sản phẩm -->
    <div v-if="showForm" class="fixed inset-0 z-50 overflow-auto bg-black/40 p-4" @click.self="closeForm">
      <div class="mx-auto my-4 w-full max-w-5xl rounded-2xl bg-slate-50 shadow-2xl">
        <div class="flex items-center justify-between rounded-t-2xl border-b border-slate-200 bg-white px-6 py-4">
          <h2 class="text-base font-extrabold">{{ editingId ? 'Sửa sản phẩm' : 'Thêm sản phẩm' }}</h2>
          <button type="button" class="rounded-lg p-1.5 hover:bg-slate-100" @click="closeForm"><X class="h-4 w-4" /></button>
        </div>

        <div class="grid grid-cols-1 gap-5 p-5 lg:grid-cols-3">
          <div class="space-y-5 lg:col-span-2">
            <p v-if="importedFrom" class="rounded-xl border border-emerald-200 bg-emerald-50 px-4 py-3 text-xs font-semibold leading-relaxed text-emerald-800">{{ importedFrom }}</p>

            <section class="space-y-3 rounded-2xl border border-slate-200 bg-white p-5">
              <label class="block space-y-1">
                <span class="text-xs font-bold text-slate-600">Tên sản phẩm</span>
                <input v-model="form.name" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm" placeholder="Ví dụ: Micro không dây Hamax 03 Pro" />
              </label>
              <div class="space-y-1">
                <span class="text-xs font-bold text-slate-600">Mô tả</span>
                <RichTextEditor v-model="form.description" :site-id="siteId" placeholder="Giới thiệu sản phẩm, thông số, cách dùng... (có thể dán nội dung từ web khác)" />
              </div>
            </section>

            <section class="space-y-3 rounded-2xl border border-slate-200 bg-white p-5">
              <h3 class="text-sm font-extrabold">Hình ảnh &amp; video</h3>
              <ProductMediaManager v-model="form.media" :site-id="siteId" :cfg="mediaCfg" />
            </section>

            <section class="space-y-3 rounded-2xl border border-slate-200 bg-white p-5">
              <h3 class="text-sm font-extrabold">Giá</h3>
              <p v-if="hasVariants" class="rounded-xl bg-indigo-50 px-3 py-2 text-xs leading-relaxed text-indigo-800" data-testid="price-by-variant">
                Sản phẩm có phân loại: giá bán, giá gốc và giá nhập được đặt riêng cho từng biến thể ở mục “Phân loại” bên dưới.
              </p>
              <template v-else>
                <div class="grid grid-cols-1 gap-3 sm:grid-cols-3">
                  <label class="block space-y-1">
                    <span class="text-xs font-bold text-slate-600">Giá bán (đ)</span>
                    <input v-model.number="form.price" type="number" min="0" data-testid="product-price" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm" />
                  </label>
                  <label class="block space-y-1">
                    <span class="text-xs font-bold text-slate-600">Giá gốc (đ, tùy chọn)</span>
                    <input v-model.number="form.compare_price" type="number" min="0" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm" />
                  </label>
                  <label class="block space-y-1">
                    <span class="text-xs font-bold text-slate-600">Giá nhập (đ, chỉ bạn thấy)</span>
                    <input v-model.number="form.cost_price" type="number" min="0" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm" />
                  </label>
                </div>
                <p class="flex flex-wrap gap-x-4 gap-y-1 text-xs text-slate-500">
                  <span v-if="discount" class="font-bold text-rose-600">Giảm {{ discount }}% so với giá gốc</span>
                  <span v-if="form.cost_price > 0 && form.price > 0">
                    Lợi nhuận mỗi sản phẩm:
                    <strong :class="profit >= 0 ? 'text-emerald-700' : 'text-rose-600'">{{ formatVnd(Math.abs(profit)) }}{{ profit < 0 ? ' (lỗ)' : '' }}</strong>
                    <template v-if="margin !== null"> ({{ margin }}%)</template>
                  </span>
                </p>
              </template>
            </section>

            <section class="space-y-3 rounded-2xl border border-slate-200 bg-white p-5">
              <h3 class="text-sm font-extrabold">Kho hàng</h3>
              <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <label class="block space-y-1">
                  <span class="text-xs font-bold text-slate-600">SKU (mã sản phẩm)</span>
                  <input v-model="form.sku" maxlength="100" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm" />
                </label>
                <label class="block space-y-1">
                  <span class="text-xs font-bold text-slate-600">Mã vạch (barcode)</span>
                  <input v-model="form.barcode" maxlength="100" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm" />
                </label>
              </div>
              <p v-if="hasVariants" class="rounded-xl bg-indigo-50 px-3 py-2 text-xs leading-relaxed text-indigo-800">Tồn kho được quản lý riêng cho từng biến thể ở mục “Phân loại” bên dưới.</p>
              <div v-else class="flex items-center gap-4">
                <label class="flex items-center gap-2 text-xs font-bold text-slate-600">
                  <input v-model="form.unlimited" type="checkbox" /> Không giới hạn tồn kho
                </label>
                <input v-if="!form.unlimited" v-model.number="form.stock" type="number" min="0" data-testid="product-stock" class="w-28 rounded-xl border border-slate-200 px-3 py-1.5 text-sm" />
              </div>
            </section>
          </div>

          <div class="space-y-5">
            <section class="space-y-3 rounded-2xl border border-slate-200 bg-white p-5">
              <h3 class="text-sm font-extrabold">Trạng thái</h3>
              <label class="flex items-center gap-2 text-xs font-bold text-slate-600">
                <input v-model="form.is_active" type="checkbox" /> Hiển thị trên website
              </label>
              <p class="text-[11px] leading-relaxed text-slate-400">Bỏ chọn để lưu nháp: sản phẩm không hiện cho khách và không đặt hàng được.</p>
            </section>

            <section class="space-y-2 rounded-2xl border border-slate-200 bg-white p-5">
              <h3 class="text-sm font-extrabold">Thẻ (nhóm sản phẩm)</h3>
              <div class="flex flex-wrap gap-1.5">
                <span v-for="t in form.tags" :key="t" class="inline-flex items-center gap-1 rounded-full bg-slate-100 px-2.5 py-1 text-xs font-semibold text-slate-700">
                  {{ t }}
                  <button type="button" class="text-slate-400 hover:text-rose-600" @click="form.tags = form.tags.filter((x) => x !== t)"><X class="h-3 w-3" /></button>
                </span>
              </div>
              <input
                v-model="tagInput"
                class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm"
                placeholder="Gõ thẻ rồi nhấn Enter"
                @keydown="onTagKey"
              />
              <p class="text-[11px] leading-relaxed text-slate-400">Ở trình chỉnh sửa website, section “Sản phẩm” có thể chọn chỉ hiện các sản phẩm theo thẻ (vd. “bán chạy”, “khuyến mãi”). Thẻ nằm trong dữ liệu công khai của website.</p>
            </section>

            <section class="space-y-2 rounded-2xl border border-slate-200 bg-white p-5" data-testid="product-reviews">
              <h3 class="flex items-center gap-1.5 text-sm font-extrabold"><Star class="h-4 w-4 text-amber-500" /> Đánh giá</h3>
              <p v-if="reviewStats && reviewStats.count" class="text-xs text-slate-600">
                Đang có <b>{{ reviewStats.count }}</b> đánh giá · trung bình <b>{{ reviewStats.avg.toFixed(1) }}★</b>
              </p>
              <p v-else-if="editingId && reviewStats" class="text-xs text-slate-500">Sản phẩm chưa có đánh giá.</p>
              <div v-if="pendingReviews.length" class="flex items-center justify-between gap-2 rounded-xl bg-amber-50 px-3 py-2 text-xs text-amber-900" data-testid="pending-reviews">
                <span><b>{{ pendingReviews.length }}</b> đánh giá ({{ pendingAvg }}★) sẽ được thêm khi bấm Lưu</span>
                <button type="button" class="shrink-0 font-bold text-rose-600 hover:underline" @click="pendingReviews = []">Bỏ</button>
              </div>
              <button type="button" class="inline-flex w-full items-center justify-center gap-1.5 rounded-xl border border-slate-200 px-3 py-2 text-xs font-bold text-slate-700 hover:border-emerald-400 hover:text-emerald-700" data-testid="product-reviews-import" @click="showReviewImport = true">
                {{ form.source_url ? 'Lấy đánh giá từ trang nguồn' : 'Nhập đánh giá (AliExpress / 1688 / CSV)' }}
              </button>
              <router-link v-if="editingId" :to="`/sites/${siteId}/reviews`" class="block text-center text-[11px] font-bold text-slate-500 hover:text-emerald-700 hover:underline">Quản lý / sửa đánh giá</router-link>
              <p class="text-[11px] leading-relaxed text-slate-400">Đánh giá hiện ở section “Đánh giá” của trang chi tiết sản phẩm này, luôn ghi rõ nguồn.</p>
            </section>

            <section class="space-y-2 rounded-2xl border border-slate-200 bg-white p-5" data-testid="product-template">
              <h3 class="text-sm font-extrabold">Mẫu trang sản phẩm</h3>
              <select v-model.number="form.page_template_id" data-testid="product-template-select" class="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-sm">
                <option :value="0">Mẫu mặc định của website</option>
                <option v-for="tp in productTemplates" :key="tp.id" :value="tp.id">{{ tp.title }}</option>
              </select>
              <p class="text-[11px] leading-relaxed text-slate-400">Chọn bố cục trang cho riêng sản phẩm này (vd. trang bán hàng dài). Thiết kế mẫu ở trình chỉnh sửa website → chọn trang → "Thêm trang" → Mẫu trang sản phẩm.</p>
              <button type="button" class="inline-flex items-center gap-1 text-xs font-bold text-indigo-700 hover:underline" data-testid="product-edit-layout" @click="editProductLayout(editingId)">
                <LayoutTemplate class="h-3.5 w-3.5" /> Kéo thả bố cục trang chi tiết
              </button>
            </section>

            <section class="space-y-2 rounded-2xl border border-slate-200 bg-white p-5" data-testid="product-categories">
              <div class="flex items-center justify-between">
                <h3 class="text-sm font-extrabold">Danh mục</h3>
                <button type="button" class="text-xs font-bold text-emerald-700 hover:underline" @click="showCategories = true">Quản lý danh mục</button>
              </div>
              <p v-if="!categories.length" class="text-xs text-slate-500">Chưa có danh mục. Bấm “Quản lý danh mục” để tạo (vd. Giường ngủ, Tủ quần áo).</p>
              <div v-else class="flex flex-wrap gap-1.5">
                <label
                  v-for="c in categories"
                  :key="c.id"
                  class="inline-flex cursor-pointer items-center gap-1.5 rounded-full border px-3 py-1 text-xs font-semibold transition"
                  :class="form.category_ids.includes(c.id) ? 'border-emerald-500 bg-emerald-50 text-emerald-800' : 'border-slate-200 text-slate-600 hover:bg-slate-50'"
                >
                  <input type="checkbox" class="hidden" :checked="form.category_ids.includes(c.id)" @change="toggleFormCategory(c.id)" />
                  {{ c.name }}<span v-if="!c.is_active" class="text-slate-400">(ẩn)</span>
                </label>
              </div>
              <p class="text-[11px] leading-relaxed text-slate-400">Một sản phẩm có thể thuộc nhiều danh mục. Danh mục có trang riêng trên website (/c/…).</p>
            </section>

            <section class="space-y-2 rounded-2xl border border-slate-200 bg-white p-5">
              <h3 class="text-sm font-extrabold">Nguồn hàng</h3>
              <input v-model="form.source_url" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-xs" placeholder="Link sản phẩm gốc (AliExpress, 1688...)" />
              <a v-if="form.source_url" :href="form.source_url" target="_blank" rel="noopener noreferrer" class="inline-flex items-center gap-1 text-xs font-bold text-emerald-700 hover:underline">
                <ExternalLink class="h-3 w-3" /> Mở trang nguồn để nhập hàng
              </a>
              <p class="text-[11px] leading-relaxed text-slate-400">Chỉ bạn thấy mục này; khách hàng không bao giờ thấy giá nhập hay nguồn hàng.</p>
            </section>
          </div>

          <!-- Phân loại: cả bề ngang để bảng biến thể đủ rộng -->
          <section class="space-y-3 rounded-2xl border border-slate-200 bg-white p-5 lg:col-span-3">
            <h3 class="text-sm font-extrabold">Phân loại</h3>
            <ProductVariantsEditor v-model:options="form.options" v-model:variants="form.variants" :media="form.media" :defaults="variantDefaults" />
          </section>
        </div>

        <div class="sticky bottom-0 flex items-center justify-end gap-3 rounded-b-2xl border-t border-slate-200 bg-white px-6 py-3">
          <p v-if="errorMsg" class="mr-auto text-xs font-semibold text-rose-600">{{ errorMsg }}</p>
          <button class="rounded-xl border border-slate-200 px-4 py-2 text-sm font-bold" @click="closeForm">Hủy</button>
          <button class="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-5 py-2 text-sm font-bold text-white disabled:opacity-50" :disabled="saving" @click="save">
            <Loader2 v-if="saving" class="h-4 w-4 animate-spin" /> Lưu
          </button>
        </div>
      </div>
    </div>

    <ProductSheetDialog v-if="showSheet" :site-id="siteId" @close="showSheet = false" @done="load" />
    <ProductImportDialog v-if="showImport" :site-id="siteId" @close="showImport = false" @apply="onImported" />
    <!-- Sản phẩm đã lưu: lưu đánh giá thẳng vào sản phẩm; sản phẩm mới: chỉ chọn, lưu cùng sản phẩm -->
    <ReviewImportDialog
      v-if="showReviewImport && showForm"
      :site-id="siteId"
      :products="editingId ? [{ id: editingId, name: form.name }] : []"
      :default-product-id="editingId || 0"
      :default-url="form.source_url"
      :pick-only="!editingId"
      lock-product
      @close="showReviewImport = false"
      @picked="onReviewsPicked"
      @done="onReviewsSaved"
    />
  </div>
</template>
