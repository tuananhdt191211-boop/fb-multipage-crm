<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import {
  ArrowLeft,
  Check,
  CheckCircle2,
  Copy,
  ExternalLink,
  Facebook,
  KeyRound,
  Layers,
  Loader2,
  PauseCircle,
  Plus,
  Power,
  RefreshCw,
  Search,
  Trash2,
  X
} from 'lucide-vue-next'
import { api } from '@/lib/api'
import type { FacebookPageItem } from '@/types/page'

const router = useRouter()

const pages = ref<FacebookPageItem[]>([])
const loading = ref(false)
const submitting = ref(false)
const syncing = ref(false)
const searchQuery = ref('')
const statusFilter = ref<'all' | 'active' | 'paused'>('all')
const message = ref('')
const errorMsg = ref('')
const copiedId = ref('')
const brokenAvatars = ref<Record<string, boolean>>({})

const showAddModal = ref(false)
const showSyncModal = ref(false)
const userTokenInput = ref('')

// Đồng bộ từ FB gồm 2 bước: (1) dán User Token → liệt kê Page, (2) khách tick chọn Page nào cần gộp
type SyncPageStatus = 'new' | 'connected' | 'taken' | 'no_token'
interface SyncPreviewPage {
  page_id: string
  name: string
  category: string
  avatar_url: string
  status: SyncPageStatus
  account: number // số thứ tự token mở được Page này
}
interface SyncAccount {
  index: number
  name: string
  pages: number
  short_lived: boolean
  error: string
}
const syncStep = ref<'token' | 'pick'>('token')
const previewing = ref(false)
const syncError = ref('')
const syncAccounts = ref<SyncAccount[]>([]) // kết quả của từng token
const expiredIds = ref<number[]>([]) // Page mà Facebook báo token đã hết hạn
const previewPages = ref<SyncPreviewPage[]>([])
const selectedIds = ref<string[]>([])
const pickQuery = ref('')
const userTokens = computed(() => userTokenInput.value.split(/\s+/).filter(Boolean))
const shortLived = computed(() => syncAccounts.value.some((a) => a.short_lived && a.pages > 0))
const accountName = (index: number) => syncAccounts.value.find((a) => a.index === index)?.name || `#${index}`
const maxPages = ref(0) // 0 = không giới hạn
const currentPages = ref(0)

const form = reactive({
  page_id: '',
  name: '',
  category: 'Bán hàng / Shop',
  avatar_url: '',
  access_token: ''
})

const activeCount = computed(() => pages.value.filter((p) => p.is_connected).length)
const pausedCount = computed(() => pages.value.length - activeCount.value)

const filteredPages = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return pages.value.filter((p) => {
    if (statusFilter.value === 'active' && !p.is_connected) return false
    if (statusFilter.value === 'paused' && p.is_connected) return false
    if (!q) return true
    return (
      p.name.toLowerCase().includes(q) ||
      p.page_id.toLowerCase().includes(q) ||
      (p.category || '').toLowerCase().includes(q)
    )
  })
})

function copyPageId(pageId: string) {
  navigator.clipboard?.writeText(pageId)
  copiedId.value = pageId
  setTimeout(() => {
    if (copiedId.value === pageId) copiedId.value = ''
  }, 1800)
}

async function fetchPages() {
  loading.value = true
  errorMsg.value = ''
  try {
    const { data } = await api.get<{ pages: FacebookPageItem[] }>('/pages')
    pages.value = data.pages || []
    void checkTokens()
  } catch (err: any) {
    errorMsg.value = err.response?.data?.error || 'Không thể tải danh sách Fanpage.'
  } finally {
    loading.value = false
  }
}

// Chạy ngầm, lỗi thì bỏ qua: chỉ để báo Page nào cần nối lại
async function checkTokens() {
  try {
    const { data } = await api.get<{ expired: number[] }>('/pages/token-check')
    expiredIds.value = data.expired || []
  } catch {
    /* bỏ qua */
  }
}

async function handleConnectPage() {
  submitting.value = true
  message.value = ''
  errorMsg.value = ''
  try {
    const { data } = await api.post<{ message: string; page: FacebookPageItem }>('/pages/connect', {
      page_id: form.page_id.trim(),
      name: form.name.trim(),
      category: form.category.trim(),
      avatar_url: form.avatar_url.trim(),
      access_token: form.access_token.trim()
    })
    message.value = data.message
    form.page_id = ''
    form.name = ''
    form.avatar_url = ''
    form.access_token = ''
    showAddModal.value = false
    await fetchPages()
  } catch (err: any) {
    errorMsg.value = err.response?.data?.error || 'Gộp Fanpage thất bại.'
  } finally {
    submitting.value = false
  }
}

const isSelectable = (p: SyncPreviewPage) => p.status === 'new' || p.status === 'connected'

// Số chỗ còn trống theo giới hạn Fanpage của tài khoản (chỉ Page MỚI mới tốn chỗ; Page đã gộp chọn lại thì không)
const slotsLeft = computed(() => (maxPages.value > 0 ? Math.max(0, maxPages.value - currentPages.value) : Infinity))
const selectedNewCount = computed(
  () => previewPages.value.filter((p) => p.status === 'new' && selectedIds.value.includes(p.page_id)).length
)
const filteredPreview = computed(() => {
  const q = pickQuery.value.trim().toLowerCase()
  if (!q) return previewPages.value
  return previewPages.value.filter(
    (p) => p.name.toLowerCase().includes(q) || p.page_id.includes(q) || (p.category || '').toLowerCase().includes(q)
  )
})
const selectableInView = computed(() => filteredPreview.value.filter(isSelectable))
// "Chọn tất cả" hiện đã tick khi không còn Page nào chọn thêm được (đã chọn hết, hoặc phần còn lại bị chặn bởi giới hạn)
const allInViewSelected = computed(
  () =>
    selectableInView.value.some((p) => selectedIds.value.includes(p.page_id)) &&
    selectableInView.value.every((p) => selectedIds.value.includes(p.page_id) || !canTick(p))
)
const limitHit = computed(() => selectedNewCount.value >= slotsLeft.value)

function canTick(p: SyncPreviewPage) {
  if (!isSelectable(p)) return false
  if (selectedIds.value.includes(p.page_id)) return true // luôn cho bỏ chọn
  return p.status !== 'new' || !limitHit.value
}

function togglePick(p: SyncPreviewPage) {
  if (!canTick(p)) return
  const i = selectedIds.value.indexOf(p.page_id)
  if (i >= 0) selectedIds.value.splice(i, 1)
  else selectedIds.value.push(p.page_id)
}

function toggleAllInView() {
  if (allInViewSelected.value) {
    const drop = new Set(selectableInView.value.map((p) => p.page_id))
    selectedIds.value = selectedIds.value.filter((id) => !drop.has(id))
    return
  }
  for (const p of selectableInView.value) {
    if (!selectedIds.value.includes(p.page_id) && canTick(p)) selectedIds.value.push(p.page_id)
  }
}

function resetSyncModal() {
  syncStep.value = 'token'
  syncError.value = ''
  previewPages.value = []
  syncAccounts.value = []
  selectedIds.value = []
  pickQuery.value = ''
  userTokenInput.value = ''
}

function closeSyncModal() {
  showSyncModal.value = false
  resetSyncModal()
}

function backToToken() {
  syncStep.value = 'token'
  syncError.value = ''
  syncAccounts.value = []
  selectedIds.value = []
  pickQuery.value = ''
}

// Bước 1: lấy danh sách Page của User Token (chưa lưu gì)
async function handlePreviewFromFb() {
  if (!userTokens.value.length) return
  previewing.value = true
  syncError.value = ''
  syncAccounts.value = []
  try {
    const { data } = await api.post<{ pages: SyncPreviewPage[]; max_pages: number; current_pages: number; accounts: SyncAccount[] }>(
      '/pages/sync/preview',
      { user_access_tokens: userTokens.value }
    )
    previewPages.value = data.pages || []
    maxPages.value = data.max_pages || 0
    currentPages.value = data.current_pages || 0
    syncAccounts.value = data.accounts || []
    selectedIds.value = []
    pickQuery.value = ''
    syncStep.value = 'pick'
  } catch (err: any) {
    syncAccounts.value = userTokens.value.length > 1 ? err.response?.data?.accounts || [] : []
    if (!syncAccounts.value.length) syncError.value = err.response?.data?.error || 'Không tải được danh sách Fanpage từ Facebook.'
  } finally {
    previewing.value = false
  }
}

// Bước 2: chỉ gộp những Page khách đã tick
async function handleSyncFromFb() {
  if (!userTokens.value.length || selectedIds.value.length === 0) return
  syncing.value = true
  message.value = ''
  errorMsg.value = ''
  syncError.value = ''
  try {
    const { data } = await api.post<{ message: string }>('/pages/sync', {
      user_access_tokens: userTokens.value,
      page_ids: selectedIds.value
    })
    message.value = data.message
    closeSyncModal()
    await fetchPages()
  } catch (err: any) {
    syncError.value = err.response?.data?.error || 'Đồng bộ Fanpage thất bại.'
  } finally {
    syncing.value = false
  }
}

async function handleToggle(page: FacebookPageItem) {
  message.value = ''
  errorMsg.value = ''
  try {
    const { data } = await api.patch<{ message: string; page: FacebookPageItem }>(`/pages/${page.id}/toggle`)
    const idx = pages.value.findIndex((p) => p.id === page.id)
    if (idx !== -1) pages.value[idx] = data.page
    message.value = data.message
  } catch (err: any) {
    errorMsg.value = err.response?.data?.error || 'Không thể đổi trạng thái.'
  }
}

async function handleDelete(page: FacebookPageItem) {
  message.value = ''
  errorMsg.value = ''
  try {
    const { data } = await api.delete<{ message: string }>(`/pages/${page.id}`)
    pages.value = pages.value.filter((p) => p.id !== page.id)
    message.value = data.message
  } catch (err: any) {
    errorMsg.value = err.response?.data?.error || 'Không thể gỡ Fanpage.'
  }
}

onMounted(fetchPages)
</script>

<template>
  <div translate="no" class="notranslate min-h-screen bg-slate-50 text-slate-900">
    <!-- Top Header -->
    <header class="sticky top-0 z-20 border-b border-slate-200 bg-white">
      <div class="mx-auto flex max-w-7xl flex-wrap items-center justify-between gap-3 px-4 py-3 sm:px-6 lg:px-8">
        <div class="flex min-w-0 items-center gap-3">
          <button
            type="button"
            @click="router.push('/')"
            class="lg:hidden inline-flex shrink-0 items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-semibold text-slate-700 transition hover:border-emerald-300 hover:bg-emerald-50 hover:text-emerald-800 cursor-pointer"
          >
            <ArrowLeft class="h-3.5 w-3.5" />
            <span>Trang chủ</span>
          </button>

          <div class="flex min-w-0 items-center gap-2.5 border-l border-slate-200 pl-3 lg:border-l-0 lg:pl-0">
            <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-emerald-600 text-white">
              <Layers class="h-4 w-4" />
            </div>
            <div class="min-w-0 text-left">
              <h1 class="truncate text-sm sm:text-base font-extrabold tracking-tight !text-slate-900">
                Gộp Fanpage Facebook
              </h1>
              <p class="hidden sm:block truncate text-xs text-slate-500">
                Quản lý tập trung toàn bộ Fanpage kết nối trên một nơi
              </p>
            </div>
          </div>
        </div>

        <div class="flex shrink-0 items-center gap-2">
          <button
            type="button"
            @click="showSyncModal = true"
            class="inline-flex items-center gap-1.5 whitespace-nowrap rounded-xl border border-emerald-200 bg-emerald-50 px-3.5 py-2 text-xs font-bold text-emerald-800 transition hover:bg-emerald-100 cursor-pointer"
          >
            <RefreshCw class="h-3.5 w-3.5" />
            <span>Đồng bộ từ FB</span>
          </button>

          <button
            type="button"
            @click="showAddModal = true"
            class="inline-flex items-center gap-1.5 whitespace-nowrap rounded-xl bg-emerald-600 px-4 py-2 text-xs font-bold text-white transition hover:bg-emerald-700 cursor-pointer"
          >
            <Plus class="h-3.5 w-3.5" />
            <span>Gộp Page mới</span>
          </button>
        </div>
      </div>
    </header>

    <!-- Main Content -->
    <main class="mx-auto max-w-7xl space-y-5 px-4 py-6 sm:px-6 lg:px-8">
      <!-- 3 Thẻ thống kê -->
      <div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
        <div class="rounded-2xl border border-slate-200 bg-white p-5 text-left shadow-sm">
          <div class="flex items-center justify-between">
            <span class="text-xs font-semibold text-slate-500">Tổng Page đã gộp</span>
            <div class="flex h-8 w-8 items-center justify-center rounded-lg bg-emerald-50 text-emerald-600">
              <Layers class="h-4 w-4" />
            </div>
          </div>
          <p class="mt-2.5 text-2xl font-extrabold !text-slate-900">{{ pages.length }}</p>
          <p class="mt-1 text-xs text-slate-400">Tất cả Fanpage trong hệ thống</p>
        </div>

        <div class="rounded-2xl border border-slate-200 bg-white p-5 text-left shadow-sm">
          <div class="flex items-center justify-between">
            <span class="text-xs font-semibold text-slate-500">Đang hoạt động</span>
            <div class="flex h-8 w-8 items-center justify-center rounded-lg bg-teal-50 text-teal-600">
              <CheckCircle2 class="h-4 w-4" />
            </div>
          </div>
          <p class="mt-2.5 text-2xl font-extrabold !text-emerald-700">{{ activeCount }}</p>
          <p class="mt-1 text-xs text-slate-400">Đang đồng bộ tin nhắn & tự động CSKH</p>
        </div>

        <div class="rounded-2xl border border-slate-200 bg-white p-5 text-left shadow-sm">
          <div class="flex items-center justify-between">
            <span class="text-xs font-semibold text-slate-500">Đang tạm ngưng</span>
            <div class="flex h-8 w-8 items-center justify-center rounded-lg bg-slate-100 text-slate-500">
              <PauseCircle class="h-4 w-4" />
            </div>
          </div>
          <p class="mt-2.5 text-2xl font-extrabold !text-slate-700">{{ pausedCount }}</p>
          <p class="mt-1 text-xs text-slate-400">Tạm tắt nhận tin nhắn mới</p>
        </div>
      </div>

      <!-- Thông báo -->
      <div
        v-if="message"
        class="flex items-center gap-2 rounded-xl border border-emerald-200 bg-emerald-50 px-4 py-3 text-left text-xs font-semibold text-emerald-800"
      >
        <CheckCircle2 class="h-4 w-4 shrink-0 text-emerald-600" />
        <span>{{ message }}</span>
      </div>
      <div
        v-if="errorMsg"
        class="rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-left text-xs font-medium text-rose-700"
      >
        {{ errorMsg }}
      </div>

      <div
        v-if="expiredIds.length"
        class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-amber-200 bg-amber-50 px-4 py-3 text-left text-xs font-medium text-amber-800"
      >
        <span>{{ expiredIds.length }} Fanpage có token hết hạn nên không nhận và gửi tin được. Hãy đồng bộ lại từ Facebook.</span>
        <button type="button" class="rounded-lg bg-amber-600 px-3 py-1.5 font-bold text-white hover:bg-amber-700 cursor-pointer" @click="showSyncModal = true">
          Đồng bộ lại
        </button>
      </div>

      <!-- Tìm kiếm & Bộ lọc -->
      <div class="flex flex-col justify-between gap-3 sm:flex-row sm:items-center">
        <div class="relative w-full sm:max-w-md">
          <Search class="pointer-events-none absolute left-3.5 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400" />
          <input
            v-model="searchQuery"
            type="text"
            placeholder="Tìm theo tên Page, Page ID hoặc danh mục..."
            class="w-full rounded-xl border border-slate-200 bg-white py-2.5 pl-10 pr-4 text-sm !text-slate-900 placeholder:text-slate-400 shadow-sm outline-none focus:border-emerald-500 focus:ring-2 focus:ring-emerald-100"
          />
        </div>

        <div class="inline-flex max-w-full shrink-0 items-center overflow-x-auto rounded-xl border border-slate-200 bg-white p-1 shadow-sm self-start">
          <button
            type="button"
            @click="statusFilter = 'all'"
            class="whitespace-nowrap rounded-lg px-3 py-1.5 text-xs font-semibold transition cursor-pointer"
            :class="statusFilter === 'all' ? 'bg-emerald-600 text-white' : 'text-slate-600 hover:text-slate-900'"
          >
            Tất cả ({{ pages.length }})
          </button>
          <button
            type="button"
            @click="statusFilter = 'active'"
            class="whitespace-nowrap rounded-lg px-3 py-1.5 text-xs font-semibold transition cursor-pointer"
            :class="statusFilter === 'active' ? 'bg-emerald-600 text-white' : 'text-slate-600 hover:text-slate-900'"
          >
            Hoạt động ({{ activeCount }})
          </button>
          <button
            type="button"
            @click="statusFilter = 'paused'"
            class="whitespace-nowrap rounded-lg px-3 py-1.5 text-xs font-semibold transition cursor-pointer"
            :class="statusFilter === 'paused' ? 'bg-emerald-600 text-white' : 'text-slate-600 hover:text-slate-900'"
          >
            Tạm ngưng ({{ pausedCount }})
          </button>
        </div>
      </div>

      <!-- Danh sách Fanpage -->
      <div v-if="loading" class="rounded-2xl border border-slate-200 bg-white p-12 text-center text-xs font-medium text-slate-500">
        Đang tải danh sách Fanpage...
      </div>

      <div
        v-else-if="filteredPages.length === 0"
        class="rounded-2xl border border-dashed border-emerald-200 bg-white p-12 text-center"
      >
        <div class="mx-auto flex h-12 w-12 items-center justify-center rounded-2xl bg-emerald-50 text-emerald-600">
          <Facebook class="h-6 w-6" />
        </div>
        <h2 class="mt-3 text-sm font-bold !text-slate-900">Không tìm thấy Fanpage phù hợp</h2>
        <p class="mt-1 text-xs text-slate-500">
          Thử đổi từ khóa tìm kiếm hoặc bấm <strong>Gộp Page mới</strong> / <strong>Đồng bộ từ FB</strong>.
        </p>
      </div>

      <div v-else class="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
        <div
          v-for="page in filteredPages"
          :key="page.id"
          class="flex flex-col justify-between rounded-2xl border border-slate-200 bg-white p-5 text-left shadow-sm transition hover:border-emerald-300"
        >
          <div class="flex items-start gap-3.5">
            <div class="flex h-12 w-12 shrink-0 items-center justify-center overflow-hidden rounded-xl border border-slate-100 bg-emerald-50 text-emerald-600">
              <img
                v-if="page.avatar_url && !brokenAvatars[page.page_id]"
                :src="page.avatar_url"
                :alt="page.name"
                class="h-full w-full object-cover"
                @error="brokenAvatars[page.page_id] = true"
              />
              <Facebook v-else class="h-5 w-5" />
            </div>

            <div class="min-w-0 flex-1">
              <div class="flex items-start justify-between gap-2">
                <h3 class="line-clamp-2 min-w-0 break-words text-sm font-bold !text-slate-900" :title="page.name">
                  {{ page.name }}
                </h3>
                <span
                  class="shrink-0 rounded-full px-2.5 py-0.5 text-[11px] font-bold"
                  :class="
                    expiredIds.includes(page.id)
                      ? 'bg-amber-50 text-amber-700 ring-1 ring-amber-200'
                      : page.is_connected
                      ? 'bg-emerald-50 text-emerald-700 ring-1 ring-emerald-200'
                      : 'bg-slate-100 text-slate-500'
                  "
                >
                  {{ expiredIds.includes(page.id) ? 'Token hết hạn' : page.is_connected ? 'Hoạt động' : 'Tạm ngưng' }}
                </span>
              </div>

              <button
                type="button"
                @click="copyPageId(page.page_id)"
                title="Sao chép Page ID"
                class="mt-1 inline-flex items-center gap-1 text-xs text-slate-400 hover:text-emerald-700 cursor-pointer"
              >
                <span>ID: {{ page.page_id }}</span>
                <Check v-if="copiedId === page.page_id" class="h-3 w-3 text-emerald-600" />
                <Copy v-else class="h-3 w-3" />
              </button>

              <div class="mt-2">
                <span class="inline-block rounded-md bg-emerald-50 px-2 py-0.5 text-[11px] font-semibold text-emerald-700">
                  {{ page.category || 'Fanpage' }}
                </span>
              </div>
            </div>
          </div>

          <div class="mt-4 flex items-center justify-between border-t border-slate-100 pt-3.5">
            <button
              type="button"
              @click="handleToggle(page)"
              class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-semibold text-slate-700 transition hover:border-emerald-300 hover:bg-emerald-50 hover:text-emerald-800 cursor-pointer"
            >
              <Power class="h-3.5 w-3.5" />
              <span>{{ page.is_connected ? 'Tạm ngưng' : 'Bật lại' }}</span>
            </button>

            <button
              type="button"
              @click="handleDelete(page)"
              class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-semibold text-slate-500 transition hover:border-rose-200 hover:bg-rose-50 hover:text-rose-600 cursor-pointer"
            >
              <Trash2 class="h-3.5 w-3.5" />
              <span>Gỡ Page</span>
            </button>
          </div>
        </div>
      </div>
    </main>

    <!-- Modal Gộp Fanpage mới -->
    <div v-if="showAddModal" class="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/40 p-4">
      <div class="w-full max-w-md rounded-2xl border border-slate-200 bg-white p-6 text-left shadow-xl">
        <div class="flex items-center justify-between border-b border-slate-100 pb-3">
          <h2 class="text-base font-extrabold !text-slate-900">Gộp Fanpage mới</h2>
          <button @click="showAddModal = false" class="rounded-lg p-1 text-slate-400 hover:bg-slate-100 hover:text-slate-600 cursor-pointer">
            <X class="h-5 w-5" />
          </button>
        </div>

        <form @submit.prevent="handleConnectPage" class="mt-4 space-y-3.5">
          <div>
            <label class="block text-xs font-bold !text-slate-700">Page ID Facebook *</label>
            <input
              v-model="form.page_id"
              type="text"
              required
              placeholder="VD: 1453898437804281"
              class="mt-1 w-full rounded-xl border border-slate-200 bg-slate-50 px-3.5 py-2 text-sm !text-slate-900 outline-none focus:border-emerald-600 focus:bg-white"
            />
          </div>
          <div>
            <label class="block text-xs font-bold !text-slate-700">Tên Fanpage *</label>
            <input
              v-model="form.name"
              type="text"
              required
              placeholder="Nhập tên hiển thị của Page"
              class="mt-1 w-full rounded-xl border border-slate-200 bg-slate-50 px-3.5 py-2 text-sm !text-slate-900 outline-none focus:border-emerald-600 focus:bg-white"
            />
          </div>
          <div>
            <label class="block text-xs font-bold !text-slate-700">Danh mục</label>
            <input
              v-model="form.category"
              type="text"
              class="mt-1 w-full rounded-xl border border-slate-200 bg-slate-50 px-3.5 py-2 text-sm !text-slate-900 outline-none focus:border-emerald-600 focus:bg-white"
            />
          </div>
          <div>
            <label class="block text-xs font-bold !text-slate-700">Page Access Token *</label>
            <input
              v-model="form.access_token"
              type="password"
              required
              placeholder="EAA..."
              class="mt-1 w-full rounded-xl border border-slate-200 bg-slate-50 px-3.5 py-2 text-sm !text-slate-900 outline-none focus:border-emerald-600 focus:bg-white"
            />
          </div>
          <div class="flex justify-end gap-2 pt-2">
            <button
              type="button"
              @click="showAddModal = false"
              class="rounded-xl border border-slate-200 px-4 py-2 text-xs font-semibold text-slate-600 hover:bg-slate-50 cursor-pointer"
            >
              Hủy
            </button>
            <button
              type="submit"
              :disabled="submitting"
              class="inline-flex items-center gap-1.5 rounded-xl bg-emerald-600 px-4 py-2 text-xs font-bold text-white hover:bg-emerald-700 cursor-pointer"
            >
              <Loader2 v-if="submitting" class="h-4 w-4 animate-spin" />
              <span>{{ submitting ? 'Đang lưu...' : 'Xác nhận gộp Page' }}</span>
            </button>
          </div>
        </form>
      </div>
    </div>

    <!-- Modal Đồng bộ từ Facebook -->
    <div v-if="showSyncModal" class="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/40 p-4">
      <div class="flex max-h-[90vh] w-full max-w-lg flex-col rounded-2xl border border-slate-200 bg-white p-6 text-left shadow-xl">
        <div class="flex shrink-0 items-center justify-between border-b border-slate-100 pb-3">
          <div class="flex items-center gap-2">
            <KeyRound class="h-4 w-4 text-emerald-600" />
            <h2 class="text-base font-extrabold !text-slate-900">Đồng bộ từ Facebook</h2>
          </div>
          <button @click="closeSyncModal" class="rounded-lg p-1 text-slate-400 hover:bg-slate-100 hover:text-slate-600 cursor-pointer">
            <X class="h-5 w-5" />
          </button>
        </div>

        <div
          v-if="syncError"
          class="mt-3 shrink-0 rounded-xl border border-rose-200 bg-rose-50 px-3.5 py-2.5 text-xs font-medium text-rose-700"
        >
          {{ syncError }}
        </div>

        <!-- Kết quả từng token (chỉ cần khi dán nhiều token) -->
        <ul v-if="syncAccounts.length > 1 || syncAccounts.some((a) => a.error)" class="mt-3 max-h-40 shrink-0 space-y-1 overflow-y-auto rounded-xl border border-slate-200 bg-slate-50 px-3.5 py-2.5 text-xs" data-testid="sync-accounts">
          <li v-for="a in syncAccounts" :key="a.index" class="flex items-start justify-between gap-3">
            <span class="min-w-0 truncate font-bold text-slate-700" data-i18n="skip">{{ a.index }}. {{ a.name }}</span>
            <span v-if="a.error" class="text-right font-medium text-rose-700">{{ a.error }}</span>
            <span v-else class="flex shrink-0 gap-2 font-medium text-slate-500">
              <span v-if="a.short_lived && a.pages" class="text-amber-700">Sắp hết hạn</span>
              <span>{{ a.pages }} Page</span>
            </span>
          </li>
        </ul>

        <!-- Bước 1: dán User Access Token, mỗi tài khoản một dòng -->
        <form v-if="syncStep === 'token'" @submit.prevent="handlePreviewFromFb" class="mt-4 min-h-0 space-y-4 overflow-y-auto">
          <div class="space-y-1.5 text-xs leading-relaxed text-slate-600">
            <p class="font-bold !text-slate-700">Dùng tài khoản Facebook cá nhân, không cần tài khoản doanh nghiệp</p>
            <ol class="list-decimal space-y-1 pl-5">
              <li>Trong app Facebook của hệ thống, mở mục Vai trò trong ứng dụng, thêm từng tài khoản rồi dùng tài khoản đó chấp nhận lời mời.</li>
              <li>Đăng nhập từng tài khoản, mở Graph API Explorer, chọn đúng app đó, tick các quyền dưới đây rồi bấm tạo token.</li>
              <li>Dán token của tất cả tài khoản vào ô dưới, mỗi dòng một token.</li>
            </ol>
            <p class="break-words font-mono text-[11px] text-slate-500" data-i18n="skip">pages_show_list, pages_messaging, pages_read_engagement, pages_manage_metadata, pages_manage_posts, pages_manage_engagement</p>
            <a href="https://developers.facebook.com/tools/explorer/" target="_blank" rel="noopener noreferrer" class="inline-flex items-center gap-1 font-bold text-emerald-700 hover:underline"><ExternalLink class="h-3 w-3" /> <span>Mở Graph API Explorer</span></a>
          </div>
          <div>
            <label for="user-tokens" class="block text-xs font-bold !text-slate-700">User Access Token, mỗi dòng một token</label>
            <textarea
              id="user-tokens"
              v-model="userTokenInput"
              rows="4"
              required
              autocomplete="off"
              spellcheck="false"
              placeholder="EAA..."
              data-testid="user-tokens"
              class="font-mono mt-1 w-full rounded-xl border border-slate-200 bg-slate-50 px-3.5 py-2 text-sm !text-slate-900 outline-none focus:border-emerald-600 focus:bg-white"
            />
            <p class="mt-1.5 text-[11px] text-slate-500">
              Tối đa 20 token mỗi lần. Bước sau bạn chọn Fanpage nào cần gộp; Page đã gộp trước đó vẫn giữ nguyên.
            </p>
          </div>
          <div class="flex justify-end gap-2">
            <button
              type="button"
              @click="closeSyncModal"
              class="rounded-xl border border-slate-200 px-4 py-2 text-xs font-semibold text-slate-600 hover:bg-slate-50 cursor-pointer"
            >
              Hủy
            </button>
            <button
              type="submit"
              :disabled="previewing || !userTokens.length"
              class="inline-flex items-center gap-1.5 rounded-xl bg-emerald-600 px-4 py-2 text-xs font-bold text-white hover:bg-emerald-700 disabled:opacity-60 cursor-pointer"
            >
              <Loader2 v-if="previewing" class="h-4 w-4 animate-spin" />
              <span>{{ previewing ? 'Đang tải danh sách...' : 'Tải danh sách Page' }}</span>
            </button>
          </div>
        </form>

        <!-- Bước 2: tick chọn Fanpage cần gộp -->
        <div v-else class="mt-4 flex min-h-0 flex-1 flex-col gap-3">
          <p v-if="previewPages.length === 0" class="rounded-xl border border-dashed border-slate-200 p-6 text-center text-xs text-slate-500">
            Không có Fanpage nào trong các token này.
          </p>

          <template v-else>
            <p v-if="shortLived" class="shrink-0 rounded-xl border border-amber-200 bg-amber-50 px-3.5 py-2.5 text-xs font-medium text-amber-800">
              Có token có thể hết hạn sau vài giờ, vì không đổi được sang loại dùng lâu dài. Để Page không mất kết nối, hãy lấy token từ đúng app Facebook của hệ thống trong Graph API Explorer.
            </p>
            <div class="relative shrink-0">
              <Search class="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400" />
              <input
                v-model="pickQuery"
                type="text"
                placeholder="Tìm theo tên Page hoặc Page ID..."
                class="w-full rounded-xl border border-slate-200 bg-slate-50 py-2 pl-9 pr-3 text-sm !text-slate-900 outline-none focus:border-emerald-600 focus:bg-white"
              />
            </div>

            <div class="flex shrink-0 items-center justify-between gap-3 text-xs">
              <label class="inline-flex cursor-pointer items-center gap-2 font-semibold text-slate-700">
                <input
                  type="checkbox"
                  :checked="allInViewSelected"
                  :disabled="selectableInView.length === 0"
                  @change="toggleAllInView"
                  class="h-4 w-4 accent-emerald-600"
                />
                <span>Chọn tất cả</span>
              </label>
              <span class="font-semibold text-emerald-700">Đã chọn {{ selectedIds.length }}/{{ previewPages.length }} Page</span>
            </div>

            <p v-if="maxPages > 0" class="shrink-0 text-[11px] text-slate-500">
              Tài khoản được kết nối tối đa {{ maxPages }} Fanpage — còn trống {{ slotsLeft }} chỗ.
              <span v-if="limitHit" class="font-semibold text-amber-700">Đã chọn đủ số Page mới được phép.</span>
            </p>

            <div class="min-h-0 flex-1 space-y-2 overflow-y-auto pr-1" data-i18n="skip">
              <label
                v-for="p in filteredPreview"
                :key="p.page_id"
                class="flex items-center gap-3 rounded-xl border px-3 py-2.5 transition"
                :class="[
                  selectedIds.includes(p.page_id) ? 'border-emerald-400 bg-emerald-50' : 'border-slate-200 bg-white',
                  canTick(p) ? 'cursor-pointer hover:border-emerald-300' : 'cursor-not-allowed opacity-60'
                ]"
              >
                <input
                  type="checkbox"
                  :checked="selectedIds.includes(p.page_id)"
                  :disabled="!canTick(p)"
                  @change="togglePick(p)"
                  class="h-4 w-4 shrink-0 accent-emerald-600"
                />
                <div class="flex h-9 w-9 shrink-0 items-center justify-center overflow-hidden rounded-lg border border-slate-100 bg-emerald-50 text-emerald-600">
                  <img
                    v-if="p.avatar_url && !brokenAvatars[p.page_id]"
                    :src="p.avatar_url"
                    :alt="p.name"
                    class="h-full w-full object-cover"
                    @error="brokenAvatars[p.page_id] = true"
                  />
                  <Facebook v-else class="h-4 w-4" />
                </div>
                <div class="min-w-0 flex-1">
                  <p class="truncate text-sm font-bold !text-slate-900" :title="p.name">{{ p.name }}</p>
                  <p class="truncate text-[11px] text-slate-400">ID: {{ p.page_id }}<template v-if="syncAccounts.length > 1"> · {{ accountName(p.account) }}</template></p>
                </div>
                <span
                  v-if="p.status === 'connected'"
                  data-i18n="on"
                  class="shrink-0 rounded-full bg-emerald-100 px-2 py-0.5 text-[10px] font-bold text-emerald-700"
                  >Đã gộp</span
                >
                <span
                  v-else-if="p.status === 'taken'"
                  data-i18n="on"
                  class="shrink-0 rounded-full bg-slate-100 px-2 py-0.5 text-[10px] font-bold text-slate-500"
                  >Tài khoản khác đã gộp</span
                >
                <span
                  v-else-if="p.status === 'no_token'"
                  data-i18n="on"
                  class="shrink-0 rounded-full bg-amber-100 px-2 py-0.5 text-[10px] font-bold text-amber-700"
                  >Không có quyền</span
                >
              </label>
              <p v-if="filteredPreview.length === 0" class="py-4 text-center text-xs text-slate-400">
                Không có Page nào khớp từ khóa.
              </p>
            </div>
          </template>

          <div class="flex shrink-0 justify-between gap-2 border-t border-slate-100 pt-3">
            <button
              type="button"
              @click="backToToken"
              class="rounded-xl border border-slate-200 px-4 py-2 text-xs font-semibold text-slate-600 hover:bg-slate-50 cursor-pointer"
            >
              Quay lại
            </button>
            <button
              type="button"
              :disabled="syncing || selectedIds.length === 0"
              @click="handleSyncFromFb"
              class="inline-flex items-center gap-1.5 rounded-xl bg-emerald-600 px-4 py-2 text-xs font-bold text-white hover:bg-emerald-700 disabled:cursor-not-allowed disabled:opacity-50 cursor-pointer"
            >
              <Loader2 v-if="syncing" class="h-4 w-4 animate-spin" />
              <span>{{ syncing ? 'Đang đồng bộ...' : `Gộp ${selectedIds.length} Page đã chọn` }}</span>
            </button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>