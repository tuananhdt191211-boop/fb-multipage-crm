<script setup lang="ts">
// Tự động đăng: gắn kênh nguồn (TikTok / YouTube / Fanpage) vào Fanpage của mình, hệ thống tự lấy video mới → AI viết lại chú thích → đăng theo lịch.
// Trang này: danh sách luật (bật / tắt, chạy ngay, sửa, xoá), nhật ký từng video, nút tạm dừng khẩn cấp. Tự làm mới mỗi 30 giây.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { AlertTriangle, Bot, ExternalLink, Loader2, Pause, Pencil, Play, Plus, RefreshCw, Trash2 } from 'lucide-vue-next'
import { safeImg } from '../lib/safeUrl'
import {
  autoApi,
  fmtTime,
  platformClass,
  platformLabel,
  statusInfo,
  type AutoItem,
  type AutoOverview,
  type AutoRule
} from '../lib/autopost'
import AutoRuleDialog from '../components/AutoRuleDialog.vue'

const data = ref<AutoOverview | null>(null)
const items = ref<AutoItem[]>([])
const loading = ref(true)
const errorMsg = ref('')
const flash = ref('')
const busy = ref<string>('') // khoá đang chạy: "rule-1", "item-5", "pause"

const showDialog = ref(false)
const editing = ref<AutoRule | null>(null)

const ruleFilter = ref(0)
const statusFilter = ref('')

let flashTimer: ReturnType<typeof setTimeout> | undefined
function say(msg: string) {
  flash.value = msg
  clearTimeout(flashTimer)
  flashTimer = setTimeout(() => (flash.value = ''), 7000)
}
const apiErr = (e: any, fb: string) => e?.response?.data?.error || fb

async function loadItems() {
  try {
    items.value = await autoApi.items({ rule_id: ruleFilter.value || undefined, status: statusFilter.value || undefined, limit: 60 })
  } catch {
    /* giữ danh sách cũ, lần làm mới sau sẽ thử lại */
  }
}

async function load(initial = false) {
  if (initial) loading.value = true
  try {
    data.value = await autoApi.overview()
    errorMsg.value = ''
  } catch (e) {
    errorMsg.value = apiErr(e, 'Không tải được dữ liệu tự động đăng.')
  } finally {
    loading.value = false
  }
  await loadItems()
}

let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  void load(true)
  timer = setInterval(() => {
    if (!document.hidden && !showDialog.value) void load()
  }, 30000)
})
onBeforeUnmount(() => {
  clearInterval(timer)
  clearTimeout(flashTimer)
})
watch([ruleFilter, statusFilter], () => void loadItems())

const rules = computed(() => data.value?.rules || [])
const activeCount = computed(() => rules.value.filter((r) => r.is_active).length)
const canAdd = computed(() => rules.value.length < (data.value?.max_rules || 10))

function openCreate() {
  editing.value = null
  showDialog.value = true
}
function openEdit(r: AutoRule) {
  editing.value = r
  showDialog.value = true
}
async function onSaved(msg: string) {
  showDialog.value = false
  say(msg)
  await load()
}

async function run(key: string, fn: () => Promise<{ message: string }>, fb: string) {
  if (busy.value) return
  busy.value = key
  try {
    const r = await fn()
    say(r.message)
    await load()
  } catch (e) {
    errorMsg.value = apiErr(e, fb)
  } finally {
    busy.value = ''
  }
}

const toggle = (r: AutoRule) => run(`rule-${r.id}`, () => autoApi.setActive(r.id, !r.is_active), 'Không đổi được trạng thái luật.')
const runNow = (r: AutoRule) => run(`rule-${r.id}`, () => autoApi.runNow(r.id), 'Không chạy được luật.')
const retry = (it: AutoItem) => run(`item-${it.id}`, () => autoApi.retryItem(it.id), 'Không thử lại được.')
const skip = (it: AutoItem) => run(`item-${it.id}`, () => autoApi.skipItem(it.id), 'Không bỏ qua được.')

async function remove(r: AutoRule) {
  if (!window.confirm('Xoá luật này? Các bài đã đăng lên Fanpage vẫn giữ nguyên, các bài chưa đăng sẽ bị huỷ.')) return
  await run(`rule-${r.id}`, () => autoApi.deleteRule(r.id), 'Không xoá được luật.')
}

async function pauseAll() {
  if (!window.confirm('Tạm dừng TẤT CẢ luật và gỡ các bài chưa đăng khỏi lịch?')) return
  await run('pause', () => autoApi.pauseAll(), 'Không tạm dừng được.')
}

function ruleState(r: AutoRule): { label: string; cls: string } {
  if (r.is_active) return { label: 'Đang chạy', cls: 'bg-emerald-100 text-emerald-700' }
  if (r.consec_fails >= 3) return { label: 'Tự tạm dừng do lỗi', cls: 'bg-rose-100 text-rose-700' }
  return { label: 'Tạm dừng', cls: 'bg-slate-200 text-slate-600' }
}

const hh = (h: number) => `${String(h % 24).padStart(2, '0')}:00`
const gapText = (m: number) => (m % 60 === 0 ? `${m / 60} giờ` : `${m} phút`)
const itemTime = (it: AutoItem, r?: AutoRule) => fmtTime(it.scheduled_for || it.source_time, r?.timezone || 'Asia/Ho_Chi_Minh')
const ruleOf = (id: number) => rules.value.find((r) => r.id === id)

const sel = 'rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-bold text-slate-600'
</script>

<template>
  <div class="min-h-screen bg-slate-50 text-slate-900">
    <div class="mx-auto max-w-5xl space-y-5 px-4 py-8">
      <!-- Đầu trang -->
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div class="max-w-2xl">
          <h1 class="flex items-center gap-2 text-xl font-extrabold"><Bot class="h-6 w-6 text-emerald-600" /> Tự động đăng</h1>
          <p class="mt-1 text-sm text-slate-500">Gắn một kênh TikTok / YouTube / Fanpage vào Fanpage của bạn. Hệ thống tự lấy video mới, tự viết lại chú thích bằng AI và tự đăng theo lịch — bạn không cần làm gì thêm.</p>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <button class="inline-flex items-center gap-2 rounded-xl border border-rose-200 bg-white px-3 py-2 text-xs font-bold text-rose-600 hover:bg-rose-50 disabled:opacity-50" :disabled="!!busy || !rules.length" data-testid="pause-all" @click="pauseAll">
            <Pause class="h-4 w-4" /> Tạm dừng tất cả
          </button>
          <button class="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-4 py-2 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-50" :disabled="!canAdd" data-testid="create-rule" @click="openCreate">
            <Plus class="h-4 w-4" /> Tạo luật
          </button>
        </div>
      </div>

      <p v-if="errorMsg" class="rounded-xl bg-rose-50 px-4 py-2 text-sm font-semibold text-rose-600" data-testid="auto-error">{{ errorMsg }}</p>
      <p v-if="flash" class="rounded-xl bg-emerald-50 px-4 py-2 text-sm font-semibold text-emerald-700" data-testid="auto-flash">{{ flash }}</p>

      <!-- Tình trạng hệ thống -->
      <div v-if="data && (!data.ai_ready || !data.ytdlp_ready)" class="space-y-1 rounded-xl border border-amber-200 bg-amber-50 px-4 py-3 text-xs leading-relaxed text-amber-900" data-testid="auto-notices">
        <p v-if="!data.ai_ready" class="flex items-start gap-2"><AlertTriangle class="mt-0.5 h-3.5 w-3.5 shrink-0" /> <span>Chưa cấu hình AI nên chú thích sẽ dùng nội dung gốc của video.</span></p>
        <p v-if="!data.ytdlp_ready" class="flex items-start gap-2"><AlertTriangle class="mt-0.5 h-3.5 w-3.5 shrink-0" /> <span>Máy chủ chưa cài yt-dlp: video TikTok vẫn tải được, còn video YouTube / Facebook cần yt-dlp (bản chạy trên Render đã cài sẵn).</span></p>
      </div>

      <div v-if="loading" class="flex items-center justify-center gap-2 py-24 text-sm text-slate-500"><Loader2 class="h-5 w-5 animate-spin text-emerald-600" /> Đang tải...</div>

      <template v-else-if="data">
        <!-- Chưa có luật -->
        <div v-if="!rules.length" class="space-y-4 rounded-2xl border border-dashed border-slate-300 bg-white p-8 text-center" data-testid="auto-empty">
          <div class="text-base font-extrabold">Chưa có luật tự động đăng nào</div>
          <ol class="mx-auto max-w-md space-y-1.5 text-left text-sm text-slate-600">
            <li><strong>1.</strong> Bấm “Tạo luật” rồi dán link kênh TikTok / YouTube / Fanpage nguồn.</li>
            <li><strong>2.</strong> Chọn Fanpage muốn đăng và lịch đăng (đã có sẵn mặc định an toàn).</li>
            <li><strong>3.</strong> Xong — từ giờ video mới của kênh nguồn tự được đăng lên Fanpage.</li>
          </ol>
          <button class="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-5 py-2.5 text-sm font-bold text-white hover:bg-emerald-700" @click="openCreate"><Plus class="h-4 w-4" /> Tạo luật đầu tiên</button>
        </div>

        <!-- Danh sách luật -->
        <ul v-else class="space-y-3" data-testid="rule-list">
          <li v-for="r in rules" :key="r.id" class="space-y-3 rounded-2xl border border-slate-200 bg-white p-4" :data-testid="`rule-${r.id}`" :data-active="r.is_active">
            <div class="flex flex-wrap items-center gap-3">
              <img v-if="r.source && safeImg(r.source.avatar_url)" :src="safeImg(r.source.avatar_url)" alt="" referrerpolicy="no-referrer" class="h-11 w-11 shrink-0 rounded-full object-cover" />
              <span v-else class="flex h-11 w-11 shrink-0 items-center justify-center rounded-full bg-slate-100 text-xs font-extrabold text-slate-500">{{ (r.source?.name || '?').slice(0, 1).toUpperCase() }}</span>
              <div class="min-w-0 flex-1">
                <div class="flex flex-wrap items-center gap-2">
                  <span class="truncate text-sm font-extrabold" data-i18n="skip">{{ r.name }}</span>
                  <span v-if="r.source" class="rounded-full px-2 py-0.5 text-[10px] font-bold" :class="platformClass(r.source.platform)">{{ platformLabel(r.source.platform) }}</span>
                  <span class="rounded-full px-2 py-0.5 text-[10px] font-extrabold" :class="ruleState(r).cls" data-testid="rule-state">{{ ruleState(r).label }}</span>
                </div>
                <div class="mt-0.5 flex flex-wrap items-center gap-x-1.5 text-xs text-slate-500">
                  <span>Đăng lên:</span><span class="font-semibold text-slate-700" data-i18n="skip">{{ r.page_names.join(', ') || '—' }}</span>
                </div>
              </div>
              <button
                type="button"
                role="switch"
                :aria-checked="r.is_active"
                class="relative h-7 w-12 shrink-0 rounded-full transition disabled:opacity-50"
                :class="r.is_active ? 'bg-emerald-500' : 'bg-slate-300'"
                :disabled="!!busy"
                :title="r.is_active ? 'Tạm dừng luật' : 'Bật luật'"
                data-testid="rule-toggle"
                @click="toggle(r)"
              >
                <span class="absolute top-0.5 h-6 w-6 rounded-full bg-white shadow transition-all" :class="r.is_active ? 'left-[22px]' : 'left-0.5'" />
              </button>
            </div>

            <div class="flex flex-wrap gap-2 text-xs font-bold">
              <span class="rounded-full bg-slate-100 px-2.5 py-1 text-slate-700" data-testid="rule-today">Hôm nay {{ r.today }}/{{ r.daily_limit }}</span>
              <span class="rounded-full bg-slate-100 px-2.5 py-1 text-slate-700">Đang chờ {{ r.queued }}</span>
              <span class="rounded-full bg-indigo-50 px-2.5 py-1 text-indigo-700">Đã lên lịch {{ r.scheduled }}</span>
              <span class="rounded-full bg-emerald-50 px-2.5 py-1 text-emerald-700">Đã đăng {{ r.total_posted }}</span>
              <span v-if="r.failed" class="rounded-full bg-rose-50 px-2.5 py-1 text-rose-700">Lỗi {{ r.failed }}</span>
            </div>

            <p class="text-xs leading-relaxed text-slate-500">
              <span>Khung giờ {{ hh(r.window_start) }}–{{ hh(r.window_end) }}</span> · <span>cách nhau ít nhất {{ gapText(r.min_gap_min) }}</span> ·
              <span>{{ r.caption_mode === 'ai' ? 'AI viết lại chú thích' : 'Giữ chú thích gốc' }}</span>
              <template v-if="r.last_sync_at"> · <span>Quét lần cuối {{ fmtTime(r.last_sync_at, r.timezone) }}</span></template>
              <template v-if="r.is_active && fmtTime(r.next_check_at, r.timezone)"> · <span>lần kế tiếp {{ fmtTime(r.next_check_at, r.timezone) }}</span></template>
            </p>

            <p v-if="r.last_error" class="flex items-start gap-2 rounded-lg bg-rose-50 px-3 py-2 text-xs font-semibold text-rose-700" data-testid="rule-last-error"><AlertTriangle class="mt-0.5 h-3.5 w-3.5 shrink-0" /> <span data-i18n="skip">{{ r.last_error }}</span></p>

            <div class="flex flex-wrap gap-2">
              <button class="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 px-3 py-1.5 text-xs font-bold hover:bg-slate-50 disabled:opacity-50" :disabled="!!busy || !r.is_active" data-testid="rule-run" @click="runNow(r)">
                <Loader2 v-if="busy === `rule-${r.id}`" class="h-3.5 w-3.5 animate-spin" /><Play v-else class="h-3.5 w-3.5" /> Chạy ngay
              </button>
              <button class="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 px-3 py-1.5 text-xs font-bold hover:bg-slate-50" data-testid="rule-edit" @click="openEdit(r)"><Pencil class="h-3.5 w-3.5" /> Sửa</button>
              <button class="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 px-3 py-1.5 text-xs font-bold hover:bg-slate-50" @click="ruleFilter = ruleFilter === r.id ? 0 : r.id">{{ ruleFilter === r.id ? 'Xem mọi luật' : 'Chỉ xem nhật ký luật này' }}</button>
              <button class="ml-auto inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-bold text-rose-600 hover:bg-rose-50" :disabled="!!busy" data-testid="rule-delete" @click="remove(r)"><Trash2 class="h-3.5 w-3.5" /> Xoá</button>
            </div>
          </li>
        </ul>

        <!-- Nhật ký -->
        <section v-if="rules.length" class="space-y-3" data-testid="auto-log">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <h2 class="text-sm font-extrabold">Nhật ký video <span class="font-semibold text-slate-400">({{ activeCount }}/{{ rules.length }} luật đang chạy)</span></h2>
            <div class="flex flex-wrap items-center gap-2">
              <select v-model.number="ruleFilter" :class="sel" data-testid="log-rule">
                <option :value="0">Mọi luật</option>
                <option v-for="r in rules" :key="r.id" :value="r.id" data-i18n="skip">{{ r.name }}</option>
              </select>
              <select v-model="statusFilter" :class="sel" data-testid="log-status">
                <option value="">Mọi trạng thái</option>
                <option value="queued">Đang chờ</option>
                <option value="scheduled">Đã lên lịch</option>
                <option value="published">Đã đăng</option>
                <option value="failed">Lỗi</option>
                <option value="skipped">Bỏ qua</option>
              </select>
              <button class="rounded-lg border border-slate-200 bg-white p-2 hover:bg-slate-50" title="Làm mới" @click="load()"><RefreshCw class="h-4 w-4" /></button>
            </div>
          </div>

          <div v-if="!items.length" class="rounded-2xl border border-dashed border-slate-300 bg-white py-10 text-center text-sm text-slate-500" data-testid="log-empty">Chưa có video nào. Khi kênh nguồn có video mới, chúng sẽ hiện ở đây.</div>
          <ul v-else class="space-y-2" data-testid="log-list">
            <li v-for="it in items" :key="it.id" class="flex gap-3 rounded-2xl border border-slate-200 bg-white p-3" :data-testid="`item-${it.id}`" :data-status="it.status">
              <img v-if="safeImg(it.cover)" :src="safeImg(it.cover)" alt="" loading="lazy" referrerpolicy="no-referrer" class="h-16 w-12 shrink-0 rounded-lg bg-slate-100 object-cover" />
              <span v-else class="h-16 w-12 shrink-0 rounded-lg bg-slate-100" />
              <div class="min-w-0 flex-1 space-y-1">
                <div class="flex flex-wrap items-center gap-2">
                  <span class="rounded-full px-2 py-0.5 text-[10px] font-extrabold" :class="statusInfo(it.status).cls">{{ statusInfo(it.status).label }}</span>
                  <span class="text-[11px] text-slate-400" data-i18n="skip">{{ it.rule_name }}</span>
                  <span v-if="itemTime(it, ruleOf(it.rule_id))" class="text-[11px] text-slate-400" data-i18n="skip">{{ itemTime(it, ruleOf(it.rule_id)) }}</span>
                </div>
                <p class="line-clamp-2 break-words text-sm text-slate-800" data-i18n="skip">{{ it.title || it.source_post_id }}</p>
                <p v-if="it.error" class="text-xs font-semibold text-rose-600" data-i18n="skip">{{ it.error }}</p>
                <p v-if="it.note" class="text-xs text-amber-700" data-i18n="skip">{{ it.note }}</p>
              </div>
              <div class="flex shrink-0 flex-col items-end justify-center gap-1">
                <a v-if="it.source_url" :href="it.source_url" target="_blank" rel="noopener noreferrer" class="inline-flex items-center gap-1 text-[11px] font-bold text-slate-500 hover:text-indigo-700"><ExternalLink class="h-3 w-3" /> Xem gốc</a>
                <a v-for="u in it.post_urls" :key="u" :href="u" target="_blank" rel="noopener noreferrer" class="inline-flex items-center gap-1 text-[11px] font-bold text-emerald-700 hover:underline"><ExternalLink class="h-3 w-3" /> Xem bài đã đăng</a>
                <button v-if="it.status === 'failed' || it.status === 'skipped'" class="rounded-lg border border-slate-200 px-2 py-1 text-[11px] font-bold hover:bg-slate-50 disabled:opacity-50" :disabled="!!busy" data-testid="item-retry" @click="retry(it)">Thử lại</button>
                <button v-if="it.status === 'queued' || it.status === 'failed' || it.status === 'scheduled'" class="rounded-lg px-2 py-1 text-[11px] font-bold text-slate-500 hover:bg-slate-100 disabled:opacity-50" :disabled="!!busy" data-testid="item-skip" @click="skip(it)">Bỏ qua video</button>
              </div>
            </li>
          </ul>
        </section>
      </template>
    </div>

    <AutoRuleDialog
      v-if="showDialog && data"
      :rule="editing"
      :sources="data.sources"
      :pages="data.pages"
      :timezones="data.timezones"
      :ai-ready="data.ai_ready"
      @close="showDialog = false"
      @saved="onSaved"
    />
  </div>
</template>
