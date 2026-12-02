// E2E: tính năng bán hàng (mã giảm giá, thanh miễn phí ship, đếm ngược flash sale, popup mã giảm giá) — backend thật, web build thật, Edge headless qua CDP.
//   node scripts/e2e-sales.mjs [thư-mục-tạm]
// Cần: Docker với container Postgres `fb_crm_postgres` (tạo + xoá database tạm fbcrm_sales_e2e), Go, Node, Microsoft Edge (EDGE_PATH nếu khác mặc định).
// Dựng: go build backend → PORT 18294; vite build web → vite preview cổng 4277.
// Biến môi trường: DEBUG=1, KEEP=1 (không xoá database tạm), SHOT=1 (chụp màn hình các màn hình chính ra thư mục tạm: shot-*.png).
import { spawn, execFileSync } from 'node:child_process'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const SP = path.resolve(process.argv[2] || path.join(os.tmpdir(), 'pp-e2e-sales'))
fs.mkdirSync(SP, { recursive: true })
const REPO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..')
const API = 'http://localhost:18294/api/v1'
const WEB = 'http://localhost:4277'
const EDGE = process.env.EDGE_PATH || 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe'
const DB = 'fbcrm_sales_e2e'
const SLUG = 'sales-shop'

let fails = 0
const ok = (cond, msg) => {
  console.log((cond ? '  ✓ ' : '  ✗ FAIL: ') + msg)
  if (!cond) fails++
}
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
const procs = []
// Tắt cả cây tiến trình (npx vite preview chạy qua cmd.exe: p.kill() một mình để sót server giữ cổng và phục vụ bản build cũ)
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

function setup() {
  execFileSync('docker', ['exec', 'fb_crm_postgres', 'psql', '-U', 'fbcrm', '-d', 'postgres', '-c', `DROP DATABASE IF EXISTS ${DB}`, '-c', `CREATE DATABASE ${DB}`], { stdio: 'pipe' })
  execFileSync('go', ['build', '-o', path.join(SP, 'server.exe'), './cmd/server'], { cwd: REPO + '/backend-go', stdio: 'inherit' })
  const env = { ...process.env, PORT: '18294', DATABASE_URL: `postgres://fbcrm:fbcrm_secret_password@localhost:5432/${DB}?sslmode=disable`, JWT_SECRET: 'e2e-secret', FRONTEND_URL: WEB }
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
  procs.push(spawn('npx', ['vite', 'preview', '--outDir', path.join(SP, 'dist'), '--port', '4277', '--strictPort'], { cwd: REPO + '/web-vue', env, stdio: 'pipe', shell: true }))
}
async function waitWeb() {
  for (let i = 0; i < 60; i++) {
    try { const r = await fetch(WEB + '/'); if (r.ok) return } catch {}
    await sleep(500)
  }
  throw new Error('web preview did not start')
}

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
  const port = 9400 + ++edgeN
  const profile = path.join(SP, 'edge-profile-' + Date.now() + '-' + edgeN)
  fs.rmSync(profile, { recursive: true, force: true })
  const proc = spawn(EDGE, ['--headless=new', `--remote-debugging-port=${port}`, `--user-data-dir=${profile}`, '--no-first-run', '--disable-gpu', `--window-size=${opts.w || 1280},${opts.h || 1000}`, 'about:blank'], { stdio: 'ignore' })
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
  const st = { errors: [], orders: [] }
  cdp.on((m, p) => {
    if (m === 'Runtime.exceptionThrown') st.errors.push((p.exceptionDetails?.exception?.description || p.exceptionDetails?.text || '').slice(0, 300))
    if (m === 'Page.javascriptDialogOpening') cdp.send('Page.handleJavaScriptDialog', { accept: true }).catch(() => {}) // window.confirm → đồng ý
    if (m === 'Network.requestWillBeSent' && p.request.method === 'POST' && /\/storefront\/public\/orders$/.test(p.request.url)) st.orders.push(JSON.parse(p.request.postData || '{}'))
    if (process.env.DEBUG && m === 'Runtime.consoleAPICalled') console.log('    [console.' + p.type + ']', (p.args || []).map((a) => a.value ?? a.description ?? '').join(' ').slice(0, 300))
  })
  await cdp.send('Page.enable'); await cdp.send('Runtime.enable'); await cdp.send('Network.enable')
  await cdp.send('Network.setCacheDisabled', { cacheDisabled: true })
  const B = {
    st, cdp,
    async goto(url) { await cdp.send('Page.navigate', { url }); await sleep(400) },
    async ev(expr) { const r = await cdp.send('Runtime.evaluate', { expression: expr, awaitPromise: true, returnByValue: true }); if (r.exceptionDetails) throw new Error(r.exceptionDetails.text + ' ' + (r.exceptionDetails.exception?.description || '')); return r.result.value },
    async waitFor(expr, ms = 8000) { const t0 = Date.now(); while (Date.now() - t0 < ms) { try { if (await B.ev(expr)) return true } catch {} await sleep(120) } return false },
    async click(sel) { return B.ev(`(()=>{const e=document.querySelector(${JSON.stringify(sel)}); if(!e) return false; e.click(); return true})()`) },
    async set(sel, v) { return B.ev(`(()=>{const e=document.querySelector(${JSON.stringify(sel)}); if(!e) return false; const proto=e.tagName==='TEXTAREA'?HTMLTextAreaElement.prototype:e.tagName==='SELECT'?HTMLSelectElement.prototype:HTMLInputElement.prototype; Object.getOwnPropertyDescriptor(proto,'value').set.call(e,${JSON.stringify(v)}); e.dispatchEvent(new Event('input',{bubbles:true})); e.dispatchEvent(new Event('change',{bubbles:true})); return true})()`) },
    text(sel) { return B.ev(`(document.querySelector(${JSON.stringify(sel)})||{}).innerText || ''`) },
    has(sel) { return B.ev(`!!document.querySelector(${JSON.stringify(sel)})`) },
    count(sel) { return B.ev(`document.querySelectorAll(${JSON.stringify(sel)}).length`) },
    ls(key) { return B.ev(`localStorage.getItem(${JSON.stringify(key)})`) },
    async shot(name) {
      if (!process.env.SHOT) return
      const r = await cdp.send('Page.captureScreenshot', { format: 'png' })
      fs.writeFileSync(path.join(SP, name), Buffer.from(r.data, 'base64'))
    },
    close() { try { ws.close() } catch {} try { proc.kill() } catch {} }
  }
  return B
}

// ------------------------------------------------------------ dựng dữ liệu
setup()
await waitServer()
const reg = await api('POST', '/auth/register', { full_name: 'E2E', email: 'e2e-sales@example.com', password: 'secret123' })
const token = reg.token
const sres = await api('POST', '/storefront/sites', { site_title: 'Shop Sales', slug: SLUG }, token)
const siteId = (sres.site || sres).id
const prod = await api('POST', `/storefront/sites/${siteId}/products`, { name: 'Ao E2E', price: 150000, stock: 50, is_active: true }, token)
const pid = (prod.product || prod).id
await api('PUT', `/storefront/sites/${siteId}/payment-settings`, { cod_enabled: true, shipping_fee: 30000, free_ship_from: 500000 }, token)
const mkDisc = (b) => api('POST', `/storefront/sites/${siteId}/discounts`, b, token)
await mkDisc({ code: 'SAVE10', kind: 'percent', value: 10, min_subtotal: 100000, note: 'Khach quen' })
await mkDisc({ code: 'FREESHIP', kind: 'freeship' })
await mkDisc({ code: 'ONLY1', kind: 'fixed', value: 20000, max_uses: 1 })
const in2days = new Date(Date.now() + 2 * 24 * 3600 * 1000).toISOString()
const blocks = [
  { id: 'cd-live', type: 'countdown', enabled: true, data: { heading: 'Flash sale cuối tuần', subtitle: 'Giảm sâu chỉ trong 2 ngày', end_at: in2days, expired_mode: 'message', button_text: 'Mua ngay', button_link: '#products', show_days: true } },
  { id: 'cd-hide', type: 'countdown', enabled: true, data: { heading: 'Sale cũ (ẩn)', end_at: '2020-01-01T00:00:00Z', expired_mode: 'hide' } },
  { id: 'cd-msg', type: 'countdown', enabled: true, data: { heading: 'Sale cũ (báo kết thúc)', end_at: '2020-01-01T00:00:00Z', expired_mode: 'message', expired_text: 'Het gio roi' } },
  { id: 'pp-1', type: 'popup', enabled: true, data: { heading: 'Tặng bạn mã giảm giá', text: 'Đăng ký email để nhận mã.', code: 'save10', collect_email: true, button_text: 'Nhận mã', success_text: 'Cảm ơn! Mã của bạn:', trigger: 'delay', delay_seconds: 1, show_again_days: 7 } }
]
await api('PUT', `/storefront/sites/${siteId}/draft`, { draft_blocks_json: JSON.stringify(blocks) }, token)
await api('POST', `/storefront/sites/${siteId}/publish`, {}, token)
console.log(`site ${siteId} product ${pid}`)
buildWeb()
await waitWeb()

const fillCustomer = async (B) => {
  await B.set('input[autocomplete="name"]', 'Nguyen Van An')
  await B.set('input[autocomplete="tel"]', '0912345678')
  await B.set('textarea[autocomplete="street-address"]', '1 Duong A, Quan 1')
  await sleep(150)
}
const addToCart = async (B, times = 1) => {
  await B.goto(`${WEB}/s/${SLUG}/p/${pid}`)
  await B.waitFor(`!!document.querySelector('[data-testid="add-to-cart"]')`)
  for (let i = 0; i < times; i++) { await B.click('[data-testid="add-to-cart"]'); await sleep(250) }
}
const openCheckout = async (B) => {
  await B.goto(`${WEB}/s/${SLUG}/checkout`)
  return B.waitFor(`!!document.querySelector('[data-testid="discount-box"]')`)
}

// ---- A: trang chủ có đếm ngược + popup mã giảm giá --------------------------------------------------------------
console.log('\n[A] đếm ngược flash sale + popup mã giảm giá trên trang chủ')
let B = await launch()
await B.goto(`${WEB}/s/${SLUG}`)
ok(await B.waitFor(`!!document.querySelector('[data-testid="countdown-timer"]')`), 'đồng hồ đếm ngược hiện ra')
ok((await B.count('[data-testid="countdown"]')) === 2, 'hiện 2 section đếm ngược (đang chạy + đã hết hạn kèm thông báo); section "ẩn khi hết giờ" không hiện')
ok(!(await B.has('[data-block-id="cd-hide"] [data-testid="countdown"]')), 'section đếm ngược hết hạn ở chế độ ẩn: khách không thấy')
ok((await B.text('[data-testid="countdown-ended"]')) === 'Het gio roi', 'section hết hạn ở chế độ thông báo: hiện dòng "đã kết thúc" của shop')
const dd = await B.text('[data-block-id="cd-live"] [data-testid="cd-d"]')
const hh = await B.text('[data-block-id="cd-live"] [data-testid="cd-h"]')
ok(dd === '01' && ['22', '23'].includes(hh), `còn khoảng 2 ngày: ${dd} ngày ${hh} giờ`)
const s1 = await B.text('[data-block-id="cd-live"] [data-testid="cd-s"]')
await sleep(2200)
const s2 = await B.text('[data-block-id="cd-live"] [data-testid="cd-s"]')
ok(s1 !== s2, `đồng hồ chạy mỗi giây (${s1} → ${s2})`)
ok((await B.text('[data-block-id="cd-live"] h2')).includes('Flash sale cuối tuần'), 'hiện tiêu đề của shop')
await B.shot('shot-home-countdown.png')

ok(await B.waitFor(`!!document.querySelector('[data-testid="discount-popup"]')`, 6000), 'popup mã giảm giá tự hiện sau 1 giây')
ok((await B.has('[data-testid="popup-email"]')) && !(await B.has('[data-testid="popup-code"]')), 'bật "xin email": chưa hiện mã, chỉ có ô nhập email')
await B.shot('shot-popup.png')
await B.set('[data-testid="popup-email"]', 'khong-hop-le')
await B.click('[data-testid="popup-submit"]')
await sleep(300)
ok(!(await B.has('[data-testid="popup-code"]')), 'email sai: chưa hiện mã')
await B.set('[data-testid="popup-email"]', 'khach@example.com')
await B.click('[data-testid="popup-submit"]')
ok(await B.waitFor(`!!document.querySelector('[data-testid="popup-code"]')`), 'email đúng: hiện mã giảm giá')
ok((await B.text('[data-testid="popup-code"]')) === 'SAVE10', 'mã hiện ra đã chuẩn hoá thành chữ HOA (SAVE10)')
ok((await B.ls(`pp_disc_${SLUG}`)) === 'SAVE10', 'mã được lưu để trang thanh toán tự áp dụng')
const subs = (await api('GET', `/storefront/sites/${siteId}/subscribers`, null, token)).subscribers
ok(subs.some((s) => s.email === 'khach@example.com'), 'email khách đã vào danh sách đăng ký của shop')
await B.shot('shot-popup-code.png')
await B.click('[data-testid="popup-close"]')
ok(await B.waitFor(`!document.querySelector('[data-testid="discount-popup"]')`), 'đóng popup')
await B.goto(`${WEB}/s/${SLUG}`)
await B.waitFor(`!!document.querySelector('[data-testid="countdown-timer"]')`)
await sleep(2500)
ok(!(await B.has('[data-testid="discount-popup"]')), 'tải lại trang: popup không hiện lại (mỗi khách chỉ thấy lại sau N ngày)')

// ---- B: thanh miễn phí ship ----------------------------------------------------------------------------------------
console.log('\n[B] thanh "mua thêm để miễn phí ship"')
await addToCart(B, 1)
ok(await B.waitFor(`!!document.querySelector('[data-testid="free-ship-bar"]')`), 'giỏ hàng trượt có thanh miễn phí ship')
const t1 = await B.text('[data-testid="free-ship-text"]')
ok(t1.includes('350.000'), `còn thiếu 350.000đ (150.000 / 500.000): "${t1}"`)
ok((await B.ev(`document.querySelector('[data-testid="free-ship-fill"]').style.width`)) === '30%', 'thanh tiến độ 30%')
await B.shot('shot-cart-drawer.png')
await addToCart(B, 3) // thêm 3 lần nữa → 4 cái = 600.000đ
await B.waitFor(`document.querySelector('[data-testid="free-ship-fill"]')?.style.width === '100%'`)
ok((await B.ev(`document.querySelector('[data-testid="free-ship-fill"]').style.width`)) === '100%', 'đủ 500.000đ: thanh đầy 100%')
ok(!(await B.text('[data-testid="free-ship-text"]')).includes('Mua thêm'), 'đủ mức: đổi sang lời báo được miễn phí vận chuyển')
await B.goto(`${WEB}/s/${SLUG}/cart`)
ok(await B.waitFor(`!!document.querySelector('[data-testid="cart-free-ship"] [data-testid="free-ship-bar"]')`), 'trang giỏ hàng cũng có thanh miễn phí ship')
await openCheckout(B)
ok(await B.has('[data-testid="free-ship-bar"]'), 'trang thanh toán cũng có thanh miễn phí ship')
B.close()

// ---- C: mã giảm giá ở trang thanh toán ------------------------------------------------------------------------------
console.log('\n[C] mã giảm giá: link tự áp mã, nhập tay, đặt hàng, hết lượt')
B = await launch()
await B.goto(`${WEB}/s/${SLUG}?discount=save10`)
await B.waitFor(`!!document.querySelector('[data-testid="countdown"]')`)
ok((await B.ls(`pp_disc_${SLUG}`)) === 'SAVE10', 'mở link ?discount=save10: mã được nhớ (chuẩn hoá thành SAVE10)')
await addToCart(B, 1)
ok(await openCheckout(B), 'trang thanh toán hiện ô mã giảm giá')
ok(await B.waitFor(`!!document.querySelector('[data-testid="discount-applied"]')`), 'mã đã lưu tự được áp dụng')
ok((await B.text('[data-testid="discount-applied"]')).includes('SAVE10'), 'hiện "Đã áp dụng mã SAVE10"')
ok((await B.text('[data-testid="discount-line"]')).includes('15.000'), 'dòng giảm giá −15.000đ (10% của 150.000)')
ok((await B.text('[data-testid="checkout-total"]')).includes('165.000'), 'tổng = 150.000 + 30.000 ship − 15.000 = 165.000đ')
await B.shot('shot-checkout-discount.png')
await B.click('[data-testid="discount-remove"]')
ok(await B.waitFor(`!document.querySelector('[data-testid="discount-line"]') && document.querySelector('[data-testid="checkout-total"]').innerText.includes('180.000')`), 'bỏ mã: tổng về 180.000đ')
ok((await B.ls(`pp_disc_${SLUG}`)) === null, 'bỏ mã: xoá mã đã lưu (không tự áp lại)')
await B.set('[data-testid="discount-input"]', 'nope')
await B.click('[data-testid="discount-apply"]')
ok(await B.waitFor(`(document.querySelector('[data-testid="discount-msg"]')||{}).innerText === 'Mã giảm giá không tồn tại.'`), 'mã sai: báo "Mã giảm giá không tồn tại."')
await B.set('[data-testid="discount-input"]', 'only1')
await B.click('[data-testid="discount-apply"]')
ok(await B.waitFor(`!!document.querySelector('[data-testid="discount-applied"]') && document.querySelector('[data-testid="checkout-total"]').innerText.includes('160.000')`), 'nhập tay ONLY1 (giảm 20.000đ): tổng 160.000đ')
await fillCustomer(B)
await B.click('[data-testid="place-order"]')
ok(await B.waitFor(`/\\/order\\//.test(location.pathname)`, 12000), 'đặt hàng xong, chuyển sang trang cảm ơn')
ok((B.st.orders[0] || {}).discount_code === 'ONLY1', 'đơn gửi kèm mã ONLY1')
ok(await B.waitFor(`!!document.querySelector('[data-testid="order-discount"]')`), 'trang cảm ơn có dòng giảm giá')
ok((await B.text('[data-testid="order-discount"]')).includes('20.000') && (await B.text('[data-testid="order-discount"]')).includes('ONLY1'), 'dòng giảm giá ghi đúng mã + −20.000đ')
const orders = (await api('GET', `/storefront/sites/${siteId}/orders`, null, token)).orders
ok(orders.length === 1 && orders[0].discount_code === 'ONLY1' && orders[0].discount_amount === 20000 && orders[0].total === 160000, `đơn lưu mã + số tiền giảm + tổng đúng (${JSON.stringify({ c: orders[0]?.discount_code, a: orders[0]?.discount_amount, t: orders[0]?.total })})`)
const discList = () => api('GET', `/storefront/sites/${siteId}/discounts`, null, token).then((r) => r.discounts)
ok((await discList()).find((d) => d.code === 'ONLY1').used_count === 1, 'mã ONLY1 đã trừ 1 lượt')
B.close()

B = await launch()
await B.goto(`${WEB}/s/${SLUG}?discount=ONLY1`)
await B.waitFor(`!!document.querySelector('[data-testid="countdown"]')`)
await addToCart(B, 1)
await openCheckout(B)
await sleep(1200)
ok(!(await B.has('[data-testid="discount-applied"]')), 'khách khác dùng ONLY1 (đã hết lượt): không được áp dụng')
ok((await B.ls(`pp_disc_${SLUG}`)) === null, 'mã hết lượt bị quên, không hỏi lại lần sau')
await B.set('[data-testid="discount-input"]', 'ONLY1')
await B.click('[data-testid="discount-apply"]')
ok(await B.waitFor(`(document.querySelector('[data-testid="discount-msg"]')||{}).innerText === 'Mã giảm giá đã hết lượt sử dụng.'`), 'nhập tay: báo "Mã giảm giá đã hết lượt sử dụng."')
B.close()

B = await launch()
await B.goto(`${WEB}/s/${SLUG}?discount=FREESHIP`)
await B.waitFor(`!!document.querySelector('[data-testid="countdown"]')`)
await addToCart(B, 1)
await openCheckout(B)
ok(await B.waitFor(`!!document.querySelector('[data-testid="discount-line"]')`), 'link ?discount=FREESHIP: tự áp mã miễn phí ship')
ok((await B.text('[data-testid="discount-line"]')).includes('30.000') && (await B.text('[data-testid="checkout-total"]')).includes('150.000'), 'giảm đúng bằng phí ship 30.000đ, tổng 150.000đ')
ok(B.st.errors.length === 0, 'không có lỗi JavaScript: ' + B.st.errors.join(' | '))
B.close()

// ---- D: chủ shop quản lý mã + chỉnh sửa 2 section mới ------------------------------------------------------------
console.log('\n[D] chủ shop: quản lý mã giảm giá, chi tiết đơn, trình chỉnh sửa')
B = await launch()
await B.goto(`${WEB}/login`)
await B.ev(`localStorage.setItem('access_token', ${JSON.stringify(token)})`)
await B.goto(`${WEB}/sites/${siteId}/orders`)
await B.waitFor(`!!document.querySelector('[data-testid="tab-discounts"]')`)
await B.click('[data-testid="tab-discounts"]')
ok(await B.waitFor(`document.querySelectorAll('[data-testid="discounts-panel"] li').length === 3`), 'tab Mã giảm giá liệt kê 3 mã')
ok((await B.text('[data-testid="discount-row-ONLY1"] [data-testid="discount-row-used"]')).replace(/\s/g, '') === '1/1', 'ONLY1 đã dùng 1 / 1 lượt')
ok(/Hết lượt|Fully used/.test(await B.text('[data-testid="discount-row-ONLY1"] [data-testid="discount-row-status"]')), 'ONLY1 hiện trạng thái "Hết lượt"')
ok(/Đang chạy|Active|Running/i.test(await B.text('[data-testid="discount-row-SAVE10"] [data-testid="discount-row-status"]')), 'SAVE10 đang chạy')
await B.shot('shot-admin-discounts.png')

await B.click('[data-testid="discount-new"]')
await B.waitFor(`!!document.querySelector('[data-testid="discount-form"]')`)
await B.set('[data-testid="discount-code"]', 'new5k')
await B.click('[data-testid="discount-kind-fixed"]')
await B.set('[data-testid="discount-value"]', '5000')
await B.click('[data-testid="discount-save"]')
ok(await B.waitFor(`!!document.querySelector('[data-testid="discount-row-NEW5K"]')`), 'tạo mã NEW5K (gõ chữ thường): xuất hiện trong danh sách, chuẩn hoá thành chữ HOA')
await B.click('[data-testid="discount-new"]')
await B.waitFor(`!!document.querySelector('[data-testid="discount-form"]')`)
await B.set('[data-testid="discount-code"]', 'save10')
await B.click('[data-testid="discount-save"]')
ok(await B.waitFor(`!!document.querySelector('[data-testid="discount-error"]')`), 'tạo trùng mã SAVE10: báo lỗi, không tạo thêm')
ok((await B.count('[data-testid="discounts-panel"] li')) === 4, 'vẫn 4 mã (không tạo trùng)')
await B.ev(`[...document.querySelectorAll('[data-testid="discount-form"] button')].find(b=>/^(Huỷ|Cancel)$/.test(b.innerText.trim())).click()`)
await B.click('[data-testid="discount-row-NEW5K"] [data-testid="discount-toggle"]')
ok(await B.waitFor(`/Tạm dừng|Paused/i.test((document.querySelector('[data-testid="discount-row-NEW5K"] [data-testid="discount-row-status"]')||{}).innerText||'')`), 'tạm dừng mã NEW5K: trạng thái đổi')
ok((await discList()).find((d) => d.code === 'NEW5K').paused === true, 'máy chủ đã lưu trạng thái tạm dừng')
await B.click('[data-testid="discount-row-NEW5K"] [data-testid="discount-delete"]')
ok(await B.waitFor(`!document.querySelector('[data-testid="discount-row-NEW5K"]')`), 'xoá mã NEW5K (xác nhận): biến khỏi danh sách')

// chi tiết đơn có dòng giảm giá
await B.goto(`${WEB}/sites/${siteId}/orders`)
await B.waitFor(`document.querySelectorAll('tbody tr').length === 1`)
await B.click('tbody tr')
ok(await B.waitFor(`!!document.querySelector('[data-testid="admin-order-discount"]')`), 'chi tiết đơn: có dòng giảm giá')
ok((await B.text('[data-testid="admin-order-discount"]')).includes('ONLY1') && (await B.text('[data-testid="admin-order-discount"]')).includes('20.000'), 'ghi đúng mã ONLY1 và số tiền giảm')

// huỷ đơn → hoàn lượt dùng
const oid = orders[0].id
await api('PATCH', `/storefront/sites/${siteId}/orders/${oid}`, { status: 'cancelled' }, token)
ok((await discList()).find((d) => d.code === 'ONLY1').used_count === 0, 'huỷ đơn: mã ONLY1 được hoàn lại lượt dùng (0 / 1)')

// trình chỉnh sửa
await B.goto(`${WEB}/sites/${siteId}/edit`)
ok(await B.waitFor(`document.querySelectorAll('[data-testid="section-list"] [data-list-row]').length === 4`, 15000), 'trình chỉnh sửa mở ra, có 4 section')
ok(await B.has('[data-testid="popup-card"]'), 'popup hiện thành thẻ nhỏ trong trang chỉnh sửa (không phải hộp thoại)')
await B.click('[data-testid="popup-preview"]')
ok(await B.waitFor(`!!document.querySelector('[data-testid="discount-popup"]')`), '"Xem thử popup": mở hộp thoại xem thử')
await B.shot('shot-editor-popup-preview.png')
await B.set('[data-testid="popup-email"]', 'thu@example.com')
await B.click('[data-testid="popup-submit"]')
ok(await B.waitFor(`!!document.querySelector('[data-testid="popup-code"]')`), 'xem thử: hiện mã (không gửi email thật)')
ok(((await api('GET', `/storefront/sites/${siteId}/subscribers`, null, token)).subscribers || []).every((s) => s.email !== 'thu@example.com'), 'xem thử KHÔNG lưu email vào danh sách đăng ký')
ok((await B.ls(`pp_disc_${SLUG}`)) === null, 'xem thử KHÔNG lưu mã vào máy')
await B.click('[data-testid="popup-close"]')
await B.waitFor(`!document.querySelector('[data-testid="discount-popup"]')`)

await B.click('[data-testid="section-row-3"]') // popup
ok(await B.waitFor(`!!document.querySelector('[data-testid="popup-code-input"]')`), 'chọn popup: bảng cài đặt có ô mã giảm giá')
await B.set('[data-testid="popup-code-input"]', 'ZZZZ')
ok(await B.waitFor(`!!document.querySelector('[data-testid="popup-code-warn"]')`), 'gõ mã chưa tạo: hiện cảnh báo')
await B.set('[data-testid="popup-code-input"]', 'SAVE10')
ok(await B.waitFor(`!document.querySelector('[data-testid="popup-code-warn"]')`), 'gõ mã có thật: hết cảnh báo')
await B.click('[data-testid="section-row-0"]') // đếm ngược
ok(await B.waitFor(`!!document.querySelector('[data-testid="cd-end"]') && document.querySelector('[data-testid="cd-end"]').value.length === 16`), 'chọn đếm ngược: có ô chọn thời điểm kết thúc, đã điền sẵn')
const before = await B.ev(`document.querySelector('[data-testid="cd-end"]').value`)
await B.ev(`[...document.querySelectorAll('button')].find(b=>/Kết thúc sau 7 ngày|Ends in 7 days/.test(b.innerText)).click()`)
await sleep(300)
const after = await B.ev(`document.querySelector('[data-testid="cd-end"]').value`)
ok(after > before, `bấm "Kết thúc sau 7 ngày": thời điểm kết thúc lùi ra sau (${before} → ${after})`)
await B.ev(`[...document.querySelectorAll('aside button')].find(b=>/Thêm|Add/.test(b.innerText) && b.className.includes('flex-col')).click()`)
ok(await B.waitFor(`!!document.querySelector('[data-testid="catalog-countdown"]') && !!document.querySelector('[data-testid="catalog-popup"]')`), 'thư viện section có "Đếm ngược flash sale" và "Popup mã giảm giá"')
ok(B.st.errors.length === 0, 'không có lỗi JavaScript: ' + B.st.errors.join(' | '))
B.close()

console.log(fails ? `\n${fails} FAILED` : '\nALL PASSED')
kill()
if (!process.env.KEEP) {
  try { execFileSync('docker', ['exec', 'fb_crm_postgres', 'psql', '-U', 'fbcrm', '-d', 'postgres', '-c', `DROP DATABASE IF EXISTS ${DB}`], { stdio: 'pipe' }) } catch {}
}
process.exit(fails ? 1 : 0)
