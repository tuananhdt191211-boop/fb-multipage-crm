// E2E: pixel quảng cáo + đồng ý cookie + mã click + Purchase trên web bán hàng thật (backend thật, web build, Edge headless qua CDP).
//   node scripts/e2e-ad-tracking.mjs [thư-mục-tạm]
// Cần: Docker với container Postgres `fb_crm_postgres` (tạo + xoá database tạm fbcrm_trk_e2e), Go, Node, Microsoft Edge (EDGE_PATH nếu khác mặc định).
// Dựng: go build backend → chạy PORT 18290; vite build web → vite preview cổng 4273; Edge headless điều khiển bằng CDP (WebSocket thuần của Node).
// Pixel Facebook / Google bị chặn ở tầng mạng và thay bằng script rỗng: kiểm tra qua hàng đợi `fbq.queue` và `dataLayer`.
// Biến môi trường: REUSE=1 (dùng máy chủ + web đã chạy, đọc state.json), STACK_ONLY=1 (chỉ dựng rồi chờ), WEB_URL, DEBUG=1 (in lỗi console / mạng), PROBE=<đường-dẫn> (chỉ mở một trang).
import { spawn, execFileSync } from 'node:child_process'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const SP = path.resolve(process.argv[2] || path.join(os.tmpdir(), 'pp-e2e-ad-tracking'))
fs.mkdirSync(SP, { recursive: true })
const REPO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..')
const API = 'http://localhost:18290/api/v1'
const WEB = process.env.WEB_URL || 'http://localhost:4273'
const EDGE = process.env.EDGE_PATH || 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe'
const DB = 'fbcrm_trk_e2e'
const PIXEL = '123456789012'

let fails = 0
const ok = (cond, msg) => {
  console.log((cond ? '  ✓ ' : '  ✗ FAIL: ') + msg)
  if (!cond) fails++
}
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
const procs = []
const kill = () => procs.forEach((p) => { try { p.kill() } catch {} })
process.on('exit', kill)

async function api(method, p, body, token) {
  const r = await fetch(API + p, { method, headers: { 'Content-Type': 'application/json', ...(token ? { Authorization: 'Bearer ' + token } : {}) }, body: body ? JSON.stringify(body) : undefined })
  const text = await r.text()
  let data = {}
  try { data = JSON.parse(text) } catch {}
  if (!r.ok) throw new Error(`${method} ${p} -> ${r.status} ${text.slice(0, 200)}`)
  return data
}

// ------------------------------------------------------------ dựng môi trường
function setup() {
  execFileSync('docker', ['exec', 'fb_crm_postgres', 'psql', '-U', 'fbcrm', '-d', 'postgres', '-c', `DROP DATABASE IF EXISTS ${DB}`, '-c', `CREATE DATABASE ${DB}`], { stdio: 'pipe' })
  execFileSync('go', ['build', '-o', path.join(SP, 'server.exe'), './cmd/server'], { cwd: REPO + '/backend-go', stdio: 'inherit' })
  const env = { ...process.env, PORT: '18290', DATABASE_URL: `postgres://fbcrm:fbcrm_secret_password@localhost:5432/${DB}?sslmode=disable`, JWT_SECRET: 'e2e-secret', FRONTEND_URL: WEB }
  const srv = spawn(path.join(SP, 'server.exe'), [], { cwd: SP, env, stdio: ['ignore', 'pipe', 'pipe'] })
  procs.push(srv)
  srv.stderr.on('data', () => {})
  srv.stdout.on('data', () => {})
}

async function waitServer() {
  for (let i = 0; i < 60; i++) {
    try { const r = await fetch(API + '/storefront/public/tracking?slug=x'); if (r.ok) return } catch {}
    await sleep(500)
  }
  throw new Error('server did not start')
}

function buildWeb() {
  const env = { ...process.env, VITE_API_BASE_URL: API }
  execFileSync('npx', ['vite', 'build', '--outDir', path.join(SP, 'dist'), '--emptyOutDir'], { cwd: REPO + '/web-vue', env, stdio: 'pipe', shell: true })
  const prev = spawn('npx', ['vite', 'preview', '--outDir', path.join(SP, 'dist'), '--port', '4273', '--strictPort'], { cwd: REPO + '/web-vue', env, stdio: 'pipe', shell: true })
  procs.push(prev)
}

async function waitWeb() {
  for (let i = 0; i < 60; i++) {
    try { const r = await fetch(WEB + '/'); if (r.ok) return } catch {}
    await sleep(500)
  }
  throw new Error('web preview did not start')
}

// ------------------------------------------------------------ CDP
class CDP {
  constructor(ws) {
    this.ws = ws; this.id = 0; this.pending = new Map(); this.handlers = []
    ws.addEventListener('message', (m) => {
      const msg = JSON.parse(m.data)
      if (msg.id && this.pending.has(msg.id)) { const { res, rej } = this.pending.get(msg.id); this.pending.delete(msg.id); msg.error ? rej(new Error(msg.error.message)) : res(msg.result) }
      else if (msg.method) for (const h of this.handlers) h(msg.method, msg.params)
    })
  }
  send(method, params = {}) { const id = ++this.id; this.ws.send(JSON.stringify({ id, method, params })); return new Promise((res, rej) => this.pending.set(id, { res, rej })) }
  on(fn) { this.handlers.push(fn) }
}

let edgeN = 0
async function launch(opts = {}) {
  const port = 9340 + ++edgeN
  const profile = path.join(SP, 'edge-profile-' + Date.now() + '-' + edgeN)
  fs.rmSync(profile, { recursive: true, force: true })
  const proc = spawn(EDGE, ['--headless=new', `--remote-debugging-port=${port}`, `--user-data-dir=${profile}`, '--no-first-run', '--disable-gpu', '--window-size=1280,900', 'about:blank'], { stdio: 'ignore' })
  procs.push(proc)
  let target
  for (let i = 0; i < 60 && !target; i++) {
    await sleep(500)
    try { target = (await (await fetch(`http://127.0.0.1:${port}/json/list`)).json()).find((t) => t.type === 'page') } catch {}
  }
  if (!target) throw new Error('no edge page')
  const ws = new WebSocket(target.webSocketDebuggerUrl)
  await new Promise((r) => ws.addEventListener('open', r))
  const cdp = new CDP(ws)
  const st = { external: [], orders: [], tracking: [] }
  cdp.on((m, p) => {
    if (process.env.DEBUG) {
      if (m === 'Runtime.consoleAPICalled') console.log('    [console.' + p.type + ']', (p.args || []).map((a) => a.value ?? a.description ?? '').join(' ').slice(0, 300))
      if (m === 'Runtime.exceptionThrown') console.log('    [exception]', (p.exceptionDetails?.exception?.description || p.exceptionDetails?.text || '').slice(0, 400))
      if (m === 'Network.loadingFailed') console.log('    [net failed]', p.errorText, p.requestId)
      if (m === 'Network.responseReceived' && p.response.status >= 400) console.log('    [http ' + p.response.status + ']', p.response.url)
    }
    if (m === 'Fetch.requestPaused') {
      st.external.push(p.request.url)
      cdp.send('Fetch.fulfillRequest', { requestId: p.requestId, responseCode: 200, responseHeaders: [{ name: 'content-type', value: 'application/javascript' }], body: '' }).catch(() => {})
    }
    if (m === 'Network.requestWillBeSent') {
      const { url, method, postData } = p.request
      if (method === 'POST' && /\/storefront\/public\/orders$/.test(url)) st.orders.push(JSON.parse(postData || '{}'))
      if (/\/storefront\/public\/tracking/.test(url)) st.tracking.push(url)
    }
  })
  await cdp.send('Page.enable'); await cdp.send('Runtime.enable'); await cdp.send('Network.enable')
  await cdp.send('Network.setCacheDisabled', { cacheDisabled: true })
  await cdp.send('Fetch.enable', { patterns: [{ urlPattern: 'https://connect.facebook.net/*' }, { urlPattern: 'https://www.googletagmanager.com/*' }] })
  if (opts.lang) {
    await cdp.send('Emulation.setUserAgentOverride', { userAgent: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/120 Safari/537.36', acceptLanguage: opts.lang })
    await cdp.send('Emulation.setLocaleOverride', { locale: opts.lang })
  }
  if (opts.tz) await cdp.send('Emulation.setTimezoneOverride', { timezoneId: opts.tz })
  const B = {
    st, cdp,
    async goto(url) { await cdp.send('Page.navigate', { url }); await sleep(400) },
    async ev(expr) { const r = await cdp.send('Runtime.evaluate', { expression: expr, awaitPromise: true, returnByValue: true }); if (r.exceptionDetails) throw new Error(r.exceptionDetails.text + ' ' + (r.exceptionDetails.exception?.description || '')); return r.result.value },
    async waitFor(expr, ms = 8000) { const t0 = Date.now(); while (Date.now() - t0 < ms) { try { if (await B.ev(expr)) return true } catch {} await sleep(150) } return false },
    async click(sel) { return B.ev(`(()=>{const e=document.querySelector(${JSON.stringify(sel)}); if(!e) return false; e.click(); return true})()`) },
    fbq() { return B.ev(`(window.fbq && window.fbq.queue ? window.fbq.queue.map(a=>Array.from(a)) : null)`) },
    close() { try { ws.close() } catch {} try { proc.kill() } catch {} }
  }
  return B
}

const isFb = (u) => /connect\.facebook\.net/.test(u)
const isGtm = (u) => /googletagmanager\.com/.test(u)

async function fillCheckoutAndSubmit(B, slug) {
  await B.goto(`${WEB}/s/${slug}/checkout`)
  ok(await B.waitFor(`!!document.querySelector('input[autocomplete="name"]')`), 'trang thanh toán hiện form')
  await B.ev(`(()=>{const set=(sel,v)=>{const e=document.querySelector(sel); const proto=e.tagName==='TEXTAREA'?HTMLTextAreaElement.prototype:HTMLInputElement.prototype; Object.getOwnPropertyDescriptor(proto,'value').set.call(e,v); e.dispatchEvent(new Event('input',{bubbles:true}))};
    set('input[autocomplete="name"]','Nguyen Van An'); set('input[autocomplete="tel"]','0912345678'); set('textarea[autocomplete="street-address"]','1 Duong A, Quan 1'); set('input[autocomplete="email"]','an@example.com'); return true})()`)
  await sleep(200)
  await B.click('form button[type=submit]')
}

async function addToCart(B, slug, pid) {
  await B.goto(`${WEB}/s/${slug}/p/${pid}`)
  ok(await B.waitFor(`!!document.querySelector('[data-testid="add-to-cart"]')`), 'trang sản phẩm có nút thêm giỏ')
  await B.click('[data-testid="add-to-cart"]')
  await sleep(500)
}

// ------------------------------------------------------------ chạy
let token, siteId, slug, pid
if (process.env.REUSE) {
  // máy chủ + web đã chạy sẵn (STACK_ONLY=1 ở một tiến trình khác): chỉ chạy các kịch bản trình duyệt
  ;({ token, siteId, slug, pid } = JSON.parse(fs.readFileSync(path.join(SP, 'state.json'), 'utf8')))
} else {
  setup()
  await waitServer()
  const reg = await api('POST', '/auth/register', { full_name: 'E2E', email: 'e2e-trk@example.com', password: 'secret123' })
  token = reg.token
  const sres = await api('POST', '/storefront/sites', { site_title: 'Shop E2E', slug: 'e2e-shop' }, token)
  const site = sres.site || sres
  siteId = site.id
  slug = site.slug || 'e2e-shop'
  const prod = await api('POST', `/storefront/sites/${siteId}/products`, { name: 'Ao E2E', price: 150000, stock: -1, is_active: true }, token)
  pid = (prod.product || prod).id
  await api('POST', `/storefront/sites/${siteId}/publish`, {}, token)
  console.log(`site ${siteId} slug ${slug} product ${pid}`)
  buildWeb()
  await waitWeb()
  fs.writeFileSync(path.join(SP, 'state.json'), JSON.stringify({ token, siteId, slug, pid }))
  if (process.env.STACK_ONLY) {
    console.log('STACK READY')
    await new Promise(() => {})
  }
}
const setConsent = (mode, extra = {}) => api('PUT', `/storefront/sites/${siteId}/tracking`, { meta_pixel_id: PIXEL, ga4_id: 'G-ABC123XYZ9', gads_id: 'AW-111222333', gads_label: 'AbCdEf_123', consent_mode: mode, ...extra }, token)

if (process.env.PROBE) {
  // chỉ mở một địa chỉ và in lỗi console / mạng, để chẩn đoán
  const P = await launch()
  await P.goto(WEB + '/' + process.env.PROBE.replace(/^\/+/, ''))
  await sleep(4000)
  console.log('title:', await P.ev('document.title'), '| body text:', (await P.ev('document.body.innerText')).slice(0, 200).replace(/\n/g, ' / '))
  P.close()
  process.exit(0)
}

// ---- A: luôn hỏi + đồng ý
console.log('\n[A] consent_mode=always, khách đồng ý, đi hết luồng mua hàng')
await setConsent('always')
let B = await launch()
await B.goto(`${WEB}/s/${slug}?fbclid=FBCLID123&gclid=GCLID456`)
ok(await B.waitFor(`!!document.querySelector('[data-testid="cookie-banner"]')`), 'banner đồng ý hiện')
await sleep(800)
ok((await B.ev(`typeof window.fbq`)) === 'undefined', 'chưa đồng ý: chưa có fbq')
ok(!B.st.external.some(isFb) && !B.st.external.some(isGtm), 'chưa đồng ý: không tải script Facebook / Google')
await B.click('[data-testid="cookie-accept"]')
ok(await B.waitFor(`typeof window.fbq === 'function'`), 'đồng ý xong: nạp fbq')
await sleep(500)
let q = await B.fbq()
ok(q?.some((a) => a[0] === 'init' && a[1] === PIXEL), 'fbq init đúng Pixel ID')
ok(q?.some((a) => a[0] === 'track' && a[1] === 'PageView'), 'PageView đầu tiên được bắn sau khi đồng ý (không mất sự kiện chờ)')
ok(B.st.external.some(isFb) && B.st.external.some((u) => /gtag\/js\?id=G-ABC123XYZ9/.test(u)), 'đã tải fbevents.js và gtag.js (GA4)')
ok(await B.ev(`!!window.dataLayer && window.dataLayer.some(a=>a[0]==='config'&&a[1]==='G-ABC123XYZ9') && window.dataLayer.some(a=>a[0]==='config'&&a[1]==='AW-111222333')`), 'gtag config GA4 + Google Ads')
ok((await B.ev(`localStorage.getItem('pp_consent_${slug}')`)) === 'granted', 'lưu lựa chọn đồng ý')
ok(!!(await B.ev(`localStorage.getItem('pp_clk_${slug}')`)), 'mã click (fbclid / gclid) được lưu sau khi đồng ý')

await B.goto(`${WEB}/s/${slug}/p/${pid}`)
ok(await B.waitFor(`typeof window.fbq === 'function'`), 'tải lại trang: đã đồng ý nên nạp pixel luôn, không hỏi lại')
ok(!(await B.ev(`!!document.querySelector('[data-testid="cookie-banner"]')`)), 'không hiện banner lần hai')
await sleep(1200)
q = await B.fbq()
const vc = q?.find((a) => a[0] === 'track' && a[1] === 'ViewContent')
ok(!!vc && vc[2].content_ids?.[0] === String(pid), 'ViewContent với content_ids = id sản phẩm')
await B.click('[data-testid="add-to-cart"]')
await sleep(700)
q = await B.fbq()
const atc = q?.find((a) => a[0] === 'track' && a[1] === 'AddToCart')
ok(!!atc && atc[2].value === 150000 && atc[2].currency === 'VND', 'AddToCart với value 150000 VND')

await fillCheckoutAndSubmit(B, slug)
ok(await B.waitFor(`/\\/order\\//.test(location.pathname)`, 12000), 'đặt hàng xong chuyển sang trang cảm ơn')
const order = B.st.orders[0] || {}
const attr = order.attr || {}
ok(attr.consent === true, 'đơn gửi kèm consent=true')
ok(/^fb\.1\.\d+\.FBCLID123$/.test(attr.fbc || ''), `fbc dựng từ fbclid trên URL (${attr.fbc})`)
ok(attr.gclid === 'GCLID456', 'gclid được gửi kèm đơn')
ok(typeof attr.url === 'string' && /\/checkout$/.test(attr.url) && !attr.url.includes('?'), 'url trang thanh toán (đã bỏ tham số)')
ok(await B.waitFor(`window.fbq && window.fbq.queue.some(a=>a[0]==='track'&&a[1]==='Purchase')`, 8000), 'trang cảm ơn bắn Purchase')
q = await B.fbq()
const pu = q.find((a) => a[0] === 'track' && a[1] === 'Purchase')
const code = location_code(await B.ev('location.pathname'))
ok(pu && pu[2].value === 150000 && pu[2].currency === 'VND' && pu[2].order_id === code, `Purchase đúng giá trị + mã đơn (${code})`)
ok(pu && pu[3] && pu[3].eventID === 'purchase_' + code, 'Purchase có eventID = purchase_<mã đơn> (để Meta loại trùng với máy chủ)')
ok(await B.ev(`window.dataLayer.some(a=>a[0]==='event'&&a[1]==='purchase'&&a[2].transaction_id==='${code}')`), 'GA4 purchase với transaction_id')
ok(await B.ev(`window.dataLayer.some(a=>a[0]==='event'&&a[1]==='conversion'&&a[2].send_to==='AW-111222333/AbCdEf_123'&&a[2].transaction_id==='${code}')`), 'Google Ads conversion đúng nhãn')
const countBefore = (await B.fbq()).filter((a) => a[1] === 'Purchase').length
ok(countBefore === 1, 'chỉ bắn Purchase đúng 1 lần')
await B.goto(WEB + (await B.ev('location.pathname')) + (await B.ev('location.search')))
ok(await B.waitFor(`typeof window.fbq === 'function'`), 'mở lại trang cảm ơn: pixel nạp lại')
await sleep(1500)
ok(!(await B.fbq()).some((a) => a[1] === 'Purchase'), 'mở lại / tải lại trang cảm ơn KHÔNG bắn Purchase lần hai')
B.close()

// ---- B: từ chối
console.log('\n[B] consent_mode=always, khách từ chối')
await setConsent('always')
B = await launch()
await B.goto(`${WEB}/s/${slug}?fbclid=NOPE999`)
ok(await B.waitFor(`!!document.querySelector('[data-testid="cookie-banner"]')`), 'banner hiện')
await B.click('[data-testid="cookie-decline"]')
await addToCart(B, slug, pid)
await sleep(1500)
ok((await B.ev(`typeof window.fbq`)) === 'undefined' && !B.st.external.some(isFb) && !B.st.external.some(isGtm), 'từ chối: không nạp script Facebook / Google')
ok((await B.ev(`localStorage.getItem('pp_consent_${slug}')`)) === 'denied', 'lưu lựa chọn từ chối')
ok(!(await B.ev(`Object.keys(localStorage).some(k=>k.startsWith('pp_clk_'))`)), 'từ chối: không lưu mã click')
await fillCheckoutAndSubmit(B, slug)
ok(await B.waitFor(`/\\/order\\//.test(location.pathname)`, 12000), 'vẫn đặt hàng được bình thường')
const a2 = (B.st.orders[0] || {}).attr || {}
ok(a2.consent === false && !a2.fbc && !a2.gclid, `đơn chỉ báo consent=false, không kèm mã click (${JSON.stringify(a2)})`)
await sleep(1000)
ok((await B.ev(`typeof window.fbq`)) === 'undefined', 'trang cảm ơn không bắn pixel khi đã từ chối')
B.close()

// ---- C: không hỏi (bán trong nước)
console.log('\n[C] consent_mode=off')
await setConsent('off')
B = await launch()
await B.goto(`${WEB}/s/${slug}`)
ok(await B.waitFor(`typeof window.fbq === 'function'`), 'nạp pixel ngay, không cần đồng ý')
ok(!(await B.ev(`!!document.querySelector('[data-testid="cookie-banner"]')`)), 'không hiện banner')
await sleep(800)
ok((await B.fbq())?.some((a) => a[1] === 'PageView'), 'PageView được bắn')
B.close()

// ---- D: tự động theo nước
console.log('\n[D] consent_mode=auto')
await setConsent('auto')
B = await launch({ lang: 'fr-FR', tz: 'Europe/Paris' })
await B.goto(`${WEB}/s/${slug}`)
ok(await B.waitFor(`!!document.querySelector('[data-testid="cookie-banner"]')`), 'khách ở Pháp: hiện banner')
ok((await B.ev(`typeof window.fbq`)) === 'undefined', 'khách ở Pháp: chưa nạp pixel khi chưa đồng ý')
B.close()
B = await launch({ lang: 'vi-VN', tz: 'Asia/Ho_Chi_Minh' })
await B.goto(`${WEB}/s/${slug}`)
ok(await B.waitFor(`typeof window.fbq === 'function'`), 'khách ở Việt Nam: nạp pixel luôn')
ok(!(await B.ev(`!!document.querySelector('[data-testid="cookie-banner"]')`)), 'khách ở Việt Nam: không hiện banner')
B.close()

// ---- E: chủ shop đang đăng nhập không bắn pixel
console.log('\n[E] chủ shop đăng nhập trên cùng trình duyệt')
await setConsent('off')
B = await launch()
await B.goto(`${WEB}/login`)
await B.ev(`localStorage.setItem('access_token','x')`)
await B.goto(`${WEB}/s/${slug}`)
await sleep(2000)
ok((await B.ev(`typeof window.fbq`)) === 'undefined' && !B.st.external.some(isFb), 'đang đăng nhập quản trị: không bắn pixel')
B.close()

function location_code(p) { return (p.match(/\/order\/([^/?]+)/) || [])[1] || '' }

console.log(fails ? `\n${fails} FAILED` : '\nALL PASSED')
kill()
process.exit(fails ? 1 : 0)
