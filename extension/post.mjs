// This function is serialized by chrome.scripting. Keep it self-contained.
export async function postGroup(link, identity, text, media, ticket) {
  const visible = node => node.getClientRects().length && getComputedStyle(node).visibility !== 'hidden'
  const all = (root, selector) => [...root.querySelectorAll(selector)].filter(visible)
  const one = items => items.length === 1 ? items[0] : null
  const safe = () => location.origin === 'https://www.facebook.com' &&
    location.origin + location.pathname.replace(/\/?$/, '/') === link && !document.hidden
  const wait = async (read,tries=28) => {
    for(let n=0;n<tries && safe();n++) {
      const value = read()
      if(value) return value
      await new Promise(resolve=>setTimeout(resolve,200))
    }
  }
  const dialogs = () => all(document,'[role="dialog"]')
  const label = node => (node.getAttribute('aria-label') || node.innerText).trim()
  const buttons = root => all(root,'[role="button"],button')
  const start = await wait(()=>one(buttons(document).filter(node=>
    !node.closest('[role="article"],[role="dialog"],[role="feed"]') &&
    /^(viết gì đó|bạn viết gì đi|tạo bài viết|write something|create post)(…|\.\.\.)?$/i.test(label(node)))))
  if (!start || !safe() || dialogs().length) return 'Dừng trước khi đăng. Không thấy nút tạo bài duy nhất.'
  start.click()
  const matches = dialog => dialog && one(dialogs())===dialog &&
    all(dialog,'h1,h2,[role="heading"]').some(h=>/^(tạo bài viết|create post)$/i.test(h.innerText.trim())) &&
    all(dialog,'span,strong,h2,h3,a').some(el=>!el.closest('[contenteditable]') && el.innerText.trim()===identity)
  const editor = await wait(()=>{
    const dialog = one(dialogs())
    if(matches(dialog)) return one(all(dialog,'[contenteditable="true"][role="textbox"]'))
  })
  if (!editor || !safe() || editor.innerText.trim()) return 'Dừng. Kiểm tra tên hiển thị, quyền đăng và bản nháp hiện có.'
  const dialog = editor.closest('[role="dialog"]')
  editor.focus()
  if(!matches(dialog) || document.activeElement!==editor || !document.execCommand('insertText',false,text))
    return 'Không điền được nội dung. Chưa bấm đăng.'
  const clean = s=>s.replace(/\r\n/g,'\n').replace(/\u00a0/g,' ').trim()
  const ready = () => safe() && matches(dialog) && dialog.contains(editor) && clean(editor.innerText)===clean(text)
  let attached=()=>true
  if(media){
    if(!media.length || !ready()) return 'Thiếu tệp hoặc nội dung không khớp.'
    const previews=()=>all(dialog,'img[src^="blob:"],video[src^="blob:"],img[src^="data:image/"],video[src^="data:video/"]')
    if(previews().length) return 'Đã có tệp khác trong bài. Chưa đăng.'
    const picker=()=>one([...dialog.querySelectorAll('input[type="file"]')].filter(node=>
      !node.disabled && (node.multiple || media.length===1) &&
      media.every(f=>node.accept.split(',').some(t=>[f.type,f.type.split('/')[0]+'/*'].includes(t.trim())))))
    if(!picker()){
      const add=one(buttons(dialog).filter(b=>/^(ảnh\/video|photo\/video|photos\/videos)$/i.test(label(b))))
      if(add && ready()) add.click()
    }
    const input=await wait(picker)
    if(!input || input.files.length || !ready()) return 'Không tìm được ô tải ảnh và video phù hợp.'
    const transfer=new DataTransfer()
    for(const f of media){
      const raw=atob(f.data.split(',')[1])
      if(raw.length!==f.size) return 'Tệp chưa đầy đủ.'
      const bytes=new Uint8Array(raw.length)
      for(let i=0;i<raw.length;i++) bytes[i]=raw.charCodeAt(i)
      transfer.items.add(new File([bytes],f.name,{type:f.type}))
    }
    input.files=transfer.files
    input.dispatchEvent(new Event('change',{bubbles:true}))
    attached=()=>{
      const nodes=previews()
      return nodes.length===media.length && media.every(f=>nodes.some(n=>f.type.startsWith('video/') ?
        n.tagName==='VIDEO' && !n.error : n.tagName==='IMG' && n.complete && n.naturalWidth>0)) &&
        !all(dialog,'[role="progressbar"],[aria-busy="true"],[role="alert"]').length
    }
    if(!await wait(()=>ready() && attached(),100)) return 'Không xác nhận đủ tệp đã tải. Chưa đăng.'
    await new Promise(resolve=>setTimeout(resolve,1000))
  }
  const publish = await wait(()=>ready() && attached() && one(buttons(dialog).filter(el=>
    /^(đăng|post)$/i.test(label(el)) && !el.disabled && el.getAttribute('aria-disabled')!=='true')))
  if(ticket && publish && !await chrome.runtime.sendMessage({type:'check-plan',ticket,link}))
    return 'Lịch đã thay đổi hoặc tạm dừng.'
  if (!publish || !ready() || !attached() || !dialog.contains(publish) || publish.disabled ||
      publish.getAttribute('aria-disabled')==='true' || !/^(đăng|post)$/i.test(label(publish))) return 'Chưa đăng. Kiểm tra nội dung và quyền trong nhóm.'
  publish.click()
  return 'Đã bấm đăng một lần. Kiểm tra bài trên nhóm hoặc mục chờ duyệt.'
}
