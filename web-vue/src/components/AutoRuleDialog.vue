<script setup lang="ts">
// Tạo / sửa một luật "Tự động đăng": chọn kênh nguồn, Fanpage đăng, kiểu chú thích, lịch đăng. Mặc định đã an toàn (3 bài/ngày, 8h–22h, cách nhau 2 giờ).
import { computed, ref } from 'vue'
import { Loader2, Plus, X } from 'lucide-vue-next'
import {
  autoApi,
  checkOptions,
  defaultRuleForm,
  gapOptions,
  platformLabel,
  tzLabels,
  type AutoPage,
  type AutoRule,
  type AutoRuleForm,
  type AutoSource
} from '../lib/autopost'

const props = defineProps<{
  rule: AutoRule | null
  sources: AutoSource[]
  pages: AutoPage[]
  timezones: string[]
  aiReady: boolean
}>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'saved', msg: string): void }>()

const isEdit = computed(() => !!props.rule)
const localSources = ref<AutoSource[]>([...props.sources])

function fromRule(r: AutoRule): AutoRuleForm {
  return {
    name: r.name,
    source_id: r.source_id,
    page_ids: [...r.page_ids],
    caption_mode: r.caption_mode,
    caption_style: r.caption_style,
    append_text: r.append_text,
    credit_source: r.credit_source,
    daily_limit: r.daily_limit,
    window_start: r.window_start,
    window_end: r.window_end,
    min_gap_min: r.min_gap_min,
    check_every_min: r.check_every_min,
    timezone: r.timezone,
    min_views: r.min_views,
    backfill_latest: 0
  }
}

const form = ref<AutoRuleForm>(props.rule ? fromRule(props.rule) : defaultRuleForm())
if (!props.rule && localSources.value.length === 1) form.value.source_id = localSources.value[0]!.id
if (!props.rule && props.pages.length === 1) form.value.page_ids = [props.pages[0]!.page_id]

const saving = ref(false)
const err = ref('')

// ---- Thêm kênh nguồn mới ngay trong hộp thoại
const newSource = ref('')
const adding = ref(false)
const addErr = ref('')
async function addSource() {
  const v = newSource.value.trim()
  if (!v || adding.value) return
  adding.value = true
  addErr.value = ''
  try {
    const data = await autoApi.addSource(v)
    const comp = data.competitor as AutoSource | undefined
    if (comp) {
      if (!localSources.value.some((s) => s.id === comp.id)) localSources.value.push(comp)
      form.value.source_id = comp.id
    }
    newSource.value = ''
  } catch (e: any) {
    addErr.value = e?.response?.data?.error || 'Không thêm được kênh. Hãy kiểm tra lại link.'
  } finally {
    adding.value = false
  }
}

function togglePage(id: string) {
  const i = form.value.page_ids.indexOf(id)
  if (i >= 0) form.value.page_ids.splice(i, 1)
  else form.value.page_ids.push(id)
}

const hours = Array.from({ length: 24 }, (_, i) => i)
const endHours = Array.from({ length: 24 }, (_, i) => i + 1)
const hh = (h: number) => `${String(h % 24).padStart(2, '0')}:00`

async function save() {
  err.value = ''
  if (!form.value.source_id) return void (err.value = 'Vui lòng chọn kênh nguồn.')
  if (!form.value.page_ids.length) return void (err.value = 'Vui lòng chọn ít nhất 1 Fanpage để đăng.')
  if (form.value.window_end <= form.value.window_start) return void (err.value = 'Giờ kết thúc phải sau giờ bắt đầu.')
  saving.value = true
  try {
    if (props.rule) {
      await autoApi.updateRule(props.rule.id, form.value)
      emit('saved', 'Đã lưu luật.')
    } else {
      await autoApi.createRule(form.value)
      emit('saved', 'Đã tạo luật. Hệ thống bắt đầu theo dõi kênh nguồn và sẽ tự đăng video mới.')
    }
  } catch (e: any) {
    err.value = e?.response?.data?.error || 'Không lưu được luật. Hãy thử lại.'
  } finally {
    saving.value = false
  }
}

const inp = 'w-full rounded-lg border border-slate-200 bg-white px-3 py-2 text-sm focus:border-indigo-500 focus:outline-none'
const lbl = 'block text-xs font-bold text-slate-600'
const sec = 'space-y-3 rounded-2xl border border-slate-200 bg-white p-4'
</script>

<template>
  <div class="fixed inset-0 z-50 flex items-start justify-center overflow-y-auto bg-slate-900/50 p-4 sm:p-8" data-testid="rule-dialog" @click.self="emit('close')">
    <div class="w-full max-w-2xl space-y-4 rounded-3xl bg-slate-50 p-5 shadow-2xl">
      <div class="flex items-center justify-between">
        <h2 class="text-lg font-extrabold">{{ isEdit ? 'Sửa luật tự động đăng' : 'Tạo luật tự động đăng' }}</h2>
        <button class="rounded-lg p-1.5 hover:bg-slate-200" aria-label="Đóng" @click="emit('close')"><X class="h-5 w-5" /></button>
      </div>

      <!-- 1. Kênh nguồn -->
      <section :class="sec">
        <div class="text-sm font-extrabold">1. Kênh nguồn (nơi lấy video)</div>
        <select v-model.number="form.source_id" :class="inp" data-testid="rule-source">
          <option :value="0">— Chọn kênh —</option>
          <option v-for="s in localSources" :key="s.id" :value="s.id" data-i18n="skip">{{ s.name }} ({{ platformLabel(s.platform) }})</option>
        </select>
        <div class="flex gap-2">
          <input v-model="newSource" :class="inp" placeholder="Dán link kênh TikTok / YouTube / Fanpage hoặc @tên-kênh" data-testid="rule-new-source" @keydown.enter.prevent="addSource" />
          <button type="button" class="inline-flex shrink-0 items-center gap-1.5 rounded-lg border border-indigo-200 bg-indigo-50 px-3 py-2 text-xs font-bold text-indigo-700 hover:bg-indigo-100 disabled:opacity-50" :disabled="adding || !newSource.trim()" data-testid="rule-add-source" @click="addSource">
            <Loader2 v-if="adding" class="h-3.5 w-3.5 animate-spin" /><Plus v-else class="h-3.5 w-3.5" /> Thêm kênh
          </button>
        </div>
        <p v-if="addErr" class="text-xs font-semibold text-rose-600">{{ addErr }}</p>
        <p class="text-[11px] leading-relaxed text-slate-500">Nên dùng kênh của chính bạn hoặc kênh đã được phép. Đăng lại video của người khác dễ vướng bản quyền và Facebook có thể giảm tiếp cận Fanpage.</p>
      </section>

      <!-- 2. Fanpage -->
      <section :class="sec">
        <div class="text-sm font-extrabold">2. Đăng lên Fanpage nào</div>
        <p v-if="!pages.length" class="text-xs font-semibold text-amber-700">Chưa có Fanpage nào đang kết nối. Hãy kết nối Fanpage ở mục Fanpage trước.</p>
        <div class="grid gap-2 sm:grid-cols-2">
          <label v-for="p in pages" :key="p.page_id" class="flex cursor-pointer items-center gap-2 rounded-xl border px-3 py-2 text-sm" :class="form.page_ids.includes(p.page_id) ? 'border-indigo-500 bg-indigo-50' : 'border-slate-200 bg-white'">
            <input type="checkbox" :checked="form.page_ids.includes(p.page_id)" :data-testid="`rule-page-${p.page_id}`" @change="togglePage(p.page_id)" />
            <span class="truncate font-semibold" data-i18n="skip">{{ p.name }}</span>
          </label>
        </div>
      </section>

      <!-- 3. Chú thích -->
      <section :class="sec">
        <div class="text-sm font-extrabold">3. Chú thích bài đăng</div>
        <div class="grid gap-2 sm:grid-cols-2">
          <label class="flex cursor-pointer items-start gap-2 rounded-xl border px-3 py-2 text-sm" :class="form.caption_mode === 'ai' ? 'border-indigo-500 bg-indigo-50' : 'border-slate-200 bg-white'">
            <input v-model="form.caption_mode" type="radio" value="ai" class="mt-1" data-testid="rule-caption-ai" />
            <span><span class="block font-bold">AI viết lại (khuyến nghị)</span><span class="block text-[11px] text-slate-500">Mỗi video một chú thích mới, tự nhiên, không sao chép nguyên văn.</span></span>
          </label>
          <label class="flex cursor-pointer items-start gap-2 rounded-xl border px-3 py-2 text-sm" :class="form.caption_mode === 'original' ? 'border-indigo-500 bg-indigo-50' : 'border-slate-200 bg-white'">
            <input v-model="form.caption_mode" type="radio" value="original" class="mt-1" data-testid="rule-caption-original" />
            <span><span class="block font-bold">Giữ nguyên chú thích gốc</span><span class="block text-[11px] text-slate-500">Dùng đúng nội dung gốc của video.</span></span>
          </label>
        </div>
        <p v-if="form.caption_mode === 'ai' && !aiReady" class="text-xs font-semibold text-amber-700">Chưa cấu hình AI nên hiện tại chú thích sẽ dùng nội dung gốc. Cấu hình AI để bật tự viết lại.</p>
        <label v-if="form.caption_mode === 'ai'" class="block space-y-1">
          <span :class="lbl">Dặn thêm cho AI (không bắt buộc)</span>
          <textarea v-model="form.caption_style" rows="2" maxlength="1000" :class="inp" placeholder="Vd: giọng thân thiện, xưng 'mình', nhắc sản phẩm kem dưỡng da của shop, thêm hashtag #lamdep" data-testid="rule-caption-style" />
        </label>
        <label class="block space-y-1">
          <span :class="lbl">Câu kêu gọi luôn thêm vào cuối bài (không bắt buộc)</span>
          <input v-model="form.append_text" maxlength="1000" :class="inp" placeholder="Vd: Inbox ngay để được tư vấn · ĐT 0901 234 567" data-testid="rule-append" />
        </label>
        <label class="flex items-center gap-2 text-sm font-semibold text-slate-700"><input v-model="form.credit_source" type="checkbox" /> Ghi nguồn ở cuối bài (“Nguồn: tên kênh”)</label>
      </section>

      <!-- 4. Lịch đăng -->
      <section :class="sec">
        <div class="text-sm font-extrabold">4. Lịch đăng tự động</div>
        <div class="grid gap-3 sm:grid-cols-2">
          <label class="block space-y-1">
            <span :class="lbl">Tối đa mỗi ngày</span>
            <select v-model.number="form.daily_limit" :class="inp" data-testid="rule-daily">
              <option v-for="n in [1, 2, 3, 4, 5, 6, 8, 10, 15, 20]" :key="n" :value="n">{{ n }} bài</option>
            </select>
          </label>
          <label class="block space-y-1">
            <span :class="lbl">Hai bài cách nhau ít nhất</span>
            <select v-model.number="form.min_gap_min" :class="inp" data-testid="rule-gap">
              <option v-for="g in gapOptions" :key="g.v" :value="g.v">{{ g.label }}</option>
            </select>
          </label>
          <label class="block space-y-1">
            <span :class="lbl">Chỉ đăng từ giờ</span>
            <select v-model.number="form.window_start" :class="inp" data-testid="rule-from">
              <option v-for="h in hours" :key="h" :value="h">{{ hh(h) }}</option>
            </select>
          </label>
          <label class="block space-y-1">
            <span :class="lbl">… đến giờ</span>
            <select v-model.number="form.window_end" :class="inp" data-testid="rule-to">
              <option v-for="h in endHours" :key="h" :value="h">{{ hh(h) }}</option>
            </select>
          </label>
          <label class="block space-y-1">
            <span :class="lbl">Múi giờ</span>
            <select v-model="form.timezone" :class="inp" data-testid="rule-tz">
              <option v-for="z in timezones" :key="z" :value="z">{{ tzLabels[z] || z }}</option>
            </select>
          </label>
          <label class="block space-y-1">
            <span :class="lbl">Kiểm tra video mới mỗi</span>
            <select v-model.number="form.check_every_min" :class="inp" data-testid="rule-check">
              <option v-for="c in checkOptions" :key="c.v" :value="c.v">{{ c.label }}</option>
            </select>
          </label>
          <label class="block space-y-1">
            <span :class="lbl">Chỉ lấy video có từ … lượt xem</span>
            <input v-model.number="form.min_views" type="number" min="0" :class="inp" data-testid="rule-minviews" />
          </label>
          <label v-if="!isEdit" class="block space-y-1">
            <span :class="lbl">Đăng luôn … video mới nhất đã có sẵn</span>
            <select v-model.number="form.backfill_latest" :class="inp" data-testid="rule-backfill">
              <option v-for="n in [0, 1, 2, 3, 5]" :key="n" :value="n">{{ n === 0 ? 'Không — chỉ đăng video mới từ bây giờ' : n + ' video' }}</option>
            </select>
          </label>
        </div>
        <label class="block space-y-1">
          <span :class="lbl">Tên luật (không bắt buộc)</span>
          <input v-model="form.name" maxlength="120" :class="inp" placeholder="Mặc định lấy theo tên kênh nguồn" data-testid="rule-name" />
        </label>
      </section>

      <p v-if="err" class="rounded-xl bg-rose-50 px-4 py-2 text-sm font-semibold text-rose-600" data-testid="rule-error">{{ err }}</p>
      <div class="flex justify-end gap-2">
        <button class="rounded-xl border border-slate-200 bg-white px-4 py-2 text-sm font-bold hover:bg-slate-100" @click="emit('close')">Huỷ</button>
        <button class="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-5 py-2 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-50" :disabled="saving" data-testid="rule-save" @click="save">
          <Loader2 v-if="saving" class="h-4 w-4 animate-spin" /> {{ isEdit ? 'Lưu luật' : 'Tạo luật và bắt đầu tự động' }}
        </button>
      </div>
    </div>
  </div>
</template>
