<script setup lang="ts">
// Tạo hàng loạt: AI chọn kho đoạn hay từ 5–20 video gốc, chủ shop xem lại chữ và chú thích, máy chủ trộn ra nhiều video khác nhau.
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { Layers, Loader2, Sparkles } from 'lucide-vue-next'
import PartPreview from './PartPreview.vue'
import { defaultSpec, buildHookOverlays, videoApi, waitForEdit, type Ratio, type VideoOverview, type VideoPart } from '../../lib/videoStudio'

const props = defineProps<{ data: VideoOverview; uploading: boolean }>()
const emit = defineEmits<{ started: [message: string]; music: [event: Event] }>()

const usable = computed(() => props.data.clips.filter((c) => c.kind !== 'music' && c.status === 'ready' && c.url))
const songs = computed(() => props.data.clips.filter((c) => c.kind === 'music' && !c.prompt?.startsWith('studio-narration-') && c.url))
const off = ref<number[]>([]) // video gốc khách bỏ chọn
const picked = computed(() => usable.value.filter((c) => !off.value.includes(c.id)).slice(0, 20))

const brief = ref('')
const pool = ref<VideoPart[]>([])
const inspecting = ref(0)
const original=ref<VideoPart[]>([])
const shot=computed(()=>pool.value[inspecting.value])
const source=computed(()=>usable.value.find(c=>c.id===shot.value?.clip_id))
const preview=computed(()=>({...defaultSpec(),ratio:ratio.value,fit:fit.value}))
function restorePool(){
  pool.value=original.value.map(p=>({...p}))
  inspecting.value=0
}
function trim(key:'start'|'end',value:string){
  const p=shot.value
  if(!p||!source.value)return
  const n=Number(value)
  if(!Number.isFinite(n))return
  if(key==='start')p.start=Math.max(0,Math.min(n,p.end-.301))
  else p.end=Math.min(source.value.duration_ms/1000,Math.max(n,p.start+.301))
}
const title = ref('')
const summary = ref('')
const note = ref('')
const hooks = ref('')
const captions = ref('')
const busy = ref<'' | 'plan' | 'create'>('')
const error = ref('')

const maxCount = computed(() => (props.data.storage_ready ? 200 : 20))
const count = ref(props.data.storage_ready ? 100 : 20)
const seconds = ref(20)
const ratio = ref<Ratio>('9:16')
const fit = ref<'blur' | 'cover'>('blur')
const mute = ref(false)
const music = ref(0) // 0 = không, -1 = đổi luân phiên mọi bài
const musicVolume = ref(25)

const mode = ref<'schedule' | 'none'>('schedule')
const pageIds = ref<string[]>([])
const perDay = ref(10)
const startDay = ref('')
const fromHour = ref(8)
const toHour = ref(22)

// Đổi video gốc thì kho đoạn cũ không còn đúng
watch(() => picked.value.map((c) => c.id).join(), () => (pool.value = []))

let alive = true
onBeforeUnmount(() => (alive = false))

const lines = (s: string) => s.split('\n').map((x) => x.trim()).filter(Boolean)
// Chú thích có thể nhiều dòng nên ngăn nhau bằng một dòng chỉ có ---
const blocks = (s: string) => s.split(/\n\s*---+\s*\n/).map((x) => x.trim()).filter(Boolean)
const days = computed(() => Math.ceil(count.value / Math.max(1, pageIds.value.length * perDay.value)))
const all = () => (pageIds.value = pageIds.value.length === props.data.pages.length ? [] : props.data.pages.map((p) => p.page_id))
const ready = computed(() => pool.value.length > 1 && count.value >= 1 && count.value <= maxCount.value && (mode.value === 'none' || (pageIds.value.length > 0 && toHour.value > fromHour.value && perDay.value >= 1 && perDay.value <= 25)))
const apiErr = (e: any, fb: string) => e?.response?.data?.error || fb

async function prepare() {
  busy.value = 'plan'
  error.value = ''
  try {
    const plan = await waitForEdit(await videoApi.startEdit({ clip_ids: picked.value.map((c) => c.id), seconds: 30, brief: brief.value, batch: true }), () => alive)
    if (!alive) return
    if (plan.status === 'failed') {
      error.value = plan.error
      return
    }
    original.value = plan.clips.map(p=>({...p,role:p.role||''}))
    restorePool()
    title.value = plan.title || title.value
    summary.value = plan.summary
    note.value = plan.note
    if (plan.hooks?.length) hooks.value = plan.hooks.join('\n')
    if (plan.captions?.length) captions.value = plan.captions.join('\n---\n')
  } catch (e) {
    error.value = apiErr(e, 'Không chọn được đoạn hay, hãy thử lại.')
  } finally {
    busy.value = ''
  }
}

async function create() {
  busy.value = 'create'
  error.value = ''
  const texts = lines(hooks.value).slice(0, 40)
  try {
    const r = await videoApi.createBatch({
      title: title.value,
      ratio: ratio.value,
      fit: fit.value,
      enhance: true,
      loudness: true,
      mute: mute.value,
      pool: pool.value,
      hooks: texts,
      overlays: buildHookOverlays(texts, ratio.value),
      captions: blocks(captions.value),
      seconds: seconds.value,
      count: count.value,
      music_ids: music.value === -1 ? songs.value.map((s) => s.id) : music.value ? [music.value] : [],
      music_volume: musicVolume.value,
      post_mode: mode.value,
      page_ids: pageIds.value,
      per_day: perDay.value,
      start_at: startDay.value ? new Date(`${startDay.value}T00:00`).toISOString() : '',
      from_hour: fromHour.value,
      to_hour: toHour.value
    })
    emit('started', r.message)
  } catch (e) {
    error.value = apiErr(e, 'Không tạo được loạt video.')
  } finally {
    busy.value = ''
  }
}

const card = 'space-y-4 rounded-2xl border border-slate-200 bg-white p-4 sm:p-5'
const field = 'mt-1 w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-sm font-normal text-slate-900'
const label = 'block text-xs font-bold text-slate-600'
const primary = 'inline-flex items-center justify-center gap-2 rounded-xl bg-emerald-600 px-4 py-2.5 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-50'
</script>

<template>
  <section :class="card" data-testid="batch-maker">
    <h2 class="text-sm font-extrabold">2. Chọn đoạn hay</h2>
    <p class="text-sm text-slate-500">Nên dùng 5 đến 20 video gốc. AI chọn các đoạn hay, viết câu mở đầu và chú thích để bạn xem lại.</p>
    <div v-if="usable.length" class="flex flex-wrap gap-2">
      <label v-for="c in usable" :key="c.id" class="flex max-w-52 cursor-pointer items-center gap-1.5 rounded-lg border border-slate-200 px-2 py-1 text-xs">
        <input type="checkbox" class="accent-emerald-600" :checked="!off.includes(c.id)" @change="off = off.includes(c.id) ? off.filter((x) => x !== c.id) : [...off, c.id]" />
        <span class="truncate" data-i18n="skip">{{ c.file_name }}</span>
      </label>
    </div>
    <p v-if="usable.length - off.length > 20" class="text-xs text-amber-700">Mỗi loạt dùng tối đa 20 video gốc, các video còn lại được bỏ qua.</p>
    <label :class="label"><span>Video nói về gì? (không bắt buộc)</span>
      <textarea v-model="brief" rows="2" :class="field" placeholder="Ví dụ: Áo khoác gió chống nước, nhẹ, có 5 màu, dành cho người đi xe máy" data-testid="batch-brief" />
    </label>
    <button type="button" :class="primary" :disabled="!picked.length || !!busy || uploading" data-testid="batch-plan" @click="prepare"><Loader2 v-if="busy === 'plan'" class="h-4 w-4 animate-spin" /><Sparkles v-else class="h-4 w-4" /> <span>{{ busy === 'plan' ? 'AI đang xem video...' : pool.length ? 'Chọn lại đoạn hay' : 'AI chọn đoạn hay' }}</span></button>
    <div v-if="pool.length" class="space-y-1 rounded-xl bg-emerald-50 p-3 text-xs leading-relaxed text-slate-700" data-testid="batch-pool">
      <p class="font-bold">Đã có {{ pool.length }} đoạn để trộn.</p>
      <details v-if="shot&&source" class="my-3 rounded-lg bg-white p-3" data-testid="batch-inspect">
        <summary class="cursor-pointer font-bold">Chỉnh kho cảnh trước khi trộn</summary>
        <div class="mt-3 grid gap-4 sm:grid-cols-2">
          <PartPreview :key="inspecting+'-'+source.id+'-'+pool.length" :spec="preview" :part="shot" :url="source.url"/>
          <div class="space-y-3">
            <select v-model.number="inspecting" :class="field" aria-label="Chọn cảnh">
              <option v-for="(p,i) in pool" :key="i" :value="i" data-i18n="skip">{{i+1}} · {{usable.find(c=>c.id===p.clip_id)?.file_name}} · {{(p.end-p.start).toFixed(1)}}s</option>
            </select>
            <select v-model="shot.role" :class="field" aria-label="Vai trò của cảnh">
              <option value="open">Mở đầu</option><option value="">Nội dung chính</option><option value="end">Kết thúc</option>
            </select>
            <label v-for="k in (['start','end'] as const)" :key="k" class="block">
              {{ k==='start'?'Bắt đầu từ':'Kết thúc ở' }} · {{shot[k].toFixed(2)}}s
              <input type="range" class="block w-full accent-emerald-600" min="0" :max="source.duration_ms/1000" step=".05" :value="shot[k]" @input="trim(k,($event.target as HTMLInputElement).value)"/>
            </label>
            <label class="block"><input type="checkbox" v-model="shot.mute"/> Tắt tiếng đoạn này</label>
            <div class="flex flex-wrap gap-3">
              <button type="button" class="text-rose-600 disabled:opacity-40" :disabled="pool.length<=2" @click="pool.splice(inspecting,1);inspecting=Math.min(pool.length-1,inspecting)">Bỏ đoạn này</button>
              <button type="button" class="text-emerald-700" @click="restorePool">Khôi phục kho cảnh</button>
            </div>
          </div>
        </div>
      </details>
      <p v-if="summary" data-i18n="skip">{{ summary }}</p>
      <p v-if="note" class="font-semibold text-amber-800">{{ note }}</p>
    </div>
    <p v-if="error && !pool.length" class="text-xs font-semibold text-rose-600">{{ error }}</p>
  </section>

  <template v-if="pool.length">
    <section :class="card">
      <h2 class="text-sm font-extrabold">3. Chữ và kiểu video</h2>
      <label :class="label"><span>Tên loạt video</span><input v-model="title" maxlength="140" :class="field" /></label>
      <div class="grid gap-4 md:grid-cols-2">
        <label :class="label"><span>Câu mở đầu hiện trên video, mỗi dòng một câu</span><textarea v-model="hooks" rows="8" :class="field" data-testid="batch-hooks" /></label>
        <label :class="label"><span>Chú thích bài đăng, ngăn nhau bằng dòng ---</span><textarea v-model="captions" rows="8" :class="field" data-testid="batch-captions" /></label>
      </div>
      <div class="grid grid-cols-2 gap-3 md:grid-cols-4">
        <label :class="label"><span>Số video</span><input v-model.number="count" type="number" min="1" :max="maxCount" :class="field" data-testid="batch-count" /></label>
        <label :class="label"><span>Độ dài mỗi video</span><select v-model.number="seconds" :class="field"><option :value="15">15 giây</option><option :value="20">20 giây</option><option :value="30">30 giây</option><option :value="60">60 giây</option></select></label>
        <label :class="label"><span>Khung hình</span><select v-model="ratio" :class="field"><option value="9:16">Dọc 9:16</option><option value="4:5">Dọc 4:5</option><option value="1:1">Vuông 1:1</option><option value="16:9">Ngang 16:9</option></select></label>
        <label :class="label"><span>Khi lệch khung</span><select v-model="fit" :class="field"><option value="blur">Nền mờ</option><option value="cover">Phóng đầy khung</option></select></label>
        <label :class="label" class="col-span-2"><span>Nhạc nền</span><select v-model.number="music" :class="field"><option :value="0">Không có nhạc</option><option v-if="songs.length > 1" :value="-1">Đổi luân phiên mọi bài đã tải lên</option><option v-for="s in songs" :key="s.id" :value="s.id" data-i18n="skip">{{ s.file_name }}</option></select></label>
        <label class="col-span-2 cursor-pointer self-end pb-2 text-xs font-bold text-emerald-700 hover:underline" :class="uploading ? 'pointer-events-none opacity-60' : ''"><span>Tải nhạc lên</span><input type="file" accept="audio/mpeg,audio/mp4,audio/wav,.mp3,.m4a,.wav" multiple class="hidden" data-testid="batch-music" @change="emit('music', $event)" /></label>
        <label v-if="music" :class="label" class="col-span-2"><span>Âm lượng nhạc</span><input v-model.number="musicVolume" type="range" min="0" max="100" class="mt-3 w-full accent-emerald-600" /></label>
      </div>
      <p v-if="music" class="text-xs text-slate-500">Chỉ dùng nhạc bạn có quyền sử dụng, Facebook có thể tắt tiếng video vi phạm.</p>
      <label class="flex items-start gap-2 text-sm"><input v-model="mute" type="checkbox" class="mt-0.5 h-4 w-4 accent-emerald-600" /><span>Tắt tiếng gốc (nên bật khi video có người nói, vì các câu nói sẽ bị đảo thứ tự)</span></label>
    </section>

    <section :class="card">
      <h2 class="text-sm font-extrabold">4. Lịch đăng</h2>
      <div class="flex flex-wrap gap-2">
        <button v-for="m in ([['schedule', 'Tự đăng theo lịch'], ['none', 'Chỉ tạo video']] as const)" :key="m[0]" type="button" class="rounded-xl border px-3 py-2 text-xs font-bold" :class="mode === m[0] ? 'border-emerald-600 bg-emerald-50 text-emerald-800' : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-50'" :aria-pressed="mode === m[0]" :data-testid="`batch-mode-${m[0]}`" @click="mode = m[0]">{{ m[1] }}</button>
      </div>
      <template v-if="mode === 'schedule'">
        <p v-if="!data.pages.length" class="text-xs text-amber-700">Chưa có Fanpage nào được kết nối. Hãy kết nối ở mục Fanpage trước.</p>
        <div v-else>
          <div class="mb-1 flex items-center justify-between text-xs font-bold text-slate-600"><span>Đăng lên Fanpage</span><button type="button" class="text-emerald-700 hover:underline" data-testid="batch-all-pages" @click="all">{{ pageIds.length === data.pages.length ? 'Bỏ chọn tất cả' : 'Chọn tất cả' }}</button></div>
          <div class="grid max-h-48 gap-1 overflow-y-auto rounded-xl border border-slate-200 p-2 sm:grid-cols-2">
            <label v-for="p in data.pages" :key="p.page_id" class="flex min-w-0 cursor-pointer items-center gap-2 rounded-lg px-2 py-1 text-sm hover:bg-slate-50"><input v-model="pageIds" type="checkbox" :value="p.page_id" class="h-4 w-4 accent-emerald-600" /><span class="truncate" data-i18n="skip">{{ p.name }}</span></label>
          </div>
        </div>
        <div class="grid grid-cols-2 gap-3 md:grid-cols-4">
          <label :class="label"><span>Video mỗi Page mỗi ngày</span><input v-model.number="perDay" type="number" min="1" max="25" :class="field" data-testid="batch-per-day" /></label>
          <label :class="label"><span>Bắt đầu từ ngày</span><input v-model="startDay" type="date" :class="field" /></label>
          <label :class="label"><span>Từ giờ</span><select v-model.number="fromHour" :class="field"><option v-for="h in 24" :key="h" :value="h - 1">{{ h - 1 }}:00</option></select></label>
          <label :class="label"><span>Đến giờ</span><select v-model.number="toHour" :class="field"><option v-for="h in 24" :key="h" :value="h">{{ h }}:00</option></select></label>
        </div>
        <p class="text-xs leading-relaxed text-slate-500">Mỗi video chỉ đăng lên một Page, giờ đăng giãn đều theo giờ Việt Nam. Bỏ trống ngày bắt đầu để đăng sớm nhất có thể.</p>
        <p v-if="pageIds.length" class="text-sm font-bold" data-testid="batch-days">{{ count }} video cho {{ pageIds.length }} Page, đăng hết trong khoảng {{ days }} ngày.</p>
      </template>
      <p class="text-xs leading-relaxed text-slate-500">Tệp video được xoá khỏi kho sau 3 ngày kể từ khi đăng, hoặc sau 7 ngày nếu không đăng. Bài trên Fanpage không bị ảnh hưởng.</p>
      <p v-if="error" class="text-xs font-semibold text-rose-600" data-testid="batch-error">{{ error }}</p>
      <button type="button" :class="primary" class="w-full" :disabled="!ready || !!busy || !data.ffmpeg_ready" data-testid="batch-create" @click="create"><Loader2 v-if="busy === 'create'" class="h-4 w-4 animate-spin" /><Layers v-else class="h-4 w-4" /> <span>Tạo {{ count }} video</span></button>
    </section>
  </template>
</template>
