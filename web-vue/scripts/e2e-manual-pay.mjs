// E2E: thanh toán Zelle / Venmo / Check (backend thật, web build thật, Edge headless điều khiển bằng CDP).
//   node scripts/e2e-manual-pay.mjs [thư-mục-tạm]
// Cần: Docker với container Postgres `fb_crm_postgres` (tạo + xoá database tạm fbcrm_mp_e2e), Go, Node, Microsoft Edge (EDGE_PATH nếu khác mặc định).
// Dựng: go build backend → PORT 18292; vite build web → vite preview cổng 4275; Edge headless điều khiển bằng WebSocket thuần của Node.
// Kiểm tra: khách Mỹ (tiếng Anh, USD) thấy QR + tài khoản + số USD; bắt buộc nhập tên + gửi ảnh (Check: đủ 2 mặt) mới đặt được;
// đổi cách thanh toán thì ảnh cũ bị bỏ; chủ shop xem ảnh riêng tư, xác nhận đã nhận tiền, đổi tài khoản nhận tiền.
// Biến môi trường: DEBUG=1 (in lỗi console / mạng), KEEP=1 (không xoá database tạm khi xong),
//   SHOT=1 (dùng ảnh QR / check mẫu cỡ thật và chụp màn hình trang thanh toán ra thư mục tạm: shot-*.png, để xem giao diện bằng mắt).
import { spawn, execFileSync } from 'node:child_process'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import zlib from 'node:zlib'
import { fileURLToPath } from 'node:url'

const SP = path.resolve(process.argv[2] || path.join(os.tmpdir(), 'pp-e2e-manual-pay'))
fs.mkdirSync(SP, { recursive: true })
const REPO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..')
const API = 'http://localhost:18292/api/v1'
const WEB = 'http://localhost:4275'
const EDGE = process.env.EDGE_PATH || 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe'
const DB = 'fbcrm_mp_e2e'
const SLUG = 'mp-shop'
const ZELLE = 'Shop LLC' // tên tài khoản (Zelle / Check dùng chung tên này)
const ZELLE_CONTACT = 'pay@shop.example' // số điện thoại hoặc Gmail Zelle
const PNG_B64 = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=='

let fails = 0
const ok = (cond, msg) => {
  console.log((cond ? '  ✓ ' : '  ✗ FAIL: ') + msg)
  if (!cond) fails++
}
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
const procs = []
// Tắt cả cây tiến trình: `npx vite preview` chạy qua cmd.exe nên p.kill() một mình để sót server preview (giữ cổng, phục vụ bản build cũ ở lần chạy sau)
const kill = () => procs.forEach((p) => {
  try {
    if (process.platform === 'win32' && p.pid) execFileSync('taskkill', ['/pid', String(p.pid), '/T', '/F'], { stdio: 'ignore' })
    else p.kill()
  } catch {}
})
process.on('exit', kill)

async function api(method, p, body, token) {
  const r = await fetch(API + p, { method, headers: { 'Content-Type': 'application/json', ...(token ? { Authorization: 'Bearer ' + token } : {}) }, body: body ? JSON.stringify(body) : undefined })
  const text = await r.text()
  let data = {}
  try { data = JSON.parse(text) } catch {}
  if (!r.ok) throw new Error(`${method} ${p} -> ${r.status} ${text.slice(0, 300)}`)
  return data
}

// ------------------------------------------------------------ dựng môi trường
function setup() {
  execFileSync('docker', ['exec', 'fb_crm_postgres', 'psql', '-U', 'fbcrm', '-d', 'postgres', '-c', `DROP DATABASE IF EXISTS ${DB}`, '-c', `CREATE DATABASE ${DB}`], { stdio: 'pipe' })
  execFileSync('go', ['build', '-o', path.join(SP, 'server.exe'), './cmd/server'], { cwd: REPO + '/backend-go', stdio: 'inherit' })
  const env = { ...process.env, PORT: '18292', DATABASE_URL: `postgres://fbcrm:fbcrm_secret_password@localhost:5432/${DB}?sslmode=disable`, JWT_SECRET: 'e2e-secret', FRONTEND_URL: WEB }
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
  procs.push(spawn('npx', ['vite', 'preview', '--outDir', path.join(SP, 'dist'), '--port', '4275', '--strictPort'], { cwd: REPO + '/web-vue', env, stdio: 'pipe', shell: true }))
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

// Tỉ giá giả cho trình duyệt (1 VND = 0.00004 USD → 250.000đ = $10.00) để không phụ thuộc mạng
const FAKE_RATES = JSON.stringify({ rates: { USD: 0.00004, VND: 1 }, updated_at: '2026-01-01T00:00:00Z' })

let edgeN = 0
async function launch(opts = {}) {
  const port = 9360 + ++edgeN
  const profile = path.join(SP, 'edge-profile-' + Date.now() + '-' + edgeN)
  fs.rmSync(profile, { recursive: true, force: true })
  const proc = spawn(EDGE, ['--headless=new', `--remote-debugging-port=${port}`, `--user-data-dir=${profile}`, '--no-first-run', '--disable-gpu', '--window-size=1280,1000', 'about:blank'], { stdio: 'ignore' })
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
  const st = { orders: [], proofs: [], errors: [] }
  cdp.on((m, p) => {
    if (m === 'Runtime.exceptionThrown') st.errors.push((p.exceptionDetails?.exception?.description || p.exceptionDetails?.text || '').slice(0, 300))
    if (process.env.DEBUG) {
      if (m === 'Runtime.consoleAPICalled') console.log('    [console.' + p.type + ']', (p.args || []).map((a) => a.value ?? a.description ?? '').join(' ').slice(0, 300))
      if (m === 'Network.responseReceived' && p.response.status >= 400) console.log('    [http ' + p.response.status + ']', p.response.url)
    }
    if (m === 'Fetch.requestPaused') {
      cdp.send('Fetch.fulfillRequest', { requestId: p.requestId, responseCode: 200, responseHeaders: [{ name: 'content-type', value: 'application/json' }, { name: 'access-control-allow-origin', value: '*' }], body: Buffer.from(FAKE_RATES).toString('base64') }).catch(() => {})
    }
    if (m === 'Network.requestWillBeSent') {
      const { url, method, postData } = p.request
      if (method === 'POST' && /\/storefront\/public\/orders$/.test(url)) st.orders.push(JSON.parse(postData || '{}'))
      if (method === 'POST' && /\/storefront\/public\/payment-proofs$/.test(url)) st.proofs.push(url)
    }
  })
  await cdp.send('Page.enable'); await cdp.send('Runtime.enable'); await cdp.send('Network.enable'); await cdp.send('DOM.enable')
  await cdp.send('Network.setCacheDisabled', { cacheDisabled: true })
  await cdp.send('Fetch.enable', { patterns: [{ urlPattern: '*/storefront/public/rates*' }] })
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
    async set(sel, v) { return B.ev(`(()=>{const e=document.querySelector(${JSON.stringify(sel)}); if(!e) return false; const proto=e.tagName==='TEXTAREA'?HTMLTextAreaElement.prototype:HTMLInputElement.prototype; Object.getOwnPropertyDescriptor(proto,'value').set.call(e,${JSON.stringify(v)}); e.dispatchEvent(new Event('input',{bubbles:true})); return true})()`) },
    text(sel) { return B.ev(`(document.querySelector(${JSON.stringify(sel)})||{}).innerText || ''`) },
    has(sel) { return B.ev(`!!document.querySelector(${JSON.stringify(sel)})`) },
    body() { return B.ev('document.body.innerText') },
    // chụp màn hình cả trang (SHOT=1); mobile = giả lập màn hình điện thoại
    async shot(name, mobile = false) {
      if (!process.env.SHOT) return
      await cdp.send('Emulation.setDeviceMetricsOverride', mobile ? { width: 390, height: 844, deviceScaleFactor: 2, mobile: true } : { width: 1280, height: 1000, deviceScaleFactor: 1, mobile: false })
      await sleep(500)
      const r = await cdp.send('Page.captureScreenshot', { format: 'png', captureBeyondViewport: true })
      fs.writeFileSync(path.join(SP, name), Buffer.from(r.data, 'base64'))
      await cdp.send('Emulation.clearDeviceMetricsOverride')
    },
    // chọn file cho <input type=file> như người dùng chọn từ máy
    async upload(sel, file) {
      const { root } = await cdp.send('DOM.getDocument', { depth: 0 })
      const { nodeId } = await cdp.send('DOM.querySelector', { nodeId: root.nodeId, selector: sel })
      if (!nodeId) throw new Error('không thấy ' + sel)
      await cdp.send('DOM.setFileInputFiles', { files: [file], nodeId })
    },
    close() { try { ws.close() } catch {} try { proc.kill() } catch {} }
  }
  return B
}

// ------------------------------------------------------------ các bước dùng chung
async function addToCartAndOpenCheckout(B, pid) {
  await B.goto(`${WEB}/s/${SLUG}/p/${pid}`)
  ok(await B.waitFor(`!!document.querySelector('[data-testid="add-to-cart"]')`), 'trang sản phẩm có nút thêm giỏ')
  await B.click('[data-testid="add-to-cart"]')
  await sleep(500)
  await B.goto(`${WEB}/s/${SLUG}/checkout`)
  ok(await B.waitFor(`!!document.querySelector('input[autocomplete="name"]')`), 'trang thanh toán hiện form')
}
async function fillCustomer(B, name = 'Jane Doe') {
  await B.set('input[autocomplete="name"]', name)
  await B.set('input[autocomplete="tel"]', '+1 (415) 555-1234')
  await B.set('textarea[autocomplete="street-address"]', '1 Main St, Austin TX 78701')
  await B.set('input[autocomplete="email"]', 'jane@example.com')
  await sleep(150)
}

// ------------------------------------------------------------ dựng dữ liệu
// PNG xám tự dựng (ô vuông + viền) để chụp màn hình có ảnh cỡ thật
function genPng(w, h) {
  const crcTable = Array.from({ length: 256 }, (_, n) => { let c = n; for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1; return c >>> 0 })
  const crc = (buf) => { let c = 0xffffffff; for (const b of buf) c = crcTable[(c ^ b) & 0xff] ^ (c >>> 8); return (c ^ 0xffffffff) >>> 0 }
  const chunk = (type, data) => { const len = Buffer.alloc(4); len.writeUInt32BE(data.length); const td = Buffer.concat([Buffer.from(type), data]); const c = Buffer.alloc(4); c.writeUInt32BE(crc(td)); return Buffer.concat([len, td, c]) }
  const ihdr = Buffer.alloc(13); ihdr.writeUInt32BE(w, 0); ihdr.writeUInt32BE(h, 4); ihdr[8] = 8; ihdr[9] = 0
  const raw = Buffer.alloc((w + 1) * h)
  for (let y = 0; y < h; y++) for (let x = 0; x < w; x++) raw[y * (w + 1) + 1 + x] = x < 6 || y < 6 || x >= w - 6 || y >= h - 6 ? 0 : ((x >> 5) + (y >> 5)) & 1 ? 40 : 235
  return Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk('IHDR', ihdr), chunk('IDAT', zlib.deflateSync(raw)), chunk('IEND', Buffer.alloc(0))])
}
const png = Buffer.from(PNG_B64, 'base64')
const qrPng = process.env.SHOT ? genPng(600, 600) : png
const checkPng = process.env.SHOT ? genPng(800, 360) : png
const PNG_PATH = path.join(SP, 'proof.png')
fs.writeFileSync(PNG_PATH, png)

setup()
await waitServer()
const reg = await api('POST', '/auth/register', { full_name: 'E2E', email: 'e2e-mp@example.com', password: 'secret123' })
const token = reg.token
const sres = await api('POST', '/storefront/sites', { site_title: 'Shop MP', slug: SLUG }, token)
const siteId = (sres.site || sres).id
const prod = await api('POST', `/storefront/sites/${siteId}/products`, { name: 'Ao E2E', price: 250000, stock: 5, is_active: true }, token)
const pid = (prod.product || prod).id
// ảnh QR: tải lên thư viện ảnh của shop như chủ shop làm
async function uploadMedia(name) {
  const fd = new FormData()
  fd.append('file', new Blob([name.startsWith('check') ? checkPng : qrPng], { type: 'image/png' }), name)
  const up = await fetch(`${API}/storefront/sites/${siteId}/media`, { method: 'POST', headers: { Authorization: 'Bearer ' + token }, body: fd })
  return (await up.json()).media.url
}
const qrUrl = await uploadMedia('qr.png')
const sampleFront = await uploadMedia('check-front.png') // 2 ảnh check mẫu
const sampleBack = await uploadMedia('check-back.png')
await api('PUT', `/storefront/sites/${siteId}/payment-settings`, {
  cod_enabled: false,
  zelle_enabled: true, zelle_account: ZELLE, zelle_contact: ZELLE_CONTACT, zelle_qr_url: qrUrl, zelle_note: 'Put the order number in the memo',
  venmo_enabled: true, venmo_account: '@shop-llc',
  check_enabled: true, check_account: 'Shop LLC', check_sample_front_url: sampleFront, check_sample_back_url: sampleBack
}, token)
// thị trường Mỹ (tiếng Anh + USD) là mặc định
await api('PUT', `/storefront/sites/${siteId}/draft`, { draft_i18n_json: JSON.stringify({ markets: ['us'], default: 'us', tr: {} }) }, token)
await api('POST', `/storefront/sites/${siteId}/publish`, {}, token)
console.log(`site ${siteId} slug ${SLUG} product ${pid}`)
buildWeb()
await waitWeb()

// ---- A: khách Mỹ trả bằng Zelle
console.log('\n[A] khách Mỹ thanh toán bằng Zelle')
let B = await launch({ lang: 'en-US', tz: 'America/Chicago' })
await addToCartAndOpenCheckout(B, pid)
ok((await B.ev('document.documentElement.lang')) === 'en', 'giao diện tiếng Anh theo thị trường Mỹ')
ok((await B.has('[data-testid="pay-zelle"]')) && (await B.has('[data-testid="pay-venmo"]')) && (await B.has('[data-testid="pay-check"]')), 'có đủ 3 lựa chọn Zelle / Venmo / Check')
ok(!(await B.body()).includes('Cash on delivery'), 'COD đã tắt thì không hiện')
ok(await B.waitFor(`!!document.querySelector('[data-testid="manual-pay"]')`), 'mặc định chọn Zelle: hiện khung hướng dẫn chuyển tiền')
ok(await B.waitFor(`(document.querySelector('[data-testid="manual-amount"]')||{}).innerText === '$10.00'`), 'số tiền phải chuyển hiện bằng USD ($10.00)')
ok(await B.waitFor(`(document.querySelector('[data-testid="manual-qr"]')||{}).naturalWidth > 0`), 'ảnh QR của shop hiện ra')
const qrW = await B.ev(`document.querySelector('[data-testid="manual-qr"]').getBoundingClientRect().width`)
ok(qrW >= 400, `ảnh QR hiện to (rộng từ 400px trở lên trên máy tính; đo được ${Math.round(qrW)}px, cửa sổ ${await B.ev('innerWidth')}px)`)
ok((await B.ev(`document.querySelector('[data-testid="manual-qr"]').getBoundingClientRect().top < document.querySelector('[data-testid="manual-account"]').getBoundingClientRect().top`)), 'ảnh QR nằm trên thông tin tài khoản')
ok(!(await B.has('[data-testid="check-samples"]')), 'Zelle không có khối check mẫu')
ok(!(await B.has('[data-testid="image-zoom"]')), 'chưa bấm thì chưa mở khung phóng to')
await B.click('[data-testid="manual-qr-btn"]')
ok(await B.waitFor(`!!document.querySelector('[data-testid="image-zoom"] img')`), 'bấm vào ảnh QR: mở khung xem ảnh phóng to')
ok((await B.ev(`document.body.style.overflow`)) === 'hidden', 'đang phóng to: trang phía sau không cuộn')
await B.ev(`window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))`)
ok(await B.waitFor(`!document.querySelector('[data-testid="image-zoom"]')`), 'nhấn Esc: đóng khung phóng to')
ok((await B.ev(`document.body.style.overflow`)) === '', 'đóng xong: trang cuộn lại được')
await B.click('[data-testid="manual-qr-btn"]')
await B.waitFor(`!!document.querySelector('[data-testid="image-zoom"]')`)
await B.click('[data-testid="image-zoom-close"]')
ok(await B.waitFor(`!document.querySelector('[data-testid="image-zoom"]')`), 'bấm nút X: đóng khung phóng to')
await B.shot('shot-zelle-desktop.png')
await B.shot('shot-zelle-mobile.png', true)
await B.click('[data-testid="manual-qr-btn"]')
await B.waitFor(`!!document.querySelector('[data-testid="image-zoom"]')`)
await B.shot('shot-zelle-zoom.png')
await B.click('[data-testid="image-zoom-close"]')
ok((await B.text('[data-testid="manual-account"]')) === ZELLE, 'Zelle: hiện đúng tên tài khoản của shop')
ok((await B.text('[data-testid="manual-contact"]')) === ZELLE_CONTACT, 'Zelle: hiện số điện thoại / Gmail để khách nhập vào Zelle')
// (nhãn hiện bằng CSS uppercase nên innerText trả chữ in hoa: so sánh không phân biệt hoa thường)
const bodyA = (await B.body()).toLowerCase()
ok(bodyA.includes('account name') && bodyA.includes('zelle phone number or email'), 'hai dòng có nhãn "Account name" và "Zelle phone number or email"')
ok((await B.body()).includes('Put the order number in the memo'), 'hiện lời nhắn của shop')
ok((await B.body()).includes('Name on your Zelle account'), 'có ô nhập tên Zelle của khách')

await fillCustomer(B)
await B.click('[data-testid="place-order"]')
await sleep(400)
ok(B.st.orders.length === 0, 'chưa nhập tên Zelle: trình duyệt chặn, chưa gửi đơn')
await B.set('[data-testid="payer-name"]', 'Jane Doe')
await B.click('[data-testid="place-order"]')
ok(await B.waitFor(`document.body.innerText.includes('Please upload a screenshot of the successful payment')`), 'có tên nhưng chưa có ảnh: báo cần ảnh chuyển khoản')
ok(B.st.orders.length === 0, 'chưa có ảnh: chưa gửi đơn')

await B.upload('[data-testid="proof-input-proof"]', PNG_PATH)
ok(await B.waitFor(`!!document.querySelector('[data-testid="proof-preview-proof"]')`), 'chọn ảnh: tải lên xong và hiện ảnh xem trước')
ok(B.st.proofs.length === 1, 'ảnh được tải lên máy chủ (1 lần)')
await B.click('[data-testid="place-order"]')
ok(await B.waitFor(`/\\/order\\//.test(location.pathname)`, 12000), 'đủ tên + ảnh: đặt hàng xong, chuyển sang trang đơn hàng')
const o1 = B.st.orders[0] || {}
ok(o1.payment_method === 'zelle' && o1.payer_name === 'Jane Doe' && Array.isArray(o1.proof_refs) && o1.proof_refs.length === 1, `đơn gửi kèm tên + 1 mã ảnh (${JSON.stringify({ m: o1.payment_method, n: o1.payer_name, r: (o1.proof_refs || []).length })})`)
ok(o1.phone === '+1 (415) 555-1234', 'số điện thoại kiểu Mỹ được nhận')
ok(await B.waitFor(`!!document.querySelector('[data-testid="manual-received"]')`), 'trang đơn: báo đã nhận ảnh, chờ shop xác nhận')
ok((await B.text('[data-testid="order-payer"]')) === 'Jane Doe', 'trang đơn hiện tên trên giao dịch')
ok((await B.text('[data-testid="thanks-title"]')).includes('Waiting for payment confirmation'), 'tiêu đề: đang chờ xác nhận thanh toán')
ok(!(await B.body()).includes('Pay again'), 'không có nút "Pay again" cho thanh toán thủ công')
ok(B.st.errors.length === 0, 'không có lỗi JavaScript: ' + B.st.errors.join(' | '))
B.close()

// ---- B: Check phải đủ 2 mặt
console.log('\n[B] khách ký Check: bắt buộc ảnh 2 mặt')
B = await launch({ lang: 'en-US', tz: 'America/Chicago' })
await addToCartAndOpenCheckout(B, pid)
await B.click('[data-testid="pay-check"] input')
ok(await B.waitFor(`!!document.querySelector('[data-testid="proof-input-front"]') && !!document.querySelector('[data-testid="proof-input-back"]')`), 'chọn Check: có 2 ô ảnh (mặt trước, mặt sau)')
ok((await B.text('[data-testid="manual-account"]')) === 'Shop LLC' && (await B.body()).toLowerCase().includes('make the check payable to'),'hiện tên tài khoản nhận check ("Make the check payable to")')
ok(!(await B.has('[data-testid="manual-contact"]')), 'Check không có dòng số điện thoại / Gmail')
ok(await B.waitFor(`(document.querySelector('[data-testid="check-sample-front"] img')||{}).naturalWidth > 0 && (document.querySelector('[data-testid="check-sample-back"] img')||{}).naturalWidth > 0`), 'Check: hiện 2 ảnh check mẫu (mặt trước + mặt sau)')
const bodyB = (await B.body()).toLowerCase()
ok(bodyB.includes('front (sample)') && bodyB.includes('back (sample)'), 'ảnh mẫu có chú thích "Front (sample)" / "Back (sample)"')
const sampleW = await B.ev(`document.querySelector('[data-testid="check-sample-front"] img').getBoundingClientRect().width`)
ok(sampleW >= 500, `ảnh check mẫu hiện to (rộng từ 500px trở lên trên máy tính; đo được ${Math.round(sampleW)}px)`)
await B.click('[data-testid="check-sample-back"]')
ok(await B.waitFor(`!!document.querySelector('[data-testid="image-zoom"] img')`), 'bấm ảnh check mẫu: phóng to')
await B.click('[data-testid="image-zoom"]') // bấm ra ngoài ảnh (nền tối)
ok(await B.waitFor(`!document.querySelector('[data-testid="image-zoom"]')`), 'bấm nền: đóng khung phóng to')
await B.shot('shot-check-desktop.png')
await B.shot('shot-check-mobile.png', true)
ok((await B.body()).includes('Name printed on your check'), 'có ô nhập tên in trên check')
await fillCustomer(B, 'John Check')
await B.set('[data-testid="payer-name"]', 'John Check')
await B.upload('[data-testid="proof-input-front"]', PNG_PATH)
ok(await B.waitFor(`!!document.querySelector('[data-testid="proof-preview-front"]')`), 'đã có ảnh mặt trước')
await B.click('[data-testid="place-order"]')
ok(await B.waitFor(`document.body.innerText.includes('front and back')`), 'mới có mặt trước: báo cần cả mặt sau')
ok(B.st.orders.length === 0, 'thiếu mặt sau: chưa gửi đơn')
await B.upload('[data-testid="proof-input-back"]', PNG_PATH)
ok(await B.waitFor(`!!document.querySelector('[data-testid="proof-preview-back"]')`), 'đã có ảnh mặt sau')
await B.click('[data-testid="place-order"]')
ok(await B.waitFor(`/\\/order\\//.test(location.pathname)`, 12000), 'đủ 2 mặt: đặt hàng xong')
const o2 = B.st.orders[0] || {}
ok(o2.payment_method === 'check' && o2.payer_name === 'John Check' && (o2.proof_refs || []).length === 2, 'đơn Check gửi kèm tên + 2 mã ảnh')
ok(B.st.errors.length === 0, 'không có lỗi JavaScript: ' + B.st.errors.join(' | '))
B.close()

// ---- C: đổi cách thanh toán thì bỏ ảnh cũ
console.log('\n[C] đổi giữa Zelle / Venmo: ảnh cũ bị bỏ')
B = await launch({ lang: 'en-US', tz: 'America/Chicago' })
await addToCartAndOpenCheckout(B, pid)
await B.waitFor(`!!document.querySelector('[data-testid="proof-input-proof"]')`)
await B.upload('[data-testid="proof-input-proof"]', PNG_PATH)
ok(await B.waitFor(`!!document.querySelector('[data-testid="proof-preview-proof"]')`), 'Zelle: đã có ảnh')
await B.click('[data-testid="pay-venmo"] input')
ok(await B.waitFor(`!!document.querySelector('[data-testid="proof-input-proof"]') && !document.querySelector('[data-testid="proof-preview-proof"]')`), 'chuyển sang Venmo: ảnh Zelle không còn, phải gửi ảnh Venmo')
ok((await B.text('[data-testid="manual-account"]')) === '@shop-llc' && !(await B.has('[data-testid="manual-contact"]')), 'hiện tên tài khoản Venmo (không có dòng số điện thoại / Gmail)')
ok((await B.has('[data-testid="manual-qr"]')) === false, 'Venmo chưa có QR thì không hiện khung QR')
B.close()

// ---- D: chủ shop xem ảnh, xác nhận, đổi tài khoản
console.log('\n[D] chủ shop xem ảnh minh chứng và xác nhận đã nhận tiền')
B = await launch()
await B.goto(`${WEB}/login`)
await B.ev(`localStorage.setItem('access_token', ${JSON.stringify(token)})`)
await B.goto(`${WEB}/sites/${siteId}/orders`)
ok(await B.waitFor(`document.querySelectorAll('tbody tr').length === 2`), 'danh sách có 2 đơn (Zelle + Check)')
await B.click('tbody tr')
ok(await B.waitFor(`!!document.querySelector('[data-testid="admin-manual-pay"]')`), 'mở đơn: có khung thông tin thanh toán thủ công')
ok((await B.text('[data-testid="admin-payer-name"]')) === 'John Check', 'hiện tên trên check của khách')
ok(await B.waitFor(`(document.querySelector('[data-testid="admin-proof-front"]')||{}).naturalWidth > 0 && (document.querySelector('[data-testid="admin-proof-back"]')||{}).naturalWidth > 0`), 'xem được ảnh mặt trước + mặt sau (tải qua API có đăng nhập)')
const list = (await api('GET', `/storefront/sites/${siteId}/orders`, null, token)).orders
const chk = list.find((o) => o.payment_method === 'check')
ok(chk && chk.payment_status === 'pending' && chk.pay_to === 'Shop LLC', 'đơn Check đang chờ xác nhận, lưu tài khoản đã hiện cho khách')
await B.click('[data-testid="admin-confirm-paid"]')
await sleep(1200)
const after = (await api('GET', `/storefront/sites/${siteId}/orders`, null, token)).orders.find((o) => o.id === chk.id)
ok(after.payment_status === 'paid' && after.paid_at, 'bấm "xác nhận đã nhận tiền": đơn chuyển sang đã thanh toán')
ok(!(await B.has('[data-testid="admin-confirm-paid"]')), 'đã xác nhận: nút biến mất')

// đổi tài khoản Zelle: khách thấy thông tin mới, đơn cũ vẫn giữ tài khoản cũ
await B.goto(`${WEB}/sites/${siteId}/orders`)
await B.waitFor(`!!document.querySelector('[data-testid="tab-payment"]')`)
await B.click('[data-testid="tab-payment"]')
ok(await B.waitFor(`(document.querySelector('[data-testid="zelle-account"]')||{}).value === ${JSON.stringify(ZELLE)} && (document.querySelector('[data-testid="zelle-contact"]')||{}).value === ${JSON.stringify(ZELLE_CONTACT)}`), 'tab Thanh toán: có ô tên tài khoản + ô số điện thoại / Gmail Zelle, đã điền sẵn')
ok((await B.has('[data-testid="venmo-account"]')) && (await B.has('[data-testid="check-account"]')), 'Venmo và Check đều có ô tên tài khoản')
ok((await B.ev(`document.querySelectorAll('[data-testid="check-samples-admin"] img').length`)) === 2, 'Check: có 2 ô ảnh check mẫu, đã hiện ảnh đang dùng')
// bỏ trống số điện thoại / Gmail của Zelle đang bật: không lưu được
await B.set('[data-testid="zelle-contact"]', '')
await B.click('form button[type="submit"]')
ok(await B.waitFor(`!!document.querySelector('p.bg-rose-50')`), 'bỏ trống số điện thoại / Gmail Zelle: báo lỗi ngay')
let cfg = await (await fetch(`${API}/storefront/public/checkout-config?slug=${SLUG}`)).json()
ok(cfg.zelle && cfg.zelle.contact === ZELLE_CONTACT, 'thông tin cũ vẫn nguyên (chưa lưu)')
// nhập sai dạng
await B.set('[data-testid="zelle-contact"]', 'khong-phai-email')
await B.click('form button[type="submit"]')
await sleep(600)
cfg = await (await fetch(`${API}/storefront/public/checkout-config?slug=${SLUG}`)).json()
ok(cfg.zelle && cfg.zelle.contact === ZELLE_CONTACT, 'nhập sai dạng số điện thoại / Gmail: không lưu')
// đổi sang Gmail mới
await B.set('[data-testid="zelle-contact"]', 'new@gmail.com')
await B.click('form button[type="submit"]')
await sleep(1200)
cfg = await (await fetch(`${API}/storefront/public/checkout-config?slug=${SLUG}`)).json()
ok(cfg.zelle && cfg.zelle.contact === 'new@gmail.com' && cfg.zelle.account === ZELLE, 'đổi Gmail Zelle: khách thấy thông tin mới ngay, tên tài khoản giữ nguyên')
ok(cfg.check && cfg.check.sample_front === sampleFront && cfg.check.sample_back === sampleBack, 'lưu từ trang quản trị vẫn giữ nguyên 2 ảnh check mẫu')
const zOrder = (await api('GET', `/storefront/sites/${siteId}/orders`, null, token)).orders.find((o) => o.payment_method === 'zelle')
ok(zOrder && zOrder.pay_to === `${ZELLE} · ${ZELLE_CONTACT}`, 'đơn Zelle cũ vẫn lưu tên + số điện thoại / Gmail cũ khách đã thấy lúc đặt')
ok(B.st.errors.length === 0, 'không có lỗi JavaScript: ' + B.st.errors.join(' | '))
B.close()

// ---- E: ảnh minh chứng không lộ ra ngoài
console.log('\n[E] riêng tư của ảnh minh chứng')
const proofId = (await api('GET', `/storefront/sites/${siteId}/orders`, null, token)).orders.find((o) => o.payment_method === 'zelle').proofs[0].id
const orderIdZ = zOrder.id
ok((await fetch(`${API}/storefront/sites/${siteId}/orders/${orderIdZ}/proofs/${proofId}`)).status === 401, 'không đăng nhập: không xem được ảnh (401)')
// (ảnh minh chứng nằm ở bảng riêng, không đi qua thư viện ảnh công khai /storefront/media: đã có test Go TestManualPayOwnerReviewsAndConfirms)
const withAuth = await fetch(`${API}/storefront/sites/${siteId}/orders/${orderIdZ}/proofs/${proofId}`, { headers: { Authorization: 'Bearer ' + token } })
ok(withAuth.status === 200 && withAuth.headers.get('cache-control').includes('no-store'), 'chủ shop xem được, kèm Cache-Control: no-store')
const stock = (await api('GET', `/storefront/sites/${siteId}/products/${pid}`, null, token)).product.stock
ok(stock === 3, `kho: 5 - 2 đơn = 3 (được ${stock})`)

console.log(fails ? `\n${fails} FAILED` : '\nALL PASSED')
kill()
if (!process.env.KEEP) {
  try { execFileSync('docker', ['exec', 'fb_crm_postgres', 'psql', '-U', 'fbcrm', '-d', 'postgres', '-c', `DROP DATABASE IF EXISTS ${DB}`], { stdio: 'pipe' }) } catch {}
}
process.exit(fails ? 1 : 0)
