// E2E: đánh giá sản phẩm + video khách review (backend thật, web build thật, Edge headless điều khiển bằng CDP).
//   node scripts/e2e-reviews.mjs [thư-mục-tạm]
// Cần: Docker với container Postgres `fb_crm_postgres` (tạo + xoá database tạm fbcrm_rev_e2e), Go, Node, Microsoft Edge (EDGE_PATH nếu khác mặc định).
// Dựng: go build backend → PORT 18291; vite build web → vite preview cổng 4274; Edge headless điều khiển bằng WebSocket thuần của Node.
// Kiểm tra: trang sản phẩm (điểm ★, lọc, xem thêm, xem ảnh lớn, nhãn nguồn), section video (phát khi bấm, bỏ link sai),
// trang quản lý đánh giá (lọc, ẩn hàng loạt, thêm tay, sửa, nhập CSV hai bước), trình chỉnh sửa xem trước đánh giá thật.
// Biến môi trường: DEBUG=1 (in lỗi console / mạng), KEEP=1 (không xoá database tạm khi xong),
//   S3_E2E=1 (dùng kho S3 thử ở cổng 18000 để thử tải video lên thật: docker run scality/s3server như docs/media-storage.md, bucket `pp-e2e` tạo sẵn).
//   Không đặt S3_E2E thì kiểm tra trạng thái “chưa cấu hình kho”: nút tải video bị khoá kèm hướng dẫn.
import { spawn, execFileSync } from 'node:child_process'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const SP = path.resolve(process.argv[2] || path.join(os.tmpdir(), 'pp-e2e-reviews'))
fs.mkdirSync(SP, { recursive: true })
const REPO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..')
const API = 'http://localhost:18291/api/v1'
const WEB = 'http://localhost:4274'
const EDGE = process.env.EDGE_PATH || 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe'
const DB = 'fbcrm_rev_e2e'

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
  if (!r.ok) throw new Error(`${method} ${p} -> ${r.status} ${text.slice(0, 300)}`)
  return data
}

// ------------------------------------------------------------ dựng môi trường
function setup() {
  execFileSync('docker', ['exec', 'fb_crm_postgres', 'psql', '-U', 'fbcrm', '-d', 'postgres', '-c', `DROP DATABASE IF EXISTS ${DB}`, '-c', `CREATE DATABASE ${DB}`], { stdio: 'pipe' })
  execFileSync('go', ['build', '-o', path.join(SP, 'server.exe'), './cmd/server'], { cwd: REPO + '/backend-go', stdio: 'inherit' })
  const s3 = process.env.S3_E2E ? { S3_ENDPOINT: 'http://localhost:18000', S3_REGION: 'us-east-1', S3_BUCKET: 'pp-e2e', S3_ACCESS_KEY_ID: 'accessKey1', S3_SECRET_ACCESS_KEY: 'verySecretKey1', S3_PUBLIC_BASE_URL: 'http://localhost:18000/pp-e2e' } : {}
  const env = { ...process.env, ...s3, PORT: '18291', DATABASE_URL: `postgres://fbcrm:fbcrm_secret_password@localhost:5432/${DB}?sslmode=disable`, JWT_SECRET: 'e2e-secret', FRONTEND_URL: WEB }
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
  const prev = spawn('npx', ['vite', 'preview', '--outDir', path.join(SP, 'dist'), '--port', '4274', '--strictPort'], { cwd: REPO + '/web-vue', env, stdio: 'pipe', shell: true })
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
  const port = 9360 + ++edgeN
  const profile = path.join(SP, 'edge-profile-' + Date.now() + '-' + edgeN)
  fs.rmSync(profile, { recursive: true, force: true })
  const proc = spawn(EDGE, ['--headless=new', `--remote-debugging-port=${port}`, `--user-data-dir=${profile}`, '--no-first-run', '--disable-gpu', `--window-size=${opts.w || 1280},${opts.h || 900}`, 'about:blank'], { stdio: 'ignore' })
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
  const errors = []
  cdp.on((m, p) => {
    if (m === 'Runtime.exceptionThrown') errors.push((p.exceptionDetails?.exception?.description || p.exceptionDetails?.text || '').slice(0, 300))
    if (process.env.DEBUG) {
      if (m === 'Runtime.consoleAPICalled') console.log('    [console.' + p.type + ']', (p.args || []).map((a) => a.value ?? a.description ?? '').join(' ').slice(0, 300))
      if (m === 'Runtime.exceptionThrown') console.log('    [exception]', (p.exceptionDetails?.exception?.description || p.exceptionDetails?.text || '').slice(0, 400))
      if (m === 'Network.responseReceived' && p.response.status >= 400) console.log('    [http ' + p.response.status + ']', p.response.url)
    }
  })
  await cdp.send('Page.enable'); await cdp.send('Runtime.enable'); await cdp.send('Network.enable'); await cdp.send('DOM.enable')
  await cdp.send('Network.setCacheDisabled', { cacheDisabled: true })
  const B = {
    cdp, errors,
    async goto(url) { await cdp.send('Page.navigate', { url }); await sleep(500) },
    async ev(expr) { const r = await cdp.send('Runtime.evaluate', { expression: expr, awaitPromise: true, returnByValue: true }); if (r.exceptionDetails) throw new Error(r.exceptionDetails.text + ' ' + (r.exceptionDetails.exception?.description || '')); return r.result.value },
    async waitFor(expr, ms = 10000) { const t0 = Date.now(); while (Date.now() - t0 < ms) { try { if (await B.ev(expr)) return true } catch {} await sleep(150) } return false },
    async click(sel) { return B.ev(`(()=>{const e=document.querySelector(${JSON.stringify(sel)}); if(!e) return false; e.click(); return true})()`) },
    count(sel) { return B.ev(`document.querySelectorAll(${JSON.stringify(sel)}).length`) },
    text(sel) { return B.ev(`(document.querySelector(${JSON.stringify(sel)})||{}).innerText||''`) },
    exists(sel) { return B.ev(`!!document.querySelector(${JSON.stringify(sel)})`) },
    // gõ vào ô (input / textarea / select) theo cách Vue nhận được
    set(sel, v) {
      return B.ev(`(()=>{const e=document.querySelector(${JSON.stringify(sel)}); if(!e) return false;
        const proto=e.tagName==='TEXTAREA'?HTMLTextAreaElement.prototype:e.tagName==='SELECT'?HTMLSelectElement.prototype:HTMLInputElement.prototype;
        Object.getOwnPropertyDescriptor(proto,'value').set.call(e,${JSON.stringify(v)});
        e.dispatchEvent(new Event(e.tagName==='SELECT'?'change':'input',{bubbles:true})); return true})()`)
    },
    async file(sel, filePath) {
      const { root } = await cdp.send('DOM.getDocument', { depth: 0 })
      const { nodeId } = await cdp.send('DOM.querySelector', { nodeId: root.nodeId, selector: sel })
      if (!nodeId) return false
      await cdp.send('DOM.setFileInputFiles', { files: [filePath], nodeId })
      return true
    },
    close() { try { ws.close() } catch {} try { proc.kill() } catch {} }
  }
  return B
}

// ------------------------------------------------------------ dữ liệu mẫu
const IMG = 'https://example.com/review-photo.jpg'
const YT = 'https://www.youtube.com/watch?v=dQw4w9WgXcQ'
const TT = 'https://www.tiktok.com/@shop/video/7234567890123456789'

setup()
await waitServer()
const reg = await api('POST', '/auth/register', { full_name: 'E2E', email: 'e2e-rev@example.com', password: 'secret123' })
const token = reg.token
const sres = await api('POST', '/storefront/sites', { site_title: 'Shop Review', slug: 'shop-review' }, token)
const site = sres.site || sres
const siteId = site.id
const slug = site.slug || 'shop-review'
const mk = async (name, price) => (await api('POST', `/storefront/sites/${siteId}/products`, { name, price, stock: -1, is_active: true }, token)).product?.id
const pA = await mk('Ao Review A', 150000)
const pB = await mk('Giay Review B', 250000)
const pC = await mk('Non Review C', 90000)
const R = (productId, o) => api('POST', `/storefront/sites/${siteId}/reviews`, { product_id: productId, author_name: 'Khach', rating: 5, body: 'Tot', ...o }, token)

// Sản phẩm A: 8 đánh giá (1 ẩn, 1 ghim, 1 có ảnh, 1 có video) → 7 hiện
await R(pA, { author_name: 'Lan Pinned', rating: 4, body: 'Duoc ghim len dau', is_featured: true, reviewed_at: '2026-01-01' })
await R(pA, { author_name: 'An Photo', rating: 5, body: 'Co anh khach chup', media: [{ type: 'image', url: IMG }], reviewed_at: '2026-03-01' })
await R(pA, { author_name: 'Binh Video', rating: 5, body: 'Co video trai nghiem', media: [{ type: 'video', url: YT }], reviewed_at: '2026-03-02' })
await R(pA, { author_name: 'Chi Ali', rating: 5, body: 'Nhap tu AliExpress', source: 'aliexpress', source_id: 'ae-1', variant: 'Color: Black', country: 'US', reviewed_at: '2026-03-03' })
await R(pA, { author_name: 'Dung', rating: 3, body: 'Tam on', reviewed_at: '2026-03-04' })
await R(pA, { author_name: 'Em', rating: 2, body: 'Chua hai long', reviewed_at: '2026-03-05' })
await R(pA, { author_name: 'Phuc', rating: 5, body: 'Rat tot', reviewed_at: '2026-03-06' })
await R(pA, { author_name: 'Bi An Hidden', rating: 1, body: 'NOI DUNG DANG AN', is_visible: false, reviewed_at: '2026-03-07' })
// Sản phẩm B: 2 đánh giá; sản phẩm C: chưa có
await R(pB, { author_name: 'Gia', rating: 4, body: 'Giay dep' })
await R(pB, { author_name: 'Hoa', rating: 5, body: 'Giay em' })

// Trang chủ: đầu trang + sản phẩm + đánh giá cả cửa hàng + video khách review + chân trang
const blocks = [
  { id: 'h1', type: 'header', enabled: true, data: { brand_name: 'Shop Review', show_brand: true, nav_items: [] } },
  { id: 'rv-home', type: 'reviews', enabled: true, data: { heading: '', source: 'site', per_page: 6, layout: 'grid', show_summary: true, show_filters: true, show_media: true, show_variant: true, show_source: true, show_product: true } },
  { id: 'vr-home', type: 'video_reviews', enabled: true, data: { heading: 'Khach trai nghiem', layout: 'carousel', ratio: '9:16', show_name: true, show_caption: true, items: [
    { name: 'Video YouTube', caption: 'Dung thu 1 tuan', url: YT },
    { name: 'Video TikTok', caption: '', url: TT },
    { name: 'Link sai', caption: '', url: 'https://example.com/not-a-video' }
  ] } },
  { id: 'f1', type: 'footer', enabled: true, data: { company: 'Shop Review', about_text: '', columns: [] } }
]
await api('PUT', `/storefront/sites/${siteId}/draft`, { draft_blocks_json: JSON.stringify(blocks) }, token)
await api('POST', `/storefront/sites/${siteId}/pages`, { template: 'product-default' }, token) // mẫu trang sản phẩm có sẵn section Đánh giá
await api('POST', `/storefront/sites/${siteId}/publish`, {}, token)
console.log(`site ${siteId} slug ${slug} products ${pA}/${pB}/${pC}`)
buildWeb()
await waitWeb()

// ---- A: trang sản phẩm có đánh giá
console.log('\n[A] trang sản phẩm A (7 đánh giá đang hiện)')
let B = await launch()
await B.goto(`${WEB}/s/${slug}/p/${pA}`)
ok(await B.waitFor(`!!document.querySelector('[data-testid="reviews-section"]')`), 'section Đánh giá hiện trong mẫu sản phẩm mặc định')
ok(await B.waitFor(`document.querySelectorAll('[data-testid="review-card"]').length > 0`), 'có thẻ đánh giá')
ok((await B.count('[data-testid="review-card"]')) === 6, 'trang đầu hiện đúng 6 đánh giá (per_page)')
ok(/4[.,]1/.test(await B.text('[data-testid="reviews-summary"]')) && /7/.test(await B.text('[data-testid="reviews-summary"]')), 'điểm trung bình 4.1 và 7 đánh giá (đánh giá ẩn không tính)')
ok(await B.exists('[data-testid="product-rating"]'), 'dòng điểm ★ cạnh tên sản phẩm')
ok(/4[.,]1/.test(await B.text('[data-testid="product-rating"]')), 'dòng điểm ★ ghi 4.1')
const first = await B.ev(`document.querySelector('[data-testid="review-card"]').innerText`)
ok(/Lan Pinned/.test(first), 'đánh giá được ghim nằm đầu tiên')
ok(!(await B.ev(`document.body.innerText.includes('NOI DUNG DANG AN')`)), 'đánh giá đang ẩn KHÔNG hiện cho khách')
ok(await B.exists('[data-testid="reviews-more"]'), 'có nút Xem thêm đánh giá')
await B.click('[data-testid="reviews-more"]')
ok(await B.waitFor(`document.querySelectorAll('[data-testid="review-card"]').length === 7`), 'bấm Xem thêm: hiện đủ 7 đánh giá')
ok(!(await B.exists('[data-testid="reviews-more"]')), 'hết đánh giá thì ẩn nút Xem thêm')
ok(await B.ev(`document.body.innerText.includes('Đánh giá từ AliExpress')`), 'nhãn “Đánh giá từ AliExpress” hiện cho đánh giá nhập từ sàn')
ok(await B.ev(`document.body.innerText.includes('Color: Black')`), 'hiện phân loại khách đã mua')
// lọc
await B.click('[data-testid="reviews-filter-photo"]')
ok(await B.waitFor(`document.querySelectorAll('[data-testid="review-card"]').length === 2`), 'lọc “Có ảnh / video”: 2 đánh giá')
await B.click('[data-testid="reviews-filter-5"]')
ok(await B.waitFor(`document.querySelectorAll('[data-testid="review-card"]').length === 4`), 'lọc 5 sao: 4 đánh giá')
ok(await B.ev(`[...document.querySelectorAll('[data-testid="review-card"]')].every(c=>!/Dung|Em\\b/.test(c.innerText))`), 'lọc 5 sao loại các đánh giá điểm thấp')
await B.click('[data-testid="reviews-filter-5"]') // bấm lại = bỏ lọc
ok(await B.waitFor(`document.querySelectorAll('[data-testid="review-card"]').length === 6`), 'bấm lại chip: bỏ lọc, về trang đầu')
// xem ảnh lớn
await B.click('[data-testid="reviews-filter-photo"]')
await B.waitFor(`document.querySelectorAll('[data-testid="review-media"]').length > 0`)
await B.click('[data-testid="review-media"]')
ok(await B.waitFor(`!!document.querySelector('[data-testid="review-viewer"]')`), 'bấm ảnh / video khách gửi: mở khung xem lớn')
await B.ev(`window.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape'}))`)
ok(await B.waitFor(`!document.querySelector('[data-testid="review-viewer"]')`), 'nhấn Esc đóng khung xem lớn')
ok(B.errors.length === 0, 'không có lỗi JavaScript: ' + B.errors.join(' | '))
B.close()

// ---- B: sản phẩm ít đánh giá / chưa có đánh giá
console.log('\n[B] sản phẩm B (2 đánh giá) và C (chưa có)')
B = await launch()
await B.goto(`${WEB}/s/${slug}/p/${pB}`)
ok(await B.waitFor(`document.querySelectorAll('[data-testid="review-card"]').length === 2`), 'sản phẩm B: 2 đánh giá')
ok(!(await B.exists('[data-testid="reviews-more"]')), 'sản phẩm B: không có nút Xem thêm')
ok(!(await B.ev(`document.body.innerText.includes('Lan Pinned')`)), 'sản phẩm B không lẫn đánh giá của sản phẩm A')
await B.goto(`${WEB}/s/${slug}/p/${pC}`)
ok(await B.waitFor(`!!document.querySelector('[data-testid="product-main"]')`), 'trang sản phẩm C hiện')
await sleep(1200)
ok(!(await B.exists('[data-testid="reviews-section"]')), 'sản phẩm C chưa có đánh giá: section Đánh giá tự ẩn (không để khoảng trống)')
ok(!(await B.exists('[data-testid="product-rating"]')), 'sản phẩm C: không có dòng điểm ★')
B.close()

// ---- C: trang chủ — đánh giá cả cửa hàng + video khách review
console.log('\n[C] trang chủ: đánh giá cả cửa hàng + video khách review')
B = await launch()
await B.goto(`${WEB}/s/${slug}`)
ok(await B.waitFor(`document.querySelectorAll('[data-testid="review-card"]').length > 0`), 'trang chủ hiện đánh giá cả cửa hàng')
ok(await B.ev(`document.body.innerText.includes('Sản phẩm: Ao Review A')`), 'kèm tên sản phẩm được đánh giá')
ok(await B.ev(`document.body.innerText.includes('Customer reviews') || document.body.innerText.includes('Đánh giá của khách hàng')`), 'tiêu đề mặc định của section')
ok(await B.waitFor(`document.querySelectorAll('[data-testid="video-review-tile"]').length === 2`), 'section video: 2 video hợp lệ (link sai bị ẩn với khách)')
ok(!(await B.ev(`document.body.innerText.includes('Link sai')`)), 'mục có link sai không hiện cho khách')
ok(!(await B.exists('[data-testid="video-reviews-section"] iframe')), 'chưa bấm: chưa tải trình phát (trang nhẹ)')
await B.click('[data-testid="video-review-play"]')
ok(await B.waitFor(`!!document.querySelector('[data-testid="video-reviews-section"] iframe')`), 'bấm phát: nạp khung YouTube')
ok(await B.ev(`document.querySelector('[data-testid="video-reviews-section"] iframe').src.startsWith('https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ')`), 'khung nhúng đúng youtube-nocookie + mã video')
ok(await B.ev(`document.querySelector('[data-testid="video-reviews-section"] iframe').hasAttribute('sandbox')`), 'khung nhúng có sandbox')
ok(B.errors.length === 0, 'không có lỗi JavaScript: ' + B.errors.join(' | '))
B.close()

// ---- D: trang quản lý đánh giá
console.log('\n[D] trang quản lý đánh giá (chủ shop)')
B = await launch()
await B.goto(`${WEB}/login`)
await B.ev(`localStorage.setItem('access_token', ${JSON.stringify(token)})`)
await B.goto(`${WEB}/sites/${siteId}/reviews`)
ok(await B.waitFor(`document.querySelectorAll('[data-testid="rv-row"]').length > 0`), 'danh sách đánh giá hiện')
ok((await B.count('[data-testid="rv-row"]')) === 10, 'đủ 10 đánh giá (cả đánh giá đang ẩn)')
await B.set('[data-testid="rv-search"]', 'Bi An Hidden')
ok(await B.waitFor(`document.querySelectorAll('[data-testid="rv-row"]').length === 1`), 'tìm theo tên: 1 kết quả')
await B.set('[data-testid="rv-search"]', '')
await B.waitFor(`document.querySelectorAll('[data-testid="rv-row"]').length === 10`)
await B.set('[data-testid="rv-product-filter"]', String(pB))
ok(await B.waitFor(`document.querySelectorAll('[data-testid="rv-row"]').length === 2`), 'lọc theo sản phẩm B: 2 đánh giá')
await B.set('[data-testid="rv-product-filter"]', '')
await B.waitFor(`document.querySelectorAll('[data-testid="rv-row"]').length === 10`)

// ẩn một đánh giá bằng nút mắt → khách không còn thấy
await B.set('[data-testid="rv-search"]', 'Phuc')
await B.waitFor(`document.querySelectorAll('[data-testid="rv-row"]').length === 1`)
await B.click('[data-testid="rv-toggle"]')
ok(await B.waitFor(`/Đang ẩn|Hidden/.test(document.querySelector('[data-testid="rv-row"]').innerText)`), 'ẩn một đánh giá: hiện nhãn “Đang ẩn”')
const pub = await (await fetch(`${API}/storefront/public/reviews?slug=${slug}&pid=${pA}&limit=30`)).json()
ok(pub.total === 6 && !pub.reviews.some((r) => r.name === 'Phuc'), 'API công khai không còn trả đánh giá vừa ẩn (còn 6)')
await B.click('[data-testid="rv-toggle"]') // hiện lại
await B.waitFor(`!/Đang ẩn|Hidden/.test(document.querySelector('[data-testid="rv-row"]').innerText)`)
await B.set('[data-testid="rv-search"]', '')
await B.waitFor(`document.querySelectorAll('[data-testid="rv-row"]').length === 10`)

// thêm tay một đánh giá
await B.click('[data-testid="open-create"]')
ok(await B.waitFor(`!!document.querySelector('[data-testid="review-edit-dialog"]')`), 'mở hộp Thêm đánh giá')
await B.set('[data-testid="re-product"]', String(pC))
await B.set('[data-testid="re-author"]', 'Khach Moi E2E')
await B.set('[data-testid="re-body"]', 'Danh gia them bang tay')
await B.click('[data-testid="re-stars"] button:nth-child(4)') // 4 sao
await B.click('[data-testid="re-save"]')
ok(await B.waitFor(`!document.querySelector('[data-testid="review-edit-dialog"]')`), 'lưu xong đóng hộp')
ok(await B.waitFor(`document.querySelectorAll('[data-testid="rv-row"]').length === 11`), 'danh sách có thêm đánh giá mới (11)')
const pubC = await (await fetch(`${API}/storefront/public/reviews?slug=${slug}&pid=${pC}`)).json()
ok(pubC.total === 1 && pubC.reviews[0].rating === 4 && pubC.reviews[0].source === 'manual', 'API công khai: sản phẩm C có 1 đánh giá 4 sao, nguồn “manual”')

// sửa
await B.set('[data-testid="rv-search"]', 'Khach Moi E2E')
await B.waitFor(`document.querySelectorAll('[data-testid="rv-row"]').length === 1`)
await B.click('[data-testid="rv-edit"]')
await B.waitFor(`!!document.querySelector('[data-testid="review-edit-dialog"]')`)
await B.set('[data-testid="re-body"]', 'Da sua noi dung')
await B.click('[data-testid="re-save"]')
await B.waitFor(`!document.querySelector('[data-testid="review-edit-dialog"]')`)
ok(await B.waitFor(`document.querySelector('[data-testid="rv-row"]')?.innerText.includes('Da sua noi dung')`), 'sửa đánh giá: nội dung mới hiện trong danh sách')
await B.set('[data-testid="rv-search"]', '')
await B.waitFor(`document.querySelectorAll('[data-testid="rv-row"]').length === 11`)

// nhập CSV hai bước (xem trước → chọn → lưu)
const csvPath = path.join(SP, 'reviews.csv').replace(/\\/g, '/')
fs.writeFileSync(csvPath, 'Reviewer Name,Rating,Review,Date,Variant\nCSV Mot,5,"Hang dep, dung nhu mo ta",2026-02-01,Den\nCSV Hai,2,Hoi thất vọng,2026-02-02,\nCSV Ba,4,Dung on,2026-02-03,Trang\n', 'utf8')
await B.click('[data-testid="open-import"]')
ok(await B.waitFor(`!!document.querySelector('[data-testid="review-import-dialog"]')`), 'mở hộp Nhập đánh giá')
await B.click('[data-testid="ri-tab-csv"]')
await B.set('[data-testid="ri-product"]', String(pB))
ok(await B.file('[data-testid="ri-csv-file"]', csvPath), 'chọn file CSV')
await B.waitFor(`document.body.innerText.includes('reviews.csv')`)
await B.click('[data-testid="ri-translate"]') // tắt dịch AI (không có khoá AI trong môi trường thử)
await B.click('[data-testid="ri-run"]')
ok(await B.waitFor(`document.querySelectorAll('[data-testid="ri-list"] li').length === 3`), 'bước 1: xem trước 3 đánh giá từ CSV (chưa lưu gì)')
const before = await (await fetch(`${API}/storefront/public/reviews?slug=${slug}&pid=${pB}`)).json()
ok(before.total === 2, 'xem trước KHÔNG lưu: sản phẩm B vẫn 2 đánh giá')
await B.click('[data-testid="ri-pick-1"]') // bỏ đánh giá 2 sao
ok(await B.waitFor(`document.querySelector('[data-testid="ri-save"]').innerText.includes('2')`), 'bỏ chọn một đánh giá: nút Lưu ghi 2')
await B.click('[data-testid="ri-save"]')
ok(await B.waitFor(`!!document.querySelector('[data-testid="ri-result"]')`), 'bước 2: lưu xong hiện kết quả')
ok(await B.ev(`document.querySelector('[data-testid="ri-result"]').innerText.includes('2')`), 'kết quả: đã thêm 2 đánh giá')
await B.click('[data-testid="ri-done"]')
const after = await (await fetch(`${API}/storefront/public/reviews?slug=${slug}&pid=${pB}&limit=30`)).json()
ok(after.total === 4 && after.reviews.some((r) => r.name === 'CSV Mot' && r.body === 'Hang dep, dung nhu mo ta' && r.source === 'other'), 'API công khai: sản phẩm B có 4 đánh giá, CSV Mot đủ dấu phẩy, nguồn “other”')
ok(!after.reviews.some((r) => r.name === 'CSV Hai'), 'đánh giá bị bỏ chọn không được lưu')
// nhập lại cùng file: các đánh giá đã có phải bị đánh dấu trùng và bỏ chọn sẵn
await B.waitFor(`!document.querySelector('[data-testid="review-import-dialog"]')`)
await B.click('[data-testid="open-import"]')
await B.waitFor(`!!document.querySelector('[data-testid="review-import-dialog"]')`)
await B.click('[data-testid="ri-tab-csv"]')
await B.set('[data-testid="ri-product"]', String(pB))
await B.file('[data-testid="ri-csv-file"]', csvPath)
await B.waitFor(`document.body.innerText.includes('reviews.csv')`)
await B.click('[data-testid="ri-translate"]')
await B.click('[data-testid="ri-run"]')
ok(await B.waitFor(`document.querySelectorAll('[data-testid="ri-list"] li').length === 3`), 'nhập lại cùng file: vẫn xem trước 3 dòng')
ok(await B.ev(`(document.querySelector('[data-testid="ri-list"]').innerText.match(/Đã có trong cửa hàng|Already in the store/g) || []).length === 2`), 'hai dòng đã nhập được đánh dấu “Đã có trong cửa hàng”')
ok(await B.ev(`document.querySelector('[data-testid="ri-save"]').innerText.includes('1')`), 'các dòng trùng bị bỏ chọn sẵn (chỉ còn 1 dòng mới)')
ok(B.errors.length === 0, 'không có lỗi JavaScript: ' + B.errors.join(' | '))
B.close()

// ---- E: trình chỉnh sửa xem trước đánh giá thật
console.log('\n[E] trình chỉnh sửa website')
B = await launch({ w: 1500, h: 1000 })
await B.goto(`${WEB}/login`)
await B.ev(`localStorage.setItem('access_token', ${JSON.stringify(token)})`)
await B.goto(`${WEB}/sites/${siteId}/edit`)
ok(await B.waitFor(`!!document.querySelector('[data-pp-type="reviews"]')`, 20000), 'trình chỉnh sửa hiện section Đánh giá')
ok(await B.waitFor(`document.querySelectorAll('[data-pp-type="reviews"] [data-testid="review-card"]').length > 0`, 15000), 'xem trước đọc đánh giá thật (kể cả khi chưa xuất bản lại)')
ok(await B.waitFor(`document.querySelectorAll('[data-pp-type="video_reviews"] [data-testid="video-review-tile"]').length === 3`), 'xem trước video: hiện đủ 3 mục (kể cả mục link sai để sửa)')
ok(await B.ev(`document.querySelector('[data-pp-type="video_reviews"]').innerText.includes('chưa hỗ trợ') || document.querySelector('[data-pp-type="video_reviews"]').innerText.toLowerCase().includes('not supported')`), 'mục link sai có cảnh báo trong trình chỉnh sửa')
await B.click('[data-pp-type="reviews"]')
ok(await B.waitFor(`!!document.querySelector('[data-testid="rv-source"]')`), 'chọn section: cột phải có cài đặt “Hiện đánh giá của”')
ok(await B.exists('[data-testid="rv-show-source"]'), 'có công tắc ghi nguồn đánh giá')
await B.click('[data-pp-type="video_reviews"]')
ok(await B.waitFor(`document.querySelectorAll('[data-testid="vr-item"]').length === 3`), 'chọn section video: liệt kê 3 mục để sửa')
const st = await B.ev(`document.querySelectorAll('[data-testid="vr-item"]')[2].innerText`)
ok(/chưa hỗ trợ|not supported/i.test(st), 'mục link sai báo “Chưa hỗ trợ link này”')
ok(B.errors.length === 0, 'không có lỗi JavaScript: ' + B.errors.join(' | '))
B.close()


// ---- F: tải video từ máy lên (cần kho R2/S3; không có thì nút bị khoá kèm hướng dẫn)
console.log('\n[F] tải video từ máy lên' + (process.env.S3_E2E ? ' (kho S3 thử)' : ' (chưa cấu hình kho)'))
const mp4Path = path.join(SP, 'sample.mp4').replace(/\\/g, '/')
// "ftyp" ở byte 4..8 là đủ để máy chủ nhận ra MP4 (trình duyệt không phát được nhưng không cần)
fs.writeFileSync(mp4Path, Buffer.concat([Buffer.from([0, 0, 0, 24]), Buffer.from('ftypmp42'), Buffer.alloc(4), Buffer.from('mp42isom'), Buffer.alloc(2048, 7)]))
B = await launch({ w: 1500, h: 1000 })
await B.goto(`${WEB}/login`)
await B.ev(`localStorage.setItem('access_token', ${JSON.stringify(token)})`)
await B.goto(`${WEB}/sites/${siteId}/reviews`)
await B.waitFor(`!!document.querySelector('[data-testid="open-create"]')`)
await B.click('[data-testid="open-create"]')
ok(await B.waitFor(`!!document.querySelector('[data-testid="re-video-upload"]')`), 'hộp Thêm đánh giá có nút Tải video lên')
if (!process.env.S3_E2E) {
  ok(await B.waitFor(`!!document.querySelector('[data-testid="re-video-hint"]')`), 'chưa có kho: hiện hướng dẫn bật R2/S3 (vẫn dán link được)')
  ok(await B.ev(`document.querySelector('[data-testid="re-video-upload"] input').disabled`), 'chưa có kho: nút tải video bị khoá')
} else {
  ok(await B.waitFor(`!document.querySelector('[data-testid="re-video-upload"] input').disabled`), 'có kho: nút tải video dùng được')
  ok(!(await B.exists('[data-testid="re-video-hint"]')), 'có kho: không hiện hướng dẫn')
  await B.set('[data-testid="re-author"]', 'Khach Video Upload')
  await B.set('[data-testid="re-body"]', 'Danh gia co video tai tu may len')
  ok(await B.file('[data-testid="re-video-upload"] input', mp4Path), 'chọn file video từ máy')
  ok(await B.waitFor(`document.querySelectorAll('[data-testid="re-media-item"][data-media-type="video"]').length === 1`, 20000), 'tải lên xong: video xuất hiện trong danh sách đính kèm')
  await B.click('[data-testid="re-save"]')
  ok(await B.waitFor(`!document.querySelector('[data-testid="review-edit-dialog"]')`), 'lưu đánh giá có video')
  const adm = await (await fetch(`${API}/storefront/sites/${siteId}/reviews?q=Video%20Upload`, { headers: { Authorization: 'Bearer ' + token } })).json()
  const vm = adm.reviews?.[0]?.media?.[0]
  ok(vm && vm.type === 'video' && /^http:\/\/localhost:18000\/pp-e2e\/sites\/\d+\/\d+\/[\w-]+\.mp4$/.test(vm.url), `video lưu ở kho ngoài, link .mp4 công khai (${vm?.url})`)
  const got = await fetch(vm.url)
  ok(got.status === 200 || got.status === 403, `file đã nằm trong kho (HTTP ${got.status})`)
  // section Video khách review: tải lên ngay trong ô cài đặt
  await B.goto(`${WEB}/sites/${siteId}/edit`)
  await B.waitFor(`!!document.querySelector('[data-pp-type="video_reviews"]')`, 20000)
  await B.click('[data-pp-type="video_reviews"]')
  ok(await B.waitFor(`document.querySelectorAll('[data-testid="vr-item"]').length === 3`), 'mở cài đặt section video')
  ok(!(await B.exists('[data-testid="vr-upload-hint"]')), 'có kho: không hiện hướng dẫn trong cài đặt section')
  await B.file('[data-testid="vr-upload"] input', mp4Path)
  ok(await B.waitFor(`/localhost:18000\\/pp-e2e\\/.*\\.mp4$/.test(document.querySelector('[data-testid="vr-url"]').value)`, 20000), 'section video: tải file lên điền sẵn link .mp4 của kho')
}
ok(B.errors.length === 0, 'không có lỗi JavaScript: ' + B.errors.join(' | '))
B.close()

console.log(fails ? `\n${fails} FAILED` : '\nALL PASSED')
kill()
if (!process.env.KEEP) {
  try { execFileSync('docker', ['exec', 'fb_crm_postgres', 'psql', '-U', 'fbcrm', '-d', 'postgres', '-c', `DROP DATABASE IF EXISTS ${DB} WITH (FORCE)`], { stdio: 'pipe' }) } catch {}
}
process.exit(fails ? 1 : 0)
