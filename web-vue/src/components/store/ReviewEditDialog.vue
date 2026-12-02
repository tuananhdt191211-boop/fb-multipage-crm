<script setup lang="ts">
// Thêm / sửa một đánh giá bằng tay: người đánh giá, số sao, nội dung, phân loại, ngày, ảnh & video khách gửi, nguồn, hiện / ghim.
import { computed, ref } from 'vue'
import { Film, ImagePlus, Link2, Loader2, Play, Star, X } from 'lucide-vue-next'
import { fetchMediaConfig, makeVideoPoster, uploadImageFile, uploadVideoFile } from '../../lib/productMedia'
import { reviewApi, resolveVideo, sourceOptions, type AdminReview, type ReviewMedia } from '../../lib/reviews'
import { safeImg } from '../../lib/safeUrl'

const props = defineProps<{ siteId: number | string; review: AdminReview | null; products: { id: number; name: string }[]; defaultProductId?: number }>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'saved'): void }>()

const r = props.review
const form = ref({
  product_id: r ? r.product_id : props.defaultProductId || 0,
  author_name: r?.author_name || '',
  country: r?.country || '',
  rating: r?.rating || 5,
  title: r?.title || '',
  body: r?.body || '',
  variant: r?.variant || '',
  reviewed_at: (r?.reviewed_at || new Date().toISOString()).slice(0, 10),
  source: r?.source || 'manual',
  source_url: r?.source_url || '',
  is_visible: r ? r.is_visible : true,
  is_featured: r ? r.is_featured : false
})
const media = ref<ReviewMedia[]>(r ? r.media.map((m) => ({ ...m })) : [])
const linkInput = ref('')
const saving = ref(false)
const uploading = ref(false)
const error = ref('')
const MAX_MEDIA = 6

// Tải video từ máy lên: cần kho lưu trữ ngoài R2 / S3 (ổ đĩa của máy chủ bị xoá mỗi lần khởi động lại)
const canVideo = ref(false)
const cfgReady = ref(false) // đã biết kho có cấu hình hay chưa (chưa biết thì chưa hiện hướng dẫn, tránh nháy)
const maxVideoMb = ref(80)
fetchMediaConfig()
  .then((c) => {
    canVideo.value = !!c.video_upload
    maxVideoMb.value = c.max_video_mb || 80
  })
  .catch(() => {})
  .finally(() => (cfgReady.value = true))
const videoPct = ref<number | null>(null)

async function onPickVideos(e: Event) {
  const input = e.target as HTMLInputElement
  const files = Array.from(input.files || [])
  input.value = ''
  if (!files.length) return
  error.value = ''
  for (const f of files) {
    if (media.value.length >= MAX_MEDIA) {
      error.value = `Tối đa ${MAX_MEDIA} ảnh / video cho mỗi đánh giá.`
      break
    }
    if (f.size > maxVideoMb.value * 1024 * 1024) {
      error.value = `Video "${f.name}" (${(f.size / 1024 / 1024).toFixed(1)}MB) vượt quá giới hạn ${maxVideoMb.value}MB.`
      continue
    }
    videoPct.value = 0
    try {
      const m = await uploadVideoFile(props.siteId, f, (pct) => (videoPct.value = pct))
      let poster = ''
      const pf = await makeVideoPoster(f) // ảnh bìa tự chụp từ video (nếu trình duyệt đọc được)
      if (pf) {
        try {
          poster = (await uploadImageFile(props.siteId, pf)).url
        } catch {
          /* video vẫn dùng được khi không có ảnh bìa */
        }
      }
      media.value.push({ type: 'video', url: m.url, poster: poster || undefined })
    } catch (err: any) {
      error.value = `${f.name}: ${err?.response?.data?.error || err?.message || 'tải video thất bại'}`
    } finally {
      videoPct.value = null
    }
  }
}

async function onPickImages(e: Event) {
  const input = e.target as HTMLInputElement
  const files = Array.from(input.files || [])
  input.value = ''
  if (!files.length) return
  uploading.value = true
  error.value = ''
  try {
    for (const f of files) {
      if (media.value.length >= MAX_MEDIA) break
      const m = await uploadImageFile(props.siteId, f)
      media.value.push({ type: 'image', url: m.url })
    }
  } catch (err: any) {
    error.value = err?.response?.data?.error || 'Tải ảnh lên thất bại.'
  } finally {
    uploading.value = false
  }
}

// Dán link: nhận ra video (YouTube, TikTok, Facebook, Instagram, Vimeo, .mp4) thì là video, không thì coi là ảnh
function addLink() {
  const u = linkInput.value.trim()
  if (!u) return
  if (media.value.length >= MAX_MEDIA) {
    error.value = `Tối đa ${MAX_MEDIA} ảnh / video cho mỗi đánh giá.`
    return
  }
  error.value = ''
  const v = resolveVideo(u)
  media.value.push(v ? { type: v.kind === 'file' ? 'video' : 'embed', url: u, poster: v.poster || undefined } : { type: 'image', url: u })
  linkInput.value = ''
}
const thumb = (m: ReviewMedia) => safeImg(m.type === 'image' ? m.url : m.poster || '')

const canSave = computed(() => form.value.body.trim().length > 0 || form.value.title.trim().length > 0)

async function save() {
  if (!canSave.value) {
    error.value = 'Hãy nhập nội dung đánh giá.'
    return
  }
  saving.value = true
  error.value = ''
  try {
    const body = { ...form.value, media: media.value }
    if (props.review) await reviewApi.update(props.siteId, props.review.id, body)
    else await reviewApi.create(props.siteId, body)
    emit('saved')
  } catch (e: any) {
    error.value = e?.response?.data?.error || 'Không lưu được đánh giá.'
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <div class="fixed inset-0 z-[60] flex items-start justify-center overflow-auto bg-black/50 p-4" @click.self="emit('close')">
    <div class="my-6 w-full max-w-2xl rounded-2xl bg-white shadow-2xl" data-testid="review-edit-dialog">
      <div class="flex items-center justify-between border-b border-slate-100 px-6 py-4">
        <h2 class="text-base font-extrabold">{{ review ? 'Sửa đánh giá' : 'Thêm đánh giá' }}</h2>
        <button type="button" class="rounded-lg p-1.5 hover:bg-slate-100" @click="emit('close')"><X class="h-4 w-4" /></button>
      </div>

      <div class="space-y-4 p-6">
        <div class="grid gap-3 sm:grid-cols-2">
          <label class="space-y-1">
            <span class="block text-xs font-bold text-slate-600">Đánh giá cho</span>
            <select v-model.number="form.product_id" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm" data-testid="re-product">
              <option :value="0">Cả cửa hàng (đánh giá chung)</option>
              <option v-for="p in products" :key="p.id" :value="p.id">{{ p.name }}</option>
            </select>
          </label>
          <div class="space-y-1">
            <span class="block text-xs font-bold text-slate-600">Số sao</span>
            <div class="flex items-center gap-1 py-1.5" data-testid="re-stars">
              <button v-for="n in 5" :key="n" type="button" class="rounded p-0.5" :aria-label="n + ' sao'" @click="form.rating = n">
                <Star class="h-7 w-7" :class="n <= form.rating ? 'fill-amber-400 text-amber-400' : 'text-slate-300'" />
              </button>
            </div>
          </div>
        </div>

        <div class="grid gap-3 sm:grid-cols-3">
          <label class="space-y-1 sm:col-span-2">
            <span class="block text-xs font-bold text-slate-600">Tên người đánh giá</span>
            <input v-model="form.author_name" maxlength="120" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm" placeholder="Nguyễn Thị L. (để trống = “Khách hàng”)" data-testid="re-author" />
          </label>
          <label class="space-y-1">
            <span class="block text-xs font-bold text-slate-600">Quốc gia / tỉnh (không bắt buộc)</span>
            <input v-model="form.country" maxlength="40" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm" placeholder="VN" />
          </label>
        </div>

        <label class="block space-y-1">
          <span class="block text-xs font-bold text-slate-600">Tiêu đề (không bắt buộc)</span>
          <input v-model="form.title" maxlength="160" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm" />
        </label>
        <label class="block space-y-1">
          <span class="block text-xs font-bold text-slate-600">Nội dung đánh giá</span>
          <textarea v-model="form.body" rows="4" maxlength="2000" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm" data-testid="re-body" />
        </label>

        <div class="grid gap-3 sm:grid-cols-2">
          <label class="space-y-1">
            <span class="block text-xs font-bold text-slate-600">Phân loại khách đã mua (không bắt buộc)</span>
            <input v-model="form.variant" maxlength="200" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm" placeholder="Màu: Đen / Size: M" />
          </label>
          <label class="space-y-1">
            <span class="block text-xs font-bold text-slate-600">Ngày đánh giá</span>
            <input v-model="form.reviewed_at" type="date" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm" />
          </label>
        </div>

        <!-- Ảnh & video khách gửi -->
        <div class="space-y-2">
          <span class="block text-xs font-bold text-slate-600">Ảnh / video khách gửi kèm ({{ media.length }}/{{ MAX_MEDIA }})</span>
          <div v-if="media.length" class="flex flex-wrap gap-2">
            <div v-for="(m, i) in media" :key="i" class="relative h-20 w-20 overflow-hidden rounded-lg bg-slate-900 ring-1 ring-slate-200" :data-media-type="m.type" data-testid="re-media-item">
              <img v-if="thumb(m)" :src="thumb(m)" alt="" referrerpolicy="no-referrer" class="h-full w-full object-cover" />
              <span v-if="m.type !== 'image'" class="absolute inset-0 flex items-center justify-center bg-black/35 text-white"><Play class="h-5 w-5 fill-white" /></span>
              <button type="button" class="absolute right-0.5 top-0.5 rounded-full bg-black/60 p-0.5 text-white hover:bg-rose-600" title="Bỏ" @click="media.splice(i, 1)"><X class="h-3 w-3" /></button>
            </div>
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <label class="inline-flex cursor-pointer items-center gap-1.5 rounded-xl border border-slate-200 px-3 py-1.5 text-xs font-bold text-slate-700 hover:border-emerald-400 hover:text-emerald-700" :class="media.length >= MAX_MEDIA ? 'pointer-events-none opacity-50' : ''">
              <Loader2 v-if="uploading" class="h-3.5 w-3.5 animate-spin" /><ImagePlus v-else class="h-3.5 w-3.5" /> Tải ảnh lên
              <input type="file" accept="image/*" multiple class="hidden" :disabled="uploading" @change="onPickImages" />
            </label>
            <label
              class="inline-flex items-center gap-1.5 rounded-xl border px-3 py-1.5 text-xs font-bold"
              :class="[
                canVideo ? 'cursor-pointer border-slate-200 text-slate-700 hover:border-emerald-400 hover:text-emerald-700' : 'cursor-not-allowed border-slate-100 text-slate-300',
                media.length >= MAX_MEDIA ? 'pointer-events-none opacity-50' : ''
              ]"
              :title="canVideo ? 'Tải video MP4 / MOV / WEBM từ máy tính' : 'Cần cấu hình kho lưu trữ R2/S3 để tải video lên'"
              data-testid="re-video-upload"
            >
              <Loader2 v-if="videoPct !== null" class="h-3.5 w-3.5 animate-spin" /><Film v-else class="h-3.5 w-3.5" />
              {{ videoPct !== null ? `Đang tải ${videoPct}%` : 'Tải video lên' }}
              <input type="file" accept="video/mp4,video/webm,video/quicktime" multiple class="hidden" :disabled="!canVideo || videoPct !== null" @change="onPickVideos" />
            </label>
            <div class="flex min-w-[220px] flex-1 items-center gap-1.5">
              <input v-model="linkInput" class="min-w-0 flex-1 rounded-xl border border-slate-200 px-3 py-1.5 text-xs" placeholder="Hoặc dán link ảnh / video (YouTube, TikTok, .mp4...)" @keydown.enter.prevent="addLink" />
              <button type="button" class="inline-flex items-center gap-1 rounded-xl border border-slate-200 px-2.5 py-1.5 text-xs font-bold text-slate-700 hover:bg-slate-50" @click="addLink"><Link2 class="h-3.5 w-3.5" /> Thêm</button>
            </div>
          </div>
        </div>

        <p v-if="cfgReady && !canVideo" class="rounded-lg bg-amber-50 px-3 py-2 text-[11px] leading-relaxed text-amber-800" data-testid="re-video-hint">
          Tải video lên cần kho lưu trữ ngoài (Cloudflare R2 miễn phí 10GB hoặc S3) vì ổ đĩa của máy chủ bị xoá mỗi lần khởi động lại.
          Chưa cấu hình thì bạn vẫn thêm được video bằng link YouTube / Vimeo / .mp4. Cách bật: xem hướng dẫn trong tài liệu cài đặt (biến môi trường R2_*).
        </p>

        <div class="grid gap-3 sm:grid-cols-2">
          <label class="space-y-1">
            <span class="block text-xs font-bold text-slate-600">Nguồn đánh giá</span>
            <select v-model="form.source" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm" data-testid="re-source">
              <option v-for="s in sourceOptions" :key="s.key" :value="s.key">{{ s.label }}</option>
            </select>
          </label>
          <label class="space-y-1">
            <span class="block text-xs font-bold text-slate-600">Link gốc (không bắt buộc)</span>
            <input v-model="form.source_url" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm" placeholder="https://..." />
          </label>
        </div>
        <p class="rounded-lg bg-amber-50 px-3 py-2 text-[11px] leading-relaxed text-amber-900">
          Chỉ ghi “Khách của shop” cho đánh giá của khách thực sự đã mua ở cửa hàng bạn. Đánh giá lấy từ sàn khác hãy chọn đúng nguồn — web sẽ ghi “Đánh giá từ AliExpress…” để khách không bị hiểu nhầm.
        </p>

        <div class="flex flex-wrap gap-x-5 gap-y-1.5">
          <label class="inline-flex items-center gap-2 text-sm font-semibold text-slate-700"><input v-model="form.is_visible" type="checkbox" /> Hiện cho khách</label>
          <label class="inline-flex items-center gap-2 text-sm font-semibold text-slate-700"><input v-model="form.is_featured" type="checkbox" /> Ghim lên đầu</label>
        </div>

        <p v-if="error" class="rounded-lg bg-rose-50 px-3 py-2 text-sm font-semibold text-rose-600" data-testid="re-error">{{ error }}</p>
      </div>

      <div class="flex justify-end gap-2 border-t border-slate-100 px-6 py-4">
        <button type="button" class="rounded-xl border border-slate-200 px-4 py-2 text-sm font-bold text-slate-600 hover:bg-slate-50" @click="emit('close')">Huỷ</button>
        <button type="button" class="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-5 py-2 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-60" :disabled="saving" data-testid="re-save" @click="save">
          <Loader2 v-if="saving" class="h-4 w-4 animate-spin" /> Lưu đánh giá
        </button>
      </div>
    </div>
  </div>
</template>
