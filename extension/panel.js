const el=id=>document.getElementById(id)
const notice=message=>{el('notice').textContent=message}
let data,tabId
let picked=new Set()
const body=el('text')
function list(show){
  el('list').hidden=!show
  el('draft').hidden=show
  el('listTab').setAttribute('aria-pressed',String(show))
  el('draftTab').setAttribute('aria-pressed',String(!show))
}
function visible(){
  return (data?.rows||[]).filter(r=>(!el('allowed').checked||r.allowed)&&
    (r.name+' '+r.lead).toLowerCase().includes(el('q').value.trim().toLowerCase()))
}
function stats(){
  const rows=visible()
  el('total').textContent=rows.length
  el('ok').textContent=rows.filter(r=>r.allowed).length
  el('count').textContent=picked.size
  const first=data?.rows.find(r=>picked.has(r.id))
  el('preview').textContent=first?body.value.replace(/\{\{(full_name|page)\}\}/g,(_,key)=>key==='page'?data.label:first.name||'anh/chị'):'Chọn khách để xem trước.'
  el('apply').disabled=!picked.size||!body.value.trim()
}
function render(){
  const items=visible().map(r=>{
    const row=document.createElement('label')
    row.className='row'
    const checkbox=Object.assign(document.createElement('input'),{type:'checkbox',disabled:!r.allowed,checked:picked.has(r.id)})
    checkbox.onchange=()=>{if(checkbox.checked)picked.add(r.id);else picked.delete(r.id);stats()}
    const info=document.createElement('div')
    info.append(Object.assign(document.createElement('b'),{textContent:r.name}),Object.assign(document.createElement('span'),{textContent:[r.lead,r.reason].filter(Boolean).join(' · ')}))
    row.append(checkbox,info)
    return row
  })
  el('rows').replaceChildren(...items)
  stats()
}
function reset(){
  tabId=null;data=null;picked.clear();body.value='';el('templates').selectedIndex=0
  el('page').textContent='Hộp thư Fanpage'
  el('q').value='';el('allowed').checked=false
  list(true);render();notice('Mở tab Inbox Pro rồi bấm Quét khách.')
}
el('read').onclick=async()=>{
  try{
    const [tab]=await chrome.tabs.query({active:true,currentWindow:true})
    const result=await chrome.tabs.sendMessage(tab.id,{type:'inbox-pro'})
    if(!result?.rows)throw Error()
    if(tabId!==tab.id||data?.page!==result.page)reset()
    data=result;tabId=tab.id;picked=new Set(data.rows.filter(r=>r.allowed&&r.checked).map(r=>r.id))
    el('page').textContent=data.label
    notice((data.mode==='paid'?'Chăm lại · Có phí':'Trả lời trong 24 giờ')+' · Danh sách theo bộ lọc CRM.')
    list(true);render()
  }catch{reset();notice('Chọn Mở CRM và chờ danh sách tải xong. Nếu vừa cài tiện ích, tải lại trang.')}
}
el('reset').onclick=reset
el('q').oninput=el('allowed').onchange=render
el('all').onclick=()=>{picked=new Set(visible().filter(r=>r.allowed).map(r=>r.id));render()}
el('none').onclick=()=>{picked.clear();render()}
el('listTab').onclick=()=>list(true)
el('draftTab').onclick=()=>list(false)
el('templates').onchange=()=>{
  const value=['','Chào {{full_name}}, bạn muốn {{page}} tư vấn thêm về mẫu nào ạ?','Chào {{full_name}}, bạn cần xem giá, kích thước hay màu sắc ạ?','{{full_name}} ơi, bạn còn cần hỗ trợ chọn sản phẩm không ạ?'][el('templates').selectedIndex]
  if(value)body.value=value
  stats()
}
body.oninput=stats
for(const [key,variable] of [['client','full_name'],['brand','page']])el(key).onclick=()=>{
  body.setRangeText('{{'+variable+'}}',body.selectionStart,body.selectionEnd,'end');stats()
}
el('apply').onclick=async()=>{
  try{
    const [tab]=await chrome.tabs.query({active:true,currentWindow:true})
    if(!data||tab.id!==tabId)throw Error()
    const send=replace=>chrome.tabs.sendMessage(tab.id,{type:'inbox-pro',page:data.page,mode:data.mode,apply:true,ids:[...picked],body:body.value,replace})
    let result=await send(false)
    if(result?.conflict){
      if(!confirm('Thay nội dung đang soạn trong CRM?'))return
      result=await send(true)
    }
    if(!result?.prepared)throw Error()
    notice('Đã chuẩn bị cho '+result.prepared+' khách. Chưa gửi. Kiểm tra và duyệt ở CRM.')
  }catch{notice('Danh sách hoặc tab đã thay đổi. Quét lại trước khi tiếp tục.')}
}
chrome.tabs.onRemoved.addListener(id=>{if(id===tabId)reset()})
chrome.tabs.onUpdated.addListener((id,info)=>{if(id===tabId&&info.status==='loading')reset()})
stats()
