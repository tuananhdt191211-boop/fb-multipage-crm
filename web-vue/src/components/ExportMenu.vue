<script setup lang="ts">
// Nút "Xuất file": tải Excel hoặc tạo Google Sheet trong Drive của người dùng. Chưa cấu hình / không cấp quyền Google thì tải Excel + chỉ cách mở bằng Google Sheet.
import { ref } from 'vue'
import { onClickOutside } from '@vueuse/core'
import { Download, ExternalLink, FileSpreadsheet, Loader2, Sheet } from 'lucide-vue-next'
import { createGoogleSheet, downloadExcel, prepareGoogle } from '../lib/sheetIo'

const props = withDefaults(defineProps<{ path: string; name: string; params?: Record<string, string | number | undefined>; configPath?: string; compact?: boolean }>(), {
  configPath: '/storefront/sheet-config'
})

const root = ref<HTMLElement | null>(null)
const open = ref(false)
const alignLeft = ref(false) // mở về phía còn đủ chỗ (menu rộng 288px)
const busy = ref<'' | 'excel' | 'google'>('')
const error = ref('')
const sheetUrl = ref('')
const manual = ref(false)
const clientId = ref('')
onClickOutside(root, () => (open.value = false))

function toggle() {
  open.value = !open.value
  if (!open.value) return
  alignLeft.value = (root.value?.getBoundingClientRect().left || 0) + 304 < window.innerWidth
  error.value = ''
  sheetUrl.value = ''
  manual.value = false
  void prepareGoogle(props.configPath).then((id) => (clientId.value = id))
}

async function excel() {
  busy.value = 'excel'
  error.value = ''
  try {
    await downloadExcel(props.path, props.name, props.params)
    return true
  } catch (e: any) {
    error.value = e.message
    return false
  } finally {
    busy.value = ''
  }
}

async function google() {
  error.value = ''
  sheetUrl.value = ''
  manual.value = false
  if (!clientId.value) {
    manual.value = await excel()
    return
  }
  busy.value = 'google'
  try {
    sheetUrl.value = await createGoogleSheet(clientId.value, props.path, props.name, props.params)
  } catch (e: any) {
    if (['gis', 'denied', 'drive'].includes(e.message)) {
      error.value = 'Chưa tạo được Google Sheet tự động (Google chưa cấp quyền).'
      manual.value = await downloadExcel(props.path, props.name, props.params).then(() => true, () => false)
    } else error.value = e.message
  } finally {
    busy.value = ''
  }
}
</script>

<template>
  <div ref="root" class="relative">
    <button
      type="button"
      class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white font-bold text-slate-700 hover:bg-slate-50"
      :class="compact ? 'px-2.5 py-1.5 text-xs' : 'px-4 py-2 text-sm'"
      title="Xuất ra Excel hoặc Google Sheet"
      data-testid="export-menu"
      @click="toggle"
    >
      <Loader2 v-if="busy" class="animate-spin" :class="compact ? 'h-3.5 w-3.5' : 'h-4 w-4'" />
      <Download v-else :class="compact ? 'h-3.5 w-3.5 text-emerald-600' : 'h-4 w-4'" />
      <span :class="{ 'hidden md:inline': compact }">Xuất file</span>
    </button>
    <div v-if="open" class="absolute z-40 mt-1 w-72 max-w-[calc(100vw-2rem)] rounded-xl border border-slate-200 bg-white p-1.5 text-left shadow-xl" :class="alignLeft ? 'left-0' : 'right-0'">
      <button type="button" class="flex w-full items-center gap-2 rounded-lg px-3 py-2 text-sm font-semibold text-slate-700 hover:bg-slate-50 disabled:opacity-60" :disabled="!!busy" data-testid="export-excel" @click="excel">
        <FileSpreadsheet class="h-4 w-4 text-emerald-600" /> Tải file Excel (.xlsx)
      </button>
      <button type="button" class="flex w-full items-center gap-2 rounded-lg px-3 py-2 text-sm font-semibold text-slate-700 hover:bg-slate-50 disabled:opacity-60" :disabled="!!busy" data-testid="export-google" @click="google">
        <Sheet class="h-4 w-4 text-emerald-600" /> Chuyển thành Google Sheet
      </button>
      <p v-if="error" class="px-3 py-1.5 text-xs font-semibold text-rose-600">{{ error }}</p>
      <a v-if="sheetUrl" :href="sheetUrl" target="_blank" rel="noopener" class="m-1 flex items-center justify-center gap-1.5 rounded-lg bg-emerald-600 px-3 py-2 text-sm font-bold text-white hover:bg-emerald-700">
        <ExternalLink class="h-4 w-4" /> Mở Google Sheet vừa tạo
      </a>
      <div v-if="manual" class="space-y-1 px-3 py-2 text-xs leading-relaxed text-slate-600" data-testid="export-manual">
        <p class="font-bold">File Excel đã tải về. Để mở bằng Google Sheet:</p>
        <ol class="list-decimal space-y-0.5 pl-4">
          <li><a href="https://sheets.new" target="_blank" rel="noopener" class="font-bold text-emerald-700 underline">Tạo Google Sheet mới</a></li>
          <li>Chọn Tệp → Nhập → Tải lên</li>
          <li>Chọn file vừa tải về</li>
        </ol>
      </div>
    </div>
  </div>
</template>
