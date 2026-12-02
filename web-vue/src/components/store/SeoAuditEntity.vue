<script setup lang="ts">
// Một trang / sản phẩm / danh mục trong báo cáo kiểm tra SEO: điểm, kết quả từng mục và ô sửa nhanh tiêu đề + mô tả (có AI viết giúp).
//  - Trang: lưu vào BẢN NHÁP (chưa tới khách cho đến khi bấm Xuất bản trong trình chỉnh sửa).
//  - Sản phẩm: dữ liệu sống, lưu xong khách thấy ngay.
import { computed, ref, watch } from 'vue'
import { ChevronDown, ExternalLink, Loader2, Pencil, Sparkles } from 'lucide-vue-next'
import { api } from '../../lib/api'
import { DESC_MAX, htmlToPlain, scoreBg, seoAuditApi, STATUS_RANK, TITLE_MAX, type AuditEntity } from '../../lib/seoAudit'
import SeoCheckRow from './SeoCheckRow.vue'

const props = defineProps<{
  entity: AuditEntity
  siteId: number | string
  open: boolean
  showPassed: boolean
  editable: boolean // sửa nhanh được không (trang chỉ sửa được khi đang xem bản nháp)
  highlight?: string // "id:v" của vấn đề đang lọc
}>()
const emit = defineEmits<{ (e: 'toggle'): void; (e: 'saved', msg: string): void }>()

const title = ref(props.entity.seo_title)
const desc = ref(props.entity.seo_description)
watch(
  () => [props.entity.seo_title, props.entity.seo_description],
  ([t, d]) => {
    title.value = t
    desc.value = d
  }
)

const dirty = computed(() => title.value !== props.entity.seo_title || desc.value !== props.entity.seo_description)
const canEdit = computed(() => props.editable && (props.entity.kind === 'page' || props.entity.kind === 'product'))
const issues = computed(() => props.entity.checks.filter((c) => c.status === 'error' || c.status === 'warn'))
const errors = computed(() => props.entity.checks.filter((c) => c.status === 'error').length)
const warns = computed(() => props.entity.checks.filter((c) => c.status === 'warn').length)
const shown = computed(() =>
  [...props.entity.checks].filter((c) => props.showPassed || c.status !== 'pass').sort((a, b) => STATUS_RANK[b.status] - STATUS_RANK[a.status])
)
const previewTitle = computed(() => title.value.trim() || props.entity.eff_title)
const previewDesc = computed(() => desc.value.trim() || props.entity.eff_description)
const counter = (n: number, max: number) => (n === 0 ? 'text-slate-400' : n > max ? 'text-amber-600' : 'text-emerald-600')

const editorHref = computed(() => ({ name: 'site-edit', params: { id: props.siteId }, query: props.entity.kind === 'page' ? { pg: String(props.entity.id), tab: 'seo' } : {} }))

const saving = ref(false)
const err = ref('')
async function save() {
  if (saving.value || !dirty.value) return
  saving.value = true
  err.value = ''
  try {
    const body = { seo_title: title.value.trim(), seo_description: desc.value.trim() }
    if (props.entity.kind === 'page') await seoAuditApi.savePage(props.siteId, props.entity.id, body)
    else await seoAuditApi.saveProduct(props.siteId, props.entity.id, body)
    emit('saved', props.entity.kind === 'page' ? 'Đã lưu vào bản nháp. Nhớ bấm Xuất bản trong trình chỉnh sửa để khách thấy thay đổi.' : 'Đã lưu. Thay đổi hiện trên web ngay, không cần Xuất bản.')
  } catch (e: any) {
    err.value = e?.response?.data?.error || 'Không lưu được. Hãy thử lại.'
  } finally {
    saving.value = false
  }
}

// Cho trang chủ đang bị ẩn khỏi Google: bỏ ẩn
async function unhideHome() {
  if (saving.value) return
  saving.value = true
  err.value = ''
  try {
    await seoAuditApi.savePage(props.siteId, props.entity.id, { noindex: false })
    emit('saved', 'Đã bỏ ẩn trang chủ trong bản nháp. Nhớ bấm Xuất bản để khách thấy thay đổi.')
  } catch (e: any) {
    err.value = e?.response?.data?.error || 'Không lưu được. Hãy thử lại.'
  } finally {
    saving.value = false
  }
}

const aiBusy = ref(false)
const aiNote = ref('')
async function suggest() {
  if (aiBusy.value) return
  aiBusy.value = true
  aiNote.value = ''
  err.value = ''
  try {
    let content = props.entity.excerpt || ''
    if (props.entity.kind === 'product') {
      const { data } = await api.get<{ product: { description?: string } }>(`/storefront/sites/${props.siteId}/products/${props.entity.id}`)
      content = htmlToPlain(data.product?.description || '')
    }
    if (!content.trim()) {
      err.value = 'Chưa có nội dung để AI dựa vào. Hãy thêm nội dung trước.'
      return
    }
    const { data } = await api.post<{ title: string; description: string }>(
      `/storefront/sites/${props.siteId}/seo/suggest`,
      { title: props.entity.name, content: content.slice(0, 6000), is_home: !!props.entity.home },
      { timeout: 120000 }
    )
    if (data.title) title.value = data.title
    if (data.description) desc.value = data.description
    aiNote.value = 'AI đã viết xong. Hãy đọc lại (đặc biệt giá và cam kết) rồi bấm Lưu.'
  } catch (e: any) {
    err.value = e?.response?.data?.error || 'AI chưa trả lời được. Hãy thử lại.'
  } finally {
    aiBusy.value = false
  }
}

const inp = 'w-full rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-sm focus:border-indigo-500 focus:outline-none'
const kindKey = computed(() => `${props.entity.kind}-${props.entity.id}`)
</script>

<template>
  <li class="overflow-hidden rounded-2xl border border-slate-200 bg-white" :data-testid="`audit-entity-${kindKey}`" :data-kind="entity.kind" :data-name="entity.name">
    <button type="button" class="flex w-full items-center gap-3 px-4 py-3 text-left hover:bg-slate-50" :aria-expanded="open" data-testid="audit-entity-toggle" @click="emit('toggle')">
      <span class="flex h-9 w-9 shrink-0 items-center justify-center rounded-full text-xs font-extrabold text-white" :class="scoreBg(entity.score)" data-testid="audit-entity-score">{{ entity.score }}</span>
      <span class="min-w-0 flex-1">
        <span class="block truncate text-sm font-bold text-slate-900" data-i18n="skip">{{ entity.name }}</span>
        <span class="block truncate font-mono text-[11px] text-slate-400" data-i18n="skip">{{ entity.path }}</span>
      </span>
      <span v-if="!entity.indexable" class="shrink-0 rounded-full bg-slate-100 px-2 py-0.5 text-[10px] font-bold text-slate-500">Ẩn khỏi Google</span>
      <span v-if="errors" class="shrink-0 rounded-full bg-rose-50 px-2 py-0.5 text-[10px] font-extrabold text-rose-600">{{ errors }} lỗi</span>
      <span v-if="warns" class="shrink-0 rounded-full bg-amber-50 px-2 py-0.5 text-[10px] font-extrabold text-amber-700">{{ warns }} cảnh báo</span>
      <span v-if="!issues.length" class="shrink-0 rounded-full bg-emerald-50 px-2 py-0.5 text-[10px] font-extrabold text-emerald-700">Tốt</span>
      <ChevronDown class="h-4 w-4 shrink-0 text-slate-400 transition" :class="open ? 'rotate-180' : ''" />
    </button>

    <div v-if="open" class="space-y-4 border-t border-slate-100 px-4 py-4">
      <!-- Xem trước kết quả Google -->
      <div v-if="entity.kind !== 'category' || entity.eff_title" class="space-y-0.5 rounded-xl border border-slate-200 bg-slate-50/60 p-3" data-testid="audit-serp">
        <div class="truncate font-mono text-[11px] text-emerald-700" data-i18n="skip">{{ entity.path }}</div>
        <div class="line-clamp-2 text-[15px] font-medium leading-snug text-blue-700" data-i18n="skip">{{ previewTitle }}</div>
        <div class="line-clamp-3 text-xs leading-relaxed text-slate-600" data-i18n="skip">{{ previewDesc || 'Chưa có mô tả — Google sẽ tự chọn một đoạn chữ trong trang.' }}</div>
      </div>

      <ul class="divide-y divide-slate-100">
        <SeoCheckRow v-for="c in shown" :key="c.id" :check="c" :class="highlight === `${c.id}:${c.v}` ? 'rounded-lg bg-amber-50/70 px-2' : ''">
          <button
            v-if="entity.kind === 'page' && entity.home && c.id === 'noindex' && c.v === 'home' && editable"
            type="button"
            class="mt-1 rounded-lg bg-indigo-600 px-2.5 py-1 text-[11px] font-bold text-white hover:bg-indigo-700 disabled:opacity-50"
            :disabled="saving"
            data-testid="audit-unhide-home"
            @click="unhideHome"
          >Cho Google thấy trang chủ</button>
        </SeoCheckRow>
        <li v-if="!shown.length" class="py-2 text-xs text-slate-400">Mọi mục đều đạt.</li>
      </ul>

      <!-- Sửa nhanh -->
      <div v-if="canEdit" class="space-y-3 rounded-xl border border-indigo-100 bg-indigo-50/40 p-3" data-testid="audit-editor">
        <div class="flex items-center justify-between gap-2">
          <span class="inline-flex items-center gap-1.5 text-xs font-extrabold text-indigo-900"><Pencil class="h-3.5 w-3.5" /> Sửa nhanh tiêu đề và mô tả</span>
          <button type="button" class="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-2.5 py-1.5 text-[11px] font-bold text-white hover:bg-indigo-700 disabled:opacity-50" :disabled="aiBusy" data-testid="audit-ai" @click="suggest">
            <Loader2 v-if="aiBusy" class="h-3.5 w-3.5 animate-spin" /><Sparkles v-else class="h-3.5 w-3.5" /> AI viết giúp
          </button>
        </div>
        <label class="block space-y-1">
          <span class="flex items-center justify-between text-[11px] font-bold text-slate-600">
            <span>Tiêu đề SEO</span>
            <span :class="counter([...title].length, TITLE_MAX)">{{ [...title].length }}/{{ TITLE_MAX }}</span>
          </span>
          <input v-model="title" maxlength="160" :placeholder="entity.eff_title" :class="inp" data-testid="audit-title" />
        </label>
        <label class="block space-y-1">
          <span class="flex items-center justify-between text-[11px] font-bold text-slate-600">
            <span>Mô tả SEO</span>
            <span :class="counter([...desc].length, DESC_MAX)">{{ [...desc].length }}/{{ DESC_MAX }}</span>
          </span>
          <textarea v-model="desc" rows="3" maxlength="320" placeholder="1–2 câu tóm tắt, có từ khoá chính, kết thúc bằng lời mời hành động" :class="inp" data-testid="audit-desc" />
        </label>
        <div class="flex flex-wrap items-center gap-2">
          <button type="button" class="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 px-3 py-1.5 text-xs font-bold text-white hover:bg-emerald-700 disabled:opacity-40" :disabled="!dirty || saving" data-testid="audit-save" @click="save">
            <Loader2 v-if="saving" class="h-3.5 w-3.5 animate-spin" /> Lưu
          </button>
          <span v-if="entity.kind === 'page'" class="text-[11px] text-slate-500">Lưu vào bản nháp — bấm Xuất bản trong trình chỉnh sửa để khách thấy.</span>
          <span v-else class="text-[11px] text-slate-500">Sản phẩm là dữ liệu sống: lưu xong khách thấy ngay.</span>
        </div>
        <p v-if="aiNote" class="text-[11px] font-semibold text-indigo-700" data-testid="audit-ai-note">{{ aiNote }}</p>
        <p v-if="err" class="text-[11px] font-semibold text-rose-600" data-testid="audit-error">{{ err }}</p>
      </div>
      <p v-else-if="entity.kind === 'page' && !editable" class="text-[11px] text-slate-400">Đang xem bản đã xuất bản. Chuyển sang “Bản nháp” để sửa nhanh.</p>

      <div class="flex flex-wrap gap-2">
        <RouterLink v-if="entity.kind === 'page'" :to="editorHref" class="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 px-2.5 py-1.5 text-[11px] font-bold text-slate-700 hover:bg-slate-50" data-testid="audit-open-editor">
          <ExternalLink class="h-3.5 w-3.5" /> Mở trang trong trình chỉnh sửa
        </RouterLink>
        <RouterLink v-if="entity.kind !== 'page'" :to="{ name: 'site-products', params: { id: siteId } }" class="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 px-2.5 py-1.5 text-[11px] font-bold text-slate-700 hover:bg-slate-50">
          <ExternalLink class="h-3.5 w-3.5" /> {{ entity.kind === 'category' ? 'Quản lý danh mục' : 'Mở trang sản phẩm' }}
        </RouterLink>
      </div>
    </div>
  </li>
</template>
