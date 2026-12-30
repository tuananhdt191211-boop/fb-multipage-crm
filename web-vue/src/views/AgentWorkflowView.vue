<script setup lang="ts">
import { computed, onMounted, ref, watch, onUnmounted } from 'vue'
import { ArrowLeft, ArrowRight, Bot, CalendarClock, CheckCircle2, Globe, MessageSquare, Package, RefreshCw, ShieldCheck } from 'lucide-vue-next'
import { api } from '../lib/api'
import { useAuthStore } from '../stores/auth.stores'
import type { Site, AdminProductLite } from '../types/store'
import type { FacebookPageItem } from '../types/page'

type Setting = { enabled: boolean; auto_enroll: boolean; creative: boolean; revision: number }
type Count = { status: string; count: number }
type Item = { id:number; site_id:number; product_id:number; product_name:string; priority:number; creative:boolean; generative:boolean; status:string; campaign_id:number; campaign_status:string; campaign_error?:string; error_code?:string; post_count:number; published_count:number; failed_count:number }
type Summary = { settings:Setting; items:Item[]; counts:Count[]; stages:Count[]; has_more:boolean; used:number; limit:number; profile_enabled:boolean; available:boolean; generative_available:boolean }
type SalesSetting = { page_id:string; site_id:number; enabled:boolean; auto_draft:boolean }
type Sales = { available:boolean; auto_available:boolean; send_available:boolean; settings:SalesSetting[]; drafts:{id:number; conversation_id:number; page_id:string; status:string;updated_at:string}[]; counts:Count[] }
const auth=useAuthStore()
const data=ref<Summary|null>(null), setting=ref<Setting|null>(null), sales=ref<Sales|null>(null)
const sites=ref<Site[]>([]), products=ref<AdminProductLite[]>([]), pages=ref<FacebookPageItem[]>([])
const site=ref(0), selected=ref<number[]>([]), allProducts=ref(true), creative=ref(true), generative=ref(false)
const page=ref(''), salesSite=ref(0), salesEnabled=ref(true), salesAuto=ref(false)
const loading=ref(true), saving=ref(false), productsLoading=ref(false), error=ref(''), salesError=ref(''), message=ref('')
const filter=ref(''), offset=ref(0)
const writable=computed(()=>auth.isOwner&&!auth.viewing)
const canQueue=computed(()=>writable.value&&data.value?.available&&data.value.profile_enabled&&data.value.settings.enabled&&site.value>0)
const salesPermission=computed(()=>auth.can('inbox'))
const changes=computed(()=>!!setting.value&&!!data.value&&JSON.stringify(setting.value)!==JSON.stringify(data.value.settings))
const counts=computed(()=>Object.fromEntries((data.value?.stages||[]).map(c=>[c.status,c.count])))
const salesCounts=computed(()=>Object.fromEntries((sales.value?.counts||[]).map(c=>[c.status,c.count])))
const publishedSites=computed(()=>sites.value.filter(s=>s.is_published))
const productLabels:Record<string,string>={waiting:'Chờ hạn mức',admitted:'Đã tiếp nhận',queued:'Chờ xử lý',generating:'Đang tạo nội dung',ready:'Chờ duyệt',scheduled:'Đã lên lịch',failed:'Thất bại',blocked:'Cần xử lý',cancelled:'Đã hủy'}
const salesLabels:Record<string,string>={queued:'Chờ xử lý',generating:'Đang tạo nội dung',ready:'Chờ duyệt',handoff:'Cần nhân viên tiếp quản',failed:'Thất bại',uncertain:'Cần đối soát kết quả gửi'}
const errors:Record<string,string>={workflow_unavailable:'Quy trình Agent chưa sẵn sàng trên backend.',agent_disabled:'Hãy bật AI Agent và lưu cấu hình workspace trước.',site_unavailable:'Website phải được xuất bản và sản phẩm còn bán, còn hàng.',workflow_too_many:'Mỗi lần tiếp nhận tối đa 1.000 sản phẩm. Hãy chọn nhóm nhỏ hơn.',generative_unavailable:'Dịch vụ Gemini chưa sẵn sàng. Kiểm tra cấu hình media AI.',conflict:'Dữ liệu đã thay đổi. Hãy tải lại trước khi thao tác.',agent_forbidden:'Tài khoản không có quyền thay đổi quy trình.',sales_disabled:'Sales Agent chưa được bật trên máy chủ hoặc Fanpage.',sales_webhook_unconfigured:'Máy chủ chưa cấu hình xác thực webhook.'}
const errorText=(e:any)=>errors[e?.response?.data?.code]||'Không thể hoàn tất thao tác. Vui lòng thử lại.'
const dateText=(v:string)=>new Date(v).toLocaleString()
const siteName=(id:number)=>sites.value.find(s=>s.id===id)?.site_title||'#'+id
const pageName=(id:string)=>pages.value.find(p=>p.page_id===id)?.name||id
function itemStatus(row:Item){return productLabels[row.campaign_status||row.status]||row.status}
let stopped=false, productVersion=0, loadVersion=0
let timer:ReturnType<typeof setInterval>|undefined

async function refresh(force=false){
  const ver=++loadVersion
  const keepSetting=changes.value && !force
  try{
    const {data:r}=await api.get<Summary>('/agents/workflow',{params:{status:filter.value,offset:offset.value}})
    if(stopped||ver!==loadVersion)return
    data.value=r
    if(!keepSetting)setting.value={...r.settings}
    if(!r.generative_available)generative.value=false
  }catch(e){if(!stopped&&ver===loadVersion)error.value=errorText(e)}
}
async function loadSales(){
  if(!salesPermission.value)return
  try{sales.value=(await api.get<Sales>('/agents/workflow/sales')).data;salesError.value=''}
  catch(e){salesError.value=errorText(e)}
}
async function busy(fn:()=>Promise<void>){
  if(saving.value||!writable.value)return
  saving.value=true;error.value='';message.value=''
  try{await fn()}catch(e){error.value=errorText(e)}finally{saving.value=false}
}
async function saveSetting(){
  if(!setting.value)return
  if(!setting.value.enabled && !window.confirm('Tạm dừng tiếp nhận từ hàng đợi? Các chiến dịch đã tiếp nhận vẫn do AI Agent quản lý.'))return
  await busy(async()=>{await api.put('/agents/workflow',setting.value);await refresh(true);message.value='Đã lưu cấu hình quy trình.'})
}
watch(site,async(id)=>{
  const version=++productVersion;selected.value=[];products.value=[]
  if(!id){productsLoading.value=false;return}
  productsLoading.value=true
  try{const r=await api.get('/storefront/sites/'+id+'/products',{params:{lite:1}});if(version===productVersion&&!stopped)products.value=(r.data.products||[]).filter((p:AdminProductLite)=>p.is_active&&p.stock!==0)}
  catch(e){if(version===productVersion)error.value=errorText(e)}
  finally{if(version===productVersion)productsLoading.value=false}
})
watch(creative,v=>{if(!v)generative.value=false})
watch(filter,()=>{offset.value=0;void refresh()})
function toggleAll(checked:boolean){selected.value=checked?products.value.map(p=>p.id):[]}
async function enqueue(){
  if(!canQueue.value||(!allProducts.value&&!selected.value.length))return
  if(generative.value&&!window.confirm('Cho phép sinh ảnh/video Gemini có thể tính phí cho từng chiến dịch mới trong nhóm này? Hàng đợi xử lý dần theo hạn mức.'))return
  await busy(async()=>{
    const r=await api.post('/agents/workflow/enqueue',{site_id:site.value,all:allProducts.value,product_ids:allProducts.value?[]:selected.value,creative:creative.value,generative:generative.value,confirm_cost:generative.value})
    message.value=`Đã thêm ${r.data.added} sản phẩm; đã có trong hàng đợi: ${r.data.existing}.`
    await refresh()
  })
}
async function itemAction(row:Item,action:string){
  if(action==='cancel'&&!window.confirm('Hủy sản phẩm này khỏi hàng đợi? Không ảnh hưởng sản phẩm trên website.'))return
  if(action==='retry'&&row.generative&&!window.confirm('Tiếp nhận lại sản phẩm có yêu cầu Gemini và có thể tính phí?'))return
  await busy(async()=>{await api.post('/agents/workflow/items/'+row.id,{action});await refresh()})
}
function changePage(){
  const cfg=sales.value?.settings.find(s=>s.page_id===page.value)
  salesSite.value=cfg?.site_id||0;salesEnabled.value=cfg?.enabled??true;salesAuto.value=!!cfg?.auto_draft&&!!sales.value?.auto_available
}
async function saveSales(){
  if(!page.value||!sales.value?.available||(salesEnabled.value&&!salesSite.value))return
  if(!window.confirm('Lưu cấu hình Sales Agent cho Fanpage này? Các bản nháp cũ có thể hết hiệu lực.'))return
  await busy(async()=>{
    await api.put('/inbox/sales/pages/'+encodeURIComponent(page.value),{site_id:salesSite.value,enabled:salesEnabled.value,auto_draft:salesEnabled.value&&salesAuto.value})
    await loadSales();changePage();message.value='Đã lưu cấu hình Fanpage.'
  })
}
async function pageRows(n:number){offset.value=Math.max(0,offset.value+n);await refresh()}
onMounted(async()=>{
  await refresh(true)
  try{sites.value=(await api.get('/storefront/sites')).data.sites||[]}
  catch(e){error.value=errorText(e)}
  if(salesPermission.value){
    await loadSales()
    try{pages.value=((await api.get('/pages')).data.pages||[]).filter((p:FacebookPageItem)=>p.is_connected)}
    catch(e){salesError.value=errorText(e)}
  }
  loading.value=false
  if(!stopped)timer=setInterval(()=>{if(document.visibilityState==='visible'&&!saving.value){void refresh();void loadSales()}},15000)
})
onUnmounted(()=>{stopped=true;if(timer)clearInterval(timer)})
</script>

<template>
  <main class="min-h-dvh bg-slate-50 p-4 text-slate-900 md:p-8" data-testid="workflow-page">
    <div class="mx-auto max-w-[1400px] space-y-5">
      <header class="flex flex-wrap items-start justify-between gap-3">
        <div><router-link to="/agents" class="inline-flex items-center gap-1 text-sm text-slate-500 hover:text-emerald-700"><ArrowLeft class="h-4 w-4" /> AI Agent</router-link><h1 class="mt-2 text-2xl font-extrabold tracking-tight sm:text-3xl">Quy trình AI Agent</h1><p class="mt-1 text-sm leading-relaxed text-slate-600">Điều phối sản phẩm, nội dung, video, đăng bài và tư vấn khách hàng từ một màn hình.</p></div>
        <div class="flex gap-2"><router-link :to="{name:'guide',query:{topic:'workflow'}}" class="rounded-xl border border-slate-200 bg-white px-4 py-2.5 text-sm font-bold text-emerald-700">Hướng dẫn sử dụng</router-link><button type="button" :disabled="saving" class="inline-flex items-center gap-2 rounded-xl border border-slate-200 bg-white px-4 py-2.5 text-sm font-bold" @click="refresh();loadSales()"><RefreshCw class="h-4 w-4" /> Tải lại</button></div>
      </header>
      <div class="flex items-start gap-3 rounded-xl border border-emerald-200 bg-emerald-50 p-4 text-sm leading-relaxed text-emerald-900">
        <ShieldCheck class="mt-0.5 h-5 w-5 shrink-0" /><p>Agent tự chuẩn bị bản nháp và media. Bạn duyệt nội dung một lần cho từng chiến dịch trước khi lên lịch; mỗi tin nhắn thật vẫn cần kiểm tra và xác nhận riêng. Không tự tạo đơn hoặc tăng ngân sách quảng cáo.</p>
      </div>
      <p v-if="error" role="alert" class="rounded-lg bg-rose-50 p-3 text-sm text-rose-700">{{ error }}</p>
      <p v-if="message" role="status" class="rounded-lg bg-emerald-50 p-3 text-sm text-emerald-800">{{ message }}</p>
      <p v-if="loading" class="text-sm text-slate-500">Đang tải...</p>
      <template v-else-if="data && setting">
        <div class="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
          <div class="rounded-2xl border border-slate-200 bg-white p-4"><Package class="h-5 w-5 text-emerald-600" /><p class="mt-3 text-xs font-semibold text-slate-500">Chờ tiếp nhận sản phẩm</p><p class="mt-1 text-2xl font-extrabold tabular-nums">{{ counts.waiting||0 }}</p></div>
          <div class="rounded-2xl border border-slate-200 bg-white p-4"><Bot class="h-5 w-5 text-emerald-600" /><p class="mt-3 text-xs font-semibold text-slate-500">Đang chuẩn bị / chờ xử lý</p><p class="mt-1 text-2xl font-extrabold tabular-nums">{{ (counts.queued||0)+(counts.generating||0) }}</p></div>
          <div class="rounded-2xl border border-slate-200 bg-white p-4"><CheckCircle2 class="h-5 w-5 text-amber-600" /><p class="mt-3 text-xs font-semibold text-slate-500">Chiến dịch chờ duyệt</p><p class="mt-1 text-2xl font-extrabold tabular-nums">{{ counts.ready||0 }}</p></div>
          <div class="rounded-2xl border border-slate-200 bg-white p-4"><CalendarClock class="h-5 w-5 text-emerald-600" /><p class="mt-3 text-xs font-semibold text-slate-500">Chiến dịch đã lên lịch</p><p class="mt-1 text-2xl font-extrabold tabular-nums">{{ counts.scheduled||0 }}</p></div>
        </div>

        <div class="grid items-start gap-4 xl:grid-cols-2">
          <section class="rounded-2xl border border-slate-200 bg-white p-5">
            <h2 class="font-extrabold">Cài đặt quy trình tự động</h2>
            <p class="mt-1 text-sm text-slate-500">Bật quản lý hàng đợi lâu dài. Giữ nguyên các chế độ AI Agent hiện có.</p>
            <div v-if="!data.available || !data.profile_enabled" class="mt-3 rounded-xl bg-amber-50 p-3 text-sm text-amber-800">Chưa bật AI Agent cho workspace. <router-link to="/agents" class="font-bold underline">Mở cài đặt AI Agent</router-link></div>
            <fieldset :disabled="!writable||saving" class="mt-4 space-y-4">
              <label class="flex items-center justify-between gap-3 text-sm font-bold">Bật quy trình điều phối <input v-model="setting.enabled" type="checkbox" role="switch" class="h-5 w-5 accent-emerald-600" :disabled="!setting.enabled&&(!data.available||!data.profile_enabled)" /></label>
              <label class="flex items-start gap-2 text-sm"><input v-model="setting.auto_enroll" type="checkbox" class="mt-1 accent-emerald-600" /> Tự đưa sản phẩm mới đủ điều kiện vào hàng đợi</label>
              <label class="flex items-start gap-2 text-sm"><input v-model="setting.creative" type="checkbox" class="mt-1 accent-emerald-600" /> Dựng ảnh và video từ ảnh sản phẩm khi tiếp nhận tự động</label>
              <p class="text-xs leading-relaxed text-slate-500">Tự động thêm không gọi Gemini media tính phí. Sản phẩm cũ có thể tiếp nhận hàng loạt ở bên cạnh.</p>
              <button type="button" :disabled="!changes||saving" class="rounded-xl bg-emerald-600 px-4 py-2.5 text-sm font-bold text-white disabled:opacity-50" @click="saveSetting">Lưu cấu hình quy trình</button>
            </fieldset>
          </section>
          <section class="rounded-2xl border border-slate-200 bg-white p-5">
            <h2 class="font-extrabold">Tiếp nhận sản phẩm hàng loạt</h2>
            <div class="mt-2 flex items-center justify-between gap-3 text-xs font-semibold text-slate-600"><span>Hạn mức chiến dịch trong 24 giờ</span><span>{{ data.used }} / {{ data.limit }}</span></div>
            <div class="mt-2 h-2 overflow-hidden rounded-full bg-slate-100"><div class="h-full rounded-full bg-emerald-500" :style="{width:Math.min(100,100*data.used/Math.max(1,data.limit))+'%'}" /></div>
            <p class="mt-2 text-xs leading-relaxed text-slate-500">Vượt hạn mức vẫn lưu hàng đợi. Tiến trình tự tiếp nhận khi còn lượt, có thể chậm tối đa một vòng quét khi máy chủ đang rảnh.</p>
            <fieldset :disabled="!writable||saving" class="mt-4 space-y-3">
              <label class="block text-sm font-semibold">Website đã xuất bản<select v-model.number="site" class="mt-1 w-full rounded-lg border border-slate-300 p-2.5 font-normal"><option :value="0">Chọn website</option><option v-for="s in publishedSites" :key="s.id" :value="s.id" data-i18n="skip">{{ s.site_title }}</option></select></label>
              <label class="flex items-center gap-2 text-sm"><input v-model="allProducts" type="checkbox" class="accent-emerald-600" /> Tất cả sản phẩm đang bán và còn hàng</label>
              <div v-if="!allProducts&&site" class="max-h-48 overflow-y-auto rounded-lg border border-slate-200 p-3">
                <p v-if="productsLoading" class="text-xs text-slate-500">Đang tải...</p>
                <template v-else><label class="mb-2 flex items-center gap-2 text-xs font-bold"><input type="checkbox" :checked="products.length>0&&selected.length===products.length" @change="toggleAll(($event.target as HTMLInputElement).checked)" /> Chọn tất cả</label><label v-for="p in products" :key="p.id" class="flex items-start gap-2 py-1 text-xs"><input v-model="selected" type="checkbox" :value="p.id" /><span data-i18n="skip">{{ p.name }}</span></label></template>
              </div>
              <label class="flex items-center gap-2 text-sm"><input v-model="creative" type="checkbox" class="accent-emerald-600" /> Tạo ảnh quảng cáo và video ngắn từ ảnh sản phẩm.</label>
              <label v-if="creative" class="flex items-start gap-2 text-sm"><input v-model="generative" :disabled="!data.generative_available" type="checkbox" class="mt-1 accent-emerald-600" /> Sinh ảnh và video bằng Gemini AI (có thể tính phí).</label>
              <p v-if="creative&&!data.generative_available" class="text-xs text-slate-500">Quản trị viên cần bật dịch vụ sinh nội dung AI và cấu hình khóa API. <router-link :to="{name:'guide',query:{topic:'agent-media'}}" class="font-bold text-emerald-700 hover:underline">Hướng dẫn tạo video bằng AI Agent</router-link></p>
              <button type="button" :disabled="!canQueue||saving||(!allProducts&&(!selected.length||productsLoading))" class="rounded-xl bg-emerald-600 px-4 py-2.5 text-sm font-bold text-white disabled:opacity-50" data-testid="workflow-enqueue" @click="enqueue">Thêm vào hàng đợi</button>
            </fieldset>
          </section>
        </div>

        <section class="overflow-hidden rounded-2xl border border-slate-200 bg-white">
          <div class="flex flex-wrap items-center justify-between gap-3 p-5"><h2 class="font-extrabold">Hàng đợi và trạng thái chiến dịch</h2><select v-model="filter" aria-label="Lọc hàng đợi" class="rounded-lg border border-slate-300 bg-white p-2 text-xs"><option value="">Tất cả trạng thái</option><option value="waiting">Chờ hạn mức</option><option value="admitted">Đã tiếp nhận</option><option value="blocked">Cần xử lý</option><option value="cancelled">Đã hủy</option></select></div>
          <p v-if="!data.items.length" class="border-t border-slate-100 p-8 text-center text-sm text-slate-500">Chưa có sản phẩm trong hàng đợi. Chọn website và thêm sản phẩm để bắt đầu.</p>
          <div v-else class="overflow-x-auto"><table class="w-full min-w-[650px] text-left text-sm"><thead class="bg-slate-50 text-xs text-slate-500"><tr><th class="px-5 py-3">Sản phẩm</th><th class="px-3 py-3">Trạng thái</th><th class="px-3 py-3">Bài đã đăng</th><th class="px-5 py-3 text-right">Thao tác</th></tr></thead><tbody class="divide-y divide-slate-100"><tr v-for="row in data.items" :key="row.id" data-testid="workflow-row"><td class="max-w-[280px] px-5 py-3"><p class="truncate font-bold" data-i18n="skip">{{ row.product_name }}</p><p class="text-xs text-slate-500" data-i18n="skip">{{ siteName(row.site_id) }}</p><p v-if="row.priority" class="text-xs font-semibold text-amber-700">Ưu tiên cao</p></td><td class="px-3 py-3"><span class="rounded-full px-2.5 py-1 text-xs font-semibold" :class="row.status==='blocked'||row.campaign_status==='failed'?'bg-rose-50 text-rose-700':row.campaign_status==='ready'?'bg-amber-50 text-amber-800':'bg-slate-100 text-slate-700'">{{ itemStatus(row) }}</span><p v-if="row.error_code" class="mt-2 max-w-[220px] text-xs text-rose-700">{{ errors[row.error_code]||row.error_code }}</p></td><td class="px-3 py-3 text-xs"><span>{{ row.published_count }} / {{ row.post_count }}</span><p v-if="row.failed_count" class="text-rose-700">{{ row.failed_count }} bài lỗi</p></td><td class="px-5 py-3"><div class="flex flex-wrap justify-end gap-2 text-xs font-bold"><router-link v-if="row.campaign_id" :to="{name:'agents',query:{campaign:row.campaign_id}}" class="rounded-lg border border-emerald-200 px-3 py-2 text-emerald-700 hover:bg-emerald-50">{{ row.campaign_status==='ready'?'Duyệt chiến dịch':'Mở chiến dịch' }}</router-link><template v-if="writable&&row.status==='waiting'"><button type="button" :disabled="saving" class="rounded-lg border border-slate-200 px-2 py-1.5" @click="itemAction(row,row.priority?'normal':'prioritize')">{{ row.priority?'Bỏ ưu tiên':'Ưu tiên' }}</button><button type="button" :disabled="saving" class="rounded-lg border border-rose-200 px-2 py-1.5 text-rose-700" @click="itemAction(row,'cancel')">Hủy</button></template><button v-if="writable&&['blocked','cancelled'].includes(row.status)" type="button" :disabled="saving" class="rounded-lg border border-slate-200 px-2 py-1.5" @click="itemAction(row,'retry')">Đưa lại vào hàng đợi</button></div></td></tr></tbody></table></div>
          <div v-if="offset>0||data.has_more" class="flex justify-end gap-2 border-t border-slate-100 p-3"><button type="button" :disabled="offset===0" class="rounded-lg border border-slate-200 px-3 py-2 text-xs font-bold disabled:opacity-50" @click="pageRows(-50)">Trước</button><button type="button" :disabled="!data.has_more" class="rounded-lg border border-slate-200 px-3 py-2 text-xs font-bold disabled:opacity-50" @click="pageRows(50)">Sau</button></div>
        </section>

        <section v-if="salesPermission" class="rounded-2xl border border-slate-200 bg-white p-5">
          <div class="flex flex-wrap items-start justify-between gap-3"><div><h2 class="flex items-center gap-2 font-extrabold"><MessageSquare class="h-5 w-5 text-emerald-600" /> AI Sales Agent</h2><p class="mt-1 text-sm text-slate-500">Kết nối Fanpage với kho sản phẩm để chuẩn bị tư vấn tự động; kiểm tra bản nháp trong Inbox.</p></div><router-link to="/inbox" class="rounded-xl border border-slate-200 px-4 py-2 text-xs font-bold text-emerald-700">Mở Hộp thư đa Page <ArrowRight class="ml-1 inline h-3.5 w-3.5" /></router-link></div>
          <p v-if="salesError" role="alert" class="mt-3 rounded-lg bg-rose-50 p-3 text-sm text-rose-700">{{ salesError }}</p>
          <template v-if="sales">
            <div class="mt-4 grid gap-4 lg:grid-cols-2">
              <div class="rounded-xl border border-slate-200 p-4">
                <h3 class="font-bold">Cài đặt Sales Agent cho Fanpage</h3><p v-if="!sales.available" class="mt-2 text-sm text-amber-700">Sales Agent chưa được bật trên máy chủ hoặc Fanpage.</p>
                <fieldset :disabled="!writable||saving||!sales.available" class="mt-3 space-y-3 text-sm">
                  <label class="block font-semibold">Fanpage<select v-model="page" class="mt-1 w-full rounded-lg border border-slate-300 p-2 font-normal" @change="changePage"><option value="">Chọn Fanpage</option><option v-for="p in pages" :key="p.page_id" :value="p.page_id" data-i18n="skip">{{ p.name }}</option></select></label>
                  <label class="block font-semibold">Website<select v-model.number="salesSite" class="mt-1 w-full rounded-lg border border-slate-300 p-2 font-normal"><option :value="0">Chọn website</option><option v-for="s in publishedSites" :key="s.id" :value="s.id" data-i18n="skip">{{ s.site_title }}</option></select></label>
                  <label class="flex gap-2"><input v-model="salesEnabled" type="checkbox" /> Bật Sales Agent cho Fanpage này</label>
                  <label class="flex gap-2"><input v-model="salesAuto" :disabled="!salesEnabled||!sales.auto_available" type="checkbox" /> Tự tạo nháp khi khách nhắn qua webhook đã xác thực</label>
                  <p v-if="!sales.auto_available" class="text-xs text-amber-700">Máy chủ chưa cấu hình xác thực webhook.</p>
                  <button type="button" :disabled="!page||(salesEnabled&&!salesSite)||saving" class="rounded-lg bg-emerald-600 px-4 py-2 font-bold text-white disabled:opacity-50" @click="saveSales">Lưu cài đặt</button>
                </fieldset>
              </div>
              <div class="rounded-xl border border-slate-200 p-4">
                <h3 class="font-bold">Bản nháp tư vấn trong 24 giờ</h3>
                <div class="mt-3 grid grid-cols-2 gap-2 text-sm"><div class="rounded-lg bg-amber-50 p-3"><p class="text-xs text-amber-800">Chờ duyệt</p><p class="text-xl font-extrabold">{{ salesCounts.ready||0 }}</p></div><div class="rounded-lg bg-slate-50 p-3"><p class="text-xs text-slate-600">Cần nhân viên tiếp quản</p><p class="text-xl font-extrabold">{{ salesCounts.handoff||0 }}</p></div></div>
                <p v-if="!sales.drafts.length" class="mt-4 text-sm text-slate-500">Chưa có bản nháp cần xử lý.</p>
                <div v-else class="mt-3 max-h-56 space-y-1 overflow-y-auto"><router-link v-for="d in sales.drafts" :key="d.id" :to="{name:'inbox',query:{conversation:d.conversation_id}}" class="flex items-center justify-between gap-2 rounded-lg p-2 text-xs hover:bg-slate-50"><span><span class="block font-bold">{{ salesLabels[d.status]||d.status }}</span><span data-i18n="skip" class="text-slate-500">{{ pageName(d.page_id) }} · {{ dateText(d.updated_at) }}</span></span><ArrowRight class="h-4 w-4 shrink-0 text-emerald-600" /></router-link></div>
                <p class="mt-3 text-xs text-slate-500">Trạng thái chỉ là tổng quan; Inbox kiểm tra lại tin nhắn mới nhất và quyền gửi trước khi duyệt.</p>
              </div>
            </div>
          </template>
        </section>
        <section class="rounded-2xl border border-slate-200 bg-white p-5"><h2 class="flex items-center gap-2 font-extrabold"><Globe class="h-5 w-5 text-emerald-600" /> Đơn hàng và báo cáo</h2><p class="mt-1 text-sm text-slate-500">Theo dõi đơn thực tế, thanh toán và doanh thu trên từng website. Báo cáo chiến dịch nằm trong chi tiết chiến dịch đã duyệt.</p><div v-if="publishedSites.length" class="mt-4 space-y-2"><div v-for="s in publishedSites" :key="s.id" class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-100 p-3"><span class="text-sm font-bold" data-i18n="skip">{{ s.site_title }}</span><div class="flex gap-2"><router-link :to="{name:'site-orders',params:{id:s.id}}" class="rounded-lg border border-slate-200 px-3 py-1.5 text-xs font-bold">Đơn hàng</router-link><router-link :to="{name:'site-analytics',params:{id:s.id}}" class="rounded-lg border border-slate-200 px-3 py-1.5 text-xs font-bold">Thống kê</router-link></div></div></div><router-link v-else to="/sites" class="mt-3 inline-block text-sm font-bold text-emerald-700">Mở Website bán hàng</router-link></section>
      </template>
      <p v-else class="rounded-xl border border-slate-200 bg-white p-5 text-sm text-slate-600">Không tải được quy trình Agent. Kiểm tra backend rồi tải lại.</p>
    </div>
  </main>
</template>
