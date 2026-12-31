import { destination } from './links.mjs'
import { postGroup } from './post.mjs'

import {nextSlot, types, maxBytes} from './schedule.mjs'

let busy = false
chrome.runtime.onMessage.addListener((job, sender, respond) => {
  if (sender.url !== chrome.runtime.getURL('popup.html') || job?.type !== 'publish-group') return
  if (busy || !job.link || destination('group',job.link)!==job.link || !job.identity?.trim() || !job.text?.trim()) {
    respond({message:'Đang bận hoặc thông tin chưa đủ.'})
    return
  }
  busy = true
  run(job).then(message => respond({message})).catch(() => respond({message:'Không xác nhận được kết quả. Kiểm tra nhóm.'})).finally(()=>{busy=false})
  return true
})

async function run({link, identity, text, media, ticket, planId}) {
  const session = chrome.storage.session
  const digest = await crypto.subtle.digest('SHA-256',new TextEncoder().encode(link+'\n'+text))
  const key = 'group-'+Array.from(new Uint8Array(digest)).join('-')
  const { [key]:last } = await session.get(key)
  if (last && Date.now()-last<300000) return 'Đã yêu cầu đăng nội dung này trong 5 phút qua. Kiểm tra nhóm trước.'
  const report = async message => {
    await session.set({lastPost:new Date().toLocaleTimeString('vi-VN')+' · '+link+' · '+message})
    return message
  }
  await session.set({[key]:Date.now()})
  await report('Đang mở nhóm…')
  try {
    const tab = await chrome.tabs.create({url:link})
    if(ticket) pendingTab={id:tab.id,ticket,planId,link}
    for (let n=0;n<40;n++) {
      await new Promise(resolve=>setTimeout(resolve,350))
      const current = await chrome.tabs.get(tab.id)
      if (current.status !== 'complete') continue
      if (destination('group', current.url)!==link || !current.active) break
      const [response] = await chrome.scripting.executeScript({
        target:{tabId:tab.id},func:postGroup,args:media ? [link,identity,text,media,ticket] : [link,identity,text]
      })
      if (response?.result) return report(response.result)
      break
    }
  } catch { /* Never retry a possibly submitted post. */ }
  return report('Không xác nhận được kết quả. Hãy kiểm tra tab nhóm, tiện ích không tự gửi lại.')
}

const alarmName='pp-schedule'
const lock=fn=>navigator.locks.request('pp-plan',fn)
let pendingTab
chrome.runtime.onMessage.addListener((message,sender,reply)=>{
  if(message?.type!=='check-plan') return
  if(!pendingTab || sender.tab?.id!==pendingTab.id || sender.frameId!==0 ||
     message.ticket!==pendingTab.ticket || message.link!==pendingTab.link) {
    reply(false)
    return
  }
  const {planId,link}=pendingTab
  pendingTab=null
  chrome.storage.local.get('plan').then(({plan})=>{
    reply(plan?.id===planId && plan.state==='active' &&
      plan.jobs.some(j=>j.link===link && j.status==='running'))
  }).catch(()=>reply(false))
  return true
})

async function tick(){
  if(busy) return
  busy=true
  const local=chrome.storage.local
  try{
    const claim=await lock(async()=>{
      const {plan}=await local.get('plan')
      if(!plan || plan.state==='done') {
        await chrome.alarms.clear(alarmName)
        return
      }
      if(plan.state!=='active') return
      const before=JSON.stringify(plan)
      const job=nextSlot(plan,Date.now())
      if(JSON.stringify(plan)!==before) await local.set({plan})
      if(job) return {job,plan}
    })
    if(!claim) return
    const {job,plan}=claim
    const {approvedFiles}=await local.get('approvedFiles')
    const files=approvedFiles?.files
    let note='Tệp không còn khả dụng. Chưa đăng.'
    if(approvedFiles?.id===plan.id && files?.length && files.length<=2 &&
       files.every(f=>types.includes(f.type) && f.data.startsWith('data:'+f.type+';base64,')) &&
       files.reduce((s,f)=>s+f.size,0)<=maxBytes &&
       destination('group',job.link)===job.link && plan.identity && plan.text){
      const ticket=crypto.randomUUID()
      note=await run({link:job.link,identity:plan.identity,text:plan.text,media:files,ticket,planId:plan.id})
    }
    await lock(async()=>{
      const {plan:latest}=await local.get('plan')
      if(latest?.id!==plan.id) return
      const row=latest.jobs.find(j=>j.link===job.link)
      row.note=note
      row.status=note.startsWith('Đã bấm đăng')?'submitted':note.startsWith('Không xác nhận được kết quả')?'unknown':'blocked'
      if(!latest.jobs.some(j=>j.status==='pending')) latest.state='done'
      await local.set({plan:latest})
    })
  }finally{pendingTab=null;busy=false}
}
async function restore(){
  const {plan}=await chrome.storage.local.get('plan')
  if(plan && plan.state!=='done' && !await chrome.alarms.get(alarmName))
    await chrome.alarms.create(alarmName,{periodInMinutes:1})
}
chrome.alarms.onAlarm.addListener(alarm=>{if(alarm.name===alarmName) return tick()})
chrome.runtime.onStartup.addListener(restore)
chrome.runtime.onInstalled.addListener(restore)
