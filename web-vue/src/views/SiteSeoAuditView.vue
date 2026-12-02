<script setup lang="ts">
// Kiểm tra SEO toàn website: điểm tổng + việc nên sửa trước + chi tiết từng trang / sản phẩm / danh mục / phần kỹ thuật.
// Kiểm tra bản NHÁP (đang sửa) hoặc bản ĐÃ XUẤT BẢN (Google đang thấy). Có sửa nhanh tiêu đề / mô tả, AI viết giúp, xuất CSV.
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowLeft, Check, Copy, Download, ExternalLink, Loader2, RefreshCw, Search, Sparkles } from 'lucide-vue-next'
import { api } from '../lib/api'
import {
  auditToCsv,
  DESC_MAX,
  fixKind,
  issueTitle,
  scoreBg,
  scoreColor,
  seoAuditApi,
  STATUS_RANK,
  type AuditCheck,
  type AuditEntity,
  type AuditReport,
  type AuditStatus
} from '../lib/seoAudit'
import SeoAuditEntity from '../components/store/SeoAuditEntity.vue'
import SeoCheckRow from '../components/store/SeoCheckRow.vue'
import type { Site } from '../types/store'

type Tab = 'overview' | 'site' | 'pages' | 'products' | 'categories'

const route = useRoute()
const router = useRouter()
const siteId = computed(() => String(route.params.id || ''))

const site = ref<Site | null>(null)
const rep = ref<AuditReport | null>(null)
const loading = ref(true)
const refreshing = ref(false)
const errorMsg = ref('')
const flash = ref('')
const source = ref<'draft' | 'published'>('draft')
const tab = ref<Tab>('overview')
const open = ref<Set<string>>(new Set())
const showPassed = ref(false)
const filter = ref<'all' | 'issues' | 'errors'>('issues')
const q = ref('')
const issueKey = ref('') // "id:v" đang lọc
const prodPage = ref(1)
const PER = 20

let flashTimer: ReturnType<typeof setTimeout> | undefined
function say(msg: string) {
  flash.value = msg
  clearTimeout(flashTimer)
  flashTimer = setTimeout(() => (flash.value = ''), 6000)
}

async function load(initial = false) {
  if (initial) loading.value = true
  else refreshing.value = true
  errorMsg.value = ''
  try {
    rep.value = await seoAuditApi.get(siteId.value, source.value)
  } catch (e: any) {
    errorMsg.value = e?.response?.data?.error || 'Không kiểm tra được SEO. Hãy thử lại.'
  } finally {
    loading.value = false
    refreshing.value = false
  }
}

onMounted(async () => {
  try {
    const { data } = await api.get<{ site: Site }>(`/storefront/sites/${siteId.value}`)
    site.value = data.site
  } catch (e: any) {
    errorMsg.value = e?.response?.data?.error || 'Không tải được website.'
  }
  await load(true)
})
watch(source, () => {
  open.value = new Set()
  void load(true)
})
watch([filter, q, issueKey, tab], () => (prodPage.value = 1))

// ---------------------------------------------------------------- Dữ liệu hiển thị
const entityKey = (e: AuditEntity) => `${e.kind}-${e.id}`
const hasIssue = (e: AuditEntity) => e.checks.some((c) => c.status === 'error' || c.status === 'warn')
const hasError = (e: AuditEntity) => e.checks.some((c) => c.status === 'error')

function visible(list: AuditEntity[]): AuditEntity[] {
  const text = q.value.trim().toLowerCase()
  return list.filter((e) => {
    if (text && !e.name.toLowerCase().includes(text) && !e.path.toLowerCase().includes(text)) return false
    if (issueKey.value && !e.checks.some((c) => `${c.id}:${c.v}` === issueKey.value)) return false
    if (filter.value === 'errors') return hasError(e)
    if (filter.value === 'issues') return hasIssue(e)
    return true
  })
}

const pages = computed(() => visible(rep.value?.pages || []))
const categories = computed(() => visible(rep.value?.categories || []))
const productsAll = computed(() => visible(rep.value?.products || []))
const prodPages = computed(() => Math.max(1, Math.ceil(productsAll.value.length / PER)))
const products = computed(() => productsAll.value.slice((prodPage.value - 1) * PER, prodPage.value * PER))

const badge = (list: AuditEntity[] | undefined) => (list || []).filter(hasIssue).length
const siteIssues = computed(() => (rep.value?.site.checks || []).filter((c) => c.status === 'error' || c.status === 'warn').length)

interface Issue {
  key: string
  title: string
  status: AuditStatus
  count: number
  tab: Tab
  score: number
}
// Việc nên sửa trước: gom cùng một vấn đề ở nhiều trang / sản phẩm; lỗi trước cảnh báo, nhiều và quan trọng trước
const topIssues = computed<Issue[]>(() => {
  const r = rep.value
  if (!r) return []
  const m = new Map<string, Issue>()
  const add = (checks: AuditCheck[], t: Tab) => {
    for (const c of checks) {
      if (c.status !== 'error' && c.status !== 'warn') continue
      const key = `${c.id}:${c.v}`
      const cur = m.get(key) || { key, title: issueTitle(c), status: c.status, count: 0, tab: t, score: 0 }
      cur.count++
      cur.score += c.weight * (c.status === 'error' ? 2 : 1)
      m.set(key, cur)
    }
  }
  add(r.site.checks, 'site')
  for (const e of r.pages) add(e.checks, 'pages')
  for (const e of r.products) add(e.checks, 'products')
  for (const e of r.categories) add(e.checks, 'categories')
  return [...m.values()].sort((a, b) => STATUS_RANK[b.status] - STATUS_RANK[a.status] || b.score - a.score).slice(0, 8)
})

function pickIssue(i: Issue) {
  tab.value = i.tab
  issueKey.value = i.tab === 'site' ? '' : i.key
  filter.value = 'all'
  showPassed.value = false
}
function clearIssue() {
  issueKey.value = ''
}

function toggle(e: AuditEntity) {
  const k = entityKey(e)
  const s = new Set(open.value)
  if (s.has(k)) s.delete(k)
  else s.add(k)
  open.value = s
}

async function onSaved(msg: string) {
  say(msg)
  await load()
}

// ---------------------------------------------------------------- Toàn website
const siteDesc = ref('')
const siteBusy = ref(false)
const siteAiBusy = ref(false)
const siteErr = ref('')
const siteDescCheck = computed(() => rep.value?.site.checks.find((c) => c.id === 'site_desc'))
const homeExcerpt = computed(() => rep.value?.pages.find((p) => p.home)?.excerpt || '')

async function saveSiteSeo(body: { description?: string; noindex?: boolean }, okMsg: string) {
  if (siteBusy.value) return
  siteBusy.value = true
  siteErr.value = ''
  try {
    await seoAuditApi.saveSite(siteId.value, body)
    say(okMsg)
    await load()
  } catch (e: any) {
    siteErr.value = e?.response?.data?.error || 'Không lưu được. Hãy thử lại.'
  } finally {
    siteBusy.value = false
  }
}

async function suggestSiteDesc() {
  if (siteAiBusy.value) return
  siteAiBusy.value = true
  siteErr.value = ''
  try {
    if (!homeExcerpt.value.trim()) {
      siteErr.value = 'Chưa có nội dung ở trang chủ để AI dựa vào. Hãy thêm nội dung trước.'
      return
    }
    const { data } = await api.post<{ description: string }>(
      `/storefront/sites/${siteId.value}/seo/suggest`,
      { title: site.value?.site_title || '', content: homeExcerpt.value, is_home: true },
      { timeout: 120000 }
    )
    if (data.description) siteDesc.value = data.description
  } catch (e: any) {
    siteErr.value = e?.response?.data?.error || 'AI chưa trả lời được. Hãy thử lại.'
  } finally {
    siteAiBusy.value = false
  }
}

const editorLink = computed(() => ({ name: 'site-edit', params: { id: siteId.value }, query: { tab: 'seo' } }))

// ---------------------------------------------------------------- Tiện ích
const copied = ref(false)
async function copySitemap() {
  if (!rep.value?.sitemap_url) return
  try {
    await navigator.clipboard.writeText(rep.value.sitemap_url)
    copied.value = true
    setTimeout(() => (copied.value = false), 2000)
  } catch {
    /* trình duyệt chặn clipboard: bỏ qua */
  }
}

function exportCsv() {
  if (!rep.value) return
  const url = URL.createObjectURL(new Blob([auditToCsv(rep.value)], { type: 'text/csv;charset=utf-8' }))
  const a = document.createElement('a')
  a.href = url
  a.download = `seo-${site.value?.slug || siteId.value}-${source.value}.csv`
  document.body.appendChild(a)
  a.click()
  a.remove()
  URL.revokeObjectURL(url)
}

const C = 2 * Math.PI * 52
const dash = computed(() => `${((rep.value?.score || 0) / 100) * C} ${C}`)
const tabs = computed(() => [
  { key: 'overview' as Tab, label: 'Tổng quan', n: 0 },
  { key: 'site' as Tab, label: 'Toàn website', n: siteIssues.value },
  { key: 'pages' as Tab, label: 'Trang', n: badge(rep.value?.pages) },
  { key: 'products' as Tab, label: 'Sản phẩm', n: badge(rep.value?.products) },
  { key: 'categories' as Tab, label: 'Danh mục', n: badge(rep.value?.categories) }
])
const groups = computed(() => [
  { label: 'Toàn website', score: rep.value?.site.score ?? 0, show: true },
  { label: 'Trang', score: rep.value?.pages_score ?? 0, show: !!rep.value?.pages.length },
  { label: 'Sản phẩm', score: rep.value?.products_score ?? 0, show: !!rep.value?.products.length },
  { label: 'Danh mục', score: rep.value?.categories_score ?? 0, show: !!rep.value?.categories.length }
])
const gradeText = computed(() => {
  switch (rep.value?.grade) {
    case 'A':
      return 'Rất tốt — website đã tối ưu tốt cho Google.'
    case 'B':
      return 'Khá tốt — còn vài chỗ nên sửa.'
    case 'C':
      return 'Trung bình — nên sửa các lỗi bên dưới để lên thứ hạng.'
    default:
      return 'Cần cải thiện nhiều — hãy làm theo danh sách “Nên sửa trước”.'
  }
})
const sel = 'rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-bold text-slate-600'
</script>

<template>
  <div class="min-h-screen bg-slate-50 text-slate-900">
    <div class="mx-auto max-w-5xl space-y-5 px-4 py-8">
      <!-- Đầu trang -->
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="flex items-center gap-3">
          <button class="rounded-xl border border-slate-200 bg-white p-2 hover:bg-slate-100" @click="router.push('/sites')"><ArrowLeft class="h-4 w-4" /></button>
          <div>
            <h1 class="text-xl font-extrabold">Kiểm tra SEO</h1>
            <p class="text-xs text-slate-500" data-i18n="skip">{{ site?.site_title }}</p>
          </div>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <div class="inline-flex overflow-hidden rounded-xl border border-slate-200 bg-white text-xs font-bold" role="group">
            <button class="px-3 py-2" :class="source === 'draft' ? 'bg-indigo-600 text-white' : 'text-slate-600 hover:bg-slate-50'" data-testid="audit-source-draft" @click="source = 'draft'">Bản nháp</button>
            <button class="px-3 py-2" :class="source === 'published' ? 'bg-indigo-600 text-white' : 'text-slate-600 hover:bg-slate-50'" data-testid="audit-source-published" @click="source = 'published'">Đã xuất bản</button>
          </div>
          <button class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-bold text-slate-700 hover:bg-slate-50 disabled:opacity-50" :disabled="loading || refreshing" data-testid="audit-rescan" @click="load()">
            <RefreshCw class="h-3.5 w-3.5" :class="refreshing ? 'animate-spin' : ''" /> Kiểm tra lại
          </button>
          <button class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-bold text-slate-700 hover:bg-slate-50 disabled:opacity-50" :disabled="!rep" data-testid="audit-export" @click="exportCsv">
            <Download class="h-3.5 w-3.5" /> Xuất CSV
          </button>
          <RouterLink :to="editorLink" class="inline-flex items-center gap-1.5 rounded-xl bg-emerald-600 px-3 py-2 text-xs font-bold text-white hover:bg-emerald-700"><ExternalLink class="h-3.5 w-3.5" /> Mở trình chỉnh sửa</RouterLink>
        </div>
      </div>

      <p v-if="errorMsg" class="rounded-xl bg-rose-50 px-4 py-2 text-sm font-semibold text-rose-600" data-testid="audit-page-error">{{ errorMsg }}</p>
      <p v-if="flash" class="rounded-xl bg-emerald-50 px-4 py-2 text-sm font-semibold text-emerald-700" data-testid="audit-flash">{{ flash }}</p>

      <div v-if="loading" class="flex items-center justify-center gap-2 py-24 text-sm text-slate-500"><Loader2 class="h-5 w-5 animate-spin text-emerald-600" /> Đang kiểm tra website...</div>

      <template v-else-if="rep">
        <p class="rounded-xl border border-slate-200 bg-white px-4 py-3 text-xs leading-relaxed text-slate-500">
          <template v-if="source === 'draft'">Đang kiểm tra <strong>bản nháp</strong> bạn đang sửa. Google chỉ thấy bản đã xuất bản — sửa xong nhớ bấm Xuất bản trong trình chỉnh sửa.</template>
          <template v-else>Đang kiểm tra <strong>bản đã xuất bản</strong> — đúng những gì Google và khách đang thấy.</template>
          Sản phẩm và danh mục là dữ liệu sống nên hai bản giống nhau.
        </p>

        <!-- Điểm tổng -->
        <div class="grid gap-4 rounded-2xl border border-slate-200 bg-white p-5 sm:grid-cols-[auto_1fr]" data-testid="audit-summary">
          <div class="flex items-center gap-4">
            <div class="relative h-32 w-32 shrink-0">
              <svg viewBox="0 0 120 120" class="h-full w-full -rotate-90">
                <circle cx="60" cy="60" r="52" fill="none" stroke="#e2e8f0" stroke-width="10" />
                <circle cx="60" cy="60" r="52" fill="none" stroke="currentColor" stroke-width="10" stroke-linecap="round" :stroke-dasharray="dash" :class="scoreColor(rep.score)" />
              </svg>
              <div class="absolute inset-0 flex flex-col items-center justify-center">
                <span class="text-3xl font-extrabold leading-none" :class="scoreColor(rep.score)" data-testid="audit-score">{{ rep.score }}</span>
                <span class="text-[10px] font-bold text-slate-400">/ 100</span>
              </div>
            </div>
          </div>
          <div class="min-w-0 space-y-3">
            <div>
              <div class="text-sm font-extrabold">Hạng <span :class="scoreColor(rep.score)" data-testid="audit-grade">{{ rep.grade }}</span></div>
              <p class="text-xs text-slate-500">{{ gradeText }}</p>
            </div>
            <div class="flex flex-wrap gap-2 text-xs font-extrabold" data-testid="audit-counts">
              <span class="rounded-full bg-rose-50 px-2.5 py-1 text-rose-600">{{ rep.counts.error }} lỗi</span>
              <span class="rounded-full bg-amber-50 px-2.5 py-1 text-amber-700">{{ rep.counts.warn }} cảnh báo</span>
              <span class="rounded-full bg-sky-50 px-2.5 py-1 text-sky-700">{{ rep.counts.info }} gợi ý</span>
              <span class="rounded-full bg-emerald-50 px-2.5 py-1 text-emerald-700">{{ rep.counts.pass }} đạt</span>
            </div>
            <div class="grid grid-cols-2 gap-x-4 gap-y-2 sm:grid-cols-4">
              <template v-for="g in groups" :key="g.label">
                <div v-if="g.show" class="space-y-1">
                  <div class="flex items-center justify-between text-[11px] font-bold text-slate-500"><span>{{ g.label }}</span><span :class="scoreColor(g.score)">{{ g.score }}</span></div>
                  <div class="h-1.5 overflow-hidden rounded-full bg-slate-100"><div class="h-full rounded-full" :class="scoreBg(g.score)" :style="{ width: g.score + '%' }" /></div>
                </div>
              </template>
            </div>
          </div>
        </div>

        <!-- Việc nên sửa trước -->
        <div v-if="topIssues.length" class="space-y-2 rounded-2xl border border-slate-200 bg-white p-5" data-testid="audit-top-issues">
          <h2 class="text-sm font-extrabold">Nên sửa trước</h2>
          <ul class="divide-y divide-slate-100">
            <li v-for="i in topIssues" :key="i.key">
              <button type="button" class="flex w-full items-center gap-3 py-2 text-left hover:bg-slate-50" data-testid="audit-issue" :data-key="i.key" @click="pickIssue(i)">
                <span class="h-2.5 w-2.5 shrink-0 rounded-full" :class="i.status === 'error' ? 'bg-rose-500' : 'bg-amber-500'" />
                <span class="min-w-0 flex-1 truncate text-sm font-semibold text-slate-800">{{ i.title }}</span>
                <span class="shrink-0 rounded-full bg-slate-100 px-2 py-0.5 text-[11px] font-extrabold text-slate-600">{{ i.count }}</span>
                <span class="shrink-0 text-xs font-bold text-indigo-600">Xem →</span>
              </button>
            </li>
          </ul>
        </div>
        <p v-else-if="rep.counts.error + rep.counts.warn === 0" class="rounded-2xl border border-emerald-200 bg-emerald-50 px-5 py-4 text-sm font-semibold text-emerald-800" data-testid="audit-all-good">Không còn lỗi hay cảnh báo nào. Website của bạn đã được tối ưu SEO tốt.</p>

        <!-- Sitemap -->
        <div v-if="rep.sitemap_url" class="flex flex-wrap items-center gap-3 rounded-2xl border border-slate-200 bg-white px-5 py-3 text-xs">
          <div class="min-w-0 flex-1">
            <div class="font-bold text-slate-700">Sơ đồ website (sitemap)</div>
            <div class="truncate font-mono text-slate-500" data-i18n="skip" data-testid="audit-sitemap">{{ rep.sitemap_url }}</div>
          </div>
          <button class="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 px-2.5 py-1.5 font-bold text-slate-700 hover:bg-slate-50" @click="copySitemap">
            <Check v-if="copied" class="h-3.5 w-3.5 text-emerald-600" /><Copy v-else class="h-3.5 w-3.5" /> {{ copied ? 'Đã chép' : 'Chép link' }}
          </button>
          <a href="https://search.google.com/search-console" target="_blank" rel="noopener" class="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-2.5 py-1.5 font-bold text-white hover:bg-indigo-700"><ExternalLink class="h-3.5 w-3.5" /> Gửi cho Google Search Console</a>
        </div>

        <!-- Thẻ -->
        <div class="flex flex-wrap gap-1.5 border-b border-slate-200" role="tablist">
          <button
            v-for="t in tabs"
            :key="t.key"
            role="tab"
            class="-mb-px inline-flex items-center gap-1.5 border-b-2 px-3 py-2 text-sm font-bold"
            :class="tab === t.key ? 'border-indigo-600 text-indigo-700' : 'border-transparent text-slate-500 hover:text-slate-800'"
            :data-testid="`audit-tab-${t.key}`"
            @click="tab = t.key"
          >
            {{ t.label }}
            <span v-if="t.n" class="rounded-full bg-amber-100 px-1.5 text-[10px] font-extrabold text-amber-800">{{ t.n }}</span>
          </button>
        </div>

        <!-- Tổng quan: chú thích cách tính -->
        <div v-if="tab === 'overview'" class="space-y-3 rounded-2xl border border-slate-200 bg-white p-5 text-xs leading-relaxed text-slate-600" data-testid="audit-overview">
          <h2 class="text-sm font-extrabold text-slate-900">Cách tính điểm</h2>
          <p>Mỗi mục kiểm tra có “trọng số”: đạt tính đủ điểm, gợi ý 90%, cảnh báo 50%, lỗi 0%. Điểm tổng = Toàn website 25% + Trang 35% + Sản phẩm 30% + Danh mục 10% (nhóm nào chưa có dữ liệu thì chia lại cho các nhóm còn lại).</p>
          <p>Chúng tôi kiểm tra đúng những gì Google và khách thật sự thấy: tiêu đề và mô tả hiện trên kết quả tìm kiếm, tiêu đề chính (H1), mô tả ảnh, nội dung, liên kết, sơ đồ website, tên miền, đánh giá thật của khách và dữ liệu có cấu trúc.</p>
          <p>Chọn một thẻ ở trên để xem từng trang, sản phẩm, danh mục. Bấm vào một dòng để mở chi tiết và sửa nhanh tiêu đề, mô tả (có AI viết giúp).</p>
          <p v-if="rep.truncated" class="font-semibold text-amber-700">Website có rất nhiều sản phẩm, chỉ kiểm tra 500 sản phẩm đầu tiên.</p>
        </div>

        <!-- Toàn website -->
        <div v-else-if="tab === 'site'" class="space-y-3 rounded-2xl border border-slate-200 bg-white p-5" data-testid="audit-site">
          <ul class="divide-y divide-slate-100">
            <SeoCheckRow v-for="c in rep.site.checks.filter((x) => showPassed || x.status !== 'pass').sort((a, b) => STATUS_RANK[b.status] - STATUS_RANK[a.status])" :key="c.id" :check="c">
              <div v-if="fixKind('site', c) !== 'none'" class="mt-1.5 flex flex-wrap items-center gap-2">
                <button v-if="fixKind('site', c) === 'site_noindex'" class="rounded-lg bg-indigo-600 px-2.5 py-1 text-[11px] font-bold text-white hover:bg-indigo-700 disabled:opacity-50" :disabled="siteBusy" data-testid="audit-unhide-site" @click="saveSiteSeo({ noindex: false }, 'Đã bỏ ẩn website trong bản nháp. Nhớ bấm Xuất bản để áp dụng.')">Cho Google thấy website</button>
                <RouterLink v-else-if="fixKind('site', c) === 'domain'" to="/sites" class="rounded-lg border border-slate-200 px-2.5 py-1 text-[11px] font-bold text-slate-700 hover:bg-slate-50">Mở phần Tên miền</RouterLink>
                <RouterLink v-else-if="fixKind('site', c) === 'editor'" :to="editorLink" class="rounded-lg border border-slate-200 px-2.5 py-1 text-[11px] font-bold text-slate-700 hover:bg-slate-50">Mở trình chỉnh sửa</RouterLink>
              </div>
            </SeoCheckRow>
          </ul>

          <div v-if="siteDescCheck && siteDescCheck.status !== 'pass'" class="space-y-2 rounded-xl border border-indigo-100 bg-indigo-50/40 p-3" data-testid="audit-site-editor">
            <div class="flex items-center justify-between gap-2">
              <span class="text-xs font-extrabold text-indigo-900">Viết mô tả mặc định cho cả website</span>
              <button type="button" class="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-2.5 py-1.5 text-[11px] font-bold text-white hover:bg-indigo-700 disabled:opacity-50" :disabled="siteAiBusy" @click="suggestSiteDesc">
                <Loader2 v-if="siteAiBusy" class="h-3.5 w-3.5 animate-spin" /><Sparkles v-else class="h-3.5 w-3.5" /> AI viết giúp
              </button>
            </div>
            <textarea v-model="siteDesc" rows="3" maxlength="320" placeholder="1–2 câu giới thiệu cửa hàng, có từ khoá chính" class="w-full rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-sm focus:border-indigo-500 focus:outline-none" data-testid="audit-site-desc" />
            <div class="flex items-center justify-between">
              <button type="button" class="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 px-3 py-1.5 text-xs font-bold text-white hover:bg-emerald-700 disabled:opacity-40" :disabled="!siteDesc.trim() || siteBusy" data-testid="audit-site-save" @click="saveSiteSeo({ description: siteDesc.trim() }, 'Đã lưu mô tả mặc định vào bản nháp. Nhớ bấm Xuất bản.')">
                <Loader2 v-if="siteBusy" class="h-3.5 w-3.5 animate-spin" /> Lưu
              </button>
              <span class="text-[11px] font-semibold" :class="[...siteDesc].length > DESC_MAX ? 'text-amber-600' : 'text-slate-400'">{{ [...siteDesc].length }}/{{ DESC_MAX }}</span>
            </div>
          </div>
          <p v-if="siteErr" class="text-[11px] font-semibold text-rose-600">{{ siteErr }}</p>
        </div>

        <!-- Trang / Sản phẩm / Danh mục -->
        <template v-else>
          <div class="flex flex-wrap items-center gap-2">
            <div class="relative min-w-[200px] flex-1">
              <Search class="pointer-events-none absolute left-3 top-2.5 h-4 w-4 text-slate-400" />
              <input v-model="q" class="w-full rounded-xl border border-slate-200 bg-white py-2 pl-9 pr-3 text-sm" placeholder="Tìm theo tên hoặc đường dẫn..." data-testid="audit-search" />
            </div>
            <select v-model="filter" :class="sel" data-testid="audit-filter">
              <option value="issues">Chỉ mục cần sửa</option>
              <option value="errors">Chỉ mục có lỗi</option>
              <option value="all">Tất cả</option>
            </select>
            <label class="inline-flex items-center gap-1.5 text-xs font-bold text-slate-600"><input v-model="showPassed" type="checkbox" data-testid="audit-show-passed" /> Hiện cả mục đã đạt</label>
          </div>
          <p v-if="issueKey" class="flex items-center gap-2 text-xs font-bold text-amber-800">
            <span class="rounded-full bg-amber-100 px-2.5 py-1">Đang lọc theo một vấn đề</span>
            <button class="underline" data-testid="audit-clear-issue" @click="clearIssue">Bỏ lọc</button>
          </p>

          <ul v-if="tab === 'pages'" class="space-y-2.5" data-testid="audit-list-pages">
            <SeoAuditEntity v-for="e in pages" :key="entityKey(e)" :entity="e" :site-id="siteId" :open="open.has(entityKey(e))" :show-passed="showPassed" :editable="source === 'draft'" :highlight="issueKey" @toggle="toggle(e)" @saved="onSaved" />
            <li v-if="!pages.length" class="rounded-2xl border border-dashed border-slate-300 bg-white py-12 text-center text-sm text-slate-500">Không có trang nào khớp bộ lọc.</li>
          </ul>

          <template v-else-if="tab === 'products'">
            <ul class="space-y-2.5" data-testid="audit-list-products">
              <SeoAuditEntity v-for="e in products" :key="entityKey(e)" :entity="e" :site-id="siteId" :open="open.has(entityKey(e))" :show-passed="showPassed" :editable="true" :highlight="issueKey" @toggle="toggle(e)" @saved="onSaved" />
              <li v-if="!products.length" class="rounded-2xl border border-dashed border-slate-300 bg-white py-12 text-center text-sm text-slate-500">Không có sản phẩm nào khớp bộ lọc.</li>
            </ul>
            <div v-if="prodPages > 1" class="flex items-center justify-center gap-3 text-sm">
              <button class="rounded-lg border border-slate-200 bg-white px-3 py-1.5 font-bold disabled:opacity-40" :disabled="prodPage <= 1" @click="prodPage--">← Trước</button>
              <span class="text-slate-500">Trang {{ prodPage }}/{{ prodPages }}</span>
              <button class="rounded-lg border border-slate-200 bg-white px-3 py-1.5 font-bold disabled:opacity-40" :disabled="prodPage >= prodPages" @click="prodPage++">Sau →</button>
            </div>
          </template>

          <ul v-else class="space-y-2.5" data-testid="audit-list-categories">
            <SeoAuditEntity v-for="e in categories" :key="entityKey(e)" :entity="e" :site-id="siteId" :open="open.has(entityKey(e))" :show-passed="showPassed" :editable="false" :highlight="issueKey" @toggle="toggle(e)" @saved="onSaved" />
            <li v-if="!categories.length" class="rounded-2xl border border-dashed border-slate-300 bg-white py-12 text-center text-sm text-slate-500">Không có danh mục nào khớp bộ lọc.</li>
          </ul>
        </template>
      </template>
    </div>
  </div>
</template>
