<script setup lang="ts">
// Thanh menu dưới đáy màn hình trên điện thoại / máy tính bảng, bảng "Thêm" và phần cài app lên màn hình chính.
// Danh sách trang do AppShell truyền xuống (đã lọc theo quyền của tài khoản).
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { Download, LogOut, Menu, MessageSquare, RefreshCw, X } from 'lucide-vue-next'
import { chatOpen, installState, promptInstall } from '../lib/pwa'
import UiLangSwitcher from './UiLangSwitcher.vue'

interface NavItem {
  label: string
  path: string
  icon: any
}

const props = defineProps<{ items: NavItem[]; isActive: (path: string) => boolean; userName: string; role: string }>()
const emit = defineEmits<{ logout: [] }>()

const route = useRoute()
const sheetOpen = ref(false)
const showSteps = ref(false)

// Tối đa 4 trang hay dùng trên thanh dưới, theo thứ tự ưu tiên; còn lại nằm trong "Thêm"
const SHORT: Record<string, string> = {
  '/': 'Tổng quan',
  '/inbox': 'Hộp thư',
  '/posts': 'Đăng bài',
  '/ads': 'Quảng cáo',
  '/sites': 'Website',
  '/broadcasts': 'CSKH',
  '/pages': 'Fanpage'
}
const tabs = computed(() =>
  Object.keys(SHORT)
    .map((p) => props.items.find((i) => i.path === p))
    .filter((i): i is NavItem => Boolean(i))
    .slice(0, 4)
)
const moreActive = computed(() => !tabs.value.some((t) => props.isActive(t.path)))

watch(
  () => route.fullPath,
  () => (sheetOpen.value = false)
)
watch(sheetOpen, (open) => {
  if (!open) showSteps.value = false
})

const HINT_KEY = 'pp_install_hint_off'
const hintOff = ref(localStorage.getItem(HINT_KEY) === '1')
const showHint = computed(() => route.path === '/' && !installState.installed && !hintOff.value)

function closeHint() {
  hintOff.value = true
  localStorage.setItem(HINT_KEY, '1')
}

function install() {
  if (installState.canPrompt) {
    void promptInstall()
    return
  }
  sheetOpen.value = true
  showSteps.value = true
}

function reload() {
  window.location.reload()
}
</script>

<template>
  <div class="lg:hidden" @keydown.esc="sheetOpen = false">
    <!-- Mời cài app: chỉ ở Tổng quan, tắt một lần là thôi -->
    <div
      v-if="showHint"
      data-testid="install-hint"
      class="fixed inset-x-3 bottom-[calc(var(--pp-tabbar)+0.5rem)] z-30 mx-auto flex max-w-md items-center gap-3 rounded-2xl border border-emerald-200 bg-white p-3 shadow-lg"
    >
      <span class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-emerald-600 text-white"><MessageSquare class="h-5 w-5" /></span>
      <span class="min-w-0 flex-1">
        <span class="block text-[13px] font-bold text-slate-900">Cài app PagePilot</span>
        <span class="block text-xs text-slate-500">Mở nhanh từ màn hình chính</span>
      </span>
      <button type="button" data-testid="install-hint-btn" class="shrink-0 rounded-xl bg-emerald-600 px-4 py-2.5 text-xs font-bold text-white" @click="install">Cài đặt</button>
      <button type="button" class="-mr-1 shrink-0 p-2 text-slate-400" title="Đóng" @click="closeHint"><X class="h-4 w-4" /></button>
    </div>

    <nav
      data-testid="mobile-tabbar"
      class="fixed inset-x-0 bottom-0 z-30 flex border-t border-slate-200 bg-white pb-[env(safe-area-inset-bottom,0px)]"
      :class="chatOpen ? 'max-md:hidden' : ''"
    >
      <router-link
        v-for="t in tabs"
        :key="t.path"
        :to="t.path"
        class="flex h-14 min-w-0 flex-1 flex-col items-center justify-center gap-1 text-[11px] font-semibold"
        :class="isActive(t.path) ? 'text-emerald-700' : 'text-slate-500'"
        :aria-current="isActive(t.path) ? 'page' : undefined"
      >
        <component :is="t.icon" class="h-[22px] w-[22px]" />
        <span class="max-w-full truncate px-1">{{ SHORT[t.path] }}</span>
      </router-link>
      <button
        type="button"
        data-testid="mobile-more"
        class="flex h-14 min-w-0 flex-1 flex-col items-center justify-center gap-1 text-[11px] font-semibold"
        :class="moreActive ? 'text-emerald-700' : 'text-slate-500'"
        :aria-expanded="sheetOpen"
        @click="sheetOpen = true"
      >
        <Menu class="h-[22px] w-[22px]" />
        <span>Thêm</span>
      </button>
    </nav>

    <div v-if="sheetOpen" class="fixed inset-0 z-[60] flex items-end justify-center bg-slate-900/40" @click.self="sheetOpen = false">
      <div role="dialog" aria-modal="true" data-testid="mobile-sheet" class="max-h-[88dvh] w-full max-w-lg overflow-y-auto rounded-t-3xl bg-white px-4 pb-[calc(env(safe-area-inset-bottom,0px)+1rem)] pt-4">
        <div class="flex items-center gap-3">
          <span class="min-w-0 flex-1">
            <span class="block truncate text-sm font-bold text-slate-900" data-i18n="skip">{{ userName }}</span>
            <span class="block text-xs text-slate-500">{{ role }}</span>
          </span>
          <button type="button" class="p-2.5 text-slate-500" title="Đóng" @click="sheetOpen = false"><X class="h-5 w-5" /></button>
        </div>

        <!-- Các bước cài khi trình duyệt không cho bật hộp thoại cài đặt (iPhone, Samsung, Cốc Cốc...) -->
        <div v-if="showSteps" data-testid="install-steps" class="mt-3 rounded-2xl bg-emerald-50 p-4 text-[13px] leading-relaxed text-emerald-950">
          <p class="font-bold">Cài app lên màn hình chính</p>
          <p v-if="installState.inApp" class="mt-2">Bạn đang mở trong app khác nên chưa cài được. Hãy mở trang này bằng Safari (iPhone) hoặc Chrome (Android) rồi cài.</p>
          <ol v-else-if="installState.isIos" class="mt-2 list-decimal space-y-1 pl-5">
            <li>Bấm nút Chia sẻ (ô vuông có mũi tên lên). Nếu không thấy, bấm nút ba chấm trước.</li>
            <li>Chọn “Thêm vào MH chính”, rồi bấm “Thêm”.</li>
            <li>Mở PagePilot từ màn hình chính và đăng nhập một lần.</li>
          </ol>
          <ol v-else class="mt-2 list-decimal space-y-1 pl-5">
            <li>Mở menu của trình duyệt (nút ba chấm hoặc ba gạch).</li>
            <li>Chọn “Cài đặt ứng dụng” hoặc “Thêm vào màn hình chính”.</li>
          </ol>
        </div>

        <div class="mt-3 grid grid-cols-3 gap-2">
          <router-link
            v-for="i in items"
            :key="i.path"
            :to="i.path"
            class="flex min-h-[84px] flex-col items-center justify-center gap-2 rounded-2xl px-1.5 py-3 text-center text-xs font-semibold leading-tight"
            :class="isActive(i.path) ? 'bg-emerald-50 text-emerald-800' : 'bg-slate-50 text-slate-700'"
            @click="sheetOpen = false"
          >
            <component :is="i.icon" class="h-6 w-6" :class="isActive(i.path) ? 'text-emerald-600' : 'text-slate-500'" />
            <span>{{ i.label }}</span>
          </router-link>
        </div>

        <div class="mt-3 border-t border-slate-100 pt-2">
          <button v-if="!installState.installed && !showSteps" type="button" data-testid="install-btn" class="flex min-h-11 w-full items-center gap-3 rounded-lg px-3 text-[13px] font-semibold text-emerald-700" @click="install">
            <Download class="h-[18px] w-[18px]" /> <span>Cài app lên màn hình chính</span>
          </button>
          <UiLangSwitcher variant="sidebar" />
          <button type="button" class="flex min-h-11 w-full items-center gap-3 rounded-lg px-3 text-[13px] font-semibold text-slate-600" @click="reload">
            <RefreshCw class="h-[18px] w-[18px]" /> <span>Tải lại trang</span>
          </button>
          <button type="button" class="flex min-h-11 w-full items-center gap-3 rounded-lg px-3 text-[13px] font-semibold text-rose-600" @click="emit('logout')">
            <LogOut class="h-[18px] w-[18px]" /> <span>Đăng xuất</span>
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
