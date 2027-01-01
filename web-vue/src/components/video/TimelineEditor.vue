<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch, nextTick } from 'vue'
import { Play, Pause, Scissors, Copy, Trash2, SkipBack, SkipForward, Captions, ChevronLeft, ChevronRight, VolumeX, Volume2 } from 'lucide-vue-next'
import { drawText, mediaSrc, RATIOS, type VideoClip, type VideoSpec } from '../../lib/videoStudio'
import { layout, splitPoint, subtitles, timecode } from '../../lib/timeline'

const props=defineProps<{spec:VideoSpec; files:VideoClip[]; current:number}>()
const emit=defineEmits<{select:[index:number];move:[index:number,delta:number];remove:[index:number]}>()
const scenes=computed(()=>layout(props.spec.clips))
const scene=computed(()=>scenes.value[props.current]!)
const total=computed(()=>scenes.value.at(-1)?.to||0)
const file=(id?:number)=>props.files.find(f=>f.id===id)
const src=(id?:number)=>mediaSrc(file(id)?.url||'')
const offset=ref(0)
const frame=computed(()=>scene.value.from+offset.value)
const cut=computed(()=>splitPoint(scene.value.part,offset.value))
const playing=ref(false)
const vid=ref<HTMLVideoElement>()
const art=ref<HTMLCanvasElement>()
const bg=ref<HTMLCanvasElement>()
const music=ref<HTMLAudioElement>()
const voice=ref<HTMLAudioElement>()
const error=ref(false)
const drag=ref(-1)
const zoom=ref(1)
const strip=ref<HTMLElement>()
let animation=0
let advancing=false
function pause(){
  playing.value=false
  cancelAnimationFrame(animation)
  vid.value?.pause()
  music.value?.pause()
  voice.value?.pause()
}
onBeforeUnmount(pause)
function paint(){
  const p=scene.value?.part
  if(art.value&&p) drawText(art.value,p.text,p.text_pos,props.spec.ratio,p.style)
}
function backdrop(){
  const v=vid.value
  if(bg.value&&v?.videoWidth&&v.readyState>=2 && props.spec.fit==='blur'){
    bg.value.width=144
    bg.value.height=Math.max(1,Math.round(144*v.videoHeight/v.videoWidth))
    bg.value.getContext('2d')?.drawImage(v,0,0,bg.value.width,bg.value.height)
  }
}
function track(a:HTMLAudioElement|undefined,volume:number,loop:boolean){
  if(!a || !a.duration || !scene.value) return
  a.volume=volume/100
  const t=frame.value/30
  if(!loop&&t>=a.duration){a.pause();return}
  const at=t%a.duration
  if(Math.abs(a.currentTime-at)>.12 || a.paused) a.currentTime=at
  if(playing.value && a.paused) void a.play().catch(()=>{error.value=true})
}
function sound(){
  track(music.value,props.spec.music_volume,true)
  track(voice.value,props.spec.voice_volume??100,false)
}
function position(){
  const v=vid.value,p=scene.value?.part
  if(!v || !p) return
  paint()
  if(v.readyState<1) return
  v.muted=p.mute
  v.playbackRate=p.speed
  v.currentTime=Math.min(p.end-.001,p.start+offset.value*p.speed/30)
  sound()
  if(playing.value) void v.play().catch(()=>{if(v===vid.value&&playing.value){error.value=true;pause()}})
}
function go(n:number,play=false){
  pause()
  const f=Math.min(total.value-1,Math.max(0,Math.round(n)))
  const target=scenes.value.find(c=>c.to>f)
  if(!target)return
  error.value=false
  advancing=target.index!==props.current
  offset.value=f-target.from
  playing.value=play
  if(advancing)emit('select',target.index)
  else position()
}
function next(){
  if(!playing.value)return
  if(scene.value.to<total.value)go(scene.value.to,true)
  else { pause(); offset.value=scene.value.frames-1 }
}
function tick(){
  const v=vid.value,p=scene.value?.part
  if(!playing.value||!v||!p)return
  if(!v.seeking && v.currentTime>=p.end-.006){next();return}
  if(!v.seeking){
    offset.value=Math.min(scene.value.frames-1,Math.max(0,Math.floor((v.currentTime-p.start)*30/p.speed)))
    backdrop()
    if(offset.value%8===0 && !v.paused)sound()
  }
  animation=requestAnimationFrame(tick)
}
function start(){
  if(!playing.value)return
  cancelAnimationFrame(animation)
  sound()
  tick()
}
function toggle(){
  if(playing.value)pause()
  else go(frame.value>=total.value-1?0:frame.value,true)
}
watch(()=>props.current,()=>{
  if(!advancing){pause();offset.value=0}
  advancing=false
  error.value=false
  position()
  const rail=strip.value
  if(rail && scene.value) rail.scrollLeft=scene.value.from/total.value*rail.scrollWidth-rail.clientWidth*.2
},{flush:'post'})
watch(()=>props.spec.clips.map(p=>[p.clip_id,p.start,p.end,p.speed,p.mute].join()).join('|'),()=>{
  pause();offset.value=0
  void nextTick(position)
})
watch(()=>[scene.value?.part.text,scene.value?.part.text_pos,scene.value?.part.style,props.spec.ratio,props.spec.fit],()=>{paint();backdrop()},{flush:'post'})
watch(()=>[props.spec.voice_volume,props.spec.music_volume],sound)
function trimHere(start:boolean){
  const point=cut.value
  if(point===null)return
  pause()
  if(start) scene.value.part.start=point
  else scene.value.part.end=point
}
function duplicate(split:boolean){
  const {index,part}=scene.value
  const t=cut.value
  if(props.spec.clips.length>=12 || (split&&t===null))return
  pause()
  const copy={...part}
  if(split&&t!==null){part.end=t;copy.start=t}
  props.spec.clips.splice(index+1,0,copy)
  emit('select',index+1)
}
function drop(i:number){
  if(drag.value>=0&&drag.value!==i)emit('move',drag.value,i-drag.value)
  drag.value=-1
}
function exportSrt(){
  const a=document.createElement('a')
  a.href=URL.createObjectURL(new Blob(['\ufeff',subtitles(props.spec.clips)],{type:'application/x-subrip'}))
  a.download='PagePilot.srt'
  a.click()
  setTimeout(()=>URL.revokeObjectURL(a.href),3000)
}
</script>

<template>
<section v-if="scene" class="desk" data-testid="timeline">
  <div class="work">
    <div class="monitor">
      <div class="screen" :style="{aspectRatio:RATIOS[spec.ratio].join('/'),maxWidth:(350*RATIOS[spec.ratio][0]/RATIOS[spec.ratio][1])+'px'}">
        <canvas v-show="spec.fit==='blur'" ref="bg" class="blurred" />
        <video ref="vid" :key="current+'-'+scene.part.clip_id" :src="src(scene.part.clip_id)" playsinline preload="auto"
          :style="{objectFit:spec.fit==='cover'?'cover':'contain',filter:spec.enhance?'contrast(1.06) saturate(1.15)':'none'}"
          @loadedmetadata="position" @loadeddata="backdrop" @seeked="backdrop" @playing="start" @ended="next" @click="toggle" @error="error=true;pause()"/>
        <canvas ref="art" class="pointer-events-none"/>
      </div>
      <audio v-if="spec.music_id" ref="music" :src="src(spec.music_id)" loop @loadedmetadata="sound" @error="error=true" />
      <audio v-if="spec.voice_id" ref="voice" :src="src(spec.voice_id)" @loadedmetadata="sound" @error="error=true" />
    </div>
    <div class="settings">
      <div class="flex items-center justify-between"><b>Đoạn {{ current+1 }} / {{ scenes.length }}</b>
        <button @click="scene.part.mute=!scene.part.mute" :title="scene.part.mute?'Bật tiếng':'Tắt tiếng'"><VolumeX v-if="scene.part.mute"/><Volume2 v-else/></button>
      </div>
      <div class="truncate text-slate-400" data-i18n="skip">{{ file(scene.part.clip_id)?.file_name }}</div>
      <label>Phụ đề theo cảnh<textarea v-model="scene.part.text" maxlength="200" rows="3" /></label>
      <div class="grid grid-cols-2 gap-2">
        <select :value="scene.part.style||'classic'" aria-label="Kiểu chữ" @change="scene.part.style=($event.target as HTMLSelectElement).value as 'classic'|'gold'|'box'">
          <option value="classic">Trắng viền đen</option><option value="gold">Vàng nổi bật</option><option value="box">Nền tối</option>
        </select>
        <select v-model="scene.part.text_pos" aria-label="Vị trí chữ"><option value="top">Phía trên</option><option value="middle">Ở giữa</option><option value="bottom">Phía dưới</option></select>
      </div>
      <div class="grid grid-cols-2 gap-2">
        <label>Khung hình<select v-model="spec.ratio"><option v-for="(_,r) in RATIOS" :key="r">{{r}}</option></select></label>
        <label>Tốc độ<select v-model.number="scene.part.speed"><option v-for="rate in [.5,.75,1,1.25,1.5,2]" :key="rate" :value="rate">{{rate}}×</option></select></label>
      </div>
      <button :disabled="spec.cut_silence||!spec.clips.some(p=>p.text.trim())" @click="exportSrt"><Captions/> Xuất phụ đề SRT</button>
      <small v-if="spec.cut_silence">Tắt tự bỏ im lặng để xuất phụ đề đúng thời gian.</small>
    </div>
  </div>
  <div class="bar">
    <button title="Lùi một khung" @click="go(frame-1)"><SkipBack/></button>
    <button class="primary" data-testid="timeline-play" :title="playing?'Dừng':'Phát toàn bộ'" @click="toggle"><Pause v-if="playing"/><Play v-else/></button>
    <button title="Tiến một khung" @click="go(frame+1)"><SkipForward/></button>
    <span class="font-mono text-emerald-300">{{timecode(frame)}} / {{timecode(total)}}</span>
    <button class="ml-auto" :disabled="cut===null" @click="trimHere(true)">Cắt đầu</button>
    <button :disabled="cut===null" @click="trimHere(false)">Cắt cuối</button>
    <button @click="duplicate(true)" :disabled="cut===null||scenes.length>=12" data-testid="split"><Scissors/> Tách</button>
    <button @click="duplicate(false)" :disabled="scenes.length>=12" title="Nhân đôi"><Copy/></button>
    <button @click="emit('remove',current)" title="Bỏ đoạn này"><Trash2/></button>
  </div>
  <div ref="strip" class="overflow-x-auto">
    <div class="relative" :style="{width:zoom*100+'%'}">
      <input class="scrub" type="range" aria-label="Tua video" min="0" :max="total-1" :value="frame" @input="go(Number(($event.target as HTMLInputElement).value))"/>
      <div class="flex">
        <button v-for="s in scenes" :key="s.index" class="segment" :class="{active:s.index===current}" :style="{width:(100*s.frames/total)+'%'}"
          draggable="true" @dragstart="drag=s.index" @dragend="drag=-1" @dragover.prevent @drop.prevent="drop(s.index)" @click="go(s.from)"
          :title="file(s.part.clip_id)?.file_name" :aria-pressed="s.index===current">
          <b>{{s.index+1}} · {{(s.frames/30).toFixed(1)}}s</b>
          <span data-i18n="skip">{{s.part.text||file(s.part.clip_id)?.file_name}}</span>
        </button>
      </div>
      <div v-if="spec.voice_id" class="lane" :style="{width:Math.min(100,(file(spec.voice_id)?.duration_ms||0)*3/total)+'%'}">Giọng đọc</div>
      <div v-if="spec.music_id" class="lane music">Nhạc nền</div>
      <i class="cursor" :style="{left:100*frame/total+'%'}"/>
    </div>
  </div>
  <div class="bar">
    <button :disabled="current===0" title="Chuyển sang trái" @click="emit('move',current,-1)"><ChevronLeft/></button>
    <button :disabled="current===scenes.length-1" title="Chuyển sang phải" @click="emit('move',current,1)"><ChevronRight/></button>
    <span>Kéo cảnh để đổi thứ tự</span>
    <label class="ml-auto">Thu phóng <input v-model.number="zoom" type="range" min="1" max="5" step=".5" class="w-20 align-middle accent-emerald-400"/></label>
  </div>
  <p v-if="error" role="alert">Không phát được tệp. Kiểm tra định dạng hoặc quyền truy cập.</p>
  <small v-if="scenes.length>=12">Mỗi video ghép tối đa 12 đoạn. </small><small>Xem trước ở 30 khung hình/giây. Chuyển cảnh, cân âm và bỏ im lặng được xử lý khi dựng.</small>
</section>
</template>
<style scoped>
.desk{background:#101c2c;padding:16px;border-radius:16px;color:#eef3fa;font-size:12px;min-width:0}
.work{display:grid;grid-template-columns:minmax(0,1fr) 255px;gap:18px}
.monitor{background:#050b12;border-radius:12px;display:grid;place-items:center;min-height:295px}
.screen{width:100%;position:relative;overflow:hidden}
.screen>*{position:absolute;inset:0;width:100%;height:100%}
.blurred{object-fit:cover;filter:blur(13px) brightness(.88);transform:scale(1.16)}
.settings{display:flex;flex-direction:column;gap:10px;min-width:0}
textarea,select,button{background:#223348;border:1px solid #35465d;border-radius:8px;padding:7px;font-weight:600}
textarea,select{width:100%;display:block;margin-top:4px;color:white;color-scheme:dark}
button,.bar{display:flex;align-items:center;gap:7px;flex-wrap:wrap}
button{justify-content:center;cursor:pointer}
button:hover{background:#304861}button:disabled{opacity:.4;cursor:default}
button svg{width:16px;height:16px}.primary{background:#46edbe;color:#073329}
.bar{margin:12px 0}.scrub{width:100%;cursor:ew-resize;accent-color:#4be1b3}
button.segment{min-width:0;display:block;white-space:nowrap;overflow:hidden;text-align:left;padding:0;background:#284669;height:55px}
.segment b,.segment span{display:block;overflow:hidden;text-overflow:ellipsis;margin:0 8px}
.segment.active{box-shadow:inset 0 0 0 2px #61f5ca;background:#136456}
.cursor{position:absolute;top:17px;bottom:0;background:#fff;width:2px;pointer-events:none}
.lane{background:#614ba4;padding:3px 8px;margin-top:5px;border-radius:5px;white-space:nowrap;overflow:hidden}.lane.music{background:#226779}
small{color:#b7c8dd;font-size:11px}
@media(max-width:660px){.work{grid-template-columns:1fr}.desk{padding:10px}.monitor{min-height:180px}}
</style>
