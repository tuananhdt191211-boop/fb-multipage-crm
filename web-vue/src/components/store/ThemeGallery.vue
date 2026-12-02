<script setup lang="ts">
// Thư viện theme mặc định: bấm một lần để đổi cả phong cách website (màu chủ đạo, font, bo góc, tông nền).
// Chỉ đổi giao diện, không đụng nội dung các section. Áp dụng xong có nút Hoàn tác; muốn chỉnh tiếp thì dùng phần "Tuỳ chỉnh nhanh" bên dưới
// hoặc các mục Màu chủ đạo / Kiểu chữ ngay sau đó.
import { computed, onMounted, ref } from 'vue'
import { Check, RotateCcw, Undo2 } from 'lucide-vue-next'
import { ensureFonts, fontStack } from '../../lib/fonts'
import { HEX_RE, NEUTRALS, RADII } from '../../lib/theme'
import { activeThemeId, themeDef, THEME_LIBRARY, type ThemeDef } from '../../lib/themeLibrary'
import type { SiteTheme, ThemeNeutral, ThemeRadius } from '../../types/store'

const theme = defineModel<SiteTheme>({ required: true })
const primary = defineModel<string>('primary', { default: '#059669' })

const active = computed(() => activeThemeId(theme.value))
const activeDef = computed(() => themeDef(active.value))

// Có chỉnh khác với theme mẫu đang chọn không (so sánh sau khi sắp khoá)
function stable(v: unknown): string {
  if (Array.isArray(v)) return `[${v.map(stable).join(',')}]`
  if (v && typeof v === 'object') {
    return `{${Object.keys(v as object)
      .sort()
      .map((k) => `${JSON.stringify(k)}:${stable((v as Record<string, unknown>)[k])}`)
      .join(',')}}`
  }
  return JSON.stringify(v)
}
const customized = computed(() => {
  const d = activeDef.value
  if (!d) return false
  return stable(d.theme) !== stable(Object.keys(theme.value).length ? theme.value : d.theme) || (d.primary.toLowerCase() !== (primary.value || '').toLowerCase())
})

const prev = ref<{ theme: SiteTheme; primary: string; name: string } | null>(null)
const justApplied = ref('')

function clone<T>(v: T): T {
  return JSON.parse(JSON.stringify(v))
}

function fontsOf(t: SiteTheme): (string | undefined)[] {
  return [t.heading_font, t.body_font, ...Object.values(t.tags || {}).map((x) => x?.font)]
}

onMounted(() => ensureFonts(THEME_LIBRARY.flatMap((d) => fontsOf(d.theme))))

function apply(d: ThemeDef) {
  prev.value = { theme: clone(theme.value), primary: primary.value, name: d.name }
  theme.value = clone(d.theme)
  primary.value = d.primary
  ensureFonts(fontsOf(d.theme))
  justApplied.value = d.name
}

function undo() {
  if (!prev.value) return
  theme.value = clone(prev.value.theme)
  primary.value = prev.value.primary
  ensureFonts(fontsOf(theme.value))
  prev.value = null
  justApplied.value = ''
}

// ---- Tuỳ chỉnh nhanh (không đổi font / màu chủ đạo)
function setToken(key: 'radius' | 'neutral' | 'bg', v: string) {
  const next: SiteTheme = { ...theme.value }
  if (v) (next as Record<string, unknown>)[key] = v
  else delete next[key]
  theme.value = next
}

const radiusOptions: { key: ThemeRadius | ''; label: string }[] = [
  { key: '', label: 'Mặc định' },
  { key: 'sharp', label: RADII.sharp.label },
  { key: 'slight', label: RADII.slight.label },
  { key: 'round', label: RADII.round.label }
]
const neutralOptions = Object.entries(NEUTRALS) as [ThemeNeutral, (typeof NEUTRALS)[ThemeNeutral]][]
const bgValue = computed(() => (theme.value.bg && HEX_RE.test(theme.value.bg) ? theme.value.bg : '#ffffff'))

// ---- Xem trước thu nhỏ trên thẻ
const remPx = (rem: string) => (rem.endsWith('rem') ? `${parseFloat(rem) * 16}px` : rem === '0' ? '0px' : rem)
function radiusOf(d: ThemeDef): string {
  return remPx(d.theme.radius ? RADII[d.theme.radius].vars.xl! : '0.75rem')
}
const shade = (d: ThemeDef, k: string) => (d.theme.neutral ? NEUTRALS[d.theme.neutral].shades[k]! : ({ '100': '#f1f5f9', '200': '#e2e8f0', '300': '#cbd5e1', '900': '#0f172a' } as Record<string, string>)[k]!)
function headStyle(d: ThemeDef): Record<string, string> {
  const s: Record<string, string> = { color: shade(d, '900'), fontWeight: d.theme.tags?.h1?.weight || '800' }
  const f = fontStack(d.theme.heading_font)
  if (f) s.fontFamily = f
  if (d.theme.tags?.h1?.upper) s.textTransform = 'uppercase'
  const ls = d.theme.tags?.h1?.ls
  if (ls !== undefined) s.letterSpacing = `${ls}px`
  return s
}
function bodyFont(d: ThemeDef): string {
  return fontStack(d.theme.body_font) || ''
}
</script>

<template>
  <div class="space-y-3" data-testid="theme-gallery">
    <div class="flex items-center justify-between">
      <span class="text-xs font-extrabold uppercase tracking-wide text-slate-500">Theme mẫu</span>
      <span v-if="activeDef" class="flex items-center gap-1 text-[11px] font-semibold text-slate-500" data-testid="theme-active" :data-id="active" :data-customized="customized">
        <span>Đang dùng:</span><span class="text-slate-700">{{ activeDef.name }}</span><span v-if="customized">(đã tuỳ chỉnh)</span>
      </span>
    </div>
    <p class="text-[11px] leading-relaxed text-slate-400">Bấm một theme để đổi cả màu chủ đạo, font, bo góc và tông nền. Nội dung các section của bạn không bị thay đổi.</p>

    <div v-if="prev" class="flex items-center justify-between gap-2 rounded-lg bg-emerald-50 px-2.5 py-1.5 text-[11px] font-semibold text-emerald-800" data-testid="theme-applied">
      <span class="min-w-0"><span>Đã áp dụng theme</span> <strong>{{ justApplied }}</strong></span>
      <button type="button" class="inline-flex shrink-0 items-center gap-1 whitespace-nowrap font-bold text-emerald-900 underline" data-testid="theme-undo" @click="undo"><Undo2 class="h-3 w-3" /> Hoàn tác</button>
    </div>

    <div class="grid grid-cols-2 gap-2">
      <button
        v-for="d in THEME_LIBRARY"
        :key="d.id"
        type="button"
        class="group overflow-hidden rounded-xl border text-left transition"
        :class="active === d.id ? 'border-indigo-600 ring-2 ring-indigo-200' : 'border-slate-200 hover:border-indigo-300'"
        :data-testid="`theme-card-${d.id}`"
        :aria-pressed="active === d.id"
        @click="apply(d)"
      >
        <div class="space-y-1.5 px-2.5 py-2" :style="{ background: d.theme.bg || '#ffffff', fontFamily: bodyFont(d) }" data-i18n="skip">
          <div class="flex items-center gap-1">
            <span class="h-1.5 w-1.5 rounded-full" :style="{ background: d.primary }" />
            <span class="h-1 w-7 rounded-full" :style="{ background: shade(d, '300') }" />
            <span class="h-1 w-5 rounded-full" :style="{ background: shade(d, '200') }" />
          </div>
          <div class="truncate text-[17px] leading-none" :style="headStyle(d)">Aa Bb</div>
          <div class="flex items-center gap-1.5">
            <span class="inline-flex h-4 w-11 items-center justify-center text-[7px] font-bold text-white" :style="{ background: d.primary, borderRadius: radiusOf(d) }">Mua</span>
            <span class="h-4 w-7 border" :style="{ borderColor: shade(d, '200'), background: '#fff', borderRadius: radiusOf(d) }" />
            <span class="h-4 flex-1" :style="{ background: shade(d, '100'), borderRadius: radiusOf(d) }" />
          </div>
        </div>
        <div class="flex items-start justify-between gap-1 border-t border-slate-100 bg-white px-2.5 py-1.5">
          <div class="min-w-0">
            <div class="truncate text-[11px] font-extrabold text-slate-800">{{ d.name }}</div>
            <div class="line-clamp-2 text-[10px] leading-snug text-slate-400">{{ d.desc }}</div>
          </div>
          <Check v-if="active === d.id" class="mt-0.5 h-3.5 w-3.5 shrink-0 text-indigo-600" />
        </div>
      </button>
    </div>

    <!-- Tuỳ chỉnh nhanh -->
    <div class="space-y-3 rounded-xl border border-slate-200 bg-white p-3">
      <div class="text-[11px] font-extrabold uppercase tracking-wide text-slate-500">Tuỳ chỉnh nhanh</div>
      <div class="space-y-1.5">
        <span class="block text-[11px] font-bold text-slate-500">Bo góc (nút, thẻ, ảnh)</span>
        <div class="flex flex-wrap gap-1.5">
          <button
            v-for="o in radiusOptions"
            :key="o.key"
            type="button"
            class="rounded-lg border px-2.5 py-1 text-[11px] font-bold"
            :class="(theme.radius || '') === o.key ? 'border-indigo-600 bg-indigo-50 text-indigo-700' : 'border-slate-200 text-slate-600 hover:border-indigo-300'"
            :data-testid="`theme-radius-${o.key || 'default'}`"
            @click="setToken('radius', o.key)"
          >{{ o.label }}</button>
        </div>
      </div>
      <div class="space-y-1.5">
        <span class="block text-[11px] font-bold text-slate-500">Tông xám (nền thẻ, viền, chữ phụ)</span>
        <div class="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            class="h-7 w-7 rounded-full border border-slate-300 bg-gradient-to-br from-slate-100 to-slate-400 ring-offset-2"
            :class="!theme.neutral ? 'ring-2 ring-indigo-500' : ''"
            title="Mặc định"
            data-testid="theme-neutral-default"
            @click="setToken('neutral', '')"
          />
          <button
            v-for="[k, n] in neutralOptions"
            :key="k"
            type="button"
            class="h-7 w-7 rounded-full border border-slate-200 ring-offset-2"
            :class="theme.neutral === k ? 'ring-2 ring-indigo-500' : ''"
            :style="{ background: `linear-gradient(135deg, ${n.shades[100]}, ${n.shades[400]})` }"
            :title="n.label"
            :data-testid="`theme-neutral-${k}`"
            @click="setToken('neutral', k)"
          />
        </div>
      </div>
      <div class="flex items-center justify-between gap-2">
        <span class="text-[11px] font-bold text-slate-500">Màu nền trang</span>
        <div class="flex items-center gap-1.5">
          <input type="color" :value="bgValue" class="h-7 w-9 rounded border border-slate-200" title="Chọn màu nền" data-testid="theme-bg" @input="setToken('bg', ($event.target as HTMLInputElement).value)" />
          <button v-if="theme.bg" type="button" class="inline-flex items-center gap-1 text-[11px] font-semibold text-slate-500 hover:text-indigo-700" @click="setToken('bg', '')"><RotateCcw class="h-3 w-3" /> Trắng</button>
        </div>
      </div>
    </div>
  </div>
</template>
