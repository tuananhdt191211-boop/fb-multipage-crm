// Theo dõi quảng cáo trên web bán hàng công khai: Meta Pixel, GA4 + Google Ads, đồng ý cookie, bắt mã click quảng cáo.
//
// - Chủ shop nhập ID ở trình chỉnh sửa web → "Theo dõi quảng cáo"; máy chủ trả cấu hình công khai ở GET /storefront/public/tracking.
// - Sự kiện đi qua `track()` của analytics.ts (xem setTrackHook): ViewContent / AddToCart / InitiateCheckout / PageView.
//   "Purchase" bắn ở trang cảm ơn (adPurchase) với eventID = "purchase_<mã đơn>" — trùng với sự kiện máy chủ gửi qua Conversions API
//   nên Meta tự loại trùng; GA4 loại trùng bằng transaction_id.
// - Đồng ý cookie: "auto" chỉ hỏi khách ở nơi luật yêu cầu (EU / EEA / Anh / Thuỵ Sĩ, hoặc không đoán được nước), "always" luôn hỏi,
//   "off" không hỏi. Khách bật "Do Not Track" / Global Privacy Control thì coi như từ chối, không hỏi. Chưa đồng ý = KHÔNG nạp pixel,
//   KHÔNG lưu mã click, và đơn hàng gửi lên kèm consent=false nên máy chủ cũng không gửi gì.
// - Không bắn pixel khi chủ shop đang đăng nhập quản trị trên cùng trình duyệt (để không tính lượt xem của họ).
// - Mã tuỳ chỉnh (GTM, TikTok...) chỉ chạy trên TÊN MIỀN RIÊNG của website (xem site_tracking.go: web /s/<slug> dùng chung origin với trang quản trị).
// Không bao giờ làm hỏng trang: mọi lỗi ở đây đều bị nuốt.
import { reactive } from 'vue'
import { api } from './api'
import { countryGuess, setTrackHook, type CartSnapLine, type TrackType } from './analytics'

export interface AdConfig {
  meta_pixel_id?: string
  ga4_id?: string
  gads_id?: string
  gads_label?: string
  consent_mode?: 'auto' | 'always' | 'off'
  head_code?: string
  head_code_host?: string
}

// Trạng thái cho banner đồng ý cookie (CookieConsent.vue)
export const adConsentUi = reactive({ visible: false })

const CLICK_TTL = 90 * 24 * 3600 * 1000
const MAX_PENDING = 30
// EU27 + EEA (IS, LI, NO) + Anh + Thuỵ Sĩ
const REGULATED = new Set([
  'AT', 'BE', 'BG', 'HR', 'CY', 'CZ', 'DK', 'EE', 'FI', 'FR', 'DE', 'GR', 'HU', 'IE', 'IT', 'LV', 'LT', 'LU', 'MT', 'NL', 'PL', 'PT', 'RO', 'SK', 'SI', 'ES', 'SE',
  'IS', 'LI', 'NO', 'GB', 'CH'
])

interface ClickIds {
  fbclid?: string
  fbclidTs?: number
  gclid?: string
  gbraid?: string
  wbraid?: string
  ttclid?: string
}

let slug = ''
let cfg: AdConfig | null = null
let consent: 'granted' | 'denied' | 'pending' = 'pending'
let pixelsLoaded = false
let pending: Array<() => void> = []
let clicks: ClickIds = {}
let currentCart: CartSnapLine[] = []

type Win = Window & {
  fbq?: any
  _fbq?: any
  dataLayer?: any[]
  gtag?: (...a: unknown[]) => void
}
const w = (): Win => window as Win

// ---------------------------------------------------------------- Tiện ích

function store(kind: 'local' | 'session'): Storage | null {
  try {
    return kind === 'local' ? window.localStorage : window.sessionStorage
  } catch {
    return null
  }
}

function getCookie(name: string): string {
  try {
    const m = document.cookie.split('; ').find((c) => c.startsWith(name + '='))
    return m ? decodeURIComponent(m.slice(name.length + 1)) : ''
  } catch {
    return ''
  }
}

// Chủ shop đang đăng nhập quản trị trên cùng trình duyệt → không bắn pixel
function isOwnerBrowser(): boolean {
  const s = store('local')
  return !!(s && (s.getItem('access_token') || s.getItem('pp_notrack') === '1'))
}

// Khách bật "Do Not Track" / Global Privacy Control = đã nói rõ không muốn bị theo dõi
export function privacySignal(): boolean {
  const nav = navigator as Navigator & { msDoNotTrack?: string; globalPrivacyControl?: boolean }
  return nav.doNotTrack === '1' || (window as any).doNotTrack === '1' || nav.msDoNotTrack === '1' || nav.globalPrivacyControl === true
}

export function consentRequired(mode: string | undefined, country: string): boolean {
  if (mode === 'off') return false
  if (mode === 'always') return true
  return !country || REGULATED.has(country.toUpperCase()) // auto: không đoán được nước thì hỏi cho chắc
}

// client_id / session_id của GA4 lấy từ cookie _ga, _ga_<ID> (nếu gtag đã tạo)
export function parseGaClient(cookie: string): string {
  const m = /^GA\d\.\d\.(\d+\.\d+)$/.exec(cookie || '')
  return m ? m[1]! : ''
}
export function parseGaSession(cookie: string): string {
  const m = /^GS1\.\d\.(\d+)/.exec(cookie || '') || /^GS2\.\d\.s(\d+)/.exec(cookie || '')
  return m ? m[1]! : ''
}

// ---------------------------------------------------------------- Mã click quảng cáo

function readClicks(): ClickIds {
  const out: ClickIds = {}
  try {
    for (const kind of ['session', 'local'] as const) {
      const raw = store(kind)?.getItem('pp_clk_' + slug)
      if (!raw) continue
      const rec = JSON.parse(raw) as { at: number; ids: ClickIds }
      if (rec && Date.now() - rec.at < CLICK_TTL) Object.assign(out, rec.ids)
    }
  } catch {
    /* bỏ qua */
  }
  return out
}

function persistClicks() {
  if (consent === 'denied' || !Object.keys(clicks).length) return
  try {
    const s = consent === 'granted' ? store('local') : store('session')
    s?.setItem('pp_clk_' + slug, JSON.stringify({ at: Date.now(), ids: clicks }))
  } catch {
    /* bỏ qua */
  }
}

function captureClicks() {
  const q = new URLSearchParams(location.search)
  const found: ClickIds = {}
  const clean = (v: string | null) => (v || '').replace(/[^A-Za-z0-9._-]/g, '').slice(0, 200)
  if (clean(q.get('fbclid'))) {
    found.fbclid = clean(q.get('fbclid'))
    found.fbclidTs = Date.now()
  }
  for (const k of ['gclid', 'gbraid', 'wbraid', 'ttclid'] as const) if (clean(q.get(k))) found[k] = clean(q.get(k))
  clicks = { ...readClicks(), ...found }
  persistClicks()
}

// Dữ liệu đính kèm khi đặt hàng, để máy chủ gửi "Purchase" về Meta / Google. Chưa đồng ý thì chỉ báo consent=false.
export function getOrderAttr(): Record<string, unknown> {
  try {
    if (!cfg || consent !== 'granted') return { consent: consent === 'granted' }
    const fbclid = clicks.fbclid
    const fbcCookie = getCookie('_fbc')
    const gaSession = cfg.ga4_id ? getCookie('_ga_' + cfg.ga4_id.replace(/^G-/, '')) : ''
    return {
      consent: true,
      fbc: fbcCookie || (fbclid ? `fb.1.${clicks.fbclidTs || Date.now()}.${fbclid}` : ''),
      fbp: getCookie('_fbp'),
      gclid: clicks.gclid || '',
      gbraid: clicks.gbraid || '',
      wbraid: clicks.wbraid || '',
      ttclid: clicks.ttclid || '',
      ga_client: parseGaClient(getCookie('_ga')),
      ga_session: parseGaSession(gaSession),
      url: location.origin + location.pathname
    }
  } catch {
    return { consent: false }
  }
}

// ---------------------------------------------------------------- Nạp pixel

function loadScript(src: string) {
  const s = document.createElement('script')
  s.async = true
  s.src = src
  document.head.appendChild(s)
}

function loadMeta(id: string) {
  const win = w()
  if (win.fbq) return
  const n: any = (win.fbq = function (...args: unknown[]) {
    n.callMethod ? n.callMethod.apply(n, args) : n.queue.push(args)
  })
  if (!win._fbq) win._fbq = n
  n.push = n
  n.loaded = true
  n.version = '2.0'
  n.queue = []
  loadScript('https://connect.facebook.net/en_US/fbevents.js')
  win.fbq('init', id)
}

function loadGoogle(cfg: AdConfig) {
  const win = w()
  const first = cfg.ga4_id || cfg.gads_id
  if (!first) return
  win.dataLayer = win.dataLayer || []
  win.gtag = function () {
    // eslint-disable-next-line prefer-rest-params
    win.dataLayer!.push(arguments)
  }
  win.gtag('js', new Date())
  loadScript('https://www.googletagmanager.com/gtag/js?id=' + encodeURIComponent(first))
  if (cfg.ga4_id) win.gtag('config', cfg.ga4_id, { send_page_view: false }) // trang đổi trong SPA: tự gửi page_view
  if (cfg.gads_id) win.gtag('config', cfg.gads_id)
}

function sameHost(a: string, b: string) {
  const n = (s: string) => s.toLowerCase().replace(/^www\./, '')
  return !!a && n(a) === n(b)
}

// Mã tuỳ chỉnh: <script> phải tạo lại thì trình duyệt mới chạy
function injectHeadCode(html: string) {
  try {
    const doc = new DOMParser().parseFromString(html, 'text/html')
    for (const node of [...Array.from(doc.head.childNodes), ...Array.from(doc.body.childNodes)]) {
      if (node.nodeName === 'SCRIPT') {
        const src = node as HTMLScriptElement
        const s = document.createElement('script')
        for (const a of Array.from(src.attributes)) s.setAttribute(a.name, a.value)
        s.text = src.textContent || ''
        document.head.appendChild(s)
      } else if (node.nodeType === 1) {
        document.head.appendChild(document.importNode(node, true))
      }
    }
  } catch {
    /* bỏ qua */
  }
}

function loadAll() {
  if (pixelsLoaded || !cfg) return
  pixelsLoaded = true
  try {
    if (cfg.meta_pixel_id) loadMeta(cfg.meta_pixel_id)
    loadGoogle(cfg)
    if (cfg.head_code && sameHost(location.hostname, cfg.head_code_host || '')) injectHeadCode(cfg.head_code)
  } catch {
    /* bỏ qua */
  }
  const run = pending
  pending = []
  for (const fn of run) {
    try {
      fn()
    } catch {
      /* bỏ qua */
    }
  }
}

// ---------------------------------------------------------------- Đồng ý cookie

function consentKey() {
  return 'pp_consent_' + slug
}

export function acceptConsent() {
  try {
    store('local')?.setItem(consentKey(), 'granted')
  } catch {
    /* bỏ qua */
  }
  consent = 'granted'
  adConsentUi.visible = false
  persistClicks()
  loadAll()
}

export function declineConsent() {
  try {
    store('local')?.setItem(consentKey(), 'denied')
  } catch {
    /* bỏ qua */
  }
  consent = 'denied'
  adConsentUi.visible = false
  pending = []
  try {
    store('session')?.removeItem('pp_clk_' + slug)
    store('local')?.removeItem('pp_clk_' + slug)
  } catch {
    /* bỏ qua */
  }
  clicks = {}
}

function hasAnything(c: AdConfig) {
  return !!(c.meta_pixel_id || c.ga4_id || c.gads_id || c.head_code)
}

// ---------------------------------------------------------------- Bắn sự kiện

function whenReady(fn: () => void) {
  if (consent === 'denied') return
  if (pixelsLoaded) return fn()
  if (pending.length < MAX_PENDING) pending.push(fn)
}

function fbTrack(name: string, data: Record<string, unknown>, eventId?: string) {
  const fbq = w().fbq
  if (!fbq || !cfg?.meta_pixel_id) return
  if (eventId) fbq('track', name, data, { eventID: eventId })
  else fbq('track', name, data)
}

function gTrack(name: string, data: Record<string, unknown>) {
  const g = w().gtag
  if (g && cfg?.ga4_id) g('event', name, data)
}

function cartIds(lines: CartSnapLine[]): string[] {
  return lines.map((l) => String(l.product_id))
}
function cartValue(lines: CartSnapLine[]): number {
  return lines.reduce((s, l) => s + l.price * l.qty, 0)
}

type TrackProps = { pid?: number; l?: string; v?: number; path?: string }
let cfgReady = false // đã hỏi xong cấu hình công khai (kể cả khi không có gì để bắn)
let early: Array<[TrackType, TrackProps, CartSnapLine[]]> = []
const purchaseWaiting: PurchaseOrder[] = []

function onTrack(type: TrackType, props: TrackProps, cart: CartSnapLine[]) {
  if (!cfgReady) {
    // Sự kiện đầu tiên (page_view) thường tới trước khi tải xong cấu hình: giữ lại, phát sau
    if (early.length < MAX_PENDING) early.push([type, props, cart])
    return
  }
  if (!cfg || !hasAnything(cfg) || consent === 'denied') return
  currentCart = cart
  switch (type) {
    case 'page_view':
      whenReady(() => {
        fbTrack('PageView', {})
        gTrack('page_view', { page_path: props.path || location.pathname, page_location: location.href, page_title: document.title })
      })
      break
    case 'product_view':
      if (!props.pid) return
      whenReady(() => {
        fbTrack('ViewContent', { content_type: 'product', content_ids: [String(props.pid)], content_name: props.l || '' })
        gTrack('view_item', { items: [{ item_id: String(props.pid), item_name: props.l || '' }] })
      })
      break
    case 'add_to_cart':
      if (!props.pid) return
      whenReady(() => {
        fbTrack('AddToCart', { content_type: 'product', content_ids: [String(props.pid)], content_name: props.l || '', value: props.v || 0, currency: 'VND' })
        gTrack('add_to_cart', { currency: 'VND', value: props.v || 0, items: [{ item_id: String(props.pid), item_name: props.l || '' }] })
      })
      break
    case 'checkout_start': {
      const lines = currentCart
      whenReady(() => {
        fbTrack('InitiateCheckout', { content_type: 'product', content_ids: cartIds(lines), num_items: lines.reduce((s, l) => s + l.qty, 0), value: cartValue(lines), currency: 'VND' })
        gTrack('begin_checkout', {
          currency: 'VND',
          value: cartValue(lines),
          items: lines.map((l) => ({ item_id: String(l.product_id), item_name: l.name, price: l.price, quantity: l.qty }))
        })
      })
      break
    }
  }
}

export interface PurchaseOrder {
  code: string
  total: number
  currency?: string
  foreign_minor?: number
  foreign_decimals?: number
  email?: string
  items: Array<{ product_id: number; name: string; price: number; qty: number }>
}

// Trang cảm ơn: "Purchase" cho Meta + GA4 + chuyển đổi Google Ads. Mỗi đơn chỉ bắn một lần trên mỗi trình duyệt.
export function adPurchase(o: PurchaseOrder) {
  try {
    if (!cfgReady) {
      // Trang cảm ơn có thể tải đơn xong trước khi tải xong cấu hình pixel: giữ lại, bắn sau
      if (purchaseWaiting.length < 5) purchaseWaiting.push(o)
      return
    }
    if (!cfg || !hasAnything(cfg) || !o?.code || isOwnerBrowser() || consent === 'denied') return
    const key = 'pp_purchased_' + o.code
    const ls = store('local')
    if (ls?.getItem(key)) return
    const foreign = !!o.currency && !!o.foreign_minor
    const value = foreign ? (o.foreign_minor as number) / Math.pow(10, o.foreign_decimals ?? 2) : o.total
    const currency = foreign ? (o.currency as string) : 'VND'
    whenReady(() => {
      const ids = o.items.map((i) => String(i.product_id))
      fbTrack(
        'Purchase',
        {
          value,
          currency,
          content_type: 'product',
          content_ids: ids,
          contents: o.items.map((i) => ({ id: String(i.product_id), quantity: i.qty, item_price: i.price })),
          num_items: o.items.reduce((s, i) => s + i.qty, 0),
          order_id: o.code
        },
        'purchase_' + o.code
      )
      const gitems = o.items.map((i) => ({ item_id: String(i.product_id), item_name: i.name, price: i.price, quantity: i.qty }))
      gTrack('purchase', { transaction_id: o.code, value, currency, items: gitems })
      const g = w().gtag
      if (g && cfg?.gads_id && cfg.gads_label) {
        if (o.email) g('set', 'user_data', { email: o.email }) // Enhanced Conversions: gtag tự băm trước khi gửi
        g('event', 'conversion', { send_to: `${cfg.gads_id}/${cfg.gads_label}`, value, currency, transaction_id: o.code })
      }
      try {
        ls?.setItem(key, '1')
      } catch {
        /* bỏ qua */
      }
    })
  } catch {
    /* bỏ qua */
  }
}

// ---------------------------------------------------------------- Khởi động

// Phải đăng ký ngay khi nạp module (không chờ initAdTracking): page_view đầu tiên bắn khi router vào trang, TRƯỚC khi tải xong
// dữ liệu website. onTrack giữ sự kiện sớm trong hàng đợi `early` rồi phát lại khi đã có cấu hình.
if (typeof window !== 'undefined') setTrackHook(onTrack)

let initFor = ''
// Gọi khi đã biết website (cùng chỗ với startTracking)
export async function initAdTracking(siteSlug: string) {
  if (typeof window === 'undefined' || initFor === siteSlug) return
  initFor = siteSlug
  slug = siteSlug
  try {
    if (isOwnerBrowser()) return
    const { data } = await api.get<AdConfig>('/storefront/public/tracking', { params: { slug: siteSlug } })
    cfg = data || {}
    if (hasAnything(cfg)) {
      const stored = store('local')?.getItem(consentKey())
      if (privacySignal()) consent = 'denied'
      else if (!consentRequired(cfg.consent_mode, countryGuess())) consent = 'granted'
      else if (stored === 'granted') consent = 'granted'
      else if (stored === 'denied') consent = 'denied'
      else {
        consent = 'pending'
        adConsentUi.visible = true
      }
      if (consent !== 'denied') captureClicks()
      if (consent === 'granted') loadAll()
    }
  } catch {
    /* bỏ qua */
  } finally {
    cfgReady = true
    const run = early
    early = []
    for (const [type, props, cart] of run) onTrack(type, props, cart)
    for (const o of purchaseWaiting.splice(0)) adPurchase(o)
  }
}
