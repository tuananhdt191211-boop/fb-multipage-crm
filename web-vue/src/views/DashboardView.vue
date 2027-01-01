<script setup lang="ts">
import MotionNumber from "../components/MotionNumber.vue"
import { Puzzle } from "lucide-vue-next"
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  ArrowRight,
  BookOpen,
  CalendarClock,
  Check,
  Clapperboard,
  Layers,
  LayoutDashboard,
  LogOut,
  Megaphone,
  Globe,
  Menu,
  MessageSquare,
  RefreshCw,
  Send,
  TrendingUp,
  Users,
  X
} from 'lucide-vue-next'
import { api } from '../lib/api'
import { useAuthStore } from './../stores/auth.stores'
import type { FacebookPageItem } from '../types/page'
import type { Feature } from '../types/auth'
import UiLangSwitcher from '../components/UiLangSwitcher.vue'
import PageTag from '../components/PageTag.vue'
import { pageColor } from '../lib/pageColor'

interface ConversationSummary {
  id: number
  page_id: string
  page_name: string
  customer_name: string
  last_message: string
  last_message_time: string
  unread_count: number
}

interface UpcomingPost {
  id: number
  content: string
  page_ids_json: string
  page_names_json: string
  scheduled_at: string
  status: string
}

const router = useRouter()
const route = useRoute()
const authStore = useAuthStore()
const sitesCount = ref(0)
const deniedNotice = computed(() => route.query.denied === '1')

const pages = ref<FacebookPageItem[]>([])
const conversations = ref<ConversationSummary[]>([])
const posts = ref<UpcomingPost[]>([])
const loadFailed = ref(false)
const loadingStats = ref(true)
const syncingAll = ref(false)
const toastMessage = ref('')
const mobileMenuOpen = ref(false)

const currentUser = computed(() => (authStore.user || {}) as Record<string, any>)
const userName = computed(() => currentUser.value.full_name || currentUser.value.name || 'Quản trị viên')
const userEmail = computed(() => currentUser.value.email || '')
const roleNames: Record<string, string> = { admin: 'ADMIN', customer: 'KHÁCH HÀNG', staff: 'NHÂN VIÊN' }
const userRole = computed(() => roleNames[String(currentUser.value.system_role || '')] || 'KHÁCH HÀNG')

// Khách hàng mới có dữ liệu trống: hướng dẫn nhập dữ liệu đầu tiên (kết nối Fanpage, tạo website bán hàng)
const onboardingSteps = computed(() => {
  const steps: { key: string; title: string; desc: string; path: string; done: boolean }[] = []
  if (authStore.can('pages') && authStore.isOwner) {
    steps.push({ key: 'pages', title: 'Kết nối Fanpage Facebook', desc: 'Gộp Fanpage của bạn để nhận tin nhắn, đăng bài và chăm sóc khách tại một nơi.', path: '/pages', done: pages.value.length > 0 })
  }
  if (authStore.can('sites') && authStore.isOwner) {
    steps.push({ key: 'sites', title: 'Tạo website bán hàng', desc: 'Dựng web bán hàng của bạn, thêm sản phẩm và nhận đơn hàng.', path: '/sites', done: sitesCount.value > 0 })
  }
  return steps
})
const showOnboarding = computed(() => !loadingStats.value && !authStore.viewing && onboardingSteps.value.some((s) => !s.done))

const activePagesCount = computed(() => pages.value.filter((p) => p.is_connected).length)
const totalUnreadCount = computed(() =>
  conversations.value.reduce((sum, item) => sum + (item.unread_count || 0), 0)
)
const recentUnreadConversations = computed(() =>
  conversations.value.filter((c) => c.unread_count > 0).slice(0, 6)
)

// Tin chờ trả lời chia theo Fanpage, nhiều nhất trước (thanh màu ở đầu khung "Khách chờ trả lời")
const unreadByPage = computed(() => {
  const by = new Map<string, { page_id: string; name: string; count: number }>()
  for (const c of conversations.value) {
    if (!c.unread_count) continue
    const row = by.get(c.page_id) || { page_id: c.page_id, name: c.page_name, count: 0 }
    row.count += c.unread_count
    by.set(c.page_id, row)
  }
  return [...by.values()].sort((a, b) => b.count - a.count)
})

function parseList(json: string): string[] {
  try {
    const v = JSON.parse(json || '[]')
    return Array.isArray(v) ? v.map(String) : []
  } catch {
    return []
  }
}
const upcomingAll = computed(() =>
  posts.value.filter((p) => p.status === 'pending').sort((a, b) => +new Date(a.scheduled_at) - +new Date(b.scheduled_at))
)
const upcomingPosts = computed(() =>
  upcomingAll.value.slice(0, 4).map((p) => {
    const names = parseList(p.page_names_json)
    return { ...p, pages: parseList(p.page_ids_json).map((id, i) => ({ id, name: names[i] || id })) }
  })
)

const pad = (n: number) => String(n).padStart(2, '0')
function postTime(iso: string) {
  const d = new Date(iso)
  return `${pad(d.getHours())}:${pad(d.getMinutes())}`
}
function postDay(iso: string) {
  const d = new Date(iso)
  const day = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime()
  const diff = Math.round((day(d) - day(new Date())) / 86400000)
  return diff === 0 ? 'Hôm nay' : diff === 1 ? 'Ngày mai' : `${pad(d.getDate())}/${pad(d.getMonth() + 1)}`
}
function waited(iso: string) {
  const min = Math.max(0, Math.floor((Date.now() - +new Date(iso)) / 60000))
  if (min < 1) return 'Vừa xong'
  if (min < 60) return `${min} phút`
  if (min < 1440) return `${Math.floor(min / 60)} giờ`
  return `${Math.floor(min / 1440)} ngày`
}

const kpis = computed(() => {
  const list: { label: string; value: number; of?: number; alert?: boolean }[] = []
  if (authStore.can('inbox')) {
    list.push(
      { label: 'Tin chưa đọc', value: totalUnreadCount.value, alert: totalUnreadCount.value > 0 },
      { label: 'Tổng hội thoại', value: conversations.value.length }
    )
  }
  if (authStore.can('pages') || authStore.can('inbox')) {
    list.push({ label: 'Page hoạt động', value: activePagesCount.value, of: pages.value.length })
  }
  if (authStore.can('posts')) list.push({ label: 'Bài sắp đăng', value: upcomingAll.value.length })
  return list
})

const navItems = computed(() => {
  const all = [
    { label: 'Tổng quan', path: '/', icon: LayoutDashboard, active: true, badge: 0, feature: '' },
    { label: 'Hộp thư đa Page', path: '/inbox', icon: MessageSquare, active: false, badge: totalUnreadCount.value, feature: 'inbox' },
    { label: 'Tiện ích Facebook', path: '/extension', icon: Puzzle, active: false, badge: 0, feature: '' },
    { label: 'CSKH tự động', path: '/broadcasts', icon: Send, active: false, badge: 0, feature: 'broadcasts' },
    { label: 'Phân tích đối thủ', path: '/competitors', icon: TrendingUp, active: false, badge: 0, feature: 'competitors' },
    { label: 'Lên lịch đăng bài', path: '/posts', icon: CalendarClock, active: false, badge: 0, feature: 'posts' },
    { label: 'Tạo video', path: '/video-studio', icon: Clapperboard, active: false, badge: 0, feature: 'posts' },
    { label: 'Gộp Fanpage', path: '/pages', icon: Layers, active: false, badge: 0, feature: 'pages' },
    { label: 'Website bán hàng', path: '/sites', icon: Globe, active: false, badge: 0, feature: 'sites' }
  ]
  // Chỉ hiện các trang tài khoản này được dùng
  const list = all.filter((i) => !i.feature || authStore.can(i.feature as Feature))
  if (authStore.isOwner && !authStore.viewing && authStore.can('inbox') && authStore.can('broadcasts')) list.splice(2,0,{ label: 'Inbox Pro', path: '/inbox-pro', icon: Send, active: false, badge: 0, feature: 'broadcasts' })
  if (authStore.isOwner && authStore.can('agents') && authStore.can('sites') && authStore.can('ai')) list.push({ label: 'AI Agent', path: '/agents', icon: Globe, active: false, badge: 0, feature: 'agents' })
  if (authStore.isOwner || authStore.viewing) list.push({ label: 'Quảng cáo', path: '/ads', icon: Megaphone, active: false, badge: 0, feature: '' })
  if (authStore.isAdmin && !authStore.viewing) list.push({ label: 'Khách hàng', path: '/admin/customers', icon: Users, active: false, badge: 0, feature: '' })
  else if (authStore.isOwner) list.push({ label: 'Nhân viên', path: '/team', icon: Users, active: false, badge: 0, feature: '' })
  list.push({ label: 'Hướng dẫn sử dụng', path: '/help', icon: BookOpen, active: false, badge: 0, feature: '' })
  return list
})

const featureModules = computed(() => {
  const items = [
    {
      title: 'Hộp thư chat gộp đa Page',
      path: '/inbox',
      stat: totalUnreadCount.value > 0 ? `${totalUnreadCount.value} tin chưa đọc` : 'Đã phản hồi hết',
      icon: MessageSquare,
      description: 'Tập trung toàn bộ tin nhắn Messenger từ nhiều Fanpage về một màn hình, hỗ trợ gửi ảnh và phân loại đơn.'
    },
    {
      title: 'Chăm sóc khách cũ tự động',
      path: '/broadcasts',
      stat: `${conversations.value.length} khách tiềm năng`,
      icon: Send,
      description: 'Quét toàn bộ khách đã nhắn tin trên Meta Business và tự động nhắn lại theo kịch bản xoay vòng an toàn.'
    },
    {
      title: 'Phân tích đối thủ cạnh tranh',
      path: '/competitors',
      stat: 'Theo dõi nội dung',
      icon: TrendingUp,
      description: 'Giám sát tần suất đăng bài, nội dung tương tác cao và chiến lược truyền thông của các Fanpage đối thủ.'
    },
    {
      title: 'Lên lịch & Đăng bài đa Page',
      path: '/posts',
      stat: 'Tự động hóa nội dung',
      icon: CalendarClock,
      description: 'Soạn thảo bài viết, đính kèm hình ảnh và hẹn giờ xuất bản đồng loạt lên nhiều Fanpage cùng lúc.'
    },
    {
      title: 'Quản lý & Kết nối Fanpage',
      path: '/pages',
      stat: `${activePagesCount.value}/${pages.value.length} Page bật`,
      icon: Layers,
      description: 'Đồng bộ danh sách Fanpage từ Facebook, bật/tắt trạng thái kết nối và làm mới Page Access Token.'
    }
  ]

  if (authStore.isAdmin && !authStore.viewing) {
    items.push({
      title: 'Quản lý khách hàng',
      path: '/admin/customers',
      stat: 'Theo dõi toàn bộ khách hàng',
      icon: Users,
      description: 'Xem số liệu từng khách hàng, bật / tắt trang được dùng, đặt giới hạn, khoá tài khoản hoặc xem như khách.'
    })
  } else if (authStore.isOwner) {
    items.push({
      title: 'Nhân viên của bạn',
      path: '/team',
      stat: 'Tạo tài khoản nhân viên',
      icon: Users,
      description: 'Mời nhân viên làm việc chung trên dữ liệu của bạn và chọn trang mỗi người được dùng.'
    })
  }

  // Chỉ hiện các trang tài khoản này được dùng
  const featureOf: Record<string, Feature> = { '/inbox': 'inbox', '/broadcasts': 'broadcasts', '/competitors': 'competitors', '/posts': 'posts', '/pages': 'pages', '/sites': 'sites' }
  return items.filter((m) => !featureOf[m.path] || authStore.can(featureOf[m.path]!))
})

function getInitials(name: string) {
  if (!name) return 'U'
  const parts = name.trim().split(/\s+/)
  if (parts.length === 1) return parts[0].charAt(0).toUpperCase()
  return (parts[0].charAt(0) + parts[parts.length - 1].charAt(0)).toUpperCase()
}

function goTo(path: string) {
  mobileMenuOpen.value = false
  router.push(path)
}

async function fetchOverviewData() {
  loadingStats.value = true
  try {
    // Chỉ tải dữ liệu của các trang tài khoản được dùng (trang không được cấp sẽ báo 403)
    const none = Promise.reject(new Error('no-access'))
    none.catch(() => {})
    const [pagesRes, inboxRes, sitesRes, postsRes] = await Promise.allSettled([
      authStore.can('pages') || authStore.can('inbox') ? api.get<{ pages: FacebookPageItem[] }>('/pages') : none,
      authStore.can('inbox') ? api.get<{ conversations: ConversationSummary[] }>('/inbox/conversations') : none,
      authStore.can('sites') ? api.get<{ sites: unknown[] }>('/storefront/sites') : none,
      authStore.can('posts') ? api.get<{ posts: UpcomingPost[] }>('/posts') : none
    ])

    if (pagesRes.status === 'fulfilled') {
      pages.value = (pagesRes.value as any).data.pages || []
    }
    if (inboxRes.status === 'fulfilled') {
      conversations.value = (inboxRes.value as any).data.conversations || []
    }
    if (sitesRes.status === 'fulfilled') {
      sitesCount.value = ((sitesRes.value as any).data.sites || []).length
    }
    if (postsRes.status === 'fulfilled') {
      posts.value = (postsRes.value as any).data.posts || []
    }
    loadFailed.value = [pagesRes, inboxRes, sitesRes, postsRes].some(
      (r) => r.status === 'rejected' && (r.reason as Error)?.message !== 'no-access'
    )
  } finally {
    loadingStats.value = false
  }
}

async function handleQuickSync() {
  syncingAll.value = true
  toastMessage.value = ''
  try {
    const { data } = await api.post<{ message: string }>('/inbox/sync')
    toastMessage.value = data.message || 'Đã đồng bộ tin nhắn mới nhất!'
    await fetchOverviewData()
    setTimeout(() => {
      toastMessage.value = ''
    }, 3500)
  } catch {
    router.push('/inbox')
  } finally {
    syncingAll.value = false
  }
}

async function handleLogout() {
  try {
    await authStore.logout()
  } finally {
    router.push('/login')
  }
}

onMounted(fetchOverviewData)
</script>

<template>
  <div class="min-h-screen bg-slate-50 text-slate-900 antialiased flex">
    <!-- Backdrop mobile -->
    <div
      v-if="mobileMenuOpen"
      @click="mobileMenuOpen = false"
      class="fixed inset-0 z-40 bg-slate-900/40 backdrop-blur-xs lg:hidden"
    ></div>

    <!-- Left Sidebar Navigation (Cố định bên trái, rõ ràng, không bao giờ cắt chữ) -->
    <aside
      class="fixed inset-y-0 left-0 z-50 flex w-64 flex-col border-r border-slate-200/80 bg-white transition-transform duration-200 lg:hidden"
      :class="mobileMenuOpen ? 'translate-x-0' : '-translate-x-full'"
    >
      <!-- Brand Header -->
      <div class="flex h-16 items-center justify-between border-b border-slate-100 px-5">
        <button @click="goTo('/')" class="flex items-center gap-3 text-left cursor-pointer">
          <div class="flex h-9 w-9 items-center justify-center rounded-xl bg-emerald-600 text-white shadow-xs">
            <MessageSquare class="h-4.5 w-4.5" />
          </div>
          <span class="text-base font-bold text-slate-900">PagePilot</span>
        </button>

        <button
          @click="mobileMenuOpen = false"
          class="rounded-lg p-1.5 text-slate-400 hover:bg-slate-100 lg:hidden"
        >
          <X class="h-5 w-5" />
        </button>
      </div>

      <!-- Navigation List -->
      <div class="flex-1 overflow-y-auto px-3.5 py-5 space-y-1">
        <button
          v-for="item in navItems"
          :key="item.path"
          @click="goTo(item.path)"
          class="flex w-full items-center justify-between rounded-xl px-3.5 py-2.5 text-[13px] font-semibold transition-all cursor-pointer"
          :class="
            item.active
              ? 'bg-slate-100 text-slate-900'
              : 'text-slate-600 hover:bg-slate-50 hover:text-slate-900'
          "
        >
          <span class="flex items-center gap-3">
            <component
              :is="item.icon"
              class="h-4 w-4 shrink-0"
              :class="item.active ? 'text-emerald-600' : 'text-slate-400'"
            />
            <span>{{ item.label }}</span>
          </span>

          <span
            v-if="item.badge > 0"
            class="rounded-full bg-emerald-600 px-2 py-0.5 text-[10px] font-bold text-white"
          >
            {{ item.badge }}
          </span>
        </button>
      </div>

      <!-- Bottom User Card + Logout -->
      <div class="border-t border-slate-100 p-3.5 space-y-2.5">
        <div class="flex items-center gap-2.5 rounded-xl bg-slate-50 p-2.5 ring-1 ring-slate-200/60">
          <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-emerald-600 text-xs font-bold text-white">
            {{ getInitials(userName) }}
          </div>
          <div class="min-w-0 flex-1 leading-tight">
            <div class="flex items-center gap-1.5">
              <span class="truncate text-xs font-bold !text-slate-900">{{ userName }}</span>
              <span class="shrink-0 rounded bg-emerald-100 px-1.5 py-0.5 text-[9px] font-extrabold text-emerald-800">
                {{ userRole }}
              </span>
            </div>
            <p v-if="userEmail" class="mt-0.5 truncate text-[11px] text-slate-400">{{ userEmail }}</p>
          </div>
        </div>

        <UiLangSwitcher variant="sidebar" />

        <button
          @click="handleLogout"
          class="flex w-full items-center justify-center gap-2 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-semibold text-slate-600 transition hover:border-rose-200 hover:bg-rose-50 hover:text-rose-600 cursor-pointer"
        >
          <LogOut class="h-3.5 w-3.5" />
          <span>Đăng xuất tài khoản</span>
        </button>
      </div>
    </aside>

    <!-- Nội dung -->
    <div class="flex min-w-0 flex-1 flex-col">
      <header class="sticky top-0 z-20 flex h-14 items-center justify-between gap-3 border-b border-slate-200 bg-white px-4 sm:px-6">
        <div class="flex min-w-0 items-center gap-3">
          <button
            type="button"
            aria-label="Mở menu"
            @click="mobileMenuOpen = true"
            class="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg border border-slate-200 text-slate-600 hover:bg-slate-50 lg:hidden"
          >
            <Menu class="h-5 w-5" />
          </button>
          <h1 class="truncate text-base font-semibold text-slate-900">Tổng quan</h1>
        </div>

        <div class="flex shrink-0 items-center gap-2">
          <button
            v-if="authStore.can('inbox') && !authStore.viewing"
            type="button"
            @click="handleQuickSync"
            :disabled="syncingAll"
            class="inline-flex h-9 items-center gap-2 rounded-lg border border-slate-200 bg-white px-3 text-[13px] font-semibold text-slate-700 transition-colors hover:bg-slate-50 disabled:opacity-60"
          >
            <RefreshCw class="h-4 w-4 text-slate-500" :class="{ 'animate-spin': syncingAll }" />
            <span>{{ syncingAll ? 'Đang đồng bộ...' : 'Đồng bộ tin mới' }}</span>
          </button>
          <button
            v-if="authStore.can('inbox')"
            type="button"
            @click="goTo('/inbox')"
            class="hidden h-9 items-center rounded-lg bg-emerald-600 px-4 text-[13px] font-semibold text-white transition-colors hover:bg-emerald-700 sm:inline-flex"
          >
            Mở Hộp thư
          </button>
        </div>
      </header>

      <div
        v-if="toastMessage"
        role="status"
        class="border-b border-emerald-200 bg-emerald-50 px-4 py-2 text-center text-[13px] font-semibold text-emerald-800"
      >
        {{ toastMessage }}
      </div>

      <main class="mx-auto w-full max-w-7xl space-y-5 px-4 py-5 text-left sm:px-6 sm:py-6">
        <p v-if="deniedNotice" data-testid="denied-notice" class="rounded-xl border border-amber-200 bg-amber-50 px-4 py-3 text-sm text-amber-900">
          Tài khoản của bạn chưa được cấp quyền vào trang đó. Hãy liên hệ admin (hoặc chủ tài khoản) nếu bạn cần dùng.
        </p>

        <div v-if="loadFailed" role="alert" class="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-sm text-rose-800">
          <span>Chưa tải được hết dữ liệu nên số bên dưới có thể thiếu.</span>
          <button type="button" class="h-8 rounded-lg border border-rose-200 bg-white px-3 text-[13px] font-semibold text-rose-700 hover:bg-rose-100" @click="fetchOverviewData">Thử lại</button>
        </div>

        <!-- Khách hàng mới: nhập dữ liệu đầu tiên -->
        <section v-if="showOnboarding" data-testid="onboarding" class="rounded-2xl border border-slate-200 bg-white p-5">
          <h2 class="text-base font-semibold text-slate-900">Bắt đầu với tài khoản mới của bạn</h2>
          <p class="mt-1 text-[13px] text-slate-500">Tài khoản của bạn là một không gian dữ liệu riêng và đang trống. Hãy nhập dữ liệu của bạn để bắt đầu:</p>
          <div class="mt-4 divide-y divide-slate-100 border-t border-slate-100">
            <button v-for="s in onboardingSteps" :key="s.key" type="button" class="group flex w-full items-center gap-3 py-3 text-left" :data-step="s.key" @click="goTo(s.path)">
              <span class="flex h-6 w-6 shrink-0 items-center justify-center rounded-full border" :class="s.done ? 'border-emerald-600 bg-emerald-600 text-white' : 'border-slate-300'">
                <Check v-if="s.done" class="h-3.5 w-3.5" />
              </span>
              <span class="min-w-0 flex-1">
                <span class="block text-sm font-semibold" :class="s.done ? 'text-slate-500' : 'text-slate-900'">{{ s.title }}</span>
                <span v-if="!s.done" class="block text-[13px] text-slate-500">{{ s.desc }}</span>
              </span>
              <ArrowRight class="h-4 w-4 shrink-0 text-slate-400 group-hover:text-slate-700" />
            </button>
          </div>
        </section>

        <!-- Số liệu: một dải, không phải bốn thẻ rời -->
        <dl class="pp-motion-stagger grid grid-cols-2 gap-px overflow-hidden rounded-2xl border border-slate-200 bg-slate-200 lg:grid-cols-4">
          <div v-for="k in kpis" :key="k.label" class="bg-white px-5 py-4">
            <dt class="text-[13px] text-slate-500">{{ k.label }}</dt>
            <dd class="mt-1 text-2xl font-semibold" :class="k.alert ? 'text-amber-700' : 'text-slate-900'">
              <span v-if="loadingStats" class="inline-block h-6 w-10 rounded bg-slate-100 pp-motion-enter" aria-hidden="true" />
              <template v-else><MotionNumber :value="k.value" /><span v-if="k.of" class="text-base font-normal text-slate-500">/{{ k.of }}</span></template>
            </dd>
          </div>
        </dl>

        <div class="pp-motion-stagger grid grid-cols-1 items-start gap-5 lg:grid-cols-3">
          <!-- Khách chờ trả lời -->
          <section v-if="authStore.can('inbox')" class="overflow-hidden rounded-2xl border border-slate-200 bg-white lg:col-span-2" data-testid="waiting">
            <div class="flex items-center justify-between gap-3 px-5 pt-4">
              <h2 class="text-base font-semibold text-slate-900">Khách chờ trả lời</h2>
              <router-link to="/inbox" class="text-[13px] font-semibold text-emerald-700 hover:underline">Mở Hộp thư</router-link>
            </div>

            <!-- Tin chờ nằm ở Page nào: mỗi Page một màu -->
            <div v-if="unreadByPage.length" class="px-5 pt-4">
              <div class="flex h-3 gap-0.5 overflow-hidden rounded" aria-hidden="true">
                <span v-for="p in unreadByPage" :key="p.page_id" class="min-w-1.5" :style="{ flexGrow: p.count, background: pageColor(p.page_id).bar }" />
              </div>
              <ul class="mt-3 flex flex-wrap gap-x-5 gap-y-1.5 text-[13px] text-slate-600">
                <li v-for="p in unreadByPage.slice(0, 6)" :key="p.page_id" class="flex min-w-0 items-center gap-2">
                  <span class="h-2.5 w-2.5 shrink-0 rounded-sm" :style="{ background: pageColor(p.page_id).bar }" aria-hidden="true" />
                  <span class="truncate" data-i18n="skip">{{ p.name }}</span>
                  <span class="font-semibold tabular-nums text-slate-900">{{ p.count }}</span>
                </li>
              </ul>
            </div>

            <div v-if="loadingStats" class="space-y-3 p-5" aria-hidden="true">
              <div v-for="n in 4" :key="n" class="h-10 rounded-lg bg-slate-100" />
            </div>
            <p v-else-if="recentUnreadConversations.length === 0" class="px-5 py-10 text-center text-[13px] text-slate-500">
              Không còn tin nào chờ trả lời.
            </p>
            <div v-else class="mt-4 divide-y divide-slate-100 border-t border-slate-100">
              <button
                v-for="conv in recentUnreadConversations"
                :key="conv.id"
                type="button"
                @click="goTo('/inbox')"
                class="flex w-full items-center gap-3 px-5 py-3 text-left transition-colors hover:bg-slate-50"
              >
                <PageTag :page-id="conv.page_id" :name="conv.page_name" />
                <span class="min-w-0 flex-1">
                  <span class="flex items-baseline gap-2">
                    <span class="truncate text-sm font-semibold text-slate-900" data-i18n="skip">{{ conv.customer_name }}</span>
                    <span class="hidden truncate text-xs text-slate-500 sm:inline" data-i18n="skip">{{ conv.page_name }}</span>
                  </span>
                  <span class="block truncate text-[13px] text-slate-600" data-i18n="skip">{{ conv.last_message }}</span>
                </span>
                <span class="shrink-0 text-right">
                  <span class="block text-xs tabular-nums text-slate-500">{{ waited(conv.last_message_time) }}</span>
                  <span class="mt-0.5 inline-flex h-5 min-w-5 items-center justify-center rounded-full bg-emerald-600 px-1.5 text-[11px] font-semibold tabular-nums text-white">{{ conv.unread_count }}</span>
                </span>
              </button>
            </div>
          </section>

          <div class="space-y-5" :class="authStore.can('inbox') ? '' : 'lg:col-span-3'">
            <!-- Bài sắp đăng -->
            <section v-if="authStore.can('posts')" class="rounded-2xl border border-slate-200 bg-white" data-testid="upcoming">
              <div class="flex items-center justify-between gap-3 px-5 pb-3 pt-4">
                <h2 class="text-base font-semibold text-slate-900">Bài sắp đăng</h2>
                <router-link to="/posts" class="text-[13px] font-semibold text-emerald-700 hover:underline">Lên lịch</router-link>
              </div>
              <p v-if="!loadingStats && upcomingPosts.length === 0" class="border-t border-slate-100 px-5 py-6 text-[13px] text-slate-500">
                Chưa có bài nào hẹn giờ.
              </p>
              <ul v-else class="divide-y divide-slate-100 border-t border-slate-100">
                <li v-for="p in upcomingPosts" :key="p.id" class="flex gap-4 px-5 py-3">
                  <span class="w-16 shrink-0">
                    <span class="block text-sm font-semibold tabular-nums text-slate-900">{{ postTime(p.scheduled_at) }}</span>
                    <span class="block text-xs text-slate-500">{{ postDay(p.scheduled_at) }}</span>
                  </span>
                  <span class="min-w-0 flex-1">
                    <span class="line-clamp-2 text-[13px] text-slate-700" data-i18n="skip">{{ p.content }}</span>
                    <span class="mt-1.5 flex flex-wrap items-center gap-1">
                      <PageTag v-for="pg in p.pages.slice(0, 6)" :key="pg.id" :page-id="pg.id" :name="pg.name" size="sm" />
                      <span v-if="p.pages.length > 6" class="text-xs text-slate-500">+{{ p.pages.length - 6 }}</span>
                    </span>
                  </span>
                </li>
              </ul>
            </section>

            <!-- Fanpage -->
            <section v-if="authStore.can('pages')" class="rounded-2xl border border-slate-200 bg-white">
              <div class="flex items-center justify-between gap-3 px-5 pb-3 pt-4">
                <h2 class="text-base font-semibold text-slate-900">Fanpage đang kết nối</h2>
                <router-link to="/pages" class="text-[13px] font-semibold text-emerald-700 hover:underline">Tất cả Page</router-link>
              </div>
              <p v-if="!loadingStats && pages.length === 0" class="border-t border-slate-100 px-5 py-6 text-[13px] text-slate-500">
                Chưa có Fanpage nào được gộp.
              </p>
              <ul v-else class="divide-y divide-slate-100 border-t border-slate-100">
                <li v-for="page in pages.slice(0, 5)" :key="page.id" class="flex items-center gap-3 px-5 py-2.5">
                  <PageTag :page-id="page.page_id" :name="page.name" size="sm" />
                  <span class="min-w-0 flex-1 truncate text-[13px] text-slate-900" data-i18n="skip">{{ page.name }}</span>
                  <span class="shrink-0 text-xs" :class="page.is_connected ? 'text-emerald-700' : 'text-slate-500'">{{ page.is_connected ? 'Hoạt động' : 'Tạm ngưng' }}</span>
                </li>
              </ul>
            </section>
          </div>
        </div>

        <!-- Lối tắt tới các chức năng -->
        <section>
          <h2 class="mb-3 text-base font-semibold text-slate-900">Truy cập nhanh chức năng</h2>
          <div class="divide-y divide-slate-100 overflow-hidden rounded-2xl border border-slate-200 bg-white">
            <button
              v-for="mod in featureModules"
              :key="mod.path"
              type="button"
              @click="goTo(mod.path)"
              class="group flex w-full items-center gap-4 px-5 py-3 text-left transition-colors hover:bg-slate-50"
            >
              <component :is="mod.icon" class="h-[18px] w-[18px] shrink-0 text-slate-500 group-hover:text-emerald-600" :stroke-width="1.75" />
              <span class="min-w-0 flex-1 lg:flex lg:items-baseline lg:gap-4">
                <span class="block shrink-0 text-sm font-semibold text-slate-900 lg:w-60">{{ mod.title }}</span>
                <span class="block text-[13px] text-slate-500 lg:min-w-0 lg:flex-1 lg:truncate">{{ mod.description }}</span>
              </span>
              <span class="hidden shrink-0 text-xs text-slate-500 md:block">{{ mod.stat }}</span>
              <ArrowRight class="h-4 w-4 shrink-0 text-slate-400 group-hover:text-slate-700" />
            </button>
          </div>
        </section>
      </main>
    </div>
  </div>
</template>
