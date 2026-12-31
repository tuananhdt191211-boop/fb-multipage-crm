// Only the extension popup can request the current draft. No page event listener.
chrome.runtime.onMessage.addListener((request, sender, reply) => {
  if (sender.id !== chrome.runtime.id || request?.type !== 'pagepilot-draft') return
  const source = document.querySelector('[data-pp-source]')
  if (!source || !['/inbox','/agents','/agents/social-video'].includes(location.pathname)) {
    reply(null)
    return
  }
  const {ppSource, ppText, ppLabel, ppUrl, ppTime} = source.dataset
  const {ppImage,ppVideo,ppPosts} = source.dataset
  reply({image:ppImage,video:ppVideo,posts:ppPosts,kind: ppSource, text: ppText, label: ppLabel, url: ppUrl, time: ppTime})
})

// The extension may prepare a selection. Approval always stays in PagePilot.
chrome.runtime.onMessage.addListener((request,sender,reply)=>{
  if(sender.id!==chrome.runtime.id || sender.url!==chrome.runtime.getURL('panel.html') ||
    request?.type!=='inbox-pro' || location.pathname!=='/inbox-pro') return
  const root=document.querySelector('[data-pp-page]')
  if(!root?.dataset.ppPage || root.querySelector('fieldset[disabled]')) return reply(null)
  const page=root.dataset.ppPage
  const mode=root.querySelector('[data-pp-mode]').value
  const cards=[...root.querySelectorAll('[data-pp-id]')]
  const rows=cards.map(card=>{
    const input=card.querySelector('input[type=checkbox]')
    return {id:card.dataset.ppId,name:card.dataset.ppCustomer,lead:card.dataset.ppLead,reason:card.dataset.ppReason,allowed:!input.disabled,checked:input.checked}
  })
  if(request.apply){
    const {ids,body}=request
    if(request.page!==page||request.mode!==mode||!Array.isArray(ids)||!ids.length||
      ids.some(id=>!rows.some(r=>r.id===id&&r.allowed))||
      typeof body!=='string'||!body.trim()||body.length>2000) return reply(null)
    const editor=root.querySelector('[data-pp-message]')
    if(editor.value && editor.value!==body && !request.replace) return reply({conflict:true})
    // Reset selections hidden by filters before checking only the requested cards.
    root.querySelector('[data-pp-clear]').click()
    queueMicrotask(()=>{
      if(location.pathname!=='/inbox-pro'||root.dataset.ppPage!==page||cards.some(c=>!c.isConnected))return reply(null)
      cards.forEach((card,i)=>{if(ids.includes(rows[i].id))card.querySelector('input').click()})
      editor.value=body
      editor.dispatchEvent(new Event('input',{bubbles:true}))
      editor.scrollIntoView({block:'center'})
      reply({prepared:ids.length})
    })
    return true
  }
  reply({page,label:root.dataset.ppName,mode,rows})
})
