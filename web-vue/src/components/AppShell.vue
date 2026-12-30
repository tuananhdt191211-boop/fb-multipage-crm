<script setup lang="ts">
// Khung chung cho các trang quản trị: thanh menu bên trái (máy tính), thu gọn được.
// Trên điện thoại thay bằng thanh menu dưới đáy (MobileNav); mỗi trang tự có thanh trên cùng riêng.
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import type { Feature } from '../types/auth'
import {
  Bot,
  CalendarClock,
  ChevronsLeft,
  ChevronsRight,
  Clapperboard,
  CopyCheck,
  Globe,
  Layers,
  LayoutDashboard,
  LogOut,
  Megaphone,
  MessageSquare,
  ScanSearch,
  Send,
  TrendingUp,
  Users,
  KeyRound
} from 'lucide-vue-next'
import { useAuthStore } from '../stores/auth.stores'
import { useOnline } from '@vueuse/core'
import { chatOpen } from '../lib/pwa'
import MobileNav from './MobileNav.vue'
import UiLangSwitcher from './UiLangSwitcher.vue'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const online = useOnline()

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
    { label: 'CSKH tự động', path: '/broadcasts', icon: Send, feature: 'broadcasts' },
    { label: 'Lên lịch đăng bài', path: '/posts', icon: CalendarClock, feature: 'posts' },
    { label: 'Tạo bài tự động', path: '/auto-content', icon: CopyCheck, feature: 'posts' },
    { label: 'Quét bài để đăng', path: '/quet-bai', icon: ScanSearch, feature: 'posts' },
    { label: 'Tạo video', path: '/video-studio', icon: Clapperboard, feature: 'posts' },
    { label: 'Tự động đăng', path: '/auto-post', icon: Bot, feature: 'posts' },
    { label: 'Phân tích đối thủ', path: '/competitors', icon: TrendingUp, feature: 'competitors' },
    { label: 'Website bán hàng', path: '/sites', icon: Globe, feature: 'sites' },
    { label: 'Fanpage', path: '/pages', icon: Layers, feature: 'pages' }
  ]
  const list = all.filter((i) => !i.feature || auth.can(i.feature))
  if (auth.isOwner && auth.can('agents') && auth.can('ai') && auth.can('sites')) list.push({ label: 'AI Agent', path: '/agents', icon: Bot })
  if (auth.isOwner || auth.viewing) list.push({ label: 'Quảng cáo', path: '/ads', icon: Megaphone })
  if (auth.isAdmin && !auth.viewing) list.push({ label: 'Khách hàng', path: '/admin/customers', icon: Users }, { label: 'Khoá API', path: '/admin/keys', icon: KeyRound })
  else if (auth.isOwner) list.push({ label: 'Nhân viên', path: '/team', icon: Users })
  return list
})

function isActive(path: string) {
  return path === '/' ? route.path === '/' : route.path === path || route.path.startsWith(path + '/')
}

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
  <div class="pp-shell flex min-h-dvh" :class="chatOpen ? 'pp-chat-open' : ''">
    <aside
      class="sticky top-0 hidden h-dvh shrink-0 flex-col border-r border-slate-200 bg-white transition-[width] duration-200 lg:flex"
      :class="collapsed ? 'w-[68px]' : 'w-60'"
    >
      <!-- Thương hiệu -->
      <router-link to="/" class="flex h-14 shrink-0 items-center gap-2.5 border-b border-slate-100 px-4">
        <span class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-emerald-600 text-white">
          <MessageSquare class="h-4 w-4" />
        </span>
        <span v-if="!collapsed" class="leading-none">
          <span class="block text-sm font-extrabold tracking-tight text-slate-900">PagePilot</span>
          <span class="mt-0.5 block text-[10px] font-bold uppercase tracking-wider text-emerald-600">Multi-Page CRM</span>
        </span>
      </router-link>

      <!-- Menu -->
      <nav class="flex-1 space-y-0.5 overflow-y-auto p-2.5">
        <router-link
          v-for="it in items"
          :key="it.path"
          :to="it.path"
          :title="collapsed ? it.label : undefined"
          class="group flex items-center gap-3 rounded-lg px-3 py-2 text-[13px] font-semibold transition-colors"
          :class="[
            isActive(it.path) ? 'bg-emerald-50 text-emerald-800' : 'text-slate-600 hover:bg-slate-50 hover:text-slate-900',
            collapsed ? 'justify-center px-0' : ''
          ]"
        >
          <component :is="it.icon" class="h-[18px] w-[18px] shrink-0" :class="isActive(it.path) ? 'text-emerald-600' : 'text-slate-400 group-hover:text-slate-600'" />
          <span v-if="!collapsed" class="truncate">{{ it.label }}</span>
        </router-link>
      </nav>

      <!-- Tài khoản -->
      <div class="shrink-0 space-y-1 border-t border-slate-100 p-2.5">
        <div class="flex items-center gap-2.5 rounded-lg px-2 py-1.5" :class="collapsed ? 'justify-center px-0' : ''" :title="collapsed ? userName : undefined">
          <span class="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-emerald-600 text-[11px] font-bold text-white">{{ initials(userName) }}</span>
          <span v-if="!collapsed" class="min-w-0 flex-1">
            <span class="block truncate text-xs font-bold text-slate-900">{{ userName }}</span>
            <span class="block truncate text-[11px] uppercase text-slate-400">{{ role }}</span>
          </span>
        </div>
        <UiLangSwitcher variant="sidebar" :collapsed="collapsed" />
        <button
          class="flex w-full items-center gap-3 rounded-lg px-3 py-2 text-[13px] font-semibold text-slate-500 hover:bg-rose-50 hover:text-rose-600"
          :class="collapsed ? 'justify-center px-0' : ''"
          :title="collapsed ? 'Đăng xuất' : undefined"
          @click="logout"
        >
          <LogOut class="h-[18px] w-[18px] shrink-0" />
          <span v-if="!collapsed">Đăng xuất</span>
        </button>
        <button
          class="flex w-full items-center gap-3 rounded-lg px-3 py-2 text-[13px] font-semibold text-slate-400 hover:bg-slate-50 hover:text-slate-700"
          :class="collapsed ? 'justify-center px-0' : ''"
          :title="collapsed ? 'Mở rộng menu' : 'Thu gọn menu'"
          @click="collapsed = !collapsed"
        >
          <component :is="collapsed ? ChevronsRight : ChevronsLeft" class="h-[18px] w-[18px] shrink-0" />
          <span v-if="!collapsed">Thu gọn</span>
        </button>
      </div>
    </aside>

    <div class="pp-shell-main min-w-0 flex-1">
      <slot />
    </div>

    <p v-if="!online" data-testid="offline" class="fixed inset-x-0 bottom-[var(--pp-tabbar)] z-[70] bg-slate-900 px-4 py-1.5 text-center text-xs font-semibold text-white">Mất kết nối mạng. Dữ liệu sẽ cập nhật khi có mạng lại.</p>
    <MobileNav :items="items" :is-active="isActive" :user-name="userName" :role="role" @logout="logout" />
  </div>
</template>
