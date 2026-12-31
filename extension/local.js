import {collect,prepare} from './history.mjs'
import {origins,address,thread} from './thread.mjs'
const el=id=>document.getElementById(id)
const notice=s=>{el('notice').textContent=s}
let rows=[],busy=false,stop=false
const chosen=()=>rows.filter(r=>r.selected)
const render=r=>el('text').value.trim().replaceAll('{{full_name}}',()=>r.name)
function refresh(){
  const selected=chosen()
  el('count').textContent=selected.length
  el('total').textContent=rows.length
  el('clicked').textContent=rows.filter(r=>r.clicked).length
  el('preview').textContent=selected.map(r=>r.label+' · '+r.name+'\n'+render(r)).join('\n\n')||'Chọn khách để xem trước.'
  el('run').disabled=busy || !selected.length || !el('consent').checked || !el('text').value.trim() ||
    selected.some(r=>render(r).length>2000)
}
function reset(){
  el('consent').checked=false
  refresh()
}
function list(){
  el('rows').replaceChildren()
  const eligible=rows.filter(r=>r.history && !r.reason)
  el('pick').hidden=!eligible.length
  el('pick').disabled=busy
  el('pick').textContent=eligible.every(r=>r.selected)?'Bỏ chọn tất cả':'Chọn tất cả khách phù hợp ('+eligible.length+')'
  for(const r of rows){
    const line=document.createElement('div'),label=document.createElement('label')
    const check=document.createElement('input'),title=document.createElement('b'),sub=document.createElement('span')
    line.className='row'
    check.type='checkbox'
    check.checked=!!r.selected
    check.disabled=busy || !!r.reason
    check.onchange=()=>{r.selected=check.checked;reset()}
    title.textContent=' '+(r.name||'Tab '+r.id)
    sub.textContent=r.label+' · '+(r.reason||(r.history?'Hoạt động cách đây hơn 24 giờ':'Có ô soạn'))
    const open=document.createElement('button')
    open.textContent=r.history?'Xem hội thoại':'Xem tab'
    open.disabled=busy
    open.onclick=()=>r.history?chrome.tabs.create({url:r.url}):chrome.tabs.update(r.id,{active:true}).catch(()=>notice('Tab đã đóng.'))
    label.append(check,title,sub)
    line.append(label,open)
    el('rows').append(line)
  }
  refresh()
}
function lock(state){
  busy=state
  for(const id of ['read','scan','channel','name','text','consent']) el(id).disabled=state
  el('stop').hidden=!state
  list()
}
el('text').oninput=reset
el('consent').onchange=refresh
el('channel').onchange=()=>{rows=[];el('summary').textContent='';reset();list();notice('Bấm Đọc các tab đang mở để cập nhật.')}
el('name').onclick=()=>{
  const t=el('text')
  t.setRangeText('{{full_name}}',t.selectionStart,t.selectionEnd,'end')
  reset()
}
el('pick').onclick=()=>{
  const eligible=rows.filter(r=>r.history && !r.reason)
  const all=eligible.every(r=>r.selected)
  for(const r of eligible) r.selected=!all
  reset()
  list()
}
el('stop').onclick=()=>{stop=true;notice('Sẽ dừng sau lượt hiện tại.')}
const recent=async key=>Date.now()-(await chrome.storage.local.get(key))[key]<86400000
async function inspect(r,send=false){
  const target={tabId:r.id}
  if(send) target.documentIds=[r.documentId]
  const [response]=await chrome.scripting.executeScript({target,func:thread,args:send?[r.url,r.name,r.body,!!r.history]:[r.url]})
  if(!response?.documentId || !response.result) throw Error()
  return {...response.result,documentId:response.documentId}
}
async function attemptKey(key){
  const bytes=await crypto.subtle.digest('SHA-256',new TextEncoder().encode(key))
  return 'inbox-attempt-'+Array.from(new Uint8Array(bytes)).join('-')
}
el('read').onclick=()=>load(false)
el('scan').onclick=()=>load(true)
async function load(history){
  el('summary').textContent=''
  if(busy) return
  rows=[]
  stop=false
  reset()
  lock(true)
  notice('Đang đọc hội thoại…')
  try{
    const channel=el('channel').value
    const hosts=origins.filter(o=>channel==='all'||(o.includes('business.')?'page':'personal')===channel)
    if(!await chrome.permissions.request({origins:hosts})) return notice('Chưa được cấp quyền đọc tab Facebook.')
    const tabs=await chrome.tabs.query({currentWindow:true,url:hosts})
    if(history){
      const {items,partial}=await collect(tabs,()=>stop,n=>notice('Đang quét · '+n+' hội thoại'))
      if(stop) return notice('Đã hủy quét. Chưa gửi tin.')
      if(!items.length) return notice('Không tìm thấy danh sách có liên kết hội thoại. Mở Messenger hoặc Meta Business Suite, bỏ bộ lọc và thử lại.')
      const keys=await Promise.all(items.map(r=>attemptKey(r.key)))
      const attempts=await chrome.storage.local.get(keys)
      for(const [i,r] of items.entries()){
        r.key=keys[i]
        if(r.age==='unknown') r.reason='Chưa rõ thời gian · bỏ qua'
        else if(r.age==='recent') r.reason='Chưa xác định quá 24 giờ · bỏ qua'
        else if(Date.now()-attempts[r.key]<86400000) r.reason='Đã xử lý trong vòng 24 giờ'
      }
      rows=items.sort((a,b)=>Number(!!a.reason)-Number(!!b.reason))
      el('summary').textContent=(partial?'Quét một phần. ':'Đã tới cuối danh sách hiển thị. ')+
        rows.filter(r=>!r.reason).length+' khách phù hợp · '+rows.filter(r=>r.age==='unknown').length+' chưa rõ thời gian. Không bao gồm thư mục ẩn hoặc hội thoại Facebook chưa tải.'
      return notice('Kiểm tra danh sách trước khi duyệt. Tin gần nhất có thể do bạn gửi.')
    }
    const seen=new Set()
    for(const tab of tabs){
      if(stop) break
      const info=address(tab.url)
      if(!info || seen.has(info.key) || tab.discarded || tab.status!=='complete') continue
      seen.add(info.key)
      const r={...info,id:tab.id,url:tab.url}
      r.key=await attemptKey(r.key)
      try{
        if(await recent(r.key)) r.reason='Đã xử lý trong 24 giờ qua. Kiểm tra trước khi gửi lại.'
        else Object.assign(r,await inspect(r))
      }catch{r.reason='Không đọc được tab.'}
      rows.push(r)
    }
    notice(stop?'Đã dừng.':rows.length?'Chọn từng người nhận. Mỗi hội thoại chỉ xuất hiện một lần.':'Chưa thấy tab phù hợp trong cửa sổ này. Mở hội thoại rồi thử lại.')
  }catch{notice('Không đọc được danh sách. Kiểm tra quyền tiện ích.')}
  finally{lock(false)}
}
el('run').onclick=async()=>{
  if(busy || el('run').disabled) return
  const queue=chosen()
  stop=false
  lock(true)
  try{
    await navigator.locks.request('pp-inbox-local',{ifAvailable:true},async token=>{
      if(!token) return notice('Một đợt khác đang chạy.')
      for(const r of queue){
        if(stop) break
        r.body=render(r)
        notice('Đang xử lý '+r.name+'…')
        try{
          if(await recent(r.key)) r.reason='Đã có lần xử lý trong 24 giờ qua.'
          else if(r.history && !await prepare(r,()=>stop,inspect)){
            if(stop) break
            r.reason='Không xác minh được hội thoại vừa mở. Kiểm tra tab.'
          }else {
            // Reserve first. A crash after clicking must not cause a replay.
            if(stop) break
            await chrome.storage.local.set({[r.key]:Date.now()})
            const result=await inspect(r,true)
            r.clicked=result.clicked===true
            r.reason=result.reason||(r.clicked?'Đã bấm gửi · kiểm tra trên Facebook':'Chưa rõ kết quả.')
            if(result.reason) stop=true
            if(r.history && r.clicked && !result.reason){
              const tab=await chrome.tabs.get(r.id).catch(()=>null)
              if(tab && !tab.active && !tab.pinned && tab.url===r.url && !tab.pendingUrl)
                await chrome.tabs.remove(r.id).catch(()=>{})
            }
            if(result.reason && !r.clicked) await chrome.storage.local.remove(r.key)
          }
        }catch{r.reason='Không rõ kết quả. Kiểm tra tab trước khi tiếp tục.'}
        r.selected=false
        list()
        if(stop || !r.clicked){stop=true;break}
        if(chosen().length) await new Promise(resolve=>setTimeout(resolve,1500))
      }
      notice(stop?'Đã dừng. Kiểm tra từng tab và duyệt lại các lượt còn lại.':'Đã xử lý. Kiểm tra tình trạng giao tin trên Facebook.')
    })
  }catch{notice('Không thể bắt đầu lượt gửi.')}
  finally{reset();lock(false)}
}
