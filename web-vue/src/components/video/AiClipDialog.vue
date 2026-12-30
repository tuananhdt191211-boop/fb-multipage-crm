<script setup lang="ts">
// Tạo một cảnh quay bằng AI từ mô tả, có thể kèm ảnh sản phẩm để AI làm chuyển động.
import { ref } from 'vue'
import { ImagePlus, Loader2, Sparkles, X } from 'lucide-vue-next'
import { imageToJpegBase64, videoApi } from '../../lib/videoStudio'

const props = defineProps<{ engines: ('gemini' | 'muse')[]; left: number; limit: number }>()
const emit = defineEmits<{ close: []; started: [msg: string] }>()

const engine = ref(props.engines[0])
const prompt = ref('')
const ratio = ref<'9:16' | '16:9'>('9:16')
const seconds = ref(8)
const image = ref('')
const busy = ref(false)
const err = ref('')

async function pick(e: Event) {
  const input = e.target as HTMLInputElement
  const f = input.files?.[0]
  input.value = ''
  if (!f) return
  try {
    image.value = await imageToJpegBase64(f)
    err.value = ''
  } catch {
    err.value = 'Không đọc được ảnh này. Hãy dùng ảnh JPG hoặc PNG.'
  }
}

async function submit() {
  busy.value = true
  err.value = ''
  try {
    const r = await videoApi.aiClip({ engine: engine.value, prompt: prompt.value, ratio: ratio.value, seconds: seconds.value, image: image.value })
    emit('started', r.message)
  } catch (e: any) {
    err.value = e?.response?.data?.error || 'Không tạo được cảnh AI.'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/50 p-4" @click.self="emit('close')">
    <div class="max-h-[90vh] w-full max-w-lg space-y-4 overflow-y-auto rounded-2xl bg-white p-5" role="dialog" aria-modal="true" data-testid="ai-dialog">
      <div class="flex items-center justify-between">
        <h2 class="flex items-center gap-2 text-base font-extrabold text-slate-900"><Sparkles class="h-5 w-5 text-emerald-600" /> Tạo cảnh bằng AI</h2>
        <button type="button" class="rounded-lg p-1.5 hover:bg-slate-100" title="Đóng" @click="emit('close')"><X class="h-4 w-4" /></button>
      </div>
      <label class="block text-xs font-bold text-slate-600">
        <span>Mô tả cảnh muốn tạo</span>
        <textarea v-model="prompt" rows="4" class="mt-1 w-full rounded-xl border border-slate-200 px-3 py-2 text-sm font-normal text-slate-900" placeholder="Ví dụ: Ly cà phê sữa đá trên bàn gỗ, đá tan chậm, ánh nắng buổi sáng, máy quay tiến lại gần" data-testid="ai-prompt" />
      </label>
      <div class="flex items-center gap-3">
        <img v-if="image" :src="`data:image/jpeg;base64,${image}`" alt="" class="h-16 w-16 rounded-xl object-cover" />
        <label class="inline-flex cursor-pointer items-center gap-2 rounded-xl border border-slate-200 px-3 py-2 text-xs font-bold text-slate-700 hover:bg-slate-50">
          <ImagePlus class="h-4 w-4" /> <span>{{ image ? 'Đổi ảnh' : 'Thêm ảnh sản phẩm (không bắt buộc)' }}</span>
          <input type="file" accept="image/jpeg,image/png,image/webp" class="hidden" @change="pick" />
        </label>
        <button v-if="image" type="button" class="text-xs font-bold text-rose-600" @click="image = ''">Bỏ ảnh</button>
      </div>
      <label v-if="engines.length > 1" class="block text-xs font-bold text-slate-600"><span>AI tạo cảnh</span>
        <select v-model="engine" class="mt-1 w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-sm font-normal text-slate-900" data-testid="ai-engine">
          <option value="gemini">Gemini của Google</option>
          <option value="muse">Muse của Meta</option>
        </select>
      </label>
      <div class="grid grid-cols-2 gap-3">
        <label class="text-xs font-bold text-slate-600"><span>Khung hình</span>
          <select v-model="ratio" class="mt-1 w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-sm font-normal text-slate-900">
            <option value="9:16">Dọc 9:16</option>
            <option value="16:9">Ngang 16:9</option>
          </select>
        </label>
        <label class="text-xs font-bold text-slate-600"><span>Độ dài mong muốn</span>
          <select v-model.number="seconds" class="mt-1 w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-sm font-normal text-slate-900">
            <option :value="5">5 giây</option>
            <option :value="8">8 giây</option>
            <option :value="10">10 giây</option>
          </select>
        </label>
      </div>
      <p class="text-xs text-slate-500"><span>{{ engine === 'muse' ? 'Muse tính khoảng 0,08 USD mỗi giây video, trả cho Meta.' : 'Mỗi cảnh AI đều tốn phí của Google.' }}</span> <span>Còn {{ left }}/{{ limit }} lượt trong 24 giờ.</span></p>
      <p v-if="err" class="rounded-xl bg-rose-50 px-3 py-2 text-xs font-semibold text-rose-700" data-testid="ai-error">{{ err }}</p>
      <button type="button" class="flex w-full items-center justify-center gap-2 rounded-xl bg-emerald-600 py-2.5 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-50" :disabled="busy || prompt.trim().length < 5 || left < 1" data-testid="ai-submit" @click="submit">
        <Loader2 v-if="busy" class="h-4 w-4 animate-spin" /><span>Tạo cảnh</span>
      </button>
    </div>
  </div>
</template>
