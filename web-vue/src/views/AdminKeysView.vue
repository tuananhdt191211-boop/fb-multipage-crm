<script setup lang="ts">
// Admin: điền khoá Muse, Gemini và kho Cloudflare R2 ngay trong app. Ô khoá luôn để trống; khoá đã lưu chỉ hiện 4 ký tự cuối.
import { onMounted, reactive, ref } from 'vue'
import { CheckCircle2, ExternalLink, KeyRound, Loader2 } from 'lucide-vue-next'
import { api } from '../lib/api'

type GroupKey = 'muse' | 'gemini' | 'r2'
interface GroupState {
  source: '' | 'app' | 'env'
  ready: boolean
  values: Record<string, string>
  hints: Record<string, string>
}
interface Field {
  name: string
  label: string
  secret?: boolean
  placeholder: string
}

const groups: { key: GroupKey; title: string; about: string; link: string; linkLabel: string; fields: Field[] }[] = [
  {
    key: 'muse',
    title: 'Muse của Meta',
    about: 'Tạo ảnh AI (khoảng 0,01 USD mỗi ảnh) và cảnh video AI (khoảng 0,08 USD mỗi giây).',
    link: 'https://dev.meta.ai',
    linkLabel: 'Lấy khoá Muse',
    fields: [{ name: 'MUSE_API_KEY', label: 'API Key', secret: true, placeholder: 'Dán khoá Muse vào đây' }]
  },
  {
    key: 'gemini',
    title: 'Gemini trả phí của Google',
    about: 'Tạo ảnh AI và cảnh video AI. Dự án của khoá phải bật thanh toán. Khoá để trả lời tin nhắn được đặt riêng ở Hộp thư.',
    link: 'https://aistudio.google.com/apikey',
    linkLabel: 'Lấy khoá Gemini',
    fields: [{ name: 'GEMINI_VIDEO_API_KEY', label: 'API Key', secret: true, placeholder: 'Dán khoá Gemini vào đây' }]
  },
  {
    key: 'r2',
    title: 'Kho ảnh và video Cloudflare R2',
    about: 'Giữ ảnh và video không bị mất khi máy chủ khởi động lại.',
    link: 'https://dash.cloudflare.com/?to=/:account/r2',
    linkLabel: 'Mở Cloudflare R2',
    fields: [
      { name: 'R2_ACCOUNT_ID', label: 'Account ID', placeholder: '32 ký tự số và chữ' },
      { name: 'R2_BUCKET', label: 'Tên bucket', placeholder: 'pagepilot-media' },
      { name: 'R2_PUBLIC_URL', label: 'Địa chỉ công khai', placeholder: 'https://pub-xxxx.r2.dev' },
      { name: 'R2_ACCESS_KEY_ID', label: 'Access Key ID', secret: true, placeholder: 'Dán Access Key ID' },
      { name: 'R2_SECRET_ACCESS_KEY', label: 'Secret Access Key', secret: true, placeholder: 'Dán Secret Access Key' }
    ]
  }
]

const state = ref<Record<GroupKey, GroupState> | null>(null)
const form = reactive<Record<string, string>>({})
const busy = ref<GroupKey | ''>('')
const note = reactive<Partial<Record<GroupKey, { ok: boolean; text: string }>>>({})
const loadError = ref('')

async function load() {
  try {
    const s = (await api.get<{ groups: Record<GroupKey, GroupState> }>('/admin/keys')).data.groups
    state.value = s
    for (const g of groups) for (const f of g.fields) form[f.name] = f.secret ? '' : s[g.key].values[f.name] || ''
    loadError.value = ''
  } catch (e: any) {
    loadError.value = e?.response?.data?.error || 'Không tải được danh sách khoá.'
  }
}

const status = (g: GroupKey) => {
  const s = state.value?.[g]
  if (!s?.ready) return 'Chưa có khoá'
  return s.source === 'app' ? 'Đang dùng khoá điền ở đây' : 'Đang dùng khoá đặt trên máy chủ'
}
// Kho R2 cho phép để trống ô khoá đã lưu; các nhóm còn lại chỉ có một ô nên phải điền mới lưu
const canSave = (g: (typeof groups)[number]) => g.fields.every((f) => form[f.name]?.trim() || (g.key === 'r2' && f.secret && state.value?.r2.hints[f.name]))

async function save(g: GroupKey, fields: Field[]) {
  busy.value = g
  delete note[g]
  try {
    const r = await api.put<{ message: string }>(`/admin/keys/${g}`, { values: Object.fromEntries(fields.map((f) => [f.name, form[f.name] || ''])) }, { timeout: 90000 })
    await load()
    note[g] = { ok: true, text: r.data.message }
  } catch (e: any) {
    note[g] = { ok: false, text: e?.response?.data?.error || 'Không lưu được khoá.' }
  } finally {
    busy.value = ''
  }
}

async function remove(g: GroupKey) {
  if (!confirm(g === 'r2' ? 'Gỡ kho R2? Ảnh và video đã lưu trong kho sẽ không mở được trong app cho tới khi bạn điền lại.' : 'Xoá khoá này khỏi app?')) return
  busy.value = g
  delete note[g]
  try {
    const r = await api.delete<{ message: string }>(`/admin/keys/${g}`)
    await load()
    note[g] = { ok: true, text: r.data.message }
  } catch (e: any) {
    note[g] = { ok: false, text: e?.response?.data?.error || 'Không xoá được.' }
  } finally {
    busy.value = ''
  }
}

onMounted(load)
</script>

<template>
  <div class="mx-auto max-w-3xl space-y-5 p-4 sm:p-6">
    <header>
      <h1 class="flex items-center gap-2 text-xl font-extrabold text-slate-900"><KeyRound class="h-6 w-6 text-emerald-600" /> <span>Khoá API</span></h1>
      <p class="mt-1 text-sm text-slate-600">Điền khoá rồi bấm lưu, app thử khoá và dùng ngay. Khoá được mã hoá và áp dụng cho mọi khách hàng trong hệ thống.</p>
    </header>
    <p v-if="loadError" class="rounded-xl bg-rose-50 px-4 py-2 text-sm font-semibold text-rose-700">{{ loadError }}</p>

    <template v-if="state">
      <form v-for="g in groups" :key="g.key" class="space-y-4 rounded-2xl border border-slate-200 bg-white p-4 sm:p-5" autocomplete="off" :data-testid="`keys-${g.key}`" @submit.prevent="save(g.key, g.fields)">
        <div class="flex flex-wrap items-start justify-between gap-2">
          <div class="min-w-0">
            <h2 class="text-base font-extrabold text-slate-900">{{ g.title }}</h2>
            <p class="mt-0.5 text-sm text-slate-600">{{ g.about }}</p>
          </div>
          <span class="inline-flex shrink-0 items-center gap-1 text-xs font-bold" :class="state[g.key].ready ? 'text-emerald-700' : 'text-slate-500'" :data-testid="`status-${g.key}`"><CheckCircle2 v-if="state[g.key].ready" class="h-4 w-4" /> <span>{{ status(g.key) }}</span></span>
        </div>
        <div class="grid gap-3" :class="g.fields.length > 1 ? 'sm:grid-cols-2' : ''">
          <label v-for="f in g.fields" :key="f.name" class="block text-xs font-bold text-slate-600">
            <span>{{ f.label }}</span>
            <input v-model="form[f.name]" :type="f.secret ? 'password' : 'text'" :autocomplete="f.secret ? 'new-password' : 'off'" spellcheck="false" :placeholder="f.placeholder" class="mt-1 w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-sm font-normal text-slate-900" :data-testid="f.name" />
            <span v-if="state[g.key].hints[f.name]" class="mt-1 block font-normal text-slate-500"><span>Đã lưu:</span> <span data-i18n="skip">{{ state[g.key].hints[f.name] }}</span></span>
          </label>
        </div>
        <p v-if="g.key === 'r2' && state.r2.ready" class="text-xs text-slate-500">Để trống ô khoá thì giữ khoá đã lưu. Đổi sang bucket khác thì ảnh, video cũ không tự chuyển theo.</p>
        <p v-if="note[g.key]" class="rounded-xl px-3 py-2 text-sm font-semibold" :class="note[g.key]!.ok ? 'bg-emerald-50 text-emerald-800' : 'bg-rose-50 text-rose-700'" :data-testid="`note-${g.key}`">{{ note[g.key]!.text }}</p>
        <div class="flex flex-wrap items-center gap-3">
          <button type="submit" class="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-4 py-2 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-50" :disabled="!!busy || !canSave(g)" :data-testid="`save-${g.key}`"><Loader2 v-if="busy === g.key" class="h-4 w-4 animate-spin" /> <span>Lưu và thử khoá</span></button>
          <a :href="g.link" target="_blank" rel="noopener" class="inline-flex items-center gap-1 text-sm font-bold text-emerald-700 hover:underline"><span>{{ g.linkLabel }}</span> <ExternalLink class="h-3.5 w-3.5" /></a>
          <button v-if="state[g.key].source === 'app'" type="button" class="ml-auto text-sm font-bold text-rose-600 hover:underline disabled:opacity-50" :disabled="!!busy" @click="remove(g.key)">Xoá khoá</button>
        </div>
      </form>
    </template>
  </div>
</template>
