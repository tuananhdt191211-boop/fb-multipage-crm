<script setup lang="ts">
// Khung chung cho các trang quản trị: thanh menu bên trái (máy tính), thu gọn được.
// Trên điện thoại mỗi trang tự có thanh trên cùng riêng nên khung này không hiện.
import { Puzzle } from "lucide-vue-next"
import { computed, nextTick, onMounted, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import type { Feature } from '../types/auth'
import {
  Bot,
  BookOpen,
  CalendarClock,
  ChevronsLeft,
  ChevronsRight,
  Clapperboard,
  Globe,
  Inbox,
  Layers,
  LayoutDashboard,
  LogOut,
  Megaphone,
  MessageSquare,
  Send,
  TrendingUp,
  Users,
  Video,
  Workflow
} from 'lucide-vue-next'
import { useAuthStore } from '../stores/auth.stores'
import UiLangSwitcher from './UiLangSwitcher.vue'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()

const collapsed = ref(false)
try {
  collapsed.value = localStorage.getItem('pp_nav_collapsed') === '1'
} catch {
  /* bỏ qua */
}
watch(collapsed, (v) => {
  try {
    localStorage.setItem('pp_nav_collapsed', v ? '1' : '0')
  } catch {
    /* bỏ qua */
  }
})

const user = computed(() => (auth.user || {}) as Record<string, any>)
const userName = computed(() => user.value.full_name || user.value.name || 'Quản trị viên')
const roleNames: Record<string, string> = { admin: 'Admin', customer: 'Khách hàng', staff: 'Nhân viên' }
const role = computed(() => roleNames[String(user.value.system_role || '')] || '')

// Chỉ hiện các trang tài khoản này được dùng; admin thêm mục Khách hàng, chủ tài khoản thêm mục Nhân viên
const items = computed(() => {
  const all: { label: string; path: string; icon: any; feature?: Feature }[] = [
    { label: 'Tổng quan', path: '/', icon: LayoutDashboard },
    { label: 'Hộp thư đa Page', path: '/inbox', icon: MessageSquare, feature: 'inbox' },
    { label: 'Tiện ích Facebook', path: '/extension', icon: Puzzle },
    { label: 'CSKH tự động', path: '/broadcasts', icon: Send, feature: 'broadcasts' },
    { label: 'Lên lịch đăng bài', path: '/posts', icon: CalendarClock, feature: 'posts' },
    { label: 'Tạo video', path: '/video-studio', icon: Clapperboard, feature: 'posts' },
    { label: 'Tự động đăng', path: '/auto-post', icon: Bot, feature: 'posts' },
    { label: 'Phân tích đối thủ', path: '/competitors', icon: TrendingUp, feature: 'competitors' },
    { label: 'Website bán hàng', path: '/sites', icon: Globe, feature: 'sites' },
    { label: 'Fanpage', path: '/pages', icon: Layers, feature: 'pages' }
  ]
  const list = all.filter((i) => !i.feature || auth.can(i.feature))
  if (auth.isOwner && !auth.viewing && auth.can('inbox') && auth.can('broadcasts')) list.splice(2,0,{ label: 'Inbox Pro', path: '/inbox-pro', icon: Inbox })
  if (auth.isOwner && auth.can('agents') && auth.can('ai') && auth.can('sites')) {
    list.push({ label: 'AI Agent', path: '/agents', icon: Bot })
    if (auth.can('posts')) list.push({ label: 'Video Autopilot', path: '/agents/social-video', icon: Video })
    list.push({ label: 'AI Business OS', path: '/agents/business', icon: Workflow })
  }
  if (auth.isOwner || auth.viewing) list.push({ label: 'Quảng cáo', path: '/ads', icon: Megaphone })
  if (auth.isAdmin && !auth.viewing) list.push({ label: 'Khách hàng', path: '/admin/customers', icon: Users })
  else if (auth.isOwner) list.push({ label: 'Nhân viên', path: '/team', icon: Users })
  list.push({ label: 'Hướng dẫn sử dụng', path: '/help', icon: BookOpen })
  return list
})

// Xếp menu theo việc: bán hàng và chăm khách, làm nội dung, AI, quản lý.
// Mục chưa khai báo ở đây vẫn hiện trong nhóm "Quản lý".
const groupDefs = [
  { title: '', paths: ['/'] },
  { title: 'Bán hàng', paths: ['/inbox', '/inbox-pro', '/broadcasts', '/sites', '/ads'] },
  { title: 'Nội dung', paths: ['/posts', '/auto-content', '/quet-bai', '/video-studio', '/auto-post', '/competitors'] },
  { title: 'Trợ lý AI', paths: ['/agents', '/agents/social-video', '/agents/business'] },
  { title: 'Quản lý', paths: [] as string[] }
]
const groups = computed(() => {
  const known = new Set(groupDefs.flatMap((g) => g.paths))
  return groupDefs
    .map((g) => ({
      title: g.title,
      items: g.paths.length
        ? g.paths.flatMap((p) => items.value.filter((i) => i.path === p))
        : items.value.filter((i) => !known.has(i.path))
    }))
    .filter((g) => g.items.length)
})

function isActive(path: string) {
  if (path === '/agents' && (route.path.startsWith('/agents/business') || route.path.startsWith('/agents/social-video'))) return false
  return path === '/' ? route.path === '/' : route.path === path || route.path.startsWith(path + '/')
}

// Vệt chọn dùng chung, nằm sau các nút: di chuyển mà không thay đổi vùng bấm.
const navTrack = ref<HTMLElement | null>(null)
const activePill = ref<{ top: number; height: number } | null>(null)
const pageContent = ref<HTMLElement | null>(null)
let navObserver: ResizeObserver | undefined
let routeAnimation: Animation | undefined
let motionPreference: MediaQueryList | undefined

function measurePill() {
  const track = navTrack.value
  const active = track?.querySelector<HTMLElement>('[aria-current="page"]')
  if (!track || !active || !active.offsetHeight) {
    activePill.value = null
    return
  }
  activePill.value = { top: active.offsetTop, height: active.offsetHeight }
}

function enterPage() {
  routeAnimation?.cancel()
  if (motionPreference?.matches || !pageContent.value?.animate) return
  // Chỉ fade khung ổn định, không translate/scale khung chứa modal fixed
  // và không dùng key theo URL (giữ vòng đời router, form và scroll).
  routeAnimation = pageContent.value.animate(
    [{ opacity: 0.72 }, { opacity: 1 }],
    { duration: 220, easing: 'cubic-bezier(.22,1,.36,1)' }
  )
}

const onMotionPreference = () => { if (motionPreference?.matches) routeAnimation?.cancel() }
watch([() => route.path, collapsed, groups], () => { void nextTick(measurePill) }, { flush: 'post' })
watch(() => route.path, enterPage, { flush: 'post' })
onMounted(() => {
  motionPreference = window.matchMedia('(prefers-reduced-motion: reduce)')
  motionPreference.addEventListener('change', onMotionPreference)
  measurePill()
  if (typeof ResizeObserver !== 'undefined' && navTrack.value) {
    navObserver = new ResizeObserver(measurePill)
    navObserver.observe(navTrack.value)
  }
  enterPage()
})
onBeforeUnmount(() => {
  navObserver?.disconnect()
  routeAnimation?.cancel()
  motionPreference?.removeEventListener('change', onMotionPreference)
})

function initials(name: string) {
  const parts = name.trim().split(/\s+/)
  return ((parts[0]?.[0] || 'U') + (parts.length > 1 ? parts[parts.length - 1]![0] : '')).toUpperCase()
}

async function logout() {
  try {
    await auth.logout()
  } finally {
    router.push('/login')
  }
}
</script>

<template>
  <div class="flex min-h-dvh">
    <aside
      class="pp-motion-sidebar sticky top-0 hidden h-dvh shrink-0 flex-col border-r border-slate-200 bg-slate-100 lg:flex"
      :class="collapsed ? 'w-16' : 'w-60'"
    >
      <!-- Thương hiệu -->
      <div class="flex h-14 shrink-0 items-center" :class="collapsed ? 'justify-center' : 'justify-between pl-4 pr-2'">
        <router-link to="/" class="flex items-center gap-2.5" aria-label="PagePilot">
          <span class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-emerald-600 text-white">
            <MessageSquare class="h-4 w-4" />
          </span>
          <span v-if="!collapsed" class="text-base font-bold text-slate-900">PagePilot</span>
        </router-link>
        <button
          v-if="!collapsed"
          type="button"
          class="flex h-8 w-8 items-center justify-center rounded-lg text-slate-500 transition-colors hover:bg-slate-200 hover:text-slate-900"
          title="Thu gọn menu"
          aria-label="Thu gọn menu"
          @click="collapsed = true"
        >
          <ChevronsLeft class="h-4 w-4" />
        </button>
      </div>

      <!-- Menu -->
      <nav class="flex-1 overflow-y-auto px-2 pb-4">
        <div ref="navTrack" class="relative isolate" :class="{ 'pp-nav-ready': activePill }">
          <span v-if="activePill" class="pp-nav-pill" aria-hidden="true" :style="{ transform: 'translateY(' + activePill.top + 'px)', height: activePill.height + 'px' }" />
        <div v-for="(g, gi) in groups" :key="g.title" :class="gi ? (collapsed ? 'mt-2 border-t border-slate-200 pt-2' : 'mt-4') : ''">
          <p v-if="g.title && !collapsed" class="px-2.5 pb-1 text-xs text-slate-500">{{ g.title }}</p>
          <router-link
            v-for="it in g.items"
            :key="it.path"
            :to="it.path"
            :title="collapsed ? it.label : undefined"
            :aria-label="collapsed ? it.label : undefined"
            :aria-current="isActive(it.path) ? 'page' : undefined"
            class="pp-nav-link group relative z-10 flex h-8 items-center gap-2.5 rounded-lg border text-[13px] transition-colors"
            :class="[
              isActive(it.path)
                ? 'border-slate-200 bg-white font-semibold text-slate-900'
                : 'border-transparent text-slate-600 hover:bg-slate-200/70 hover:text-slate-900',
              collapsed ? 'justify-center' : 'px-2.5'
            ]"
          >
            <component
              :is="it.icon"
              class="h-4 w-4 shrink-0"
              :class="isActive(it.path) ? 'text-emerald-600' : 'text-slate-500 group-hover:text-slate-700'"
              :stroke-width="1.75"
            />
            <span v-if="!collapsed" class="truncate">{{ it.label }}</span>
          </router-link>
        </div>
        </div>
      </nav>

      <!-- Tài khoản -->
      <div class="shrink-0 border-t border-slate-200 p-2">
        <button
          v-if="collapsed"
          type="button"
          class="flex h-9 w-full items-center justify-center rounded-lg text-slate-500 transition-colors hover:bg-slate-200 hover:text-slate-900"
          title="Mở rộng menu"
          aria-label="Mở rộng menu"
          @click="collapsed = false"
        >
          <ChevronsRight class="h-4 w-4" />
        </button>
        <UiLangSwitcher variant="sidebar" :collapsed="collapsed" />
        <div class="flex items-center gap-2.5" :class="collapsed ? 'flex-col pt-1' : 'py-1 pl-2.5'" :title="collapsed ? userName : undefined">
          <span class="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-slate-800 text-[11px] font-semibold text-white">{{ initials(userName) }}</span>
          <span v-if="!collapsed" class="min-w-0 flex-1">
            <span class="block truncate text-[13px] font-semibold text-slate-900" data-i18n="skip">{{ userName }}</span>
            <span class="block truncate text-xs text-slate-500">{{ role }}</span>
          </span>
          <button
            type="button"
            class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-slate-500 transition-colors hover:bg-rose-50 hover:text-rose-600"
            title="Đăng xuất"
            aria-label="Đăng xuất"
            @click="logout"
          >
            <LogOut class="h-4 w-4" />
          </button>
        </div>
      </div>
    </aside>

    <div ref="pageContent" class="min-w-0 flex-1" data-motion-content>
      <slot />
    </div>
  </div>
</template>
