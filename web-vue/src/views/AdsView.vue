<script setup lang="ts">
// Quảng cáo: gộp chiến dịch Facebook, Google và TikTok Ads của mọi tài khoản đã kết nối. Xem số liệu, tạo, bật / tắt, đổi ngân sách, xoá.
// Mỗi tài khoản tải riêng: một tài khoản lỗi không làm mất số liệu của tài khoản khác.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { AlertTriangle, ChevronDown, ChevronRight, Coins, Gauge, Link2, Loader2, Megaphone, Pencil, Plus, RefreshCw, Send, SlidersHorizontal, Trash2 } from 'lucide-vue-next'
import AdsAccountTable from '../components/AdsAccountTable.vue'
import AdsConnectDialog from '../components/AdsConnectDialog.vue'
import AdsAnalysis from '../components/AdsAnalysis.vue'
import AdsAlertDialog from '../components/AdsAlertDialog.vue'
import AdsCurrencyPanel from '../components/AdsCurrencyPanel.vue'
import AdsLimitDialog from '../components/AdsLimitDialog.vue'
import AdsCreateDialog from '../components/AdsCreateDialog.vue'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '../stores/auth.stores'
import {
  adsApi,
  autoRate,
  dayBack,
  hasMetric,
  metricCols,
  metricPresets,
  money,
  platformBadge,
  platformName,
  platforms,
  rateText,
  stateInfo,
  type AdAccount,
  type AdChange,
  type AdCurrency,
  type AdEntity,
  type AdKind,
  type AdMetricCol,
  type AdMetrics,
  type AdPlatform,
  type AdReport
} from '../lib/ads'

const auth = useAuthStore()
const readOnly = computed(() => !!auth.viewing) // admin đang xem như khách

const accounts = ref<AdAccount[]>([])
const reports = reactive<Record<number, { data?: AdReport; error?: string; loading: boolean }>>({})
const changes = ref<AdChange[]>([])
const loading = ref(true)
const errorMsg = ref('')
const flash = ref('')
const showConnect = ref(false)
const showAlert = ref(false)
const showCreate = ref(false)
const showChanges = ref(false)
const open = ref(new Set<string>())
const busy = ref('')

const preset = ref('6')
const from = ref(dayBack(6))
const to = ref(dayBack(0))
const accountFilter = ref('') // '' = mọi tài khoản, hoặc tên nền tảng, hoặc id tài khoản
const stateFilter = ref<'all' | 'on' | 'off'>('all')
const search = ref('')

const inFilter = (a: AdAccount) => !accountFilter.value || accountFilter.value === a.platform || accountFilter.value === String(a.id)

const apiErr = (e: any, fb: string) => e?.response?.data?.error || fb

let flashTimer: ReturnType<typeof setTimeout> | undefined
function say(msg: string) {
  flash.value = msg
  clearTimeout(flashTimer)
  flashTimer = setTimeout(() => (flash.value = ''), 6000)
}

// Đổi ngày liên tục thì chỉ nhận kết quả của lần tải mới nhất
let round = 0
async function loadReports(refresh = false) {
  const mine = ++round
  if (!from.value || !to.value || from.value > to.value) {
    errorMsg.value = 'Khoảng ngày không hợp lệ.'
    return
  }
  errorMsg.value = ''
  await Promise.all(
    accounts.value.map(async (a) => {
      reports[a.id] = { data: refresh ? reports[a.id]?.data : undefined, loading: true }
      try {
        const data = await adsApi.campaigns(a.id, from.value, to.value, refresh)
        if (mine === round) reports[a.id] = { data, loading: false }
      } catch (e) {
        if (mine === round) reports[a.id] = { error: apiErr(e, 'Không tải được số liệu quảng cáo.'), loading: false }
      }
    })
  )
}

async function load() {
  loading.value = true
  try {
    accounts.value = await adsApi.accounts()
    if (accountFilter.value && !accounts.value.some(inFilter)) accountFilter.value = ''
  } catch (e) {
    errorMsg.value = apiErr(e, 'Không tải được danh sách tài khoản quảng cáo.')
    return
  } finally {
    loading.value = false
  }
  await loadReports()
}
// TikTok chuyển khách về đây kèm auth_code sau khi bấm đồng ý: mở sẵn hộp kết nối rồi xoá mã khỏi thanh địa chỉ
const route = useRoute()
const router = useRouter()
const tiktokCode = ref('')
onMounted(() => {
  if (typeof route.query.auth_code === 'string' && !readOnly.value) {
    tiktokCode.value = `?auth_code=${encodeURIComponent(route.query.auth_code)}`
    showConnect.value = true
    void router.replace({ query: {} })
  }
  void load()
  // Tải riêng: nguồn tỉ giá chậm hay lỗi thì trang vẫn hiện, theo tiền của từng tài khoản
  void loadFx()
})

watch(preset, (p) => {
  if (p === 'custom') return
  if (p === 'yesterday') from.value = to.value = dayBack(1)
  else {
    from.value = dayBack(Number(p))
    to.value = dayBack(0)
  }
})
watch([from, to], () => void loadReports())

// ---- Loại tiền để xem. rateOf = 0: giữ nguyên tiền của tài khoản
const fx = ref<AdCurrency>({ currency: '', custom: {}, rates: {}, updated_at: '' })
const fxReady = ref(false)
const showCurrency = ref(false)
let fxLoading: Promise<void> | null = null
function loadFx() {
  fxLoading ??= adsApi
    .currency()
    .then((c) => {
      fx.value = c
      fxReady.value = true
    })
    .catch(() => {})
    .finally(() => (fxLoading = null))
  return fxLoading
}
// Chỉ mở khi đã có cài đặt, nếu không bảng sẽ hiện (và có thể lưu đè) cài đặt trống
async function toggleCurrency() {
  errorMsg.value = ''
  if (!fxReady.value) await loadFx()
  if (!fxReady.value) {
    errorMsg.value = 'Không tải được cài đặt tiền tệ. Hãy thử lại.'
    return
  }
  showCurrency.value = !showCurrency.value
}
function rateOf(cur: string): number {
  const to = fx.value.currency
  if (!to || cur === to) return 0
  return fx.value.custom[cur] || autoRate(fx.value.rates, cur, to)
}
const shownCur = (cur: string) => (rateOf(cur) ? fx.value.currency : cur)
const inShown = (v: number, cur: string) => v * (rateOf(cur) || 1)
const convert = (m: AdMetrics, cur: string): AdMetrics => ({ ...m, spend: inShown(m.spend, cur), value: inShown(m.value, cur) })
const usedCurrencies = computed(() => [...new Set(accounts.value.map((a) => a.currency).filter(Boolean))])
const fxNotes = computed(() =>
  usedCurrencies.value.filter(rateOf).map((cur) => {
    const r = rateOf(cur)
    const to = fx.value.currency
    return { cur, text: r < 1 ? `1 ${to} = ${rateText(1 / r)} ${cur}` : `1 ${cur} = ${rateText(r)} ${to}`, custom: !!fx.value.custom[cur] }
  })
)
const noRate = computed(() => usedCurrencies.value.filter((c) => fx.value.currency && c !== fx.value.currency && !rateOf(c)))
function onCurrency(v: AdCurrency) {
  fx.value = v
  showCurrency.value = false
  say('Đã đổi loại tiền hiển thị.')
}

interface Row {
  key: string
  account: AdAccount
  item: AdEntity
}
const shownAccounts = computed(() => accounts.value.filter(inFilter))
const usedPlatforms = computed(() => platforms.filter((p) => accounts.value.some((a) => a.platform === p.key)))
const rows = computed<Row[]>(() => {
  const q = search.value.trim().toLowerCase()
  return shownAccounts.value
    .flatMap((account) => (reports[account.id]?.data?.campaigns || []).map((item) => ({ key: `${account.id}-${item.id}`, account, item })))
    .filter(({ item }) => (stateFilter.value === 'all' || item.active === (stateFilter.value === 'on')) && (!q || item.name.toLowerCase().includes(q)))
    .sort((a, b) => inShown(b.item.metrics.spend, b.account.currency) - inShown(a.item.metrics.spend, a.account.currency) || Number(b.item.active) - Number(a.item.active))
})
const anyLoading = computed(() => shownAccounts.value.some((a) => reports[a.id]?.loading))
const truncated = computed(() => shownAccounts.value.some((a) => reports[a.id]?.data?.truncated))
const failed = computed(() => shownAccounts.value.filter((a) => reports[a.id]?.error))

// ---- Chỉ số muốn xem: áp cho cả ô tổng lẫn bảng, nhớ trên trình duyệt này theo từng người dùng
const colsKey = `pp_ads_cols_${auth.user?.id ?? ''}`
function savedCols(): string[] {
  try {
    const v = JSON.parse(localStorage.getItem(colsKey) || 'null')
    const ok = Array.isArray(v) ? v.filter((k) => metricCols.some((c) => c.key === k)) : []
    if (ok.length) return ok
  } catch {
    /* dữ liệu hỏng: dùng mặc định */
  }
  return [...metricPresets[0].keys]
}
const picked = ref<string[]>(savedCols())
watch(picked, (v) => {
  try {
    localStorage.setItem(colsKey, JSON.stringify(v))
  } catch {
    /* trình duyệt chặn lưu: vẫn dùng được trong phiên này */
  }
})
const cols = computed(() => metricCols.filter((c) => picked.value.includes(c.key)))
const showCols = ref(false)
const samePreset = (keys: string[]) => keys.length === picked.value.length && keys.every((k) => picked.value.includes(k))

const emptyMetrics = (): AdMetrics => ({ spend: 0, impressions: 0, clicks: 0, messages: 0, conversions: 0, value: 0, link_clicks: 0, leads: 0, carts: 0 })
function addMetrics(to: AdMetrics, m: AdMetrics) {
  for (const k of Object.keys(to) as (keyof AdMetrics)[]) to[k] += m[k] || 0
}
// Không cộng lẫn các loại tiền: mỗi loại tiền (sau quy đổi) một dòng tổng
const totals = computed(() => {
  // Cộng riêng từng nền tảng, để "giá / tin nhắn" không bị tính cả chi phí của nền tảng không có số tin nhắn
  const by = new Map<string, Partial<Record<AdPlatform, AdMetrics>>>()
  for (const a of shownAccounts.value) {
    const raw = reports[a.id]?.data?.totals
    if (!raw) continue
    const t = convert(raw, a.currency)
    const cur = shownCur(a.currency)
    const s = by.get(cur) || {}
    addMetrics((s[a.platform] ??= emptyMetrics()), t)
    by.set(cur, s)
  }
  const sum = (s: Partial<Record<AdPlatform, AdMetrics>>, c: AdMetricCol) => {
    const m = emptyMetrics()
    for (const p of platforms) if (s[p.key] && hasMetric(c, p.key)) addMetrics(m, s[p.key]!)
    return m
  }
  return [...by.entries()].map(([currency, s]) => ({ currency, cards: cols.value.map((c) => ({ label: c.label, value: c.show(sum(s, c), currency) })) }))
})

const accountRows = computed(() =>
  accounts.value.map((account) => {
    const r = reports[account.id]
    return { account, loading: !!r?.loading, error: r?.error || '', running: r?.data?.campaigns.filter((x) => x.active).length ?? 0, metrics: r?.data ? convert(r.data.totals, account.currency) : null, currency: shownCur(account.currency) }
  })
)

function expiry(a: AdAccount): string {
  if (!a.token_expires_at) return ''
  const days = Math.floor((new Date(a.token_expires_at).getTime() - Date.now()) / 86400000)
  if (days < 0) return 'Token đã hết hạn'
  return days <= 10 ? `Token còn ${days} ngày` : ''
}

function toggleOpen(key: string) {
  const s = new Set(open.value)
  if (!s.delete(key)) s.add(key)
  open.value = s
}

// Ghi đè đúng dòng vừa sửa. Giữ số liệu và các nhóm con: máy chủ chỉ trả trạng thái + ngân sách.
function apply(item: AdEntity, now: AdEntity) {
  item.active = now.active
  item.state = now.state
  item.budget = now.budget
  item.budget_kind = now.budget_kind
}

async function toggle(account: AdAccount, item: AdEntity, kind: AdKind) {
  if (busy.value) return
  const on = !item.active
  if (!window.confirm(on ? 'Bật mục này? Quảng cáo có thể bắt đầu tiêu tiền ngay.' : 'Tắt mục này? Quảng cáo sẽ ngừng phân phối.')) return
  busy.value = item.id
  errorMsg.value = ''
  try {
    apply(item, await adsApi.setStatus(account.id, kind, item.id, on))
    say(on ? 'Đã bật.' : 'Đã tắt.')
  } catch (e) {
    errorMsg.value = apiErr(e, 'Không đổi được trạng thái.')
  } finally {
    busy.value = ''
    if (showChanges.value) void loadChanges()
  }
}

// ---- Đổi ngân sách
const editing = ref<{ account: AdAccount; item: AdEntity; kind: AdKind } | null>(null)
const amount = ref<number | null>(null)
const bigWarn = ref(false)
const budgetError = ref('')
function editBudget(account: AdAccount, item: AdEntity, kind: AdKind) {
  editing.value = { account, item, kind }
  amount.value = item.budget
  bigWarn.value = false
  budgetError.value = ''
}
watch(amount, () => (bigWarn.value = false))
async function saveBudget() {
  const e = editing.value
  if (!e || !amount.value || busy.value) return
  busy.value = e.item.id
  budgetError.value = ''
  try {
    apply(e.item, await adsApi.setBudget(e.account.id, e.kind, e.item.id, amount.value, bigWarn.value))
    editing.value = null
    say('Đã đổi ngân sách.')
  } catch (err: any) {
    budgetError.value = apiErr(err, 'Không đổi được ngân sách.')
    bigWarn.value = err?.response?.data?.code === 'confirm_big'
  } finally {
    busy.value = ''
    if (showChanges.value) void loadChanges()
  }
}

// ---- Tạo và xoá
function openCreate() {
  if (accounts.value.length) showCreate.value = true
  else {
    say('Hãy kết nối tài khoản quảng cáo trước khi tạo chiến dịch.')
    showConnect.value = true
  }
}
async function onCreated(a: AdAccount) {
  showCreate.value = false
  stateFilter.value = 'all'
  search.value = ''
  if (!inFilter(a)) accountFilter.value = ''
  say('Đã tạo chiến dịch, đang ở trạng thái tắt. Hãy kiểm tra rồi gạt công tắc để chạy.')
  if (showChanges.value) void loadChanges()
  await loadReports(true)
}
async function removeItem(account: AdAccount, item: AdEntity, kind: AdKind) {
  if (busy.value) return
  if (!window.confirm(`Xoá "${item.name}"? Quảng cáo dừng ngay và không khôi phục được. Nếu chỉ muốn dừng, hãy tắt.`)) return
  busy.value = item.id
  errorMsg.value = ''
  try {
    await adsApi.remove(account.id, kind, item.id)
    say('Đã xoá.')
    void loadReports(true)
  } catch (e) {
    errorMsg.value = apiErr(e, 'Không xoá được.')
  } finally {
    busy.value = ''
    if (showChanges.value) void loadChanges()
  }
}

async function disconnect(a: AdAccount) {
  if (!window.confirm('Gỡ tài khoản này khỏi PagePilot? Quảng cáo trên nền tảng vẫn giữ nguyên.')) return
  try {
    await adsApi.disconnect(a.id)
    await load()
  } catch (e) {
    errorMsg.value = apiErr(e, 'Không gỡ được tài khoản.')
  }
}

// ---- Hạn mức
const limiting = ref<AdAccount | null>(null)
async function onLimit() {
  if (showChanges.value) void loadChanges()
  try {
    accounts.value = await adsApi.accounts()
  } catch {
    /* giữ danh sách cũ */
  }
}
const limitText = (a: AdAccount) =>
  a.limit_error ? 'Chưa canh được hạn mức' : a.limit_level >= 99 ? 'Đã chạm hạn mức' : a.limit_level >= 80 ? 'Sắp chạm hạn mức' : a.limit_amount ? 'Đã đặt hạn mức' : 'Đặt hạn mức'
const limitCls = (a: AdAccount) =>
  a.limit_level >= 99 ? 'bg-rose-50 text-rose-700 hover:bg-rose-100' : a.limit_error || a.limit_level >= 80 ? 'bg-amber-50 text-amber-900 hover:bg-amber-100' : 'text-emerald-700 hover:bg-emerald-50'

function closeConnect() {
  showConnect.value = false
  tiktokCode.value = ''
}
async function onConnected(all: boolean) {
  closeConnect()
  say(all ? 'Đã kết nối tài khoản quảng cáo.' : 'Mới kết nối được một phần. Hãy bấm Kết nối tài khoản để thêm lại các tài khoản còn thiếu.')
  await load()
}

async function loadChanges() {
  try {
    changes.value = await adsApi.changes()
  } catch {
    /* giữ danh sách cũ */
  }
}
function toggleChanges() {
  showChanges.value = !showChanges.value
  if (showChanges.value) void loadChanges()
}
const actionName: Record<AdChange['action'], string> = { budget: 'Ngân sách', status: 'Trạng thái', create: 'Tạo chiến dịch', delete: 'Đã xoá', limit: 'Hạn mức trên Facebook', limit_zero: 'Tính lại số đã tiêu' }
const changeText = (c: AdChange, v: string) => (c.action === 'limit' && v === '0' ? 'Không giới hạn' : c.action !== 'status' ? money(Number(v), c.currency) : v === 'on' ? 'Bật' : 'Tắt')

const sel = 'rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-bold text-slate-600'
const num = 'whitespace-nowrap px-3 py-2.5 text-right tabular-nums'
</script>

<template>
  <div class="min-h-screen bg-slate-50 text-slate-900">
    <div class="mx-auto max-w-7xl space-y-5 px-4 py-8">
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div class="max-w-2xl">
          <h1 class="flex items-center gap-2 text-xl font-extrabold"><Megaphone class="h-6 w-6 text-emerald-600" /> Quảng cáo</h1>
          <p class="mt-1 text-sm text-slate-500">Xem chi phí và kết quả quảng cáo Facebook, Google, TikTok ở một chỗ. Tạo, bật, tắt, xoá và đổi ngân sách ngay tại đây.</p>
        </div>
        <div v-if="!readOnly" class="flex flex-wrap gap-2">
          <button class="inline-flex items-center gap-2 rounded-xl border border-slate-200 bg-white px-4 py-2 text-sm font-bold hover:bg-slate-50" data-testid="alerts" @click="showAlert = true"><Send class="h-4 w-4 text-sky-600" /> Báo cáo Telegram, Zalo</button>
          <button class="inline-flex items-center gap-2 rounded-xl border border-slate-200 bg-white px-4 py-2 text-sm font-bold hover:bg-slate-50" data-testid="connect" @click="showConnect = true"><Link2 class="h-4 w-4" /> Kết nối tài khoản</button>
          <button class="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-4 py-2 text-sm font-bold text-white hover:bg-emerald-700" data-testid="create" @click="openCreate"><Plus class="h-4 w-4" /> Tạo chiến dịch</button>
        </div>
      </div>

      <p v-if="errorMsg" role="alert" class="rounded-xl bg-rose-50 px-4 py-2 text-sm font-semibold text-rose-600" data-testid="ads-error">{{ errorMsg }}</p>
      <p v-if="flash" role="status" class="rounded-xl bg-emerald-50 px-4 py-2 text-sm font-semibold text-emerald-700" data-testid="ads-flash">{{ flash }}</p>

      <div v-if="loading" class="flex items-center justify-center gap-2 py-24 text-sm text-slate-500"><Loader2 class="h-5 w-5 animate-spin text-emerald-600" /> Đang tải...</div>

      <div v-else-if="!accounts.length" class="space-y-3 rounded-2xl border border-dashed border-slate-300 bg-white p-10 text-center" data-testid="ads-empty">
        <div class="text-base font-extrabold">Chưa kết nối tài khoản quảng cáo nào</div>
        <p class="text-sm text-slate-500">Bấm “Kết nối tài khoản” để thêm Facebook Ads, Google Ads hoặc TikTok Ads. Trong hộp thoại có hướng dẫn lấy khoá từng bước.</p>
      </div>

      <template v-else>
        <ul class="flex flex-wrap gap-2" data-testid="account-list">
          <li v-for="a in accounts" :key="a.id" class="flex items-center gap-2 rounded-xl border border-slate-200 bg-white py-1.5 pl-3 pr-1.5 text-xs">
            <span class="rounded-full px-2 py-0.5 text-[10px] font-bold" :class="platformBadge(a.platform)" data-i18n="skip">{{ platformName(a.platform) }}</span>
            <span class="font-bold" data-i18n="skip">{{ a.name }}</span>
            <span v-if="expiry(a)" class="font-bold text-amber-700">{{ expiry(a) }}</span>
            <Loader2 v-if="reports[a.id]?.loading" class="h-3.5 w-3.5 animate-spin text-slate-400" />
            <button v-if="!readOnly" class="inline-flex items-center gap-1 rounded-lg px-2 py-1 font-bold" :class="limitCls(a)" :data-testid="`limit-${a.id}`" @click="limiting = a"><Gauge class="h-3.5 w-3.5" /> <span>{{ limitText(a) }}</span></button>
            <button v-if="!readOnly" class="rounded-lg p-1.5 text-slate-400 hover:bg-rose-50 hover:text-rose-600" title="Gỡ tài khoản" @click="disconnect(a)"><Trash2 class="h-3.5 w-3.5" /></button>
          </li>
        </ul>

        <div class="flex flex-wrap items-center gap-2">
          <select v-model="preset" :class="sel" aria-label="Khoảng ngày" data-testid="preset">
            <option value="0">Hôm nay</option>
            <option value="yesterday">Hôm qua</option>
            <option value="6">7 ngày qua</option>
            <option value="29">30 ngày qua</option>
            <option value="custom">Tuỳ chọn</option>
          </select>
          <template v-if="preset === 'custom'">
            <input v-model.lazy="from" type="date" :max="to" :class="sel" aria-label="Từ ngày" />
            <input v-model.lazy="to" type="date" :min="from" :class="sel" aria-label="Đến ngày" />
          </template>
          <select v-if="accounts.length > 1" v-model="accountFilter" :class="[sel, 'max-w-full sm:max-w-64']" aria-label="Tài khoản" data-testid="account-filter">
            <option value="">Mọi tài khoản</option>
            <optgroup v-for="p in usedPlatforms" :key="p.key" :label="p.name" data-i18n="skip">
              <option v-if="usedPlatforms.length > 1" :value="p.key">{{ p.name }} ({{ accounts.filter((a) => a.platform === p.key).length }})</option>
              <option v-for="a in accounts.filter((x) => x.platform === p.key)" :key="a.id" :value="String(a.id)">{{ a.name }}</option>
            </optgroup>
          </select>
          <select v-model="stateFilter" :class="sel" aria-label="Trạng thái" data-testid="state-filter">
            <option value="all">Mọi trạng thái</option>
            <option value="on">Đang bật</option>
            <option value="off">Đang tắt</option>
          </select>
          <input v-model="search" type="search" placeholder="Tìm chiến dịch" aria-label="Tìm chiến dịch" class="min-w-0 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs" />
          <button class="ml-auto inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-bold hover:bg-slate-50" :aria-expanded="showCurrency" data-testid="currency" @click="toggleCurrency"><Coins class="h-3.5 w-3.5" /> <span>Tiền tệ</span> <span v-if="fx.currency" class="text-emerald-700" data-i18n="skip">{{ fx.currency }}</span></button>
          <button class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-bold hover:bg-slate-50" :aria-expanded="showCols" data-testid="cols" @click="showCols = !showCols"><SlidersHorizontal class="h-3.5 w-3.5" /> Chọn chỉ số</button>
          <button class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-bold hover:bg-slate-50 disabled:opacity-50" :disabled="anyLoading" data-testid="refresh" @click="loadReports(true)"><RefreshCw class="h-3.5 w-3.5" :class="anyLoading && 'animate-spin'" /> Làm mới</button>
        </div>

        <AdsCurrencyPanel v-if="showCurrency" :settings="fx" :used="usedCurrencies" :read-only="readOnly" @close="showCurrency = false" @saved="onCurrency" />

        <div v-if="showCols" class="space-y-3 rounded-2xl border border-slate-200 bg-white p-4" data-testid="cols-panel">
          <div class="flex flex-wrap items-center gap-2">
            <button v-for="p in metricPresets" :key="p.label" type="button" class="rounded-full border px-3 py-1.5 text-xs font-bold" :class="samePreset(p.keys) ? 'border-emerald-500 bg-emerald-50 text-emerald-800' : 'border-slate-200 hover:bg-slate-50'" :data-testid="`preset-${p.keys.length}`" @click="picked = [...p.keys]">{{ p.label }}</button>
            <button type="button" class="ml-auto rounded-xl px-3 py-1.5 text-xs font-bold text-emerald-700 hover:bg-emerald-50" @click="showCols = false">Đóng</button>
          </div>
          <div class="grid grid-cols-1 gap-x-4 gap-y-2 sm:grid-cols-2 lg:grid-cols-3">
            <label v-for="c in metricCols" :key="c.key" class="flex cursor-pointer items-center gap-2 text-sm">
              <input v-model="picked" type="checkbox" :value="c.key" :disabled="picked.length === 1 && picked[0] === c.key" class="h-4 w-4 accent-emerald-600" :data-testid="`col-${c.key}`" />
              <span>{{ c.label }}</span>
              <span v-if="c.only" class="text-xs text-slate-500">{{ c.only.length > 1 ? 'chỉ Facebook, TikTok' : 'chỉ Facebook' }}</span>
            </label>
          </div>
        </div>

        <div v-for="a in failed" :key="a.id" class="flex items-start gap-2 rounded-xl border border-amber-200 bg-amber-50 px-4 py-3 text-xs text-amber-900" data-testid="account-error">
          <AlertTriangle class="mt-0.5 h-3.5 w-3.5 shrink-0" />
          <span><strong data-i18n="skip">{{ a.name }}</strong><br /><span>{{ reports[a.id]?.error }}</span></span>
        </div>
        <p v-if="truncated" class="rounded-xl bg-amber-50 px-4 py-2 text-xs font-semibold text-amber-900">Tài khoản có quá nhiều chiến dịch nên bảng và tổng dưới đây chỉ gồm một phần.</p>

        <p v-if="fxNotes.length" class="flex flex-wrap gap-x-3 gap-y-1 text-xs text-slate-600" data-testid="fx-note">
          <span>Số tiền đã quy đổi:</span>
          <span v-for="n in fxNotes" :key="n.cur"><span class="font-bold tabular-nums" data-i18n="skip">{{ n.text }}</span> <span>{{ n.custom ? '(bạn tự nhập)' : '(tự động)' }}</span></span>
        </p>
        <p v-if="noRate.length" class="rounded-xl bg-amber-50 px-4 py-2 text-xs font-semibold text-amber-900"><span>Chưa có tỉ giá cho các loại tiền sau nên giữ nguyên số tiền gốc:</span> <span data-i18n="skip">{{ noRate.join(', ') }}</span></p>

        <div v-for="t in totals" :key="t.currency" class="grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-6" data-testid="totals">
          <div v-for="k in t.cards" :key="k.label" class="rounded-2xl border border-slate-200 bg-white px-4 py-3">
            <div class="text-xs text-slate-500">{{ k.label }}</div>
            <div class="mt-0.5 text-lg font-extrabold tabular-nums" data-i18n="skip">{{ k.value }}</div>
          </div>
        </div>

        <AdsAccountTable v-if="accounts.length > 1" v-model="accountFilter" :rows="accountRows" :cols="cols" />

        <AdsAnalysis :key="JSON.stringify([fx.currency, fx.custom])" />

        <div class="overflow-x-auto rounded-2xl border border-slate-200 bg-white">
          <table class="w-full text-xs">
            <thead class="border-b border-slate-200 text-slate-500">
              <tr>
                <th class="px-3 py-2.5 text-left font-bold">Bật</th>
                <th class="px-3 py-2.5 text-left font-bold">Chiến dịch</th>
                <th class="px-3 py-2.5 text-right font-bold">Ngân sách</th>
                <th v-for="c in cols" :key="c.key" class="min-w-20 px-3 py-2.5 text-right font-bold">{{ c.label }}</th>
                <th v-if="!readOnly" class="px-2 py-2.5" aria-label="Xoá" />
              </tr>
            </thead>
            <tbody v-for="r in rows" :key="r.key" class="border-b border-slate-100 last:border-0">
              <tr
                v-for="(it, i) in [r.item, ...(open.has(r.key) ? r.item.groups || [] : [])]"
                :key="it.id"
                :class="i > 0 && 'bg-slate-50'"
                :data-testid="`${i ? 'group' : 'campaign'}-${it.id}`"
              >
                <td class="px-3 py-2.5">
                  <button
                    type="button"
                    role="switch"
                    :aria-checked="it.active"
                    :aria-label="it.active ? 'Tắt quảng cáo' : 'Bật quảng cáo'"
                    class="relative h-5 w-9 rounded-full transition disabled:opacity-40"
                    :class="it.active ? 'bg-emerald-500' : 'bg-slate-300'"
                    :disabled="readOnly || !!busy || it.state === 'archived'"
                    data-testid="toggle"
                    @click="toggle(r.account, it, i ? 'group' : 'campaign')"
                  >
                    <span class="absolute top-0.5 h-4 w-4 rounded-full bg-white shadow transition-all" :class="it.active ? 'left-[18px]' : 'left-0.5'" />
                  </button>
                </td>
                <td class="min-w-64 px-3 py-2.5" :class="i > 0 && 'pl-9'">
                  <div class="flex items-start gap-1.5">
                    <button v-if="!i && r.item.groups?.length" class="mt-px rounded p-0.5 text-slate-500 hover:bg-slate-100" :aria-expanded="open.has(r.key)" aria-label="Xem nhóm quảng cáo" data-testid="expand" @click="toggleOpen(r.key)">
                      <component :is="open.has(r.key) ? ChevronDown : ChevronRight" class="h-3.5 w-3.5" />
                    </button>
                    <div class="min-w-0">
                      <div class="break-words text-[13px] font-bold" data-i18n="skip">{{ it.name }}</div>
                      <div class="mt-1 flex flex-wrap items-center gap-1.5">
                        <span class="rounded-full px-2 py-0.5 text-[10px] font-bold" :class="stateInfo(it.state).cls" data-testid="state">{{ stateInfo(it.state).label }}</span>
                        <template v-if="!i">
                          <span class="rounded-full px-2 py-0.5 text-[10px] font-bold" :class="platformBadge(r.account.platform)" data-i18n="skip">{{ platformName(r.account.platform) }}</span>
                          <span v-if="accounts.length > 1" class="text-[11px] text-slate-400" data-i18n="skip">{{ r.account.name }}</span>
                        </template>
                      </div>
                    </div>
                  </div>
                </td>
                <td :class="num" data-testid="budget">
                  <template v-if="it.budget !== null">
                    <button v-if="it.budget_kind === 'daily' && !readOnly && it.state !== 'archived'" class="inline-flex items-center gap-1 rounded-lg px-1.5 py-1 font-bold hover:bg-slate-100" title="Đổi ngân sách" data-testid="edit-budget" @click="editBudget(r.account, it, i ? 'group' : 'campaign')"><span data-i18n="skip">{{ money(it.budget, r.account.currency) }}</span> <Pencil class="h-3 w-3 text-slate-400" /></button>
                    <span v-else class="font-bold" data-i18n="skip">{{ money(it.budget, r.account.currency) }}</span>
                    <div v-if="rateOf(r.account.currency)" class="text-[11px] text-slate-600" data-testid="budget-fx" data-i18n="skip">≈ {{ money(inShown(it.budget, r.account.currency), fx.currency) }}</div>
                    <div class="text-[10px] text-slate-400">{{ it.budget_kind === 'daily' ? 'mỗi ngày' : it.budget_kind === 'shared' ? 'dùng chung, mỗi ngày' : 'tổng' }}</div>
                  </template>
                  <span v-else-if="it.state === 'archived'">—</span>
                  <span v-else class="text-slate-400">{{ i ? 'Theo chiến dịch' : 'Ở nhóm quảng cáo' }}</span>
                </td>
                <td v-for="c in cols" :key="c.key" :class="[num, c.key === 'spend' && 'font-bold']" :data-testid="`cell-${c.key}`" data-i18n="skip">{{ !hasMetric(c, r.account.platform) ? '—' : c.show(convert(it.metrics, r.account.currency), shownCur(r.account.currency)) }}</td>
                <td v-if="!readOnly" class="px-2 py-2.5 text-right">
                  <button v-if="it.state !== 'archived'" class="rounded-lg p-1.5 text-slate-400 hover:bg-rose-50 hover:text-rose-600 disabled:opacity-40" :title="i ? 'Xoá nhóm quảng cáo' : 'Xoá chiến dịch'" :disabled="!!busy" data-testid="delete" @click="removeItem(r.account, it, i ? 'group' : 'campaign')"><Trash2 class="h-3.5 w-3.5" /></button>
                </td>
              </tr>
            </tbody>
          </table>
          <p v-if="!rows.length" class="py-12 text-center text-sm text-slate-500">{{ anyLoading ? 'Đang lấy số liệu từ nền tảng quảng cáo...' : 'Không có chiến dịch nào phù hợp.' }}</p>
        </div>

        <section class="space-y-2">
          <button class="inline-flex items-center gap-1.5 text-sm font-extrabold" :aria-expanded="showChanges" data-testid="show-changes" @click="toggleChanges"><component :is="showChanges ? ChevronDown : ChevronRight" class="h-4 w-4" /> Nhật ký thay đổi</button>
          <template v-if="showChanges">
            <p v-if="!changes.length" class="text-sm text-slate-500">Chưa có thay đổi nào từ PagePilot.</p>
            <ul v-else class="divide-y divide-slate-100 rounded-2xl border border-slate-200 bg-white" data-testid="changes">
              <li v-for="c in changes" :key="c.id" class="px-4 py-2.5 text-xs">
                <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
                  <span class="font-bold" data-i18n="skip">{{ c.target_name }}</span>
                  <span class="text-slate-500">{{ actionName[c.action] }}</span>
                  <template v-if="c.action !== 'create' && c.action !== 'delete'"><span>{{ changeText(c, c.old_value) }}</span><span aria-hidden="true">→</span><span class="font-bold">{{ changeText(c, c.new_value) }}</span></template>
                  <span v-else-if="c.action === 'create'" class="font-bold" data-i18n="skip">{{ money(Number(c.new_value), c.currency) }}</span>
                  <span class="ml-auto text-slate-400" data-i18n="skip">{{ c.user_name }} · {{ new Date(c.created_at).toLocaleString('vi-VN') }}</span>
                </div>
                <p v-if="c.error" class="mt-1 font-semibold text-rose-600" data-i18n="skip">{{ c.error }}</p>
              </li>
            </ul>
          </template>
        </section>
      </template>
    </div>

    <AdsConnectDialog v-if="showConnect" :tiktok-code="tiktokCode" @close="closeConnect" @saved="onConnected" />
    <AdsCreateDialog v-if="showCreate" :accounts="accounts" @close="showCreate = false" @created="onCreated" />
    <AdsLimitDialog v-if="limiting" :account="limiting" @close="limiting = null" @changed="onLimit" />
    <AdsAlertDialog v-if="showAlert" :currencies="[...new Set(['VND', ...accounts.map((a) => a.currency)])]" @close="showAlert = false" />

    <div v-if="editing" class="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/50 p-4" @click.self="editing = null" @keydown.esc="editing = null">
      <form role="dialog" aria-modal="true" aria-label="Đổi ngân sách" class="w-full max-w-sm space-y-4 rounded-2xl bg-white p-5" data-testid="budget-dialog" @submit.prevent="saveBudget">
        <div>
          <h2 class="text-base font-extrabold">Đổi ngân sách mỗi ngày</h2>
          <p class="mt-1 break-words text-sm text-slate-500" data-i18n="skip">{{ editing.item.name }}</p>
        </div>
        <label class="block space-y-1.5 text-sm font-bold">
          <span>Ngân sách mới</span>
          <input v-model.number="amount" type="number" min="0" step="any" required class="w-full rounded-xl border border-slate-200 px-3 py-2 text-base font-bold tabular-nums" data-testid="budget-input" />
        </label>
        <p class="text-sm text-slate-600" data-i18n="skip">{{ money(editing.item.budget || 0, editing.account.currency) }} → <strong>{{ money(Number(amount) || 0, editing.account.currency) }}</strong><span v-if="rateOf(editing.account.currency)"> ≈ {{ money(inShown(Number(amount) || 0, editing.account.currency), fx.currency) }}</span></p>
        <p v-if="budgetError" role="alert" class="rounded-xl px-3 py-2 text-sm font-semibold" :class="bigWarn ? 'bg-amber-50 text-amber-900' : 'bg-rose-50 text-rose-600'" data-testid="budget-error">{{ budgetError }}</p>
        <div class="flex justify-end gap-2">
          <button type="button" class="rounded-xl border border-slate-200 px-4 py-2 text-sm font-bold hover:bg-slate-50" @click="editing = null">Huỷ</button>
          <button type="submit" class="inline-flex items-center gap-2 rounded-xl px-4 py-2 text-sm font-bold text-white disabled:opacity-50" :class="bigWarn ? 'bg-amber-600 hover:bg-amber-700' : 'bg-emerald-600 hover:bg-emerald-700'" :disabled="!!busy || !amount" data-testid="budget-save"><Loader2 v-if="busy" class="h-4 w-4 animate-spin" /> {{ bigWarn ? 'Đúng, vẫn đổi' : 'Lưu ngân sách' }}</button>
        </div>
      </form>
    </div>
  </div>
</template>
