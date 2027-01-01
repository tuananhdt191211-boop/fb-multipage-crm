<script setup lang="ts">
// Tạo video: tải video lên (hoặc để AI tạo cảnh) → cắt, ghép, thêm chữ và nhạc → máy chủ dựng → tự đăng lên Fanpage.
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useAuthStore } from "../stores/auth.stores"
import TimelineEditor from "../components/video/TimelineEditor.vue"
import { Undo2, Redo2, AlertTriangle, ArrowDown, ArrowUp, Clapperboard, Download, Loader2, Music, Pencil, Plus, RefreshCw, Send, Sparkles, Trash2, Upload, Volume2, VolumeX } from 'lucide-vue-next'
import AiClipDialog from '../components/video/AiClipDialog.vue'
import BatchList from '../components/video/BatchList.vue'
import BatchMaker from '../components/video/BatchMaker.vue'
import PartPreview from '../components/video/PartPreview.vue'
import PostPlanFields from '../components/video/PostPlanFields.vue'
import { uiLocaleTag } from '../lib/uiI18n'
import { RATIOS, type Ratio, buildOverlays, defaultSpec, fmtSeconds, mediaSrc, partSeconds, videoApi, waitForEdit, type PostMode, type VideoBatch, type VideoClip, type VideoOverview, type VideoPart, type VideoProject } from '../lib/videoStudio'

const data = ref<VideoOverview | null>(null)
const loading = ref(true)
const errorMsg = ref('')
const flash = ref('')
const busy = ref('')
const uploading = ref<{ name: string; pct: number } | null>(null)
const showAI = ref(false)
const tab = ref<'one' | 'batch'>('one')
const batchKey = ref(0) // tạo xong một loạt thì làm mới biểu mẫu

const title = ref('')
const caption = ref('')
const brief = ref('')
const spec = reactive(defaultSpec())
const current = ref(0)
const mode = ref<PostMode>('now')
const pageIds = ref<string[]>([])
const at = ref(localTime(new Date(Date.now() + 3600_000)))

// Đăng một video đã dựng
const publishing = ref<VideoProject | null>(null)
const pubMode = ref<PostMode>('now')
const pubPages = ref<string[]>([])
const pubAt = ref('')
const pubCaption = ref('')

function localTime(d: Date) {
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`
}
const toISO = (v: string) => (v ? new Date(v).toISOString() : '')
const apiErr = (e: any, fb: string) => e?.response?.data?.error || fb

let flashTimer: ReturnType<typeof setTimeout> | undefined
function say(msg: string) {
  flash.value = msg
  errorMsg.value = ''
  clearTimeout(flashTimer)
  flashTimer = setTimeout(() => (flash.value = ''), 8000)
}

const clips = computed(() => (data.value?.clips || []).filter((c) => c.kind !== 'music'))
const songs = computed(() => (data.value?.clips || []).filter((c) => c.kind === 'music'))
const clipOf = (id: number) => clips.value.find((c) => c.id === id)
const total = computed(() => spec.clips.reduce((s, p) => s + partSeconds(p), 0))
const tooLong = computed(() => total.value > (data.value?.max_seconds || 180))
const part = computed<VideoPart | undefined>(() => spec.clips[current.value])
const partClip = computed(() => (part.value ? clipOf(part.value.clip_id) : undefined))
const working = computed(
  () => !!data.value && (data.value.clips.some((c) => c.status === 'generating') || data.value.projects.some((p) => p.status === 'queued' || p.status === 'rendering' || p.post_status === 'processing'))
)
const canCreate = computed(() => spec.clips.length > 0 && !tooLong.value && !busy.value && !editing.value && (mode.value === 'none' || pageIds.value.length > 0))

const auth=useAuthStore()
const expanded=ref(true)
const outputs=ref<Ratio[]>(['9:16','4:5','1:1','16:9'])
const exportNote=ref('')
const voiceFile=computed(()=>songs.value.find(s=>s.id===spec.voice_id))
const voiceLong=computed(()=>!!voiceFile.value && voiceFile.value.duration_ms>total.value*1000+100)
const formats:Record<Ratio,string>={'9:16':'Reels · TikTok · Shorts','4:5':'Facebook · Instagram','1:1':'Feed','16:9':'YouTube'}
const styleGoal=ref('')
const transcript=ref(false)
const snapshot=()=>JSON.stringify({spec,title:title.value,caption:caption.value})
type Revision={data:string; index:number}
const before=ref<Revision[]>([]), after=ref<Revision[]>([])
let previous=snapshot(), lastIndex=0, lastEdit=0, lastField:Element|null=null
function clearHistory(){
  before.value=[];after.value=[];previous=snapshot();lastIndex=current.value;lastField=null
}
watch([snapshot,current],([data,index])=>{
  if(previous!==data){
    const field=document.activeElement
    const group=field?.matches('textarea,input[type=range],input[type=text],input:not([type])')
    if(!group||field!==lastField||Date.now()-lastEdit>650){
      before.value.push({data:previous,index:lastIndex})
      if(before.value.length>50)before.value.shift()
    }
    after.value=[]
    lastField=group?field:null
    lastEdit=Date.now()
    previous=data
  }
  lastIndex=index
})
function restore(redo=false){
  const state=(redo?after:before).value.pop()
  if(!state)return
  ;(redo?before:after).value.push({data:snapshot(),index:current.value})
  const old=JSON.parse(state.data)
  Object.assign(spec,old.spec)
  title.value=old.title;caption.value=old.caption;current.value=state.index
  previous=snapshot();lastIndex=current.value;lastField=null
  editSummary.value=editNote.value=''
}
const speechSource=ref(''), speechLanguage=ref('vi')
async function generateVoice(){
  const script=spec.script?.trim()
  if(!script||busy.value||!window.confirm('Gửi lời đọc tới dịch vụ giọng nói đã cấu hình? Có thể phát sinh phí.'))return
  busy.value='voice'
  try{
    const audio=await videoApi.voice(script,speechSource.value,speechLanguage.value)
    if(!data.value?.clips.some(c=>c.id===audio.id))data.value?.clips.unshift(audio)
    if(script===spec.script?.trim()) spec.voice_id=audio.id
    say('Đã thêm tệp giọng đọc vào thư viện.')
  }catch(e){errorMsg.value=apiErr(e,'Không tạo được giọng đọc.')}
  finally{busy.value=''}
}
async function variants(){
  if(!outputs.value.length||busy.value||!spec.clips.length||tooLong.value)return
  const request=JSON.parse(snapshot())
  const list=[...outputs.value]
  busy.value='variants'
  exportNote.value=errorMsg.value=''
  const done:Ratio[]=[]
  try{
    for(const ratio of list){
      const variant={...request.spec,ratio}
      await videoApi.create({title:(request.title||'PagePilot').slice(0,130)+' · '+ratio,spec:variant,overlays:buildOverlays(variant),caption:request.caption,post_mode:'none',page_ids:[],scheduled_at:''})
      done.push(ratio)
      outputs.value=outputs.value.filter(v=>v!==ratio)
    }
  }catch(e){errorMsg.value=apiErr(e,'Không thể xếp hàng bản tiếp theo. Kiểm tra danh sách trước khi thử lại.')}
  finally{
    if(done.length)exportNote.value='Đã xếp hàng dựng · '+done.join(' · ')
    await load()
    busy.value=''
  }
}

let timer: ReturnType<typeof setTimeout> | undefined
let alive = true
async function load() {
  clearTimeout(timer)
  try {
    data.value = await videoApi.overview()
  } catch (e) {
    if (!data.value) errorMsg.value = apiErr(e, 'Không tải được dữ liệu tạo video.')
  } finally {
    loading.value = false
  }
  if (alive) timer = setTimeout(() => (document.hidden ? (timer = setTimeout(load, 15000)) : void load()), working.value ? 4000 : data.value?.batches.some((b) => b.waiting) ? 15000 : 30000)
}
onMounted(load)
onBeforeUnmount(() => {
  alive = false
  clearTimeout(timer)
  clearTimeout(flashTimer)
})

async function act(key: string, fn: () => Promise<{ message: string }>, fb: string) {
  if (busy.value) return false
  busy.value = key
  try {
    say((await fn()).message)
    await load()
    return true
  } catch (e) {
    errorMsg.value = apiErr(e, fb)
    return false
  } finally {
    busy.value = ''
  }
}

// ---------------------------------------------------------------- Thư viện

async function uploadFiles(e: Event, kind: 'upload' | 'music' | 'voice') {
  const input = e.target as HTMLInputElement
  const files = Array.from(input.files || [])
  input.value = ''
  errorMsg.value = ''
  for (const f of files) {
    const max = kind !== 'upload' ? 20 : 150
    if (f.size > max * 1024 * 1024) {
      errorMsg.value = kind !== 'upload' ? 'Tệp nhạc quá lớn (tối đa 20MB).' : 'Video quá lớn (tối đa 150MB).'
      continue
    }
    uploading.value = { name: f.name, pct: 0 }
    try {
      const clip = await videoApi.upload(f, kind, (pct) => (uploading.value = { name: f.name, pct }))
      data.value?.clips.unshift(clip)
      if (tab.value !== 'one') continue
      if(kind==='voice')spec.voice_id=clip.id
      else if (kind === 'music') spec.music_id = clip.id
      else addPart(clip)
    } catch (err) {
      errorMsg.value = apiErr(err, 'Tải lên thất bại, hãy thử lại.')
    }
  }
  uploading.value = null
}

function addPart(c: VideoClip) {
  if (c.status !== 'ready' || !c.url) return
  if (spec.clips.length >= 12) {
    errorMsg.value = 'Mỗi video ghép tối đa 12 đoạn.'
    return
  }
  spec.clips.push({ clip_id: c.id, start: 0, end: c.duration_ms / 1000, speed: 1, mute: false, text: '', text_pos: 'bottom' })
  current.value = spec.clips.length - 1
}

async function removeClip(c: VideoClip) {
  if (!window.confirm('Xoá tệp này khỏi thư viện?')) return
  if (await act(`clip-${c.id}`, () => videoApi.deleteClip(c.id), 'Không xoá được tệp.')) {
    spec.clips = spec.clips.filter((p) => p.clip_id !== c.id)
    if(spec.voice_id===c.id)spec.voice_id=0
    if (spec.music_id === c.id) spec.music_id = 0
    current.value = Math.max(0, Math.min(current.value, spec.clips.length - 1))
    clearHistory()
  }
}

// ---------------------------------------------------------------- Các đoạn

function move(i: number, d: number) {
  const j = i + d
  if (j < 0 || j >= spec.clips.length) return
  const [p] = spec.clips.splice(i, 1)
  spec.clips.splice(j, 0, p!)
  current.value = j
}
function dropPart(i: number) {
  spec.clips.splice(i, 1)
  current.value = Math.max(0, Math.min(current.value, spec.clips.length - 1))
}
function setTrim(p: VideoPart, key: 'start' | 'end', raw: string) {
  const max = (clipOf(p.clip_id)?.duration_ms || 0) / 1000
  const v = Math.max(0, Math.min(max, Number(raw) || 0))
  if (key === 'start') p.start = Math.min(v, p.end - 0.3)
  else p.end = Math.max(v, p.start + 0.3)
}

// ---------------------------------------------------------------- AI tự cắt ghép

const editSeconds = ref(30)
const editing = ref(false)
const editSummary = ref('')
const editNote = ref('')
// Dùng các video đang có trong danh sách đoạn; chưa có đoạn nào thì dùng cả thư viện
const editClipIds = computed(() => {
  const used = [...new Set(spec.clips.map((p) => p.clip_id))]
  return (used.length ? used : clips.value.filter((c) => c.status === 'ready' && c.url).map((c) => c.id)).slice(0, 10)
})

async function autoEdit() {
  if (spec.clips.some((p) => p.text.trim()) && !window.confirm('AI sẽ thay các đoạn và chữ hiện tại bằng bản mới. Tiếp tục?')) return
  editing.value = true
  errorMsg.value = editSummary.value = editNote.value = ''
  try {
    const plan = await waitForEdit(await videoApi.startEdit({ clip_ids: editClipIds.value, seconds: editSeconds.value, transcript:transcript.value, brief: [styleGoal.value,brief.value].filter(Boolean).join(' · ') }), () => alive)
    if (!alive) return
    if (plan.status === 'failed') {
      errorMsg.value = plan.error
      return
    }
    spec.clips = plan.clips
    spec.script=plan.script||plan.clips.map(p=>p.text).filter(Boolean).join('. ').slice(0,600)
    spec.voice_id=0
    expanded.value=true
    current.value = 0
    if (!plan.note || transcript.value) spec.cut_silence = !!plan.cut_silence
    if (plan.title) title.value = plan.title
    if (plan.caption) caption.value = plan.caption
    editSummary.value = plan.summary
    editNote.value = plan.note
    say('Đã cắt ghép xong. Bạn xem lại từng đoạn rồi bấm dựng video.')
  } catch (e) {
    errorMsg.value = apiErr(e, 'Không cắt ghép tự động được, hãy thử lại.')
  } finally {
    editing.value = false
  }
}

async function writeText() {
  busy.value = 'ai-text'
  errorMsg.value = ''
  try {
    const r = await videoApi.aiText(brief.value, Math.max(1, spec.clips.length))
    if (r.title) title.value = r.title
    if (r.caption) caption.value = r.caption
    spec.clips.forEach((p, i) => {
      if (r.texts[i]) p.text = r.texts[i]!
    })
    say('AI đã viết xong. Bạn xem lại và sửa trước khi dựng.')
  } catch (e) {
    errorMsg.value = apiErr(e, 'AI chưa viết được, hãy thử lại.')
  } finally {
    busy.value = ''
  }
}

// ---------------------------------------------------------------- Dựng + đăng

async function create() {
  const ok = await act(
    'create',
    () => videoApi.create({ title: title.value, spec, overlays: buildOverlays(spec), caption: caption.value, post_mode: mode.value, page_ids: pageIds.value, scheduled_at: mode.value === 'schedule' ? toISO(at.value) : '' }),
    'Không tạo được video.'
  )
  if (!ok) return
  Object.assign(spec, defaultSpec())
  title.value = caption.value = brief.value = ''
  current.value = 0
  clearHistory()
  editSummary.value = editNote.value = ''
}

function edit(p: VideoProject) {
  const lib = new Set(clips.value.filter((c) => c.status === 'ready' && c.url).map((c) => c.id))
  const kept = p.spec.clips.filter((x) => lib.has(x.clip_id))
  Object.assign(spec, defaultSpec(), JSON.parse(JSON.stringify(p.spec)), { clips: JSON.parse(JSON.stringify(kept)) })
  if(!songs.value.some(s=>s.id===spec.voice_id&&s.url))spec.voice_id=0
  if (!songs.value.some((s) => s.id === spec.music_id && s.url)) spec.music_id = 0
  title.value = p.title
  caption.value = p.caption
  current.value = 0
  window.scrollTo({ top: 0, behavior: 'smooth' })
  if (kept.length < p.spec.clips.length) errorMsg.value = 'Một số đoạn không còn trong thư viện nên đã được bỏ ra.'
}

function openPublish(p: VideoProject) {
  publishing.value = p
  pubMode.value = 'now'
  pubPages.value = p.page_ids.filter((id) => data.value?.pages.some((x) => x.page_id === id))
  pubAt.value = localTime(new Date(Date.now() + 3600_000))
  pubCaption.value = p.caption
}
async function publish() {
  const p = publishing.value
  if (!p) return
  const ok = await act(
    `pub-${p.id}`,
    () => videoApi.publish(p.id, { post_mode: pubMode.value, page_ids: pubPages.value, scheduled_at: pubMode.value === 'schedule' ? toISO(pubAt.value) : '', caption: pubCaption.value }),
    'Không đăng được video.'
  )
  if (ok) publishing.value = null
}
async function removeProject(p: VideoProject) {
  if (!window.confirm('Xoá video này? Nếu video đang chờ đăng thì bài đăng cũng bị huỷ.')) return
  await act(`proj-${p.id}`, () => videoApi.remove(p.id), 'Không xoá được video.')
}

function batchStarted(msg: string) {
  say(msg)
  batchKey.value++
  void load()
}
async function removeBatch(b: VideoBatch) {
  if (!window.confirm('Dừng và xoá cả loạt video này? Các bài đang chờ đăng cũng bị huỷ, bài đã đăng vẫn giữ nguyên.')) return
  await act(`batch-${b.id}`, () => videoApi.removeBatch(b.id), 'Không xoá được loạt video.')
}

function state(p: VideoProject): { label: string; cls: string } {
  if (p.status === 'queued') return { label: 'Chờ dựng', cls: 'bg-slate-100 text-slate-700' }
  if (p.status === 'rendering') return { label: 'Đang dựng', cls: 'bg-sky-100 text-sky-700' }
  if (p.status === 'failed') return { label: 'Dựng lỗi', cls: 'bg-rose-100 text-rose-700' }
  switch (p.post_status) {
    case 'pending':
      return { label: 'Đã lên lịch', cls: 'bg-indigo-100 text-indigo-700' }
    case 'processing':
      return { label: 'Đang đăng', cls: 'bg-sky-100 text-sky-700' }
    case 'published':
      return { label: 'Đã đăng', cls: 'bg-emerald-100 text-emerald-700' }
    case 'partial':
      return { label: 'Đăng được một phần', cls: 'bg-amber-100 text-amber-800' }
    case 'failed':
      return { label: 'Đăng lỗi', cls: 'bg-rose-100 text-rose-700' }
  }
  return { label: 'Đã dựng xong', cls: 'bg-emerald-50 text-emerald-700' }
}
const when = (iso: string | null) => (iso ? new Date(iso).toLocaleString(uiLocaleTag(), { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' }) : '')

const card = 'space-y-4 rounded-2xl border border-slate-200 bg-white p-4 sm:p-5'
const field = 'mt-1 w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-sm font-normal text-slate-900'
const btn = 'inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-bold text-slate-700 hover:bg-slate-50 disabled:opacity-50'
const icon = 'rounded-lg p-1.5 text-slate-500 hover:bg-slate-100 disabled:opacity-30'
</script>

<template>
  <div class="min-h-screen bg-slate-50 text-slate-900">
    <div class="mx-auto max-w-6xl space-y-5 px-4 py-8">
      <div class="max-w-2xl">
        <h1 class="flex items-center gap-2 text-xl font-extrabold"><Clapperboard class="h-6 w-6 text-emerald-600" /> Tạo video</h1>
        <router-link v-if="auth.isOwner && auth.can('agents')" to="/agents/social-video" class="mt-2 inline-flex text-sm font-semibold text-emerald-700">AI Agent · Tự dựng và đăng video sản phẩm theo lịch →</router-link>
        <p class="mt-1 text-sm text-slate-500">Tải video của bạn lên hoặc để AI tạo cảnh, cắt ghép lại, thêm chữ và nhạc. Dựng xong hệ thống tự đăng lên Fanpage.</p>
      </div>

      <p v-if="errorMsg" class="rounded-xl bg-rose-50 px-4 py-2 text-sm font-semibold text-rose-700" data-testid="video-error">{{ errorMsg }}</p>
      <p v-if="flash" class="rounded-xl bg-emerald-50 px-4 py-2 text-sm font-semibold text-emerald-700" data-testid="video-flash">{{ flash }}</p>
      <div v-if="data && (!data.ffmpeg_ready || !data.storage_ready)" class="space-y-1 rounded-xl border border-amber-200 bg-amber-50 px-4 py-3 text-xs leading-relaxed text-amber-900">
        <p v-if="!data.ffmpeg_ready" class="flex items-start gap-2"><AlertTriangle class="mt-0.5 h-3.5 w-3.5 shrink-0" /> <span>Máy chủ chưa cài ffmpeg nên chưa dựng được video.</span></p>
        <p v-if="!data.storage_ready" class="flex items-start gap-2"><AlertTriangle class="mt-0.5 h-3.5 w-3.5 shrink-0" /> <span>Chưa có kho lưu trữ (Cloudflare R2 / S3): video sẽ mất khi máy chủ cập nhật hoặc khởi động lại, kể cả video đang hẹn giờ.</span></p>
      </div>

      <div v-if="loading" class="flex items-center justify-center gap-2 py-24 text-sm text-slate-500"><Loader2 class="h-5 w-5 animate-spin text-emerald-600" /> Đang tải...</div>

      <template v-else-if="data">
        <div class="flex gap-2">
          <button v-for="t in ([['one', 'Tạo một video'], ['batch', 'Tạo hàng loạt']] as const)" :key="t[0]" type="button" class="rounded-xl px-4 py-2 text-sm font-bold" :class="tab === t[0] ? 'bg-slate-900 text-white' : 'border border-slate-200 bg-white text-slate-600 hover:bg-slate-50'" :aria-pressed="tab === t[0]" :data-testid="`tab-${t[0]}`" @click="tab = t[0]">{{ t[1] }}</button>
        </div>
        <section v-if="tab==='one' && (spec.clips.length||before.length||after.length)" class="min-w-0 space-y-3">
          <div class="flex flex-wrap items-center gap-2">
            <button :class="btn" @click="expanded=!expanded"><Clapperboard class="size-4"/>{{ expanded?'Thu gọn bàn dựng':'Mở bàn dựng' }}</button>
            <button :class="btn" :disabled="!before.length||!!busy||editing" data-testid="undo" @click="restore()"><Undo2 class="size-4"/> Hoàn tác</button>
            <button :class="btn" :disabled="!after.length||!!busy||editing" data-testid="redo" @click="restore(true)"><Redo2 class="size-4"/> Làm lại</button>
            <b class="ml-auto text-xs">{{spec.clips.length}} / 12 · {{fmtSeconds(total)}}</b>
          </div>
          <TimelineEditor v-if="expanded&&spec.clips.length" :current="current" :spec="spec" :files="data.clips" @select="current=$event" @move="move" @remove="dropPart"/>
          <div v-if="expanded&&spec.clips.length" class="grid min-w-0 gap-4 lg:grid-cols-2">
            <section :class="card">
              <h2 class="text-sm font-extrabold">Lời thoại và giọng đọc</h2>
              <textarea v-model="spec.script" :class="field" rows="3" maxlength="600" placeholder="AI đề xuất lời đọc sau khi cắt ghép. Bạn cũng có thể nhập lời riêng." data-testid="voice-script"/>
              <div class="flex flex-wrap items-center gap-2 text-xs">
                <template v-if="auth.isOwner && !auth.viewing">
                  <router-link v-if="auth.can('agents')" class="text-emerald-700 underline" to="/agents/social-video#mac">Kết nối OmniVoice trên Mac</router-link>
                  <select v-model="speechSource" data-testid="manual-source" aria-label="Nguồn giọng đọc" :class="field" :disabled="!!busy">
                    <option value="">Dịch vụ giọng mặc định</option>
                    <option value="mac-female" :disabled="!data.mac_online">OmniVoice Mac · Nữ</option>
                    <option value="mac-male" :disabled="!data.mac_online">OmniVoice Mac · Nam</option>
                    <option value="omni-female" :disabled="!data.omnivoice_ready">OmniVoice · Nữ</option>
                    <option value="omni-male" :disabled="!data.omnivoice_ready">OmniVoice · Nam</option>
                  </select>
                  <select v-if="speechSource" v-model="speechLanguage" data-testid="manual-language" aria-label="Ngôn ngữ giọng đọc" :disabled="!!busy" :class="field" data-i18n="skip">
                    <option value="vi">Tiếng Việt</option><option value="en">English</option><option value="es">Español</option><option value="de">Deutsch</option><option value="fr">Français</option><option value="id">Bahasa Indonesia</option><option value="pt">Português</option>
                  </select>
                  <p v-if="!data.omnivoice_ready && !data.mac_online" class="text-slate-500">OmniVoice chưa kết nối máy chủ giọng đọc riêng.</p>
                </template>
                <button v-if="(speechSource.startsWith('mac-')?data.mac_online:speechSource?data.omnivoice_ready:data.tts_ready) && auth.isOwner && !auth.viewing" :class="btn" data-testid="generate-voice" :disabled="!spec.script?.trim()||!!busy" @click="generateVoice"><Sparkles class="size-4"/> Tạo giọng AI</button>
                <label class="cursor-pointer font-bold text-emerald-700">Tải giọng đọc<input class="hidden" type="file" accept=".wav,.m4a,.mp3" @change="uploadFiles($event,'voice')"/></label>
                <span class="ml-auto">{{spec.script?.length||0}} / 600</span>
              </div>
              <p v-if="(data.tts_ready||data.omnivoice_ready||data.mac_online) && auth.isOwner" class="text-xs text-slate-500">Tối đa 10 yêu cầu tạo giọng mỗi 24 giờ, kể cả khi dịch vụ báo lỗi.</p>
              <p v-if="!data.tts_ready && !speechSource" class="text-xs text-amber-800">Chưa cấu hình giọng AI. Có thể dùng tệp giọng đọc của bạn.</p>
              <select v-model.number="spec.voice_id" :class="field" data-testid="voice" aria-label="Tệp giọng đọc">
                <option :value="0">Không có giọng đọc</option>
                <option v-for="s in songs.filter(s=>s.url&&s.id!==spec.music_id)" :key="s.id" :value="s.id" data-i18n="skip">{{s.file_name}}</option>
              </select>
              <template v-if="voiceFile">
                <label class="flex gap-2 text-xs">Giọng đọc <input type="range" class="min-w-0 flex-1 accent-emerald-600" min="0" max="100" v-model.number="spec.voice_volume"/> {{spec.voice_volume}}% · {{fmtSeconds(voiceFile.duration_ms/1000)}}</label>
                <button type="button" :class="btn" @click="removeClip(voiceFile)">Xoá tệp</button>
                <p class="text-xs text-slate-500">Giọng phát một lần từ đầu. Sửa lời xong cần tạo lại tệp.</p>
                <p v-if="voiceLong||spec.cut_silence" class="text-xs font-semibold text-amber-800">Lời đọc có thể bị cắt khi video kết thúc.</p>
              </template>
            </section>
            <section :class="card">
              <h2 class="text-sm font-extrabold">Xuất nhiều định dạng</h2>
              <p class="text-xs text-slate-600">Mỗi tỷ lệ tạo một bản MP4 riêng trong Video đã tạo. Không đăng tự động.</p>
              <label v-for="(label,r) in formats" :key="r" class="flex items-center gap-3 rounded-xl bg-slate-50 p-2 text-xs">
                <input v-model="outputs" :value="r" :disabled="!!busy" class="accent-emerald-600" type="checkbox"/>
                <b class="w-10">{{r}}</b><span>{{label}}</span><span class="ml-auto">{{RATIOS[r].join(' × ')}}</span>
              </label>
              <button class="w-full rounded-xl bg-emerald-700 p-2 text-sm font-bold text-white disabled:opacity-40" data-testid="variants" :disabled="!outputs.length||!!busy||editing||tooLong||!data.ffmpeg_ready" @click="variants">Dựng các bản đã chọn ({{outputs.length}})</button>
              <p v-if="exportNote" role="status" class="text-xs text-emerald-700">{{exportNote}}</p>
            </section>
          </div>
        </section>
        <div class="grid items-start gap-5" :class="tab === 'one' ? 'lg:grid-cols-[1fr_340px]' : ''">
          <div class="min-w-0 space-y-5">
            <!-- Thư viện -->
            <section :class="card">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <h2 class="text-sm font-extrabold">1. Video nguồn</h2>
                <div class="flex flex-wrap gap-2">
                  <button type="button" :class="btn" :disabled="!data.ai_video_ready" data-testid="open-ai" @click="showAI = true"><Sparkles class="h-3.5 w-3.5 text-emerald-600" /> <span>Tạo cảnh bằng AI</span></button>
                  <label class="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-emerald-600 px-3 py-1.5 text-xs font-bold text-white hover:bg-emerald-700" :class="uploading ? 'pointer-events-none opacity-60' : ''">
                    <Upload class="h-3.5 w-3.5" /> <span>Tải video lên</span>
                    <input type="file" accept="video/mp4,video/quicktime,video/webm,.mp4,.mov,.m4v,.webm" multiple class="hidden" data-testid="upload-video" @change="uploadFiles($event, 'upload')" />
                  </label>
                </div>
              </div>
              <p v-if="!data.ai_video_ready" class="text-xs text-slate-500">Tạo cảnh bằng AI chưa bật: máy chủ cần khoá GEMINI_VIDEO_API_KEY.</p>
              <div v-if="uploading" class="space-y-1 text-xs text-slate-600">
                <div class="flex justify-between"><span class="truncate" data-i18n="skip">{{ uploading.name }}</span><span>{{ uploading.pct }}%</span></div>
                <div class="h-1.5 overflow-hidden rounded-full bg-slate-100"><div class="h-full bg-emerald-600 transition-all" :style="{ width: uploading.pct + '%' }" /></div>
              </div>
              <p v-if="!clips.length" class="rounded-xl border border-dashed border-slate-300 py-8 text-center text-sm text-slate-500">Chưa có video nào. Tải lên MP4, MOV hoặc WEBM, tối đa 150MB mỗi tệp.</p>
              <ul v-else class="grid grid-cols-3 gap-3 sm:grid-cols-5" data-testid="clip-list">
                <li v-for="c in clips" :key="c.id" class="min-w-0 space-y-1" :data-status="c.status">
                  <div class="relative aspect-square overflow-hidden rounded-xl bg-slate-900">
                    <video v-if="c.status === 'ready' && c.url" :src="mediaSrc(c.url) + '#t=0.1'" preload="metadata" muted playsinline class="h-full w-full object-cover" />
                    <div v-else class="flex h-full items-center justify-center p-2 text-center text-[11px] font-semibold text-white">
                      <Loader2 v-if="c.status === 'generating'" class="h-5 w-5 animate-spin" />
                      <span v-else-if="c.status === 'failed'" class="line-clamp-5" :title="c.error" data-i18n="skip">{{ c.error }}</span>
                      <span v-else>Tệp không còn trên máy chủ</span>
                    </div>
                    <button v-if="tab === 'one' && c.status === 'ready' && c.url" type="button" class="absolute inset-0 flex items-center justify-center bg-slate-900/0 text-transparent transition hover:bg-slate-900/50 hover:text-white focus-visible:bg-slate-900/50 focus-visible:text-white" title="Thêm vào video" data-testid="add-part" @click="addPart(c)"><Plus class="h-7 w-7" /></button>
                    <span v-if="c.kind === 'ai'" class="pointer-events-none absolute left-1.5 top-1.5 rounded-full bg-white/90 px-1.5 text-[10px] font-extrabold text-emerald-700">AI</span>
                    <button v-if="c.status !== 'generating'" type="button" class="absolute right-1.5 top-1.5 rounded-lg bg-white/90 p-1 text-rose-600 hover:bg-white" title="Xoá tệp" @click="removeClip(c)"><Trash2 class="h-3.5 w-3.5" /></button>
                  </div>
                  <div class="flex justify-between gap-1 text-[11px] text-slate-500"><span class="truncate" data-i18n="skip" :title="c.file_name">{{ c.file_name }}</span><span v-if="c.duration_ms" class="shrink-0">{{ fmtSeconds(c.duration_ms / 1000) }}</span></div>
                </li>
              </ul>
            </section>

            <BatchMaker v-if="tab === 'batch'" :key="batchKey" :data="data" :uploading="!!uploading" @started="batchStarted" @music="uploadFiles($event, 'music')" />

            <!-- Các đoạn -->
            <section v-if="tab === 'one'" :class="card">
              <div class="flex items-center justify-between">
                <h2 class="text-sm font-extrabold">2. Cắt và ghép</h2>
                <span class="text-xs font-bold" :class="tooLong ? 'text-rose-600' : 'text-slate-500'" data-testid="total">{{ fmtSeconds(total) }} / {{ fmtSeconds(data.max_seconds) }}</span>
              </div>
              <div v-if="editClipIds.length" class="space-y-3 rounded-xl bg-emerald-50 p-3">
                <label class="block text-xs font-bold text-slate-700"><span>Video nói về gì? (không bắt buộc)</span>
                  <textarea v-model="brief" rows="2" :class="field" placeholder="Ví dụ: Áo khoác gió chống nước, nhẹ, có 5 màu, dành cho người đi xe máy" data-testid="edit-brief" />
                </label>
                <div class="flex flex-wrap items-center gap-2">
                  <select v-model="styleGoal" :class="field" aria-label="Hướng dựng AI">
                    <option value="">AI chọn mạch dựng</option>
                    <option>Thu hút trong 3 giây đầu, minh họa sản phẩm, chốt bằng lời mời nhắn tin</option>
                    <option>Hướng dẫn theo bước, giữ lời nói gốc, thêm chữ theo từng thao tác</option>
                    <option>So sánh trước và sau, chỉ dùng kết quả có thật trong video</option>
                  </select>
                  <label class="flex w-full items-center gap-2 text-xs font-semibold">
                    <input v-model="transcript" :disabled="editing" type="checkbox" class="accent-emerald-600" data-testid="transcript"/>
                    <span>AI chép lời nói thành phụ đề theo cảnh thay cho chữ quảng cáo</span>
                  </label>
                  <select v-model.number="editSeconds" class="rounded-lg border border-slate-200 bg-white px-2 py-1.5 text-xs" aria-label="Độ dài mong muốn" data-testid="edit-seconds"><option :value="15">15 giây</option><option :value="30">30 giây</option><option :value="60">60 giây</option><option :value="90">90 giây</option></select>
                  <button type="button" class="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 px-3 py-1.5 text-xs font-bold text-white hover:bg-emerald-700 disabled:opacity-50" :disabled="editing || !!uploading" data-testid="auto-edit" @click="autoEdit"><Loader2 v-if="editing" class="h-3.5 w-3.5 animate-spin" /><Sparkles v-else class="h-3.5 w-3.5" /> <span>{{ editing ? 'AI đang xem video...' : 'AI tự cắt ghép' }}</span></button>
                  <span class="text-xs text-slate-600">{{ editClipIds.length }} video</span>
                </div>
                <p v-if="editSummary" class="text-xs leading-relaxed text-slate-700" data-i18n="skip" data-testid="edit-summary">{{ editSummary }}</p>
                <p v-if="editNote" class="text-xs font-semibold text-amber-800" data-testid="edit-note">{{ editNote }}</p>
              </div>
              <p v-if="!spec.clips.length" class="text-sm text-slate-500">Bấm vào video nguồn ở trên để thêm đoạn. Một video có thể thêm nhiều lần để lấy nhiều đoạn khác nhau.</p>
              <ol v-else class="space-y-2" data-testid="part-list">
                <li v-for="(p, i) in spec.clips" :key="i" class="rounded-xl border p-3" :class="i === current ? 'border-emerald-500 bg-emerald-50/40' : 'border-slate-200'">
                  <div class="flex items-center gap-2">
                    <button type="button" class="min-w-0 flex-1 truncate text-left text-sm font-bold" @click="current = i"><span>{{ i + 1 }}. </span><span data-i18n="skip">{{ clipOf(p.clip_id)?.file_name }}</span> <span class="text-xs font-semibold text-slate-500">{{ fmtSeconds(partSeconds(p)) }}</span></button>
                    <button type="button" :class="icon" title="Lên trên" :disabled="i === 0" @click="move(i, -1)"><ArrowUp class="h-4 w-4" /></button>
                    <button type="button" :class="icon" title="Xuống dưới" :disabled="i === spec.clips.length - 1" @click="move(i, 1)"><ArrowDown class="h-4 w-4" /></button>
                    <button type="button" :class="icon" :title="p.mute ? 'Bật tiếng đoạn này' : 'Tắt tiếng đoạn này'" @click="p.mute = !p.mute"><VolumeX v-if="p.mute" class="h-4 w-4 text-rose-600" /><Volume2 v-else class="h-4 w-4" /></button>
                    <button type="button" :class="icon" title="Bỏ đoạn này" data-testid="drop-part" @click="dropPart(i)"><Trash2 class="h-4 w-4" /></button>
                  </div>
                  <div v-if="i === current" class="mt-3 grid gap-3 sm:grid-cols-2">
                    <label v-for="k in (['start', 'end'] as const)" :key="k" class="text-xs font-bold text-slate-600">
                      <span class="flex items-center justify-between"><span>{{ k === 'start' ? 'Bắt đầu từ' : 'Kết thúc ở' }}</span>
                        <input type="number" step="0.1" min="0" :value="p[k].toFixed(1)" class="w-20 rounded-lg border border-slate-200 bg-white px-2 py-1 text-right font-normal" :data-testid="`trim-${k}`" @change="setTrim(p, k, ($event.target as HTMLInputElement).value)" />
                      </span>
                      <input type="range" step="0.05" min="0" :max="(clipOf(p.clip_id)?.duration_ms || 0) / 1000" :value="p[k]" class="mt-2 w-full accent-emerald-600" @input="setTrim(p, k, ($event.target as HTMLInputElement).value)" />
                    </label>
                    <label class="text-xs font-bold text-slate-600 sm:col-span-2"><span>Chữ trên đoạn này</span>
                      <textarea v-model="p.text" rows="2" maxlength="200" :class="field" placeholder="Để trống nếu không cần chữ" data-testid="part-text" />
                    </label>
                    <label class="text-xs font-bold text-slate-600"><span>Vị trí chữ</span>
                      <select v-model="p.text_pos" :class="field"><option value="top">Phía trên</option><option value="middle">Ở giữa</option><option value="bottom">Phía dưới</option></select>
                    </label>
                    <label class="text-xs font-bold text-slate-600"><span>Tốc độ</span>
                      <select v-model.number="p.speed" :class="field"><option :value="0.5">0.5x</option><option :value="0.75">0.75x</option><option :value="1">1x</option><option :value="1.25">1.25x</option><option :value="1.5">1.5x</option><option :value="2">2x</option></select>
                    </label>
                  </div>
                </li>
              </ol>
            </section>

            <!-- Nội dung + đăng -->
            <section v-if="tab === 'one'" :class="card">
              <h2 class="text-sm font-extrabold">3. Nội dung và lịch đăng</h2>
              <div v-if="data.ai_ready && brief.trim().length >= 5">
                <button type="button" :class="btn" :disabled="!!busy || editing" @click="writeText"><Loader2 v-if="busy === 'ai-text'" class="h-3.5 w-3.5 animate-spin" /><Sparkles v-else class="h-3.5 w-3.5 text-emerald-600" /> <span>AI viết chữ và chú thích</span></button>
              </div>
              <label class="block text-xs font-bold text-slate-600"><span>Tên video</span><input v-model="title" maxlength="160" :class="field" data-testid="video-title" /></label>
              <label class="block text-xs font-bold text-slate-600"><span>Chú thích bài đăng</span><textarea v-model="caption" rows="4" :class="field" data-testid="video-caption" /></label>
              <PostPlanFields v-model:mode="mode" v-model:page-ids="pageIds" v-model:at="at" :pages="data.pages" allow-none />
            </section>
          </div>

          <!-- Xem trước + kiểu dựng -->
          <aside v-if="tab === 'one'" class="space-y-5 lg:sticky lg:top-4">
            <section :class="card">
              <PartPreview v-if="!expanded && part && partClip" :key="current + '-' + part.clip_id" :part="part" :url="partClip.url" :spec="spec" />
              <p v-else-if="!part" class="rounded-xl bg-slate-100 py-16 text-center text-sm text-slate-500">Xem trước đoạn đang chọn</p>
              <div class="grid grid-cols-2 gap-3">
                <label class="text-xs font-bold text-slate-600"><span>Khung hình</span>
                  <select v-model="spec.ratio" :class="field"><option value="9:16">Dọc 9:16</option><option value="4:5">Dọc 4:5</option><option value="1:1">Vuông 1:1</option><option value="16:9">Ngang 16:9</option></select>
                </label>
                <label class="text-xs font-bold text-slate-600"><span>Khi lệch khung</span>
                  <select v-model="spec.fit" :class="field"><option value="blur">Nền mờ</option><option value="cover">Phóng đầy khung</option></select>
                </label>
              </div>
              <div class="space-y-2 text-sm">
                <label class="flex items-center gap-2"><input v-model="spec.cut_silence" type="checkbox" class="h-4 w-4 accent-emerald-600" data-testid="cut-silence" /><span>Tự bỏ đoạn im lặng</span></label>
                <label class="flex items-center gap-2"><input v-model="spec.enhance" type="checkbox" class="h-4 w-4 accent-emerald-600" /><span>Màu tươi và nét hơn</span></label>
                <label class="flex items-center gap-2"><input v-model="spec.loudness" type="checkbox" class="h-4 w-4 accent-emerald-600" /><span>Cân đều âm lượng</span></label>
                <label class="flex items-center gap-2"><input v-model="spec.fade" type="checkbox" class="h-4 w-4 accent-emerald-600" /><span>Chuyển cảnh mờ dần</span></label>
              </div>
              <div class="space-y-2">
                <div class="flex items-center justify-between text-xs font-bold text-slate-600">
                  <span class="flex items-center gap-1"><Music class="h-3.5 w-3.5" /> <span>Nhạc nền</span></span>
                  <label class="cursor-pointer text-emerald-700 hover:underline"><span>Tải nhạc lên</span><input type="file" accept="audio/mpeg,audio/mp4,audio/wav,.mp3,.m4a,.wav" class="hidden" data-testid="upload-music" @change="uploadFiles($event, 'music')" /></label>
                </div>
                <div class="flex items-center gap-1">
                  <select v-model.number="spec.music_id" :class="field" class="!mt-0"><option :value="0">Không có nhạc</option><option v-for="s in songs.filter((x) => x.url && x.id !== spec.voice_id && !x.prompt?.startsWith('studio-narration-'))" :key="s.id" :value="s.id" data-i18n="skip">{{ s.file_name }}</option></select>
                  <button v-if="spec.music_id" type="button" :class="icon" title="Xoá tệp" @click="removeClip(songs.find((s) => s.id === spec.music_id)!)"><Trash2 class="h-4 w-4" /></button>
                </div>
                <template v-if="spec.music_id">
                  <label class="flex items-center gap-2 text-xs text-slate-600"><span>Âm lượng nhạc</span><input v-model.number="spec.music_volume" type="range" min="0" max="100" class="flex-1 accent-emerald-600" /><span>{{ spec.music_volume }}%</span></label>
                  <p class="text-xs text-slate-500">Chỉ dùng nhạc bạn có quyền sử dụng, Facebook có thể tắt tiếng video vi phạm.</p>
                </template>
              </div>
              <button type="button" class="flex w-full items-center justify-center gap-2 rounded-xl bg-emerald-600 py-3 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-50" :disabled="!canCreate || !data.ffmpeg_ready" data-testid="create-video" @click="create">
                <Loader2 v-if="busy === 'create'" class="h-4 w-4 animate-spin" /><Clapperboard v-else class="h-4 w-4" /><span>{{ mode === 'none' ? 'Dựng video' : mode === 'now' ? 'Dựng và tự đăng' : 'Dựng và hẹn giờ đăng' }}</span>
              </button>
              <p v-if="spec.clips.length && mode !== 'none' && !pageIds.length" class="text-center text-xs text-amber-700">Hãy chọn ít nhất 1 Fanpage ở mục 3.</p>
            </section>
          </aside>
        </div>

        <BatchList v-if="data.batches.length" :batches="data.batches" :pages="data.pages" :busy="!!busy" @remove="removeBatch" />

        <!-- Video đã tạo -->
        <section v-if="tab === 'one' || data.projects.length" class="space-y-3">
          <div class="flex items-center justify-between"><h2 class="text-sm font-extrabold">Video đã tạo</h2><button type="button" :class="icon" title="Làm mới" @click="load"><RefreshCw class="h-4 w-4" /></button></div>
          <p v-if="!data.projects.length" class="rounded-2xl border border-dashed border-slate-300 bg-white py-10 text-center text-sm text-slate-500">Chưa có video nào.</p>
          <ul v-else class="grid gap-3 md:grid-cols-2" data-testid="project-list">
            <li v-for="p in data.projects" :key="p.id" class="flex gap-3 rounded-2xl border border-slate-200 bg-white p-3" :data-testid="`project-${p.id}`" :data-status="p.status" :data-post="p.post_status">
              <video v-if="p.url" :src="mediaSrc(p.url) + '#t=0.1'" controls playsinline preload="metadata" class="h-44 w-28 shrink-0 rounded-xl bg-slate-900 object-contain" />
              <div v-else class="flex h-44 w-28 shrink-0 items-center justify-center rounded-xl bg-slate-100"><Loader2 v-if="p.status === 'queued' || p.status === 'rendering'" class="h-5 w-5 animate-spin text-slate-400" /></div>
              <div class="flex min-w-0 flex-1 flex-col gap-1.5">
                <div class="flex flex-wrap items-center gap-2">
                  <span class="rounded-full px-2 py-0.5 text-[10px] font-extrabold" :class="state(p).cls">{{ state(p).label }}</span>
                  <span v-if="p.status === 'rendering'" class="text-[11px] text-slate-500">{{ p.progress }}%</span>
                  <span v-if="p.duration_ms" class="text-[11px] text-slate-500">{{ fmtSeconds(p.duration_ms / 1000) }}</span>
                  <span v-if="p.scheduled_at && p.post_mode === 'schedule'" class="text-[11px] text-slate-500" data-i18n="skip">{{ when(p.scheduled_at) }}</span>
                </div>
                <p class="truncate text-sm font-bold" data-i18n="skip">{{ p.title }}</p>
                <p v-if="p.caption" class="line-clamp-2 text-xs text-slate-500" data-i18n="skip">{{ p.caption }}</p>
                <p v-if="p.error || p.post_error" class="line-clamp-3 text-xs font-semibold text-rose-600" data-i18n="skip">{{ p.error || p.post_error }}</p>
                <p v-else-if="p.status === 'ready' && !p.url" class="text-xs font-semibold text-amber-700">Tệp không còn trên máy chủ, hãy dựng lại.</p>
                <div class="mt-auto flex flex-wrap gap-1.5">
                  <button v-if="p.url && p.post_status !== 'pending' && p.post_status !== 'processing'" type="button" :class="btn" :disabled="!!busy" data-testid="open-publish" @click="openPublish(p)"><Send class="h-3.5 w-3.5" /> <span>Đăng</span></button>
                  <a v-if="p.url" :href="mediaSrc(p.url)" target="_blank" rel="noopener" download :class="btn"><Download class="h-3.5 w-3.5" /> <span>Tải về</span></a>
                  <button v-if="p.status === 'failed' || (p.status === 'ready' && !p.url)" type="button" :class="btn" :disabled="!!busy" @click="act(`proj-${p.id}`, () => videoApi.retry(p.id), 'Không dựng lại được.')"><RefreshCw class="h-3.5 w-3.5" /> <span>Dựng lại</span></button>
                  <button type="button" :class="btn" data-testid="edit-project" @click="edit(p)"><Pencil class="h-3.5 w-3.5" /> <span>Sửa thành bản mới</span></button>
                  <button v-if="p.status !== 'rendering'" type="button" :class="icon" title="Xoá video" :disabled="!!busy" @click="removeProject(p)"><Trash2 class="h-4 w-4 text-rose-600" /></button>
                </div>
              </div>
            </li>
          </ul>
        </section>
      </template>
    </div>

    <AiClipDialog v-if="showAI && data" :left="data.ai_video_left" :limit="data.ai_video_limit" @close="showAI = false" @started="(m) => { showAI = false; say(m); load() }" />

    <div v-if="publishing && data" class="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/50 p-4" @click.self="publishing = null">
      <div class="max-h-[90vh] w-full max-w-md space-y-4 overflow-y-auto rounded-2xl bg-white p-5" role="dialog" aria-modal="true" data-testid="publish-dialog">
        <h2 class="text-base font-extrabold">Đăng video lên Fanpage</h2>
        <label class="block text-xs font-bold text-slate-600"><span>Chú thích bài đăng</span><textarea v-model="pubCaption" rows="4" :class="field" /></label>
        <PostPlanFields v-model:mode="pubMode" v-model:page-ids="pubPages" v-model:at="pubAt" :pages="data.pages" />
        <p v-if="errorMsg" class="text-xs font-semibold text-rose-600">{{ errorMsg }}</p>
        <div class="flex justify-end gap-2">
          <button type="button" :class="btn" @click="publishing = null">Huỷ</button>
          <button type="button" class="rounded-lg bg-emerald-600 px-4 py-1.5 text-xs font-bold text-white hover:bg-emerald-700 disabled:opacity-50" :disabled="!!busy || !pubPages.length" data-testid="publish-submit" @click="publish">Đưa vào lịch đăng</button>
        </div>
      </div>
    </div>
  </div>
</template>
