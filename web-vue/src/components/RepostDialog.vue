<script setup lang="ts">
// Sửa chữ các bài đã chọn, chọn Fanpage và khung giờ rồi đưa vào lịch đăng.
import { computed, ref } from 'vue'
import { Loader2, Sparkles, Undo2, X } from 'lucide-vue-next'
import { safeImg } from '../lib/safeUrl'
import { apiErr, kindLabel, mediaSrc, repostApi, type RepostItem, type RepostPage } from '../lib/reposts'

const props = defineProps<{ items: RepostItem[]; pages: RepostPage[]; aiReady: boolean }>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'drop', key: string): void; (e: 'done', r: { count: number; first: string; last: string; keys: string[] }): void }>()

const original = (i: RepostItem) => (i.link && !i.text.includes(i.link) ? `${i.text}\n\n${i.link}`.trim() : i.text)
const captions = ref<Record<string, string>>(Object.fromEntries(props.items.map((i) => [i.key, original(i)])))

const pageIds = ref<string[]>(props.pages.length === 1 ? [props.pages[0]!.page_id] : [])
const spread = ref(false)
const allowSource = ref(false)
const rights = ref(false)
const credit = ref(true)
const append = ref('')
const startAt = ref('')
const fromHour = ref(8)
const toHour = ref(22)
const gap = ref(60)
const daily = ref(5)

const hasOther = computed(() => props.items.some((i) => !i.own))
const sourceClash = computed(() => props.items.some((i) => i.own && pageIds.value.includes(i.page_id)))
const allPages = computed(() => props.pages.length > 0 && pageIds.value.length === props.pages.length)
const toggleAll = () => (pageIds.value = allPages.value ? [] : props.pages.map((p) => p.page_id))

// ---- AI viết lại
const style = ref('')
const rewriting = ref<string[]>([])
const aiErr = ref('')
const aiLeft = ref(0)
async function rewrite(i: RepostItem): Promise<boolean> {
  if (rewriting.value.includes(i.key)) return true
  rewriting.value.push(i.key)
  try {
    captions.value[i.key] = await repostApi.rewrite(original(i), style.value)
    return true
  } catch (e) {
    aiErr.value = apiErr(e, 'AI chưa viết lại được, hãy thử lại.')
    return false
  } finally {
    rewriting.value = rewriting.value.filter((k) => k !== i.key)
  }
}
async function rewriteOne(i: RepostItem) {
  aiErr.value = ''
  await rewrite(i)
}
async function rewriteAll() {
  aiErr.value = ''
  const list = props.items.filter((i) => i.text)
  aiLeft.value = list.length
  for (const i of list) {
    if (!(await rewrite(i))) break // lỗi thì dừng, không gọi AI tiếp vô ích
    aiLeft.value--
  }
  aiLeft.value = 0
}

// ---- Lên lịch
const saving = ref(false)
const err = ref('')
async function save() {
  err.value = ''
  if (!pageIds.value.length) return void (err.value = 'Vui lòng chọn ít nhất 1 Fanpage để đăng.')
  if (hasOther.value && !rights.value) return void (err.value = 'Hãy xác nhận bạn được phép dùng lại các bài không phải của Fanpage bạn.')
  if (toHour.value <= fromHour.value) return void (err.value = 'Giờ kết thúc phải sau giờ bắt đầu.')
  saving.value = true
  const keys = props.items.map((i) => i.key)
  try {
    const r = await repostApi.schedule({
      items: props.items.map((i) => ({ source_id: i.source_id, page_name: i.page_name, caption: captions.value[i.key] || '', media: i.media })),
      page_ids: pageIds.value,
      spread: spread.value,
      allow_source: allowSource.value,
      rights: rights.value,
      credit: credit.value,
      append_text: append.value,
      start_at: startAt.value ? new Date(startAt.value).toISOString() : '',
      from_hour: fromHour.value,
      to_hour: toHour.value,
      gap_min: gap.value,
      daily_limit: daily.value
    })
    emit('done', { ...r, keys })
  } catch (e) {
    err.value = apiErr(e, 'Không lên lịch được. Hãy thử lại.')
  } finally {
    saving.value = false
  }
}

const hours = Array.from({ length: 24 }, (_, i) => i)
const hh = (h: number) => `${String(h).padStart(2, '0')}:00`
const gaps = [
  { v: 15, label: '15 phút' },
  { v: 30, label: '30 phút' },
  { v: 60, label: '1 giờ' },
  { v: 120, label: '2 giờ' },
  { v: 180, label: '3 giờ' },
  { v: 360, label: '6 giờ' }
]
const inp = 'w-full rounded-lg border border-slate-200 bg-white px-3 py-2 text-sm font-normal text-slate-900 focus:border-emerald-500 focus:outline-none'
const lbl = 'block space-y-1 text-xs font-bold text-slate-600'
const sec = 'space-y-3 rounded-2xl border border-slate-200 bg-white p-4'
</script>

<template>
  <div class="fixed inset-0 z-50 flex items-start justify-center overflow-y-auto bg-slate-900/50 p-3 sm:p-8" data-testid="repost-dialog">
    <div class="w-full max-w-3xl space-y-4 rounded-3xl bg-slate-50 p-4 shadow-2xl sm:p-5">
      <div class="flex items-center justify-between">
        <h2 class="text-lg font-extrabold">Sửa và lên lịch {{ items.length }} bài</h2>
        <button class="rounded-lg p-1.5 hover:bg-slate-200" aria-label="Đóng" @click="emit('close')"><X class="h-5 w-5" /></button>
      </div>

      <section :class="sec">
        <div class="text-sm font-extrabold">1. Nội dung</div>
        <div v-if="aiReady" class="flex flex-col gap-2 sm:flex-row">
          <input v-model="style" maxlength="1000" :class="inp" placeholder="Dặn AI (không bắt buộc). Vd: giọng thân thiện, xưng mình" />
          <button class="inline-flex shrink-0 items-center justify-center gap-1.5 rounded-lg bg-indigo-600 px-3 py-2 text-xs font-bold text-white hover:bg-indigo-700 disabled:opacity-50" :disabled="aiLeft > 0" data-testid="rewrite-all" @click="rewriteAll">
            <Loader2 v-if="aiLeft" class="h-3.5 w-3.5 animate-spin" /><Sparkles v-else class="h-3.5 w-3.5" />
            <span v-if="aiLeft">Còn {{ aiLeft }} bài</span><span v-else>AI viết lại tất cả</span>
          </button>
        </div>
        <p v-else class="text-xs font-semibold text-amber-700">Chưa cấu hình AI nên bạn sửa chữ bằng tay.</p>
        <p v-if="aiErr" class="text-xs font-semibold text-rose-600">{{ aiErr }}</p>
        <ul class="max-h-[46vh] space-y-3 overflow-y-auto pr-1">
          <li v-for="i in items" :key="i.key" class="flex gap-3 rounded-xl border border-slate-200 p-3" data-testid="repost-row">
            <img v-if="safeImg(mediaSrc(i.thumb))" :src="safeImg(mediaSrc(i.thumb))" alt="" referrerpolicy="no-referrer" class="h-20 w-20 shrink-0 rounded-lg bg-slate-100 object-cover" />
            <div class="min-w-0 flex-1 space-y-1.5">
              <div class="flex flex-wrap items-center gap-x-2 gap-y-1 text-[11px] text-slate-500">
                <span class="font-bold">{{ kindLabel[i.kind] }}</span>
                <span v-if="i.media.length > 1">{{ i.media.length }} ảnh</span>
                <span class="truncate" data-i18n="skip">{{ i.page_name }}</span>
                <span class="ml-auto flex items-center gap-1">
                  <button v-if="captions[i.key] !== original(i)" class="inline-flex items-center gap-1 rounded-md px-2 py-1 font-bold hover:bg-slate-100" @click="captions[i.key] = original(i)"><Undo2 class="h-3 w-3" /> Chữ gốc</button>
                  <button v-if="aiReady && i.text" class="inline-flex items-center gap-1 rounded-md px-2 py-1 font-bold text-indigo-700 hover:bg-indigo-50 disabled:opacity-50" :disabled="rewriting.includes(i.key)" @click="rewriteOne(i)">
                    <Loader2 v-if="rewriting.includes(i.key)" class="h-3 w-3 animate-spin" /><Sparkles v-else class="h-3 w-3" /> Viết lại
                  </button>
                  <button class="rounded-md p-1 hover:bg-slate-100" aria-label="Bỏ bài này" title="Bỏ bài này" @click="emit('drop', i.key)"><X class="h-3.5 w-3.5" /></button>
                </span>
              </div>
              <textarea v-model="captions[i.key]" rows="4" maxlength="5000" :class="inp" data-testid="repost-caption" />
            </div>
          </li>
        </ul>
        <label :class="lbl"><span>Câu thêm vào cuối mọi bài (không bắt buộc)</span><input v-model="append" maxlength="1000" :class="inp" placeholder="Vd: Inbox ngay để được tư vấn · ĐT 0901 234 567" /></label>
        <div v-if="hasOther" class="space-y-2 rounded-xl bg-amber-50 p-3 text-sm text-amber-900">
          <label class="flex items-start gap-2 font-semibold"><input v-model="rights" type="checkbox" class="mt-1" data-testid="repost-rights" /> <span>Tôi được chủ bài cho phép dùng lại các bài không phải của Fanpage tôi.</span></label>
          <label class="flex items-start gap-2"><input v-model="credit" type="checkbox" class="mt-1" /> <span>Ghi nguồn ở cuối các bài đó</span></label>
          <p class="text-xs">Đăng lại bài của người khác khi chưa xin phép có thể bị báo cáo bản quyền, Facebook gỡ bài hoặc hạn chế Fanpage.</p>
        </div>
      </section>

      <section :class="sec">
        <div class="flex items-center justify-between">
          <div class="text-sm font-extrabold">2. Đăng lên Fanpage</div>
          <button v-if="pages.length > 1" class="text-xs font-bold text-emerald-700 hover:underline" data-testid="dest-all" @click="toggleAll">{{ allPages ? 'Bỏ chọn tất cả' : 'Chọn tất cả' }}</button>
        </div>
        <div class="grid max-h-48 gap-2 overflow-y-auto sm:grid-cols-2">
          <label v-for="p in pages" :key="p.page_id" class="flex cursor-pointer items-center gap-2 rounded-xl border px-3 py-2 text-sm" :class="pageIds.includes(p.page_id) ? 'border-emerald-500 bg-emerald-50' : 'border-slate-200'">
            <input v-model="pageIds" type="checkbox" :value="p.page_id" :data-testid="`dest-${p.page_id}`" />
            <span class="truncate font-semibold" data-i18n="skip">{{ p.name }}</span>
          </label>
        </div>
        <div v-if="pageIds.length > 1" class="flex flex-wrap gap-x-5 gap-y-2 text-sm">
          <label class="flex items-center gap-2"><input v-model="spread" type="radio" :value="false" /> <span>Mỗi bài lên mọi Fanpage đã chọn</span></label>
          <label class="flex items-center gap-2"><input v-model="spread" type="radio" :value="true" data-testid="dest-spread" /> <span>Chia đều, mỗi bài một Fanpage</span></label>
        </div>
        <label v-if="sourceClash" class="flex items-start gap-2 text-sm"><input v-model="allowSource" type="checkbox" class="mt-1" data-testid="allow-source" /> <span>Đăng lại lên cả Fanpage gốc của bài (mặc định bỏ qua để không trùng)</span></label>
      </section>

      <section :class="sec">
        <div class="text-sm font-extrabold">3. Giờ đăng <span class="text-xs font-semibold text-slate-500">(giờ Việt Nam)</span></div>
        <div class="grid grid-cols-2 gap-3 sm:grid-cols-4">
          <label :class="lbl"><span>Từ giờ</span><select v-model.number="fromHour" :class="inp"><option v-for="h in hours" :key="h" :value="h">{{ hh(h) }}</option></select></label>
          <label :class="lbl"><span>Đến giờ</span><select v-model.number="toHour" :class="inp"><option v-for="h in hours" :key="h" :value="h + 1">{{ hh(h + 1) }}</option></select></label>
          <label :class="lbl"><span>Cách nhau</span><select v-model.number="gap" :class="inp"><option v-for="g in gaps" :key="g.v" :value="g.v">{{ g.label }}</option></select></label>
          <label :class="lbl"><span>Bài mỗi ngày, mỗi Fanpage</span><input v-model.number="daily" type="number" min="1" max="25" :class="inp" data-testid="repost-daily" /></label>
        </div>
        <label :class="lbl"><span>Bắt đầu từ (để trống = từ bây giờ, theo giờ máy bạn)</span><input v-model="startAt" type="datetime-local" :class="inp" /></label>
      </section>

      <p v-if="err" class="rounded-xl bg-rose-50 px-4 py-2 text-sm font-semibold text-rose-600" data-testid="repost-error">{{ err }}</p>
      <div class="flex justify-end gap-2">
        <button class="rounded-xl border border-slate-200 bg-white px-4 py-2 text-sm font-bold hover:bg-slate-100" @click="emit('close')">Quay lại</button>
        <button class="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-5 py-2 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-50" :disabled="saving || aiLeft > 0 || !items.length" data-testid="repost-save" @click="save">
          <Loader2 v-if="saving" class="h-4 w-4 animate-spin" /> Duyệt và lên lịch
        </button>
      </div>
    </div>
  </div>
</template>
