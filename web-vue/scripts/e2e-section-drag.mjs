// E2E: kéo thả section trong trình chỉnh sửa web (backend thật, web build thật, Edge headless điều khiển bằng CDP).
//   node scripts/e2e-section-drag.mjs [thư-mục-tạm]
// Cần: Docker với container Postgres `fb_crm_postgres` (tạo + xoá database tạm fbcrm_drag_e2e), Go, Node, Microsoft Edge (EDGE_PATH nếu khác mặc định).
// Dựng: go build backend → PORT 18293; vite build web → vite preview cổng 4276.
// Kiểm tra: kéo cả hàng section (không chỉ tay cầm) bằng chuột (sự kiện DragEvent) và bằng cảm ứng (Input.dispatchTouchEvent: bấm giữ rồi kéo),
// kéo thẻ trong thư viện vào đúng vị trí trên trang, vạch chỉ báo thả, phím Alt + ↑ / ↓, nút lên / xuống ở hàng đang chọn.
// Biến môi trường: DEBUG=1, KEEP=1 (không xoá database tạm), SHOT=1 (chụp màn hình khi đang kéo).
import { spawn, execFileSync } from 'node:child_process'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const SP = path.resolve(process.argv[2] || path.join(os.tmpdir(), 'pp-e2e-section-drag'))
fs.mkdirSync(SP, { recursive: true })
const REPO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..')
const API = 'http://localhost:18293/api/v1'
const WEB = 'http://localhost:4276'
const EDGE = process.env.EDGE_PATH || 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe'
const DB = 'fbcrm_drag_e2e'

let fails = 0
const ok = (cond, msg) => {
  console.log((cond ? '  ✓ ' : '  ✗ FAIL: ') + msg)
  if (!cond) fails++
}
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
const procs = []
// Tắt cả cây tiến trình (npx vite preview chạy qua cmd.exe: p.kill() một mình để sót server giữ cổng)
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
  const env = { ...process.env, PORT: '18293', DATABASE_URL: `postgres://fbcrm:fbcrm_secret_password@localhost:5432/${DB}?sslmode=disable`, JWT_SECRET: 'e2e-secret', FRONTEND_URL: WEB }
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
  procs.push(spawn('npx', ['vite', 'preview', '--outDir', path.join(SP, 'dist'), '--port', '4276', '--strictPort'], { cwd: REPO + '/web-vue', env, stdio: 'pipe', shell: true }))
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
  const port = 9380 + ++edgeN
  const profile = path.join(SP, 'edge-profile-' + Date.now() + '-' + edgeN)
  fs.rmSync(profile, { recursive: true, force: true })
  const proc = spawn(EDGE, ['--headless=new', `--remote-debugging-port=${port}`, `--user-data-dir=${profile}`, '--no-first-run', '--disable-gpu', `--window-size=${opts.w || 1440},${opts.h || 900}`, 'about:blank'], { stdio: 'ignore' })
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
  const st = { errors: [] }
  cdp.on((m, p) => {
    if (m === 'Runtime.exceptionThrown') st.errors.push((p.exceptionDetails?.exception?.description || p.exceptionDetails?.text || '').slice(0, 300))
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
    has(sel) { return B.ev(`!!document.querySelector(${JSON.stringify(sel)})`) },
    async shot(name) {
      if (!process.env.SHOT) return
      const r = await cdp.send('Page.captureScreenshot', { format: 'png' })
      fs.writeFileSync(path.join(SP, name), Buffer.from(r.data, 'base64'))
    },
    // Giữa phần tử (toạ độ trong khung nhìn)
    // scroll=true: cuộn phần tử vào giữa tầm nhìn trước khi đo (dùng cho điểm BẮT ĐẦU); điểm ĐÍCH đo sau, không cuộn, để không làm điểm bắt đầu xê dịch
    async center(sel, dy = 0.5, scroll = true) { return B.ev(`(()=>{const e=document.querySelector(${JSON.stringify(sel)}); if(!e) return null; if(${scroll}) e.scrollIntoView({block:'center', inline:'center'}); const r=e.getBoundingClientRect(); return {x:r.left+r.width/2, y:r.top+r.height*${dy}}})()`) },
    // tên các hàng trong danh sách section (theo thứ tự)
    rows() { return B.ev(`Array.from(document.querySelectorAll('[data-testid="section-list"] [data-list-row]')).map(r=>r.innerText.split('\\n').map(s=>s.trim()).filter(Boolean).find(s=>/^Muc /.test(s))||'?')`) },
    // thứ tự các section thật trên trang (khung xem trước)
    canvas() { return B.ev(`Array.from(document.querySelectorAll('[data-pp-sec]')).map(s=>(s.innerText.match(/Muc [A-Z0-9]+/)||['?'])[0])`) },
    // ngón tay: bấm giữ rồi kéo
    async touch(type, x, y) { await cdp.send('Input.dispatchTouchEvent', { type, touchPoints: type === 'touchEnd' ? [] : [{ x, y, id: 1 }] }) },
    async drag(from, to, { hold = 450, steps = 12 } = {}) {
      await B.touch('touchStart', from.x, from.y)
      await sleep(hold)
      for (let i = 1; i <= steps; i++) {
        await B.touch('touchMove', from.x + ((to.x - from.x) * i) / steps, from.y + ((to.y - from.y) * i) / steps)
        await sleep(25)
      }
      await sleep(120)
    },
    close() { try { ws.close() } catch {} try { proc.kill() } catch {} }
  }
  return B
}

// ------------------------------------------------------------ dựng dữ liệu: trang có 5 section chữ "Muc A".."Muc E"
setup()
await waitServer()
const reg = await api('POST', '/auth/register', { full_name: 'E2E', email: 'e2e-drag@example.com', password: 'secret123' })
const token = reg.token
const sres = await api('POST', '/storefront/sites', { site_title: 'Shop Drag', slug: 'drag-shop' }, token)
const siteId = (sres.site || sres).id
const mk = (n) => ({ id: `rt-${n}`, type: 'richtext', enabled: true, data: { heading: `Muc ${n}`, body: `Noi dung ${n}`, align: 'left' } })
await api('PUT', `/storefront/sites/${siteId}/draft`, { draft_blocks_json: JSON.stringify(['A', 'B', 'C', 'D', 'E'].map(mk)) }, token)
console.log(`site ${siteId}`)
buildWeb()
await waitWeb()

const open = async (B) => {
  await B.goto(`${WEB}/login`)
  await B.ev(`localStorage.setItem('access_token', ${JSON.stringify(token)})`)
  await B.goto(`${WEB}/sites/${siteId}/edit`)
  return B.waitFor(`document.querySelectorAll('[data-testid="section-list"] [data-list-row]').length === 5`, 15000)
}
const same = (a, b) => JSON.stringify(a) === JSON.stringify(b)

// ---- A: chuột (kéo thả HTML5, sự kiện DragEvent) --------------------------------------------------------------
console.log('\n[A] chuột: kéo cả hàng section, kéo thẻ từ thư viện')
let B = await launch()
ok(await open(B), 'editor mở ra, danh sách có 5 section')
ok(same(await B.rows(), ['Muc A', 'Muc B', 'Muc C', 'Muc D', 'Muc E']), 'thứ tự ban đầu A B C D E')
ok(same(await B.canvas(), ['Muc A', 'Muc B', 'Muc C', 'Muc D', 'Muc E']), 'trang xem trước cũng A B C D E')
ok(await B.ev(`document.querySelector('[data-testid="section-row-1"]').draggable === true`), 'cả hàng section có thể kéo (không chỉ tay cầm)')
ok(await B.has('[data-testid="section-row-0"] svg'), 'hàng vẫn có tay cầm ⋮⋮')

// kéo hàng B (index 1) thả xuống nửa dưới của hàng D (index 3) → A C D B E
await B.ev(`(()=>{
  const row = document.querySelector('[data-testid="section-row-1"]')
  const dt = new DataTransfer()
  row.dispatchEvent(new DragEvent('dragstart', { bubbles: true, cancelable: true, dataTransfer: dt }))
  window.__dt = dt
})()`)
ok(await B.waitFor(`!!document.querySelector('[data-testid="section-row-1"].opacity-40')`), 'bắt đầu kéo: hàng đang kéo mờ đi')
await B.ev(`(()=>{
  const wrap = document.querySelector('[data-list-row="3"]')
  const r = wrap.getBoundingClientRect()
  wrap.dispatchEvent(new DragEvent('dragover', { bubbles: true, cancelable: true, dataTransfer: window.__dt, clientX: r.left + 20, clientY: r.top + r.height * 0.8 }))
})()`)
ok(await B.waitFor(`document.querySelectorAll('[data-testid="list-drop-line"]').length >= 1`), 'rê qua hàng D: hiện vạch xanh chỉ chỗ thả')
await B.ev(`(()=>{
  const area = document.querySelector('[data-list-area]')
  area.dispatchEvent(new DragEvent('drop', { bubbles: true, cancelable: true, dataTransfer: window.__dt }))
  document.querySelector('[data-testid="section-row-1"]')?.dispatchEvent(new DragEvent('dragend', { bubbles: true }))
})()`)
ok(await B.waitFor(`document.querySelectorAll('[data-testid="section-list"] [data-list-row]').length === 5`), 'thả xong, danh sách còn đủ 5 section')
ok(same(await B.rows(), ['Muc A', 'Muc C', 'Muc D', 'Muc B', 'Muc E']), 'kéo B thả xuống sau D: A C D B E')
ok(same(await B.canvas(), ['Muc A', 'Muc C', 'Muc D', 'Muc B', 'Muc E']), 'trang xem trước đổi theo: A C D B E')
ok(!(await B.has('[data-testid="list-drop-line"]')), 'kéo xong: vạch chỉ báo biến mất')

// thanh công cụ của section trên trang: tay cầm + tên đều kéo được; đang kéo thì tay cầm KHÔNG bị gỡ khỏi trang (nếu gỡ, Chrome không báo kết thúc kéo)
await B.ev(`(()=>{ document.querySelector('[data-pp-sec="rt-E"]').dispatchEvent(new MouseEvent('mouseenter', { bubbles: false })) })()`)
await B.click('[data-pp-sec="rt-E"]')
ok(await B.waitFor(`!!document.querySelector('[data-testid="section-grip"]')`), 'chọn section trên trang: hiện thanh công cụ có tay cầm kéo')
ok(await B.ev(`document.querySelector('[data-testid="section-grip"]').draggable === true && /Văn bản|Text/i.test(document.querySelector('[data-testid="section-grip"]').innerText)`), 'tay cầm trên trang kéo được và có kèm tên section')
await B.ev(`(()=>{ const g = document.querySelector('[data-testid="section-grip"]'); const dt = new DataTransfer(); g.dispatchEvent(new DragEvent('dragstart', { bubbles: true, cancelable: true, dataTransfer: dt })); window.__dt = dt })()`)
ok(await B.waitFor(`!!document.querySelector('[data-testid="section-grip"]')`), 'đang kéo: tay cầm vẫn còn trong trang (chỉ ẩn), nên sự kiện kết thúc kéo không bị mất')
// thả lên nửa trên của section C trên trang → A E C D B
await B.ev(`(()=>{
  const sec = document.querySelector('[data-pp-sec="rt-C"]')
  const r = sec.getBoundingClientRect()
  sec.dispatchEvent(new DragEvent('dragover', { bubbles: true, cancelable: true, dataTransfer: window.__dt, clientX: r.left + 30, clientY: r.top + 5 }))
})()`)
ok(await B.waitFor(`document.querySelectorAll('[data-testid="drop-line"]').length >= 1`), 'rê lên section C trên trang: hiện vạch xanh')
await B.ev(`(()=>{
  const root = document.querySelector('.pp-store')
  root.dispatchEvent(new DragEvent('drop', { bubbles: true, cancelable: true, dataTransfer: window.__dt }))
  document.querySelector('[data-testid="section-grip"]')?.dispatchEvent(new DragEvent('dragend', { bubbles: true }))
})()`)
ok(await B.waitFor(`JSON.stringify(Array.from(document.querySelectorAll('[data-pp-sec]')).map(s=>(s.innerText.match(/Muc [A-Z0-9]+/)||['?'])[0])) === ${JSON.stringify(JSON.stringify(['Muc A', 'Muc E', 'Muc C', 'Muc D', 'Muc B']))}`), 'kéo E lên trước C ngay trên trang: A E C D B')

// thẻ trong thư viện kéo vào trang → chèn đúng chỗ
await B.click('[data-testid="tab-add"]') // nếu có
await B.ev(`(()=>{ const t=[...document.querySelectorAll('aside button')].find(b=>/Thêm|Add/.test(b.innerText)); t && t.click() })()`)
ok(await B.waitFor(`!!document.querySelector('[data-testid="catalog-faq"]')`), 'tab Thêm hiện thư viện section')
await B.ev(`(()=>{ const c = document.querySelector('[data-testid="catalog-faq"]'); const dt = new DataTransfer(); c.dispatchEvent(new DragEvent('dragstart', { bubbles: true, cancelable: true, dataTransfer: dt })); window.__dt = dt })()`)
await B.ev(`(()=>{
  const sec = document.querySelector('[data-pp-sec="rt-D"]')
  const r = sec.getBoundingClientRect()
  sec.dispatchEvent(new DragEvent('dragover', { bubbles: true, cancelable: true, dataTransfer: window.__dt, clientX: r.left + 30, clientY: r.top + r.height - 5 }))
})()`)
await B.ev(`document.querySelector('.pp-store').dispatchEvent(new DragEvent('drop', { bubbles: true, cancelable: true, dataTransfer: window.__dt }))`)
ok(await B.waitFor(`document.querySelectorAll('[data-pp-sec]').length === 6`), 'thả thẻ "Câu hỏi thường gặp" vào trang: có thêm 1 section')
const types = await B.ev(`Array.from(document.querySelectorAll('[data-pp-sec]')).map(s=>s.dataset.ppType)`)
ok(same(types, ['richtext', 'richtext', 'richtext', 'richtext', 'faq', 'richtext']), `section mới chèn đúng chỗ, ngay sau D (${types.join(',')})`)
ok(B.st.errors.length === 0, 'không có lỗi JavaScript: ' + B.st.errors.join(' | '))
B.close()

// ---- B: phím tắt + nút lên / xuống ---------------------------------------------------------------------------
console.log('\n[B] phím Alt + ↑ / ↓ và nút lên / xuống ở hàng đang chọn')
B = await launch()
await open(B)
await B.click('[data-testid="section-row-2"]') // chọn C
ok(await B.waitFor(`!!document.querySelector('[data-testid="section-row-2"].border-indigo-500')`), 'bấm hàng C: hàng được chọn')
ok(await B.ev(`getComputedStyle(document.querySelector('[data-testid="row-up-2"]')).opacity === '1'`), 'hàng đang chọn hiện sẵn nút lên / xuống (cảm ứng không có "rê chuột")')
ok(await B.ev(`getComputedStyle(document.querySelector('[data-testid="row-up-3"]')).opacity === '0'`), 'hàng không chọn thì ẩn nút')
await cdpKey(B, 'ArrowUp', true)
ok(await B.waitFor(`JSON.stringify(Array.from(document.querySelectorAll('[data-testid="section-list"] [data-list-row]')).map(r=>(r.innerText.match(/Muc [A-Z]/)||['?'])[0])) === ${JSON.stringify(JSON.stringify(['Muc A', 'Muc C', 'Muc B', 'Muc D', 'Muc E']))}`), 'Alt + ↑: C lên một bậc → A C B D E')
await cdpKey(B, 'ArrowDown', true)
await cdpKey(B, 'ArrowDown', true)
ok(await B.waitFor(`JSON.stringify(Array.from(document.querySelectorAll('[data-testid="section-list"] [data-list-row]')).map(r=>(r.innerText.match(/Muc [A-Z]/)||['?'])[0])) === ${JSON.stringify(JSON.stringify(['Muc A', 'Muc B', 'Muc D', 'Muc C', 'Muc E']))}`), 'Alt + ↓ hai lần: C xuống 2 bậc → A B D C E')
await B.click('[data-testid="row-down-3"]')
ok(await B.waitFor(`JSON.stringify(Array.from(document.querySelectorAll('[data-testid="section-list"] [data-list-row]')).map(r=>(r.innerText.match(/Muc [A-Z]/)||['?'])[0])) === ${JSON.stringify(JSON.stringify(['Muc A', 'Muc B', 'Muc D', 'Muc E', 'Muc C']))}`), 'bấm nút xuống ở hàng C: A B D E C')
ok(await B.ev(`document.querySelector('[data-testid="row-down-4"]').disabled === true`), 'hàng cuối: nút xuống bị khoá')
B.close()

// ---- C: cảm ứng (iPad / điện thoại) ----------------------------------------------------------------------------
console.log('\n[C] cảm ứng: bấm giữ rồi kéo')
B = await launch({ w: 1180, h: 820 }) // iPad ngang
await B.cdp.send('Emulation.setEmitTouchEventsForMouse', { enabled: false })
await B.cdp.send('Emulation.setTouchEmulationEnabled', { enabled: true, maxTouchPoints: 5 })
await open(B)

// kéo hàng A xuống dưới hàng C bằng ngón tay (bấm giữ cả hàng)
let from = await B.center('[data-testid="section-row-0"]')
let to = await B.center('[data-testid="section-row-2"]', 0.8, false)
await B.touch('touchStart', from.x, from.y)
await sleep(120)
ok(!(await B.has('[data-testid="touch-ghost"]')), 'mới chạm (chưa giữ đủ lâu): chưa bắt đầu kéo (để còn cuộn được)')
await sleep(380)
ok(await B.waitFor(`!!document.querySelector('[data-testid="touch-ghost"]')`), 'giữ ~0,5 giây: bắt đầu kéo, có thẻ đi theo ngón tay')
for (let i = 1; i <= 10; i++) {
  await B.touch('touchMove', from.x + ((to.x - from.x) * i) / 10, from.y + ((to.y - from.y) * i) / 10)
  await sleep(25)
}
ok(await B.waitFor(`document.querySelectorAll('[data-testid="list-drop-line"]').length >= 1`), 'kéo qua danh sách: hiện vạch xanh chỉ chỗ thả')
await B.shot('shot-touch-list.png')
await B.touch('touchEnd')
ok(await B.waitFor(`JSON.stringify(Array.from(document.querySelectorAll('[data-testid="section-list"] [data-list-row]')).map(r=>(r.innerText.match(/Muc [A-Z]/)||['?'])[0])) === ${JSON.stringify(JSON.stringify(['Muc B', 'Muc C', 'Muc A', 'Muc D', 'Muc E']))}`), 'thả: A nằm sau C → B C A D E')
ok(!(await B.has('[data-testid="touch-ghost"]')) && !(await B.has('[data-testid="list-drop-line"]')), 'thả xong: thẻ và vạch chỉ báo biến mất')
ok(same(await B.canvas(), ['Muc B', 'Muc C', 'Muc A', 'Muc D', 'Muc E']), 'trang xem trước đổi theo: B C A D E')

// vuốt nhanh trên danh sách = cuộn, KHÔNG được kéo section
from = await B.center('[data-testid="section-row-1"]')
await B.touch('touchStart', from.x, from.y)
for (let i = 1; i <= 6; i++) { await B.touch('touchMove', from.x, from.y + i * 12); await sleep(15) }
await sleep(500)
await B.touch('touchEnd')
ok(!(await B.has('[data-testid="touch-ghost"]')), 'vuốt nhanh (chưa giữ): không coi là kéo, danh sách vẫn cuộn bình thường')
ok(same(await B.rows(), ['Muc B', 'Muc C', 'Muc A', 'Muc D', 'Muc E']), 'vuốt không làm đổi thứ tự')

// kéo bằng tay cầm trên trang (kéo gần như ngay), thả lên trang
await B.click('[data-pp-sec="rt-E"]')
await B.waitFor(`!!document.querySelector('[data-testid="section-grip"]')`)
from = await B.center('[data-testid="section-grip"]')
const secB = await B.center('[data-pp-sec="rt-D"]', 0.1, false) // section D nằm ngay trên E, đang hiện trong khung nhìn
if (process.env.DEBUG_GRIP) console.log('    [grip] from', JSON.stringify(from), 'secB', JSON.stringify(secB), 'hit:', await B.ev(`(()=>{const e=document.elementFromPoint(${from.x},${from.y}); return e ? e.tagName + ' ' + (e.dataset.testid||'') + ' ' + (e.closest('[data-testid=section-grip]')?'(in grip)':'(NOT in grip)') : 'null'})()`))
await B.touch('touchStart', from.x, from.y)
await sleep(180)
if (process.env.DEBUG_GRIP) console.log('    [grip] after hold: ghost =', await B.has('[data-testid="touch-ghost"]'))
for (let i = 1; i <= 12; i++) { await B.touch('touchMove', from.x + ((secB.x - from.x) * i) / 12, from.y + ((secB.y - from.y) * i) / 12); await sleep(25) }
if (process.env.DEBUG_GRIP) console.log('    [grip] after move: ghost =', await B.has('[data-testid="touch-ghost"]'), 'drop-lines =', await B.ev(`document.querySelectorAll('[data-testid="drop-line"]').length`), 'hit at target:', await B.ev(`(()=>{const e=document.elementFromPoint(${secB.x},${secB.y}); return e ? e.tagName + ' sec=' + (e.closest('[data-pp-sec]')?.dataset.ppSec||'none') : 'null'})()`))
ok(await B.waitFor(`!!document.querySelector('[data-testid="touch-ghost"]') && document.querySelectorAll('[data-testid="drop-line"]').length >= 1`), 'kéo tay cầm trên trang: hiện thẻ + vạch chỉ chỗ thả trên trang')
await B.shot('shot-touch-canvas.png')
await B.touch('touchEnd')
ok(await B.waitFor(`JSON.stringify(Array.from(document.querySelectorAll('[data-pp-sec]')).map(s=>(s.innerText.match(/Muc [A-Z0-9]+/)||['?'])[0])) === ${JSON.stringify(JSON.stringify(['Muc B', 'Muc C', 'Muc A', 'Muc E', 'Muc D']))}`), 'thả E lên trước D: B C A E D')

// kéo thẻ "Câu hỏi thường gặp" từ thư viện vào giữa trang bằng ngón tay
await B.ev(`(()=>{ const t=[...document.querySelectorAll('aside button')].find(b=>/Thêm|Add/.test(b.innerText) && b.className.includes('flex-col')); t && t.click() })()`)
await B.waitFor(`!!document.querySelector('[data-testid="catalog-faq"]')`)
from = await B.center('[data-testid="catalog-faq"]')
to = await B.center('[data-pp-sec="rt-A"]', 0.9, false) // thả xuống nửa dưới của section A
await B.drag(from, to)
ok(await B.waitFor(`document.querySelectorAll('[data-testid="drop-line"]').length >= 1`), 'kéo thẻ thư viện vào trang: hiện vạch chỉ chỗ thả')
await B.touch('touchEnd')
ok(await B.waitFor(`document.querySelectorAll('[data-pp-sec]').length === 6`), 'thả thẻ bằng ngón tay: có thêm 1 section')
const types2 = await B.ev(`Array.from(document.querySelectorAll('[data-pp-sec]')).map(s=>s.dataset.ppType)`)
ok(same(types2, ['richtext', 'richtext', 'richtext', 'faq', 'richtext', 'richtext']), `section mới chèn đúng chỗ, ngay sau A (${types2.join(',')})`)

// chạm nhẹ vào thẻ thư viện (không kéo) vẫn thêm section như cũ; ngay sau khi kéo xong thì KHÔNG tự thêm
await B.ev(`(()=>{ const t=[...document.querySelectorAll('aside button')].find(b=>/Thêm|Add/.test(b.innerText) && b.className.includes('flex-col')); t && t.click() })()`)
await B.waitFor(`!!document.querySelector('[data-testid="catalog-faq"]')`)
ok(await B.ev(`document.querySelectorAll('[data-pp-sec]').length`) === 6, 'sau khi thả, thẻ thư viện không tự thêm thêm một section nữa')
// Tự cuộn: kéo sát mép dưới khung trang thì trang tự cuộn xuống; thả ra ngoài thì huỷ (không thêm section)
await B.ev(`document.querySelector('[data-testid="canvas-scroll"]').scrollTop = 0`)
await B.ev(`(()=>{ const t=[...document.querySelectorAll('aside button')].find(b=>/Thêm|Add/.test(b.innerText) && b.className.includes('flex-col')); t && t.click() })()`)
await B.waitFor(`!!document.querySelector('[data-testid="catalog-faq"]')`)
const scrollBox = await B.ev(`(()=>{const r=document.querySelector('[data-testid="canvas-scroll"]').getBoundingClientRect(); return {x:r.left+r.width/2, bottom:r.bottom, top:r.top}})()`)
from = await B.center('[data-testid="catalog-faq"]')
await B.touch('touchStart', from.x, from.y)
await sleep(450)
await B.touch('touchMove', scrollBox.x, scrollBox.bottom - 20)
await sleep(60)
await B.touch('touchMove', scrollBox.x, scrollBox.bottom - 14)
await sleep(900)
const scrolled = await B.ev(`document.querySelector('[data-testid="canvas-scroll"]').scrollTop`)
ok(scrolled > 40, `kéo sát mép dưới khung trang: trang tự cuộn xuống (scrollTop = ${Math.round(scrolled)})`)
await B.touch('touchMove', scrollBox.x, 4) // ra ngoài mọi vùng thả (thanh công cụ trên cùng)
await sleep(100)
await B.touch('touchEnd')
await sleep(300)
ok(await B.ev(`document.querySelectorAll('[data-pp-sec]').length`) === 6, 'thả ra ngoài vùng thả: huỷ, không thêm section')
ok(!(await B.has('[data-testid="touch-ghost"]')) && !(await B.has('[data-testid="drop-line"]')), 'huỷ xong: thẻ và vạch chỉ báo biến mất')
ok(B.st.errors.length === 0, 'không có lỗi JavaScript: ' + B.st.errors.join(' | '))
B.close()

console.log(fails ? `\n${fails} FAILED` : '\nALL PASSED')
kill()
if (!process.env.KEEP) {
  try { execFileSync('docker', ['exec', 'fb_crm_postgres', 'psql', '-U', 'fbcrm', '-d', 'postgres', '-c', `DROP DATABASE IF EXISTS ${DB}`], { stdio: 'pipe' }) } catch {}
}
process.exit(fails ? 1 : 0)

// Nhấn Alt + phím mũi tên như người dùng (qua CDP, không phải sự kiện giả trong trang)
async function cdpKey(B, key, alt = false) {
  const code = key
  const vk = key === 'ArrowUp' ? 38 : 40
  const modifiers = alt ? 1 : 0
  await B.cdp.send('Input.dispatchKeyEvent', { type: 'rawKeyDown', key, code, windowsVirtualKeyCode: vk, modifiers })
  await B.cdp.send('Input.dispatchKeyEvent', { type: 'keyUp', key, code, windowsVirtualKeyCode: vk, modifiers })
  await sleep(150)
}
