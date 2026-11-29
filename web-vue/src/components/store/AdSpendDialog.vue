<script setup lang="ts">
// Nhập chi phí quảng cáo (hệ thống không kéo được từ Facebook / Google) để trang Thống kê tính CPA, ROAS theo từng chiến dịch.
// Mỗi khoản = số tiền cho một khoảng ngày của một (utm_source, utm_campaign); khi xem báo cáo, tiền được chia đều theo ngày.
import { computed, onMounted, reactive, ref } from 'vue'
import { Loader2, Pencil, Trash2, Wallet, X } from 'lucide-vue-next'
import { api } from '../../lib/api'
import { adminMoney, adminMoneyTitle } from '../../lib/uiI18n'

interface Spend {
  id: number
  source: string
  campaign: string
  date_from: string
  date_to: string
  amount: number
  note: string
}
interface Known {
  source: string
  campaign: string
  medium: string
  sessions: number
}

const props = defineProps<{
  siteId: string
  defaultFrom: string
  defaultTo: string
  prefill?: { source: string; campaign: string } | null
}>()
const emit = defineEmits<{ close: []; changed: [] }>()

const spends = ref<Spend[]>([])
const known = ref<Known[]>([])
const loading = ref(true)
const saving = ref(false)
const errorMsg = ref('')
const form = reactive({ id: 0, source: props.prefill?.source || '', campaign: props.prefill?.campaign || '', date_from: props.defaultFrom, date_to: props.defaultTo, amount: '', note: '' })

const apiError = (e: any, fallback: string) => e?.response?.data?.error || fallback
const digits = (s: string) => Number(String(s).replace(/\D/g, '')) || 0
const amountNum = computed(() => digits(form.amount))
const amountText = computed({
  get: () => (form.amount === '' ? '' : new Intl.NumberFormat('en-US').format(amountNum.value)),
  set: (v: string) => (form.amount = String(v).replace(/\D/g, '').slice(0, 13))
})
const days = computed(() => {
  const a = Date.parse(form.date_from)
  const b = Date.parse(form.date_to)
  return Number.isFinite(a) && Number.isFinite(b) && b >= a ? Math.round((b - a) / 86400000) + 1 : 0
})

async function load() {
  loading.value = true
  try {
    const { data } = await api.get(`/storefront/sites/${props.siteId}/ad-spends`)
    spends.value = data.spends || []
    known.value = data.known || []
  } catch (e) {
    errorMsg.value = apiError(e, 'Không tải được danh sách chi phí.')
  } finally {
    loading.value = false
  }
}
onMounted(load)

const sourceOptions = computed(() => [...new Set([...known.value.map((k) => k.source), ...spends.value.map((s) => s.source)].filter(Boolean))])
const campaignOptions = computed(() => {
  const src = form.source.trim().toLowerCase()
  return [...new Set([...known.value, ...spends.value].filter((k) => !src || k.source === src).map((k) => k.campaign).filter(Boolean))]
})

function pick(k: { source: string; campaign: string }) {
  form.source = k.source
  form.campaign = k.campaign
}

function resetForm(keepTarget = true) {
  form.id = 0
  form.amount = ''
  form.note = ''
  if (!keepTarget) {
    form.source = ''
    form.campaign = ''
  }
}

function edit(s: Spend) {
  Object.assign(form, { id: s.id, source: s.source, campaign: s.campaign, date_from: s.date_from, date_to: s.date_to, amount: String(s.amount), note: s.note })
  errorMsg.value = ''
}

async function save() {
  if (saving.value) return
  errorMsg.value = ''
  saving.value = true
  const body = { source: form.source, campaign: form.campaign, date_from: form.date_from, date_to: form.date_to, amount: amountNum.value, note: form.note }
  try {
    if (form.id) await api.put(`/storefront/sites/${props.siteId}/ad-spends/${form.id}`, body)
    else await api.post(`/storefront/sites/${props.siteId}/ad-spends`, body)
    resetForm()
    await load()
    emit('changed')
  } catch (e) {
    errorMsg.value = apiError(e, 'Không lưu được khoản chi phí.')
  } finally {
    saving.value = false
  }
}

async function remove(s: Spend) {
  if (!window.confirm('Xoá khoản chi phí này?')) return
  errorMsg.value = ''
  try {
    await api.delete(`/storefront/sites/${props.siteId}/ad-spends/${s.id}`)
    if (form.id === s.id) resetForm()
    await load()
    emit('changed')
  } catch (e) {
    errorMsg.value = apiError(e, 'Không xoá được khoản chi phí.')
  }
}

const dates = (s: Spend) => (s.date_from === s.date_to ? s.date_from : `${s.date_from} → ${s.date_to}`)
const label = (k: { source: string; campaign: string }) => (k.campaign ? `${k.source} · ${k.campaign}` : k.source)
</script>

<template>
  <div class="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4" data-testid="ad-spend-dialog" @click.self="emit('close')">
    <div class="max-h-[90dvh] w-full max-w-2xl overflow-y-auto rounded-2xl bg-white p-6 shadow-xl">
      <div class="flex items-start justify-between gap-3">
        <div>
          <h2 class="flex items-center gap-2 text-base font-extrabold"><Wallet class="h-5 w-5 text-violet-600" /> Chi phí quảng cáo</h2>
          <p class="mt-0.5 text-xs text-slate-500">
            Nhập số tiền bạn đã chi cho từng chiến dịch (xem trong Facebook Ads / Google Ads). Khoản chi cho nhiều ngày sẽ được chia đều theo ngày. Hệ thống ghép với lượt truy cập và đơn hàng có cùng utm_source và utm_campaign để tính chi phí mỗi đơn và ROAS.
          </p>
        </div>
        <button class="rounded-lg p-1.5 hover:bg-slate-100" aria-label="Đóng" @click="emit('close')"><X class="h-5 w-5" /></button>
      </div>

      <form class="mt-5 space-y-3 rounded-xl bg-slate-50 p-4" data-testid="ad-spend-form" @submit.prevent="save">
        <div v-if="known.length" class="space-y-1.5">
          <span class="text-[11px] font-bold uppercase tracking-wide text-slate-400">Chọn nhanh từ quảng cáo đã có khách vào (90 ngày gần đây)</span>
          <div class="flex flex-wrap gap-1.5" data-i18n="skip">
            <button v-for="k in known" :key="k.source + '|' + k.campaign" type="button" class="rounded-full border border-slate-200 bg-white px-2.5 py-1 text-[11px] font-semibold text-slate-700 hover:border-violet-400 hover:text-violet-700" data-testid="ad-known" @click="pick(k)">
              {{ label(k) }}
            </button>
          </div>
        </div>

        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <label class="block space-y-1">
            <span class="text-xs font-bold text-slate-600">Nguồn quảng cáo (utm_source)</span>
            <input v-model="form.source" list="ad-sources" class="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-sm outline-none focus:border-violet-500" placeholder="facebook" autocomplete="off" spellcheck="false" maxlength="60" data-testid="ad-source" />
            <datalist id="ad-sources"><option v-for="s in sourceOptions" :key="s" :value="s" /></datalist>
          </label>
          <label class="block space-y-1">
            <span class="text-xs font-bold text-slate-600">Chiến dịch (utm_campaign)</span>
            <input v-model="form.campaign" list="ad-campaigns" class="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-sm outline-none focus:border-violet-500" placeholder="tet-sale" autocomplete="off" spellcheck="false" maxlength="80" data-testid="ad-campaign" />
            <datalist id="ad-campaigns"><option v-for="c in campaignOptions" :key="c" :value="c" /></datalist>
            <span class="block text-[11px] text-slate-400">Để trống nếu liên kết quảng cáo không gắn utm_campaign.</span>
          </label>
          <label class="block space-y-1">
            <span class="text-xs font-bold text-slate-600">Từ ngày</span>
            <input v-model="form.date_from" type="date" class="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-sm outline-none focus:border-violet-500" data-testid="ad-from" />
          </label>
          <label class="block space-y-1">
            <span class="text-xs font-bold text-slate-600">Đến ngày</span>
            <input v-model="form.date_to" type="date" class="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-sm outline-none focus:border-violet-500" data-testid="ad-to" />
          </label>
          <label class="block space-y-1">
            <span class="text-xs font-bold text-slate-600">Số tiền đã chi (VND)</span>
            <input v-model="amountText" inputmode="numeric" class="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-sm outline-none focus:border-violet-500" placeholder="1,500,000" autocomplete="off" data-testid="ad-amount" />
            <span v-if="amountNum && days > 1" class="block text-[11px] text-slate-400" :title="adminMoneyTitle(amountNum / days)">{{ days }} ngày, khoảng {{ adminMoney(amountNum / days) }} mỗi ngày</span>
          </label>
          <label class="block space-y-1">
            <span class="text-xs font-bold text-slate-600">Ghi chú (không bắt buộc)</span>
            <input v-model="form.note" class="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-sm outline-none focus:border-violet-500" maxlength="200" autocomplete="off" data-testid="ad-note" />
          </label>
        </div>

        <p v-if="errorMsg" class="rounded-xl bg-rose-50 px-3 py-2 text-xs font-semibold text-rose-700" data-testid="ad-error">{{ errorMsg }}</p>
        <div class="flex items-center justify-end gap-2">
          <button v-if="form.id" type="button" class="rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-bold hover:bg-slate-100" @click="resetForm(false)">Huỷ sửa</button>
          <button type="submit" class="inline-flex items-center gap-1.5 rounded-xl bg-violet-600 px-4 py-2 text-xs font-bold text-white hover:bg-violet-700 disabled:opacity-50" :disabled="saving" data-testid="ad-save">
            <Loader2 v-if="saving" class="h-3.5 w-3.5 animate-spin" />
            {{ form.id ? 'Cập nhật' : 'Thêm khoản chi phí' }}
          </button>
        </div>
      </form>

      <div class="mt-5">
        <h3 class="text-[11px] font-bold uppercase tracking-wide text-slate-400">Các khoản đã nhập</h3>
        <div v-if="loading" class="flex items-center gap-2 py-6 text-xs text-slate-500"><Loader2 class="h-4 w-4 animate-spin" /> Đang tải...</div>
        <p v-else-if="!spends.length" class="mt-2 text-xs text-slate-400">Chưa có khoản chi phí nào.</p>
        <ul v-else class="mt-2 divide-y divide-slate-100" data-testid="ad-list">
          <li v-for="s in spends" :key="s.id" class="flex items-center gap-3 py-2 text-xs" data-testid="ad-item">
            <div class="min-w-0 flex-1" data-i18n="skip">
              <div class="truncate font-semibold text-slate-800">{{ label(s) }}</div>
              <div class="text-[11px] text-slate-400">{{ dates(s) }}<span v-if="s.note"> · {{ s.note }}</span></div>
            </div>
            <b class="shrink-0" :title="adminMoneyTitle(s.amount)">{{ adminMoney(s.amount) }}</b>
            <button class="rounded-lg p-1.5 text-slate-500 hover:bg-slate-100" aria-label="Sửa" title="Sửa" @click="edit(s)"><Pencil class="h-3.5 w-3.5" /></button>
            <button class="rounded-lg p-1.5 text-rose-500 hover:bg-rose-50" aria-label="Xoá" title="Xoá" data-testid="ad-delete" @click="remove(s)"><Trash2 class="h-3.5 w-3.5" /></button>
          </li>
        </ul>
        <p v-if="spends.length >= 500" class="mt-2 text-[11px] text-slate-400">Chỉ hiện 500 khoản mới nhất.</p>
      </div>
    </div>
  </div>
</template>
