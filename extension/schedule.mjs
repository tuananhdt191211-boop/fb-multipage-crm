import { destination } from './links.mjs'

export const grace = 10 * 60000
export const maxBytes = 20 * 1024 * 1024
export const types = ['image/png','image/jpeg','image/webp','video/mp4']

export function slots(groups, start, minutes, now=Date.now()) {
  if(!Number.isSafeInteger(start) || start<=now || !Number.isInteger(minutes) || minutes<2 || minutes>1440)
    throw Error('Chọn giờ trong tương lai và khoảng cách từ 2 đến 1440 phút.')
  const seen=new Set()
  if(!groups.length) throw Error('Chọn ít nhất một nhóm được phép đăng.')
  return groups.map(({name,url},i)=>{
    const link=destination('group',url)
    if(!link || seen.has(link)) throw Error('Liên kết nhóm không hợp lệ hoặc bị trùng.')
    seen.add(link)
    const at=start+i*minutes*60000
    if(!Number.isFinite(new Date(at).getTime())) throw Error('Giờ đăng không hợp lệ.')
    return {name,link,at,status:'pending'}
  })
}

// The caller persists "running" before opening any tab. A lost reply
// cannot cause a second submission when the service worker restarts.
export function nextSlot(plan, now) {
  if(!plan || plan.state!=='active') return null
  for(const job of plan.jobs) {
    if(job.status==='running') {
      job.status='unknown'
      job.note='Bị gián đoạn. Kiểm tra nhóm trước khi đăng lại.'
    }
    if(job.status!=='pending') continue
    if(job.at>now) return null
    if(now-job.at>grace){
      job.status='missed'
      continue
    }
    if(now-plan.lastStart<plan.minutes*60000-30000) return null
    plan.lastStart=now
    job.status='running'
    return job
  }
  plan.state='done'
  return null
}
