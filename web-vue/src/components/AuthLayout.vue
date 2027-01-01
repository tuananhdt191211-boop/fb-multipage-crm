<script setup lang="ts">
// Khung chung của trang đăng nhập và đăng ký: biểu mẫu bên trái, bên phải minh hoạ việc gộp tin nhiều Page (chỉ máy tính).
import { MessageSquare } from 'lucide-vue-next'
import UiLangSwitcher from './UiLangSwitcher.vue'
import LegalLinks from './LegalLinks.vue'
import PageTag from './PageTag.vue'

defineProps<{ title: string; subtitle: string }>()

// Dữ liệu minh hoạ, không phải khách thật
const sample = [
  { id: '5', page: 'Nội Thất Xinh', text: 'Bàn 1m6 còn hàng không shop?', time: '09:41' },
  { id: '1', page: 'Gỗ Sồi Hà Nội', text: 'Ship về Hải Phòng bao nhiêu vậy ạ', time: '09:38' },
  { id: '3', page: 'Sofa Giá Xưởng', text: 'Cho mình xin địa chỉ xưởng', time: '09:32' },
  { id: '5', page: 'Nội Thất Xinh', text: 'Mình chốt bộ 6 ghế nhé', time: '09:20' },
  { id: '2', page: 'Đèn Trang Trí', text: 'Mẫu này có màu đồng không em', time: '09:14' }
]
</script>

<template>
  <div class="grid min-h-dvh bg-white text-slate-900 lg:grid-cols-2">
    <div class="flex min-h-dvh flex-col px-5 py-4 sm:px-8">
      <header class="flex items-center justify-between">
        <span class="flex items-center gap-2.5">
          <span class="flex h-8 w-8 items-center justify-center rounded-lg bg-emerald-600 text-white"><MessageSquare class="h-4 w-4" /></span>
          <span class="text-base font-bold">PagePilot</span>
        </span>
        <UiLangSwitcher variant="compact" />
      </header>

      <main class="mx-auto flex w-full max-w-sm flex-1 flex-col justify-center py-10">
        <h1 class="text-2xl font-semibold">{{ title }}</h1>
        <p class="mt-1.5 text-sm text-slate-500">{{ subtitle }}</p>
        <div class="mt-8 space-y-5"><slot /></div>
      </main>

      <LegalLinks />
    </div>

    <aside class="hidden flex-col justify-center overflow-hidden bg-emerald-900 px-12 xl:px-20 lg:flex" aria-hidden="true">
      <p class="max-w-md text-3xl font-semibold leading-tight text-white">Tin nhắn của mọi Fanpage về một hộp thư</p>
      <p class="mt-3 max-w-md text-sm leading-relaxed text-emerald-100">Mỗi Page một màu, nhìn là biết khách nhắn từ đâu.</p>
      <div class="mt-10 max-w-lg divide-y divide-slate-100 overflow-hidden rounded-2xl bg-white">
        <div v-for="(m, i) in sample" :key="i" class="flex items-center gap-3 px-4 py-3">
          <PageTag :page-id="m.id" :name="m.page" />
          <span class="min-w-0 flex-1">
            <span class="block truncate text-sm font-semibold text-slate-900">{{ m.page }}</span>
            <span class="block truncate text-[13px] text-slate-600">{{ m.text }}</span>
          </span>
          <span class="text-xs tabular-nums text-slate-500">{{ m.time }}</span>
        </div>
      </div>
    </aside>
  </div>
</template>
