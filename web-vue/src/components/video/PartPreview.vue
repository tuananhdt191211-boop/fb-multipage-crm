<script setup lang="ts">
// Xem trước một đoạn: chỉ phát phần đã cắt, đúng khung hình, tốc độ và chữ sẽ có trên video.
import { computed, onMounted, ref, watch } from 'vue'
import { Pause, Play } from 'lucide-vue-next'
import { drawText, mediaSrc, RATIOS, type VideoPart, type VideoSpec } from '../../lib/videoStudio'

const props = defineProps<{ part: VideoPart; url: string; spec: VideoSpec }>()

const video = ref<HTMLVideoElement | null>(null)
const canvas = ref<HTMLCanvasElement | null>(null)
const playing = ref(false)

const ratio = computed(() => RATIOS[props.spec.ratio].join(' / '))

function redraw() {
  if (canvas.value) drawText(canvas.value, props.part.text, props.part.text_pos, props.spec.ratio, props.part.style)
}
function sync() {
  if (!video.value) return
  video.value.playbackRate = props.part.speed
  video.value.muted = props.part.mute
}
function toStart() {
  if (video.value) video.value.currentTime = props.part.start
  sync()
}
function tick() {
  const v = video.value
  if (!v) return
  if (v.currentTime >= props.part.end - 0.03) {
    v.pause()
    v.currentTime = props.part.start
  }
}
function toggle() {
  const v = video.value
  if (!v) return
  if (v.paused) {
    if (v.currentTime < props.part.start || v.currentTime >= props.part.end) v.currentTime = props.part.start
    void v.play().catch(() => {})
  } else v.pause()
}

onMounted(redraw)
watch(() => [props.part.text, props.part.text_pos, props.spec.ratio, props.part.style], redraw, { flush: 'post' })
watch(() => props.part.start, toStart)
watch(() => props.part.end, (e) => {
  // kéo điểm cuối thì cho xem đúng khung hình ở điểm cuối
  if (video.value?.paused) video.value.currentTime = Math.max(props.part.start, e - 0.05)
})
watch(() => [props.part.speed, props.part.mute], sync)
</script>

<template>
  <div class="relative mx-auto max-h-[60vh] w-full overflow-hidden rounded-2xl bg-slate-900" :style="{ aspectRatio: ratio, maxWidth: spec.ratio === '16:9' ? '100%' : '280px' }" data-testid="part-preview">
    <video
      ref="video"
      :key="url"
      :src="mediaSrc(url)"
      playsinline
      preload="auto"
      class="absolute inset-0 h-full w-full"
      :class="spec.fit === 'cover' ? 'object-cover' : 'object-contain'"
      @loadedmetadata="toStart"
      @timeupdate="tick"
      @play="playing = true"
      @pause="playing = false"
    />
    <canvas ref="canvas" class="pointer-events-none absolute inset-0 h-full w-full" />
    <button type="button" class="absolute bottom-3 left-3 flex h-10 w-10 items-center justify-center rounded-full bg-white/90 text-slate-900 shadow hover:bg-white" :title="playing ? 'Dừng' : 'Phát đoạn này'" @click="toggle">
      <Pause v-if="playing" class="h-4 w-4" /><Play v-else class="h-4 w-4" />
    </button>
  </div>
</template>
