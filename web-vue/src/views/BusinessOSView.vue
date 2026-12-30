<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { Activity, ArrowRight, Bot, CheckCircle2, Globe, Megaphone, RefreshCw, Settings2, ShoppingCart, Users } from 'lucide-vue-next'
import { api } from '../lib/api'
import { useAuthStore } from '../stores/auth.stores'
import type { Site } from '../types/store'
import type { FacebookPageItem } from '../types/page'

type Config={enabled:boolean;knowledge:string;audience:string;daily_limit:number;estimate_per_campaign:number;daily_budget:number;monthly_budget:number;revision:number}
type Plan={id:number;site_id:number;goal:string;brief:string;strategy:string;status:string;ai_status:string;error_code?:string;creative:boolean;generative:boolean;format:string;narration:boolean;ad_budget:number;revision:number;created_at:string}
type Task={id:number;product_id:number;product_name:string;status:string;campaign_id:number;campaign_status:string;estimate:number;reason:string;error_code?:string;video_url?:string;narrated?:boolean;voice_warning?:string;campaign_revision:number;posts?:string[];image_url?:string}
type Draft={id:number;sales_draft_id:number;conversation_id:number;site_id:number;product_name:string;variant_name:string;unit_price:number;quantity:number;status:string;revision:number}
type Lead={id:number;conversation_id:number;intent:string;lead_suggestion:string;product_id:number;variant_id:number;status:string;updated_at:string}
type Product={id:number;name:string;price:number;stock:number;sold:number;reason:string}
type Snapshot={products:Product[];metrics:{orders:number;paid_orders:number;paid_value:number;campaigns:number;visits:number;cart_sessions:number};research:{name:string;posts:number;interactions:number}[];leads:Lead[];insights:string[]}
type Dashboard={settings:Config;plans:Plan[]|null;order_drafts:Draft[]|null;used:number;month_used:number;limit:number;tts_available:boolean;generative_available:boolean;agent_available:boolean;profile_enabled:boolean;publish_available:boolean}
const auth=useAuthStore(), writable=computed(()=>auth.isOwner&&!auth.viewing)
const sites=ref<Site[]>([]), site=ref(0), loading=ref(true), busy=ref(false), error=ref(''), notice=ref('')
const data=ref<Dashboard|null>(null), config=ref<Config|null>(null), snap=ref<Snapshot|null>(null), detail=ref<{plan:Plan;tasks:Task[]}|null>(null), orderLink=ref('')
const pages=ref<FacebookPageItem[]>([]), publishPages=ref<string[]>([]), selectedCampaigns=ref<number[]>([]), mediaChoice=ref<Record<number,string>>({}), startAt=ref(''), gap=ref(1440)
const tab=ref('plans'), active=ref(0), brief=ref(''), goal=ref('sales'), count=ref(3), selected=ref<number[]>([]), creative=ref(true), format=ref('9:16'), narration=ref(false), generative=ref(false), ai=ref(true), adBudget=ref(0), qty=ref<Record<number,number>>({}), followup=ref<Record<number,string>>({})
const availableSites=computed(()=>sites.value.filter(s=>s.is_published))
const plans=computed(()=>(data.value?.plans||[]).filter(p=>!site.value||p.site_id===site.value))
const drafts=computed(()=>(data.value?.order_drafts||[]).filter(d=>d.site_id===site.value))
const changed=computed(()=>JSON.stringify(config.value)!==JSON.stringify(data.value?.settings))
const currentPlan=computed(()=>detail.value?.plan)
const readyTasks=computed(()=>(detail.value?.tasks||[]).filter(t=>t.campaign_status==='ready'&&t.posts?.length))
const publishTasks=computed(()=>readyTasks.value.filter(t=>selectedCampaigns.value.includes(t.campaign_id)))
const postTotal=computed(()=>publishTasks.value.reduce((n,t)=>n+(t.posts?.length||0),0))
const publishPreview=computed(()=>{let n=0;const base=new Date(startAt.value).valueOf();return publishTasks.value.map(t=>({id:t.campaign_id,times:(t.posts||[]).map(()=>{const time=Number.isFinite(base)?new Date(base+n*gap.value*60000).toLocaleString():'';n++;return time})}))})
watch(active,()=>{selectedCampaigns.value=[];mediaChoice.value={}})
watch(detail,(next,prev)=>{if(!next||!prev)return;selectedCampaigns.value=selectedCampaigns.value.filter(id=>{const before=prev.tasks.find(t=>t.campaign_id===id),after=next.tasks.find(t=>t.campaign_id===id);return !!before&&!!after&&after.campaign_status==='ready'&&before.campaign_revision===after.campaign_revision})})

const ready=computed(()=>!!data.value?.agent_available&&!!data.value?.profile_enabled&&!!data.value?.settings.enabled&&writable.value)
const cost=computed(()=>(selected.value.length||Math.min(count.value,snap.value?.products.length||0))*(data.value?.settings.estimate_per_campaign||0))
const labels:Record<string,string>={review:'Chờ duyệt',planning:'Đang lập kế hoạch',approved:'Đã duyệt',complete:'Đã tiếp nhận hết',cancelled:'Đã hủy',waiting:'Chờ hạn mức',admitted:'Đã tiếp nhận',blocked:'Cần xử lý',queued:'Chờ xử lý',generating:'Đang tạo nội dung',ready:'Chờ duyệt nội dung',scheduled:'Đã lên lịch',failed:'Thất bại',sent:'Đã gửi',handoff:'Cần nhân viên tiếp quản',buy:'Muốn mua',price:'Hỏi giá',availability:'Hỏi tồn kho',product:'Hỏi sản phẩm',shipping:'Hỏi vận chuyển',complaint:'Khiếu nại',other:'Khác',new:'Khách mới',hesitant:'Đang cân nhắc',follow_up:'Cần chăm sóc',fallback:'Dùng kế hoạch dữ liệu'}
const errors:Record<string,string>={publishing_disabled:'Máy chủ chưa cho phép đăng thật.',invalid_schedule:'Lịch đăng không hợp lệ. Chọn thời gian trong 30 ngày tới.',invalid_pages:'Fanpage đã thay đổi kết nối.',stale_product:'Sản phẩm đã thay đổi, cần tạo lại chiến dịch.',business_unavailable:'Business OS chưa sẵn sàng trên backend.',agent_disabled:'Hãy bật AI Agent và Business OS.',invalid_input:'Vui lòng kiểm tra các thông tin và cấu hình.',conflict:'Dữ liệu đã thay đổi hoặc yêu cầu đã được xử lý. Hãy tải lại.',daily_limit:'Đã đạt hạn mức sử dụng.',site_unavailable:'Website hoặc sản phẩm không còn đủ điều kiện.',sales_product_changed:'Giá, biến thể hoặc tồn kho đã thay đổi. Kiểm tra lại.',agent_forbidden:'Tài khoản không có quyền thực hiện.',resource_not_found:'Không tìm thấy dữ liệu được phép truy cập.'}
const money=(n:number)=>new Intl.NumberFormat('vi-VN',{style:'currency',currency:'VND',maximumFractionDigits:0}).format(n||0)
const label=(s:string)=>labels[s]||s
let timer:ReturnType<typeof setInterval>|undefined, stopped=false, sequence=0, detailSeq=0
function fail(e:any){error.value=errors[e?.response?.data?.code]||'Không thể hoàn tất thao tác. Vui lòng thử lại.'}
async function refresh(force=false){const keep=changed.value&&!force
 try{const r=(await api.get<Dashboard>('/agents/business')).data;if(stopped)return;data.value=r;if(!keep)config.value={...r.settings};if(!r.tts_available)narration.value=false;if(!r.generative_available)generative.value=false}catch(e){fail(e)}
}
async function loadSite(){const v=++sequence;const id=site.value;snap.value=null;selected.value=[];active.value=0;detail.value=null;orderLink.value=''
 if(!id)return;try{const r=(await api.get<Snapshot>('/agents/business/site/'+id)).data;if(!stopped&&v===sequence)snap.value=r}catch(e){if(v===sequence)fail(e)}}
async function loadDetail(id:number){active.value=id;const seq=++detailSeq;try{const r=(await api.get('/agents/business/plans/'+id)).data;if(!stopped&&seq===detailSeq&&active.value===id)detail.value=r}catch(e){if(seq===detailSeq)fail(e)}}
async function execute(fn:()=>Promise<void>){if(busy.value||!writable.value)return;busy.value=true;error.value='';notice.value='';try{await fn()}catch(e){fail(e)}finally{busy.value=false}}
async function save(){if(!config.value)return;if(config.value.daily_limit>3&&!window.confirm('Tăng giới hạn chiến dịch có thể làm tăng chi phí AI. Bạn xác nhận?'))return
 await execute(async()=>{await api.put('/agents/business',{...config.value,confirm_cost:true});await refresh(true);notice.value='Đã lưu cấu hình Business OS.'})}
watch(site,()=>{void loadSite()})
watch(generative,v=>{if(v){format.value='9:16';narration.value=false}})
watch(creative,v=>{if(!v){generative.value=false;narration.value=false}})
let requestKey=''
async function create(){if(!ready.value||brief.value.trim().length<3||!site.value)return
 if((ai.value||generative.value||narration.value)&&!window.confirm('AI có thể phát sinh chi phí theo nhà cung cấp. Chỉ tạo bản kế hoạch và bản nháp, không tự đăng/gửi thật. Bạn xác nhận?'))return
 await execute(async()=>{if(!requestKey)requestKey=crypto.randomUUID();const r=await api.post('/agents/business/plans',{site_id:site.value,goal:goal.value,brief:brief.value,product_ids:selected.value,count:count.value,creative:creative.value,format:format.value,generative:generative.value,narration:narration.value,ad_budget:adBudget.value,ai:ai.value,confirm_cost:true,request_key:requestKey});requestKey='';brief.value='';await refresh();await loadDetail(r.data.plan.id);notice.value='Đã tạo kế hoạch kinh doanh.'})}
async function action(p:Plan,action:string){if(action==='approve'&&!window.confirm('Xác nhận tiếp nhận các chiến dịch theo hạn mức. Nội dung vẫn phải duyệt trước khi đăng. Chi phí AI có thể phát sinh.'))return
 if(action==='cancel'&&!window.confirm('Hủy các công việc chưa tiếp nhận? Chiến dịch đã tạo vẫn quản lý ở AI Agent.'))return
 await execute(async()=>{await api.post('/agents/business/plans/'+p.id+'/action',{action,revision:p.revision,confirm_cost:action==='approve'});await refresh();await loadDetail(p.id);notice.value='Đã cập nhật kế hoạch.'})}
async function publishBatch(){
 if(!currentPlan.value||!publishTasks.value.length||!publishPages.value.length||!startAt.value)return
 if(!window.confirm('Xác nhận lên lịch tất cả nội dung đã chọn trên các Fanpage đã chọn? Bài sẽ đăng thật vào lịch đã định.'))return
 await execute(async()=>{await api.post('/agents/business/plans/'+currentPlan.value!.id+'/publish',{confirm:true,page_ids:publishPages.value,start_at:new Date(startAt.value).toISOString(),gap_minutes:gap.value,campaigns:publishTasks.value.map(t=>({id:t.campaign_id,revision:t.campaign_revision,media:(t.posts||[]).map(()=>mediaChoice.value[t.campaign_id]||'none')}))});selectedCampaigns.value=[];await refresh();await loadDetail(currentPlan.value!.id);notice.value='Đã lên lịch các bài đã duyệt.'})
}
async function makeOrder(l:Lead){await execute(async()=>{await api.post('/agents/business/order-drafts',{sales_draft_id:l.id,quantity:qty.value[l.id]||1});await refresh();notice.value='Đã tạo đề xuất đơn hàng. Chưa tạo đơn thật.'})}
async function orderAction(d:Draft,action:string){if(action==='approve'&&!window.confirm('Xác nhận giá và số lượng để chuẩn bị liên kết mua hàng? Không gửi tin hoặc thu tiền.'))return
 await execute(async()=>{const r=await api.post('/agents/business/order-drafts/'+d.id+'/action',{action,revision:d.revision});orderLink.value=r.data.product_url||'';await refresh();notice.value='Đã cập nhật đề xuất đơn hàng.'})}
async function remind(l:Lead){const t=followup.value[l.id];if(!t)return;await execute(async()=>{await api.post('/agents/business/leads/'+l.conversation_id+'/follow-up',{at:new Date(t).toISOString()});notice.value='Đã lưu lịch nhắc chăm sóc. Không gửi tin.'})}
onMounted(async()=>{await refresh(true);try{sites.value=(await api.get('/storefront/sites')).data.sites||[];site.value=availableSites.value[0]?.id||0;if(auth.can('posts'))pages.value=((await api.get('/pages')).data.pages||[]).filter((p:FacebookPageItem)=>p.is_connected)}catch(e){fail(e)}loading.value=false;if(!stopped)timer=setInterval(()=>{if(document.visibilityState==='visible'&&!busy.value){void refresh();if(active.value)void loadDetail(active.value)}},15000)})
onUnmounted(()=>{stopped=true;if(timer)clearInterval(timer)})
</script>

<template>
<div class="min-h-screen bg-slate-50 text-slate-900">
  <main class="mx-auto max-w-[1530px] space-y-5 px-4 py-6 sm:px-7 lg:px-9" data-testid="business-os">
    <header class="flex flex-wrap items-start justify-between gap-4">
      <div><router-link to="/agents" class="text-sm font-semibold text-emerald-700">← AI Agent</router-link><h1 class="mt-2 text-2xl font-extrabold tracking-tight sm:text-3xl">PagePilot AI Business OS</h1><p class="mt-1 text-sm text-slate-500">Điều hành bán hàng bằng mục tiêu, dữ liệu và phê duyệt tập trung.</p></div>
      <button class="flex items-center gap-2 rounded-xl border border-slate-200 bg-white px-4 py-2.5 text-sm font-semibold" @click="refresh(true);if(active)loadDetail(active)"><RefreshCw class="h-4 w-4"/> Tải lại</button>
    </header>
    <div v-if="error" role="alert" class="rounded-xl border border-rose-200 bg-rose-50 p-3 text-sm text-rose-800">{{ error }}</div>
    <div v-if="notice" role="status" class="rounded-xl border border-emerald-200 bg-emerald-50 p-3 text-sm text-emerald-800">{{ notice }}</div>
    <p v-if="loading" class="text-sm text-slate-500">Đang tải...</p>
    <template v-else-if="data">
      <div class="flex flex-wrap items-center gap-3 rounded-2xl border border-slate-200 bg-white p-4">
        <Globe class="h-5 w-5 text-emerald-700"/><label class="text-sm font-bold" for="biz-site">Website kinh doanh</label>
        <select id="biz-site" v-model.number="site" class="min-w-0 flex-1 rounded-lg border border-slate-200 p-2.5 text-sm"><option :value="0">Chọn website</option><option v-for="s in availableSites" :key="s.id" :value="s.id" data-i18n="skip">{{ s.site_title }}</option></select>
        <span class="rounded-full bg-slate-100 px-3 py-1 text-xs font-bold" :class="ready?'text-emerald-700':'text-amber-700'">{{ ready?'Đang hoạt động':'Chưa bật' }}</span>
        <router-link to="/agents/workflow" class="text-sm font-semibold text-emerald-700">Quy trình AI Agent <ArrowRight class="inline h-4 w-4"/></router-link>
      </div>
      <div v-if="!data.agent_available||!data.profile_enabled" class="rounded-xl bg-amber-50 p-3 text-sm text-amber-800">Hãy bật AI Agent trước khi lập kế hoạch kinh doanh. <router-link to="/agents" class="font-bold underline">Mở cài đặt AI Agent</router-link></div>
      <section class="grid grid-cols-2 gap-3 xl:grid-cols-4">
        <div class="rounded-2xl border border-slate-200 bg-white p-4"><p class="text-xs font-semibold text-slate-500">Chiến dịch / 24 giờ</p><p class="mt-2 text-2xl font-extrabold">{{ data.used }} / {{ data.limit }}</p><p class="mt-1 text-xs text-slate-500">Hạn mức chung toàn workspace</p></div>
        <div class="rounded-2xl border border-slate-200 bg-white p-4"><p class="text-xs font-semibold text-slate-500">Lượt truy cập / 30 ngày</p><p class="mt-2 text-2xl font-extrabold">{{ snap?.metrics.visits??'—' }}</p></div>
        <div class="rounded-2xl border border-slate-200 bg-white p-4"><p class="text-xs font-semibold text-slate-500">Đơn hàng / 30 ngày</p><p class="mt-2 text-2xl font-extrabold">{{ snap?.metrics.orders??'—' }}</p><p class="mt-1 text-xs text-slate-500">Đã thanh toán: {{ snap?.metrics.paid_orders??'—' }}</p></div>
        <div class="rounded-2xl border border-slate-200 bg-white p-4"><p class="text-xs font-semibold text-slate-500">Giá trị đã thanh toán / 30 ngày</p><p class="mt-2 break-words text-xl font-extrabold text-emerald-700">{{ snap?money(snap.metrics.paid_value):'—' }}</p></div>
      </section>
      <nav class="flex flex-wrap gap-2 border-b border-slate-200 pb-3">
        <button v-for="t in [{id:'plans',name:'Kế hoạch & sản xuất',icon:Bot},{id:'crm',name:'CRM & đơn hàng',icon:Users},{id:'insights',name:'Phân tích & quảng cáo',icon:Activity},{id:'settings',name:'Thiết lập & ngân sách',icon:Settings2}]" :key="t.id" class="inline-flex items-center gap-2 rounded-lg px-3 py-2.5 text-sm font-bold" :class="tab===t.id?'bg-emerald-700 text-white':'bg-white text-slate-600 border border-slate-200'" @click="tab=t.id"><component :is="t.icon" class="h-4 w-4"/>{{ t.name }}</button>
      </nav>
      <section v-if="tab==='settings'&&config" class="rounded-2xl border border-slate-200 bg-white p-5 sm:p-6">
        <h2 class="text-lg font-bold">Cấu hình điều hành</h2>
        <fieldset :disabled="!writable||busy" class="mt-4 grid gap-5 md:grid-cols-2">
          <label class="flex items-center gap-3 text-sm font-bold md:col-span-2"><input v-model="config.enabled" type="checkbox" role="switch" class="h-5 w-5 accent-emerald-600"/> Bật Business OS</label>
          <label class="space-y-1.5 text-sm font-semibold">Khách hàng mục tiêu<textarea v-model="config.audience" rows="2" maxlength="500" class="block w-full rounded-xl border border-slate-200 p-3 font-normal" placeholder="Nhóm khách hàng, khu vực, nhu cầu"/></label>
          <label class="space-y-1.5 text-sm font-semibold">Kho tri thức doanh nghiệp<textarea v-model="config.knowledge" rows="4" maxlength="4000" class="block w-full rounded-xl border border-slate-200 p-3 font-normal" placeholder="Chính sách, định vị, đặc điểm thương hiệu; không nhập mật khẩu hoặc thông tin cá nhân"/></label>
          <label class="space-y-1.5 text-sm font-semibold">Giới hạn chiến dịch / 24 giờ<input v-model.number="config.daily_limit" type="number" min="1" max="30" class="block w-full rounded-xl border border-slate-200 p-3 font-normal"/></label>
          <label class="space-y-1.5 text-sm font-semibold">Chi phí ước tính / chiến dịch (VND)<input v-model.number="config.estimate_per_campaign" type="number" min="0" class="block w-full rounded-xl border border-slate-200 p-3 font-normal"/></label>
          <label class="space-y-1.5 text-sm font-semibold">Trần chi phí ước tính / 24 giờ (VND)<input v-model.number="config.daily_budget" type="number" min="0" class="block w-full rounded-xl border border-slate-200 p-3 font-normal"/></label>
          <label class="space-y-1.5 text-sm font-semibold">Trần chi phí ước tính / 30 ngày (VND)<input v-model.number="config.monthly_budget" type="number" min="0" class="block w-full rounded-xl border border-slate-200 p-3 font-normal"/></label>
          <p class="text-xs leading-relaxed text-slate-500 md:col-span-2">Đây là ngân sách ước tính do bạn nhập, không phải hóa đơn nhà cung cấp. Trần bằng 0 nghĩa là không áp dụng trần ước tính. Khi tắt Business OS, hạn mức cũ 3 chiến dịch / 24 giờ được giữ nguyên.</p>
          <div class="rounded-xl bg-slate-50 p-3 text-sm md:col-span-2">Chi phí chiến dịch ước tính trong 24 giờ: <b>{{ money(data.used*config.estimate_per_campaign) }}</b> · 30 ngày: <b>{{ money(data.month_used*config.estimate_per_campaign) }}</b></div>
          <button :disabled="!changed||busy" class="w-fit rounded-xl bg-emerald-700 px-5 py-2.5 text-sm font-bold text-white disabled:opacity-50" @click="save">Lưu cấu hình</button>
        </fieldset>
      </section>
      <section v-if="tab==='plans'" class="grid items-start gap-5 xl:grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)]">
        <div class="space-y-5">
          <div class="rounded-2xl border border-slate-200 bg-white p-5">
            <div class="flex items-center gap-2"><Bot class="h-5 w-5 text-emerald-700"/><h2 class="text-lg font-bold">Giao mục tiêu cho AI</h2></div>
            <button v-if="!data.settings.enabled" class="mt-3 rounded-lg bg-amber-50 px-3 py-2 text-sm font-semibold text-amber-800" @click="tab='settings'">Bật Business OS trong thiết lập</button>
            <fieldset :disabled="!ready||busy||!site" class="mt-4 space-y-4">
              <label class="block text-sm font-semibold">Mục tiêu kinh doanh<textarea v-model="brief" maxlength="1500" rows="4" class="mt-1 block w-full rounded-xl border border-slate-200 p-3 font-normal" placeholder="Ví dụ: Tăng đơn hàng cho nhóm sản phẩm bán chạy tuần này"/></label>
              <div class="grid grid-cols-2 gap-3">
                <label class="text-sm font-semibold">Loại chiến dịch<select v-model="goal" class="mt-1 block w-full rounded-lg border border-slate-200 p-2.5"><option value="sales">Bán hàng</option><option value="awareness">Nhận diện</option><option value="messages">Tin nhắn</option></select></label>
                <label class="text-sm font-semibold">Số sản phẩm AI chọn<input v-model.number="count" type="number" min="1" max="20" class="mt-1 block w-full rounded-lg border border-slate-200 p-2.5"/></label>
              </div>
              <details class="rounded-xl border border-slate-200 p-3"><summary class="cursor-pointer text-sm font-semibold">Chọn sản phẩm cụ thể (không bắt buộc)</summary><div class="mt-3 max-h-48 space-y-2 overflow-y-auto"><label v-for="p in snap?.products||[]" :key="p.id" class="flex items-center gap-2 text-sm"><input v-model="selected" :value="p.id" type="checkbox" :disabled="selected.length>=20&&!selected.includes(p.id)" class="accent-emerald-700"/><span data-i18n="skip">{{ p.name }}</span><span class="ml-auto text-xs text-slate-500">{{ p.sold }} Đã bán</span></label></div></details>
              <label class="flex items-center gap-2 text-sm"><input v-model="ai" type="checkbox" class="accent-emerald-700"/> Nhờ AI lập chiến lược từ dữ liệu kinh doanh</label>
              <label class="flex items-center gap-2 text-sm"><input v-model="creative" type="checkbox" class="accent-emerald-700"/> Tạo ảnh và video có nhiều phân cảnh, phụ đề</label>
              <div v-if="creative" class="space-y-3 rounded-xl bg-slate-50 p-3">
                <label class="block text-sm font-semibold">Tỷ lệ video<select v-model="format" :disabled="generative" class="mt-1 block w-full rounded-lg border border-slate-200 bg-white p-2"><option>9:16</option><option>1:1</option><option>16:9</option></select></label>
                <label class="flex gap-2 text-sm"><input v-model="generative" type="checkbox" :disabled="!data.generative_available" class="accent-emerald-700"/> Sinh ảnh/video Gemini (video dọc, không âm thanh)</label>
                <label class="flex gap-2 text-sm"><input v-model="narration" type="checkbox" :disabled="generative||!data.tts_available" class="accent-emerald-700"/> Giọng đọc AI tiếng Việt (cần cấu hình dịch vụ giọng nói)</label>
                <p v-if="!data.tts_available" class="text-xs text-amber-700">Dịch vụ giọng nói chưa sẵn sàng.</p>
              </div>
              <label class="block text-sm font-semibold">Ngân sách quảng cáo đề xuất (VND)<input v-model.number="adBudget" type="number" min="0" class="mt-1 block w-full rounded-xl border border-slate-200 p-3"/><span class="mt-1 block text-xs font-normal text-slate-500">Chỉ lập đề xuất, không tự mở quảng cáo hoặc trừ tiền.</span></label>
              <div class="rounded-xl bg-emerald-50 p-3 text-sm text-emerald-900">Ước tính theo cấu hình: <b>{{ money(cost) }}</b></div>
              <button data-testid="business-create" :disabled="!ready||busy||brief.trim().length<3||!snap?.products.length" class="w-full rounded-xl bg-emerald-700 px-4 py-3 text-sm font-bold text-white disabled:opacity-50" @click="create">Tạo kế hoạch kinh doanh</button>
            </fieldset>
          </div>
          <div class="rounded-2xl border border-slate-200 bg-white p-5"><h2 class="text-lg font-bold">Kế hoạch đã tạo</h2><p v-if="!plans.length" class="mt-3 text-sm text-slate-500">Chưa có kế hoạch kinh doanh.</p>
            <button v-for="p in plans" :key="p.id" class="mt-3 block w-full rounded-xl border p-3 text-left" :class="p.id===active?'border-emerald-500 bg-emerald-50':'border-slate-200'" @click="loadDetail(p.id)"><div class="flex items-center justify-between gap-2"><b class="line-clamp-2 text-sm" data-i18n="skip">{{ p.brief }}</b><span class="shrink-0 rounded-full bg-white px-2 py-1 text-xs font-bold">{{ label(p.status) }}</span></div><p class="mt-1 text-xs text-slate-500">{{ new Date(p.created_at).toLocaleString() }}</p></button>
          </div>
        </div>
        <div class="rounded-2xl border border-slate-200 bg-white p-5">
          <div class="flex items-center gap-2"><CheckCircle2 class="h-5 w-5 text-emerald-700"/><h2 class="text-lg font-bold">Trung tâm duyệt kế hoạch</h2></div>
          <p v-if="!currentPlan" class="mt-4 text-sm text-slate-500">Chọn một kế hoạch để xem chiến lược, sản phẩm và trạng thái thực hiện.</p>
          <template v-else>
            <p class="mt-4 text-sm font-semibold" data-i18n="skip">{{ currentPlan.brief }}</p><span class="mt-2 inline-block rounded-full bg-slate-100 px-3 py-1 text-xs font-bold">{{ label(currentPlan.status) }}</span>
            <p v-if="currentPlan.ai_status==='fallback'" class="mt-3 rounded-lg bg-amber-50 p-3 text-xs text-amber-800">AI chưa trả kết quả. Kế hoạch dựa trên dữ liệu vẫn có thể kiểm tra.</p>
            <div class="mt-4 whitespace-pre-wrap rounded-xl bg-slate-50 p-4 text-sm leading-relaxed" data-i18n="skip">{{ currentPlan.strategy }}</div>
            <div class="mt-4 flex flex-wrap gap-3 text-xs text-slate-500"><span>Ngân sách quảng cáo đề xuất: {{ money(currentPlan.ad_budget) }}</span><span>Tỷ lệ video: {{ currentPlan.format }}</span></div>
            <div class="mt-4 flex flex-wrap gap-2">
              <button v-if="currentPlan.status==='review'" :disabled="busy||!ready" data-testid="business-approve" class="rounded-lg bg-emerald-700 px-4 py-2.5 text-sm font-bold text-white disabled:opacity-50" @click="action(currentPlan,'approve')">Duyệt và chuẩn bị chiến dịch</button>
              <button v-if="['review','planning','approved'].includes(currentPlan.status)" :disabled="busy||!writable" class="rounded-lg border border-rose-200 px-4 py-2.5 text-sm font-bold text-rose-700" @click="action(currentPlan,'cancel')">Hủy kế hoạch</button>
            </div>
            <p class="mt-3 text-xs text-slate-500">Duyệt kế hoạch không đăng bài. Khi nội dung sẵn sàng, mở chiến dịch để duyệt lịch và nội dung thật.</p>
            <div class="mt-5 divide-y divide-slate-100">
              <article v-for="t in detail?.tasks||[]" :key="t.id" class="py-3">
                <div class="flex flex-wrap items-center justify-between gap-2"><div class="min-w-0"><p class="break-words text-sm font-bold" data-i18n="skip">{{ t.product_name }}</p><p class="text-xs text-slate-500">{{ t.reason }}</p></div><span class="rounded-full bg-slate-100 px-3 py-1 text-xs font-bold">{{ label(t.campaign_status||t.status) }}</span></div>
                <p v-if="t.voice_warning" class="mt-1 text-xs text-amber-700">Không tạo được giọng đọc; video vẫn có phụ đề.</p><p v-if="t.error_code" class="mt-1 text-xs text-rose-700">{{ errors[t.error_code]||t.error_code }}</p>
                <div v-if="t.campaign_id" class="mt-2 flex flex-wrap gap-3 text-sm font-semibold"><router-link :to="{name:'agents',query:{campaign:t.campaign_id}}" class="text-emerald-700">Mở chiến dịch</router-link><a v-if="t.video_url" :href="t.video_url" target="_blank" rel="noopener noreferrer" class="text-emerald-700">Xem video</a></div>
              </article>
            </div>
            <section v-if="readyTasks.length" class="mt-5 space-y-4 border-t border-slate-200 pt-5">
              <h3 class="font-bold">Duyệt đăng tập trung</h3>
              <p class="text-xs text-slate-500">Kiểm tra từng bài và media. Chỉ những chiến dịch được chọn mới được lên lịch; liên kết sản phẩm được chèn tự động.</p>
              <p v-if="!data.publish_available" class="rounded-lg bg-amber-50 p-3 text-sm text-amber-800">Máy chủ chưa cho phép đăng thật.</p>
              <fieldset :disabled="!writable||busy" class="space-y-4">
                <article v-for="t in readyTasks" :key="t.id" class="space-y-3 rounded-xl border border-slate-200 p-3">
                  <label class="flex items-center gap-2 text-sm font-bold"><input v-model="selectedCampaigns" :value="t.campaign_id" type="checkbox" class="accent-emerald-700"/><span data-i18n="skip">{{ t.product_name }}</span></label>
                  <div v-for="(post,i) in t.posts" :key="i" class="rounded-lg bg-slate-50 p-3 text-sm"><p class="whitespace-pre-wrap" data-i18n="skip">{{ post }}</p><p v-if="publishPreview.find(v=>v.id===t.campaign_id)?.times[i]" class="mt-2 text-xs font-semibold text-emerald-700">{{ publishPreview.find(v=>v.id===t.campaign_id)?.times[i] }}</p></div>
                  <label class="block text-sm font-semibold">Media cho các bài<select v-model="mediaChoice[t.campaign_id]" class="mt-1 block w-full rounded-lg border border-slate-200 p-2"><option :value="undefined">Không đính kèm</option><option v-if="t.image_url" value="image">Ảnh</option><option v-if="t.video_url" value="video">Video</option></select></label>
                  <a v-if="t.image_url" :href="t.image_url" target="_blank" rel="noopener noreferrer" class="text-sm font-semibold text-emerald-700">Xem ảnh</a>
                </article>
                <div class="rounded-xl border border-slate-200 p-3"><p class="text-sm font-bold">Fanpage đăng bài (tối đa 5)</p><div class="mt-3 max-h-40 space-y-2 overflow-y-auto"><label v-for="p in pages" :key="p.page_id" class="flex items-center gap-2 text-sm"><input v-model="publishPages" :value="p.page_id" type="checkbox" :disabled="publishPages.length>=5&&!publishPages.includes(p.page_id)" class="accent-emerald-700"/><span data-i18n="skip">{{ p.name }}</span></label></div></div>
                <div class="grid gap-3 sm:grid-cols-2"><label class="text-sm font-semibold">Bài đầu tiên<input v-model="startAt" type="datetime-local" class="mt-1 block w-full min-w-0 rounded-lg border border-slate-200 p-2"/></label><label class="text-sm font-semibold">Khoảng cách (phút)<input v-model.number="gap" type="number" min="60" max="1440" step="60" class="mt-1 block w-full rounded-lg border border-slate-200 p-2"/></label></div>
                <button :disabled="!ready||!data.publish_available||!publishPages.length||!postTotal||!startAt||busy" class="w-full rounded-xl bg-emerald-700 px-4 py-3 text-sm font-bold text-white disabled:opacity-50" @click="publishBatch">Duyệt và lên lịch {{ postTotal }} bài</button>
              </fieldset>
            </section>
          </template>
        </div>
      </section>
      <section v-if="tab==='crm'" class="grid gap-5 xl:grid-cols-2">
        <div class="rounded-2xl border border-slate-200 bg-white p-5"><h2 class="text-lg font-bold">Khách hàng cần chăm sóc</h2><p class="mt-1 text-xs text-slate-500">Gợi ý mới nhất từ Sales Agent trong 30 ngày. Không tự gửi tin.</p>
          <p v-if="!snap?.leads.length" class="mt-4 text-sm text-slate-500">Chưa có bản nháp tư vấn phù hợp.</p>
          <article v-for="l in snap?.leads||[]" :key="l.id" class="mt-3 rounded-xl border border-slate-200 p-3"><div class="flex flex-wrap items-center justify-between gap-2"><b class="text-sm">{{ label(l.intent) }} · {{ label(l.lead_suggestion) }}</b><router-link :to="{path:'/inbox',query:{conversation:l.conversation_id}}" class="text-sm font-semibold text-emerald-700">Mở hội thoại</router-link></div>
            <div v-if="l.intent==='buy'&&l.product_id" class="mt-3 flex flex-wrap items-center gap-2"><label class="text-xs">Số lượng <input v-model.number="qty[l.id]" type="number" min="1" max="100" placeholder="1" class="ml-1 w-20 rounded-lg border border-slate-200 p-2"/></label><button :disabled="!ready||busy||drafts.some(d=>d.sales_draft_id===l.id)" class="rounded-lg bg-emerald-700 px-3 py-2 text-xs font-bold text-white disabled:opacity-50" @click="makeOrder(l)">Tạo đề xuất đơn hàng</button></div>
            <div class="mt-3 flex flex-wrap items-center gap-2"><input v-model="followup[l.id]" type="datetime-local" aria-label="Thời gian nhắc chăm sóc" class="max-w-full rounded-lg border border-slate-200 p-2 text-xs"/><button :disabled="!writable||busy||!followup[l.id]" class="rounded-lg border border-slate-200 px-3 py-2 text-xs font-bold" @click="remind(l)">Lưu lịch nhắc</button></div>
          </article>
        </div>
        <div class="rounded-2xl border border-slate-200 bg-white p-5"><h2 class="text-lg font-bold">Đề xuất đơn hàng</h2><p class="mt-1 text-xs text-slate-500">Kiểm tra giá và tồn kho trước khi xác nhận. Khách vẫn đặt hàng qua website.</p>
          <a v-if="orderLink" :href="orderLink" target="_blank" rel="noopener noreferrer" class="mt-3 block break-all rounded-lg bg-emerald-50 p-3 text-sm font-bold text-emerald-700">Mở liên kết mua hàng</a>
          <p v-if="!drafts.length" class="mt-4 text-sm text-slate-500">Chưa có đề xuất đơn hàng.</p>
          <article v-for="d in drafts" :key="d.id" class="mt-3 rounded-xl border border-slate-200 p-3"><p class="font-bold" data-i18n="skip">{{ d.product_name }} {{ d.variant_name }}</p><p class="mt-1 text-sm">{{ d.quantity }} × {{ money(d.unit_price) }} = <b>{{ money(d.quantity*d.unit_price) }}</b></p><span class="mt-2 inline-block rounded-full bg-slate-100 px-2 py-1 text-xs font-bold">{{ label(d.status) }}</span><div v-if="d.status==='review'" class="mt-3 flex gap-2"><button :disabled="busy||!ready" class="rounded-lg bg-emerald-700 px-3 py-2 text-xs font-bold text-white disabled:opacity-50" @click="orderAction(d,'approve')">Xác nhận đề xuất</button><button :disabled="busy||!writable" class="rounded-lg border border-slate-200 px-3 py-2 text-xs font-bold" @click="orderAction(d,'cancel')">Hủy</button></div></article>
          <router-link v-if="site" :to="'/sites/'+site+'/orders'" class="mt-4 inline-flex items-center gap-2 text-sm font-bold text-emerald-700"><ShoppingCart class="h-4 w-4"/> Quản lý đơn hàng</router-link>
        </div>
      </section>
      <section v-if="tab==='insights'" class="grid gap-5 xl:grid-cols-2">
        <div class="rounded-2xl border border-slate-200 bg-white p-5"><h2 class="text-lg font-bold">Phân tích và đề xuất tối ưu</h2><p class="mt-1 text-xs text-slate-500">Dữ liệu website trong 30 ngày, không phải ROAS toàn kênh.</p><div v-for="line in snap?.insights||[]" :key="line" class="mt-3 rounded-lg bg-slate-50 p-3 text-sm">{{ line }}</div><router-link v-if="site" :to="'/sites/'+site+'/analytics'" class="mt-4 block text-sm font-bold text-emerald-700">Mở thống kê website</router-link></div>
        <div class="rounded-2xl border border-slate-200 bg-white p-5"><h2 class="text-lg font-bold">Nghiên cứu thị trường</h2><p class="mt-1 text-xs text-slate-500">Dữ liệu đối thủ đã đồng bộ trong workspace.</p><div v-for="r in snap?.research||[]" :key="r.name" class="mt-3 flex items-center justify-between gap-3 border-b border-slate-100 pb-3 text-sm"><b data-i18n="skip">{{ r.name }}</b><span class="text-slate-500">{{ r.posts }} Bài viết · {{ r.interactions }} Tương tác</span></div><router-link v-if="auth.can('competitors')" to="/competitors" class="mt-4 block text-sm font-bold text-emerald-700">Mở phân tích đối thủ</router-link></div>
        <div class="rounded-2xl border border-slate-200 bg-white p-5"><h2 class="flex items-center gap-2 text-lg font-bold"><Megaphone class="h-5 w-5 text-emerald-700"/> Đề xuất quảng cáo</h2><p class="mt-2 text-sm text-slate-600">Xem chiến lược và ngân sách trong kế hoạch, sau đó xác nhận riêng trong module Quảng cáo. Business OS không tự chi tiền.</p><router-link to="/ads" class="mt-4 block text-sm font-bold text-emerald-700">Mở quảng cáo</router-link></div>
        <div class="rounded-2xl border border-slate-200 bg-white p-5"><h2 class="text-lg font-bold">Sản phẩm ưu tiên</h2><p class="mt-1 text-xs text-slate-500">Xếp theo số lượng đã bán, sau đó theo tồn kho.</p><div v-for="p in (snap?.products||[]).slice(0,10)" :key="p.id" class="mt-3 flex items-center justify-between gap-3 border-b border-slate-100 pb-3 text-sm"><b data-i18n="skip">{{ p.name }}</b><span class="text-slate-500">{{ p.sold }} Đã bán</span></div></div>
      </section>
    </template>
  </main>
</div>
</template>
