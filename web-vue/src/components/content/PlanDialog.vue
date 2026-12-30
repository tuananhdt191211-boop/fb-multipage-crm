<script setup lang="ts">
// Tạo / sửa một kế hoạch: nội dung gì, bao nhiêu bài mỗi ngày, đăng Fanpage nào, giờ nào.
import { computed, reactive, ref } from 'vue'
import { Loader2, X } from 'lucide-vue-next'
import { contentApi, defaultPlan, planForm, STYLES, type ContentOverview, type ContentPlan } from '../../lib/autoContent'
import { mediaSrc } from '../../lib/videoStudio'

const props = defineProps<{ data: ContentOverview; plan: ContentPlan | null }>()
const emit = defineEmits<{ close: []; saved: [message: string, ran: boolean] }>()

const f = reactive(props.plan ? planForm(props.plan) : { ...defaultPlan(), images: props.data.photos.length ? 5 : 0, page_ids: props.data.pages.map((p) => p.page_id), notify: props.data.telegram_ready })
const busy = ref(false)
const error = ref('')

const videos = computed(() => props.data.clips.filter((c) => c.kind !== 'music' && c.url))
const songs = computed(() => props.data.clips.filter((c) => c.kind === 'music' && c.url))
const total = computed(() => (f.ai_images || 0) + (f.images || 0) + (f.videos || 0))
const perPage = computed(() => (f.spread ? Math.ceil(total.value / Math.max(1, f.page_ids.length)) : total.value))
const kinds = computed(() => [
  { key: 'ai_images' as const, label: 'Ảnh AI', max: 50, off: !props.data.ai_image_engines.length, why: 'Chưa bật: quản trị viên cần điền khoá Muse hoặc Gemini ở trang Khoá API.' },
  { key: 'images' as const, label: 'Ảnh thường', max: 200, off: !props.data.photos.length, why: 'Hãy tải ảnh lên ở mục Kho ảnh trước.' },
  { key: 'videos' as const, label: 'Video', max: 200, off: !videos.value.length, why: 'Hãy tải video gốc lên ở mục Tạo video trước.' }
])
const PRICE = { muse: 'Mỗi ảnh Muse tốn khoảng 0,01 USD trả cho Meta.', gemini: 'Mỗi ảnh Gemini tốn khoảng 0,034 USD trả cho Google.' }
const price = computed(() => PRICE[f.ai_engine && props.data.ai_image_engines.includes(f.ai_engine) ? f.ai_engine : props.data.ai_image_engines[0]])
const ready = computed(() => f.brief.trim().length >= 10 && total.value > 0 && perPage.value <= 25 && f.page_ids.length > 0 && f.to_hour > f.from_hour && f.styles.length > 0)
const allPages = () => (f.page_ids = f.page_ids.length === props.data.pages.length ? [] : props.data.pages.map((p) => p.page_id))
const toggle = <T,>(list: T[], v: T) => (list.includes(v) ? list.filter((x) => x !== v) : [...list, v])

async function save(run: boolean) {
  busy.value = true
  error.value = ''
  try {
    const r = await contentApi.savePlan(props.plan?.id || 0, { ...f, run_now: run })
    emit('saved', r.message, run)
  } catch (e: any) {
    error.value = e?.response?.data?.error || 'Không lưu được kế hoạch.'
  } finally {
    busy.value = false
  }
}

const field = 'mt-1 w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-sm font-normal text-slate-900 disabled:bg-slate-100 disabled:text-slate-400'
const label = 'block text-xs font-bold text-slate-600'
const head = 'text-sm font-extrabold'
const chip = 'rounded-xl border px-3 py-1.5 text-xs font-bold'
const on = 'border-emerald-600 bg-emerald-50 text-emerald-800'
const offCls = 'border-slate-200 bg-white text-slate-600 hover:bg-slate-50'
</script>

<template>
  <div class="fixed inset-0 z-50 flex items-start justify-center overflow-y-auto bg-slate-900/50 p-3 sm:p-6" role="dialog" aria-modal="true">
    <form class="w-full max-w-3xl space-y-6 rounded-2xl bg-white p-4 sm:p-6" data-testid="plan-dialog" @submit.prevent="save(true)">
      <div class="flex items-center justify-between">
        <h2 class="text-lg font-extrabold">{{ plan ? 'Sửa kế hoạch' : 'Kế hoạch mới' }}</h2>
        <button type="button" class="rounded-lg p-1.5 text-slate-500 hover:bg-slate-100" title="Đóng" @click="emit('close')"><X class="h-5 w-5" /></button>
      </div>

      <section class="space-y-3">
        <h3 :class="head">1. Nội dung</h3>
        <label :class="label"><span>Sản phẩm hoặc chủ đề</span><textarea v-model="f.brief" rows="3" maxlength="3000" :class="field" placeholder="Ví dụ: Áo khoác gió chống nước, nhẹ, có 5 màu, dành cho người đi xe máy" data-testid="plan-brief" /></label>
        <div class="grid gap-3 sm:grid-cols-2">
          <label :class="label"><span>Tên kế hoạch</span><input v-model="f.name" maxlength="120" :class="field" placeholder="Để trống thì lấy theo sản phẩm" data-testid="plan-name" /></label>
          <label :class="label"><span>Dòng nhỏ trên ảnh</span><input v-model="f.cta" maxlength="60" :class="field" placeholder="Ví dụ: Nhắn tin để được tư vấn" data-testid="plan-cta" /></label>
        </div>
        <label :class="label"><span>Bài mẫu để AI theo giọng văn, ngăn nhau bằng dòng --- (không bắt buộc)</span><textarea v-model="f.samples" rows="2" :class="field" /></label>
      </section>

      <section class="space-y-3">
        <h3 :class="head">2. Số bài mỗi ngày</h3>
        <div class="grid grid-cols-3 gap-3">
          <label v-for="k in kinds" :key="k.key" :class="label"><span>{{ k.label }}</span><input v-model.number="f[k.key]" type="number" min="0" :max="k.max" :disabled="k.off && !f[k.key]" :class="field" :data-testid="`plan-${k.key}`" /><span v-if="k.off" class="mt-1 block font-normal text-amber-700">{{ k.why }}</span></label>
        </div>
        <div v-if="data.ai_image_engines.length && f.ai_images" class="space-y-2">
          <label v-if="data.ai_image_engines.length > 1" :class="label"><span>AI tạo ảnh</span><select v-model="f.ai_engine" :class="field" data-testid="plan-engine"><option value="">Tự chọn: Muse trước, lỗi thì dùng Gemini</option><option value="muse">Muse của Meta</option><option value="gemini">Gemini của Google</option></select></label>
          <p class="text-xs text-slate-500"><span>{{ price }}</span> <span>Giới hạn hiện tại {{ data.ai_image_limit }} ảnh AI mỗi ngày.</span></p>
        </div>

        <template v-if="f.ai_images || f.images">
          <div>
            <span :class="label">Kiểu ảnh, hệ thống đổi luân phiên</span>
            <div class="mt-1 flex flex-wrap gap-2"><button v-for="s in STYLES" :key="s.v" type="button" :class="[chip, f.styles.includes(s.v) ? on : offCls]" :aria-pressed="f.styles.includes(s.v)" @click="f.styles = toggle(f.styles, s.v)">{{ s.label }}</button></div>
          </div>
          <div class="flex flex-wrap items-end gap-3">
            <label :class="label"><span>Khung hình</span><select v-model="f.ratio" :class="field"><option value="4:5">Dọc 4:5</option><option value="1:1">Vuông 1:1</option><option value="9:16">Dọc 9:16</option></select></label>
            <label :class="label"><span>Màu thương hiệu</span><input v-model="f.color" type="color" class="mt-1 block h-9 w-16 cursor-pointer rounded-xl border border-slate-200 bg-white p-1" /></label>
            <label v-if="f.ai_images && data.photos.length" class="flex items-center gap-2 pb-2 text-sm"><input v-model="f.use_ref" type="checkbox" class="h-4 w-4 accent-emerald-600" /><span>AI vẽ dựa theo ảnh sản phẩm trong kho</span></label>
          </div>
          <div v-if="data.photos.length">
            <span :class="label">Ảnh nguồn (không chọn ảnh nào là dùng cả kho)</span>
            <div class="mt-1 flex max-h-32 flex-wrap gap-2 overflow-y-auto">
              <button v-for="p in data.photos" :key="p.id" type="button" class="h-14 w-14 overflow-hidden rounded-lg border-2" :class="f.photo_ids.includes(p.id) ? 'border-emerald-600' : 'border-transparent opacity-80'" :aria-pressed="f.photo_ids.includes(p.id)" @click="f.photo_ids = toggle(f.photo_ids, p.id)"><img :src="p.url" alt="" loading="lazy" class="h-full w-full object-cover" /></button>
            </div>
          </div>
        </template>

        <template v-if="f.videos">
          <div class="flex flex-wrap items-end gap-3">
            <label :class="label"><span>Độ dài mỗi video</span><select v-model.number="f.video_seconds" :class="field"><option :value="15">15 giây</option><option :value="20">20 giây</option><option :value="30">30 giây</option><option :value="60">60 giây</option></select></label>
            <label :class="label"><span>Nhạc nền</span><select v-model.number="f.music" :class="field"><option :value="0">Không có nhạc</option><option v-if="songs.length > 1" :value="-1">Đổi luân phiên mọi bài đã tải lên</option><option v-for="s in songs" :key="s.id" :value="s.id" data-i18n="skip">{{ s.file_name }}</option></select></label>
            <label class="flex items-center gap-2 pb-2 text-sm"><input v-model="f.video_mute" type="checkbox" class="h-4 w-4 accent-emerald-600" /><span>Tắt tiếng gốc</span></label>
          </div>
          <div>
            <span :class="label">Video gốc (không chọn video nào là dùng cả thư viện, tối đa 20)</span>
            <div class="mt-1 flex max-h-32 flex-wrap gap-2 overflow-y-auto">
              <button v-for="c in videos" :key="c.id" type="button" class="h-14 w-14 overflow-hidden rounded-lg border-2 bg-slate-900" :class="f.clip_ids.includes(c.id) ? 'border-emerald-600' : 'border-transparent opacity-80'" :aria-pressed="f.clip_ids.includes(c.id)" :title="c.file_name" data-i18n="skip" @click="f.clip_ids = toggle(f.clip_ids, c.id)"><video :src="mediaSrc(c.url) + '#t=0.1'" preload="metadata" muted playsinline class="h-full w-full object-cover" /></button>
            </div>
          </div>
        </template>
      </section>

      <section class="space-y-3">
        <h3 :class="head">3. Fanpage và giờ đăng</h3>
        <p v-if="!data.pages.length" class="text-xs text-amber-700">Chưa có Fanpage nào được kết nối. Hãy kết nối ở mục Fanpage trước.</p>
        <div v-else>
          <div class="mb-1 flex items-center justify-between text-xs font-bold text-slate-600"><span>Đăng lên Fanpage</span><button type="button" class="text-emerald-700 hover:underline" @click="allPages">{{ f.page_ids.length === data.pages.length ? 'Bỏ chọn tất cả' : 'Chọn tất cả' }}</button></div>
          <div class="grid max-h-40 gap-1 overflow-y-auto rounded-xl border border-slate-200 p-2 sm:grid-cols-2">
            <label v-for="p in data.pages" :key="p.page_id" class="flex min-w-0 cursor-pointer items-center gap-2 rounded-lg px-2 py-1 text-sm hover:bg-slate-50"><input v-model="f.page_ids" type="checkbox" :value="p.page_id" class="h-4 w-4 accent-emerald-600" /><span class="truncate" data-i18n="skip">{{ p.name }}</span></label>
          </div>
        </div>
        <div class="flex flex-wrap gap-2">
          <button type="button" :class="[chip, f.spread ? on : offCls]" :aria-pressed="f.spread" @click="f.spread = true">Mỗi bài một Fanpage</button>
          <button type="button" :class="[chip, !f.spread ? on : offCls]" :aria-pressed="!f.spread" @click="f.spread = false">Mỗi bài lên mọi Fanpage đã chọn</button>
        </div>
        <div class="grid grid-cols-3 gap-3">
          <label :class="label"><span>Đăng từ giờ</span><select v-model.number="f.from_hour" :class="field"><option v-for="h in 24" :key="h" :value="h - 1">{{ h - 1 }}:00</option></select></label>
          <label :class="label"><span>Đến giờ</span><select v-model.number="f.to_hour" :class="field"><option v-for="h in 24" :key="h" :value="h">{{ h }}:00</option></select></label>
          <label :class="label"><span>Tạo bài lúc</span><select v-model.number="f.make_hour" :class="field"><option v-for="h in 24" :key="h" :value="h - 1">{{ h - 1 }}:00</option></select></label>
        </div>
        <p v-if="total && f.page_ids.length" class="text-sm font-bold" :class="perPage > 25 ? 'text-rose-600' : ''" data-testid="plan-sum">{{ total }} bài mỗi ngày, mỗi Fanpage đăng khoảng {{ perPage }} bài.</p>
        <p v-if="perPage > 25" class="text-xs font-semibold text-rose-600">Mỗi Fanpage đăng tối đa 25 bài mỗi ngày.</p>
        <p class="text-xs text-slate-500"><span>{{ f.make_hour >= f.from_hour ? 'Bài tạo hôm nay sẽ đăng vào ngày mai, giờ Việt Nam.' : 'Bài tạo hôm nay sẽ đăng ngay trong ngày, giờ Việt Nam.' }}</span> <span>Chỉ những bài bạn duyệt mới được đăng.</span></p>
        <label class="flex items-center gap-2 text-sm"><input v-model="f.active" type="checkbox" class="h-4 w-4 accent-emerald-600" data-testid="plan-active" /><span>Tự chạy mỗi ngày</span></label>
        <label class="flex items-center gap-2 text-sm" :class="data.telegram_ready ? '' : 'text-slate-400'"><input v-model="f.notify" type="checkbox" :disabled="!data.telegram_ready" class="h-4 w-4 accent-emerald-600" /><span>Báo Telegram khi có bài chờ duyệt</span></label>
        <p v-if="!data.telegram_ready" class="text-xs text-slate-500">Muốn nhận tin Telegram, hãy nối bot ở trang Quảng cáo.</p>
      </section>

      <p v-if="error" class="rounded-xl bg-rose-50 px-4 py-2 text-sm font-semibold text-rose-700" data-testid="plan-error">{{ error }}</p>
      <div class="flex flex-wrap justify-end gap-2">
        <button type="button" class="rounded-xl border border-slate-200 bg-white px-4 py-2.5 text-sm font-bold text-slate-700 hover:bg-slate-50 disabled:opacity-50" :disabled="!ready || busy" data-testid="plan-save" @click="save(false)">Chỉ lưu</button>
        <button type="submit" class="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-4 py-2.5 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-50" :disabled="!ready || busy" data-testid="plan-run"><Loader2 v-if="busy" class="h-4 w-4 animate-spin" /> <span>Lưu và tạo ngay</span></button>
      </div>
    </form>
  </div>
</template>
