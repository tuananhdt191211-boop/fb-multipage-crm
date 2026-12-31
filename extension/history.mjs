import {address,origins} from './thread.mjs'

export function mailbox(raw){
  try{
    const u=new URL(raw)
    if(!origins.includes(u.origin+'/*')||u.username||u.password||u.hash) return
    if(u.hostname==='business.facebook.com'){
      const asset=u.searchParams.get('asset_id')
      if(u.pathname!=='/latest/inbox/all'||!/^\d+$/.test(asset||'')||
         u.searchParams.getAll('asset_id').length!==1||
         u.searchParams.getAll('platform').some(v=>v!=='MESSENGER')||
         u.searchParams.getAll('mailbox_id').some(v=>v!==asset)) return
      return 'page/'+asset
    }
    if(address(raw)?.channel==='personal' ||
      (u.hostname==='www.messenger.com'?u.pathname==='/':/^\/messages\/?$/.test(u.pathname))) return 'personal'
  }catch{return}
}

// A single scroll step. Re-enter via documentId to support cancellation
// and to collect virtualized rows before the site recycles their nodes.
export function scanStep(url,action,position){
  if(location.href!==url || document.querySelector('[role=dialog]:not([aria-hidden=true])')) return
  const page=location.hostname==='business.facebook.com'
  const selector=page?'a[href*="selected_item_id="]':'a[href*="/t/"]'
  const visible=n=>n.getClientRects().length && n.checkVisibility({checkVisibilityCSS:true,checkOpacity:true}) &&
    !n.closest('[hidden],[aria-hidden=true],[role=log],[role=article],article')
  const groups=new Map()
  for(const a of document.querySelectorAll(selector)){
    if(!visible(a)) continue
    const root=a.closest('[role=grid],[role=list],[role=navigation],nav,aside,[role=complementary],ul')
    if(root?.closest('[role=log]')) continue
    let pane=a.parentElement
    while(pane && pane!==document.body && !(pane.scrollHeight>pane.clientHeight &&
      /scroll|auto/.test(getComputedStyle(pane).overflowY))) pane=pane.parentElement
    if(!pane || pane===document.body) pane=root
    if(!pane) continue
    if(!groups.has(pane)) groups.set(pane,[])
    groups.get(pane).push(a)
  }
  if(groups.size!==1) return
  const [[pane,links]]=groups
  const top=pane.scrollTop
  if(action==='restore'){pane.scrollTop=position;return true}
  const entries=[]
  for(const a of links){
    const row=a.closest('[role=row],[role=listitem],li')||a
    const heading=a.querySelector('[role=heading],h3,h4,strong,[dir=auto]')
    const name=(heading?.innerText||a.innerText||a.getAttribute('aria-label')||'').split('\n')[0].trim()
    const stamps=[...row.querySelectorAll('time,abbr,[data-utime],[aria-label]')].filter(visible)
      .map(n=>n.getAttribute('datetime')||n.getAttribute('data-utime')||n.getAttribute('aria-label')||n.innerText||n.title)
      .filter(v=>v && v.length<80)
    entries.push({url:a.href,name,stamps})
  }
  const end=top+pane.clientHeight>=pane.scrollHeight-2
  if(action==='start') pane.scrollTop=0
  else if(!end) pane.scrollTop=top+Math.max(1,Math.floor(pane.clientHeight*.75))
  return {entries,top,end,height:pane.scrollHeight}
}

// Use the latest visible activity as a conservative bound, not a claim
// about who authored the last message. Ambiguous units/dates stay unknown.
export function activity(stamps,now){
  const times=[]
  for(const raw of stamps){
    const s=raw.trim().toLowerCase()
    if(/^\d{10}(\d{3})?$/.test(s)) times.push(Number(s)*(s.length===10?1000:1))
    else if(/^\d{4}-\d\d-\d\dt\d\d:\d\d(:\d\d(\.\d+)?)?(z|[+-]\d\d:\d\d)$/.test(s)) times.push(Date.parse(s))
    else {
      const match=s.match(/^(\d{1,3})\s*(giờ|hours?|h|days?|ngày|d|weeks?|tuần|w|minutes?|phút|mins?)( ago| trước)?$/)
      if(match){
        const hours=/^(w|tuần)/.test(match[2])?168:/^(d|ngày)/.test(match[2])?24:/^(h|giờ)/.test(match[2])?1:1/60
        times.push(now-Number(match[1])*hours*3600000)
      }else if(/^(just now|now|yesterday|today|hôm qua|hôm nay|vừa xong)$/.test(s)) times.push(now)
    }
  }
  const last=Math.max(...times)
  if(!Number.isFinite(last)||last<946684800000||last>now) return 'unknown'
  return now-last>86400000?'old':'recent'
}

export function candidate(item,source,now){
  const info=address(item.url)
  if(!info || new URL(item.url).origin!==new URL(source).origin || mailbox(item.url)!==mailbox(source)) return
  if(!item.name || item.name.length>100 || /[\r\n\u202a-\u202e]/.test(item.name)) return
  const url=info.channel==='page'?info.key:destinationURL(item.url)
  return {...info,url,name:item.name,history:true,age:activity(item.stamps,now)}
}
function destinationURL(raw){
  const u=new URL(raw)
  return u.origin+u.pathname
}

const pause=ms=>new Promise(resolve=>setTimeout(resolve,ms))
export async function collect(tabs,cancel,progress,audit=()=>{}){
  const found=new Map(),seen=new Set()
  let partial=false,skipped=0
  for(const tab of tabs){
    const box=mailbox(tab.url)
    if(!box||seen.has(box)) continue
    const channel=box==='personal'?'personal':'page'
    if(tab.discarded||tab.status!=='complete'){
      audit({channel,state:'tab_unavailable',steps:0,rejectedObservations:0})
      continue
    }
    const trace={channel,state:'step_limit',steps:0,rejectedObservations:0}
    if(cancel()) break
    let doc,original,stable=0,previous='',done=false
    async function step(action){
      const target={tabId:tab.id}
      if(doc) target.documentIds=[doc]
      const [r]=await chrome.scripting.executeScript({target,func:scanStep,args:[tab.url,action,original??0]})
      if(!r?.documentId || !r.result){
        if(action!=='restore') trace.state='list_unrecognized'
        throw Error()
      }
      doc=r.documentId
      return r.result
    }
    try{
      original=(await step('start')).top
      seen.add(box)
      for(let i=0;i<3000 && !cancel();i++){
        await pause(stable?1100:550)
        if(cancel()) break
        const result=await step('next')
        trace.steps++
        const now=Date.now()
        for(const item of result.entries){
          const r=candidate(item,tab.url,now)
          if(!r){skipped++;trace.rejectedObservations++;continue}
          const prev=found.get(r.key)
          if(!prev) found.set(r.key,r)
          else if(prev.name!==r.name || prev.age!==r.age) prev.age='unknown'
        }
        progress(found.size)
        const state=[result.top,result.height,found.size].join('/')
        stable=state===previous?stable+1:0
        previous=state
        if(stable>=4){done=result.end;trace.state=done?'visible_end':'stalled';break}
      }
    }catch{
      if(trace.state!=='list_unrecognized') trace.state='tab_read_error'
    }
    finally{
      if(original!==undefined) await step('restore').catch(()=>{})
      if(cancel()) trace.state='cancelled'
      audit(trace)
      if(!done) partial=true
    }
  }
  return {items:[...found.values()],partial:partial||!!skipped}
}

export async function attemptKey(key){
  const bytes=await crypto.subtle.digest('SHA-256',new TextEncoder().encode(key))
  return 'inbox-attempt-'+Array.from(new Uint8Array(bytes)).join('-')
}

// Create only one background conversation at a time. Leave the tab open
// on an ambiguous result so the operator can review an existing draft.
export async function prepare(r,cancel,inspect){
  const tab=await chrome.tabs.create({url:r.url,active:false})
  r.id=tab.id
  for(let i=0;i<40 && !cancel();i++){
    await pause(500)
    if(cancel()) break
    const current=await chrome.tabs.get(r.id)
    if(current.status!=='complete') continue
    if(address(current.url)?.key!==address(r.url)?.key || mailbox(current.url)!==mailbox(r.url)) break
    r.url=current.url
    const result=await inspect(r)
    if(result.reason){
      r.prepareCode=result.code
      if(i>=9) break
      continue
    }
    if(result.name!==r.name){r.prepareCode='recipient_changed';break}
    r.documentId=result.documentId
    return true
  }
  return false
}
