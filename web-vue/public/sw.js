// Service worker của app PagePilot (bản cài trên điện thoại / máy tính). Xem docs/mobile-app.md.
// Chỉ lo cho KHUNG giao diện quản trị: mở nhanh, mất mạng vẫn mở được app.
// Không bao giờ lưu dữ liệu API (tin nhắn, khách hàng...) và không đụng tới web bán hàng công khai (/s/...).
const CACHE = 'pp-shell-v1'
const MAX_ASSETS = 200

const isHtml = (res) => String(res.headers.get('content-type') || '').includes('text/html')

async function saveShell(res) {
  const cache = await caches.open(CACHE)
  await cache.put('/', res)
}

// Lưu sẵn trang khung và các tệp js / css mà nó gọi tới, để lần mở sau không có mạng vẫn chạy
async function precache() {
  const res = await fetch('/', { cache: 'no-cache' })
  if (!res.ok || !isHtml(res)) return
  const html = await res.clone().text()
  await saveShell(res)
  const files = [...html.matchAll(/(?:src|href)="(\/assets\/[^"]+)"/g)].map((m) => m[1])
  await Promise.all(files.map((f) => asset(new Request(f)).catch(() => {})))
}

// Tệp trong /assets có mã băm trong tên nên không đổi nội dung: có sẵn thì dùng luôn
async function asset(request) {
  const cache = await caches.open(CACHE)
  const hit = await cache.match(request)
  if (hit) return hit
  const res = await fetch(request)
  // Tệp của bản cũ đã bị xoá: Cloudflare Pages trả index.html với mã 200, không được lưu
  if (res.ok && !isHtml(res)) {
    await cache.put(request, res.clone())
    const keys = (await cache.keys()).filter((r) => new URL(r.url).pathname.startsWith('/assets/'))
    await Promise.all(keys.slice(0, Math.max(0, keys.length - MAX_ASSETS)).map((r) => cache.delete(r)))
  }
  return res
}

// Mở trang: luôn ưu tiên bản mới trên mạng; mất mạng hoặc quá 5 giây thì dùng khung đã lưu
async function page(event) {
  const cached = await (await caches.open(CACHE)).match('/')
  const network = fetch(event.request).then((res) => {
    if (res.ok && isHtml(res)) event.waitUntil(saveShell(res.clone()))
    return res
  })
  if (!cached) return network
  const slow = new Promise((resolve) => setTimeout(() => resolve(cached), 5000))
  return Promise.race([network.catch(() => cached), slow])
}

self.addEventListener('install', (event) => {
  self.skipWaiting()
  event.waitUntil(precache().catch(() => {}))
})

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((names) => Promise.all(names.filter((n) => n.startsWith('pp-shell-') && n !== CACHE).map((n) => caches.delete(n))))
      .then(() => self.clients.claim())
  )
})

self.addEventListener('fetch', (event) => {
  const { request } = event
  if (request.method !== 'GET') return
  const url = new URL(request.url)
  if (url.origin !== self.location.origin) return
  if (url.pathname.startsWith('/assets/')) {
    event.respondWith(asset(request))
    return
  }
  if (request.mode !== 'navigate') return
  // Web bán hàng công khai, API và tệp tĩnh: để trình duyệt tự xử lý
  if (/^\/(s|store|api|uploads|tikwm)(\/|$)/.test(url.pathname) || /\.[a-z0-9]{1,8}$/i.test(url.pathname)) return
  event.respondWith(page(event))
})
