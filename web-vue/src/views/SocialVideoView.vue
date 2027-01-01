<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { ArrowLeft, CalendarClock, Clapperboard, Download, RefreshCw, Video, ShieldCheck, PauseCircle, PlayCircle, CheckCircle2 } from 'lucide-vue-next'
import TikTokReview from './TikTokReview.vue'
import { api } from '../lib/api'
import { useAuthStore } from '../stores/auth.stores'
import type { Site, AdminProductLite } from '../types/store'
import type { FacebookPageItem } from '../types/page'

type Target = { direct?:boolean; channel: 'facebook'|'instagram'|'youtube'|'tiktok'; account_id: string; account_name: string; page_id?: string; version?: string }
type Plan = { studio_voice?:string; studio_narration?:boolean; revision: number; enabled: boolean; site_id: number; interval_hours: number; next_run_at: string; generative: boolean; youtube_privacy: string; last_error?: string; approved_at?: string }
type Run = { studio_language?:string; studio_narration?:boolean; id: number; campaign_id: number; slot: string; product_name: string; status: string; caption?: string; video_url?: string; error_code?: string }
type Delivery = { review_url?:string; visibility?:string; final_caption?:string; id: number; run_id: number; channel: Target['channel']; account_id: string; account_name: string; status: string; error_code?: string; external_id?: string }
type Dashboard = { mac_online?:boolean; omnivoice_available?:boolean; studio_languages?:string[]; tts_available?:boolean; plan: Plan; targets: Target[]; product_ids: number[]; runs: Run[]; deliveries: Delivery[]; pages: FacebookPageItem[]; youtube: { channel_id: string; channel_name: string; version: string }; tiktok: {can_publish:boolean; can_upload:boolean; account_id: string; account_name: string; version: string}; youtube_available: boolean; tiktok_available: boolean; agent_enabled: boolean; publish_available: boolean; media_available: boolean; generative_available: boolean; daily_limit: number }

import AIConfigModal from '../components/AIConfigModal.vue'
const showConfig=ref(false), voiceSource=ref('')
const studio=ref(false), languages=ref<string[]>(['vi']), narration=ref(false)
const locales:Record<string,string>={vi:'Tiếng Việt',en:'English',fr:'Français',es:'Español',de:'Deutsch',pt:'Português',id:'Bahasa Indonesia'}
const languageOrder=computed(()=>languages.value.map(k=>locales[k]).join(' → '))
const auth = useAuthStore()
const writable = computed(() => auth.isOwner && !auth.viewing)
const dashboard = ref<Dashboard|null>(null), sites = ref<Site[]>([]), products = ref<AdminProductLite[]>([])
const loading=ref(true), busy=ref(false), error=ref(''), success=ref(''), productLoading=ref(false)
const site=ref(0), allProducts=ref(true), chosen=ref<number[]>([]), interval=ref(24), start=ref(''), generative=ref(false), targets=ref<Target[]>([]), confirm=ref(false), cert=ref(false), privacy=ref('')
const direct=ref(false),review=ref(0)
const instagram = ref<Record<string,Target>>({})
const preview=ref(0), copying=ref(false), formRevision=ref(0)
const visibility:Record<string,string>={private:'Riêng tư',public:'Công khai',unlisted:'Không công khai',SELF_ONLY:'Chỉ mình tôi',MUTUAL_FOLLOW_FRIENDS:'Bạn bè',PUBLIC_TO_EVERYONE:'Công khai',FOLLOWER_OF_CREATOR:'Người theo dõi'}
const channels: Record<Target['channel'],string> = { facebook:'Facebook',instagram:'Instagram Reels',youtube:'YouTube Shorts',tiktok:'TikTok' }
const states: Record<string,string> = { review:'Chờ duyệt TikTok',processed:'Đã xử lý',generating:'Đang tạo video',waiting:'Đợi tạo video',ready:'Video sẵn sàng',pending:'Chờ gửi',sending:'Đang gửi',polling:'Nền tảng đang xử lý',published:'Đã xác nhận đăng',submitted:'Nền tảng đã nhận video',draft_sent:'Đã gửi nháp vào TikTok',export_ready:'Có thể tải video',failed:'Thất bại',cancelled:'Đã hủy',uncertain:'Cần kiểm tra trên nền tảng' }
const errors: Record<string,string> = {
 studio_voice_failed:'Không tạo được giọng đọc. Kiểm tra cấu hình giọng và dịch vụ đọc. Lượt này không đăng.',
 studio_script_failed:'Kịch bản chưa phù hợp để làm phụ đề. Lượt này không đăng.',
 studio_render_failed:'Video Studio không hoàn tất bản dựng. Kiểm tra ảnh, FFmpeg và kho lưu trữ.',
 social_unavailable:'Video Autopilot chưa sẵn sàng trên máy chủ.',
 social_invalid_plan:'Kiểm tra sản phẩm, kênh và giờ bắt đầu (ít nhất một phút từ bây giờ).',
 social_invalid_target:'Kênh đã chọn không hợp lệ.',
 social_youtube_consent:'Chọn quyền riêng tư YouTube và xác nhận nội dung.',
 social_media_unavailable:'Cần kho R2/S3 công khai, FFmpeg và cấu hình AI phù hợp.',
 publishing_disabled:'Hãy bật quyền đăng thật trong AI Agent.',
 agent_forbidden:'Hãy bật AI Agent và dùng tài khoản chủ workspace.',
 social_instagram_unavailable:'Không tìm thấy tài khoản Instagram chuyên nghiệp hoặc chưa cấp quyền Instagram cho Fanpage.',
 social_target_unavailable:'Kênh đã ngắt kết nối hoặc chưa cấp quyền đăng.',
 social_youtube_unavailable:'Chưa kết nối đúng kênh YouTube hoặc phiên cấp quyền hết hạn.',
 social_tiktok_unavailable:'Chưa cấu hình TikTok Upload hoặc tài khoản đã ngắt kết nối.',
 social_video_missing:'Không có video hợp lệ. Không đăng bài chỉ có văn bản.',
 social_generation_failed:'Agent không tạo được nội dung hoặc video.',
 social_no_products:'Không có sản phẩm đang bán, còn hàng và có ảnh phù hợp.',
 social_missed_slot:'Máy chủ đã bỏ lỡ giờ chạy; không đăng bù hàng loạt.',
 social_previous_pending:'Chiến dịch trước chưa hoàn tất, bỏ qua lượt này.',
 social_sending:'Đang gửi video ra nền tảng. Chờ kết quả trước khi sửa kế hoạch.',
 social_uncertain:'Không rõ nền tảng đã nhận hay chưa. Kiểm tra trực tiếp để tránh đăng trùng.',
 social_paused_or_stale:'Kế hoạch đã đổi, đã tắt hoặc sản phẩm/kết nối không còn hợp lệ.',
 stale_product:'Sản phẩm đã thay đổi sau khi tạo nội dung.',
 social_provider_failed:'Nền tảng không hoàn tất yêu cầu.',
 social_instagram_failed:'Instagram không xử lý được video.',
 social_instagram_timeout:'Instagram xử lý quá lâu.',
 daily_limit:'Đã đạt hạn mức chiến dịch AI hoặc ngân sách.',
 site_unavailable:'Website không còn được xuất bản.',
 conflict:'Kế hoạch đã thay đổi. Tải lại trước khi lưu.',
 resource_not_found:'Không tìm thấy dữ liệu trong workspace.',
 agent_internal:'Không thể hoàn tất yêu cầu. Thử lại sau.'
}
const showError=(e: unknown)=>{ const code=(e as any)?.response?.data?.code;error.value=errors[code]||errors.agent_internal! }
function date(v?:string){return v&& !v.startsWith('0001') ? new Date(v).toLocaleString('vi-VN') : '—'}
function dateInput(d:Date){const shifted=new Date(d.getTime()-d.getTimezoneOffset()*60000);return shifted.toISOString().slice(0,16)}
function key(t:Target){return t.channel+':'+t.account_id}
function selected(t:Target){return targets.value.some(x=>key(x)===key(t))}
function toggle(t:Target){targets.value=selected(t)?targets.value.filter(x=>key(x)!==key(t)):[...targets.value,t];confirm.value=false;cert.value=false}
const ytTarget=computed<Target|null>(()=>dashboard.value?.youtube.channel_id ? {channel:'youtube',account_id:dashboard.value.youtube.channel_id,account_name:dashboard.value.youtube.channel_name,version:dashboard.value.youtube.version}:null)
const ttTarget=computed<Target>(()=>dashboard.value?.tiktok.account_id?{channel:'tiktok',direct:direct.value,account_id:dashboard.value.tiktok.account_id,account_name:dashboard.value.tiktok.account_name,version:dashboard.value.tiktok.version}:{channel:'tiktok',account_id:'export',account_name:'TikTok'})
const isYoutube=computed(()=>targets.value.some(t=>t.channel==='youtube'))
const isTikTok=computed(()=>targets.value.some(t=>t.channel==='tiktok'))
function setMode(){if(isTikTok.value)targets.value=targets.value.map(t=>t.channel==='tiktok'?ttTarget.value:t);confirm.value=false}
function chooseTikTok(){const was=isTikTok.value;targets.value=targets.value.filter(t=>t.channel!=='tiktok');if(!was)targets.value.push(ttTarget.value);confirm.value=false}
const eligibleProducts=computed(()=>products.value.filter(p=>p.is_active && p.stock!==0 && (p.image_url || p.media_count>0)))
const ready=computed(()=>Boolean(dashboard.value?.publish_available&&dashboard.value?.agent_enabled&&dashboard.value?.media_available))
const openMac=location.hash==='#mac'
const macToken=ref('')
const voiceReady=computed(()=>voiceSource.value.startsWith('mac-')?dashboard.value?.mac_online:voiceSource.value?dashboard.value?.omnivoice_available:dashboard.value?.tts_available)
async function macPair(remove=false){
 if(!writable.value || busy.value || !window.confirm('Mã ghép cũ sẽ hết hiệu lực và lượt tạo giọng trên Mac đang chạy sẽ dừng. Tiếp tục?'))return
 busy.value=true
 macToken.value=''
 try{
 const path='/agents/social-video/mac'
 const result=remove?await api.delete(path):await api.post(path)
 macToken.value=result.data.token||''
 confirm.value=false
 await refresh()
 }catch(e){showError(e)}finally{busy.value=false}
}
const canSave=computed(()=>(!studio.value || (dashboard.value?.studio_languages && languages.value.length>0 && !generative.value && (!narration.value || voiceReady.value))) && writable.value && ready.value && !busy.value && !!site.value && !!start.value && (allProducts.value||chosen.value.length>0) && targets.value.length>0&&targets.value.length<=8&&confirm.value&&(!isYoutube.value||(!!privacy.value&&cert.value)))
const counters=computed(()=>{const ds=dashboard.value?.deliveries||[];return {sent:ds.filter(d=>['submitted','published','draft_sent','processed'].includes(d.status)).length,pending:ds.filter(d=>['waiting','pending','sending','polling','review'].includes(d.status)).length,issues:ds.filter(d=>['failed','uncertain'].includes(d.status)).length}})
function facebook(p:FacebookPageItem):Target{return {channel:'facebook',account_id:p.page_id,account_name:p.name,page_id:p.page_id}}
function fromDashboard(d:Dashboard){
 formRevision.value=d.plan.revision
 site.value=d.plan.site_id||sites.value.find(s=>s.is_published)?.id||0
 chosen.value=d.product_ids||[];allProducts.value=!chosen.value.length
 studio.value=!!d.studio_languages?.length
 languages.value=studio.value ? [...d.studio_languages!] : ['vi']
 voiceSource.value=d.plan.studio_voice||''
 narration.value=!!d.plan.studio_narration
 interval.value=d.plan.interval_hours||24;generative.value=d.plan.generative||false
 targets.value=[...(d.targets||[])];privacy.value=d.plan.youtube_privacy||''
 for(const t of targets.value)if(t.channel==='instagram'&&t.page_id)instagram.value[t.page_id]=t
 const next=new Date(d.plan.next_run_at);start.value=dateInput(next.getTime()>Date.now()+120000?next:new Date(Date.now()+15*60000))
 // OAuth reauthorization intentionally requires approving the new account again.
 if(ytTarget.value)targets.value=targets.value.map(t=>t.channel==='youtube'?ytTarget.value!:t)
 direct.value=!!d.tiktok.can_publish&&(!d.tiktok.can_upload||!!d.targets.find(t=>t.channel==='tiktok')?.direct)
 if(isTikTok.value)targets.value=targets.value.map(t=>t.channel==='tiktok'?ttTarget.value:t)
 confirm.value=false;cert.value=false
}
async function refresh(initial=false){
 try{const {data}=await api.get<Dashboard>('/agents/social-video');dashboard.value=data;if(data.mac_online)macToken.value='';if(initial)fromDashboard(data)}
 catch(e){if(initial)showError(e)}
}
async function loadProducts(){const id=site.value;products.value=[];if(!id)return;productLoading.value=true;try{const{data}=await api.get('/storefront/sites/'+id+'/products',{params:{lite:1}});if(site.value===id)products.value=data.products||[]}catch(e){showError(e)}finally{productLoading.value=false}}
watch(site,()=>{confirm.value=false;void loadProducts()})
watch([studio,voiceSource,narration,languages,site,interval,start,generative,privacy,allProducts,chosen],()=>{confirm.value=false},{deep:true})
let timer: ReturnType<typeof setInterval>|undefined
onMounted(async()=>{
 try{sites.value=((await api.get('/storefront/sites')).data.sites||[]).filter((s:Site)=>s.is_published);await refresh(true)}catch(e){showError(e)}finally{loading.value=false}
 const q=new URLSearchParams(location.search);if(q.get('youtube')==='connected'||q.get('tiktok')==='connected')success.value='Đã kết nối kênh. Kiểm tra và duyệt lại kế hoạch.';else if(q.has('youtube')||q.has('tiktok'))error.value='Kết nối kênh không thành công. Kiểm tra quyền OAuth.'
 timer=setInterval(()=>{if(!busy.value)void refresh()},20000)
})
onUnmounted(()=>{if(timer)clearInterval(timer)})
async function checkInstagram(id:string){busy.value=true;error.value='';try{const{data}=await api.post('/agents/social-video/instagram/check',{page_id:id});instagram.value[id]=data.target;success.value='Đã tìm thấy tài khoản Instagram.'}catch(e){showError(e)}finally{busy.value=false}}
async function connect(channel:'youtube'|'tiktok',mode='draft'){busy.value=true;error.value='';try{const {data}=await api.post('/agents/social-video/'+channel+'/connect'+(mode==='direct'?'?mode=direct':''));const u=new URL(data.url);if(!['accounts.google.com','www.tiktok.com'].includes(u.hostname)||u.protocol!=='https:')throw new Error('OAuth URL');location.assign(u.href)}catch(e){showError(e);busy.value=false}}
async function disconnect(channel:'youtube'|'tiktok'){if(!window.confirm('Ngắt kết nối kênh này? Những video chưa gửi sẽ không được đăng.'))return;busy.value=true;try{await api.post('/agents/social-video/'+channel+'/disconnect');targets.value=targets.value.filter(t=>t.channel!==channel);confirm.value=false;await refresh()}catch(e){showError(e)}finally{busy.value=false}}
async function save(){if(!canSave.value||!dashboard.value)return;busy.value=true;error.value='';success.value=''
 try{await api.put('/agents/social-video/plan',{revision:formRevision.value,site_id:site.value,product_ids:allProducts.value?[]:chosen.value,targets:targets.value,interval_hours:interval.value,start_at:new Date(start.value).toISOString(),generative:generative.value,...(dashboard.value.studio_languages?{studio_languages:studio.value?languages.value:[],studio_narration:studio.value&&narration.value,studio_voice:studio.value&&narration.value?voiceSource.value:''}:{}),youtube_privacy:privacy.value,youtube_certified:cert.value,confirm:confirm.value});await refresh(true);success.value='Đã duyệt kế hoạch. Agent sẽ tự tạo và gửi video đến các kênh đã chọn theo lịch.'}catch(e){showError(e)}finally{busy.value=false}}
async function pause(){if(!window.confirm('Tạm dừng Video Autopilot và hủy các lượt chưa gửi?'))return;busy.value=true;error.value='';try{await api.post('/agents/social-video/pause');await refresh(true);success.value='Đã tạm dừng. Video đã gửi lên nền tảng không bị xóa.'}catch(e){showError(e)}finally{busy.value=false}}
async function download(r:Run){busy.value=true;try{const {data}=await api.get('/agents/social-video/runs/'+r.id+'/download',{responseType:'blob'});const u=URL.createObjectURL(data);const a=document.createElement('a');a.href=u;a.download='pagepilot-video-'+r.id+'.mp4';a.click();setTimeout(()=>URL.revokeObjectURL(u),1000)}catch(e){showError(e)}finally{busy.value=false}}
async function copy(r:Run){if(!r.caption)return;copying.value=true;try{await navigator.clipboard.writeText(r.caption);success.value='Đã sao chép caption.'}catch{error.value='Không thể sao chép. Hãy chọn và sao chép văn bản.'}finally{copying.value=false}}
function reviewed(){review.value=0;success.value='Đã gửi video. Đang chờ TikTok xác nhận.';void refresh()}
function deliveryList(id:number){return dashboard.value?.deliveries.filter(d=>d.run_id===id)||[]}
function statusClass(status:string){return ['published','submitted','draft_sent','export_ready','ready'].includes(status)?'bg-emerald-50 text-emerald-800':['failed','uncertain'].includes(status)?'bg-amber-50 text-amber-800':'bg-slate-100 text-slate-600'}
</script>

<template>
 <div class="min-h-screen bg-slate-50 px-4 py-6 md:p-8">
  <router-link to="/agents" class="inline-flex items-center gap-2 text-sm text-slate-500 hover:text-emerald-700"><ArrowLeft class="h-4 w-4"/> AI Agent</router-link>
  <AIConfigModal v-if="showConfig && auth.isAdmin && !auth.viewing" @close="showConfig=false;confirm=false;refresh()"/>
  <header class="my-5 flex flex-wrap items-center justify-between gap-4">
   <div><div class="flex items-center gap-3"><div class="rounded-xl bg-emerald-700 p-3 text-white"><Clapperboard class="h-6 w-6"/></div><h1 class="text-2xl font-bold text-slate-900 md:text-3xl">Video Autopilot</h1></div><p class="mt-2 text-sm text-slate-500">Tự tạo video sản phẩm, viết caption và gửi đa kênh theo lịch đã duyệt.</p></div>
   <div class="flex items-center gap-2"><span class="rounded-full px-3 py-1.5 text-sm font-semibold" :class="dashboard?.plan.enabled&&ready?'bg-emerald-100 text-emerald-800':'bg-slate-200 text-slate-600'">{{ dashboard?.plan.enabled&&ready?'Đang hoạt động':'Đang tắt' }}</span><button class="rounded-xl border bg-white p-2.5 text-slate-600" :disabled="busy" @click="refresh()"><RefreshCw class="h-5 w-5"/></button></div>
  </header>
  <details v-if="dashboard && writable" id="mac" class="mb-4 rounded-2xl border bg-white p-4 text-sm text-slate-700" :open="openMac">
   <summary class="cursor-pointer font-bold">OmniVoice · Mac <span class="ml-2 rounded-full px-2 py-1 text-xs" :class="dashboard.mac_online?'bg-emerald-100 text-emerald-800':'bg-slate-100 text-slate-700'">{{ dashboard.mac_online?'Đã kết nối':'Chưa kết nối' }}</span></summary>
   <ol class="my-3 list-decimal space-y-2 pl-5">
    <li><a class="font-semibold text-emerald-700 underline" href="/PagePilot-Mac.zip" download>Tải bộ cài cho Mac Apple Silicon</a> · Python 3.11 / 3.12</li>
    <li>Giải nén và mở PagePilot.command. Lần đầu cần khoảng 8 GB trống.</li>
    <li>Nếu macOS báo không thể mở vì nhà phát triển chưa được xác định: mở Terminal, gõ bash và một dấu cách, kéo tệp PagePilot.command vào cửa sổ Terminal rồi nhấn Enter.</li>
    <li>Tạo mã ghép bên dưới và dán vào Terminal trên Mac của bạn. Giữ kín mã. Khi đã kết nối, chọn giọng OmniVoice Mac trong Video Studio hoặc kế hoạch.</li>
   </ol>
   <div class="flex flex-wrap gap-3">
    <button type="button" class="rounded-lg bg-emerald-700 px-3 py-2 font-semibold text-white" data-testid="mac-pair" :disabled="busy" @click="macPair()">Tạo mã ghép Mac</button>
    <button type="button" class="rounded-lg border px-3 py-2" :disabled="busy" @click="macPair(true)">Thu hồi mã và ngắt Mac</button>
   </div>
   <div v-if="macToken" class="mt-3 flex gap-2"><input type="text" readonly autocomplete="off" data-i18n="skip" class="min-w-0 grow rounded border p-2 font-mono" :value="macToken" @focus="($event.target as HTMLInputElement).select()"/><button type="button" @click="macToken=''">Ẩn mã</button></div>
   <p class="mt-3 text-xs text-slate-500">Chỉ lời đọc và thông tin giọng được gửi tới Mac. Giữ máy thức và Terminal mở khi đến lịch. Nếu mất kết nối, lượt đăng dùng giọng Mac sẽ bị bỏ qua.</p>
  </details>
  <div v-if="error" role="alert" class="mb-4 rounded-xl border border-red-200 bg-red-50 p-3 text-sm text-red-800">{{ error }}</div>
  <div v-if="success" role="status" class="mb-4 rounded-xl border border-emerald-200 bg-emerald-50 p-3 text-sm text-emerald-800">{{ success }}</div>
  <p v-if="loading" class="py-8 text-slate-500">Đang tải...</p>
  <div v-else-if="dashboard" class="space-y-5">
   <div class="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
    <div class="rounded-2xl border border-slate-200 bg-white p-4"><CalendarClock class="mb-3 h-5 w-5 text-emerald-700"/><p class="text-xs font-semibold text-slate-500">Lượt chạy tiếp theo</p><p class="mt-1 font-semibold">{{ dashboard.plan.enabled?date(dashboard.plan.next_run_at):'—' }}</p></div>
    <div class="rounded-2xl border border-slate-200 bg-white p-4"><CheckCircle2 class="mb-3 h-5 w-5 text-emerald-700"/><p class="text-xs font-semibold text-slate-500">Đã gửi / đã nhận</p><p class="mt-1 text-2xl font-bold">{{ counters.sent }}</p></div>
    <div class="rounded-2xl border border-slate-200 bg-white p-4"><Video class="mb-3 h-5 w-5 text-slate-500"/><p class="text-xs font-semibold text-slate-500">Đang xử lý</p><p class="mt-1 text-2xl font-bold">{{ counters.pending }}</p></div>
    <div class="rounded-2xl border border-slate-200 bg-white p-4"><ShieldCheck class="mb-3 h-5 w-5 text-amber-600"/><p class="text-xs font-semibold text-slate-500">Cần kiểm tra</p><p class="mt-1 text-2xl font-bold">{{ counters.issues }}</p></div>
   </div>
   <div v-if="!ready" class="rounded-xl border border-amber-200 bg-amber-50 p-4 text-sm text-amber-900">
    <p v-if="!dashboard.agent_enabled||!dashboard.publish_available">Cần bật AI Agent và quyền đăng thật trước khi duyệt lịch.</p>
    <p v-if="!dashboard.media_available">Chưa sẵn sàng kho video R2/S3 hoặc FFmpeg.</p>
    <router-link to="/agents" class="mt-2 inline-block font-bold underline">Mở cài đặt AI Agent</router-link>
   </div>
   <div v-if="dashboard.plan.last_error" class="rounded-xl bg-amber-50 p-3 text-sm text-amber-800">{{ errors[dashboard.plan.last_error]||dashboard.plan.last_error }}</div>
   <div class="grid items-start gap-5 xl:grid-cols-[1fr_1.1fr]">
    <section class="rounded-2xl border border-slate-200 bg-white p-5">
     <h2 class="text-lg font-bold text-slate-900">1. Sản phẩm và lịch chạy</h2>
     <label class="mt-4 block text-sm font-semibold">Website đã xuất bản</label>
     <select v-model.number="site" class="mt-1 w-full rounded-lg border border-slate-300 p-2.5" @change="chosen=[]"><option :value="0">Chọn website</option><option v-for="s in sites" :key="s.id" :value="s.id" data-i18n="skip">{{ s.site_title }}</option></select>
     <label class="mt-4 flex gap-2 text-sm"><input v-model="allProducts" type="checkbox"/> Luân phiên tất cả sản phẩm đang bán, còn hàng và có ảnh</label>
     <div v-if="!allProducts" class="mt-3 max-h-48 space-y-2 overflow-auto rounded-xl border p-3">
      <p v-if="productLoading" class="text-sm text-slate-500">Đang tải sản phẩm...</p>
      <label v-for="p in eligibleProducts" :key="p.id" class="flex items-center gap-3 text-sm" data-i18n="skip"><input v-model="chosen" type="checkbox" :value="p.id"/><img v-if="p.image_url" :src="p.image_url" class="h-9 w-9 rounded object-cover" alt=""/>{{ p.name }}</label>
      <p v-if="!productLoading&&!eligibleProducts.length" class="text-sm text-slate-500">Chưa có sản phẩm phù hợp.</p>
     </div>
     <div class="mt-4 grid gap-3 sm:grid-cols-2">
      <label class="text-sm font-semibold">Lần chạy đầu<input v-model="start" type="datetime-local" class="mt-1 w-full rounded-lg border border-slate-300 p-2.5 font-normal"/></label>
      <label class="text-sm font-semibold">Tần suất<select v-model.number="interval" class="mt-1 w-full rounded-lg border border-slate-300 p-2.5 font-normal"><option :value="8">Mỗi 8 giờ</option><option :value="12">Mỗi 12 giờ</option><option :value="24">Mỗi ngày</option><option :value="48">Mỗi 2 ngày</option></select></label>
     </div>
     <p class="mt-2 text-xs text-slate-500">Mỗi lượt tạo 1 video dọc 9:16 cho 1 sản phẩm. Agent quay vòng và bỏ qua hàng đã hết, không chạy bù hàng loạt. Giờ bắt đầu theo múi giờ thiết bị; thời điểm đăng phụ thuộc thời gian render và xử lý.</p>
     <div class="mt-4 rounded-xl bg-slate-50 p-4">
      <div v-if="dashboard.studio_languages" class="mb-4 border-b border-slate-200 pb-4">
       <label class="flex items-center gap-2 font-bold text-emerald-800"><input v-model="studio" type="checkbox" data-testid="studio-mode" @change="generative=false"/>Video Studio · Dựng tự động</label>
       <p class="mt-1 text-xs leading-5 text-slate-600">Dựng 3 cảnh từ ảnh sản phẩm, chuyển cảnh nhẹ và gắn phụ đề trực tiếp vào video dọc.</p>
       <div v-if="studio" class="mt-3 space-y-3">
        <button v-if="auth.isAdmin && !auth.viewing" type="button" class="text-xs font-semibold text-emerald-700 underline" @click="showConfig=true">Cấu hình dịch vụ giọng đọc</button>
        <fieldset><legend class="text-sm font-semibold">Ngôn ngữ cho lời đọc, phụ đề và bài đăng</legend>
         <div class="mt-2 flex flex-wrap gap-2"><label v-for="(name,key) in locales" :key="key" class="flex cursor-pointer items-center gap-2 rounded-lg border px-3 py-2 text-xs" :class="languages.includes(String(key))?'bg-emerald-50 border-emerald-500 text-emerald-900':'bg-white'"><input v-model="languages" type="checkbox" :value="key" data-testid="studio-language"/><span data-i18n="skip">{{ name }}</span></label></div>
        </fieldset>
        <p v-if="!languages.length" class="text-xs text-amber-800">Chọn ít nhất một ngôn ngữ.</p>
        <p v-else class="text-xs leading-5 text-slate-600">Mỗi lượt đăng một phiên bản cho tất cả kênh đã chọn. Từng sản phẩm luân phiên theo thứ tự bạn chọn.</p>
        <label class="block text-xs font-bold">Nguồn giọng đọc
         <select v-model="voiceSource" data-testid="studio-source" class="mt-1 block w-full rounded-lg border bg-white p-2 text-sm font-normal">
          <option value="">Dịch vụ giọng mặc định</option>
          <option value="mac-female" :disabled="!dashboard.mac_online">OmniVoice Mac · Nữ</option>
          <option value="mac-male" :disabled="!dashboard.mac_online">OmniVoice Mac · Nam</option>
          <option value="omni-female" :disabled="!dashboard.omnivoice_available">OmniVoice · Nữ</option>
          <option value="omni-male" :disabled="!dashboard.omnivoice_available">OmniVoice · Nam</option>
         </select>
        </label>
        <p v-if="!dashboard.omnivoice_available&&!dashboard.mac_online" class="text-xs text-slate-500">OmniVoice chưa kết nối máy chủ giọng đọc riêng.</p>
        <label class="flex items-center gap-2 text-sm font-semibold"><input v-model="narration" data-testid="studio-voice" type="checkbox" :disabled="!voiceReady&&!narration"/>Thêm giọng đọc AI theo từng cảnh</label>
        <p v-if="!voiceReady" class="text-xs text-amber-800">Máy chủ chưa cấu hình giọng đọc. Bạn vẫn có thể dựng video chỉ có phụ đề.</p>
        <p v-if="narration" class="text-xs leading-5 text-slate-600">Mỗi video dùng tối đa 3 yêu cầu đọc có thể tính phí. Giọng cần hỗ trợ các ngôn ngữ đã chọn. Nếu tạo giọng lỗi, Agent bỏ qua lượt đăng.</p>
       </div>
      </div>
      <template v-if="!studio">
      <p class="text-sm font-semibold">Video quảng cáo từ ảnh thật</p><p class="mt-1 text-xs text-slate-500">12 giây, phụ đề giới thiệu sản phẩm và caption do AI viết. Không nhạc nền.</p>
      <label class="mt-3 flex items-start gap-2 text-sm"><input v-model="generative" :disabled="!dashboard.generative_available" type="checkbox" class="mt-1"/><span>Sinh cảnh chuyển động bằng Gemini AI (có thể tính phí). Nếu dịch vụ lỗi, dùng bản dựng từ ảnh thật. Có thể xuất hiện sai khác hình sản phẩm.</span></label>
      </template>
      <p class="mt-2 text-xs text-slate-500">Hạn mức AI dùng chung: {{ dashboard.daily_limit }} chiến dịch / 24 giờ.</p>
     </div>
    </section>
    <section class="rounded-2xl border border-slate-200 bg-white p-5">
     <h2 class="text-lg font-bold text-slate-900">2. Kênh đăng video</h2>
     <div class="mt-4 space-y-3">
      <div class="rounded-xl border p-3"><div class="flex items-center justify-between"><h3 class="font-semibold text-blue-700">Facebook</h3><router-link to="/pages" class="text-xs font-semibold text-emerald-700">Quản lý Fanpage</router-link></div>
       <p class="my-2 text-xs text-slate-500">Đăng video lên Fanpage đã cấp quyền đăng bài.</p>
       <div v-for="p in dashboard.pages" :key="p.page_id" class="py-1.5"><label class="flex gap-2 text-sm" data-i18n="skip"><input :checked="selected(facebook(p))" type="checkbox" @change="toggle(facebook(p))"/>{{ p.name }}</label></div><p v-if="!dashboard.pages.length" class="text-sm text-slate-500">Chưa có Fanpage kết nối.</p></div>
      <div class="rounded-xl border p-3"><h3 class="font-semibold text-pink-700">Instagram Reels</h3><p class="my-2 text-xs text-slate-500">Cần tài khoản Instagram chuyên nghiệp liên kết với Fanpage và quyền xuất bản Instagram.</p>
       <div v-for="p in dashboard.pages" :key="p.page_id" class="flex flex-wrap items-center gap-2 py-1.5"><button class="rounded-lg border px-2 py-1 text-xs" :disabled="busy" @click="checkInstagram(p.page_id)">Kiểm tra Instagram</button><span v-if="!instagram[p.page_id]" class="text-xs text-slate-500" data-i18n="skip">{{ p.name }}</span><label v-if="instagram[p.page_id]" class="flex gap-2 text-sm" data-i18n="skip"><input :checked="selected(instagram[p.page_id]!)" type="checkbox" @change="toggle(instagram[p.page_id]!)"/>@{{ instagram[p.page_id]?.account_name }}</label></div>
      </div>
      <div class="rounded-xl border p-3"><div class="flex flex-wrap items-center justify-between gap-2"><h3 class="font-semibold text-red-700">YouTube Shorts</h3><div class="flex gap-2"><button v-if="dashboard.youtube_available" class="rounded-lg border px-2 py-1 text-xs" :disabled="busy" @click="connect('youtube')">{{ ytTarget?'Kết nối lại':'Kết nối YouTube' }}</button><button v-if="ytTarget" class="text-xs text-red-700" :disabled="busy" @click="disconnect('youtube')">Ngắt kết nối</button></div></div>
       <p v-if="!dashboard.youtube_available" class="mt-2 text-xs text-slate-500">Cần cấu hình OAuth YouTube Data API trên máy chủ, sau đó kết nối tại đây.</p>
       <label v-if="ytTarget" class="mt-2 flex gap-2 text-sm" data-i18n="skip"><input :checked="selected(ytTarget)" type="checkbox" @change="toggle(ytTarget)"/>{{ ytTarget.account_name }}</label>
       <div v-if="isYoutube" class="mt-3 space-y-2"><label class="block text-sm font-semibold">Quyền riêng tư<select v-model="privacy" class="mt-1 w-full rounded-lg border p-2 font-normal"><option value="">Chọn quyền riêng tư</option><option value="private">Riêng tư</option><option value="unlisted">Không công khai</option><option value="public">Công khai</option></select></label><label class="flex items-start gap-2 text-xs"><input v-model="cert" type="checkbox" class="mt-0.5"/>Tôi xác nhận video không dành riêng cho trẻ em, tuân thủ nguyên tắc cộng đồng và điều khoản YouTube.</label><a href="https://www.youtube.com/t/terms" target="_blank" rel="noopener noreferrer" class="text-xs text-emerald-700 underline">Điều khoản YouTube</a></div>
      </div>
      <div class="rounded-xl border p-3"><div class="flex flex-wrap items-center justify-between gap-2"><h3 class="font-semibold text-slate-900">TikTok</h3><div class="flex flex-wrap gap-2"><button v-if="dashboard.tiktok_available" :disabled="busy" class="rounded-lg border px-2 py-1 text-xs" @click="connect('tiktok')">Kết nối để gửi nháp</button><button v-if="dashboard.tiktok_available" :disabled="busy" class="rounded-lg border border-slate-300 px-2 py-1 text-xs" @click="connect('tiktok','direct')">Cấp quyền đăng trực tiếp</button><button v-if="dashboard.tiktok.account_id" :disabled="busy" class="text-xs text-red-700" @click="disconnect('tiktok')">Ngắt kết nối</button></div></div>
       <label class="mt-2 flex items-center gap-2 text-sm"><input :checked="isTikTok" type="checkbox" @change="chooseTikTok()"/>{{ dashboard.tiktok.account_id?(direct?'Duyệt và đăng trực tiếp trong PagePilot':'Tự gửi bản nháp vào TikTok'):'Chuẩn bị MP4 và caption cho TikTok' }}</label>
       <label v-if="dashboard.tiktok.can_publish&&dashboard.tiktok.can_upload" class="mt-2 block text-sm"><input v-model="direct" type="checkbox" @change="setMode"/> Đăng trực tiếp sau khi xem từng video</label>
       <p v-if="dashboard.tiktok.account_id" class="mt-1 text-xs text-slate-600" data-i18n="skip">{{ dashboard.tiktok.account_name }}</p><p v-if="direct" class="mt-2 text-xs text-slate-500">Trong 7 ngày, mở lịch sử để duyệt video, sửa caption và chọn quyền riêng tư. TikTok giới hạn ứng dụng chưa qua kiểm duyệt ở chế độ riêng tư.</p><p v-else class="mt-2 text-xs text-slate-500">TikTok yêu cầu bạn hoàn tất đăng trên ứng dụng. Không tự công khai video. Nếu không kết nối API, tải file và đăng thủ công.</p>
      </div>
     </div>
    </section>
   </div>
   <section class="rounded-2xl border border-emerald-200 bg-white p-5">
    <h2 class="flex gap-2 text-lg font-bold text-slate-900"><ShieldCheck class="h-6 w-6 text-emerald-700"/>3. Duyệt kế hoạch một lần</h2>
    <p class="mt-2 text-sm text-slate-500">Agent tự tạo video mới và gửi đến đúng kênh đã chọn mỗi lần đến lịch. Riêng TikTok Direct Post cần duyệt từng video. Sửa kế hoạch, đổi kênh hoặc bật lại phải xác nhận lại.</p>
    <div v-if="studio" class="mt-3 rounded-lg bg-slate-50 p-3 text-sm"><strong>Video Studio</strong> · {{ narration?'Giọng AI và phụ đề':'Chỉ phụ đề' }}<span v-if="narration && voiceSource"> · {{ voiceSource==='mac-male'?'OmniVoice Mac · Nam':voiceSource==='mac-female'?'OmniVoice Mac · Nữ':voiceSource==='omni-male'?'OmniVoice · Nam':'OmniVoice · Nữ' }}</span><p data-i18n="skip">{{ languageOrder }}</p></div>
    <label class="mt-4 flex items-start gap-3 rounded-xl bg-emerald-50 p-3 text-sm font-medium text-emerald-900"><input v-model="confirm" type="checkbox" class="mt-1"/><span>Tôi có quyền sử dụng ảnh và nội dung sản phẩm; đồng ý để AI tạo video, sử dụng hạn mức AI và gửi/đăng thật đến các kênh được chọn theo lịch này. Tôi chịu trách nhiệm kiểm tra nội dung và có thể tạm dừng bất cứ lúc nào.</span></label>
    <div class="mt-4 flex flex-wrap gap-3"><button :disabled="!canSave" class="inline-flex items-center gap-2 rounded-xl bg-emerald-700 px-5 py-3 font-bold text-white disabled:opacity-45" @click="save"><PlayCircle class="h-5 w-5"/>{{ dashboard.plan.enabled?'Duyệt lại và cập nhật':'Duyệt và bật Autopilot' }}</button><button v-if="dashboard.plan.enabled" :disabled="busy||!writable" class="inline-flex items-center gap-2 rounded-xl border border-slate-300 px-5 py-3 text-sm font-semibold" @click="pause"><PauseCircle class="h-5 w-5"/>Tạm dừng</button></div>
   </section>
   <section class="rounded-2xl border border-slate-200 bg-white p-5">
    <h2 class="text-lg font-bold">Lịch sử video và kết quả từng kênh</h2><p class="mt-1 text-xs text-slate-500">Hiển thị 40 lượt gần nhất. Trạng thái đã nhận không đồng nghĩa với đã công khai.</p>
    <p v-if="!dashboard.runs.length" class="py-8 text-center text-sm text-slate-500">Chưa có lượt tạo video. Duyệt kế hoạch để bắt đầu.</p>
    <article v-for="r in dashboard.runs" :key="r.id" class="mt-4 rounded-xl border p-4">
     <div class="flex flex-wrap items-center justify-between gap-2"><div><h3 class="font-semibold" data-i18n="skip">{{ r.product_name }}</h3><p class="mt-1 text-xs text-slate-500">{{ date(r.slot) }} <span v-if="r.studio_language">· Video Studio · {{ locales[r.studio_language] }} · {{ r.studio_narration?'Giọng AI và phụ đề':'Chỉ phụ đề' }}</span></p></div><span class="rounded-full px-3 py-1 text-xs font-semibold" :class="statusClass(r.status)">{{ states[r.status]||r.status }}</span></div>
     <p v-if="r.error_code" class="mt-2 text-xs text-amber-800">{{ errors[r.error_code]||r.error_code }}</p>
     <div class="mt-3 grid gap-2 sm:grid-cols-2 lg:grid-cols-4"><div v-for="d in deliveryList(r.id)" :key="d.id" class="rounded-lg bg-slate-50 p-3"><p class="text-sm font-bold">{{ channels[d.channel] }}</p><p class="truncate text-xs text-slate-600" data-i18n="skip">{{ d.account_name }}</p><p class="mt-2 inline-block rounded px-2 py-1 text-xs font-semibold" :class="statusClass(d.status)">{{ states[d.status]||d.status }}</p><p v-if="d.visibility" class="mt-1 text-xs">{{ visibility[d.visibility]||d.visibility }}</p><button v-if="d.status==='review'&&d.review_url" class="mt-2 rounded-lg bg-slate-900 px-3 py-2 text-xs text-white" @click="review=d.id">Xem và đăng TikTok</button><a v-if="d.channel==='youtube'&&d.external_id" :href="'https://www.youtube.com/watch?v='+encodeURIComponent(d.external_id)" target="_blank" rel="noopener noreferrer" class="mt-1 block text-xs underline">Mở YouTube</a><a v-if="d.channel==='facebook'&&d.external_id" :href="'https://www.facebook.com/'+encodeURIComponent(d.account_id)+'/videos/'+encodeURIComponent(d.external_id)+'/'" target="_blank" rel="noopener noreferrer" class="mt-1 block text-xs underline">Mở video Facebook</a><details v-if="d.final_caption" class="mt-1 text-xs"><summary>Caption TikTok</summary><p class="whitespace-pre-wrap break-words" data-i18n="skip">{{ d.final_caption }}</p></details><p v-if="d.error_code" class="mt-1 text-xs text-amber-800">{{ errors[d.error_code]||d.error_code }}</p><p v-if="d.external_id" class="mt-1 break-all text-[11px] text-slate-500" data-i18n="skip">ID: {{ d.external_id }}</p></div></div>
     <template v-for="d in deliveryList(r.id)" :key="d.id"><TikTokReview v-if="review===d.id&&d.status==='review'&&d.review_url" :id="d.id" :video="d.review_url" :caption="r.caption||''" @close="review=0" @sent="reviewed"/></template>
     <div v-if="r.video_url" class="mt-3 flex flex-wrap gap-2"><button class="rounded-lg border px-3 py-2 text-sm font-semibold" @click="preview=preview===r.id?0:r.id">{{ preview===r.id?'Đóng xem trước':'Xem video và caption' }}</button><button :disabled="busy" class="inline-flex gap-2 rounded-lg border px-3 py-2 text-sm font-semibold" @click="download(r)"><Download class="h-4 w-4"/>Tải MP4</button><button :disabled="copying" class="rounded-lg border px-3 py-2 text-sm font-semibold" @click="copy(r)">Sao chép caption</button><a v-if="deliveryList(r.id).some(d=>d.channel==='tiktok')" href="https://www.tiktok.com/upload" target="_blank" rel="noopener noreferrer" class="rounded-lg border px-3 py-2 text-sm font-semibold">Mở TikTok</a></div>
     <div v-if="preview===r.id && writable" data-pp-source="group" :data-pp-text="r.caption" :data-pp-video="r.video_url" :data-pp-label="r.product_name" class="mt-3">
       <RouterLink to="/extension" target="_blank" class="text-sm font-bold text-emerald-700">Đăng hội nhóm · Tiện ích Facebook ↗</RouterLink>
     </div>
     <div v-if="preview===r.id" class="mt-4 grid gap-4 sm:grid-cols-[180px_1fr]"><video :src="r.video_url" controls playsinline preload="metadata" class="max-h-80 w-full rounded-lg bg-black"/><p class="whitespace-pre-wrap text-sm text-slate-700" data-i18n="skip">{{ r.caption }}</p></div>
    </article>
   </section>
  </div>
 </div>
</template>
