import {attemptKey,prepare} from './history.mjs'
import {thread} from './thread.mjs'

export const channels=['personal','page']
export const messages={
  idle:'Chưa thử gửi',preparing:'Đang kiểm tra hội thoại',sending:'Đang thử gửi một lần',
  busy:'Một lượt gửi khác đang chạy',duplicate:'Đã xử lý trong vòng 24 giờ',
  unavailable:'Không xác minh được tab vừa mở',editor_or_warning:'Không thấy một ô soạn duy nhất hoặc có cảnh báo',
  ambiguous_name:'Không đọc được tên duy nhất',locked_or_draft:'Ô soạn khóa hoặc có bản nháp',
  recipient_changed:'Người nhận thay đổi',age_unverified:'Không xác minh lại được quá 24 giờ',
  focus_failed:'Không chọn được ô soạn',input_failed:'Không nhập được tin',draft_changed:'Bản nháp thay đổi',
  send_control_unavailable:'Không thấy nút Gửi khả dụng',unknown_attempt:'Không rõ đã bấm gửi chưa · kiểm tra tab',
  clicked:'Đã bấm gửi',warning_after_click:'Có cảnh báo hoặc bản nháp sau khi bấm gửi',
  cancelled:'Đã hủy trước khi gửi'
}
export const receipts={
  none:'Chưa có xác nhận',sent:'Facebook hiển thị đã gửi',delivered:'Facebook hiển thị đã giao',
  seen:'Facebook hiển thị đã xem',failed:'Facebook báo gửi thất bại',unavailable:'Không còn đọc được tab'
}

export function summary(items,logs,channel){
  const rows=items.filter(r=>r.channel===channel)
  const scans=logs.filter(r=>r.channel===channel)
  return {
    scope:!scans.length?'no_inbox':scans.every(r=>r.state==='visible_end'&&!r.rejectedObservations)?'visible_only':'partial',
    scans,total:rows.length,over24:rows.filter(r=>r.age==='old').length,
    recent:rows.filter(r=>r.age==='recent').length,unknown:rows.filter(r=>r.age==='unknown').length,
    test:{stage:'idle',clicked:false,receipt:'none',recipientConfirmed:false}
  }
}

// Injected only into the document used for this test. A receipt must be inside
// the same message row as the unique test text. Never infer delivery from
// an empty composer, generic page text, or a status on another message.
export function readReceipt(url,body){
  if(location.href!==url) return 'unavailable'
  const visible=n=>n.getClientRects().length && n.checkVisibility({checkVisibilityCSS:true,checkOpacity:true}) &&
    !n.closest('[hidden],[aria-hidden=true],nav,aside,[contenteditable=true]')
  const rows=[...document.querySelectorAll('[role=log] [role=row],[role=log] [role=article],[role=log] [role=listitem],[role=grid] [role=row]')]
    .filter(n=>visible(n) && !n.querySelector('[role=row],[role=article],[role=listitem]') &&
      [...n.querySelectorAll('span,div,p,bdi')].some(t=>visible(t)&&t.innerText.trim()===body))
  if(rows.length!==1) return 'none'
  const labels=[...rows[0].querySelectorAll('[role=status],[role=alert],[aria-label],[title]')]
    .filter(visible).flatMap(n=>[n.getAttribute('aria-label'),n.title,n.matches('[role=status],[role=alert]')?n.innerText:''])
    .filter(Boolean).map(s=>s.trim().toLowerCase())
  if(labels.some(s=>/^(failed to send|couldn't send|not sent|gửi thất bại|không gửi được|chưa gửi được)$/.test(s))) return 'failed'
  if(labels.some(s=>/^(seen|đã xem)$/.test(s))) return 'seen'
  if(labels.some(s=>/^(delivered|đã giao|đã nhận)$/.test(s))) return 'delivered'
  if(labels.some(s=>/^(sent|đã gửi)$/.test(s))) return 'sent'
  return 'none'
}
export async function observe(r,test,rounds=1){
  if(!test.clicked || ['seen','failed'].includes(test.receipt)) return
  const rank=['unavailable','none','sent','delivered','seen','failed']
  for(let i=0;i<rounds;i++){
    try{
      const [result]=await chrome.scripting.executeScript({target:{tabId:r.id,documentIds:[r.documentId]},
        func:readReceipt,args:[r.url,r.body]})
      const signal=result?.result
      if(!rank.includes(signal)||signal==='unavailable') throw Error()
      if(rank.indexOf(signal)>rank.indexOf(test.receipt)) test.receipt=signal
      if(['delivered','seen','failed'].includes(signal)) return
    }catch{
      if(test.receipt==='none') test.receipt='unavailable'
      return
    }
    if(i+1<rounds) await new Promise(done=>setTimeout(done,1000))
  }
}

export async function sendTest(r,test,cancel){
  if(test.stage!=='idle'||r.age!=='old'||!channels.includes(r.channel)) return
  test.stage='preparing'
  try{
    await navigator.locks.request('pp-inbox-local',{ifAvailable:true},async token=>{
      if(!token){test.stage='busy';return}
      const key=await attemptKey(r.key)
      if(Date.now()-(await chrome.storage.local.get(key))[key]<86400000){test.stage='duplicate';return}
      const ready=await prepare(r,cancel,async row=>{
        const [res]=await chrome.scripting.executeScript({target:{tabId:row.id},func:thread,args:[row.url]})
        if(!res?.documentId||!res.result) throw Error()
        return {...res.result,documentId:res.documentId}
      })
      if(cancel()){test.stage='cancelled';return}
      if(!ready){test.stage=Object.hasOwn(messages,r.prepareCode)?r.prepareCode:'unavailable';return}
      await chrome.storage.local.set({[key]:Date.now()})
      if(cancel()){test.stage='cancelled';await chrome.storage.local.remove(key);return}
      test.stage='sending'
      const [res]=await chrome.scripting.executeScript({
        target:{tabId:r.id,documentIds:[r.documentId]},func:thread,args:[r.url,r.name,r.body,true]
      })
      if(res?.result?.clicked===true){
        test.clicked=true
        test.stage=res.result.reason?'warning_after_click':'clicked'
        await observe(r,test,6)
      }else if(res?.result?.code && Object.hasOwn(messages,res.result.code)){
        test.stage=res.result.code
        await chrome.storage.local.remove(key)
      }else throw Error()
    })
  }catch{
    if(!test.clicked) test.stage=test.stage==='sending'?'unknown_attempt':'unavailable'
  }
}
