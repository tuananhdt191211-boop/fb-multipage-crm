<script setup lang="ts">
// Một bài trong mục duyệt: xem ảnh / video, sửa chú thích, chữ trên ảnh, giờ đăng, rồi duyệt hoặc bỏ.
import { computed, ref, watch } from 'vue'
import { Check, Clapperboard, Image as ImageIcon, Loader2, RefreshCw, Sparkles, Undo2, X } from 'lucide-vue-next'
import type { ContentItem } from '../../lib/autoContent'
import { fmtSeconds, mediaSrc } from '../../lib/videoStudio'
import { uiLocaleTag } from '../../lib/uiI18n'

const props = defineProps<{ item: ContentItem; pages: { page_id: string; name: string }[]; busy: boolean; checked: boolean }>()
const emit = defineEmits<{ approve: []; reject: []; redo: []; undo: []; toggle: []; save: [body: { caption?: string; headline?: string; scheduled_at?: string }] }>()

function localTime(iso: string) {
  const d = new Date(iso)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`
}
const caption = ref('')
const headline = ref('')
const at = ref('')
watch(
  () => [props.item.caption, props.item.headline, props.item.scheduled_at],
  () => {
    caption.value = props.item.caption
    headline.value = props.item.headline
    at.value = localTime(props.item.scheduled_at)
  },
  { immediate: true }
)
const changes = computed(() => {
  const b: { caption?: string; headline?: string; scheduled_at?: string } = {}
  if (caption.value.trim() !== props.item.caption.trim()) b.caption = caption.value
  if (props.item.kind !== 'video' && headline.value.trim() !== props.item.headline) b.headline = headline.value
  if (at.value && at.value !== localTime(props.item.scheduled_at)) b.scheduled_at = new Date(at.value).toISOString()
  return b
})
const dirty = computed(() => Object.keys(changes.value).length > 0)
const late = computed(() => props.item.status === 'review' && new Date(props.item.scheduled_at).getTime() < Date.now())
const pageNames = computed(() => props.item.page_ids.map((id) => props.pages.find((p) => p.page_id === id)?.name || id).join(', '))
const when = computed(() => new Date(props.item.scheduled_at).toLocaleString(uiLocaleTag(), { weekday: 'short', day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' }))
const post = computed(() => {
  switch (props.item.post_status) {
    case 'pending':
      return { label: 'Đã lên lịch', cls: 'bg-indigo-100 text-indigo-700' }
    case 'processing':
      return { label: 'Đang đăng', cls: 'bg-sky-100 text-sky-700' }
    case 'published':
      return { label: 'Đã đăng', cls: 'bg-emerald-100 text-emerald-700' }
    case 'partial':
      return { label: 'Đăng được một phần', cls: 'bg-amber-100 text-amber-800' }
    case 'failed':
      return { label: 'Đăng lỗi', cls: 'bg-rose-100 text-rose-700' }
  }
  return { label: 'Đã gỡ khỏi lịch', cls: 'bg-slate-100 text-slate-600' }
})
const field = 'w-full rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-sm text-slate-900'
const small = 'inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-bold text-slate-700 hover:bg-slate-50 disabled:opacity-50'
</script>

<template>
  <article class="flex min-w-0 flex-col overflow-hidden rounded-2xl border bg-white" :class="checked ? 'border-emerald-500 ring-2 ring-emerald-100' : 'border-slate-200'" :data-testid="`item-${item.id}`" :data-kind="item.kind">
    <div class="relative flex h-72 items-center justify-center bg-slate-100">
      <video v-if="item.kind === 'video' && item.url" :src="mediaSrc(item.url) + '#t=0.1'" controls playsinline preload="metadata" class="h-full w-full bg-slate-900 object-contain" />
      <a v-else-if="item.url" :href="item.url" target="_blank" rel="noopener" class="block h-full w-full" title="Xem ảnh lớn"><img :src="item.url" alt="" loading="lazy" class="h-full w-full object-contain" /></a>
      <p v-else-if="item.status === 'making'" class="flex flex-col items-center gap-2 text-xs font-semibold text-slate-500"><Loader2 class="h-6 w-6 animate-spin text-emerald-600" /><span>{{ item.kind === 'video' ? 'Đang dựng video' : 'Đang làm ảnh' }}</span></p>
      <p v-else-if="item.error" class="px-4 text-center text-xs font-semibold text-rose-600" data-i18n="skip">{{ item.error }}</p>
      <p v-else class="text-xs font-semibold text-slate-500">Tệp đã được dọn</p>
      <span class="pointer-events-none absolute left-2 top-2 inline-flex items-center gap-1 rounded-full bg-white/95 px-2 py-0.5 text-[11px] font-extrabold text-slate-700"><Sparkles v-if="item.kind === 'ai'" class="h-3 w-3 text-emerald-600" /><Clapperboard v-else-if="item.kind === 'video'" class="h-3 w-3 text-emerald-600" /><ImageIcon v-else class="h-3 w-3 text-emerald-600" /> <span>{{ item.kind === 'ai' ? 'Ảnh AI' : item.kind === 'video' ? 'Video' : 'Ảnh thường' }}</span><span v-if="item.seconds">{{ fmtSeconds(item.seconds) }}</span></span>
      <label v-if="item.status === 'review'" class="absolute right-2 top-2 flex cursor-pointer rounded-lg bg-white/95 p-1.5"><input type="checkbox" :checked="checked" class="h-4 w-4 accent-emerald-600" aria-label="Chọn bài này" @change="emit('toggle')" /></label>
      <span v-if="item.status === 'approved'" class="absolute right-2 top-2 rounded-full px-2 py-0.5 text-[11px] font-extrabold" :class="post.cls">{{ post.label }}</span>
    </div>

    <div class="flex flex-1 flex-col gap-2 p-3">
      <p class="truncate text-xs font-bold text-slate-700" data-i18n="skip" :title="pageNames">{{ pageNames }}</p>
      <template v-if="item.status === 'review'">
        <p v-if="item.note" class="text-xs font-semibold text-amber-700">{{ item.note }}</p>
        <input v-if="item.kind !== 'video'" v-model="headline" maxlength="120" :class="field" class="font-bold" placeholder="Chữ trên ảnh" aria-label="Chữ trên ảnh" data-testid="item-headline" />
        <textarea v-model="caption" rows="5" :class="field" placeholder="Chú thích bài đăng" aria-label="Chú thích bài đăng" data-testid="item-caption" />
        <input v-model="at" type="datetime-local" :class="field" aria-label="Giờ đăng" />
        <p v-if="late && !dirty" class="text-xs text-amber-700">Giờ đăng đã qua. Khi duyệt, hệ thống xếp vào giờ trống gần nhất.</p>
        <div class="mt-auto flex items-center gap-2 pt-1">
          <button v-if="dirty" type="button" class="flex-1 rounded-lg bg-slate-900 px-3 py-2 text-sm font-bold text-white hover:bg-slate-700 disabled:opacity-50" :disabled="busy" data-testid="item-save" @click="emit('save', changes)">Lưu sửa đổi</button>
          <button v-else type="button" class="inline-flex flex-1 items-center justify-center gap-1.5 rounded-lg bg-emerald-600 px-3 py-2 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-50" :disabled="busy" data-testid="item-approve" @click="emit('approve')"><Check class="h-4 w-4" /> <span>Duyệt</span></button>
          <button type="button" :class="small" class="!p-2" :disabled="busy" title="Làm lại" data-testid="item-redo" @click="emit('redo')"><RefreshCw class="h-4 w-4" /></button>
          <button type="button" :class="small" class="!p-2 text-rose-600" :disabled="busy" title="Bỏ bài này" data-testid="item-reject" @click="emit('reject')"><X class="h-4 w-4" /></button>
        </div>
      </template>
      <template v-else>
        <p class="line-clamp-4 whitespace-pre-line text-sm text-slate-700" data-i18n="skip">{{ item.caption }}</p>
        <p class="text-xs text-slate-500" data-i18n="skip">{{ when }}</p>
        <p v-if="item.post_error" class="line-clamp-3 text-xs font-semibold text-rose-600" data-i18n="skip">{{ item.post_error }}</p>
        <div class="mt-auto flex gap-2 pt-1">
          <button v-if="item.status === 'approved' && (item.post_status === 'pending' || !item.post_status) && item.url" type="button" :class="small" :disabled="busy" data-testid="item-undo" @click="emit('undo')"><Undo2 class="h-3.5 w-3.5" /> <span>Huỷ duyệt</span></button>
          <template v-if="item.status === 'failed'">
            <button type="button" :class="small" :disabled="busy" @click="emit('redo')"><RefreshCw class="h-3.5 w-3.5" /> <span>Làm lại</span></button>
            <button type="button" :class="small" class="text-rose-600" :disabled="busy" @click="emit('reject')"><X class="h-3.5 w-3.5" /> <span>Bỏ</span></button>
          </template>
        </div>
      </template>
    </div>
  </article>
</template>
