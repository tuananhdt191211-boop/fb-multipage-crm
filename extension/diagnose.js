import {collect} from './history.mjs'
import {origins} from './thread.mjs'
import {channels,messages,receipts,summary,sendTest,observe} from './diagnostic.mjs'

const el=id=>document.getElementById(id)
const tell=text=>{el('notice').textContent=text}
let report,busy=false,stop=false
const controls=[]
const scope={
  visible_only:'Đã tới cuối danh sách hiển thị. Có thể thiếu thư mục ẩn hoặc mục chưa tải.',
  partial:'Quét một phần. Kiểm tra tab, bộ lọc và giao diện danh sách.',
  no_inbox:'Không tìm thấy tab hộp thư phù hợp. Mở lại đúng kênh và quét lại.'
}
function update(){
  el('scan').disabled=busy
  el('save').disabled=busy||!report
  el('stop').hidden=!busy
  for(const refresh of controls) refresh()
  el('json').textContent=JSON.stringify(report,null,2)||''
}
function card(channel,items){
  const data=report[channel],test=data.test
  const root=el('card').content.firstElementChild.cloneNode(true)
  const get=s=>root.querySelector(s)
  const label=channel==='page'?'Fanpage':'Facebook cá nhân'
  root.id=channel
  get('h2').textContent=label
  for(const [key,title] of Object.entries({total:'Hội thoại',recent:'Chưa quá 24 giờ',unknown:'Chưa rõ thời gian',over24:'Quá 24 giờ'})){
    const cell=document.createElement('div'),value=document.createElement('strong')
    value.textContent=data[key]
    cell.append(value,title)
    get('.stats').append(cell)
  }
  get('.scope').textContent=scope[data.scope]
  const expected=get('.expected')
  expected.oninput=()=>{
    const count=expected.valueAsNumber
    const valid=expected.validity.valid && Number.isSafeInteger(count)
    data.reference=valid?count:null
    data.difference=valid?count-data.total:null
    get('.gap').textContent=!valid?'Chưa có tổng đối chiếu hợp lệ.':
      data.difference>0?'Quét ít hơn '+data.difference+' hội thoại.':
      data.difference<0?'Quét nhiều hơn '+(-data.difference)+' hội thoại. Kiểm tra lại phạm vi.':
      'Khớp số lượng. Vẫn cần đối chiếu danh sách để xác nhận đủ.'
    update()
  }
  const select=get('select'),consent=get('.consent'),send=get('.send'),read=get('.refresh')
  const options=items.filter(r=>r.channel===channel && r.age==='old')
  const body='Tin kiểm tra PagePilot · '+label+' · '+crypto.randomUUID().slice(0,8)
  get('.preview').textContent=body
  select.add(new Option(options.length?'Chọn tài khoản nhận thử':'Không có hội thoại đủ thời gian',''))
  options.forEach((r,i)=>select.add(new Option(r.label+' · '+r.name+' · …'+r.key.slice(-5),String(i))))
  const chosen=()=>options[select.value]
  select.onchange=()=>{consent.checked=false;update()}
  consent.onchange=update
  const confirmed=get('.confirmation input')
  confirmed.onchange=()=>{test.recipientConfirmed=confirmed.checked;update()}
  controls.push(()=>{
    const locked=busy||test.stage!=='idle'||!options.length
    select.disabled=locked
    consent.disabled=locked||!chosen()
    send.disabled=consent.disabled||!consent.checked
    read.hidden=!test.clicked
    read.disabled=busy
    get('.confirmation').hidden=!test.clicked
    get('.result').textContent=messages[test.stage]+(test.clicked?' · '+receipts[test.receipt]:'')
  })
  send.onclick=async()=>{
    if(send.disabled||busy||!chosen()) return
    const r=chosen()
    if(!window.confirm('Gửi đúng một tin thật?\n'+select.selectedOptions[0].text+'\n'+body)) return
    busy=true
    stop=false
    test.startedAt=new Date().toISOString()
    r.body=body
    tell('Đang kiểm tra '+label+' và chờ trạng thái. Giữ nguyên tab vừa mở.')
    update()
    try{await sendTest(r,test,()=>stop)}
    finally{
      busy=false
      test.checkedAt=new Date().toISOString()
      tell('Đã kết thúc lượt thử. Kiểm tra tab hội thoại, kể cả bản nháp nếu có. Tiện ích không tự gửi lại.')
      update()
    }
  }
  read.onclick=async()=>{
    if(busy||!test.clicked) return
    busy=true
    update()
    try{await observe(chosen(),test)}
    finally{test.checkedAt=new Date().toISOString();busy=false;update()}
  }
  el('channels').append(root)
}
el('stop').onclick=()=>{stop=true;tell('Đang dừng. Thao tác đã bấm gửi không thể thu hồi.')}
el('scan').onclick=async()=>{
  if(busy||report&&!window.confirm('Quét lại sẽ thay thế báo cáo hiện tại. Tiếp tục?')) return
  busy=true
  stop=false
  controls.length=0
  el('channels').replaceChildren()
  report={schema:1,version:chrome.runtime.getManifest().version,startedAt:new Date().toISOString(),scan:'running'}
  update()
  const logs=[]
  let items=[]
  try{
    tell('Đang kiểm tra quyền truy cập…')
    if(!await chrome.permissions.request({origins})){
      report.scan='permission_denied'
      return tell('Chưa có quyền đọc hộp thư. Bạn vẫn có thể tải báo cáo lỗi.')
    }
    const tabs=await chrome.tabs.query({currentWindow:true,url:origins})
    const result=await collect(tabs,()=>stop,n=>tell('Đã tìm thấy '+n+' hội thoại. Đang cuộn…'),entry=>logs.push(entry))
    items=result.items
    report.scan=stop?'cancelled':!items.length?'empty':result.partial?'partial':'finished'
    tell(stop?'Đã dừng. Không gửi tin.':'Đã quét. Chỉ gửi thử nếu bạn chọn người nhận và xác nhận riêng từng kênh.')
  }catch{report.scan='scan_error';tell('Lỗi khi quét. Kiểm tra quyền Chrome và tải báo cáo.')}
  finally{
    report.scanEndedAt=new Date().toISOString()
    for(const channel of channels){
      report[channel]=summary(items,logs,channel)
      card(channel,stop?[]:items)
    }
    busy=false
    update()
  }
}
el('save').onclick=()=>{
  if(busy||!report) return
  const a=document.createElement('a')
  a.href=URL.createObjectURL(new Blob([JSON.stringify(report,null,2)],{type:'application/json'}))
  a.download='Inbox-Pro-'+report.startedAt.replace(/[:.]/g,'-')+'.json'
  a.click()
  setTimeout(()=>URL.revokeObjectURL(a.href),30000)
}
