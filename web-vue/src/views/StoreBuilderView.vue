<script setup lang="ts">
// Trình chỉnh sửa website kéo thả (kiểu Shopify):
// - Cột trái: thư viện section (kéo thả vào trang) / danh sách section / cài đặt chung
// - Giữa: trang thật, click để chọn, gõ chữ trực tiếp, kéo để đổi vị trí
// - Cột phải: cài đặt chi tiết của section đang chọn
import { computed, nextTick, onBeforeUnmount, onMounted, provide, reactive, ref, watch } from 'vue'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import {
  ArrowDown,
  ArrowLeft,
  ArrowUp,
  Copy,
  ExternalLink,
  Eye,
  EyeOff,
  GripVertical,
  LayoutList,
  Loader2,
  Monitor,
  Languages,
  Menu as MenuIcon,
  ShoppingBag as ShopIcon,
  Palette,
  Plus,
  Redo2,
  Search as SearchIcon,
  Smartphone,
  Tablet,
  Trash2,
  Undo2,
  X
} from 'lucide-vue-next'
import { api } from '../lib/api'
import { blockCatalog, blockLabels, newBlock } from '../lib/blockFactory'
import { adminToPublicProduct, sampleProduct } from '../lib/productCtx'
import StoreRenderer from '../components/store/StoreRenderer.vue'
import SectionSettings from '../components/store/SectionSettings.vue'
import TextStylePanel from '../components/store/TextStylePanel.vue'
import ImageField from '../components/store/ImageField.vue'
import type { AdminProduct, BlockType, PublicProduct, Site, SiteTheme, StoreBlock, TextFx } from '../types/store'
import { parseTheme } from '../lib/theme'
import { localizeBlocks, localizeProducts, parseI18n, previewLocale, type SiteI18n } from '../lib/i18n'
import { missingCount, translateRows, translationRows } from '../lib/siteTranslate'
import LanguagePanel from '../components/store/LanguagePanel.vue'
import ThemeTypography from '../components/store/ThemeTypography.vue'
import ThemeGallery from '../components/store/ThemeGallery.vue'
import PageManager from '../components/store/PageManager.vue'
import MenuEditor from '../components/store/MenuEditor.vue'
import ShopPagesPanel from '../components/store/ShopPagesPanel.vue'
import SeoPanel from '../components/store/SeoPanel.vue'
import { localizeMenus, menuPseudoBlocks, parseMenus, type SiteMenu } from '../lib/menus'
import { categoryLinkOptions, categoryPseudoBlocks, type AdminCategory } from '../lib/categories'
import { defaultShopPages, parseShopPages, shopPseudoBlocks, type ShopPages } from '../lib/shopPages'
import { emptySettings, emptySiteSeo, pageText, parsePageSettings, parseSiteSeo, type PageSettings, type SiteSeo } from '../lib/seo'
import {
  composeBlocks,
  isSharedType,
  pageLinkOptions,
  pageMeta,
  pageSubPath,
  parseBlockList,
  splitBlocks,
  type PageTemplate,
  type ServerPage,
  type SitePage
} from '../lib/pages'

const route = useRoute()
const router = useRouter()
const siteId = computed(() => String(route.params.id || ''))

const loading = ref(true)
const saving = ref(false)
const publishing = ref(false)
const errorMsg = ref('')
const toast = ref<{ text: string; undo?: boolean } | null>(null)
let toastTimer: ReturnType<typeof setTimeout> | null = null

const site = ref<Site | null>(null)
// Nhiều trang: `blocks` luôn là trang ĐANG SỬA đã ghép sẵn (dải thông báo + đầu trang ở trên, chân trang ở dưới — dùng chung mọi trang).
// Nội dung riêng của các trang khác giữ ở pageJson (chuỗi JSON) cho tới khi chuyển sang trang đó hoặc lưu nháp.
const pages = ref<SitePage[]>([])
const currentPageId = ref(0)
const pageJson = reactive<Record<number, string>>({})
let savedPage: Record<number, string> = {} // nội dung từng trang ở lần lưu gần nhất (để chỉ gửi trang có thay đổi)
const pageTemplates = ref<PageTemplate[]>([])
const maxPages = ref(30)
const maxProductTemplates = ref(5)
const currentPage = computed(() => pages.value.find((p) => p.id === currentPageId.value) || null)
// Đang sửa MẪU TRANG SẢN PHẨM: canvas vẽ section sản phẩm bằng dữ liệu của một sản phẩm xem thử (thật hoặc mẫu)
const isTemplatePage = computed(() => currentPage.value?.kind === 'product')
const previewProductId = ref(0) // 0 = sản phẩm mẫu
const previewProduct = ref<PublicProduct | null>(null)
const previewProductShown = computed(() => {
  const p = previewProduct.value || sampleProduct()
  return previewing.value ? localizeProducts([p], previewLang.value, i18n.value)[0]! : p
})
// Giai đoạn 2: menu điều hướng quản lý riêng, SEO mặc định của website, cài đặt từng trang (SEO + landing page: ẩn đầu / chân trang)
const menus = ref<SiteMenu[]>([])
const siteSeo = ref<SiteSeo>(emptySiteSeo())
// Giai đoạn 4: cài đặt trang giỏ hàng / cảm ơn / danh mục (đi theo nháp → xuất bản) + danh sách danh mục (dữ liệu sống, chỉ đọc ở đây)
const shop = ref<ShopPages>(defaultShopPages())
const categories = ref<AdminCategory[]>([])
const pageSettings = reactive<Record<number, PageSettings>>({})
let savedSettings: Record<number, string> = {} // cài đặt từng trang ở lần lưu gần nhất
const currentSettings = computed(() => pageSettings[currentPageId.value] ?? emptySettings())
const blocks = ref<StoreBlock[]>([])
// Kiểu chữ toàn trang (font, cỡ H1–P)
const theme = ref<SiteTheme>({})
const products = ref<PublicProduct[]>([])
const selectedId = ref<string | null>(null)
const leftTab = ref<'add' | 'sections' | 'theme' | 'lang' | 'menu' | 'seo' | 'shop'>('sections')

// Bán hàng quốc tế: thị trường + bản dịch (không đưa vào hoàn tác vì có thể rất lớn)
const i18n = ref<SiteI18n>({ markets: [], tr: {} })
const i18nDirty = ref(false)
// Các câu tiếng Việt cần dịch + số câu còn thiếu bản dịch (hiện ở tab "Ngôn ngữ", tự dịch nốt khi xuất bản)
// Bản dịch gắn theo id section: phải xét cả nội dung các trang khác (trang đang sửa đã gồm đầu / chân trang dùng chung)
const otherPageBlocks = computed(() =>
  pages.value.filter((p) => p.id !== currentPageId.value).flatMap((p) => parseBlockList(pageJson[p.id]))
)
const i18nBlocks = computed(() => [
  ...blocks.value,
  ...otherPageBlocks.value,
  ...menuPseudoBlocks(menus.value),
  ...shopPseudoBlocks(shop.value),
  ...categoryPseudoBlocks(categories.value.filter((c) => c.is_active)) // tên + mô tả danh mục đang hiện cũng cần bản dịch
])
const trRows = computed(() => (i18n.value.markets.length ? translationRows(i18nBlocks.value, products.value) : []))
const trMissing = computed(() => (i18n.value.markets.length ? missingCount(i18n.value, trRows.value) : 0))
const publishNote = ref('')
const warnMsg = ref('')
const previewLang = ref('vi')
watch([previewLang, i18n], () => previewLocale(previewLang.value, i18n.value))
const previewing = computed(() => previewLang.value !== 'vi')
const hiddenByLanding = (b: StoreBlock, st: PageSettings) => (st.hide_header && (b.type === 'announcement' || b.type === 'header')) || (st.hide_footer && b.type === 'footer')
// Landing page: canvas không vẽ phần bị ẩn (khách cũng không thấy); `map` đổi chỉ số trên canvas về chỉ số thật trong `blocks`
const canvasView = computed(() => {
  const list = previewing.value ? localizeBlocks(blocks.value, previewLang.value, i18n.value) : blocks.value
  const st = currentSettings.value
  const out: StoreBlock[] = []
  const map: number[] = []
  list.forEach((b, i) => {
    if (hiddenByLanding(b, st)) return
    out.push(b)
    map.push(i)
  })
  return { out, map }
})
const canvasBlocks = computed(() => canvasView.value.out)
const realIdx = (i: number) => canvasView.value.map[i] ?? blocks.value.length
const canvasMenus = computed(() => (previewing.value ? localizeMenus(menus.value, previewLang.value, i18n.value) : menus.value))
// Nội dung riêng của trang đang sửa (không gồm đầu / chân trang) + văn bản của nó, cho tab SEO
const currentPageBlocks = computed(() => splitBlocks(blocks.value).page)
const currentPageText = computed(() => pageText(currentPageBlocks.value))
const pageTextOf = (id: number) => (id === currentPageId.value ? currentPageText.value : pageText(parseBlockList(pageJson[id])))
const canvasProducts = computed(() => (previewing.value ? localizeProducts(products.value, previewLang.value, i18n.value) : products.value))
const device = ref<'desktop' | 'tablet' | 'mobile'>('desktop')

const deviceWidth = computed(() => (device.value === 'mobile' ? '390px' : device.value === 'tablet' ? '768px' : '100%'))
const selectedBlock = computed(() => blocks.value.find((b) => b.id === selectedId.value) || null)
const publicUrl = computed(() => (site.value ? `${window.location.origin}/s/${site.value.slug}` : ''))
// Địa chỉ của trang đang sửa; chỉ mở được khi bản đã xuất bản của trang đó đang hiện
// Mẫu sản phẩm không có địa chỉ riêng: "Xem trang" mở trang của sản phẩm đang xem thử (khi là sản phẩm thật)
const pageUrl = computed(() => (isTemplatePage.value ? `${publicUrl.value}/p/${previewProductId.value}` : currentPage.value ? publicUrl.value + pageSubPath(currentPage.value) : publicUrl.value))
const pageLive = computed(() => !!site.value?.is_published && (isTemplatePage.value ? !!currentPage.value?.published_visible && previewProductId.value > 0 : !currentPage.value || currentPage.value.kind === 'home' || currentPage.value.published_visible))
// Gợi ý trong ô liên kết: trang khác của website (page:<đường-dẫn>)
const pageLinks = computed(() => [...pageLinkOptions(pages.value), ...categoryLinkOptions(categories.value)])

// Section chỉ dùng trong mẫu trang sản phẩm (Thông tin sản phẩm, Mô tả, Sản phẩm liên quan) chỉ hiện khi đang sửa mẫu đó
const catalogItems = computed(() => blockCatalog.filter((m) => !m.scope || isTemplatePage.value))
const catalogGroups = computed(() => {
  const groups: { name: string; items: typeof blockCatalog }[] = []
  for (const m of catalogItems.value) {
    let g = groups.find((x) => x.name === m.group)
    if (!g) groups.push((g = { name: m.group, items: [] }))
    g.items.push(m)
  }
  return groups
})

const colorPresets = ['#059669', '#2563eb', '#7c3aed', '#db2777', '#dc2626', '#ea580c', '#ca8a04', '#0f172a']

function showToast(text: string, undo = false) {
  toast.value = { text, undo }
  if (toastTimer) clearTimeout(toastTimer)
  toastTimer = setTimeout(() => (toast.value = null), undo ? 6000 : 2500)
}

function apiError(err: any, fallback: string) {
  return err?.response?.data?.error || fallback
}

// ---------------------------------------------------------------- Lưu / tải
function snapshot(): string {
  return JSON.stringify({
    t: site.value?.site_title,
    l: site.value?.logo_url,
    c: site.value?.primary_color,
    th: theme.value,
    b: blocks.value
  })
}
// Dấu vết để biết "có thay đổi chưa lưu": không phụ thuộc đang sửa trang nào (chuyển trang không làm đổi), gồm phần dùng chung + MỌI trang
function canonSnap(): string {
  const { shared, page } = splitBlocks(blocks.value)
  return JSON.stringify({
    t: site.value?.site_title,
    l: site.value?.logo_url,
    c: site.value?.primary_color,
    th: theme.value,
    mn: menus.value,
    sx: siteSeo.value,
    shp: shop.value,
    st: pages.value.map((p) => pageSettings[p.id] ?? null),
    sh: shared,
    pg: pages.value.map((p) => (p.id === currentPageId.value ? JSON.stringify(page) : (pageJson[p.id] ?? '[]')))
  })
}
const savedSnapshot = ref('')
const dirty = computed(() => !!site.value && (currentSnap.value !== savedSnapshot.value || i18nDirty.value))
const currentSnap = ref('')

// Menu kiểu cũ (mảng chuỗi) -> {label, link}
function upgradeBlocks(arr: StoreBlock[]) {
  for (const b of arr) {
    if (!b.data) b.data = {}
    if (b.type === 'header' && Array.isArray(b.data.nav_items)) {
      b.data.nav_items = b.data.nav_items.map((x: any) => (typeof x === 'string' ? { label: x, link: '' } : x))
    }
  }
}

// Dựng lại toàn bộ trình chỉnh sửa từ dữ liệu máy chủ (tải lần đầu, sau khi lưu nháp, sau khi xuất bản).
// keepPageId: trang đang sửa được giữ nguyên nếu vẫn còn, không thì về trang chủ.
function applySite(s: Site, serverPages: ServerPage[], keepPageId = 0) {
  site.value = s
  const shared = parseBlockList(s.draft_shared_json)
  upgradeBlocks(shared)
  const next: Record<number, string> = {}
  for (const p of serverPages) {
    const arr = parseBlockList(p.draft_blocks_json)
    upgradeBlocks(arr)
    next[p.id] = JSON.stringify(splitBlocks(arr).page) // phần riêng của trang (đầu / chân trang nằm ở phần dùng chung)
  }
  for (const k of Object.keys(pageJson)) delete pageJson[Number(k)]
  Object.assign(pageJson, next)
  savedPage = { ...next }
  pages.value = [...serverPages].sort((a, b) => a.position - b.position || a.id - b.id).map(pageMeta)
  const home = pages.value.find((p) => p.kind === 'home') || pages.value[0]
  currentPageId.value = pages.value.some((p) => p.id === keepPageId) ? keepPageId : home?.id || 0
  blocks.value = composeBlocks(splitBlocks(shared).shared, parseBlockList(next[currentPageId.value]))
  theme.value = parseTheme(s.draft_theme_json)
  menus.value = parseMenus(s.draft_menus_json)
  siteSeo.value = parseSiteSeo(s.draft_seo_json)
  shop.value = parseShopPages(s.draft_shop_json)
  for (const k of Object.keys(pageSettings)) delete pageSettings[Number(k)]
  savedSettings = {}
  for (const p of serverPages) {
    pageSettings[p.id] = parsePageSettings(p.draft_settings_json)
    savedSettings[p.id] = JSON.stringify(pageSettings[p.id])
  }
  i18n.value = parseI18n(s.draft_i18n_json)
  i18nDirty.value = false
  const snap = canonSnap()
  savedSnapshot.value = snap
  currentSnap.value = snap
}

// Tải sản phẩm xem thử cho mẫu trang sản phẩm (đủ ảnh / video / Màu / Size như khách thấy)
async function loadPreviewProduct(id: number) {
  previewProductId.value = id
  if (!id) {
    previewProduct.value = sampleProduct()
    return
  }
  try {
    const { data } = await api.get<{ product: AdminProduct }>(`/storefront/sites/${siteId.value}/products/${id}`)
    previewProduct.value = adminToPublicProduct(data.product)
  } catch {
    previewProductId.value = 0
    previewProduct.value = sampleProduct()
  }
}
// Vào mẫu sản phẩm lần đầu: chọn sản phẩm thật đầu tiên (không có thì dùng sản phẩm mẫu)
watch(
  [isTemplatePage, products],
  () => {
    if (isTemplatePage.value && !previewProduct.value) void loadPreviewProduct(products.value[0]?.id || 0)
  },
  { immediate: true }
)

async function loadProducts() {
  try {
    const { data } = await api.get<{ products: AdminProduct[] }>(`/storefront/sites/${siteId.value}/products`)
    products.value = (data.products || [])
      .filter((p) => p.is_active)
      .map((p) => ({
        id: p.id,
        name: p.name,
        description: p.description,
        summary: p.summary || '',
        price: p.price,
        compare_price: p.compare_price,
        image_url: p.image_url,
        in_stock: p.stock !== 0,
        tags: (p.tags || '').split(',').map((s) => s.trim()).filter(Boolean),
        options: p.options || [], // để dịch tên phân loại ở tab Ngôn ngữ
        variant_count: p.variant_count || 0,
        price_max: p.price_max || p.price
      }))
  } catch {
    products.value = []
  }
}

// Danh mục: cho gợi ý liên kết category:<id> và bản dịch tên / mô tả (máy chủ cũ chưa có thì bỏ qua)
async function loadCategories() {
  try {
    const { data } = await api.get<{ categories: AdminCategory[] }>(`/storefront/sites/${siteId.value}/categories`)
    categories.value = data.categories || []
  } catch {
    categories.value = []
  }
}

async function load() {
  loading.value = true
  errorMsg.value = ''
  try {
    const { data } = await api.get<{ site: Site; pages?: ServerPage[]; page_templates?: PageTemplate[]; max_pages?: number }>(`/storefront/sites/${siteId.value}`)
    if (!data.pages?.length) throw new Error('outdated-server') // máy chủ chưa hỗ trợ nhiều trang: không mở để tránh ghi đè nhầm
    pageTemplates.value = data.page_templates || []
    maxPages.value = data.max_pages || 30
    maxProductTemplates.value = (data as any).max_product_templates || 5
    applySite(data.site, data.pages)
    resetHistory()
    await loadProducts()
    await loadCategories()
  } catch (err) {
    errorMsg.value = (err as Error)?.message === 'outdated-server' ? 'Máy chủ đang được cập nhật. Hãy tải lại trang sau ít phút.' : apiError(err, 'Không tải được website.')
  } finally {
    loading.value = false
  }
}

// Làm sạch một danh sách section trước khi lưu (bỏ mục menu / mục cam kết trống)
function cleanList(list: StoreBlock[]): StoreBlock[] {
  const copy: StoreBlock[] = JSON.parse(JSON.stringify(list))
  for (const b of copy) {
    if (b.type === 'header' && Array.isArray(b.data.nav_items)) {
      b.data.nav_items = b.data.nav_items.filter((x: any) => String(x?.label || '').trim())
    }
    if (b.type === 'features' && Array.isArray(b.data.items)) {
      b.data.items = b.data.items.map((x: any) => String(x).trim()).filter(Boolean)
    }
  }
  return copy
}

async function saveDraft(silent = false): Promise<boolean> {
  if (!site.value || saving.value) return false
  saving.value = true
  errorMsg.value = ''
  const selected = selectedId.value
  try {
    // Phần dùng chung (thông báo / đầu / chân trang) luôn gửi; chỉ gửi nội dung các trang có thay đổi so với lần lưu trước
    const { shared, page } = splitBlocks(cleanList(blocks.value))
    const changed: { id: number; draft_blocks_json?: string; draft_settings_json?: string }[] = []
    for (const p of pages.value) {
      const isCur = p.id === currentPageId.value
      const raw = isCur ? JSON.stringify(splitBlocks(blocks.value).page) : (pageJson[p.id] ?? '[]')
      const setJson = JSON.stringify(pageSettings[p.id] ?? emptySettings())
      const contentChanged = raw !== savedPage[p.id]
      const settingsChanged = setJson !== savedSettings[p.id]
      if (!contentChanged && !settingsChanged) continue
      const entry: { id: number; draft_blocks_json?: string; draft_settings_json?: string } = { id: p.id }
      if (contentChanged) entry.draft_blocks_json = isCur ? JSON.stringify(page) : JSON.stringify(cleanList(parseBlockList(raw)))
      if (settingsChanged) entry.draft_settings_json = setJson
      changed.push(entry)
    }
    const { data } = await api.put<{ site: Site; pages: ServerPage[] }>(`/storefront/sites/${site.value.id}/draft`, {
      site_title: site.value.site_title,
      logo_url: site.value.logo_url,
      primary_color: site.value.primary_color,
      draft_shared_json: JSON.stringify(shared),
      draft_menus_json: JSON.stringify(menus.value),
      draft_seo_json: JSON.stringify(siteSeo.value),
      draft_shop_json: JSON.stringify(shop.value),
      pages: changed,
      draft_theme_json: JSON.stringify(theme.value),
      draft_i18n_json: JSON.stringify(i18n.value)
    })
    applySite(data.site, data.pages, currentPageId.value)
    resetHistory()
    selectedId.value = blocks.value.some((b) => b.id === selected) ? selected : null
    if (!silent) showToast('Đã lưu bản nháp')
    return true
  } catch (err) {
    errorMsg.value = apiError(err, 'Lưu bản nháp thất bại.')
    return false
  } finally {
    saving.value = false
  }
}

async function publish() {
  if (!site.value) return
  publishing.value = true
  warnMsg.value = ''
  try {
    // Website bán nhiều nước: dịch nốt các câu còn thiếu trước khi xuất bản, để khách không gặp chữ Việt lẫn trong bản tiếng Anh...
    let untranslated = 0
    let reason = ''
    if (i18n.value.markets.length && trMissing.value > 0) {
      try {
        const res = await translateRows({
          siteId: site.value.id,
          i18n: i18n.value,
          rows: trRows.value,
          onI18n: (v) => {
            i18n.value = v
            i18nDirty.value = true
          },
          onProgress: (s) => (publishNote.value = s)
        })
        untranslated = res.failed
        reason = res.reason || ''
      } catch (err) {
        untranslated = trMissing.value
        reason = apiError(err, '')
      } finally {
        publishNote.value = ''
      }
    }
    if (!(await saveDraft(true))) return
    const { data } = await api.post<{ site: Site; pages: ServerPage[] }>(`/storefront/sites/${site.value.id}/publish`)
    const selected = selectedId.value
    applySite(data.site, data.pages, currentPageId.value)
    resetHistory()
    selectedId.value = selected
    if (untranslated) {
      warnMsg.value = `Đã xuất bản, nhưng còn ${untranslated} câu chưa được dịch nên khách vẫn thấy tiếng Việt ở các câu đó${reason ? ` (${reason})` : ''}. Mở tab "Ngôn ngữ" bấm "Dịch bằng AI" rồi xuất bản lại.`
    } else {
      showToast('Đã xuất bản. Khách hàng thấy bản mới ngay.')
    }
  } catch (err) {
    errorMsg.value = apiError(err, 'Xuất bản thất bại.')
  } finally {
    publishing.value = false
  }
}

// ---------------------------------------------------------------- Hoàn tác / làm lại
const undoStack = ref<string[]>([])
const redoStack = ref<string[]>([])
let applyingHistory = false
let historyTimer: ReturnType<typeof setTimeout> | null = null

function resetHistory() {
  undoStack.value = [snapshot()]
  redoStack.value = []
}

function restore(snap: string) {
  applyingHistory = true
  const s = JSON.parse(snap)
  if (site.value) {
    site.value.site_title = s.t
    site.value.logo_url = s.l
    site.value.primary_color = s.c
  }
  theme.value = s.th || {}
  blocks.value = s.b
  if (selectedId.value && !blocks.value.some((b) => b.id === selectedId.value)) selectedId.value = null
  currentSnap.value = canonSnap()
  nextTick(() => (applyingHistory = false))
}

watch(
  [blocks, theme, menus, siteSeo, shop, pageSettings, () => site.value?.site_title, () => site.value?.logo_url, () => site.value?.primary_color],
  () => {
    if (!site.value) return
    currentSnap.value = canonSnap()
    if (applyingHistory) return
    if (historyTimer) clearTimeout(historyTimer)
    historyTimer = setTimeout(() => {
      const snap = snapshot()
      if (undoStack.value[undoStack.value.length - 1] !== snap) {
        undoStack.value.push(snap)
        if (undoStack.value.length > 100) undoStack.value.shift()
        redoStack.value = []
      }
    }, 350)
  },
  { deep: true }
)

function flushHistory() {
  if (!historyTimer) return
  clearTimeout(historyTimer)
  historyTimer = null
  const snap = snapshot()
  if (undoStack.value[undoStack.value.length - 1] !== snap) {
    undoStack.value.push(snap)
    redoStack.value = []
  }
}

function undo() {
  flushHistory()
  if (undoStack.value.length < 2) return
  redoStack.value.push(undoStack.value.pop()!)
  restore(undoStack.value[undoStack.value.length - 1]!)
}

function redo() {
  if (!redoStack.value.length) return
  const snap = redoStack.value.pop()!
  undoStack.value.push(snap)
  restore(snap)
}

// ---------------------------------------------------------------- Nhiều trang
// Đổi trang đang sửa: nội dung riêng của trang cũ cất vào pageJson, phần dùng chung (đầu / chân trang) mang sang trang mới
function switchPage(id: number) {
  if (id === currentPageId.value || !pages.value.some((p) => p.id === id)) return
  const { shared, page } = splitBlocks(blocks.value)
  pageJson[currentPageId.value] = JSON.stringify(page)
  currentPageId.value = id
  blocks.value = composeBlocks(shared, parseBlockList(pageJson[id]))
  selectedId.value = null
  activeText.value = null
  resetHistory() // hoàn tác chỉ trong phạm vi một trang
}

// Mọi thao tác thêm / nhân bản / xoá / đổi tên trang đều lưu nháp trước, để danh sách trang khớp máy chủ
async function ensureSaved(): Promise<boolean> {
  return dirty.value ? await saveDraft(true) : true
}

// Danh sách trang vừa đổi ở máy chủ (đã lưu nháp trước đó nên nội dung các trang đang có không đổi)
function onPagesChanged(server: ServerPage[], selectId?: number) {
  const known = new Set(pages.value.map((p) => p.id))
  const ids = new Set(server.map((p) => p.id))
  if (ids.has(currentPageId.value)) pageJson[currentPageId.value] = JSON.stringify(splitBlocks(blocks.value).page)
  for (const p of server) {
    if (known.has(p.id)) continue
    const arr = parseBlockList(p.draft_blocks_json)
    upgradeBlocks(arr)
    pageJson[p.id] = savedPage[p.id] = JSON.stringify(splitBlocks(arr).page)
    pageSettings[p.id] = parsePageSettings(p.draft_settings_json)
    savedSettings[p.id] = JSON.stringify(pageSettings[p.id])
  }
  for (const id of known) {
    if (ids.has(id)) continue
    delete pageJson[id]
    delete savedPage[id]
    delete pageSettings[id]
    delete savedSettings[id]
  }
  const gone = !ids.has(currentPageId.value)
  const shared = splitBlocks(blocks.value).shared
  pages.value = [...server].sort((a, b) => a.position - b.position || a.id - b.id).map(pageMeta)
  if (gone) {
    // trang đang sửa vừa bị xoá → về trang chủ
    const home = pages.value.find((p) => p.kind === 'home') || pages.value[0]
    if (home) {
      currentPageId.value = home.id
      blocks.value = composeBlocks(shared, parseBlockList(pageJson[home.id]))
      selectedId.value = null
      activeText.value = null
      resetHistory()
    }
  }
  if (selectId) switchPage(selectId)
  const snap = canonSnap() // đã lưu nháp trước thao tác nên cấu trúc mới không tính là "chưa lưu"
  savedSnapshot.value = snap
  currentSnap.value = snap
}

// Đầu trang, chân trang, dải thông báo dùng chung cho mọi trang: luôn nằm cố định ở trên / dưới cùng, mỗi loại chỉ có một
function normalizeLayout(announce = false) {
  const { shared, page } = splitBlocks(blocks.value)
  const next = composeBlocks(shared, page)
  if (next.length === blocks.value.length && next.every((b, i) => b === blocks.value[i])) return
  blocks.value = next
  if (announce) showToast('Đầu trang, dải thông báo và chân trang luôn nằm cố định ở trên cùng / dưới cùng')
}

// ---------------------------------------------------------------- Thao tác section
function insertBlock(type: BlockType, index: number) {
  if (type === 'product_main' && blocks.value.some((x) => x.type === 'product_main')) {
    const ex = blocks.value.find((x) => x.type === 'product_main')!
    showToast('Mẫu chỉ có một section Thông tin sản phẩm. Đã chọn mục hiện có.')
    selectedId.value = ex.id
    nextTick(() => scrollToBlock(ex.id))
    return
  }
  if (isSharedType(type)) {
    const existing = blocks.value.find((x) => x.type === type)
    if (existing) {
      showToast('Website chỉ có một đầu trang, một chân trang và một dải thông báo (dùng chung cho mọi trang). Đã chọn mục hiện có.')
      selectedId.value = existing.id
      nextTick(() => scrollToBlock(existing.id))
      return
    }
  }
  const b = newBlock(type)
  blocks.value.splice(Math.max(0, Math.min(index, blocks.value.length)), 0, b)
  normalizeLayout()
  selectedId.value = b.id
  nextTick(() => scrollToBlock(b.id))
}

function scrollToBlock(id: string) {
  const el = document.querySelector(`[data-block-id="${id}"]`)
  el?.scrollIntoView({ behavior: 'smooth', block: 'center' })
}

function selectBlock(id: string | null) {
  selectedId.value = id
  if (activeText.value && activeText.value.block !== id) activeText.value = null
}

// Bấm vào một đoạn chữ trên trang -> mở bảng "Kiểu chữ" cho đoạn đó
const activeText = ref<{ block: string; key: string; baseTag: string } | null>(null)
provide('ppTextFocus', (fx: TextFx, baseTag: string) => {
  selectedId.value = fx.block
  activeText.value = { block: fx.block, key: fx.key, baseTag }
})
// Nội dung hiện tại của đoạn chữ đang chọn (để xem trước code)
const activeTextValue = computed(() => {
  const t = activeText.value
  const b = t && blocks.value.find((x) => x.id === t.block)
  if (!t || !b) return ''
  let v: any = b.data
  for (const k of t.key.split('.')) v = v?.[/^\d+$/.test(k) ? Number(k) : k]
  if (v && typeof v === 'object') v = v.label
  return v === undefined || v === null ? '' : String(v)
})

function selectFromList(id: string) {
  selectedId.value = id
  scrollToBlock(id)
}

function onSectionAction(kind: 'up' | 'down' | 'duplicate' | 'hide' | 'delete', index: number) {
  const arr = blocks.value
  const b = arr[index]
  if (!b) return
  switch (kind) {
    case 'up':
    case 'down': {
      const j = kind === 'up' ? index - 1 : index + 1
      if (j < 0 || j >= arr.length) return
      ;[arr[index], arr[j]] = [arr[j]!, arr[index]!]
      normalizeLayout(true)
      nextTick(() => scrollToBlock(b.id))
      break
    }
    case 'duplicate': {
      if (b.type === 'product_main') {
        showToast('Mẫu chỉ có một section Thông tin sản phẩm.')
        return
      }
      if (isSharedType(b.type)) {
        showToast('Đầu trang, chân trang và dải thông báo chỉ có một bản, dùng chung cho mọi trang.')
        return
      }
      const copy: StoreBlock = JSON.parse(JSON.stringify(b))
      copy.id = `${b.type}-${Date.now().toString(36)}${Math.random().toString(36).slice(2, 7)}`
      arr.splice(index + 1, 0, copy)
      selectedId.value = copy.id
      break
    }
    case 'hide':
      b.enabled = !b.enabled
      showToast(b.enabled ? 'Đã hiện section' : 'Đã ẩn section (khách sẽ không thấy)')
      break
    case 'delete':
      if (b.type === 'product_main') {
        showToast('Mẫu trang sản phẩm cần có section Thông tin sản phẩm (ảnh, giá, nút mua). Bạn có thể ẩn hoặc đổi cài đặt của nó.')
        return
      }
      arr.splice(index, 1)
      if (selectedId.value === b.id) selectedId.value = null
      if (isSharedType(b.type)) showToast('Đã xoá khỏi tất cả các trang', true)
      else showToast(`Đã xoá "${blockLabels[b.type] || b.type}"`, true)
      break
  }
}

// Sửa chữ trực tiếp trên trang
function onInlineEdit(id: string, path: (string | number)[], value: unknown) {
  const b = blocks.value.find((x) => x.id === id)
  if (!b) return
  let target: any = b.data
  for (let i = 0; i < path.length - 1; i++) {
    const k = path[i]!
    if (target[k] === undefined || target[k] === null) target[k] = typeof path[i + 1] === 'number' ? [] : {}
    if (typeof target[k] === 'string' && i === path.length - 2) target[k] = { label: target[k] }
    target = target[k]
  }
  target[path[path.length - 1]!] = value
}

// ---------------------------------------------------------------- Kéo thả
type DragPayload = { kind: 'new'; type: BlockType } | { kind: 'move'; index: number }
const drag = ref<DragPayload | null>(null)
const dragActive = computed(() => drag.value !== null)

// Hình "ma" đi theo chuột khi kéo: một thẻ nhỏ ghi tên section (kéo nguyên ảnh của một section dài cả nghìn px thì che hết trang, rất khó nhìn)
function setPillDragImage(e: DragEvent, label: string) {
  if (!e.dataTransfer) return
  const pill = document.createElement('div')
  pill.textContent = `⋮⋮  ${label}`
  pill.style.cssText =
    'position:fixed;top:-300px;left:-300px;padding:8px 14px;border-radius:12px;background:#4f46e5;color:#fff;font:700 13px system-ui,sans-serif;box-shadow:0 8px 24px rgba(79,70,229,.45);white-space:nowrap'
  document.body.appendChild(pill)
  e.dataTransfer.setDragImage(pill, 18, 18)
  setTimeout(() => pill.remove(), 0)
}

function startNewDrag(type: BlockType, e: DragEvent) {
  drag.value = { kind: 'new', type }
  e.dataTransfer?.setData('text/plain', 'pp-section')
  if (e.dataTransfer) e.dataTransfer.effectAllowed = 'copyMove'
  setPillDragImage(e, blockLabels[type] || type)
}

function startMoveDrag(index: number, e: DragEvent) {
  drag.value = { kind: 'move', index }
  e.dataTransfer?.setData('text/plain', 'pp-section')
  if (e.dataTransfer) e.dataTransfer.effectAllowed = 'move'
  const b = blocks.value[index]
  setPillDragImage(e, b ? blockLabels[b.type] || b.type : '')
}

function endDrag() {
  drag.value = null
  listDropIndex.value = null
  canvasDrop.value = null
}

// ---------------------------------------------------------------- Kéo bằng ngón tay / bút (màn hình cảm ứng)
// Kéo thả HTML5 không chạy trên cảm ứng (iPad, điện thoại) nên tự xử lý bằng pointer events: bấm giữ rồi kéo.
//   - Tay cầm ⋮⋮: kéo gần như ngay (tay cầm đã khoá cuộn bằng touch-action: none).
//   - Cả hàng section / thẻ trong thư viện: bấm giữ ~0,3 giây mới kéo, để vuốt nhanh vẫn cuộn danh sách được.
// Vị trí thả hiện bằng cùng vạch xanh như khi kéo bằng chuột; kéo gần mép khung thì tự cuộn.
const touchGhost = ref<{ x: number; y: number; label: string } | null>(null)
const canvasDrop = ref<{ id: string; after: boolean } | null>(null) // vị trí thả trên trang (section + phía trên / dưới nó)
const justDragged = ref(false) // vừa kéo xong: bỏ qua cú "bấm" ngay sau đó (không để thẻ thư viện tự thêm section)
interface TouchDrag {
  payload: DragPayload
  label: string
  eager: boolean
  startX: number
  startY: number
  x: number
  y: number
  id: number
  active: boolean
  timer: number
}
let touch: TouchDrag | null = null
let scrollRaf = 0

function onDragPointerDown(e: PointerEvent, payload: DragPayload, label: string, holdMs = 300, eager = false) {
  if (e.pointerType === 'mouse' || !e.isPrimary || touch) return // chuột dùng kéo thả HTML5; tay cầm xử lý trước rồi sự kiện nổi lên hàng: bỏ qua lần hai
  touch = { payload, label, eager, startX: e.clientX, startY: e.clientY, x: e.clientX, y: e.clientY, id: e.pointerId, active: false, timer: window.setTimeout(startTouchDrag, holdMs) }
  window.addEventListener('pointermove', onTouchMove)
  window.addEventListener('pointerup', onTouchEnd)
  window.addEventListener('pointercancel', onTouchCancel)
}

function startTouchDrag() {
  if (!touch || touch.active) return
  clearTimeout(touch.timer)
  touch.active = true
  drag.value = touch.payload
  touchGhost.value = { x: touch.x, y: touch.y, label: touch.label }
  navigator.vibrate?.(12)
  updateTouchTarget()
  scrollRaf = requestAnimationFrame(autoScrollTick)
}

function onTouchMove(e: PointerEvent) {
  if (!touch || e.pointerId !== touch.id) return
  touch.x = e.clientX
  touch.y = e.clientY
  if (!touch.active) {
    const moved = Math.hypot(e.clientX - touch.startX, e.clientY - touch.startY)
    if (touch.eager && moved > 6) startTouchDrag() // tay cầm: kéo là bắt đầu luôn
    else if (moved > 10) cleanupTouch() // chưa giữ đủ lâu mà ngón tay đã trượt = đang cuộn trang, không phải kéo
    return
  }
  touchGhost.value = { x: e.clientX, y: e.clientY, label: touch.label }
  updateTouchTarget()
}

// Tính chỗ thả dưới ngón tay: trong danh sách ở cột trái (theo từng hàng) hoặc trên trang (theo từng section)
function updateTouchTarget() {
  if (!touch) return
  const el = document.elementFromPoint(touch.x, touch.y) as HTMLElement | null
  let list: number | null = null
  let canvas: { id: string; after: boolean } | null = null
  const listEl = document.querySelector('[data-list-area]') as HTMLElement | null
  if (el && listEl && listEl.contains(el)) {
    // Gần hàng nào nhất theo chiều dọc (cả khe giữa các hàng và vùng dưới hàng cuối)
    const rows = Array.from(listEl.querySelectorAll<HTMLElement>('[data-list-row]'))
    list = rows.length
    for (const r of rows) {
      const box = r.getBoundingClientRect()
      if (touch.y < box.top + box.height / 2) {
        list = Number(r.dataset.listRow)
        break
      }
    }
  } else if (el?.closest('[data-canvas-area]')) {
    const sec = el.closest('[data-pp-sec]') as HTMLElement | null
    if (sec?.dataset.ppSec) {
      const box = sec.getBoundingClientRect()
      canvas = { id: sec.dataset.ppSec, after: touch.y >= box.top + box.height / 2 }
    } else if (!blocks.value.length) {
      canvas = { id: '__empty__', after: false }
    }
  }
  listDropIndex.value = list
  canvasDrop.value = canvas
}

function autoScrollTick() {
  if (!touch?.active) return
  const sc = (document.elementFromPoint(touch.x, touch.y) as HTMLElement | null)?.closest('[data-scroll]') as HTMLElement | null
  if (sc) {
    const box = sc.getBoundingClientRect()
    const edge = 56
    let dy = 0
    if (touch.y < box.top + edge) dy = -Math.ceil((box.top + edge - touch.y) / 4)
    else if (touch.y > box.bottom - edge) dy = Math.ceil((touch.y - (box.bottom - edge)) / 4)
    if (dy) {
      sc.scrollTop += Math.max(-18, Math.min(18, dy))
      updateTouchTarget()
    }
  }
  scrollRaf = requestAnimationFrame(autoScrollTick)
}

function onTouchEnd(e: PointerEvent) {
  if (!touch || e.pointerId !== touch.id) return
  const wasActive = touch.active
  if (wasActive) {
    let index: number | null = null
    if (listDropIndex.value !== null) index = listDropIndex.value
    else if (canvasDrop.value) {
      if (canvasDrop.value.id === '__empty__') index = 0
      else {
        const r = blocks.value.findIndex((b) => b.id === canvasDrop.value!.id)
        if (r >= 0) index = canvasDrop.value.after ? r + 1 : r
      }
    }
    if (index !== null) dropAt(index)
    else endDrag() // thả ra ngoài: huỷ
    justDragged.value = true
    setTimeout(() => (justDragged.value = false), 400)
  }
  cleanupTouch()
}

function onTouchCancel(e: PointerEvent) {
  if (!touch || e.pointerId !== touch.id) return
  if (touch.active) endDrag()
  cleanupTouch()
}

function cleanupTouch() {
  if (touch) clearTimeout(touch.timer)
  touch = null
  cancelAnimationFrame(scrollRaf)
  touchGhost.value = null
  canvasDrop.value = null
  window.removeEventListener('pointermove', onTouchMove)
  window.removeEventListener('pointerup', onTouchEnd)
  window.removeEventListener('pointercancel', onTouchCancel)
}

// Đang kéo bằng cảm ứng thì không cho trang cuộn theo ngón tay, và không hiện menu chuột phải / chọn chữ khi giữ
function onDocTouchMove(e: TouchEvent) {
  if (touch?.active && e.cancelable) e.preventDefault()
}
function onDocContextMenu(e: Event) {
  if (touch) e.preventDefault()
}

const sectionLabelAt = (i: number) => {
  const b = blocks.value[i]
  return b ? blockLabels[b.type] || b.type : ''
}

function onCatalogClick(type: BlockType) {
  if (justDragged.value) return
  insertBlock(type, blocks.value.length)
}

function dropAt(index: number) {
  const p = drag.value
  endDrag()
  if (!p) return
  if (p.kind === 'new') {
    insertBlock(p.type, index)
    return
  }
  const from = p.index
  let to = index
  if (to > from) to--
  if (to === from) return
  const [item] = blocks.value.splice(from, 1)
  if (item) {
    blocks.value.splice(to, 0, item)
    normalizeLayout(true)
    selectedId.value = item.id
  }
}

// Danh sách section ở cột trái cũng kéo thả được
const listDropIndex = ref<number | null>(null)
function onListDragOver(i: number, e: DragEvent) {
  if (!drag.value) return
  e.preventDefault()
  const rect = (e.currentTarget as HTMLElement).getBoundingClientRect()
  listDropIndex.value = e.clientY < rect.top + rect.height / 2 ? i : i + 1
}
function onListDrop() {
  if (listDropIndex.value !== null) dropAt(listDropIndex.value)
}

// ---------------------------------------------------------------- Cửa sổ chọn section
const pickerAt = ref<number | null>(null)
function openPicker(index: number) {
  pickerAt.value = index
}
function pickType(type: BlockType) {
  const at = pickerAt.value ?? blocks.value.length
  pickerAt.value = null
  insertBlock(type, at)
}

// ---------------------------------------------------------------- Phím tắt & rời trang
function isTyping(t: EventTarget | null) {
  const el = t as HTMLElement | null
  return !!el && (el.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName))
}

function onKeydown(e: KeyboardEvent) {
  const mod = e.ctrlKey || e.metaKey
  if (mod && e.key.toLowerCase() === 's') {
    e.preventDefault()
    saveDraft()
    return
  }
  if (isTyping(e.target)) return
  if (mod && e.key.toLowerCase() === 'z' && !e.shiftKey) {
    e.preventDefault()
    undo()
  } else if (mod && (e.key.toLowerCase() === 'y' || (e.key.toLowerCase() === 'z' && e.shiftKey))) {
    e.preventDefault()
    redo()
  } else if (e.altKey && (e.key === 'ArrowUp' || e.key === 'ArrowDown') && selectedId.value) {
    // Alt + ↑ / ↓: đổi vị trí section đang chọn (không cần kéo chuột)
    const i = blocks.value.findIndex((b) => b.id === selectedId.value)
    if (i >= 0) {
      e.preventDefault()
      onSectionAction(e.key === 'ArrowUp' ? 'up' : 'down', i)
    }
  } else if (e.key === 'Escape') {
    if (touch?.active) {
      endDrag() // Esc khi đang kéo bằng cảm ứng / bút: huỷ
      cleanupTouch()
    } else selectedId.value = null
  }
}

function onBeforeUnload(e: BeforeUnloadEvent) {
  if (dirty.value) {
    e.preventDefault()
    e.returnValue = ''
  }
}

onBeforeRouteLeave(() => {
  if (dirty.value && !window.confirm('Bạn có thay đổi chưa lưu. Rời trang và bỏ các thay đổi?')) return false
})

// Mở thẳng trang chi tiết sản phẩm (từ trang Quản lý sản phẩm: ?page=product&preview=<id>): chọn mẫu mặc định,
// website chưa có mẫu thì tạo mẫu "Mẫu sản phẩm" (giống bố cục có sẵn) để kéo thả ngay
const pageMgr = ref<InstanceType<typeof PageManager> | null>(null)
async function openProductPage(previewId = 0) {
  const tpl = pages.value.find((p) => p.kind === 'product')
  if (tpl) switchPage(tpl.id)
  else await pageMgr.value?.createProductPage()
  if (previewId && products.value.some((p) => p.id === previewId)) await loadPreviewProduct(previewId)
}

onMounted(async () => {
  window.addEventListener('keydown', onKeydown)
  window.addEventListener('beforeunload', onBeforeUnload)
  document.addEventListener('touchmove', onDocTouchMove, { passive: false }) // phải không-passive thì preventDefault mới chặn được cuộn
  document.addEventListener('contextmenu', onDocContextMenu)
  await load()
  // Từ trang "Kiểm tra SEO": mở thẳng trang cần sửa (?pg=<id trang>) và thẻ SEO (?tab=seo)
  const wantPg = Number(route.query.pg) || 0
  if (wantPg) switchPage(wantPg)
  if (route.query.tab === 'seo') leftTab.value = 'seo'
  if (route.query.page === 'product' && site.value) {
    await nextTick()
    await openProductPage(Number(route.query.preview) || 0)
  }
})
onBeforeUnmount(() => {
  previewLocale('vi', { markets: [], tr: {} })
  window.removeEventListener('keydown', onKeydown)
  window.removeEventListener('beforeunload', onBeforeUnload)
  document.removeEventListener('touchmove', onDocTouchMove)
  document.removeEventListener('contextmenu', onDocContextMenu)
  cleanupTouch()
})

// Chọn section thì tự mở bảng cài đặt; trên trang danh sách thì hiện "Section"
watch(selectedId, (id) => {
  if (id && leftTab.value === 'add') leftTab.value = 'sections'
})
</script>

<template>
  <div class="flex h-screen flex-col bg-slate-100 text-slate-900">
    <!-- Gợi ý cho mọi ô liên kết: các trang khác của website (page:<đường-dẫn>) -->
    <datalist id="pp-page-links">
      <option v-for="o in pageLinks" :key="o.value" :value="o.value">{{ o.label }}</option>
    </datalist>
    <!-- Thẻ đi theo ngón tay khi kéo section bằng cảm ứng -->
    <div
      v-if="touchGhost"
      class="pointer-events-none fixed z-[300] flex -translate-x-1/2 -translate-y-[150%] items-center gap-1.5 rounded-xl bg-indigo-600 px-3.5 py-2 text-[13px] font-bold text-white shadow-2xl"
      :style="{ left: touchGhost.x + 'px', top: touchGhost.y + 'px' }"
      data-testid="touch-ghost"
    >
      <span>⋮⋮</span> <span>{{ touchGhost.label }}</span>
    </div>
    <div v-if="loading" class="flex flex-1 items-center justify-center gap-2 text-sm text-slate-500">
      <Loader2 class="h-5 w-5 animate-spin text-indigo-600" /> Đang tải trình chỉnh sửa...
    </div>

    <div v-else-if="!site" class="mx-auto max-w-lg py-24 text-center">
      <p class="text-sm font-semibold text-rose-600">{{ errorMsg || 'Không tìm thấy website.' }}</p>
      <button class="mt-4 rounded-xl border bg-white px-4 py-2 text-sm font-bold" @click="router.push('/sites')">Về danh sách</button>
    </div>

    <template v-else>
      <!-- ================= Thanh trên cùng ================= -->
      <header class="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-slate-200 bg-white px-3 py-2">
        <div class="flex min-w-0 items-center gap-2">
          <button class="rounded-lg border border-slate-200 p-1.5 hover:bg-slate-100" title="Về danh sách website" @click="router.push('/sites')">
            <ArrowLeft class="h-4 w-4" />
          </button>
          <div class="min-w-0">
            <div class="truncate text-sm font-extrabold">{{ site.site_title }}</div>
            <div class="text-[11px]" :class="dirty ? 'text-amber-600' : 'text-slate-400'">
              {{ saving ? 'Đang lưu...' : dirty ? 'Có thay đổi chưa lưu' : 'Đã lưu' }}
            </div>
          </div>
          <PageManager
            ref="pageMgr"
            :site-id="site.id"
            :site-slug="site.slug"
            :pages="pages"
            :current-id="currentPageId"
            :templates="pageTemplates"
            :max-pages="maxPages"
            :max-product-templates="maxProductTemplates"
            :ensure-saved="ensureSaved"
            @select="switchPage"
            @changed="onPagesChanged"
          />
        </div>

        <div class="flex items-center gap-1 rounded-xl bg-slate-100 p-1">
          <button
            v-for="d in [{ v: 'desktop', i: Monitor, t: 'Máy tính' }, { v: 'tablet', i: Tablet, t: 'Máy tính bảng' }, { v: 'mobile', i: Smartphone, t: 'Điện thoại' }] as const"
            :key="d.v"
            class="rounded-lg p-1.5"
            :class="device === d.v ? 'bg-white text-indigo-700 shadow-sm' : 'text-slate-500 hover:text-slate-800'"
            :title="d.t"
            @click="device = d.v"
          >
            <component :is="d.i" class="h-4 w-4" />
          </button>
        </div>

        <div class="flex items-center gap-1.5">
          <button class="rounded-lg p-1.5 text-slate-600 hover:bg-slate-100 disabled:opacity-30" :disabled="undoStack.length < 2" title="Hoàn tác (Ctrl+Z)" @click="undo">
            <Undo2 class="h-4 w-4" />
          </button>
          <button class="rounded-lg p-1.5 text-slate-600 hover:bg-slate-100 disabled:opacity-30" :disabled="!redoStack.length" title="Làm lại (Ctrl+Y)" @click="redo">
            <Redo2 class="h-4 w-4" />
          </button>
          <a
            v-if="pageLive"
            :href="pageUrl"
            target="_blank"
            rel="noopener"
            class="hidden items-center gap-1 rounded-lg px-2 py-1.5 text-xs font-bold text-slate-600 hover:bg-slate-100 sm:inline-flex"
          >
            Xem trang <ExternalLink class="h-3 w-3" />
          </a>
          <button
            class="rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-bold hover:bg-slate-50 disabled:opacity-50"
            :disabled="saving || publishing || !dirty"
            title="Lưu nháp (Ctrl+S)"
            data-testid="save-draft"
            @click="saveDraft()"
          >
            <Loader2 v-if="saving && !publishing" class="mr-1 inline h-3.5 w-3.5 animate-spin" /> Lưu nháp
          </button>
          <button
            class="rounded-xl bg-indigo-600 px-3.5 py-1.5 text-xs font-bold text-white hover:bg-indigo-700 disabled:opacity-50"
            :disabled="saving || publishing"
            data-testid="publish-btn"
            @click="publish"
          >
            <Loader2 v-if="publishing" class="mr-1 inline h-3.5 w-3.5 animate-spin" /> {{ publishNote ? 'Đang dịch ' + publishNote : 'Xuất bản' }}
          </button>
        </div>
      </header>

      <p v-if="errorMsg" class="flex items-center justify-between gap-2 bg-rose-50 px-4 py-2 text-xs font-semibold text-rose-700">
        {{ errorMsg }} <button class="rounded p-0.5 hover:bg-rose-100" @click="errorMsg = ''"><X class="h-3.5 w-3.5" /></button>
      </p>

      <p v-if="warnMsg" data-testid="publish-warning" class="flex items-center justify-between gap-2 bg-amber-50 px-4 py-2 text-xs font-semibold text-amber-800">
        {{ warnMsg }} <button class="rounded p-0.5 hover:bg-amber-100" @click="warnMsg = ''"><X class="h-3.5 w-3.5" /></button>
      </p>

      <div class="flex min-h-0 flex-1 flex-col lg:flex-row">
        <!-- ================= Cột trái ================= -->
        <aside class="flex max-h-[40vh] w-full shrink-0 flex-col border-b border-slate-200 bg-white lg:max-h-none lg:w-72 lg:border-b-0 lg:border-r">
          <div class="flex shrink-0 border-b border-slate-100 p-1.5">
            <button
              v-for="t in [{ v: 'sections', i: LayoutList, t: 'Section' }, { v: 'add', i: Plus, t: 'Thêm' }, { v: 'theme', i: Palette, t: 'Giao diện' }, { v: 'menu', i: MenuIcon, t: 'Menu' }, { v: 'shop', i: ShopIcon, t: 'Mua hàng' }, { v: 'seo', i: SearchIcon, t: 'SEO' }, { v: 'lang', i: Languages, t: 'Ngôn ngữ' }] as const"
              :key="t.v"
              :data-testid="`left-tab-${t.v}`"
              class="relative flex flex-1 flex-col items-center justify-center gap-0.5 rounded-lg py-1.5 text-[10px] font-bold leading-none"
              :class="leftTab === t.v ? 'bg-indigo-50 text-indigo-700' : 'text-slate-500 hover:bg-slate-50'"
              @click="leftTab = t.v"
            >
              <component :is="t.i" class="h-3.5 w-3.5" /> {{ t.t }}
              <span v-if="t.v === 'lang' && trMissing > 0" data-testid="lang-missing" class="absolute -right-0.5 -top-0.5 rounded-full bg-amber-500 px-1 text-[9px] font-extrabold text-white" :title="trMissing + ' câu chưa dịch'">{{ trMissing > 99 ? '99+' : trMissing }}</span>
            </button>
          </div>

          <div class="min-h-0 flex-1 overflow-y-auto p-3" data-scroll="list">
            <!-- Danh sách section -->
            <template v-if="leftTab === 'sections'">
              <p v-if="!blocks.length" class="rounded-xl border border-dashed border-slate-300 p-4 text-center text-xs text-slate-500">
                Trang trống. Mở tab <b>Thêm</b> và kéo section vào trang.
              </p>
              <div class="space-y-1" data-list-area data-testid="section-list" @drop.prevent="onListDrop">
                <div
                  v-for="(b, i) in blocks"
                  :key="b.id"
                  class="relative"
                  :data-list-row="i"
                  @dragover="onListDragOver(i, $event)"
                >
                  <div v-if="dragActive && listDropIndex === i" class="absolute inset-x-0 -top-[3px] z-10 h-[5px] rounded-full bg-indigo-500 shadow-[0_0_0_3px_rgba(99,102,241,0.25)]" data-testid="list-drop-line" />
                  <!-- Cả hàng kéo được (chuột: kéo thả; cảm ứng: bấm giữ rồi kéo), không chỉ tay cầm ⋮⋮ -->
                  <div
                    class="group flex cursor-grab select-none items-center gap-1.5 rounded-lg border px-2 py-2 text-xs active:cursor-grabbing"
                    :class="[
                      selectedId === b.id ? 'border-indigo-500 bg-indigo-50' : 'border-transparent hover:bg-slate-50',
                      drag?.kind === 'move' && drag.index === i ? 'opacity-40' : '',
                      !b.enabled ? 'text-slate-400' : ''
                    ]"
                    draggable="true"
                    :data-testid="'section-row-' + i"
                    @click="!justDragged && selectFromList(b.id)"
                    @dragstart="startMoveDrag(i, $event)"
                    @dragend="endDrag"
                    @pointerdown="onDragPointerDown($event, { kind: 'move', index: i }, blockLabels[b.type] || b.type, 300)"
                  >
                    <span class="touch-none rounded p-0.5 text-slate-300 group-hover:text-slate-500" title="Kéo để đổi vị trí" @pointerdown="onDragPointerDown($event, { kind: 'move', index: i }, blockLabels[b.type] || b.type, 120, true)">
                      <GripVertical class="h-4 w-4" />
                    </span>
                    <span class="min-w-0 flex-1">
                      <span class="flex items-center gap-1.5">
                        <span class="truncate font-bold">{{ blockLabels[b.type] || b.type }}</span>
                        <span v-if="isSharedType(b.type)" class="shrink-0 rounded bg-indigo-100 px-1 text-[9px] font-extrabold uppercase text-indigo-700" title="Dùng chung cho mọi trang">Chung</span>
                        <span v-if="hiddenByLanding(b, currentSettings)" class="shrink-0 rounded bg-amber-100 px-1 text-[9px] font-extrabold uppercase text-amber-700" title="Trang này là landing page: phần này đang bị ẩn">Ẩn ở trang này</span>
                      </span>
                      <span class="block truncate text-[11px] text-slate-400">{{ b.data.title || b.data.heading || b.data.brand_name || '' }}</span>
                    </span>
                    <!-- Nút thao tác hiện khi rê chuột HOẶC khi hàng đang chọn (màn hình cảm ứng không có "rê chuột") -->
                    <button class="rounded p-1 hover:bg-slate-200 disabled:opacity-20" :class="selectedId === b.id ? 'opacity-100' : 'opacity-0 group-hover:opacity-100'" :disabled="i === 0" title="Lên (Alt + ↑)" :data-testid="'row-up-' + i" @click.stop="onSectionAction('up', i)">
                      <ArrowUp class="h-3.5 w-3.5" />
                    </button>
                    <button class="rounded p-1 hover:bg-slate-200 disabled:opacity-20" :class="selectedId === b.id ? 'opacity-100' : 'opacity-0 group-hover:opacity-100'" :disabled="i === blocks.length - 1" title="Xuống (Alt + ↓)" :data-testid="'row-down-' + i" @click.stop="onSectionAction('down', i)">
                      <ArrowDown class="h-3.5 w-3.5" />
                    </button>
                    <button class="rounded p-1 hover:bg-slate-200" :class="selectedId === b.id ? 'opacity-100' : 'opacity-0 group-hover:opacity-100'" :title="b.enabled ? 'Ẩn' : 'Hiện'" @click.stop="onSectionAction('hide', i)">
                      <component :is="b.enabled ? Eye : EyeOff" class="h-3.5 w-3.5" />
                    </button>
                    <button class="rounded p-1 hover:bg-slate-200" :class="selectedId === b.id ? 'opacity-100' : 'opacity-0 group-hover:opacity-100'" title="Nhân đôi" @click.stop="onSectionAction('duplicate', i)">
                      <Copy class="h-3.5 w-3.5" />
                    </button>
                    <button class="rounded p-1 text-rose-600 hover:bg-rose-50" :class="selectedId === b.id ? 'opacity-100' : 'opacity-0 group-hover:opacity-100'" title="Xoá" @click.stop="onSectionAction('delete', i)">
                      <Trash2 class="h-3.5 w-3.5" />
                    </button>
                  </div>
                  <div v-if="dragActive && listDropIndex === i + 1 && i === blocks.length - 1" class="absolute inset-x-0 -bottom-[3px] z-10 h-[5px] rounded-full bg-indigo-500 shadow-[0_0_0_3px_rgba(99,102,241,0.25)]" data-testid="list-drop-line" />
                </div>
              </div>
              <button
                class="mt-3 flex w-full items-center justify-center gap-1 rounded-xl border border-dashed border-slate-300 py-2 text-xs font-bold text-slate-600 hover:border-indigo-400 hover:text-indigo-700"
                @click="leftTab = 'add'"
              >
                <Plus class="h-3.5 w-3.5" /> Thêm section
              </button>
              <p v-if="blocks.length > 1" class="mt-3 text-[11px] leading-relaxed text-slate-400">Kéo cả hàng để đổi vị trí (iPad / điện thoại: bấm giữ rồi kéo). Hoặc chọn một hàng rồi bấm Alt + ↑ / ↓.</p>
            </template>

            <!-- Thư viện section: kéo thả vào trang -->
            <template v-else-if="leftTab === 'lang'">
              <LanguagePanel v-model:i18n="i18n" v-model:preview="previewLang" :site-id="site.id" :blocks="i18nBlocks" :products="products" @changed="i18nDirty = true" />
            </template>

            <template v-else-if="leftTab === 'menu'">
              <MenuEditor :menus="menus" :pages="pages" />
            </template>

            <template v-else-if="leftTab === 'shop'">
              <ShopPagesPanel :shop="shop" :category-count="categories.length" :manage-href="`/sites/${site.id}/products`" />
            </template>

            <template v-else-if="leftTab === 'seo'">
              <SeoPanel
                v-if="currentPage"
                :key="currentPageId"
                :site-id="site.id"
                :site-title="site.site_title"
                :site-slug="site.slug"
                :has-logo="!!site.logo_url"
                :page="currentPage"
                :settings="currentSettings"
                :site-seo="siteSeo"
                :blocks="currentPageBlocks"
                :pages="pages"
                :all-settings="pageSettings"
                :get-text="pageTextOf"
                :page-text="currentPageText"
              />
            </template>

            <template v-else-if="leftTab === 'add'">
              <p class="mb-2 text-[11px] text-slate-500">Kéo section thả vào vị trí bất kỳ trên trang, hoặc bấm để thêm vào cuối.</p>
              <div v-for="g in catalogGroups" :key="g.name" class="mb-3 space-y-1.5">
                <div class="pt-1 text-[11px] font-extrabold uppercase tracking-wide text-slate-400">{{ g.name }}</div>
                <div
                  v-for="m in g.items"
                  :key="m.type"
                  draggable="true"
                  class="cursor-grab select-none rounded-xl border border-slate-200 bg-white p-2.5 transition hover:border-indigo-400 hover:shadow-sm active:cursor-grabbing"
                  :data-testid="'catalog-' + m.type"
                  @dragstart="startNewDrag(m.type, $event)"
                  @dragend="endDrag"
                  @pointerdown="onDragPointerDown($event, { kind: 'new', type: m.type }, m.label, 300)"
                  @click="onCatalogClick(m.type)"
                >
                  <div class="flex items-center gap-1.5 text-xs font-extrabold">
                    <GripVertical class="h-3.5 w-3.5 text-slate-300" /> {{ m.label }}
                  </div>
                  <div class="mt-0.5 pl-5 text-[11px] text-slate-500">{{ m.desc }}</div>
                </div>
              </div>
            </template>

            <!-- Cài đặt chung -->
            <template v-else>
              <div class="space-y-4">
                <ThemeGallery v-model="theme" v-model:primary="site.primary_color" />
                <label class="block space-y-1 border-t border-slate-100 pt-4">
                  <span class="text-xs font-bold text-slate-600">Tên website</span>
                  <input v-model="site.site_title" class="w-full rounded-lg border border-slate-200 px-2.5 py-1.5 text-sm" />
                </label>
                <ImageField v-model="site.logo_url" :site-id="site.id" label="Logo mặc định" compact />
                <div class="space-y-1.5">
                  <span class="block text-xs font-bold text-slate-600">Màu chủ đạo (nút, giá, nhãn)</span>
                  <div class="flex flex-wrap items-center gap-1.5">
                    <button
                      v-for="c in colorPresets"
                      :key="c"
                      class="h-7 w-7 rounded-full ring-offset-2"
                      :class="site.primary_color?.toLowerCase() === c ? 'ring-2 ring-indigo-500' : ''"
                      :style="{ backgroundColor: c }"
                      :title="c"
                      @click="site.primary_color = c"
                    />
                    <input v-model="site.primary_color" type="color" class="h-7 w-9 rounded border border-slate-200" title="Màu khác" />
                  </div>
                </div>
                <div class="border-t border-slate-100 pt-4">
                  <ThemeTypography v-model="theme" />
                </div>
                <div class="space-y-1 rounded-xl bg-slate-50 p-3 text-xs">
                  <div class="font-bold text-slate-600">Địa chỉ trang</div>
                  <a :href="publicUrl" target="_blank" rel="noopener" class="break-all text-indigo-700 hover:underline">{{ publicUrl }}</a>
                  <div class="text-slate-400">{{ site.is_published ? 'Đang xuất bản' : 'Chưa xuất bản' }}</div>
                </div>
                <router-link
                  :to="{ name: 'site-products', params: { id: site.id } }"
                  class="block rounded-xl border border-slate-200 px-3 py-2 text-center text-xs font-bold text-slate-700 hover:border-indigo-400 hover:text-indigo-700"
                >
                  Quản lý sản phẩm
                </router-link>
                <router-link
                  :to="{ name: 'site-reviews', params: { id: site.id } }"
                  class="block rounded-xl border border-slate-200 px-3 py-2 text-center text-xs font-bold text-slate-700 hover:border-indigo-400 hover:text-indigo-700"
                >
                  Đánh giá sản phẩm
                </router-link>
                <router-link
                  :to="{ name: 'site-orders', params: { id: site.id } }"
                  class="block rounded-xl border border-slate-200 px-3 py-2 text-center text-xs font-bold text-slate-700 hover:border-indigo-400 hover:text-indigo-700"
                >
                  Đơn hàng & thanh toán
                </router-link>
                <router-link
                  :to="{ name: 'site-analytics', params: { id: site.id } }"
                  class="block rounded-xl border border-slate-200 px-3 py-2 text-center text-xs font-bold text-slate-700 hover:border-indigo-400 hover:text-indigo-700"
                >
                  Thống kê & khách đang online
                </router-link>
              </div>
            </template>
          </div>
        </aside>

        <!-- ================= Khung xem trước / chỉnh sửa ================= -->
        <div class="min-h-0 flex-1 overflow-auto p-3 sm:p-5" data-scroll="canvas" data-canvas-area data-testid="canvas-scroll" @click.self="selectBlock(null)">
          <div
            class="mx-auto min-h-full overflow-hidden rounded-xl bg-white shadow-sm ring-1 ring-slate-200 transition-[max-width] duration-300"
            :style="{ maxWidth: deviceWidth === '100%' ? '1200px' : deviceWidth }"
          >
            <div v-if="previewing" class="flex items-center justify-between gap-2 bg-indigo-600 px-4 py-2 text-xs font-semibold text-white">
              <span>Đang xem trước bản dịch — trang chỉ xem, không sửa trực tiếp. Sửa câu dịch ở tab Ngôn ngữ.</span>
              <button type="button" class="shrink-0 rounded-md bg-white/20 px-2 py-1 hover:bg-white/30" @click="previewLang = 'vi'">Về tiếng Việt</button>
            </div>
            <!-- Mẫu sản phẩm: chọn sản phẩm để xem thử bố cục với ảnh / biến thể thật -->
            <div v-if="isTemplatePage" class="flex flex-wrap items-center gap-2 border-b border-slate-200 bg-slate-50 px-4 py-2 text-xs" data-testid="preview-bar">
              <span class="font-bold text-slate-600">Xem thử với:</span>
              <select :value="previewProductId" data-testid="preview-product" class="min-w-0 max-w-[16rem] rounded-lg border border-slate-200 bg-white px-2 py-1 font-semibold" @change="loadPreviewProduct(Number(($event.target as HTMLSelectElement).value))">
                <option :value="0">Sản phẩm mẫu</option>
                <option v-for="p in products" :key="p.id" :value="p.id">{{ p.name }}</option>
              </select>
              <span class="text-slate-400">Bấm chọn Màu / Size để xem thử. Nút mua chỉ hoạt động trên website thật.</span>
            </div>
            <StoreRenderer
              :site-title="site.site_title"
              :primary-color="site.primary_color"
              :theme="theme"
              :logo-url="site.logo_url"
              :blocks="canvasBlocks"
              :products="canvasProducts"
              :site-id="site.id"
              :product="isTemplatePage ? previewProductShown : null"
              :editable="!previewing"
              :selected-id="selectedId"
              :drag-active="dragActive"
              :external-drop="canvasDrop"
              @select="selectBlock"
              @edit="onInlineEdit"
              :menus="canvasMenus"
              @action="(k, i) => onSectionAction(k, realIdx(i))"
              @drop="(i) => dropAt(realIdx(i))"
              @section-dragstart="(i, e) => startMoveDrag(realIdx(i), e)"
              @section-dragend="endDrag"
              @section-pointerdown="(i, e) => onDragPointerDown(e, { kind: 'move', index: realIdx(i) }, sectionLabelAt(realIdx(i)), 120, true)"
              @add-at="(i) => openPicker(realIdx(i))"
            />
          </div>
        </div>

        <!-- ================= Cột phải: cài đặt section ================= -->
        <aside class="w-full shrink-0 overflow-y-auto border-t border-slate-200 bg-white lg:w-80 lg:border-l lg:border-t-0">
          <template v-if="selectedBlock">
            <div class="sticky top-0 z-10 flex items-center justify-between border-b border-slate-100 bg-white px-4 py-3">
              <div>
                <div class="text-sm font-extrabold">{{ blockLabels[selectedBlock.type] || selectedBlock.type }}</div>
                <div class="text-[11px] text-slate-400">Bấm vào chữ trên trang để sửa trực tiếp</div>
              </div>
              <button class="rounded-lg p-1 hover:bg-slate-100" title="Bỏ chọn (Esc)" @click="selectBlock(null)"><X class="h-4 w-4" /></button>
            </div>
            <div class="space-y-4 p-4">
              <p v-if="isSharedType(selectedBlock.type)" data-testid="shared-note" class="rounded-lg bg-indigo-50 px-3 py-2 text-[11px] font-semibold text-indigo-800">
                Phần này dùng chung cho mọi trang của website — sửa một lần, hiện ở tất cả các trang.
              </p>
              <TextStylePanel
                v-if="activeText && activeText.block === selectedBlock.id"
                :key="activeText.key"
                :block="selectedBlock"
                :fx-key="activeText.key"
                :base-tag="activeText.baseTag"
                :text="activeTextValue"
                @close="activeText = null"
              />
              <p v-else class="rounded-lg bg-slate-50 px-3 py-2 text-[11px] text-slate-500">
                Mẹo: bấm vào một dòng chữ trên trang để chỉnh cỡ chữ, màu, thẻ H1/H2… và xem code CSS/HTML.
              </p>
              <SectionSettings :key="selectedBlock.id" :block="selectedBlock" :site-id="site.id" :site-logo="site.logo_url" :site-color="site.primary_color" :products="products" :menus="menus" />
            </div>
          </template>
          <div v-else class="space-y-3 p-5 text-center text-xs text-slate-500">
            <div class="mx-auto flex h-10 w-10 items-center justify-center rounded-full bg-indigo-50 text-indigo-600">
              <LayoutList class="h-5 w-5" />
            </div>
            <p class="font-bold text-slate-700">Chọn một section để chỉnh</p>
            <p>Bấm vào bất kỳ phần nào trên trang. Gõ chữ trực tiếp, kéo tay nắm <GripVertical class="inline h-3 w-3" /> để đổi vị trí.</p>
            <p class="text-[11px] text-slate-400">Phím tắt: Ctrl+S lưu · Ctrl+Z hoàn tác · Ctrl+Y làm lại · Esc bỏ chọn</p>
          </div>
        </aside>
      </div>
    </template>

    <!-- Cửa sổ chọn loại section (khi bấm "+ Thêm" trên trang) -->
    <div v-if="pickerAt !== null" class="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4" @click.self="pickerAt = null">
      <div class="w-full max-w-2xl space-y-4 rounded-2xl bg-white p-5">
        <div class="flex items-center justify-between">
          <h2 class="text-base font-extrabold">Thêm section</h2>
          <button class="rounded-lg p-1 hover:bg-slate-100" @click="pickerAt = null"><X class="h-4 w-4" /></button>
        </div>
        <div class="grid max-h-[60vh] grid-cols-1 gap-2.5 overflow-auto sm:grid-cols-2">
          <button
            v-for="m in catalogItems"
            :key="m.type"
            class="rounded-xl border border-slate-200 p-3 text-left hover:border-indigo-500 hover:bg-indigo-50"
            @click="pickType(m.type)"
          >
            <div class="text-sm font-extrabold">{{ m.label }}</div>
            <div class="mt-0.5 text-xs text-slate-500">{{ m.desc }}</div>
          </button>
        </div>
      </div>
    </div>

    <!-- Thông báo nhỏ -->
    <div
      v-if="toast"
      class="fixed bottom-5 left-1/2 z-[80] flex -translate-x-1/2 items-center gap-3 rounded-xl bg-slate-900 px-4 py-2.5 text-xs font-semibold text-white shadow-xl"
    >
      {{ toast.text }}
      <button v-if="toast.undo" class="font-bold text-indigo-300 hover:text-indigo-200" @click="undo(); toast = null">Hoàn tác</button>
    </div>
  </div>
</template>
