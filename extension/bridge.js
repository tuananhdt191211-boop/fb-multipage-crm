// Only the extension popup can request the current draft. No page event listener.
chrome.runtime.onMessage.addListener((request, sender, reply) => {
  if (sender.id !== chrome.runtime.id || request?.type !== 'pagepilot-draft') return
  const source = document.querySelector('[data-pp-source]')
  if (!source || !['/inbox','/agents/social-video'].includes(location.pathname)) {
    reply(null)
    return
  }
  const {ppSource, ppText, ppLabel, ppUrl, ppTime} = source.dataset
  reply({kind: ppSource, text: ppText, label: ppLabel, url: ppUrl, time: ppTime})
})
