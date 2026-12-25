<script setup lang="ts">
// Quảng cáo: gộp chiến dịch Facebook Ads + Google Ads của mọi tài khoản đã kết nối. Xem số liệu, bật / tắt, đổi ngân sách hằng ngày.
// Mỗi tài khoản tải riêng: một tài khoản lỗi không làm mất số liệu của tài khoản khác.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { AlertTriangle, ChevronDown, ChevronRight, Loader2, Megaphone, Pencil, Plus, RefreshCw, Send, Trash2 } from 'lucide-vue-next'
import AdsConnectDialog from '../components/AdsConnectDialog.vue'
import AdsAnalysis from '../components/AdsAnalysis.vue'
import AdsTelegramDialog from '../components/AdsTelegramDialog.vue'
import { useAuthStore } from '../stores/auth.stores'
import {
  adsApi,
  count,
  dayBack,
  money,
  platformBadge,
  platformName,
  stateInfo,
  type AdAccount,
  type AdChange,
  type AdEntity,
  type AdKind,
  type AdMetrics,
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
const showTelegram = ref(false)
const showChanges = ref(false)
const open = ref(new Set<string>())
const busy = ref('')

const preset = ref('6')
const from = ref(dayBack(6))
const to = ref(dayBack(0))
const accountFilter = ref(0)
const stateFilter = ref<'all' | 'on' | 'off'>('all')
const search = ref('')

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
    if (!accounts.value.some((a) => a.id === accountFilter.value)) accountFilter.value = 0
  } catch (e) {
    errorMsg.value = apiErr(e, 'Không tải được danh sách tài khoản quảng cáo.')
    return
  } finally {
    loading.value = false
  }
  await loadReports()
}
onMounted(() => void load())

watch(preset, (p) => {
  if (p === 'custom') return
  if (p === 'yesterday') from.value = to.value = dayBack(1)
  else {
    from.value = dayBack(Number(p))
    to.value = dayBack(0)
  }
})
watch([from, to], () => void loadReports())

interface Row {
  key: string
  account: AdAccount
  item: AdEntity
}
const shownAccounts = computed(() => accounts.value.filter((a) => !accountFilter.value || a.id === accountFilter.value))
const rows = computed<Row[]>(() => {
  const q = search.value.trim().toLowerCase()
  return shownAccounts.value
    .flatMap((account) => (reports[account.id]?.data?.campaigns || []).map((item) => ({ key: `${account.id}-${item.id}`, account, item })))
    .filter(({ item }) => (stateFilter.value === 'all' || item.active === (stateFilter.value === 'on')) && (!q || item.name.toLowerCase().includes(q)))
    .sort((a, b) => b.item.metrics.spend - a.item.metrics.spend || Number(b.item.active) - Number(a.item.active))
})
const anyLoading = computed(() => shownAccounts.value.some((a) => reports[a.id]?.loading))
const truncated = computed(() => shownAccounts.value.some((a) => reports[a.id]?.data?.truncated))
const failed = computed(() => shownAccounts.value.filter((a) => reports[a.id]?.error))

// Không cộng lẫn các loại tiền: mỗi loại tiền một dòng tổng
const totals = computed(() => {
  const by = new Map<string, AdMetrics>()
  for (const a of shownAccounts.value) {
    const t = reports[a.id]?.data?.totals
    if (!t) continue
    const s = by.get(a.currency) || { spend: 0, impressions: 0, clicks: 0, messages: 0, conversions: 0, value: 0 }
    for (const k of Object.keys(s) as (keyof AdMetrics)[]) s[k] += t[k]
    by.set(a.currency, s)
  }
  return [...by.entries()].map(([currency, m]) => ({
    currency,
    cards: [
      { label: 'Chi phí', value: money(m.spend, currency) },
      { label: 'Lượt hiển thị', value: count(m.impressions) },
      { label: 'Lượt nhấp', value: count(m.clicks) },
      { label: 'Tin nhắn', value: count(m.messages) },
      { label: 'Mua / chuyển đổi', value: count(m.conversions) },
      { label: 'ROAS', value: roas(m) }
    ]
  }))
})
const roas = (m: AdMetrics) => (m.spend > 0 && m.value > 0 ? `${count(m.value / m.spend)}x` : '—')
const per = (m: AdMetrics, n: number, cur: string) => (n > 0 && m.spend > 0 ? money(m.spend / n, cur) : '—')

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

async function disconnect(a: AdAccount) {
  if (!window.confirm('Gỡ tài khoản này khỏi PagePilot? Quảng cáo trên nền tảng vẫn giữ nguyên.')) return
  try {
    await adsApi.disconnect(a.id)
    await load()
  } catch (e) {
    errorMsg.value = apiErr(e, 'Không gỡ được tài khoản.')
  }
}

async function onConnected() {
  showConnect.value = false
  say('Đã kết nối tài khoản quảng cáo.')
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
const changeText = (c: AdChange, v: string) => (c.action === 'budget' ? money(Number(v), c.currency) : v === 'on' ? 'Bật' : 'Tắt')

const sel = 'rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-bold text-slate-600'
const num = 'whitespace-nowrap px-3 py-2.5 text-right tabular-nums'
</script>

<template>
  <div class="min-h-screen bg-slate-50 text-slate-900">
    <div class="mx-auto max-w-7xl space-y-5 px-4 py-8">
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div class="max-w-2xl">
          <h1 class="flex items-center gap-2 text-xl font-extrabold"><Megaphone class="h-6 w-6 text-emerald-600" /> Quảng cáo</h1>
          <p class="mt-1 text-sm text-slate-500">Xem chi phí và kết quả quảng cáo Facebook, Google ở một chỗ. Bật, tắt và đổi ngân sách ngay tại đây.</p>
        </div>
        <div v-if="!readOnly" class="flex flex-wrap gap-2">
          <button class="inline-flex items-center gap-2 rounded-xl border border-slate-200 bg-white px-4 py-2 text-sm font-bold hover:bg-slate-50" data-testid="telegram" @click="showTelegram = true"><Send class="h-4 w-4 text-sky-600" /> Báo cáo Telegram</button>
          <button class="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-4 py-2 text-sm font-bold text-white hover:bg-emerald-700" data-testid="connect" @click="showConnect = true"><Plus class="h-4 w-4" /> Kết nối tài khoản</button>
        </div>
      </div>

      <p v-if="errorMsg" role="alert" class="rounded-xl bg-rose-50 px-4 py-2 text-sm font-semibold text-rose-600" data-testid="ads-error">{{ errorMsg }}</p>
      <p v-if="flash" role="status" class="rounded-xl bg-emerald-50 px-4 py-2 text-sm font-semibold text-emerald-700" data-testid="ads-flash">{{ flash }}</p>

      <div v-if="loading" class="flex items-center justify-center gap-2 py-24 text-sm text-slate-500"><Loader2 class="h-5 w-5 animate-spin text-emerald-600" /> Đang tải...</div>

      <div v-else-if="!accounts.length" class="space-y-3 rounded-2xl border border-dashed border-slate-300 bg-white p-10 text-center" data-testid="ads-empty">
        <div class="text-base font-extrabold">Chưa kết nối tài khoản quảng cáo nào</div>
        <p class="text-sm text-slate-500">Bấm “Kết nối tài khoản” để thêm Facebook Ads hoặc Google Ads. Trong hộp thoại có hướng dẫn lấy khoá từng bước.</p>
      </div>

      <template v-else>
        <ul class="flex flex-wrap gap-2" data-testid="account-list">
          <li v-for="a in accounts" :key="a.id" class="flex items-center gap-2 rounded-xl border border-slate-200 bg-white py-1.5 pl-3 pr-1.5 text-xs">
            <span class="rounded-full px-2 py-0.5 text-[10px] font-bold" :class="platformBadge(a.platform)" data-i18n="skip">{{ platformName(a.platform) }}</span>
            <span class="font-bold" data-i18n="skip">{{ a.name }}</span>
            <span v-if="expiry(a)" class="font-bold text-amber-700">{{ expiry(a) }}</span>
            <Loader2 v-if="reports[a.id]?.loading" class="h-3.5 w-3.5 animate-spin text-slate-400" />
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
          <select v-if="accounts.length > 1" v-model.number="accountFilter" :class="sel" aria-label="Tài khoản">
            <option :value="0">Mọi tài khoản</option>
            <option v-for="a in accounts" :key="a.id" :value="a.id" data-i18n="skip">{{ a.name }}</option>
          </select>
          <select v-model="stateFilter" :class="sel" aria-label="Trạng thái" data-testid="state-filter">
            <option value="all">Mọi trạng thái</option>
            <option value="on">Đang bật</option>
            <option value="off">Đang tắt</option>
          </select>
          <input v-model="search" type="search" placeholder="Tìm chiến dịch" aria-label="Tìm chiến dịch" class="min-w-0 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs" />
          <button class="ml-auto inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-bold hover:bg-slate-50 disabled:opacity-50" :disabled="anyLoading" data-testid="refresh" @click="loadReports(true)"><RefreshCw class="h-3.5 w-3.5" :class="anyLoading && 'animate-spin'" /> Làm mới</button>
        </div>

        <div v-for="a in failed" :key="a.id" class="flex items-start gap-2 rounded-xl border border-amber-200 bg-amber-50 px-4 py-3 text-xs text-amber-900" data-testid="account-error">
          <AlertTriangle class="mt-0.5 h-3.5 w-3.5 shrink-0" />
          <span><strong data-i18n="skip">{{ a.name }}</strong><br /><span>{{ reports[a.id]?.error }}</span></span>
        </div>
        <p v-if="truncated" class="rounded-xl bg-amber-50 px-4 py-2 text-xs font-semibold text-amber-900">Tài khoản có quá nhiều chiến dịch nên bảng và tổng dưới đây chỉ gồm một phần.</p>

        <div v-for="t in totals" :key="t.currency" class="grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-6" data-testid="totals">
          <div v-for="k in t.cards" :key="k.label" class="rounded-2xl border border-slate-200 bg-white px-4 py-3">
            <div class="text-xs text-slate-500">{{ k.label }}</div>
            <div class="mt-0.5 text-lg font-extrabold tabular-nums" data-i18n="skip">{{ k.value }}</div>
          </div>
        </div>

        <AdsAnalysis />

        <div class="overflow-x-auto rounded-2xl border border-slate-200 bg-white">
          <table class="w-full text-xs">
            <thead class="border-b border-slate-200 text-slate-500">
              <tr>
                <th class="px-3 py-2.5 text-left font-bold">Bật</th>
                <th class="px-3 py-2.5 text-left font-bold">Chiến dịch</th>
                <th class="px-3 py-2.5 text-right font-bold">Ngân sách</th>
                <th class="px-3 py-2.5 text-right font-bold">Chi phí</th>
                <th class="px-3 py-2.5 text-right font-bold">Hiển thị</th>
                <th class="px-3 py-2.5 text-right font-bold">Lượt nhấp</th>
                <th class="px-3 py-2.5 text-right font-bold">Giá / nhấp</th>
                <th class="px-3 py-2.5 text-right font-bold">Tin nhắn</th>
                <th class="px-3 py-2.5 text-right font-bold">Mua / chuyển đổi</th>
                <th class="px-3 py-2.5 text-right font-bold">ROAS</th>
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
                    <div class="text-[10px] text-slate-400">{{ it.budget_kind === 'daily' ? 'mỗi ngày' : it.budget_kind === 'shared' ? 'dùng chung, mỗi ngày' : 'tổng' }}</div>
                  </template>
                  <span v-else-if="it.state === 'archived'">—</span>
                  <span v-else class="text-slate-400">{{ i ? 'Theo chiến dịch' : 'Ở nhóm quảng cáo' }}</span>
                </td>
                <td :class="num" class="font-bold" data-i18n="skip">{{ money(it.metrics.spend, r.account.currency) }}</td>
                <td :class="num" data-i18n="skip">{{ count(it.metrics.impressions) }}</td>
                <td :class="num" data-i18n="skip">{{ count(it.metrics.clicks) }}</td>
                <td :class="num" data-i18n="skip">{{ per(it.metrics, it.metrics.clicks, r.account.currency) }}</td>
                <td :class="num" data-i18n="skip">{{ r.account.platform === 'meta' ? count(it.metrics.messages) : '—' }}</td>
                <td :class="num" data-i18n="skip">{{ count(it.metrics.conversions) }}</td>
                <td :class="num" data-i18n="skip">{{ roas(it.metrics) }}</td>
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
                  <span class="text-slate-500">{{ c.action === 'budget' ? 'Ngân sách' : 'Trạng thái' }}</span>
                  <span>{{ changeText(c, c.old_value) }}</span><span aria-hidden="true">→</span><span class="font-bold">{{ changeText(c, c.new_value) }}</span>
                  <span class="ml-auto text-slate-400" data-i18n="skip">{{ c.user_name }} · {{ new Date(c.created_at).toLocaleString('vi-VN') }}</span>
                </div>
                <p v-if="c.error" class="mt-1 font-semibold text-rose-600" data-i18n="skip">{{ c.error }}</p>
              </li>
            </ul>
          </template>
        </section>
      </template>
    </div>

    <AdsConnectDialog v-if="showConnect" @close="showConnect = false" @saved="onConnected" />
    <AdsTelegramDialog v-if="showTelegram" :currencies="[...new Set(['VND', ...accounts.map((a) => a.currency)])]" @close="showTelegram = false" />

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
        <p class="text-sm text-slate-600" data-i18n="skip">{{ money(editing.item.budget || 0, editing.account.currency) }} → <strong>{{ money(Number(amount) || 0, editing.account.currency) }}</strong></p>
        <p v-if="budgetError" role="alert" class="rounded-xl px-3 py-2 text-sm font-semibold" :class="bigWarn ? 'bg-amber-50 text-amber-900' : 'bg-rose-50 text-rose-600'" data-testid="budget-error">{{ budgetError }}</p>
        <div class="flex justify-end gap-2">
          <button type="button" class="rounded-xl border border-slate-200 px-4 py-2 text-sm font-bold hover:bg-slate-50" @click="editing = null">Huỷ</button>
          <button type="submit" class="inline-flex items-center gap-2 rounded-xl px-4 py-2 text-sm font-bold text-white disabled:opacity-50" :class="bigWarn ? 'bg-amber-600 hover:bg-amber-700' : 'bg-emerald-600 hover:bg-emerald-700'" :disabled="!!busy || !amount" data-testid="budget-save"><Loader2 v-if="busy" class="h-4 w-4 animate-spin" /> {{ bigWarn ? 'Đúng, vẫn đổi' : 'Lưu ngân sách' }}</button>
        </div>
      </form>
    </div>
  </div>
</template>
