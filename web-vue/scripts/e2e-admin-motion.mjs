// Kiểm thử motion thật trên bản Vue build với API giả lập, tuyệt đối không gọi production.
import assert from 'node:assert/strict'
import { spawn, execFileSync } from 'node:child_process'
import { createServer } from 'node:http'
import { mkdtempSync, readFileSync, rmSync, statSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, extname, dirname } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = dirname(dirname(fileURLToPath(import.meta.url)))
const work = mkdtempSync(join(tmpdir(), 'pp-motion-'))
const out = join(work, 'dist')
const port = Number(process.env.MOTION_TEST_PORT || 4179)
const origin = 'http://127.0.0.1:' + port
const sleep = (ms) => new Promise(resolve => setTimeout(resolve, ms))
const user = { id: 1, full_name: 'Motion Test', system_role: 'customer' }
const tenant = { is_owner: true, viewing: false, features: ['pages', 'inbox', 'posts', 'sites', 'ai', 'agents', 'broadcasts', 'competitors'] }
const totals = { sessions: 50, visitors: 40, new_visitors: 30, returning_visitors: 10, page_views: 90, orders: 5, cancelled_orders: 0, paid_orders: 4, revenue: 100000, aov: 20000, conversion_rate: .1, add_to_cart_rate: .2, checkout_rate: .15, bounce_rate: .3, avg_session_sec: 60, abandoned_carts: 0, abandoned_checkouts: 0, abandoned_value: 0 }
const site = { id: 1, site_title: 'Motion Test Site', slug: 'motion-test' }

function fixture(url) {
  const path = url.pathname.replace('/api/v1','')
  if (path === '/auth/me') return { user, tenant }
  if (path === '/pages') return { pages: [{ id: 1, page_id: 'page1', name: 'Motion Test Page', is_connected: true }] }
  if (path === '/inbox/conversations') return { conversations: [{ id: 1, page_id: 'page1', page_name: 'Motion Test', customer_name: 'Test', last_message: 'Hello', unread_count: 32, last_message_time: new Date().toISOString() }] }
  if (path === '/posts') return { posts: [], pages: [] }
  if (path === '/storefront/sites') return { sites: [site] }
  if (path === '/storefront/sites/1') return { site }
  if (path === '/storefront/sites/1/analytics') return {
    totals, prev: totals,
    series: [{ date: '2027-01-01', sessions: 20, visitors: 10, orders: 4, revenue: 100000 }, { date: '2027-01-02', sessions: 30, visitors: 30, orders: 1, revenue: 10000 }],
    funnel: [{ key: 'sessions', count: 50 }, { key: 'add_to_cart', count: 10 }, { key: 'ordered', count: 5 }]
  }
  if (path === '/storefront/sites/1/analytics/live') return { online: 0, steps: {}, sessions: [] }
  if (path === '/storefront/sites/1/analytics/abandoned') return { abandoned: [] }
  if (path === '/agents/profile') return { profile: { enabled: true, brand_voice: '', auto_draft: false }, available: true, publish_available: false, daily_limit: 3 }
  if (path === '/agents/campaigns') return { campaigns: [] }
  return {}
}

const mime = { '.js':'text/javascript', '.css':'text/css', '.html':'text/html', '.svg':'image/svg+xml', '.json':'application/json' }
const server = createServer((req,res) => {
  const url = new URL(req.url, origin)
  if (url.pathname.startsWith('/api/')) {
    res.writeHead(200, {'content-type':'application/json'})
    res.end(JSON.stringify(fixture(url))); return
  }
  let file = join(out, url.pathname)
  try { if (!statSync(file).isFile()) throw new Error() } catch { file = join(out,'index.html') }
  res.writeHead(200, {'content-type': mime[extname(file)] || 'application/octet-stream'})
  res.end(readFileSync(file))
})

let chrome, ws
let id = 0
const pending = new Map()
const exceptions = []
function send(method, params = {}) {
  return new Promise((resolve,reject) => {
    const msg = ++id
    pending.set(msg,{resolve,reject})
    ws.send(JSON.stringify({id:msg, method, params}))
  })
}
async function ev(expression) {
  const r = await send('Runtime.evaluate',{expression, awaitPromise:true,returnByValue:true})
  if(r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description || r.exceptionDetails.text)
  return r.result.value
}
async function until(expression, timeout = 8000) {
  const end = Date.now()+timeout
  while(Date.now()<end) {
    try { if(await ev(expression)) return } catch {}
    await sleep(60)
  }
  throw new Error('Không đạt điều kiện: '+expression)
}
const nav = 'document.querySelector(".pp-nav-link[aria-current=page]")'
const pill = 'document.querySelector(".pp-nav-pill")'
const aligned = `Math.abs(${nav}.getBoundingClientRect().top-${pill}.getBoundingClientRect().top)<1.5`
async function goto(path) { await send('Page.navigate',{url:origin+path}) }

try {
  execFileSync(process.execPath,[join(root,'node_modules/vite/bin/vite.js'),'build','--outDir',out,'--emptyOutDir'],{
    cwd:root,env:{...process.env,VITE_API_BASE_URL:origin+'/api/v1'},stdio:'inherit'
  })
  await new Promise(resolve=>server.listen(port,'127.0.0.1',resolve))
  const browserPort = port+1
  chrome = spawn(process.env.CHROME_PATH || (process.platform==='win32'?'C:/Program Files/Google/Chrome/Application/chrome.exe':'chromium'),[
    '--headless=new','--no-sandbox','--disable-dev-shm-usage','--disable-gpu','--disable-background-networking',
    '--remote-debugging-port='+browserPort,'--user-data-dir='+join(work,'chrome'),'--window-size=1365,900','about:blank'
  ],{stdio:'ignore'})
  let target
  for(let i=0;i<100&&!target;i++){
    try { target = (await (await fetch('http://127.0.0.1:'+browserPort+'/json/list')).json()).find(x=>x.type==='page') }catch{}
    if (!target) await sleep(100)
  }
  assert.ok(target,'Không mở được Chromium')
  ws = new WebSocket(target.webSocketDebuggerUrl)
  await new Promise((resolve,reject)=>{ws.addEventListener('open',resolve,{once:true});ws.addEventListener('error',reject,{once:true})})
  ws.addEventListener('message',e=>{
    const m=JSON.parse(e.data)
    if(m.id){const p=pending.get(m.id);pending.delete(m.id);if(p)m.error?p.reject(new Error(m.error.message)):p.resolve(m.result)}
    else if(m.method==='Runtime.exceptionThrown') exceptions.push(m.params.exceptionDetails.exception?.description || m.params.exceptionDetails.text)
  })
  await send('Page.enable'); await send('Runtime.enable')
  await send('Page.addScriptToEvaluateOnNewDocument',{source:`localStorage.setItem('access_token','local-motion-test');localStorage.setItem('auth_user',${JSON.stringify(JSON.stringify(user))});localStorage.setItem('auth_tenant',${JSON.stringify(JSON.stringify(tenant))});`})
  await goto('/')
  await until(`${nav}?.getAttribute('href')==='/' && !!${pill}`)
  await until(aligned)
  assert.equal(await ev(`getComputedStyle(${pill}).transitionDuration.includes('0.34s')`),true)
  assert.equal(await ev('getComputedStyle(document.querySelector(".pp-motion-stagger > div")).animationName'),'pp-motion-reveal')
  await until('Array.from(document.querySelectorAll("dd [aria-label]")).some(e=>e.getAttribute("aria-label")==="32"&&e.textContent==="32")')
  console.log('✓ Tổng quan: thẻ xuất hiện, số kết thúc đúng dữ liệu')
  await ev(`document.querySelector('.pp-nav-link[href="/agents"]').click()`)
  await until(`location.pathname==="/agents" && !!document.querySelector('.pp-nav-link[aria-current=page][href="/agents"]')`)
  await until(aligned)
  assert.equal(await ev('document.querySelectorAll(".pp-nav-link[aria-current=page]").length'),1)
  await ev(`document.querySelector('button[aria-label="Thu gọn menu"]').click()`)
  await until('document.querySelector(".pp-motion-sidebar").getBoundingClientRect().width<70')
  await until(aligned)
  await ev(`document.querySelector('button[aria-label="Mở rộng menu"]').click()`)
  await until('document.querySelector(".pp-motion-sidebar").getBoundingClientRect().width>230')
  await until(aligned)
  console.log('✓ Menu: vệt chọn theo route, thu gọn/mở rộng đúng vị trí')

  await goto('/sites/1/analytics')
  await until('document.querySelectorAll("[data-testid=chart-bar]").length===2')
  assert.equal(await ev('getComputedStyle(document.querySelector("[data-testid=chart-bar]")).animationName'),'pp-motion-bar')
  await until('document.querySelector("[data-kpi=sessions] [aria-label]")?.textContent==="50"')
  await ev('document.querySelector("[data-metric=sessions]").click()')
  await until('Number(document.querySelector("[data-testid=chart-bar]").getAttribute("height"))<170')
  assert.equal(await ev('getComputedStyle(document.querySelector("[data-testid=chart-bar]")).transitionProperty.includes("height")'),true)
  console.log('✓ Thống kê: số và hình học biểu đồ được cập nhật từ API giả')

  await send('Emulation.setEmulatedMedia',{features:[{name:'prefers-reduced-motion',value:'reduce'}]})
  await until('matchMedia("(prefers-reduced-motion: reduce)").matches')
  assert.equal(await ev('getComputedStyle(document.querySelector("[data-testid=chart-bar]")).animationName'),'none')
  assert.equal(await ev('getComputedStyle(document.querySelector(".pp-motion-stagger > div")).animationName'),'none')
  assert.equal(await ev('document.querySelector("[data-kpi=sessions] [aria-label]").textContent'),'50')
  await send('Emulation.setDeviceMetricsOverride',{width:390,height:844,deviceScaleFactor:1,mobile:true})
  await until('getComputedStyle(document.querySelector(".pp-motion-sidebar")).display==="none"')
  console.log('✓ Chế độ giảm chuyển động và layout mobile')
  assert.deepEqual(exceptions,[])
  console.log('PASS: Admin Motion')
} finally {
  ws?.close()
  chrome?.kill()
  server.close()
  await sleep(200)
  rmSync(work,{recursive:true,force:true})
}
