import {destination} from './links.mjs'

export const origins=['https://www.facebook.com/*','https://www.messenger.com/*','https://business.facebook.com/*']

export function address(raw){
  try {
    const u=new URL(raw)
    if (!origins.includes(u.origin+'/*') || u.hash) return
    if (destination('page',raw)) {
      const params=u.searchParams
      if (['asset_id','selected_item_id'].some(k=>params.getAll(k).length!==1) ||
          (params.has('mailbox_id') && params.get('mailbox_id')!==params.get('asset_id')) ||
          (params.has('platform') && params.get('platform')!=='MESSENGER')) return
      return {channel:'page',key:destination('page',raw),label:'Fanpage '+params.get('asset_id')}
    }
    if (destination('personal',raw) && /\/t\/\d+\/?$/.test(u.pathname))
      return {channel:'personal',key:'personal/'+u.pathname.split('/').filter(Boolean).pop(),label:'Cá nhân'}
  } catch { return }
}

// Runs entirely in Chrome's isolated world. Pin the exact document, URL,
// visible conversation title and editor throughout the operation.
export async function thread(url,expected='',message='',history=false){
  const fail=(code,reason)=>({code,reason})
  const visible=node=>node.getClientRects().length && node.checkVisibility({checkOpacity:true,checkVisibilityCSS:true}) &&
    !node.closest('[hidden],[inert],[aria-hidden=true]')
  const find=(root,sel)=>Array.from(root.querySelectorAll(sel)).filter(visible)
  const clean=s=>s.replace(/[\u200b\u200e\u200f]/g,'').trim()
  const enabled=n=>!n.closest('[disabled],[aria-disabled=true],[readonly]')
  const blocked=()=>location.href!==url || find(document,'[role=dialog],dialog[open]').length ||
    find(document,'[role=alert],[role=status],[role=banner], [aria-live=assertive]').some(n=>
      /cannot send|can't (reply|send)|messaging unavailable|not available|outside the messaging window|không thể (gửi|trả lời)|hết thời hạn|bị hạn chế|temporarily blocked|24.hours?|24 giờ/i.test(n.innerText))
  const editors=()=>find(document,'[contenteditable=true][role=textbox],textarea[aria-label],[contenteditable=true][data-lexical-editor=true]')
    .filter(n=>!n.closest('[role=search]') && !/search|tìm kiếm|comment|bình luận/i.test(n.getAttribute('aria-label')||''))
  if(blocked() || editors().length!==1) return fail('editor_or_warning', 'Không có ô soạn duy nhất hoặc Facebook đang cảnh báo.')
  const box=editors()[0]
  const root=box.closest('main,[role=main]')||document.body
  const titles=()=>{
    const list=find(root,'header h1,header h2,header [role=heading],[role=banner] [role=heading],h2 a[href*="facebook.com/"],[role=heading] a[href*="facebook.com/"]')
    const nodes=list.length?list:find(root,'h2,[role=heading][aria-level="2"]')
    return [...new Set(nodes.filter(n=>!n.closest('[role=navigation],[role=log],[role=grid],[role=list],[role=complementary]'))
      .map(n=>clean(n.innerText)).filter(t=>t && !/^(chats|messenger|inbox|hộp thư|đoạn chat|tin nhắn|facebook)$/i.test(t)))]
  }
  const names=titles()
  if(names.length!==1 || names[0].length>100 || /[\r\n\u202a-\u202e]/.test(names[0])) return fail('ambiguous_name', 'Chưa xác định được duy nhất một tên khách.')
  const name=names[0]
  const value=()=>clean(box.value??box.innerText)
  const hasAttachment=()=>find(root,'[aria-label]').some(n=>
    /^(remove (photo|attachment|video|file|image)|gỡ (tệp|ảnh|video)|xóa (ảnh|video|tệp))/i.test(n.getAttribute('aria-label')))
  const valid=()=>!hasAttachment() && !blocked() && box.isConnected && enabled(box) && editors().length===1 &&
    editors()[0]===box && titles().length===1 && titles()[0]===name
  if(!valid() || value()) return fail('locked_or_draft', 'Ô soạn bị khóa hoặc có bản nháp.')
  if(!message) return {name}
  if(expected!==name) return fail('recipient_changed', 'Người nhận đã đổi.')
  // A list can become stale while a batch is waiting. Require a dated
  // last message in the conversation or the exact active sidebar link.
  function stillOld(){
    if(!history) return true
    const times=[]
    const markers='time,abbr,[data-utime]'
    const add=node=>{
      if(node.matches(markers) && visible(node)) times.push(node)
      times.push(...find(node,markers))
    }
    const logs=find(root,'[role=log],[role=grid]').filter(n=>!n.closest('nav,aside,[role=navigation]'))
    for(const log of logs){
      const last=find(log,'[role=row],[role=listitem],[role=article]').at(-1)||log.lastElementChild
      if(last) add(last)
    }
    for(const a of find(document,'a[href]')){
      if(a.closest('[role=log],article,[role=article]')) continue
      const u=new URL(a.href,location.href)
      if(u.origin!==location.origin || u.pathname.replace(/\/$/,'')!==location.pathname.replace(/\/$/,'')) continue
      if(location.hostname==='business.facebook.com' &&
        !['asset_id','selected_item_id'].every(k=>u.searchParams.get(k)===new URL(url).searchParams.get(k))) continue
      add(a.closest('[role=row],[role=listitem],li')||a)
    }
    return times.length>0 && times.every(n=>{
      const value=n.getAttribute('datetime')||n.getAttribute('data-utime')||n.getAttribute('aria-label')||n.innerText.trim()
      const age=value.match(/^(\d{1,3})\s*(giờ|hours?|h|days?|ngày|d|weeks?|tuần|w)( ago| trước)?$/i)
      if(age) return Number(age[1])*(/^(w|tuần)/i.test(age[2])?168:/^(d|ngày)/i.test(age[2])?24:1)>24
      const ms=/^\d{10}(\d{3})?$/.test(value)?Number(value)*(value.length===10?1000:1):
        /^\d{4}-\d\d-\d\dT.*(Z|[+-]\d\d:\d\d)$/i.test(value)?Date.parse(value):NaN
      return ms>946684800000 && Date.now()-ms>86400000
    })
  }
  if(!stillOld()) return fail('age_unverified', 'Không xác nhận được mốc quá 24 giờ khi mở hội thoại.')
  box.focus()
  if(!valid() || value() || document.activeElement!==box) return fail('focus_failed', 'Không thể chọn ô soạn.')
  if(!document.execCommand('insertText',false,message)) return fail('input_failed', 'Không thể nhập tin. Kiểm tra bản nháp.')
  await new Promise(r=>setTimeout(r,450))
  if(!valid() || value()!==clean(message)) return fail('draft_changed', 'Nội dung hoặc hội thoại thay đổi. Kiểm tra bản nháp.')
  // Limit controls to the nearest composer, never click a global send button.
  for(let p=box.parentElement;p && p!==root && root.contains(p);p=p.parentElement){
    if(p.querySelector('[role=log],[role=grid],header,h2,[role=heading]')) break
    const buttons=find(p,'button,[role=button]').filter(n=>
      /^(send|send message|gửi|gửi tin nhắn)( \(enter\))?$/i.test(clean(n.getAttribute('aria-label')||n.innerText)))
    if(!buttons.length) continue
    if(buttons.length!==1 || !enabled(buttons[0]) || !valid() || !stillOld()) break
    buttons[0].click()
    await new Promise(r=>setTimeout(r,800))
    if(blocked() || (box.isConnected && value())) return {clicked:true,reason:'Đã bấm gửi nhưng chưa rõ kết quả. Kiểm tra Facebook.'}
    return {clicked:true}
  }
  return fail('send_control_unavailable', 'Không có nút Gửi phù hợp. Kiểm tra bản nháp.')
}
