import {destination} from './links.mjs'
import {slots, types, maxBytes} from './schedule.mjs'

const el=id=>document.getElementById(id)
const local=chrome.storage.local
const tell=message=>{el('notice').textContent=message}
const time=at=>new Date(at).toLocaleString('vi-VN')
const item=(tag,text)=>Object.assign(document.createElement(tag),{textContent:text})
const selected=new Map()
const states={active:'Đang chạy',paused:'Tạm dừng',done:'Đã kết thúc'}
const statuses={pending:'Chờ',running:'Đang xử lý',submitted:'Đã bấm đăng',missed:'Quá giờ',unknown:'Cần kiểm tra',blocked:'Đã dừng lượt'}
let groups=[], current, loading=0

function render(plan){
  current=plan
  el('dashboard').hidden=!plan
  el('form').hidden=!!plan
  if(!plan) return
  el('state').textContent=states[plan.state]
  el('summary').textContent=plan.identity+' · '+plan.media.join(' + ')+' · '+plan.jobs.length+' nhóm'
  el('approved').textContent=plan.text
  el('history').replaceChildren(...plan.jobs.map(job=>{
    const row=item('li',time(job.at)+' · '+job.name+' · '+statuses[job.status])
    row.append(item('small',job.link+' '+(job.note||'')))
    return row
  }))
  el('toggle').hidden=plan.state==='done'
  el('toggle').textContent=plan.state==='paused'?'Tiếp tục':'Tạm dừng'
}

function review(){
  el('review').replaceChildren()
  const chosen=groups.filter((_,i)=>el('group'+i).checked)
  const jobs=slots(chosen,new Date(el('start').value).getTime(),Number(el('minutes').value))
  el('review').replaceChildren(...jobs.map(j=>item('li',time(j.at)+' · '+j.name+' · '+j.link)))
  return jobs
}
function displayMedia(){
  el('preview').replaceChildren()
  for(const [kind,file] of selected){
    const box=document.createElement('div')
    const view=document.createElement(kind==='video'?'video':'img')
    view.src=file.data
    if(kind==='video') view.controls=true
    const remove=item('button','Bỏ tệp')
    remove.onclick=()=>{selected.delete(kind); displayMedia()}
    box.append(view,item('small',file.name),remove)
    el('preview').append(box)
  }
}
async function addFile(blob,name,kind){
  if(!types.includes(blob.type)|| !blob.type.startsWith(kind+'/') || !blob.size || blob.size>maxBytes)
    throw Error('Chọn ảnh JPG, PNG, WebP hoặc video MP4 không quá 20 MB.')
  const data=await new Promise((resolve,reject)=>{
    const reader=new FileReader()
    reader.onload=()=>resolve(reader.result)
    reader.onerror=()=>reject(Error('Không đọc được tệp.'))
    reader.readAsDataURL(blob)
  })
  selected.set(kind,{name,type:blob.type,size:blob.size,data})
  displayMedia()
}
async function load(task){
  loading++
  tell('Đang chuẩn bị tệp…')
  try{await task();tell('')}catch(e){tell(e.message)}
  finally{loading--}
}
function offer(kind,raw){
  if(!raw) return
  let url
  try{url=new URL(raw,'https://fb-multipage-crm.pages.dev')}catch{return}
  if(url.protocol!=='https:'||url.password||url.username||url.port) return
  const button=item('button',(kind==='image'?'Lấy ảnh':'Lấy video')+' · '+url.hostname)
  button.onclick=()=>load(async()=>{
    const result=await fetch(url.href,{credentials:'omit',redirect:'error',referrerPolicy:'no-referrer'}).catch(()=>{throw Error('Máy chủ không cho phép tải trực tiếp. Tải tệp từ PagePilot rồi chọn tệp từ máy.')})
    if(!result.ok || Number(result.headers.get('content-length'))>maxBytes) throw Error('Không tải được tệp hoặc tệp quá lớn.')
    const blob=await result.blob()
    await addFile(blob,'PagePilot.'+blob.type.split('/')[1],kind)
  })
  el('assets').append(button)
}
el('files').onchange=()=>load(async()=>{
  const files=[...el('files').files]
  el('files').value=''
  if(new Set(files.map(f=>f.type.split('/')[0])).size!==files.length) throw Error('Chọn tối đa một tệp mỗi loại.')
  for(const file of files) await addFile(file,file.name,file.type.split('/')[0])
})
el('form').oninput=()=>{try{review()}catch(e){el('review').textContent=e.message}}
el('approve').onclick=async()=>{
  el('approve').disabled=true
  try{
    const text=el('text').value.trim(),identity=el('identity').value.trim()
    const files=[...selected.values()]
    if(!text||!identity||loading||!files.length||files.reduce((s,f)=>s+f.size,0)>maxBytes)
      throw Error('Kiểm tra tên, nội dung và tệp đã tải. Cần có ảnh hoặc video, tổng tối đa 20 MB.')
    const jobs=review()
    const plan={id:crypto.randomUUID(),text,identity,media:files.map(f=>f.name),minutes:Number(el('minutes').value),jobs,state:'active',lastStart:0}
    if(!confirm('Duyệt một lần cho '+jobs.length+' nhóm với tên '+identity+'?\n'+plan.media.join(' + ')+'\n'+jobs.map(j=>time(j.at)+' '+j.link).join('\n'))) return
    if(!await chrome.permissions.request({origins:['https://www.facebook.com/*']})) throw Error('Cần quyền mở Facebook để chạy lịch.')
    await navigator.locks.request('pp-plan',async()=>{
      if((await local.get('plan')).plan) throw Error('Đã có lịch. Xóa lịch hiện tại trước khi tạo lịch mới.')
      if(jobs[0].at<=Date.now()) throw Error('Hãy chọn lại giờ bắt đầu.')
      await chrome.alarms.create('pp-schedule',{when:jobs[0].at,periodInMinutes:1})
      await local.set({plan,approvedFiles:{id:plan.id,files}})
    })
    tell('')
  }catch(e){tell(e.message)}
  finally{el('approve').disabled=false}
}
async function control(remove){
  const id=current?.id
  if(!id || (remove && !confirm('Hủy mọi lượt còn lại và xóa kế hoạch? Bài đã gửi không thể thu hồi tại đây.'))) return
  await navigator.locks.request('pp-plan',async()=>{
    const {plan}=await local.get('plan')
    if(id!==plan?.id) return
    if(remove){
      await local.remove(['plan','approvedFiles'])
      await chrome.alarms.clear('pp-schedule')
      location.reload()
    }else if(plan.state!=='done'){
      plan.state=plan.state==='active'?'paused':'active'
      await local.set({plan})
      tell('Thay đổi áp dụng cho các lượt chưa gửi. Lượt trễ quá 10 phút sẽ bị bỏ qua.')
    }
  })
}
el('toggle').onclick=()=>control(false)
el('remove').onclick=()=>control(true)

async function init(){
  await local.setAccessLevel({accessLevel:'TRUSTED_CONTEXTS'})
  const result=await local.get(['groups','plan'])
  groups=result.groups||[]
  render(result.plan)
  chrome.storage.onChanged.addListener((changes,area)=>{
    if(area==='local' && changes.plan) render(changes.plan.newValue)
  })
  if(result.plan) return
  const key=location.hash.slice(1)
  if(key.startsWith('import-')){
    const seed=(await chrome.storage.session.get(key))[key]
    await chrome.storage.session.remove(key)
    if(seed){
      el('product').textContent=seed.label||'AI Agent'
      el('text').value=seed.text||''
      const posts=JSON.parse(seed.posts||'[]')
      if(posts.length>1){
        el('templates').hidden=false
        posts.forEach((_,i)=>el('templates').add(new Option('Bài '+(i+1),i)))
        el('templates').onchange=()=>{el('text').value=posts[el('templates').value]}
      }
      offer('image',seed.image)
      offer('video',seed.video)
    }
  }
  const date=new Date(Date.now()+15*60000)
  el('start').value=new Date(+date-date.getTimezoneOffset()*60000).toISOString().slice(0,16)
  groups.forEach((group,i)=>addRow(group,i))
}
function addRow({name,url},i){
  const row=item('label','')
  row.append(Object.assign(document.createElement('input'),{type:'checkbox',id:'group'+i}),' '+name+' · '+url)
  el('groups').append(row)
}
el('add').onclick=()=>{
  const name=el('newName').value.trim(),url=destination('group',el('newLink').value)
  if(!name||!url||groups.some(g=>destination('group',g.url)===url)) return tell('Kiểm tra tên, liên kết và nhóm đã thêm.')
  addRow({name,url},groups.length)
  el('group'+groups.length).checked=true
  groups.push({name,url})
  el('newName').value=el('newLink').value=''
  tell('')
  el('form').oninput()
}
init().catch(e=>tell(e.message))
