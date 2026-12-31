// This function is serialized by chrome.scripting. Keep it self-contained.
export async function postGroup(link, identity, text) {
  const visible = node => node.getClientRects().length && getComputedStyle(node).visibility !== 'hidden'
  const all = (root, selector) => [...root.querySelectorAll(selector)].filter(visible)
  const one = items => items.length === 1 ? items[0] : null
  const safe = () => location.origin === 'https://www.facebook.com' &&
    location.origin + location.pathname.replace(/\/?$/, '/') === link && !document.hidden
  const wait = async read => {
    for(let n=0;n<28 && safe();n++) {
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
  const publish = await wait(()=>ready() && one(buttons(dialog).filter(el=>
    /^(đăng|post)$/i.test(label(el)) && !el.disabled && el.getAttribute('aria-disabled')!=='true')))
  if (!publish || !ready()) return 'Chưa đăng. Kiểm tra nội dung và quyền trong nhóm.'
  publish.click()
  return 'Đã bấm đăng một lần. Kiểm tra bài trên nhóm hoặc mục chờ duyệt.'
}
