import { destination } from './links.mjs'
import { postGroup } from './post.mjs'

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

async function run({link, identity, text}) {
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
    for (let n=0;n<40;n++) {
      await new Promise(resolve=>setTimeout(resolve,350))
      const current = await chrome.tabs.get(tab.id)
      if (current.status !== 'complete') continue
      if (destination('group', current.url)!==link || !current.active) break
      const [response] = await chrome.scripting.executeScript({
        target:{tabId:tab.id},func:postGroup,args:[link,identity,text]
      })
      if (response?.result) return report(response.result)
      break
    }
  } catch { /* Never retry a possibly submitted post. */ }
  return report('Không xác nhận được kết quả. Hãy kiểm tra tab nhóm, tiện ích không tự gửi lại.')
}
