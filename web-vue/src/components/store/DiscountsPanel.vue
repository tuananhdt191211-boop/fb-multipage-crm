<script setup lang="ts">
// Quản lý mã giảm giá của website (tab "Mã giảm giá" ở trang Đơn hàng): tạo / sửa / tạm dừng / xoá, xem số lượt đã dùng, sao chép link tự áp mã.
// Mã được máy chủ tra lại và tính lại khi khách đặt hàng (backend shop_discounts.go); chỉ chủ shop (không phải nhân viên) tạo / sửa / xoá được.
import { computed, onMounted, reactive, ref } from 'vue'
import { Check, Copy, Link2, Loader2, Pencil, Pause, Play, Plus, Tag, Trash2, X } from 'lucide-vue-next'
import { api } from '../../lib/api'
import { adminMoney, adminMoneyTitle, uiLocaleTag } from '../../lib/uiI18n'

interface Discount {
  id: number
  code: string
  kind: 'percent' | 'fixed' | 'freeship'
  value: number
  min_subtotal: number
  max_uses: number
  used_count: number
  starts_at: string | null
  ends_at: string | null
  paused: boolean
  note: string
}

const props = defineProps<{ siteId: number | string }>()

const list = ref<Discount[]>([])
const loading = ref(true)
const errorMsg = ref('')
const okMsg = ref('')
const saving = ref(false)
const showForm = ref(false)
const copied = ref('')
const linkBase = ref('')

const blank = () => ({ id: 0, code: '', kind: 'percent' as Discount['kind'], value: 10, min_subtotal: 0, max_uses: 0, starts_local: '', ends_local: '', paused: false, note: '' })
const form = reactive(blank())

async function load() {
  loading.value = true
  try {
    const [{ data }, site] = await Promise.all([api.get(`/storefront/sites/${props.siteId}/discounts`), api.get(`/storefront/sites/${props.siteId}`).catch(() => null)])
    list.value = data.discounts || []
    const s = site?.data?.site
    if (s) linkBase.value = s.domain && s.domain_status === 'active' && s.is_published ? `https://${s.domain}` : `${window.location.origin}/s/${s.slug}`
  } catch (e: any) {
    errorMsg.value = e?.response?.data?.error || 'Không tải được mã giảm giá.'
  } finally {
    loading.value = false
  }
}
onMounted(load)

const pad2 = (n: number) => String(n).padStart(2, '0')
function isoToLocal(iso: string | null): string {
  const ms = Date.parse(iso || '')
  if (!Number.isFinite(ms)) return ''
  const x = new Date(ms)
  return `${x.getFullYear()}-${pad2(x.getMonth() + 1)}-${pad2(x.getDate())}T${pad2(x.getHours())}:${pad2(x.getMinutes())}`
}
const localToIso = (v: string) => (v && Number.isFinite(Date.parse(v)) ? new Date(Date.parse(v)).toISOString() : null)
function fmtTime(iso: string | null) {
  return iso ? new Date(iso).toLocaleString(uiLocaleTag(), { day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit' }) : ''
}

function openNew() {
  Object.assign(form, blank())
  errorMsg.value = ''
  showForm.value = true
}
function openEdit(d: Discount) {
  Object.assign(form, {
    id: d.id, code: d.code, kind: d.kind, value: d.value || (d.kind === 'percent' ? 10 : 0), min_subtotal: d.min_subtotal, max_uses: d.max_uses,
    starts_local: isoToLocal(d.starts_at), ends_local: isoToLocal(d.ends_at), paused: d.paused, note: d.note
  })
  errorMsg.value = ''
  showForm.value = true
}
function randomCode() {
  const chars = 'ABCDEFGHJKLMNPQRSTUVWXYZ23456789'
  let s = 'SALE'
  for (let i = 0; i < 4; i++) s += chars[Math.floor(Math.random() * chars.length)]
  form.code = s
}

function bodyOf(d: { kind: Discount['kind']; value: number; min_subtotal: number; max_uses: number; starts_at: string | null; ends_at: string | null; paused: boolean; note: string }) {
  return { kind: d.kind, value: d.kind === 'freeship' ? 0 : Number(d.value) || 0, min_subtotal: Number(d.min_subtotal) || 0, max_uses: Number(d.max_uses) || 0, starts_at: d.starts_at, ends_at: d.ends_at, paused: d.paused, note: d.note }
}

async function save() {
  errorMsg.value = ''
  okMsg.value = ''
  saving.value = true
  try {
    const body = bodyOf({ ...form, starts_at: localToIso(form.starts_local), ends_at: localToIso(form.ends_local) })
    if (form.id) await api.put(`/storefront/sites/${props.siteId}/discounts/${form.id}`, body)
    else await api.post(`/storefront/sites/${props.siteId}/discounts`, { code: form.code, ...body })
    showForm.value = false
    okMsg.value = form.id ? 'Đã lưu mã giảm giá.' : 'Đã tạo mã giảm giá.'
    await load()
  } catch (e: any) {
    errorMsg.value = e?.response?.data?.error || 'Lưu mã giảm giá thất bại.'
  } finally {
    saving.value = false
  }
}

async function togglePause(d: Discount) {
  errorMsg.value = ''
  try {
    await api.put(`/storefront/sites/${props.siteId}/discounts/${d.id}`, bodyOf({ ...d, paused: !d.paused }))
    await load()
  } catch (e: any) {
    errorMsg.value = e?.response?.data?.error || 'Cập nhật thất bại.'
  }
}

async function remove(d: Discount) {
  if (!window.confirm(`Xoá mã ${d.code}? Các đơn đã dùng mã này vẫn giữ nguyên.`)) return
  errorMsg.value = ''
  try {
    await api.delete(`/storefront/sites/${props.siteId}/discounts/${d.id}`)
    okMsg.value = 'Đã xoá mã giảm giá.'
    await load()
  } catch (e: any) {
    errorMsg.value = e?.response?.data?.error || 'Xoá thất bại.'
  }
}

async function copy(key: string, text: string) {
  try {
    await navigator.clipboard.writeText(text)
    copied.value = key
    setTimeout(() => (copied.value = ''), 1500)
  } catch {
    /* trình duyệt chặn */
  }
}
const linkFor = (code: string) => `${linkBase.value}/?discount=${code}`

function status(d: Discount): { label: string; cls: string } {
  const now = Date.now()
  if (d.paused) return { label: 'Tạm dừng', cls: 'bg-slate-100 text-slate-600' }
  if (d.starts_at && Date.parse(d.starts_at) > now) return { label: 'Chưa bắt đầu', cls: 'bg-sky-50 text-sky-700' }
  if (d.ends_at && Date.parse(d.ends_at) < now) return { label: 'Hết hạn', cls: 'bg-rose-50 text-rose-700' }
  if (d.max_uses > 0 && d.used_count >= d.max_uses) return { label: 'Hết lượt', cls: 'bg-amber-50 text-amber-700' }
  return { label: 'Đang chạy', cls: 'bg-emerald-50 text-emerald-700' }
}
const inp = 'w-full rounded-lg border border-slate-200 px-3 py-2 text-sm'
const lbl = 'text-xs font-bold text-slate-600'
const kinds = [
  { v: 'percent', t: 'Giảm theo %' },
  { v: 'fixed', t: 'Giảm số tiền' },
  { v: 'freeship', t: 'Miễn phí ship' }
] as const
const total = computed(() => list.value.length)
</script>

<template>
  <div class="space-y-4" data-testid="discounts-panel">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div>
        <h2 class="flex items-center gap-2 font-extrabold"><Tag class="h-4 w-4" /> Mã giảm giá</h2>
        <p class="text-xs text-slate-500">{{ total }} mã. Khách nhập ở trang thanh toán; máy chủ tính lại số tiền giảm khi đặt hàng.</p>
      </div>
      <button class="inline-flex items-center gap-1 rounded-xl bg-emerald-600 px-4 py-2 text-xs font-bold text-white hover:bg-emerald-700" data-testid="discount-new" @click="openNew"><Plus class="h-3.5 w-3.5" /> Tạo mã</button>
    </div>

    <p v-if="errorMsg" class="rounded-xl bg-rose-50 px-4 py-2 text-sm font-semibold text-rose-700" data-testid="discount-error">{{ errorMsg }}</p>
    <p v-if="okMsg" class="rounded-xl bg-emerald-50 px-4 py-2 text-sm font-semibold text-emerald-700">{{ okMsg }}</p>

    <!-- Form tạo / sửa -->
    <form v-if="showForm" class="space-y-3 rounded-2xl bg-white p-5 ring-1 ring-emerald-300" data-testid="discount-form" @submit.prevent="save">
      <div class="flex items-center justify-between">
        <h3 class="font-extrabold">{{ form.id ? 'Sửa mã ' + form.code : 'Mã giảm giá mới' }}</h3>
        <button type="button" class="rounded p-1 hover:bg-slate-100" @click="showForm = false"><X class="h-4 w-4" /></button>
      </div>
      <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <label class="space-y-1">
          <span :class="lbl">Mã (khách sẽ gõ mã này)</span>
          <div class="flex gap-2">
            <input v-model="form.code" :disabled="!!form.id" maxlength="32" placeholder="vd. SALE10" autocomplete="off" :class="inp" class="font-mono uppercase" data-testid="discount-code" />
            <button v-if="!form.id" type="button" class="shrink-0 rounded-lg border border-slate-200 px-3 text-xs font-bold text-slate-600 hover:bg-slate-50" @click="randomCode">Tạo ngẫu nhiên</button>
          </div>
        </label>
        <div class="space-y-1">
          <span :class="lbl">Loại giảm</span>
          <div class="flex gap-1">
            <button
              v-for="k in kinds"
              :key="k.v"
              type="button"
              class="flex-1 rounded-lg border px-2 py-2 text-xs font-bold"
              :class="form.kind === k.v ? 'border-emerald-600 bg-emerald-50 text-emerald-700' : 'border-slate-200 text-slate-600'"
              :data-testid="'discount-kind-' + k.v"
              @click="form.kind = k.v"
            >
              {{ k.t }}
            </button>
          </div>
        </div>
        <label v-if="form.kind === 'percent'" class="space-y-1"><span :class="lbl">Phần trăm giảm (1 – 100)</span><input v-model.number="form.value" type="number" min="1" max="100" :class="inp" data-testid="discount-value" /></label>
        <label v-else-if="form.kind === 'fixed'" class="space-y-1"><span :class="lbl">Số tiền giảm (đ)</span><input v-model.number="form.value" type="number" min="1000" step="1000" :class="inp" data-testid="discount-value" /></label>
        <p v-else class="self-end rounded-lg bg-slate-50 px-3 py-2 text-xs text-slate-500">Giảm đúng bằng phí vận chuyển của đơn (đơn đã được miễn phí ship thì không dùng được mã này).</p>
        <label class="space-y-1"><span :class="lbl">Đơn tối thiểu (đ), 0 = không yêu cầu</span><input v-model.number="form.min_subtotal" type="number" min="0" step="1000" :class="inp" data-testid="discount-min" /></label>
        <label class="space-y-1"><span :class="lbl">Số lượt dùng tối đa, 0 = không giới hạn</span><input v-model.number="form.max_uses" type="number" min="0" :class="inp" data-testid="discount-max" /></label>
        <label class="space-y-1"><span :class="lbl">Bắt đầu (không bắt buộc)</span><input v-model="form.starts_local" type="datetime-local" :class="inp" /></label>
        <label class="space-y-1"><span :class="lbl">Kết thúc (không bắt buộc)</span><input v-model="form.ends_local" type="datetime-local" :class="inp" data-testid="discount-ends" /></label>
        <label class="space-y-1 sm:col-span-2"><span :class="lbl">Ghi chú nội bộ (khách không thấy)</span><input v-model="form.note" maxlength="120" placeholder="vd. Mã cho khách quen tháng 12" :class="inp" /></label>
      </div>
      <label class="flex items-center gap-2 text-sm font-semibold"><input v-model="form.paused" type="checkbox" /> Tạm dừng mã này</label>
      <div class="flex gap-2">
        <button type="submit" :disabled="saving" class="rounded-xl bg-emerald-600 px-5 py-2.5 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-50" data-testid="discount-save">
          <Loader2 v-if="saving" class="mr-1 inline h-4 w-4 animate-spin" /> Lưu mã
        </button>
        <button type="button" class="rounded-xl border border-slate-200 px-4 py-2.5 text-sm font-bold text-slate-600 hover:bg-slate-50" @click="showForm = false">Huỷ</button>
      </div>
    </form>

    <!-- Danh sách -->
    <div class="overflow-hidden rounded-2xl bg-white ring-1 ring-slate-200">
      <div v-if="loading" class="flex items-center justify-center gap-2 py-14 text-sm text-slate-500"><Loader2 class="h-4 w-4 animate-spin" /> Đang tải...</div>
      <div v-else-if="!list.length" class="flex flex-col items-center gap-2 py-14 text-center text-sm text-slate-500">
        <Tag class="h-10 w-10 text-slate-300" />
        <p class="font-semibold">Chưa có mã giảm giá</p>
        <p class="text-xs">Bấm "Tạo mã" rồi đưa mã cho khách, hoặc gắn vào section Popup mã giảm giá.</p>
      </div>
      <ul v-else class="divide-y divide-slate-100">
        <li v-for="d in list" :key="d.id" class="flex flex-wrap items-center gap-x-4 gap-y-2 px-5 py-3.5" :data-testid="'discount-row-' + d.code">
          <div class="min-w-0 flex-1 basis-56">
            <div class="flex flex-wrap items-center gap-2">
              <span class="font-mono text-base font-extrabold tracking-wider" data-testid="discount-row-code">{{ d.code }}</span>
              <span class="rounded-full px-2 py-0.5 text-[11px] font-bold" :class="status(d).cls" data-testid="discount-row-status">{{ status(d).label }}</span>
            </div>
            <div class="mt-0.5 text-sm font-semibold text-slate-700">
              <template v-if="d.kind === 'percent'">Giảm {{ d.value }}%</template>
              <template v-else-if="d.kind === 'fixed'">Giảm <span :title="adminMoneyTitle(d.value)">{{ adminMoney(d.value) }}</span></template>
              <template v-else>Miễn phí vận chuyển</template>
              <span v-if="d.min_subtotal" class="font-normal text-slate-500"> · đơn từ <span :title="adminMoneyTitle(d.min_subtotal)">{{ adminMoney(d.min_subtotal) }}</span></span>
            </div>
            <div v-if="d.note" class="truncate text-xs text-slate-400" data-i18n="skip">{{ d.note }}</div>
            <div v-if="d.starts_at || d.ends_at" class="text-xs text-slate-400">
              <template v-if="d.starts_at">Từ {{ fmtTime(d.starts_at) }}</template><template v-if="d.starts_at && d.ends_at"> · </template><template v-if="d.ends_at">Đến {{ fmtTime(d.ends_at) }}</template>
            </div>
          </div>
          <div class="text-center text-xs text-slate-500">
            <div class="text-lg font-extrabold text-slate-800" data-testid="discount-row-used">{{ d.used_count }}<span v-if="d.max_uses" class="text-sm font-bold text-slate-400"> / {{ d.max_uses }}</span></div>
            <div>lượt dùng</div>
          </div>
          <div class="flex flex-wrap items-center gap-1">
            <button class="inline-flex items-center gap-1 rounded-lg px-2 py-1.5 text-xs font-bold text-slate-600 hover:bg-slate-100" title="Sao chép mã" @click="copy('c' + d.id, d.code)">
              <Check v-if="copied === 'c' + d.id" class="h-3.5 w-3.5 text-emerald-600" /><Copy v-else class="h-3.5 w-3.5" /> Mã
            </button>
            <button v-if="linkBase" class="inline-flex items-center gap-1 rounded-lg px-2 py-1.5 text-xs font-bold text-slate-600 hover:bg-slate-100" title="Link tự áp mã khi khách mở" @click="copy('l' + d.id, linkFor(d.code))">
              <Check v-if="copied === 'l' + d.id" class="h-3.5 w-3.5 text-emerald-600" /><Link2 v-else class="h-3.5 w-3.5" /> Link
            </button>
            <button class="rounded-lg p-1.5 text-slate-600 hover:bg-slate-100" :title="d.paused ? 'Bật lại' : 'Tạm dừng'" data-testid="discount-toggle" @click="togglePause(d)">
              <component :is="d.paused ? Play : Pause" class="h-4 w-4" />
            </button>
            <button class="rounded-lg p-1.5 text-slate-600 hover:bg-slate-100" title="Sửa" data-testid="discount-edit" @click="openEdit(d)"><Pencil class="h-4 w-4" /></button>
            <button class="rounded-lg p-1.5 text-rose-600 hover:bg-rose-50" title="Xoá" data-testid="discount-delete" @click="remove(d)"><Trash2 class="h-4 w-4" /></button>
          </div>
        </li>
      </ul>
    </div>
    <p class="text-[11px] text-slate-400">Mẹo: link dạng <code>…/?discount=MÃ</code> tự lưu mã khi khách mở trang và tự áp dụng ở bước thanh toán, tiện để gắn vào quảng cáo.</p>
  </div>
</template>
