// App PagePilot trên điện thoại: chính web quản trị, cài được lên màn hình chính (PWA). Xem docs/mobile-app.md.
// Chỉ bật cho giao diện quản trị; web bán hàng của khách (tên miền riêng, /s/...) không bị gắn tên và biểu tượng PagePilot.
import { reactive, ref } from 'vue'
import type { Router } from 'vue-router'
import { onCustomDomain } from './storeHost'

interface InstallPromptEvent extends Event {
  prompt: () => Promise<void>
  userChoice: Promise<{ outcome: 'accepted' | 'dismissed' }>
}

// Hộp thư đang mở một hội thoại trên điện thoại: ẩn thanh menu dưới để nhường chỗ cho ô soạn tin
export const chatOpen = ref(false)

const ua = navigator.userAgent
// iPadOS tự nhận là máy Mac nên nhận thêm bằng màn hình cảm ứng
const isIos = /iphone|ipad|ipod/i.test(ua) || (/macintosh/i.test(ua) && navigator.maxTouchPoints > 1)

export const installState = reactive({
  installed: window.matchMedia('(display-mode: standalone)').matches || (navigator as any).standalone === true,
  canPrompt: false, // trình duyệt cho phép bật hộp thoại cài đặt ngay (Chrome, Edge...)
  isIos,
  // Trình duyệt bên trong Facebook, Messenger, Instagram, Zalo, TikTok không cài app được
  inApp: /FBAN|FBAV|FB_IAB|Instagram|Zalo|musical_ly|BytedanceWebview/i.test(ua)
})

let deferred: InstallPromptEvent | null = null

export async function promptInstall(): Promise<void> {
  if (!deferred) return
  const ev = deferred
  deferred = null // mỗi sự kiện chỉ dùng được một lần
  installState.canPrompt = false
  await ev.prompt()
  if ((await ev.userChoice).outcome === 'accepted') installState.installed = true
}

function addHead(tag: 'link' | 'meta', attrs: Record<string, string>) {
  const el = document.createElement(tag)
  for (const [k, v] of Object.entries(attrs)) el.setAttribute(k, v)
  document.head.appendChild(el)
}

// App mở nhiều ngày không tải lại: web vừa cập nhật thì tệp của trang chưa mở không còn trên máy chủ.
// Tải lại đúng trang người dùng đang muốn tới (tối đa một lần trong 30 giây để không lặp vô hạn).
function reloadOnStaleBuild(router: Router) {
  router.onError((err, to) => {
    if (!navigator.onLine || !/dynamically imported module|module script|preload CSS/i.test(String(err?.message || err))) return
    try {
      const last = Number(sessionStorage.getItem('pp_stale_reload')) || 0
      if (Date.now() - last < 30_000) return
      sessionStorage.setItem('pp_stale_reload', String(Date.now()))
    } catch {
      return
    }
    window.location.assign(to.fullPath)
  })
}

export function initPwa(router: Router) {
  if (onCustomDomain || /^\/(s|store)(\/|$)/.test(window.location.pathname)) return

  document.documentElement.classList.add('pp-app')
  addHead('link', { rel: 'manifest', href: '/manifest.json' })
  addHead('link', { rel: 'apple-touch-icon', href: '/app-icons/apple-touch-icon.png' })
  addHead('meta', { name: 'apple-mobile-web-app-title', content: 'PagePilot' })

  window.addEventListener('beforeinstallprompt', (e) => {
    e.preventDefault()
    deferred = e as InstallPromptEvent
    installState.canPrompt = true
  })
  window.addEventListener('appinstalled', () => {
    installState.installed = true
    installState.canPrompt = false
  })

  reloadOnStaleBuild(router)
  if (import.meta.env.PROD && 'serviceWorker' in navigator) {
    window.addEventListener('load', () => void navigator.serviceWorker.register('/sw.js').catch(() => {}))
  }
}
