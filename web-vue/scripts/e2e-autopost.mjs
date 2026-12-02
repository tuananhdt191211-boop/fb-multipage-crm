// E2E: trang "Tự động đăng" — tạo luật (kèm thêm kênh nguồn ngay trong hộp thoại), kiểm tra dữ liệu nhập, bật / tắt, "Chạy ngay" (vòng nền thật chạy),
// nhật ký video (trạng thái, lọc, thử lại, bỏ qua), tạm dừng khẩn cấp, sửa, xoá — backend thật, web build thật, Edge headless qua CDP.
//   node scripts/e2e-autopost.mjs [thư-mục-tạm]
// Cần: Docker với container Postgres `fb_crm_postgres` (tạo + xoá database tạm fbcrm_autopost_e2e), Go, Node, Microsoft Edge (EDGE_PATH nếu khác mặc định).
// Dựng: go build backend → PORT 18296; vite build web → vite preview cổng 4279. Việc tải video + đăng lên Facebook thật được test ở Go (autopost_test.go).
// Biến môi trường: DEBUG=1, KEEP=1 (không xoá database tạm), SHOT=1 (chụp màn hình ra thư mục tạm: shot-*.png).
import { spawn, execFileSync } from 'node:child_process'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const SP = path.resolve(process.argv[2] || path.join(os.tmpdir(), 'pp-e2e-autopost'))
fs.mkdirSync(SP, { recursive: true })
const REPO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..')
const API = 'http://localhost:18296/api/v1'
const WEB = 'http://localhost:4279'
const EDGE = process.env.EDGE_PATH || 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe'
const DB = 'fbcrm_autopost_e2e'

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
const sql = (q) => execFileSync('docker', ['exec', 'fb_crm_postgres', 'psql', '-U', 'fbcrm', '-d', DB, '-t', '-A', '-c', q], { stdio: 'pipe' }).toString().trim()

function setup() {
  execFileSync('docker', ['exec', 'fb_crm_postgres', 'psql', '-U', 'fbcrm', '-d', 'postgres', '-c', `DROP DATABASE IF EXISTS ${DB}`, '-c', `CREATE DATABASE ${DB}`], { stdio: 'pipe' })
  execFileSync('go', ['build', '-o', path.join(SP, 'server.exe'), './cmd/server'], { cwd: REPO + '/backend-go', stdio: 'inherit' })
  // Proxy trỏ vào cổng không có ai nghe: lần quét chắc chắn không lấy được video nào (không phụ thuộc mạng ngoài)
  const env = { ...process.env, PORT: '18296', DATABASE_URL: `postgres://fbcrm:fbcrm_secret_password@localhost:5432/${DB}?sslmode=disable`, JWT_SECRET: 'e2e-secret', FRONTEND_URL: WEB,
    AUTOPOST_START_DELAY_SEC: '1', TIKTOK_SCRAPER_API_URL: 'http://127.0.0.1:1/api/user/posts', RAPIDAPI_KEY: '', OUTBOUND_PROXY_URL: 'http://127.0.0.1:1' }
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
  procs.push(spawn('npx', ['vite', 'preview', '--outDir', path.join(SP, 'dist'), '--port', '4279', '--strictPort'], { cwd: REPO + '/web-vue', env, stdio: 'pipe', shell: true }))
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
  const port = 9600 + ++edgeN
  const profile = path.join(SP, 'edge-profile-' + Date.now() + '-' + edgeN)
  fs.rmSync(profile, { recursive: true, force: true })
  const proc = spawn(EDGE, ['--headless=new', `--remote-debugging-port=${port}`, `--user-data-dir=${profile}`, '--no-first-run', '--disable-gpu', `--window-size=${opts.w || 1440},${opts.h || 1100}`, 'about:blank'], { stdio: 'ignore' })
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
  const st = { errors: [], dialogs: [] }
  cdp.on((m, p) => {
    if (m === 'Runtime.exceptionThrown') st.errors.push((p.exceptionDetails?.exception?.description || p.exceptionDetails?.text || '').slice(0, 300))
    if (m === 'Page.javascriptDialogOpening') { st.dialogs.push(p.message); cdp.send('Page.handleJavaScriptDialog', { accept: true }).catch(() => {}) }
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
setup()
await waitServer()
const reg = await api('POST', '/auth/register', { full_name: 'E2E', email: 'e2e-auto@example.com', password: 'secret123' })
const token = reg.token
const ws = sql('SELECT id FROM users ORDER BY id LIMIT 1')
sql(`INSERT INTO facebook_pages (workspace_id, page_id, name, encrypted_page_token, is_connected, created_at, updated_at) VALUES (${ws}, 'pg1', 'Page Một', 'x', true, now(), now()), (${ws}, 'pg2', 'Page Hai', 'x', true, now(), now())`)
buildWeb()
await waitWeb()
console.log(`workspace ${ws}`)

const open = async (B, p) => {
  await B.goto(`${WEB}/login`)
  await B.ev(`localStorage.setItem('access_token', ${JSON.stringify(token)})`)
  await B.goto(`${WEB}${p}`)
}
const overview = () => api('GET', '/autopost', null, token)

// ---- A: tạo luật --------------------------------------------------------------------------------------------------
console.log('\n[A] tạo luật tự động đăng')
const B = await launch()
await open(B, '/auto-post')
ok(await B.waitFor(`!!document.querySelector('[data-testid="auto-empty"]')`, 20000), 'chưa có luật: hiện hướng dẫn 3 bước')
ok(await B.has('[data-testid="auto-notices"]'), 'hiện cảnh báo thiếu AI / yt-dlp (máy thử chưa cấu hình AI)')
ok(await B.ev(`document.querySelector('[data-testid="pause-all"]').disabled`), 'chưa có luật: nút "Tạm dừng tất cả" bị khoá')
await B.shot('shot-autopost-empty.png')

await B.click('[data-testid="create-rule"]')
ok(await B.waitFor(`!!document.querySelector('[data-testid="rule-dialog"]')`), 'bấm "Tạo luật": mở hộp thoại')
await B.click('[data-testid="rule-save"]')
ok(await B.waitFor(`/kênh nguồn|source channel/i.test((document.querySelector('[data-testid="rule-error"]')||{}).innerText||'')`), 'không chọn kênh: báo "Vui lòng chọn kênh nguồn"')

// thêm kênh nguồn ngay trong hộp thoại (TikTok không cần mạng để thêm)
await B.set('[data-testid="rule-new-source"]', 'https://www.tiktok.com/@shopdemo')
await B.click('[data-testid="rule-add-source"]')
ok(await B.waitFor(`document.querySelector('[data-testid="rule-source"]').selectedIndex > 0`), 'thêm kênh TikTok mới: tự được chọn làm kênh nguồn')
await B.click('[data-testid="rule-save"]')
ok(await B.waitFor(`/Fanpage/.test((document.querySelector('[data-testid="rule-error"]')||{}).innerText||'')`), 'không chọn Fanpage: báo lỗi')
await B.click('[data-testid="rule-page-pg1"]')
await B.click('[data-testid="rule-caption-original"]')
await B.set('[data-testid="rule-daily"]', '2')
await B.set('[data-testid="rule-append"]', 'Inbox ngay: 0901 234 567')
await B.set('[data-testid="rule-from"]', '9')
await B.set('[data-testid="rule-to"]', '9')
await B.click('[data-testid="rule-save"]')
ok(await B.waitFor(`/giờ|hour/i.test((document.querySelector('[data-testid="rule-error"]')||{}).innerText||'')`), 'giờ kết thúc ≤ giờ bắt đầu: báo lỗi')
await B.set('[data-testid="rule-to"]', '21')
await B.shot('shot-autopost-dialog.png')
await B.click('[data-testid="rule-save"]')
ok(await B.waitFor(`!!document.querySelector('[data-testid="rule-list"] li')`, 10000), 'lưu xong: hộp thoại đóng, luật hiện trong danh sách')
ok(await B.has('[data-testid="auto-flash"]'), 'hiện thông báo đã tạo luật')

let ov = await overview()
const rule = ov.rules[0]
ok(ov.rules.length === 1 && rule.daily_limit === 2 && rule.caption_mode === 'original' && rule.window_start === 9 && rule.window_end === 21 && rule.page_ids.join() === 'pg1' && rule.append_text === 'Inbox ngay: 0901 234 567' && rule.is_active, 'luật lưu đúng dữ liệu đã nhập')
ok(rule.source?.platform === 'tiktok' && rule.source.name.includes('shopdemo'), 'kênh nguồn là kênh TikTok vừa thêm')
ok((await B.text('[data-testid="rule-today"]')).includes('0/2'), 'thẻ luật hiện "Hôm nay 0/2"')
ok((await B.ev(`document.querySelector('[data-testid="rule-list"] li').dataset.active`)) === 'true', 'luật đang chạy')
await B.shot('shot-autopost-rule.png')

// ---- B: bật / tắt + chạy ngay -----------------------------------------------------------------------------------------
console.log('\n[B] bật / tắt và chạy ngay')
const RID = rule.id
const ruleSel = `[data-testid="rule-${RID}"]`
await B.click(`${ruleSel} [data-testid="rule-toggle"]`)
ok(await B.waitFor(`document.querySelector('${ruleSel}').dataset.active === 'false'`), 'gạt công tắc: luật tạm dừng')
ok((await overview()).rules[0].is_active === false, 'máy chủ đã ghi trạng thái tạm dừng')
ok(await B.ev(`document.querySelector('${ruleSel} [data-testid="rule-run"]').disabled`), 'luật đang dừng: nút "Chạy ngay" bị khoá')
await B.click(`${ruleSel} [data-testid="rule-toggle"]`)
ok(await B.waitFor(`document.querySelector('${ruleSel}').dataset.active === 'true'`), 'gạt lại: luật chạy tiếp')

await B.click(`${ruleSel} [data-testid="rule-run"]`)
ok(await B.waitFor(`!!document.querySelector('[data-testid="auto-flash"]')`), 'bấm "Chạy ngay": báo đang quét kênh nguồn')
let synced = false
for (let i = 0; i < 90 && !synced; i++) {
  const r0 = (await overview()).rules[0]
  synced = !!r0.last_sync_at && !!r0.last_error
  if (!synced) await sleep(1000)
}
ov = await overview()
ok(!!ov.rules[0].last_sync_at, 'vòng nền thật đã chạy luật: có thời điểm quét gần nhất')
ok(/chặn|RAPIDAPI|IP/.test(ov.rules[0].last_error), `lần quét không lấy được video: lỗi được ghi lại rõ ràng ("${ov.rules[0].last_error.slice(0, 70)}...")`)
await B.click('[data-testid="log-rule"]') // chỉ để chắc chắn nhật ký không vỡ khi chưa có video
await B.goto(`${WEB}/auto-post`)
ok(await B.waitFor(`!!document.querySelector('${ruleSel} [data-testid="rule-last-error"]')`, 15000), 'thẻ luật hiện khung lỗi quét kênh')
ok(await B.has('[data-testid="log-empty"]'), 'chưa có video: nhật ký báo trống')

// ---- C: nhật ký video ---------------------------------------------------------------------------------------------------
console.log('\n[C] nhật ký video')
await api('POST', `/autopost/rules/${RID}/active`, { active: false }, token)
const postId = sql(`INSERT INTO scheduled_posts (workspace_id, content, media_type, media_url, page_ids_json, scheduled_at, status, created_at, updated_at) VALUES (${ws}, 'x', 'video', '/uploads/auto/x.mp4', '["pg1"]', now() + interval '30 minutes', 'pending', now(), now()) RETURNING id`).split(/\r?\n/)[0].trim()
const soon = "now() + interval '30 minutes'"
const mk = (n, status, extra = '') => `INSERT INTO auto_post_items (rule_id, workspace_id, source_post_id, source_url, title, views, source_time, status, error, note, attempts, next_try_at, scheduled_for, scheduled_post_id, created_at, updated_at) VALUES (${RID}, ${ws}, 'seed_${n}', 'https://www.tiktok.com/@shopdemo/video/${n}', 'Video số ${n}', ${n * 100}, now(), '${status}', ${extra || "''"}, '', 0, '0001-01-01', ${status === 'scheduled' ? soon : 'NULL'}, ${status === 'scheduled' ? postId : 0}, now(), now())`
sql([mk(1, 'queued'), mk(2, 'scheduled'), mk(3, 'published'), mk(4, 'failed', "'Không tải được video: máy chủ nguồn từ chối'"), mk(5, 'skipped')].join(';'))
await B.goto(`${WEB}/auto-post`)
ok(await B.waitFor(`document.querySelectorAll('[data-testid="log-list"] li').length === 5`, 15000), 'nhật ký hiện đủ 5 video')
const st = async (n) => B.ev(`document.querySelector('[data-testid="log-list"] li:nth-child(${n})')?.dataset.status`)
const statuses = []
for (let i = 1; i <= 5; i++) statuses.push(await st(i))
ok(statuses.slice().sort().join() === 'failed,published,queued,scheduled,skipped', `đủ 5 trạng thái: ${statuses.join(', ')}`)
const failedRow = `[data-testid="log-list"] li[data-status="failed"]`
ok((await B.text(failedRow)).includes('máy chủ nguồn từ chối'), 'video lỗi hiện rõ lý do')
ok(await B.has(`${failedRow} [data-testid="item-retry"]`) && !(await B.has(`[data-testid="log-list"] li[data-status="published"] [data-testid="item-retry"]`)), 'chỉ video lỗi / bỏ qua có nút "Thử lại"')
await B.shot('shot-autopost-log.png')

await B.set('[data-testid="log-status"]', 'failed')
ok(await B.waitFor(`document.querySelectorAll('[data-testid="log-list"] li').length === 1`), 'lọc theo trạng thái "Lỗi": còn 1 video')
await B.set('[data-testid="log-status"]', '')
await B.waitFor(`document.querySelectorAll('[data-testid="log-list"] li').length === 5`)

await B.click(`${failedRow} [data-testid="item-retry"]`)
ok(await B.waitFor(`document.querySelectorAll('[data-testid="log-list"] li[data-status="failed"]').length === 0`), 'bấm "Thử lại": video quay về hàng chờ')
const itemsNow = (await api('GET', '/autopost/items', null, token)).items
const retried = itemsNow.find((i) => i.source_post_id === 'seed_4')
ok(['queued', 'processing', 'scheduled'].includes(retried.status) && retried.error === '' || retried.status === 'queued', `máy chủ: video được đưa vào xử lý lại (${retried.status})`)

const queuedRow = `[data-testid="log-list"] li[data-status="queued"]`
await B.waitFor(`!!document.querySelector('${queuedRow} [data-testid="item-skip"]')`)
const before = await B.count(queuedRow)
await B.click(`${queuedRow} [data-testid="item-skip"]`)
ok(await B.waitFor(`document.querySelectorAll('${queuedRow}').length === ${before - 1}`), 'bấm "Bỏ qua": video đổi sang "Bỏ qua"')

// ---- D: tạm dừng khẩn cấp, sửa, xoá --------------------------------------------------------------------------------------
console.log('\n[D] tạm dừng khẩn cấp, sửa và xoá luật')
await api('POST', `/autopost/rules/${RID}/active`, { active: true }, token)
await B.goto(`${WEB}/auto-post`)
await B.waitFor(`document.querySelector('${ruleSel}')?.dataset.active === 'true'`)
await B.click('[data-testid="pause-all"]')
ok(await B.waitFor(`document.querySelector('${ruleSel}').dataset.active === 'false'`), '"Tạm dừng tất cả": luật dừng')
ok(B.st.dialogs.some((d) => /TẤT CẢ|ALL/i.test(d)), 'có hỏi xác nhận trước khi tạm dừng tất cả')
ok((await overview()).rules.every((r) => !r.is_active), 'máy chủ: mọi luật đã dừng')
const sched = (await api('GET', '/autopost/items', null, token)).items.find((i) => i.source_post_id === 'seed_2')
ok(sched.status === 'queued' && sql(`SELECT count(*) FROM scheduled_posts WHERE id = ${postId}`) === '0', 'bài chưa đăng bị gỡ khỏi lịch, video về hàng chờ (không tự đăng sau khi đã dừng)')

await B.click(`${ruleSel} [data-testid="rule-edit"]`)
ok(await B.waitFor(`!!document.querySelector('[data-testid="rule-dialog"]') && document.querySelector('[data-testid="rule-daily"]').value === '2'`), 'bấm "Sửa": hộp thoại có sẵn dữ liệu cũ')
await B.set('[data-testid="rule-daily"]', '5')
await B.click('[data-testid="rule-save"]')
ok(await B.waitFor(`!document.querySelector('[data-testid="rule-dialog"]')`, 10000), 'lưu xong: hộp thoại đóng')
ok((await overview()).rules[0].daily_limit === 5, 'máy chủ: số bài mỗi ngày đã đổi thành 5')
ok(await B.waitFor(`document.querySelector('[data-testid="rule-today"]').innerText.includes('/5')`), 'thẻ luật hiện "/5"')

await B.click(`${ruleSel} [data-testid="rule-delete"]`)
ok(await B.waitFor(`!!document.querySelector('[data-testid="auto-empty"]')`, 10000), 'xoá luật: quay về màn hình hướng dẫn')
ok((await overview()).rules.length === 0 && sql('SELECT count(*) FROM auto_post_items') === '0', 'xoá luật cũng xoá nhật ký của nó')
ok(B.st.errors.length === 0, 'không có lỗi JavaScript: ' + B.st.errors.join(' | '))
B.close()

console.log(fails ? `\n${fails} FAILED` : '\nALL PASSED')
kill()
if (!process.env.KEEP) {
  try { execFileSync('docker', ['exec', 'fb_crm_postgres', 'psql', '-U', 'fbcrm', '-d', 'postgres', '-c', `DROP DATABASE IF EXISTS ${DB}`], { stdio: 'pipe' }) } catch {}
}
process.exit(fails ? 1 : 0)
