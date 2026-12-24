<script setup lang="ts">
// Các loạt video đã tạo: tiến độ, xem / tải từng video, xoá cả loạt.
import { onBeforeUnmount, ref } from 'vue'
import { ChevronDown, Download, Loader2, RefreshCw, Trash2 } from 'lucide-vue-next'
import { uiLocaleTag } from '../../lib/uiI18n'
import { mediaSrc, videoApi, type VideoBatch, type VideoProject } from '../../lib/videoStudio'

defineProps<{ batches: VideoBatch[]; pages: { page_id: string; name: string }[]; busy: boolean }>()
const emit = defineEmits<{ remove: [batch: VideoBatch] }>()

const open = ref(0)
const page = ref(1)
const rows = ref<VideoProject[]>([])
const total = ref(0)
const size = ref(12)
const loading = ref(false)
let alive = true
onBeforeUnmount(() => (alive = false))

async function load(id: number, n: number) {
  loading.value = true
  try {
    const r = await videoApi.batch(id, n)
    if (!alive || open.value !== id) return
    rows.value = r.projects
    total.value = r.total
    size.value = r.page_size
    page.value = n
  } catch {
    // giữ nguyên danh sách đang xem; bấm làm mới để thử lại
  } finally {
    loading.value = false
  }
}
function toggle(id: number) {
  open.value = open.value === id ? 0 : id
  rows.value = []
  if (open.value) void load(id, 1)
}
async function retry(p: VideoProject) {
  try {
    await videoApi.retry(p.id)
  } finally {
    void load(open.value, page.value)
  }
}
const made = (b: VideoBatch) => b.ready + b.failed
const all = (b: VideoBatch) => Math.max(1, made(b) + b.waiting)
const when = (iso: string | null) => (iso ? new Date(iso).toLocaleString(uiLocaleTag(), { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' }) : '')
const btn = 'inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-bold text-slate-700 hover:bg-slate-50 disabled:opacity-50'
</script>

<template>
  <section class="space-y-3">
    <h2 class="text-sm font-extrabold">Loạt video đã tạo</h2>
    <article v-for="b in batches" :key="b.id" class="space-y-3 rounded-2xl border border-slate-200 bg-white p-4" :data-testid="`batch-${b.id}`" :data-ready="b.ready">
      <div class="flex items-center gap-2">
        <p class="min-w-0 flex-1 truncate text-sm font-bold" data-i18n="skip">{{ b.title }}</p>
        <button type="button" :class="btn" data-testid="batch-open" @click="toggle(b.id)"><ChevronDown class="h-3.5 w-3.5 transition" :class="open === b.id ? 'rotate-180' : ''" /> <span>{{ open === b.id ? 'Thu gọn' : 'Xem video' }}</span></button>
        <button type="button" class="rounded-lg p-1.5 text-rose-600 hover:bg-slate-100 disabled:opacity-30" title="Dừng và xoá loạt video" :disabled="busy" data-testid="batch-remove" @click="emit('remove', b)"><Trash2 class="h-4 w-4" /></button>
      </div>
      <div class="h-1.5 overflow-hidden rounded-full bg-slate-100"><div class="h-full bg-emerald-600 transition-all" :style="{ width: (made(b) * 100) / all(b) + '%' }" /></div>
      <div class="flex flex-wrap gap-x-4 gap-y-1 text-xs text-slate-600">
        <span>Đã dựng {{ b.ready }}/{{ all(b) }}</span>
        <span v-if="b.scheduled">Chờ đăng {{ b.scheduled }}</span>
        <span v-if="b.published" class="text-emerald-700">Đã đăng {{ b.published }}</span>
        <span v-if="b.failed" class="text-rose-600">Dựng lỗi {{ b.failed }}</span>
        <span v-if="b.post_failed" class="text-rose-600">Đăng lỗi {{ b.post_failed }}</span>
      </div>
      <template v-if="open === b.id">
        <p v-if="loading && !rows.length" class="flex justify-center py-6"><Loader2 class="h-5 w-5 animate-spin text-emerald-600" /></p>
        <ul class="grid grid-cols-2 gap-3 sm:grid-cols-4 lg:grid-cols-6" data-testid="batch-videos">
          <li v-for="p in rows" :key="p.id" class="min-w-0 space-y-1 text-[11px] text-slate-500" :data-status="p.status">
            <video v-if="p.url" :src="mediaSrc(p.url) + '#t=0.1'" controls playsinline preload="metadata" class="aspect-[9/16] w-full rounded-xl bg-slate-900 object-contain" />
            <div v-else class="flex aspect-[9/16] items-center justify-center rounded-xl bg-slate-100 p-2 text-center font-semibold">
              <span v-if="p.status === 'failed'" class="line-clamp-6 text-rose-600" data-i18n="skip">{{ p.error }}</span>
              <span v-else-if="p.status === 'ready'">Tệp đã được dọn</span>
              <span v-else-if="p.status === 'rendering'">Đang dựng</span>
              <span v-else>Chờ dựng</span>
            </div>
            <p v-if="p.page_ids.length" class="truncate font-bold text-slate-700" data-i18n="skip">{{ pages.find((x) => x.page_id === p.page_ids[0])?.name || p.page_ids[0] }}</p>
            <p v-if="p.scheduled_at" data-i18n="skip">{{ when(p.scheduled_at) }}</p>
            <p v-if="p.post_error" class="line-clamp-3 font-semibold text-rose-600" data-i18n="skip">{{ p.post_error }}</p>
            <div class="flex gap-3 font-bold text-emerald-700">
              <a v-if="p.url" :href="mediaSrc(p.url)" target="_blank" rel="noopener" download class="inline-flex items-center gap-1 hover:underline"><Download class="h-3 w-3" /> <span>Tải về</span></a>
              <button v-if="p.status === 'failed' || (p.status === 'ready' && !p.url)" type="button" class="hover:underline" @click="retry(p)">Dựng lại</button>
            </div>
          </li>
        </ul>
        <div class="flex items-center justify-center gap-2">
          <button type="button" :class="btn" :disabled="page <= 1 || loading" @click="load(b.id, page - 1)">Trang trước</button>
          <span class="text-xs text-slate-500">{{ page }}/{{ Math.max(1, Math.ceil(total / size)) }}</span>
          <button type="button" :class="btn" :disabled="page * size >= total || loading" @click="load(b.id, page + 1)">Trang sau</button>
          <button type="button" :class="btn" title="Làm mới" :disabled="loading" @click="load(b.id, page)"><RefreshCw class="h-3.5 w-3.5" /></button>
        </div>
      </template>
    </article>
  </section>
</template>
