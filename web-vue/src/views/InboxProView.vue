<script setup lang="ts">
import {computed, onMounted, ref, watch} from 'vue'
import {Download, RefreshCw, Send, Users, Search, ShieldCheck} from 'lucide-vue-next'
import {api} from '../lib/api'
import {useAuthStore} from '../stores/auth.stores'

type Contact={id:number;name:string;unread:number;last:string|null;lead:string;reason:string}
type Attachment={url:string;name:string;type:string}
const auth=useAuthStore()
const pages=ref<{page_id:string;name:string;is_connected:boolean}[]>([])
const page=ref(''),rows=ref<Contact[]>([]),selected=ref<number[]>([]),ready=ref(false)
const query=ref(''),scope=ref('all'),mode=ref('reply'),unread=ref(false),lead=ref('')
const text=ref(''),name=ref(''),title=ref(''),budget=ref(0),files=ref<Attachment[]>([])
const busy=ref(false),error=ref(''),notice=ref(''),preview=ref(0)
const labels:Record<string,string>={reply:'Trong 24 giờ',paid:'Đã đăng ký · Có phí',closed:'Chốt đơn',unknown:'Thiếu giờ khách nhắn',expired:'Chưa đủ điều kiện',recent:'Đang chờ hoặc đã gửi gần đây'}
const leads:Record<string,string>={new:'Khách mới',hesitant:'Phân vân',closed:'Chốt đơn',follow_up:'Chăm lại'}
const pageName=computed(()=>pages.value.find(p=>p.page_id===page.value)?.name||'')
const paid=computed(()=>mode.value==='paid')
const chosen=computed(()=>new Set(selected.value))
const targets=computed(()=>rows.value.filter(r=>chosen.value.has(r.id)))
const visible=computed(()=>rows.value.filter(r=>(scope.value==='all'||r.reason===scope.value)&&(!lead.value||lead.value===r.lead)&&(!unread.value||r.unread>0)&&r.name.toLowerCase().includes(query.value.toLowerCase().trim())))
const eligible=(r:Contact)=>r.reason===mode.value && (!paid.value||ready.value)
const sample=computed(()=>targets.value[preview.value]||targets.value[0])
const render=(r:Contact)=>text.value.trim().replace(/\{\{(full_name|page)\}\}/g,(_,key)=>key==='page'?pageName.value:r.name.trim()||'anh/chị')
const tooLong=computed(()=>targets.value.some(r=>Array.from(render(r)).length>(paid.value?80:2000)))
const canSend=computed(()=>!busy.value&&name.value.trim()&&text.value.trim()&&targets.value.length&&!tooLong.value&&targets.value.every(eligible)&&(!paid.value||(title.value.trim()&&budget.value>0&&Number.isSafeInteger(budget.value))))
function clear(){selected.value=[];preview.value=0}
watch(mode,()=>{clear();scope.value=mode.value;files.value=[];error.value=''})
async function scan(){
  clear();rows.value=[];ready.value=false;error.value=''
  if(!page.value)return
  busy.value=true
  try{
    const {data}=await api.get('/broadcasts/pro',{params:{page_id:page.value}})
    rows.value=data.contacts||[];ready.value=data.marketing_ready
  }catch{error.value='Không đọc được danh sách. Kiểm tra quyền và kết nối Fanpage.'}
  finally{busy.value=false}
}
onMounted(async()=>{
  if(!auth.can('inbox')||auth.viewing){error.value='Cần quyền chủ tài khoản và quyền hộp thư.';return}
  try{
    const {data}=await api.get('/pages')
    pages.value=(Array.isArray(data)?data:(data.pages||data.data||[])).filter((p:{is_connected:boolean})=>p.is_connected!==false)
    page.value=pages.value[0]?.page_id||''
    if(!page.value)error.value='Hãy kết nối Fanpage trước.'
    await scan()
  }catch{error.value='Không tải được danh sách Fanpage.'}
})
function pick(){selected.value=visible.value.filter(eligible).map(r=>r.id);preview.value=0}
function csv(){
  const escape=(v:string)=>'"'+(/^[\s]*[=+@-]/.test(v)?"'":'')+v.replaceAll('"','""')+'"'
  const lines=[['ID','Fanpage','Khách hàng','Trạng thái','Lần cuối khách nhắn'],...visible.value.map(r=>[String(r.id),pageName.value,r.name,labels[r.reason]||'',r.last||''])]
  const url=URL.createObjectURL(new Blob(['\uFEFF'+lines.map(line=>line.map(escape).join(',')).join('\r\n')],{type:'text/csv;charset=utf-8'}))
  const a=document.createElement('a');a.href=url;a.download='Inbox-Pro.csv';a.click();setTimeout(()=>URL.revokeObjectURL(url),3000)
}
async function upload(event:Event){
  const input=event.target as HTMLInputElement
  const picked=Array.from(input.files||[]);input.value=''
  if(!picked.length)return
  const data=new FormData();picked.forEach(f=>data.append('files',f))
  busy.value=true;error.value=''
  try{
    const result=await api.post('/broadcasts/upload-media',data,{headers:{'Content-Type':'multipart/form-data'},timeout:300000})
    files.value.push(...result.data.files||[])
    if(result.data.rejected?.length) error.value=result.data.rejected.join(', ')
  }catch{error.value='Không tải được tệp.'}
  finally{busy.value=false}
}
async function submit(){
  if(!canSend.value)return
  const details=[pageName.value,labels[mode.value],targets.value.length+' khách',paid.value?'Ngân sách/ngày '+budget.value:'',...files.value.map(f=>f.name),render(targets.value[0]!)].filter(Boolean)
  if(!window.confirm('Xác nhận đưa vào hàng đợi gửi?\n'+details.join('\n')))return
  busy.value=true;error.value='';notice.value=''
  try{
    const {data}=await api.post('/broadcasts/pro',{page_id:page.value,ids:selected.value,mode:mode.value,name:name.value,text:text.value,title:title.value,budget:budget.value,files:files.value})
    notice.value='Đã xếp hàng · #'+data.id+' · '+data.count+' khách'
    files.value=[];name.value=''
    await scan()
  }catch(e:any){
    error.value=e.response?.status===409?'Danh sách đã thay đổi. Quét lại trước khi gửi.':'Kiểm tra tiến độ chiến dịch trước khi thử lại.'
    clear()
  }finally{busy.value=false}
}
</script>

<template>
<main class="pro" :data-pp-page="page" :data-pp-name="pageName">
  <header><div><RouterLink to="/">← PagePilot</RouterLink><h1>Inbox Pro</h1></div>
    <RouterLink to="/broadcasts">Tiến độ chiến dịch ↗</RouterLink></header>
  <fieldset :disabled="busy">
    <div class="tools">
      <select v-model="page" aria-label="Fanpage" @change="files=[];notice='';text='';name='';scan()"><option v-for="p in pages" :key="p.page_id" :value="p.page_id">{{p.name}}</option></select>
      <button data-pp-scan :disabled="!page" @click="scan"><RefreshCw :class="{'animate-spin':busy}"/>Quét lại CRM</button>
      <button :disabled="!visible.length" @click="csv"><Download/>CSV</button>
    </div>
    <p role="alert" v-if="error">{{error}}</p>
    <p class="success" v-if="notice" role="status">{{notice}} · <RouterLink to="/broadcasts">Xem tiến độ</RouterLink></p>
    <div class="metrics">
      <button v-for="key in ['all','reply','paid','recent']" :key="key" :class="{active:scope===key}" @click="scope=key">
        <span>{{key==='all'?'Khách trong CRM':labels[key]}}</span>
        <strong>{{rows.filter(r=>key==='all'||r.reason===key).length}}</strong>
      </button>
    </div>
    <div class="columns">
      <section>
        <h2><Users/>Danh sách khách</h2>
        <small>Tối đa 2.000 khách có mã người nhận. Đồng bộ dữ liệu mới từ <RouterLink to="/inbox">Hộp thư đa Page</RouterLink>.</small>
        <div class="tools"><label class="search"><Search/><input v-model="query" placeholder="Tìm theo tên"></label>
        <select v-model="lead" aria-label="Trạng thái CRM"><option value="">Mọi giai đoạn</option><option v-for="(label,key) in leads" :key="key" :value="key">{{label}}</option></select></div>
        <div class="tools"><select v-model="scope" aria-label="Điều kiện gửi"><option value="all">Tất cả</option><option v-for="(label,key) in labels" :key="key" :value="key">{{label}}</option></select>
        <label><input type="checkbox" v-model="unread"> Chưa đọc</label></div>
        <div class="tools"><button @click="pick">Chọn khách phù hợp bộ lọc</button><button data-pp-clear @click="clear">Bỏ chọn</button><small>{{ visible.length }} / {{ rows.length }}</small></div>
        <div class="list">
          <label class="contact" v-for="r in visible" :key="r.id" :data-pp-id="r.id" :data-pp-customer="r.name" :data-pp-reason="labels[r.reason]" :data-pp-lead="leads[r.lead]">
            <input v-model="selected" :value="r.id" type="checkbox" :disabled="!eligible(r)">
            <span><b data-i18n="skip">{{r.name}}</b><small>{{leads[r.lead]}} · {{r.last?new Date(r.last).toLocaleString('vi-VN'):'—'}}</small></span>
            <em :class="{ok:eligible(r)}">{{labels[r.reason]}}</em>
          </label>
          <p v-if="!visible.length&&!busy">Không có khách phù hợp.</p>
        </div>
      </section>
      <section>
        <h2><Send/>Tạo chiến dịch</h2>
        <label>Hình thức gửi<select data-pp-mode v-model="mode"><option value="reply">Trả lời trong 24 giờ</option><option value="paid">Chăm lại sau 24 giờ · Có phí</option></select></label>
        <small v-if="!paid">Chỉ trả lời yêu cầu của khách. Dừng nhận lượt mới trước khi hết hạn 15 phút.</small>
        <p v-if="paid&&!ready" role="alert">Chưa cấu hình Marketing Messages. Chưa thể gửi trả phí.</p>
        <small v-else-if="paid">Chỉ gửi cho khách đã đăng ký, đến hạn và thuộc nhóm Phân vân hoặc Chăm lại.</small>
        <label>Tên chiến dịch<input v-model="name" maxlength="100"></label>
        <template v-if="paid"><label>Tiêu đề thẻ<input v-model="title" maxlength="80"></label><label>Ngân sách/ngày<input type="number" min="1" v-model.number="budget"></label></template>
        <label>Nội dung<textarea data-pp-message rows="5" v-model="text" maxlength="2000" placeholder="Soạn lời nhắn cho khách"></textarea></label>
        <div class="tools"><button @click="text+='{{full_name}}'">+ Tên khách</button><button @click="text+='{{page}}'">+ Fanpage</button></div>
        <label v-if="!paid">Ảnh hoặc video<input type="file" multiple accept="image/*,video/*" @change="upload"></label>
        <button v-for="(f,i) in files" :key="i" @click="files.splice(i,1)">{{f.name}} ×</button>
        <div class="preview" v-if="sample">
          <label>Xem trước · {{ targets.length }} khách đã chọn<select v-model="preview"><option v-for="(r,i) in targets" :key="r.id" :value="i">{{r.name}}</option></select></label>
          <b v-if="paid">{{title}}</b><div data-i18n="skip">{{render(sample)}}</div>
          <small v-if="tooLong">Nội dung vượt giới hạn sau khi thay tên.</small>
        </div>
        <small v-else>Chọn khách có nhãn xanh để xem trước.</small>
        <button class="primary" :disabled="!canSend" @click="submit"><ShieldCheck/>Duyệt và xếp hàng · {{targets.length}}</button>
        <small>Giờ gửi 08:30 – 21:00 (Việt Nam). Kiểm tra lại điều kiện trước khi gửi.</small>
      </section>
    </div>
  </fieldset>
</main>
</template>
<style scoped>
.pro{max-width:1300px;margin:auto;padding:clamp(12px,3vw,36px);color:var(--color-slate-900);font-size:14px}
h1{font-size:24px;font-weight:600}h2{font-size:16px;font-weight:600;display:flex;align-items:center;gap:9px;margin-bottom:10px}
a{color:var(--color-emerald-600);font-weight:600}fieldset,.columns>*{min-width:0}
header,.tools,.search,button,.contact{display:flex;align-items:center;gap:9px;flex-wrap:wrap}header{justify-content:space-between}
.tools{margin:12px 0}svg{width:17px;height:17px;flex-shrink:0}
section,button,select,input:not([type=checkbox]),textarea,.search{border:1px solid var(--color-slate-200);border-radius:8px;background:white;padding:10px;min-width:0;max-width:100%}
button{font-weight:600;cursor:pointer;font-size:13px;justify-content:center}button:disabled{opacity:.48;cursor:default}
button:hover:not(:disabled),.active,.success,.preview{background:var(--color-emerald-50);border-color:var(--color-emerald-300);color:var(--color-emerald-800)}
.metrics,.columns{display:grid;gap:14px;margin:16px 0}.metrics{grid-template-columns:repeat(4,1fr)}.columns{grid-template-columns:1.45fr 1fr;align-items:start}
.metrics button{display:grid;justify-content:start;text-align:left;padding:16px;font-weight:500}.metrics strong{font-size:26px;line-height:1}
section{border-radius:12px;padding:20px}.search{flex:1;min-width:140px;flex-wrap:nowrap}.search input{padding:0;border:0;flex:1}
.list{max-height:560px;overflow:auto}.contact{display:grid;grid-template-columns:auto 1fr auto;border-top:1px solid var(--color-slate-100);padding:13px 0;cursor:pointer}
.contact span{overflow-wrap:anywhere}small{display:block;color:var(--color-slate-500);font-size:12px}em{max-width:128px;background:var(--color-slate-100);color:var(--color-slate-600);border-radius:9px;font-style:normal;font-weight:600;font-size:12px;line-height:1.4;padding:6px}.ok{background:var(--color-emerald-100);color:var(--color-emerald-800)}
input[type=checkbox]{accent-color:var(--color-emerald-600);width:16px;height:16px;vertical-align:middle}
section:last-child label{display:block;margin:12px 0 4px;font-weight:600}
section:last-child input,section:last-child select,textarea{display:block;width:100%;margin:5px 0;font-weight:400}
p,.preview{padding:12px;border-radius:12px;margin:10px 0}.preview div{white-space:pre-wrap;overflow-wrap:anywhere}
[role=alert]{color:#92400e;background:#fffbeb}.primary{background:var(--color-emerald-600);color:white;width:100%;margin:16px 0 6px;padding:13px}
@media(max-width:850px){.columns{grid-template-columns:1fr}.metrics{grid-template-columns:1fr 1fr}.list{max-height:360px}}
</style>
