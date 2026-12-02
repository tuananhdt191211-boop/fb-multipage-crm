// E2E: kiểm tra SEO toàn website (điểm, sửa nhanh, bản nháp / đã xuất bản, CSV, AI chưa cấu hình), đúng một thẻ H1 mỗi trang,
// và thư viện theme mặc định (áp dụng, hoàn tác, tuỳ chỉnh nhanh, lưu + xuất bản ra web công khai) — backend thật, web build thật, Edge headless qua CDP.
//   node scripts/e2e-seo-theme.mjs [thư-mục-tạm]
// Cần: Docker với container Postgres `fb_crm_postgres` (tạo + xoá database tạm fbcrm_seotheme_e2e), Go, Node, Microsoft Edge (EDGE_PATH nếu khác mặc định).
// Dựng: go build backend → PORT 18295; vite build web → vite preview cổng 4278.
// Biến môi trường: DEBUG=1, KEEP=1 (không xoá database tạm), SHOT=1 (chụp màn hình ra thư mục tạm: shot-*.png).
import { spawn, execFileSync } from 'node:child_process'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const SP = path.resolve(process.argv[2] || path.join(os.tmpdir(), 'pp-e2e-seotheme'))
fs.mkdirSync(SP, { recursive: true })
const REPO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..')
const API = 'http://localhost:18295/api/v1'
const WEB = 'http://localhost:4278'
const EDGE = process.env.EDGE_PATH || 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe'
const DB = 'fbcrm_seotheme_e2e'
const SLUG = 'seo-shop'

let fails = 0
const ok = (cond, msg) => {
  console.log((cond ? '  ✓ ' : '  ✗ FAIL: ') + msg)
  if (!cond) fails++
}
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
const procs = []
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
  const env = { ...process.env, PORT: '18295', DATABASE_URL: `postgres://fbcrm:fbcrm_secret_password@localhost:5432/${DB}?sslmode=disable`, JWT_SECRET: 'e2e-secret', FRONTEND_URL: WEB }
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
  procs.push(spawn('npx', ['vite', 'preview', '--outDir', path.join(SP, 'dist'), '--port', '4278', '--strictPort'], { cwd: REPO + '/web-vue', env, stdio: 'pipe', shell: true }))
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
  const port = 9500 + ++edgeN
  const profile = path.join(SP, 'edge-profile-' + Date.now() + '-' + edgeN)
  fs.rmSync(profile, { recursive: true, force: true })
  const proc = spawn(EDGE, ['--headless=new', `--remote-debugging-port=${port}`, `--user-data-dir=${profile}`, '--no-first-run', '--disable-gpu', `--window-size=${opts.w || 1440},${opts.h || 1000}`, 'about:blank'], { stdio: 'ignore' })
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
    if (m === 'Page.javascriptDialogOpening') cdp.send('Page.handleJavaScriptDialog', { accept: true }).catch(() => {})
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
const words = (n, w = 'thảo') => Array.from({ length: n }, (_, i) => `${w}${i % 7 ? '' : ' dược'}`).join(' ')
const para = (n) => Array.from({ length: n }, (_, i) => ['da', 'khoẻ', 'mềm', 'mịn', 'tự', 'nhiên', 'an', 'toàn'][i % 8]).join(' ')

setup()
await waitServer()
const reg = await api('POST', '/auth/register', { full_name: 'E2E', email: 'e2e-seo@example.com', password: 'secret123' })
const token = reg.token
const sres = await api('POST', '/storefront/sites', { site_title: 'Shop SEO', slug: SLUG }, token)
const siteId = (sres.site || sres).id
const S = `/storefront/sites/${siteId}`
const got = await api('GET', S, null, token)
const homeId = got.pages.find((p) => p.kind === 'home').id

const aboutId = (await api('POST', `${S}/pages`, { template: 'about' }, token)).page.id
const aboutSlug = (await api('GET', `${S}/pages`, null, token)).pages.find((p) => p.id === aboutId).slug
const mkBlock = (id, type, data) => ({ id, type, enabled: true, data })
const homeBlocks = [
  mkBlock('hero1', 'hero', { title: 'Mỹ phẩm thảo dược', subtitle: 'Chăm sóc làn da nhạy cảm bằng thành phần thiên nhiên, dịu nhẹ và an toàn cho cả gia đình bạn mỗi ngày.', button_text: 'Mua ngay', button_link: '#products' }),
  mkBlock('rich1', 'richtext', { heading: 'Vì sao chọn chúng tôi', body: para(170) }),
  mkBlock('faq1', 'faq', { heading: 'Câu hỏi thường gặp', items: [{ q: 'Giao hàng bao lâu?', a: 'Từ 2 đến 4 ngày làm việc trên toàn quốc.' }, { q: 'Có được đổi trả không?', a: 'Có, trong vòng 7 ngày nếu sản phẩm lỗi.' }] })
]
const aboutBlocks = [mkBlock('rich2', 'richtext', { heading: 'Câu chuyện của chúng tôi', body: para(70) })] // không có hero: tiêu đề Văn bản được nâng thành H1
await api('PUT', `${S}/draft`, { pages: [{ id: homeId, draft_blocks_json: JSON.stringify(homeBlocks) }, { id: aboutId, draft_blocks_json: JSON.stringify(aboutBlocks) }] }, token)

const p1 = (await api('POST', `${S}/products`, { name: 'Kem dưỡng ẩm', price: 250000, stock: 20, is_active: true, description: `<p>${para(90)}</p>`, image_url: 'https://cdn.example.com/kem.jpg', sku: 'KEM-01' }, token)).product
const p2 = (await api('POST', `${S}/products`, { name: 'Sản phẩm mỏng', price: 0, stock: 5, is_active: true }, token)).product
const cat = (await api('POST', `${S}/categories`, { name: 'Chăm sóc da', description: 'Các sản phẩm dưỡng da mặt, cơ thể, chiết xuất thảo dược an toàn.' }, token)).category
await api('PUT', `${S}/categories/${cat.id}/products`, { product_ids: [p1.id] }, token)
await api('POST', `${S}/publish`, {}, token)
console.log(`site ${siteId} home ${homeId} about ${aboutId}/${aboutSlug} products ${p1.id},${p2.id}`)
buildWeb()
await waitWeb()

const open = async (B, p) => {
  await B.goto(`${WEB}/login`)
  await B.ev(`localStorage.setItem('access_token', ${JSON.stringify(token)})`)
  await B.goto(`${WEB}${p}`)
}
const auditData = (source) => api('GET', `${S}/seo/audit?source=${source}`, null, token)
const entity = (rep, group, name) => rep[group].find((e) => e.name === name)
const chk = (e, id) => (e.checks.find((c) => c.id === id) || {})

// ---- A: trang kiểm tra SEO ----------------------------------------------------------------------------------------
console.log('\n[A] trang Kiểm tra SEO')
let B = await launch()
await open(B, `/sites/${siteId}/seo`)
ok(await B.waitFor(`!!document.querySelector('[data-testid="audit-score"]')`, 20000), 'trang kiểm tra SEO tải xong, có điểm tổng')
const score = Number(await B.text('[data-testid="audit-score"]'))
ok(score > 0 && score < 100, `điểm tổng hợp lý: ${score}`)
ok(['A', 'B', 'C', 'D'].includes(await B.text('[data-testid="audit-grade"]')), 'có hạng A–D')
ok((await B.count('[data-testid="audit-issue"]')) >= 2, 'có danh sách "Nên sửa trước"')
ok((await B.text('[data-testid="audit-sitemap"]')).endsWith('/sitemap.xml'), 'hiện địa chỉ sơ đồ website (sitemap)')
ok((await B.count('[role="tab"]')) === 5, 'có 5 thẻ: Tổng quan, Toàn website, Trang, Sản phẩm, Danh mục')
await B.shot('shot-audit-overview.png')

// bấm một vấn đề → nhảy sang đúng thẻ và lọc
const prodIssue = await B.ev(`(()=>{const e=[...document.querySelectorAll('[data-testid="audit-issue"]')].find(b=>b.dataset.key.startsWith('p')); if(!e) return ''; const k=e.dataset.key; e.click(); return k})()`)
ok(prodIssue !== '' && (await B.waitFor(`document.querySelector('[data-testid="audit-list-products"]') !== null`)), `bấm vấn đề "${prodIssue}" → sang thẻ Sản phẩm`)
ok(await B.has('[data-testid="audit-clear-issue"]'), 'đang lọc theo vấn đề, có nút "Bỏ lọc"')
await B.click('[data-testid="audit-clear-issue"]')

// trang: sửa nhanh tiêu đề + mô tả → lưu vào BẢN NHÁP
await B.click('[data-testid="audit-tab-pages"]')
await B.set('[data-testid="audit-filter"]', 'all')
ok(await B.waitFor(`document.querySelectorAll('[data-testid="audit-list-pages"] > li[data-kind="page"]').length === 2`), 'thẻ Trang có 2 trang (trang chủ + Giới thiệu)')
const aboutKey = `[data-testid="audit-entity-page-${aboutId}"]`
await B.click('[data-testid="audit-show-passed"]') // hiện cả mục đã đạt
await B.click(`${aboutKey} [data-testid="audit-entity-toggle"]`)
ok(await B.waitFor(`!!document.querySelector('${aboutKey} [data-testid="audit-editor"]')`), 'mở trang Giới thiệu: có khung sửa nhanh')
ok((await B.ev(`document.querySelector('${aboutKey} [data-testid="audit-check-h1"]').dataset.v`)) === 'promoted', 'trang không có hero: báo H1 lấy từ section Văn bản')
const newTitle = 'Giới thiệu thương hiệu mỹ phẩm thảo dược Việt'
const newDesc = 'Câu chuyện, sứ mệnh và quy trình làm ra mỹ phẩm thảo dược an toàn cho làn da nhạy cảm của gia đình bạn.'
await B.set(`${aboutKey} [data-testid="audit-title"]`, newTitle)
await B.set(`${aboutKey} [data-testid="audit-desc"]`, newDesc)
await B.click(`${aboutKey} [data-testid="audit-save"]`)
ok(await B.waitFor(`/bản nháp|draft/i.test((document.querySelector('[data-testid="audit-flash"]')||{}).innerText||'')`), 'lưu xong: báo đã lưu vào bản nháp')
const dr = await auditData('draft')
const pb = await auditData('published')
ok(entity(dr, 'pages', 'Giới thiệu')?.seo_title === newTitle || dr.pages.find((p) => p.id === aboutId).seo_title === newTitle, 'bản nháp có tiêu đề mới')
ok(pb.pages.find((p) => p.id === aboutId).seo_title === '', 'bản đã xuất bản CHƯA đổi (phải bấm Xuất bản)')
ok(chk(dr.pages.find((p) => p.id === aboutId), 'title').v === 'custom', 'kiểm tra lại: mục tiêu đề chuyển sang "riêng"')
await B.shot('shot-audit-page-editor.png')

// AI chưa cấu hình → báo lỗi dễ hiểu, không vỡ trang
await B.click(`${aboutKey} [data-testid="audit-ai"]`)
ok(await B.waitFor(`!!document.querySelector('${aboutKey} [data-testid="audit-error"]')`, 15000), 'AI chưa cấu hình: hiện thông báo lỗi dễ hiểu')

// xem bản đã xuất bản: không sửa nhanh được
const reloaded = async () => { await sleep(350); return B.waitFor(`!!document.querySelector('[data-testid="audit-summary"]') && !!document.querySelector('[role="tab"]')`, 15000) }
await B.click('[data-testid="audit-source-published"]')
await reloaded()
await B.click('[data-testid="audit-tab-pages"]')
await B.set('[data-testid="audit-filter"]', 'all')
await B.waitFor(`!!document.querySelector('${aboutKey}')`)
await B.click(`${aboutKey} [data-testid="audit-entity-toggle"]`)
ok(await B.waitFor(`!!document.querySelector('${aboutKey} [data-testid="audit-serp"]')`) && !(await B.has(`${aboutKey} [data-testid="audit-editor"]`)), 'xem bản đã xuất bản: trang mở ra nhưng không có khung sửa nhanh')
await B.click('[data-testid="audit-source-draft"]')
await reloaded()

// sản phẩm: dữ liệu sống
await B.click('[data-testid="audit-tab-products"]')
await B.set('[data-testid="audit-filter"]', 'all')
const p2Key = `[data-testid="audit-entity-product-${p2.id}"]`
ok(await B.waitFor(`!!document.querySelector('${p2Key}')`), 'thẻ Sản phẩm có sản phẩm mỏng')
await B.click(`${p2Key} [data-testid="audit-entity-toggle"]`)
ok(await B.waitFor(`!!document.querySelector('${p2Key} [data-testid="audit-editor"]')`), 'mở sản phẩm: có khung sửa nhanh')
ok((await B.ev(`document.querySelector('${p2Key} [data-testid="audit-check-pprice"]').dataset.status`)) === 'error', 'giá bằng 0: báo lỗi')
ok((await B.ev(`document.querySelector('${p2Key} [data-testid="audit-check-pimage"]').dataset.status`)) === 'error', 'chưa có ảnh: báo lỗi')
const pDesc = 'Sản phẩm thảo dược dịu nhẹ, dùng hằng ngày cho da nhạy cảm, không hương liệu, an toàn cho cả gia đình.'
await B.set(`${p2Key} [data-testid="audit-title"]`, 'Sản phẩm thảo dược dịu nhẹ cho da nhạy cảm')
await B.set(`${p2Key} [data-testid="audit-desc"]`, pDesc)
await B.click(`${p2Key} [data-testid="audit-save"]`)
ok(await B.waitFor(`/ngay|live|immediately/i.test((document.querySelector('[data-testid="audit-flash"]')||{}).innerText||'')`), 'lưu sản phẩm: báo khách thấy ngay')
const prodGot = (await api('GET', `${S}/products/${p2.id}`, null, token)).product
ok(prodGot.seo_description === pDesc && prodGot.seo_title.startsWith('Sản phẩm thảo dược'), 'sản phẩm đã lưu seo_title + seo_description')
const pub = await fetch(`${API}/storefront/public/seo?slug=${SLUG}&path=/p/${p2.id}`).then((r) => r.json())
ok(pub.title === 'Sản phẩm thảo dược dịu nhẹ cho da nhạy cảm' && pub.description === pDesc, 'trang công khai dùng ngay tiêu đề / mô tả SEO riêng của sản phẩm')

// CSV
await B.ev(`window.__blobs = []; URL.createObjectURL = (b) => { window.__blobs.push(b); return 'blob:e2e' }; HTMLAnchorElement.prototype.click = function () { window.__clicked = this.download }`)
await B.click('[data-testid="audit-export"]')
const csv = await B.ev(`(async () => (window.__blobs[0] ? await window.__blobs[0].text() : ''))()`)
const bom = await B.ev(`(async () => Array.from(new Uint8Array(await window.__blobs[0].slice(0, 3).arrayBuffer())))()`) // Blob.text() tự bỏ BOM nên đọc byte thô
ok(bom.join(',') === '239,187,191' && ('﻿' + csv.split('\r\n')[0]).startsWith('\uFEFFLoại,Tên,Đường dẫn,Điểm'), 'xuất CSV: có BOM (mở được bằng Excel) + dòng tiêu đề')
ok(csv.includes('Kem dưỡng ẩm') && csv.includes('/p/' + p1.id) && csv.split('\r\n').length > 40, `CSV có đủ dòng (${csv.split('\r\n').length} dòng)`)
ok((await B.ev('window.__clicked')) === `seo-${SLUG}-draft.csv`, 'tên file CSV theo website + nguồn')

// Toàn website: ẩn cả website khỏi Google rồi sửa nhanh
await api('PUT', `${S}/seo/site`, { noindex: true }, token)
await B.click('[data-testid="audit-rescan"]')
await B.click('[data-testid="audit-tab-site"]')
ok(await B.waitFor(`!!document.querySelector('[data-testid="audit-unhide-site"]')`), 'website bị ẩn: có nút "Cho Google thấy website"')
await B.click('[data-testid="audit-unhide-site"]')
ok(await B.waitFor(`!document.querySelector('[data-testid="audit-unhide-site"]')`), 'bấm xong: hết cảnh báo')
ok((await auditData('draft')).site.checks.find((c) => c.id === 'site_noindex').v === 'off', 'bản nháp đã bỏ noindex')
ok(await B.has('[data-testid="audit-site-editor"]'), 'chưa có mô tả mặc định: có ô viết mô tả cho cả website')
await B.set('[data-testid="audit-site-desc"]', 'Cửa hàng mỹ phẩm thảo dược an toàn cho da nhạy cảm, giao nhanh toàn quốc.')
await B.click('[data-testid="audit-site-save"]')
ok(await B.waitFor(`!document.querySelector('[data-testid="audit-site-editor"]')`), 'lưu mô tả mặc định: ô viết mô tả biến mất')

ok(B.st.errors.length === 0, 'không có lỗi JavaScript (A): ' + B.st.errors.join(' | '))
B.close()

// ---- B: mỗi trang đúng một thẻ H1 ---------------------------------------------------------------------------------
console.log('\n[B] đúng một thẻ H1 mỗi trang')
await api('POST', `${S}/publish`, {}, token)
B = await launch()
const h1s = async (p) => {
  await B.goto(`${WEB}${p}`)
  await B.waitFor(`document.querySelectorAll('.pp-store h1, .pp-store h2').length > 0`, 15000)
  await sleep(300)
  return B.ev(`[...document.querySelectorAll('h1')].map(h => h.innerText.trim())`)
}
let hs = await h1s(`/s/${SLUG}`)
ok(hs.length === 1 && hs[0].includes('Mỹ phẩm thảo dược'), `trang chủ: 1 H1 từ banner chữ + ảnh (${JSON.stringify(hs)})`)
ok((await B.ev(`[...document.querySelectorAll('h2')].some(h => h.innerText.includes('Vì sao chọn chúng tôi'))`)), 'tiêu đề section Văn bản vẫn là H2 khi trang đã có hero')
hs = await h1s(`/s/${SLUG}/pages/${aboutSlug}`)
ok(hs.length === 1 && hs[0].includes('Câu chuyện của chúng tôi'), `trang Giới thiệu: tiêu đề Văn bản được nâng thành H1 (${JSON.stringify(hs)})`)
hs = await h1s(`/s/${SLUG}/p/${p1.id}`)
ok(hs.length === 1 && hs[0].includes('Kem dưỡng ẩm'), `trang sản phẩm: 1 H1 là tên sản phẩm (${JSON.stringify(hs)})`)
B.close()

// ---- C: thư viện theme -------------------------------------------------------------------------------------------
console.log('\n[C] thư viện theme mặc định')
B = await launch()
await open(B, `/sites/${siteId}/edit`)
ok(await B.waitFor(`document.querySelectorAll('[data-testid="section-list"] [data-list-row]').length >= 3`, 20000), 'trình chỉnh sửa mở ra')
await B.click('[data-testid="left-tab-theme"]')
ok(await B.waitFor(`!!document.querySelector('[data-testid="theme-gallery"]')`), 'tab Giao diện có thư viện theme')
ok((await B.count('[data-testid^="theme-card-"]')) >= 8, `có ${await B.count('[data-testid^="theme-card-"]')} theme mẫu`)
const activeId = () => B.ev(`document.querySelector('[data-testid="theme-active"]')?.dataset.id`)
const isCustom = () => B.ev(`document.querySelector('[data-testid="theme-active"]')?.dataset.customized`)
ok((await activeId()) === 'default', 'website mới đang dùng theme "Mặc định"')
const rootVar = (v) => B.ev(`getComputedStyle(document.querySelector('.pp-store')).getPropertyValue(${JSON.stringify(v)}).trim()`)
const rootBg = () => B.ev(`getComputedStyle(document.querySelector('.pp-store')).backgroundColor`)
const defRadius = await rootVar('--radius-xl')
const defSlate = await rootVar('--color-slate-900')
ok(parseFloat(defRadius) === 0.75 && defSlate !== '', `trước khi áp dụng: bo góc / màu xám mặc định của Tailwind (${defRadius}, ${defSlate})`)

await B.click('[data-testid="theme-card-luxe"]')
ok(await B.waitFor(`!!document.querySelector('[data-testid="theme-applied"]')`), 'áp dụng "Sang trọng": hiện thông báo + nút Hoàn tác')
ok((await rootVar('--radius-xl')) === '0.375rem', 'bo góc "bo nhẹ": --radius-xl = 0.375rem')
ok((await rootVar('--color-slate-900')) === '#1c1917', 'tông xám "đá ấm": --color-slate-900 đổi')
ok((await rootBg()) === 'rgb(250, 248, 244)', `nền trang kem: ${await rootBg()}`)
ok((await B.ev(`getComputedStyle(document.querySelector('.pp-store h2')).fontFamily`)).includes('Playfair Display'), 'tiêu đề dùng font Playfair Display')
ok((await B.ev(`document.querySelector('input[type="color"][title="Màu khác"]').value`)) === '#8a6a2f', 'màu chủ đạo đổi sang vàng đồng')
ok((await activeId()) === 'luxe', 'hiện đang dùng theme "Sang trọng"')
await B.shot('shot-theme-luxe.png')

await B.click('[data-testid="theme-undo"]')
ok(await B.waitFor(`!document.querySelector('[data-testid="theme-applied"]')`), 'bấm Hoàn tác: thông báo biến mất')
ok((await rootVar('--radius-xl')) === defRadius && (await rootVar('--color-slate-900')) === defSlate, 'hoàn tác: biến CSS về như cũ')
ok((await B.ev(`document.querySelector('input[type="color"][title="Màu khác"]').value`)) === '#059669', 'hoàn tác: màu chủ đạo về như cũ')

await B.click('[data-testid="theme-card-fashion"]')
await B.waitFor(`document.querySelector('.pp-store') && getComputedStyle(document.querySelector('.pp-store')).getPropertyValue('--radius-xl').trim() === '0'`)
ok((await rootVar('--radius-xl')) === '0', 'theme "Thời trang": bo góc sắc cạnh')
ok((await B.ev(`getComputedStyle(document.querySelector('.pp-store h2')).textTransform`)) === 'uppercase', 'tiêu đề in hoa theo theme')
await B.shot('shot-theme-fashion.png')

// tuỳ chỉnh nhanh: không đụng font / màu chủ đạo
await B.click('[data-testid="theme-radius-round"]')
ok(await B.waitFor(`getComputedStyle(document.querySelector('.pp-store')).getPropertyValue('--radius-xl').trim() === '1.125rem'`), 'tuỳ chỉnh nhanh: chọn "Bo tròn"')
ok((await B.ev(`getComputedStyle(document.querySelector('.pp-store h2')).textTransform`)) === 'uppercase', 'đổi bo góc không làm mất kiểu chữ của theme')
ok((await isCustom()) === 'true', 'báo "đã tuỳ chỉnh"')
await B.click('[data-testid="theme-neutral-sage"]')
ok(await B.waitFor(`getComputedStyle(document.querySelector('.pp-store')).getPropertyValue('--color-slate-900').trim() === '#1b261c'`), 'chọn tông xám "xanh lá nhạt"')

// đổi font gợi ý không xoá tông của theme
await B.ev(`document.querySelectorAll('[data-testid="font-preset"]')[2].click()`) // bộ font "Sang trọng"
await sleep(300)
ok((await rootVar('--color-slate-900')) === '#1b261c' && (await rootVar('--radius-xl')) === '1.125rem', 'chọn bộ font gợi ý: tông xám + bo góc vẫn giữ')

// lưu nháp + xuất bản → web công khai nhận theme
await B.click('[data-testid="theme-card-beauty"]')
await sleep(300)
ok(await B.waitFor(`!document.querySelector('[data-testid="save-draft"]').disabled`), 'đổi theme: nút Lưu nháp sáng lên (có thay đổi chưa lưu)')
await B.click('[data-testid="save-draft"]')
ok(await B.waitFor(`document.querySelector('[data-testid="save-draft"]').disabled`, 15000), 'lưu nháp xong')
await sleep(400)
const sd = await api('GET', S, null, token)
const draftTheme = JSON.parse(sd.site.draft_theme_json || '{}')
ok(draftTheme.preset === 'beauty' && draftTheme.neutral === 'rose' && draftTheme.radius === 'round' && draftTheme.bg === '#fffafb', 'bản nháp lưu đủ preset / tông xám / bo góc / nền')
ok(sd.site.primary_color === '#b4577a', 'màu chủ đạo lưu theo theme')
await B.click('[data-testid="publish-btn"]')
let pubTheme = {}
for (let i = 0; i < 60; i++) {
  const pubSite = await fetch(`${API}/storefront/public?slug=${SLUG}`).then((r) => r.json())
  pubTheme = JSON.parse(pubSite.theme_json || '{}')
  if (pubTheme.preset === 'beauty') break
  await sleep(500)
}
ok(pubTheme.preset === 'beauty' && pubTheme.neutral === 'rose', 'web công khai nhận theme "Mỹ phẩm"')
B.close()

B = await launch()
await B.goto(`${WEB}/s/${SLUG}`)
await B.waitFor(`!!document.querySelector('.pp-store h1')`, 15000)
await sleep(500)
ok((await B.ev(`getComputedStyle(document.querySelector('.pp-store')).getPropertyValue('--color-slate-900').trim()`)) === '#2d1c21', 'khách mở web: tông xám hồng phấn đã áp dụng')
ok((await B.ev(`getComputedStyle(document.querySelector('.pp-store')).backgroundColor`)) === 'rgb(255, 250, 251)', 'khách mở web: nền trang theo theme')
ok((await B.ev(`getComputedStyle(document.querySelector('.pp-store h1')).fontFamily`)).includes('Cormorant'), 'khách mở web: tiêu đề dùng font Cormorant Garamond')
await B.shot('shot-public-beauty.png')
await B.goto(`${WEB}/s/${SLUG}/p/${p1.id}`)
await B.waitFor(`!!document.querySelector('.pp-store h1')`, 15000)
ok((await B.ev(`getComputedStyle(document.querySelector('.pp-store')).getPropertyValue('--radius-xl').trim()`)) === '1.125rem', 'trang sản phẩm cũng theo theme (bo góc)')
await B.shot('shot-public-product-beauty.png')
ok(B.st.errors.length === 0, 'không có lỗi JavaScript (C): ' + B.st.errors.join(' | '))
B.close()

console.log(fails ? `\n${fails} FAILED` : '\nALL PASSED')
kill()
if (!process.env.KEEP) {
  try { execFileSync('docker', ['exec', 'fb_crm_postgres', 'psql', '-U', 'fbcrm', '-d', 'postgres', '-c', `DROP DATABASE IF EXISTS ${DB}`], { stdio: 'pipe' }) } catch {}
}
process.exit(fails ? 1 : 0)
