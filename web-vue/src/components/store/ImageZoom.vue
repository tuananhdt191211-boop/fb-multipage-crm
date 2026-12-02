<script setup lang="ts">
// Xem ảnh phóng to toàn màn hình (ảnh QR, ảnh check mẫu...): bấm nền, bấm nút X hoặc nhấn Esc để đóng
import { onBeforeUnmount, onMounted } from 'vue'
import { X } from 'lucide-vue-next'
import { t } from '../../lib/i18n'

defineProps<{ src: string; alt?: string }>()
const emit = defineEmits<{ (e: 'close'): void }>()

let prevOverflow = ''
function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') emit('close')
}
onMounted(() => {
  window.addEventListener('keydown', onKey)
  prevOverflow = document.body.style.overflow
  document.body.style.overflow = 'hidden' // không cuộn trang phía sau khi đang xem ảnh
})
onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKey)
  document.body.style.overflow = prevOverflow
})
</script>

<template>
  <Teleport to="body">
    <div class="fixed inset-0 z-[200] flex items-center justify-center bg-black/85 p-3 sm:p-6" role="dialog" aria-modal="true" data-testid="image-zoom" @click.self="emit('close')">
      <button type="button" class="absolute right-3 top-3 rounded-full bg-white/90 p-2 text-slate-800 shadow hover:bg-white" :aria-label="t('close')" data-testid="image-zoom-close" @click="emit('close')">
        <X class="h-5 w-5" />
      </button>
      <img :src="src" :alt="alt || ''" class="max-h-[92vh] max-w-[96vw] rounded-xl bg-white object-contain shadow-2xl" />
    </div>
  </Teleport>
</template>
