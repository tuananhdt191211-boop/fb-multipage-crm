<script setup lang="ts">
// Báo cáo quảng cáo tự gửi qua Telegram và Zalo: nối bot → chọn nơi nhận (từng kênh) → giờ gửi và mục tiêu (dùng chung).
import { computed, onMounted, ref } from 'vue'
import { Loader2, X } from 'lucide-vue-next'
import { adsApi, type AdAlert, type AdAlertInfo, type AlertChannel } from '../lib/ads'

defineProps<{ currencies: string[] }>()
const emit = defineEmits<{ close: [] }>()

const info = ref<AdAlertInfo | null>(null)
const form = ref<AdAlert | null>(null)
type ChatKey = 'chat_id' | 'zalo_chat_id'
type TitleKey = 'chat_title' | 'zalo_chat_title'
const channels: { key: AlertChannel; name: string; bot: 'bot_name' | 'zalo_bot_name'; chat: ChatKey; title: TitleKey }[] = [
  { key: 'telegram', name: 'Telegram', bot: 'bot_name', chat: 'chat_id', title: 'chat_title' },
  { key: 'zalo', name: 'Zalo', bot: 'zalo_bot_name', chat: 'zalo_chat_id', title: 'zalo_chat_title' }
]
const tab = ref<AlertChannel>('telegram')
const ch = computed(() => channels.find((c) => c.key === tab.value)!)
const token = ref('')
const found = ref<Partial<Record<AlertChannel, { id: string; title: string }[]>>>({})
const busy = ref('')
const error = ref('')
const done = ref('')

function take(i: AdAlertInfo) {
  info.value = i
  form.value = { ...i.alert }
}
// Nối / gỡ một kênh không được làm mất nơi nhận vừa chọn nhưng chưa lưu ở kênh kia
function takeChannel(i: AdAlertInfo) {
  const old = form.value
  take(i)
  for (const c of channels) if (old && c.key !== tab.value && i.alert[c.bot]) form.value![c.chat] = old[c.chat]
}
function pick(c: AlertChannel) {
  tab.value = c
  token.value = error.value = done.value = ''
}

async function run(key: string, fn: () => Promise<string | void>, fallback: string) {
  if (busy.value) return
  busy.value = key
  error.value = done.value = ''
  try {
    done.value = (await fn()) || ''
  } catch (e: any) {
    error.value = e?.response?.data?.error || fallback
  } finally {
    busy.value = ''
  }
}

onMounted(() =>
  run('load', async () => {
    take(await adsApi.alert())
    if (!form.value!.bot_name && form.value!.zalo_bot_name) tab.value = 'zalo'
  }, 'Không tải được cài đặt báo cáo.')
)

const connect = () =>
  run('bot', async () => {
    takeChannel(await adsApi.connectBot(tab.value, token.value.trim()))
    token.value = ''
    delete found.value[tab.value]
  }, 'Không nối được bot.')

const removeBot = () =>
  run('remove', async () => {
    if (!window.confirm('Gỡ bot này? Báo cáo qua kênh này sẽ dừng.')) return
    takeChannel(await adsApi.removeBot(tab.value))
    delete found.value[tab.value]
  }, 'Không gỡ được bot.')

const find = () =>
  run('find', async () => {
    const c = ch.value
    // Zalo chỉ trả mỗi tin nhắn một lần: gộp với lần tìm trước để không mất nơi đã thấy
    const old = found.value[c.key] || []
    const now = await adsApi.findChats(c.key)
    const list = [...now, ...old.filter((o) => !now.some((n) => n.id === o.id))]
    found.value = { ...found.value, [c.key]: list }
    if (form.value && !form.value[c.chat] && list[0]) form.value[c.chat] = list[0].id
  }, 'Không tìm được nơi nhận.')

const chatOptions = computed(() => {
  const c = ch.value
  const list = [...(found.value[c.key] || [])]
  const a = info.value?.alert
  if (a?.[c.chat] && !list.some((x) => x.id === a[c.chat])) list.unshift({ id: a[c.chat], title: a[c.title] })
  return list
})

async function persist() {
  const f = form.value!
  for (const k of ['target_roas', 'target_message_cost', 'target_result_cost'] as const) f[k] = Number(f[k]) || 0
  f.zalo_chat_title = found.value.zalo?.find((c) => c.id === f.zalo_chat_id)?.title || f.zalo_chat_title
  take(await adsApi.saveAlert(f))
}
const save = () => run('save', async () => (await persist(), 'Đã lưu.'), 'Không lưu được. Hãy thử lại.')
const sendNow = () =>
  run('send', async () => {
    await persist()
    await adsApi.sendAlert()
    return 'Đã gửi báo cáo.'
  }, 'Không gửi được báo cáo.')

const input = 'w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-sm font-normal'
const ghost = 'inline-flex items-center gap-2 rounded-xl border border-slate-200 px-4 py-2 text-sm font-bold hover:bg-slate-50 disabled:opacity-50'
const main = 'inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-4 py-2 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-50'
</script>

<template>
  <div class="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/50 p-4" @click.self="emit('close')" @keydown.esc="emit('close')">
    <div role="dialog" aria-modal="true" aria-label="Báo cáo quảng cáo tự động" class="max-h-[90vh] w-full max-w-lg space-y-4 overflow-y-auto rounded-2xl bg-white p-5" data-testid="alert-dialog">
      <div class="flex items-center justify-between">
        <h2 class="text-base font-extrabold">Báo cáo quảng cáo tự động</h2>
        <button class="rounded-lg p-1.5 text-slate-500 hover:bg-slate-100" aria-label="Đóng" @click="emit('close')"><X class="h-4 w-4" /></button>
      </div>
      <div v-if="!form" class="flex justify-center py-8"><Loader2 v-if="busy" class="h-5 w-5 animate-spin text-emerald-600" /></div>

      <template v-else>
        <div class="flex gap-2" role="tablist" aria-label="Kênh nhận báo cáo">
          <button v-for="c in channels" :key="c.key" type="button" role="tab" :aria-selected="tab === c.key" class="flex-1 rounded-xl border px-3 py-2 text-sm font-bold" :class="tab === c.key ? 'border-emerald-500 bg-emerald-50 text-emerald-800' : 'border-slate-200 hover:bg-slate-50'" :data-testid="`tab-${c.key}`" @click="pick(c.key)">
            <span data-i18n="skip">{{ c.name }}</span> <span class="text-xs font-normal text-slate-600">{{ form[c.chat] ? 'đã chọn nơi nhận' : form[c.bot] ? 'chưa chọn nơi nhận' : 'chưa nối' }}</span>
          </button>
        </div>

        <!-- Bước 1: nối bot -->
        <form v-if="!form[ch.bot]" class="space-y-3" @submit.prevent="connect">
          <ol v-if="tab === 'telegram'" class="list-decimal space-y-1.5 pl-5 text-sm leading-relaxed text-slate-600">
            <li>Mở Telegram, tìm <a href="https://t.me/BotFather" target="_blank" rel="noopener noreferrer" class="font-bold text-emerald-700 hover:underline" data-i18n="skip">@BotFather</a> <span>rồi gửi lệnh /newbot.</span></li>
            <li>Đặt tên cho bot. BotFather sẽ gửi lại một mã dài.</li>
            <li>Dán mã đó vào ô dưới đây.</li>
          </ol>
          <ol v-else class="list-decimal space-y-1.5 pl-5 text-sm leading-relaxed text-slate-600">
            <li>Mở Zalo, tìm tài khoản Zalo Bot Manager rồi chọn Tạo bot trong menu.</li>
            <li>Đặt tên bắt đầu bằng chữ Bot, ví dụ Bot MyShop. Zalo sẽ nhắn lại Bot Token.</li>
            <li>Dán Bot Token vào ô dưới đây.</li>
          </ol>
          <label class="block space-y-1.5 text-sm font-bold"><span>{{ tab === 'zalo' ? 'Bot Token của Zalo' : 'Mã bot Telegram' }}</span><input v-model="token" autocomplete="off" spellcheck="false" :class="input" data-testid="bot-token" /></label>
          <div class="flex justify-end"><button :class="main" :disabled="!!busy || !token.trim()" data-testid="bot-save"><Loader2 v-if="busy" class="h-4 w-4 animate-spin" /> Nối bot</button></div>
        </form>

        <!-- Bước 2: nơi nhận -->
        <div v-else class="space-y-2">
          <div class="flex items-center justify-between gap-2 rounded-xl bg-slate-50 px-3 py-2 text-sm">
            <a v-if="tab === 'telegram'" :href="`https://t.me/${form.bot_name}`" target="_blank" rel="noopener noreferrer" class="truncate font-bold text-emerald-700 hover:underline" data-i18n="skip">@{{ form.bot_name }}</a>
            <span v-else class="truncate font-bold" data-i18n="skip">{{ form.zalo_bot_name }}</span>
            <button type="button" class="text-xs font-bold text-rose-600 hover:underline" :disabled="!!busy" @click="removeBot">Gỡ bot</button>
          </div>
          <div class="text-sm font-bold">Nơi nhận báo cáo</div>
          <template v-if="!form[ch.chat]">
            <p v-if="tab === 'telegram'" class="text-sm text-slate-600">Mở bot ở trên và bấm Bắt đầu, hoặc thêm bot vào nhóm. Sau đó bấm Tìm nơi nhận.</p>
            <p v-else class="text-sm text-slate-600">Bấm Tìm nơi nhận, rồi mở bot trong Zalo và nhắn cho bot một câu trong vòng 30 giây. Trong nhóm thì phải nhắc tên bot (@).</p>
          </template>
          <div class="flex gap-2">
            <select v-if="chatOptions.length" v-model="form[ch.chat]" :class="input" aria-label="Nơi nhận báo cáo" data-testid="chat"><option v-for="c in chatOptions" :key="c.id" :value="c.id" data-i18n="skip">{{ c.title }}</option></select>
            <button type="button" :class="ghost" class="shrink-0" :disabled="!!busy" data-testid="find-chats" @click="find"><Loader2 v-if="busy === 'find'" class="h-4 w-4 animate-spin" /> Tìm nơi nhận</button>
          </div>
          <p v-if="busy === 'find' && tab === 'zalo'" role="status" class="text-xs font-semibold text-emerald-700">Đang chờ tin nhắn. Hãy nhắn cho bot một câu ngay bây giờ.</p>
          <p v-else-if="found[tab] && !found[tab]!.length" class="text-xs font-semibold text-amber-700">Chưa thấy tin nhắn nào gửi tới bot. Hãy nhắn cho bot một câu rồi tìm lại.</p>
        </div>

        <!-- Bước 3: lịch và mục tiêu -->
        <form v-if="form.chat_id || form.zalo_chat_id" class="space-y-4 border-t border-slate-100 pt-4" @submit.prevent="save">
          <label class="flex items-center gap-2 text-sm font-bold"><input v-model="form.enabled" type="checkbox" class="h-4 w-4 accent-emerald-600" data-testid="enabled" /> <span>Tự gửi mỗi ngày</span></label>
          <div class="grid gap-3 sm:grid-cols-3">
            <label class="space-y-1 text-xs font-bold"><span>Giờ gửi</span><select v-model.number="form.send_hour" :class="input" data-testid="hour"><option v-for="h in 24" :key="h" :value="h - 1" data-i18n="skip">{{ String(h - 1).padStart(2, '0') }}:00</option></select></label>
            <label class="space-y-1 text-xs font-bold"><span>Múi giờ</span><select v-model="form.timezone" :class="input"><option v-for="z in info!.timezones" :key="z" :value="z" data-i18n="skip">{{ z }}</option></select></label>
            <label class="space-y-1 text-xs font-bold"><span>Phân tích</span><select v-model.number="form.days" :class="input"><option :value="1">Hôm qua</option><option :value="3">3 ngày</option><option :value="7">7 ngày</option><option :value="14">14 ngày</option><option :value="30">30 ngày</option></select></label>
          </div>
          <label class="flex items-center gap-2 text-sm"><input v-model="form.use_ai" type="checkbox" class="h-4 w-4 accent-emerald-600" /> <span>Kèm nhận xét của AI</span></label>
          <fieldset class="space-y-2 rounded-xl border border-slate-200 p-3">
            <legend class="px-1 text-sm font-bold">Thế nào là chiến dịch tốt?</legend>
            <p class="text-xs text-slate-500">Để 0 thì hệ thống tự so với các chiến dịch cùng loại trong tài khoản, hoặc với kỳ trước.</p>
            <div class="grid gap-3 sm:grid-cols-2">
              <label class="space-y-1 text-xs font-bold"><span>ROAS từ</span><input v-model.number="form.target_roas" type="number" min="0" step="any" :class="input" data-testid="target-roas" /></label>
              <label class="space-y-1 text-xs font-bold"><span>Loại tiền</span><select v-model="form.target_currency" :class="input"><option v-for="c in currencies" :key="c" :value="c" data-i18n="skip">{{ c }}</option></select></label>
              <label class="space-y-1 text-xs font-bold"><span>Giá mỗi tin nhắn tối đa</span><input v-model.number="form.target_message_cost" type="number" min="0" step="any" :class="input" /></label>
              <label class="space-y-1 text-xs font-bold"><span>Giá mỗi chuyển đổi tối đa</span><input v-model.number="form.target_result_cost" type="number" min="0" step="any" :class="input" /></label>
            </div>
          </fieldset>
          <p v-if="info!.alert.last_error" class="rounded-xl bg-amber-50 px-3 py-2 text-xs text-amber-900"><strong>Lần gửi gần nhất bị lỗi:</strong> <span data-i18n="skip">{{ info!.alert.last_error }}</span></p>
          <div class="flex flex-wrap justify-end gap-2">
            <button type="button" :class="ghost" :disabled="!!busy" data-testid="send-now" @click="sendNow"><Loader2 v-if="busy === 'send'" class="h-4 w-4 animate-spin" /> Gửi thử ngay</button>
            <button :class="main" :disabled="!!busy" data-testid="alert-save"><Loader2 v-if="busy === 'save'" class="h-4 w-4 animate-spin" /> Lưu</button>
          </div>
        </form>
      </template>
      <p v-if="error" role="alert" class="rounded-xl bg-rose-50 px-4 py-2 text-sm font-semibold text-rose-600" data-testid="alert-error">{{ error }}</p>
      <p v-if="done" role="status" class="rounded-xl bg-emerald-50 px-4 py-2 text-sm font-semibold text-emerald-700" data-testid="alert-done">{{ done }}</p>
    </div>
  </div>
</template>
