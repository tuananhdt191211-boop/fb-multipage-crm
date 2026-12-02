<script setup lang="ts">
// Section "Popup mã giảm giá". Trên web công khai: không chiếm chỗ trong trang, tự hiện hộp thoại theo thời điểm chủ shop chọn
// (sau N giây / khi cuộn tới N% / khi chuột rời lên mép trên; điện thoại không có chuột nên "rời trang" thành 20 giây), mỗi khách chỉ thấy lại sau N ngày.
// Có thể xin email trước (cùng API với section Đăng ký email) rồi mới hiện mã. Mã hiện ra được lưu để trang thanh toán tự áp dụng.
// Trong trình chỉnh sửa: hiện một thẻ nhỏ + nút "Xem thử popup" (xem thử không ghi nhớ gì và không gửi email thật).
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { CheckCircle2, Copy, Gift, Loader2, X } from 'lucide-vue-next'
import { api } from '../../lib/api'
import { saveDiscount } from '../../lib/discountCode'
import { t } from '../../lib/i18n'
import { safeImg } from '../../lib/safeUrl'
import type { StoreBlock } from '../../types/store'

const props = defineProps<{ blk: StoreBlock; editable?: boolean; accent: string; siteSlug?: string }>()

const open = ref(false)
const preview = ref(false) // xem thử trong trình chỉnh sửa
const revealed = ref(false)
const email = ref('')
const busy = ref(false)
const err = ref('')
const copied = ref(false)

const d = computed(() => props.blk.data)
const code = computed(() => String(d.value.code || ''))
const collect = computed(() => d.value.collect_email !== false)
const shown = computed(() => open.value || preview.value)
const seenKey = computed(() => `pp_popup_${props.siteSlug}_${props.blk.id}`)

function seenRecently(): boolean {
  try {
    const ts = Number(localStorage.getItem(seenKey.value))
    const days = Number(d.value.show_again_days) || 7
    return ts > 0 && Date.now() - ts < days * 86400_000
  } catch {
    return false
  }
}
function markSeen() {
  try {
    localStorage.setItem(seenKey.value, String(Date.now()))
  } catch {
    /* bỏ qua */
  }
}

function reveal() {
  revealed.value = true
  if (code.value && props.siteSlug && !preview.value) saveDiscount(props.siteSlug, code.value) // trang thanh toán tự áp dụng
}
function showPopup() {
  if (open.value || !props.siteSlug || props.editable || seenRecently()) return
  open.value = true
  markSeen()
  revealed.value = false
  if (!collect.value) reveal()
}
function openPreview() {
  revealed.value = false
  email.value = ''
  err.value = ''
  preview.value = true
  if (!collect.value) reveal()
}
function close() {
  open.value = false
  preview.value = false
}

async function submit() {
  err.value = ''
  if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email.value.trim())) {
    err.value = t('email_invalid')
    return
  }
  busy.value = true
  try {
    if (!preview.value) await api.post('/storefront/public/subscribe', { slug: props.siteSlug, email: email.value.trim() })
    reveal()
  } catch (e: any) {
    err.value = e?.response?.data?.error || t('subscribe_failed')
  } finally {
    busy.value = false
  }
}

async function copyCode() {
  try {
    await navigator.clipboard.writeText(code.value)
    copied.value = true
    setTimeout(() => (copied.value = false), 1500)
  } catch {
    /* khách tự chọn chữ để sao chép */
  }
}

// ----- Thời điểm hiện (chỉ web công khai) -----
let timer = 0
let cleanup: (() => void) | null = null
function arm() {
  disarm()
  if (props.editable || !props.siteSlug || seenRecently()) return
  const trig = String(d.value.trigger || 'delay')
  const secs = Math.max(1, Number(d.value.delay_seconds) || 5)
  if (trig === 'scroll') {
    const pct = Math.min(90, Math.max(10, Number(d.value.scroll_percent) || 40))
    const on = () => {
      const max = document.documentElement.scrollHeight - window.innerHeight
      if (max > 0 && (window.scrollY / max) * 100 >= pct) showPopup()
    }
    window.addEventListener('scroll', on, { passive: true })
    cleanup = () => window.removeEventListener('scroll', on)
  } else if (trig === 'exit' && typeof matchMedia !== 'undefined' && matchMedia('(hover: hover)').matches) {
    const on = (e: MouseEvent) => {
      if (!e.relatedTarget && e.clientY <= 0) showPopup()
    }
    document.addEventListener('mouseout', on)
    cleanup = () => document.removeEventListener('mouseout', on)
  } else {
    timer = window.setTimeout(showPopup, (trig === 'exit' ? 20 : secs) * 1000) // điện thoại không có chuột: "rời trang" → 20 giây
  }
}
function disarm() {
  clearTimeout(timer)
  cleanup?.()
  cleanup = null
}
onMounted(arm)
onBeforeUnmount(() => {
  disarm()
  window.removeEventListener('keydown', onKey)
  if (shown.value) document.body.style.overflow = prevOverflow // chỉ trả lại cuộn trang nếu chính popup này đang khoá nó
})
watch(() => [d.value.trigger, d.value.delay_seconds, d.value.scroll_percent], arm)

// Esc đóng; đang mở thì trang phía sau không cuộn
let prevOverflow = ''
function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') close()
}
watch(shown, (on) => {
  if (on) {
    window.addEventListener('keydown', onKey)
    prevOverflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
  } else {
    window.removeEventListener('keydown', onKey)
    document.body.style.overflow = prevOverflow
  }
})

const triggerLabel = computed(() => {
  const trig = String(d.value.trigger || 'delay')
  return trig === 'scroll' ? 'scroll' : trig === 'exit' ? 'exit' : 'delay'
})
</script>

<template>
  <!-- Trình chỉnh sửa: thẻ nhỏ thay cho popup (popup thật không nằm trong luồng trang) -->
  <section v-if="editable" class="px-4 py-6" data-testid="popup-card">
    <div class="mx-auto flex max-w-2xl flex-wrap items-center justify-between gap-3 rounded-2xl border-2 border-dashed border-indigo-300 bg-indigo-50/70 px-5 py-4 text-left" data-i18n="on">
      <div class="flex min-w-0 items-center gap-3">
        <span class="flex h-10 w-10 shrink-0 items-center justify-center rounded-full bg-indigo-600 text-white"><Gift class="h-5 w-5" /></span>
        <div class="min-w-0">
          <div class="text-sm font-extrabold text-slate-900">Popup mã giảm giá</div>
          <div class="truncate text-xs text-slate-600">
            <template v-if="triggerLabel === 'delay'">Hiện sau {{ d.delay_seconds || 5 }} giây</template>
            <template v-else-if="triggerLabel === 'scroll'">Hiện khi cuộn tới {{ d.scroll_percent || 40 }}% trang</template>
            <template v-else>Hiện khi khách sắp rời trang</template>
            · <template v-if="code">Mã {{ code }}</template><template v-else>Chưa nhập mã</template>
          </div>
        </div>
      </div>
      <button type="button" class="shrink-0 rounded-full bg-indigo-600 px-4 py-2 text-xs font-bold text-white hover:bg-indigo-700" data-testid="popup-preview" @click.stop="openPreview">Xem thử popup</button>
    </div>
  </section>

  <Teleport to="body">
    <div v-if="shown" class="fixed inset-0 z-[210] flex items-center justify-center bg-black/60 p-4" role="dialog" aria-modal="true" data-testid="discount-popup" @click.self="close">
      <div class="relative w-full max-w-md overflow-hidden rounded-3xl bg-white text-center text-slate-800 shadow-2xl">
        <button type="button" class="absolute right-3 top-3 z-10 rounded-full bg-white/90 p-1.5 text-slate-600 shadow hover:bg-white" :aria-label="t('close')" data-testid="popup-close" @click="close"><X class="h-5 w-5" /></button>
        <img v-if="safeImg(d.image_url)" :src="safeImg(d.image_url)" alt="" class="h-44 w-full object-cover" />
        <div v-else class="flex justify-center pt-8"><span class="flex h-14 w-14 items-center justify-center rounded-full text-white" :style="{ backgroundColor: accent }"><Gift class="h-7 w-7" /></span></div>
        <div class="space-y-4 p-6 sm:p-8">
          <template v-if="!revealed">
            <h3 class="text-2xl font-extrabold tracking-tight">{{ d.heading }}</h3>
            <p v-if="d.text" class="text-sm leading-relaxed text-slate-600">{{ d.text }}</p>
            <form class="space-y-2.5" @submit.prevent="submit">
              <input v-model="email" type="email" autocomplete="email" :placeholder="t('your_email')" class="w-full rounded-full border border-slate-300 px-5 py-3 text-sm outline-none focus:border-slate-500" data-testid="popup-email" />
              <button type="submit" :disabled="busy" class="flex w-full items-center justify-center rounded-full py-3.5 text-sm font-bold text-white transition hover:brightness-110 disabled:opacity-60" :style="{ backgroundColor: accent }" data-testid="popup-submit">
                <Loader2 v-if="busy" class="h-4 w-4 animate-spin" /><template v-else>{{ d.button_text || t('pp_get_code') }}</template>
              </button>
              <p v-if="err" class="text-xs font-semibold text-rose-600">{{ err }}</p>
            </form>
            <button type="button" class="text-xs font-semibold text-slate-400 hover:text-slate-600" @click="close">{{ t('pp_no_thanks') }}</button>
          </template>
          <template v-else>
            <h3 class="text-2xl font-extrabold tracking-tight">{{ collect ? d.success_text || d.heading : d.heading }}</h3>
            <p v-if="!collect && d.text" class="text-sm leading-relaxed text-slate-600">{{ d.text }}</p>
            <div v-if="code" class="rounded-2xl border-2 border-dashed px-4 py-3" :style="{ borderColor: accent }">
              <div class="text-[11px] font-semibold uppercase tracking-wider text-slate-500">{{ t('pp_your_code') }}</div>
              <div class="mt-0.5 flex items-center justify-center gap-3">
                <span class="select-all text-3xl font-extrabold tracking-widest" :style="{ color: accent }" data-testid="popup-code">{{ code }}</span>
                <button type="button" class="inline-flex items-center gap-1 rounded-full border border-slate-300 px-3 py-1 text-xs font-bold text-slate-600 hover:bg-slate-50" @click="copyCode">
                  <CheckCircle2 v-if="copied" class="h-3.5 w-3.5 text-emerald-600" /><Copy v-else class="h-3.5 w-3.5" /> {{ copied ? t('mp_copied') : t('mp_copy') }}
                </button>
              </div>
            </div>
            <p v-if="code" class="text-xs text-slate-500">{{ t('pp_saved', { code }) }}</p>
            <button type="button" class="w-full rounded-full py-3.5 text-sm font-bold text-white transition hover:brightness-110" :style="{ backgroundColor: accent }" data-testid="popup-continue" @click="close">{{ t('pp_continue') }}</button>
          </template>
        </div>
      </div>
    </div>
  </Teleport>
</template>
