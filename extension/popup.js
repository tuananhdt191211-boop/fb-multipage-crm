import { destination, windowHint } from './links.mjs'

const el = id => document.getElementById(id)
const kind = el('kind'), url = el('url'), draft = el('text'), saved = el('saved')
const notice = message => { el('notice').textContent = message }
const examples = {
  personal: 'https://www.facebook.com/messages/t/…',
  page: 'https://business.facebook.com/latest/inbox/all?…',
  group: 'https://www.facebook.com/groups/…'
}

function hint() {
  el('hint').textContent = {
    group: 'Chuyển sang ' + el('actor').value + ' trên Facebook. Kiểm tra quyền và nội quy nhóm. Đính kèm ảnh hoặc MP4 tại đó.',
    page: 'Kiểm tra đúng Trang và khách trong Meta Business Suite. Sau 24 giờ cần kiểm tra quyền liên hệ.',
    personal: 'Dán liên kết cuộc trò chuyện Messenger. Chỉ liên hệ khi phù hợp với yêu cầu của khách.'
  }[kind.value]
}
function reset() {
  notice('')
  el('group').hidden = kind.value !== 'group'
  el('publish').hidden = kind.value !== 'group'
  el('label').textContent = draft.value = url.value = el('name').value = ''
  saved.value = ''
  url.placeholder = examples[kind.value]
  hint()
}
kind.onchange = reset
el('actor').onchange = hint
url.oninput = () => {
  if (kind.value === 'group') {
    if (saved.value) el('name').value = ''
    saved.value = ''
    notice('')
    return
  }
  if (el('label').textContent) draft.value = ''
  el('label').textContent = ''
  hint()
  notice('')
}
reset()

el('import').onclick = async () => {
  try {
    const [tab] = await chrome.tabs.query({active:true, currentWindow:true})
    const data = await chrome.tabs.sendMessage(tab.id, {type:'pagepilot-draft'})
    if (!data || !['page','group'].includes(data.kind)) throw Error()
    if (data.kind === 'page' && !destination('page', data.url)) throw Error()
    if (draft.value && !confirm('Thay nội dung đang soạn bằng bản nháp mới?')) return
    kind.value = data.kind
    reset()
    el('label').textContent = data.label
    draft.value = data.text || ''
    if (data.kind === 'page') {
      url.value = data.url
      el('hint').textContent = windowHint(data.time) + ' Kiểm tra đúng Trang và khách trong Meta Business Suite.'
    }
    notice('Đã lấy bản nháp. Hãy kiểm tra lại nội dung và nơi nhận.')
  } catch {
    notice('Mở hội thoại trong Hộp thư đa Page hoặc xem trước video trong Video Autopilot rồi thử lại. Tải lại tab sau khi cài.')
  }
}

async function renderGroups(selected = '') {
  const {groups = []} = await chrome.storage.local.get('groups')
  saved.replaceChildren(new Option('Chọn nhóm đã lưu', ''))
  for (const group of groups) saved.add(new Option(group.name, group.url))
  saved.value = selected
}
saved.onchange = () => {
  url.value = saved.value
  el('name').value = saved.value ? saved.selectedOptions[0].text : ''
  notice('')
}
async function updateGroups(remove) {
  const link = destination('group',url.value)
  const name = el('name').value.trim()
  if (!link || !name) return notice('Nhập tên và liên kết trang chủ nhóm.')
  try {
    const {groups = []} = await chrome.storage.local.get('groups')
    const next = groups.filter(g => g.url !== link)
    if (remove && !saved.value) return notice('Chọn nhóm đã lưu để xóa.')
    if (!remove) next.push({name,url:link})
    await chrome.storage.local.set({groups:next})
    await renderGroups(remove ? '' : link)
    saved.onchange()
    notice(remove ? 'Đã xóa nhóm khỏi danh sách.' : 'Đã lưu nhóm trên trình duyệt này.')
  } catch { notice('Không thể cập nhật nhóm.') }
}
el('save').onclick = () => updateGroups(false)
el('remove').onclick = () => updateGroups(true)
renderGroups().catch(() => notice('Không đọc được danh sách nhóm.'))

el('open').onclick = async () => {
  const link = destination(kind.value,url.value)
  if (!link) return notice('Kiểm tra liên kết HTTPS theo mẫu ' + examples[kind.value])
  if (!draft.value.trim()) return notice('Nhập nội dung trước khi tiếp tục.')
  el('open').disabled = true
  try {
    await navigator.clipboard.writeText(draft.value)
    await chrome.tabs.create({url:link})
  } catch {
    draft.select()
    notice('Hãy sao chép thủ công và mở liên kết đích.')
  } finally { el('open').disabled = false }
}

async function showResult() {
  const {lastPost} = await chrome.storage.session.get('lastPost')
  if (lastPost) el('result').textContent = lastPost
}
if (chrome.storage.session) {
  showResult()
  chrome.storage.onChanged.addListener((changes,area) => {
    if (area === 'session' && changes.lastPost) showResult()
  })
}
el('publish').onclick = async () => {
  const link = destination('group',url.value)
  const identity = el('identity').value.trim()
  const text = draft.value.trim()
  if (!link || !identity || !text) return notice('Nhập tên hiển thị, liên kết nhóm và nội dung.')
  if (!confirm('Đăng ngay văn bản này với tư cách ' + el('actor').value + ' · ' + identity + ' vào ' + link + '? Chỉ tiếp tục nếu nội quy nhóm cho phép. Không kèm ảnh hoặc video.')) return
  el('publish').disabled = true
  try {
    const granted = await chrome.permissions.request({origins:['https://www.facebook.com/*']})
    if (!granted) return notice('Chưa cấp quyền Facebook. Bạn vẫn có thể dùng nút sao chép.')
    const response = await chrome.runtime.sendMessage({type:'publish-group',link,identity,text})
    notice(response.message)
  } catch { notice('Kiểm tra tab nhóm và trạng thái trước khi thử lại.') }
  finally { el('publish').disabled = false }
}

el('planner').onclick = async () => {
  let seed
  try {
    const [tab] = await chrome.tabs.query({active:true,currentWindow:true})
    const data = await chrome.tabs.sendMessage(tab.id,{type:'pagepilot-draft'})
    if (data?.kind === 'group') seed=data
  } catch { /* Opening an existing plan doesn't require an Agent tab. */ }
  const key='import-'+crypto.randomUUID()
  if (seed) await chrome.storage.session.set({[key]:seed})
  await chrome.tabs.create({url:chrome.runtime.getURL('planner.html')+'#'+key})
}

let panelWindowId
chrome.windows?.getCurrent()?.then(win=>{panelWindowId=win.id}).catch(()=>{})
el('pro').onclick=async()=>{
  try {
    const windowId=panelWindowId ?? (await chrome.windows.getCurrent()).id
    await chrome.sidePanel.open({windowId})
    window.close()
  }catch{
    await chrome.tabs.create({url:'https://fb-multipage-crm.pages.dev/inbox-pro'})
  }
}
el('local').onclick=()=>chrome.tabs.create({url:chrome.runtime.getURL('local.html')})
el('diagnose').onclick=()=>chrome.tabs.create({url:chrome.runtime.getURL('diagnose.html')})
