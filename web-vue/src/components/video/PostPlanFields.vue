<script setup lang="ts">
// Chọn Fanpage + cách đăng, dùng khi tạo video mới và khi đăng một video đã dựng.
import type { PostMode } from '../../lib/videoStudio'

const props = defineProps<{ pages: { page_id: string; name: string }[]; allowNone?: boolean }>()
const mode = defineModel<PostMode>('mode', { required: true })
const pageIds = defineModel<string[]>('pageIds', { required: true })
const at = defineModel<string>('at', { required: true })

const choices: { v: PostMode; label: string }[] = [
  { v: 'now', label: 'Đăng ngay khi xong' },
  { v: 'schedule', label: 'Hẹn giờ đăng' },
  { v: 'none', label: 'Chỉ tạo video' }
]
const all = () => (pageIds.value = pageIds.value.length === props.pages.length ? [] : props.pages.map((p) => p.page_id))
</script>

<template>
  <div class="space-y-3">
    <div class="flex flex-wrap gap-2">
      <button
        v-for="c in choices.filter((x) => allowNone || x.v !== 'none')"
        :key="c.v"
        type="button"
        class="rounded-xl border px-3 py-2 text-xs font-bold"
        :class="mode === c.v ? 'border-emerald-600 bg-emerald-50 text-emerald-800' : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-50'"
        :aria-pressed="mode === c.v"
        :data-testid="`mode-${c.v}`"
        @click="mode = c.v"
      >{{ c.label }}</button>
    </div>
    <template v-if="mode !== 'none'">
      <label v-if="mode === 'schedule'" class="block text-xs font-bold text-slate-600">
        <span>Giờ đăng</span>
        <input v-model="at" type="datetime-local" class="mt-1 block w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-sm font-normal text-slate-900" data-testid="post-at" />
      </label>
      <p v-if="!pages.length" class="text-xs text-amber-700">Chưa có Fanpage nào được kết nối. Hãy kết nối ở mục Fanpage trước.</p>
      <div v-else>
        <div class="mb-1 flex items-center justify-between text-xs font-bold text-slate-600">
          <span>Đăng lên Fanpage</span>
          <button type="button" class="text-emerald-700 hover:underline" @click="all">{{ pageIds.length === pages.length ? 'Bỏ chọn tất cả' : 'Chọn tất cả' }}</button>
        </div>
        <div class="max-h-40 space-y-1 overflow-y-auto rounded-xl border border-slate-200 bg-white p-2">
          <label v-for="p in pages" :key="p.page_id" class="flex cursor-pointer items-center gap-2 rounded-lg px-2 py-1 text-sm hover:bg-slate-50">
            <input v-model="pageIds" type="checkbox" :value="p.page_id" class="h-4 w-4 accent-emerald-600" :data-testid="`page-${p.page_id}`" />
            <span class="truncate" data-i18n="skip">{{ p.name }}</span>
          </label>
        </div>
      </div>
    </template>
  </div>
</template>
