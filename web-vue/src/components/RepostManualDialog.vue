<script setup lang="ts">
// Thêm bài bằng tay: dành cho bài trong nhóm, trang cá nhân hoặc Fanpage mà Facebook không cho app đọc.
import { computed, ref } from 'vue'
import { Loader2, X } from 'lucide-vue-next'
import { apiErr, repostApi, type RepostItem } from '../lib/reposts'

const emit = defineEmits<{ (e: 'close'): void; (e: 'add', item: RepostItem): void }>()

const text = ref('')
const url = ref('')
const author = ref('')
const files = ref<File[]>([])
const busy = ref(false)
const err = ref('')

const isVideo = (f: File) => f.type.startsWith('video/')
const fileText = computed(() => files.value.map((f) => f.name).join(', '))

function pick(e: Event) {
  const list = [...((e.target as HTMLInputElement).files || [])]
  const video = list.find(isVideo)
  err.value = ''
  if (video && list.length > 1) err.value = 'Mỗi bài chỉ có nhiều ảnh hoặc một video.'
  else if (list.length > 10) err.value = 'Mỗi bài tối đa 10 ảnh.'
  files.value = err.value ? [] : list
}

async function add() {
  if (!text.value.trim() && !files.value.length) return void (err.value = 'Hãy dán chữ của bài hoặc chọn ảnh, video.')
  busy.value = true
  err.value = ''
  try {
    const video = files.value.some(isVideo)
    const urls = files.value.length ? await repostApi.upload(video ? 'videos' : 'images', files.value) : []
    if (urls.length < files.value.length) throw new Error('upload')
    emit('add', {
      key: `tay-${Date.now()}`,
      source_id: '',
      page_id: '',
      page_name: author.value.trim(),
      own: false,
      kind: video ? 'video' : urls.length ? 'image' : 'text',
      text: text.value.trim(),
      link: '',
      url: url.value.trim(),
      thumb: video ? '' : urls[0] || '',
      media: urls.map((u) => ({ type: video ? 'video' : 'image', url: u })),
      likes: 0,
      comments: 0,
      shares: 0,
      published_at: Math.floor(Date.now() / 1000),
      used: ''
    })
  } catch (e) {
    err.value = apiErr(e, 'Không tải được tệp lên. Hãy thử lại.')
  } finally {
    busy.value = false
  }
}

const inp = 'w-full rounded-lg border border-slate-200 bg-white px-3 py-2 text-sm focus:border-emerald-500 focus:outline-none'
</script>

<template>
  <div class="fixed inset-0 z-50 flex items-start justify-center overflow-y-auto bg-slate-900/50 p-4 sm:p-8" data-testid="manual-dialog" @click.self="emit('close')">
    <div class="w-full max-w-lg space-y-3 rounded-2xl bg-white p-5 shadow-2xl">
      <div class="flex items-center justify-between">
        <h2 class="text-lg font-extrabold">Thêm bài bằng tay</h2>
        <button class="rounded-lg p-1.5 hover:bg-slate-100" aria-label="Đóng" @click="emit('close')"><X class="h-5 w-5" /></button>
      </div>
      <p class="text-xs leading-relaxed text-slate-500">Dùng cho bài trong nhóm, trang cá nhân hoặc Fanpage mà Facebook không cho app đọc. Mở bài gốc, chép chữ và lưu ảnh hoặc video về máy rồi thêm vào đây.</p>
      <label class="block space-y-1 text-xs font-bold text-slate-600">
        <span>Chữ của bài</span>
        <textarea v-model="text" rows="6" maxlength="5000" :class="inp" class="font-normal" data-testid="manual-text" />
      </label>
      <label class="block space-y-1 text-xs font-bold text-slate-600">
        <span>Ảnh (tối đa 10) hoặc một video</span>
        <input type="file" accept="image/*,video/*" multiple class="block w-full text-sm font-normal" data-testid="manual-files" @change="pick" />
        <span v-if="fileText" class="block truncate font-normal text-slate-500" data-i18n="skip">{{ fileText }}</span>
      </label>
      <div class="grid gap-3 sm:grid-cols-2">
        <label class="block space-y-1 text-xs font-bold text-slate-600"><span>Tên người đăng gốc</span><input v-model="author" maxlength="200" :class="inp" class="font-normal" data-testid="manual-author" /></label>
        <label class="block space-y-1 text-xs font-bold text-slate-600"><span>Link bài gốc (không bắt buộc)</span><input v-model="url" :class="inp" class="font-normal" /></label>
      </div>
      <p v-if="err" class="rounded-lg bg-rose-50 px-3 py-2 text-sm font-semibold text-rose-600">{{ err }}</p>
      <div class="flex justify-end gap-2">
        <button class="rounded-xl border border-slate-200 px-4 py-2 text-sm font-bold hover:bg-slate-50" @click="emit('close')">Huỷ</button>
        <button class="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-5 py-2 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-50" :disabled="busy" data-testid="manual-add" @click="add">
          <Loader2 v-if="busy" class="h-4 w-4 animate-spin" /> Thêm vào danh sách
        </button>
      </div>
    </div>
  </div>
</template>
