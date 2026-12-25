<script setup lang="ts">
// Nhập nhiều sản phẩm từ link Google Sheet, file Excel hoặc CSV: (1) máy chủ đọc và báo sẽ tạo / cập nhật gì, CHƯA lưu; (2) xem rồi mới bấm nhập.
import { computed, ref } from 'vue'
import { AlertTriangle, CheckCircle2, Download, FileSpreadsheet, Link2, Loader2, Upload, X } from 'lucide-vue-next'
import { adminMoney } from '../../lib/uiI18n'
import { safeImg } from '../../lib/safeUrl'
import { downloadExcel, importProductSheet, previewProductSheet, type SheetImportResult, type SheetItem, type SheetPreview } from '../../lib/sheetIo'

const props = defineProps<{ siteId: number | string }>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'done'): void }>()

const tab = ref<'link' | 'file'>('link')
const url = ref('')
const file = ref<File | null>(null)
const dragging = ref(false)
const loading = ref(false)
const saving = ref(false)
const error = ref('')
const sheets = ref<string[]>([])
const sheet = ref('')
const preview = ref<SheetPreview | null>(null)
const result = ref<SheetImportResult | null>(null)
const updateExisting = ref(true)
const publishNew = ref(false)

const items = computed(() => preview.value?.plan.items || [])
const count = (a: SheetItem['action']) => items.value.filter((i) => i.action === a).length
const nCreate = computed(() => count('create'))
const nUpdate = computed(() => count('update'))
const nError = computed(() => count('error'))
const nSave = computed(() => nCreate.value + (updateExisting.value ? nUpdate.value : 0))
// Dòng lỗi lên đầu để thấy ngay
const sorted = computed(() => [...items.value].sort((a, b) => Number(b.action === 'error') - Number(a.action === 'error')))

function apiError(e: any, fallback: string) {
  return e?.response?.data?.error || fallback
}

async function read(pickSheet = '') {
  if (tab.value === 'link' ? !url.value.trim() : !file.value) {
    error.value = tab.value === 'link' ? 'Hãy dán link Google Sheet.' : 'Hãy chọn file Excel hoặc CSV.'
    return
  }
  loading.value = true
  error.value = ''
  try {
    preview.value = await previewProductSheet(props.siteId, tab.value === 'link' ? { url: url.value.trim() } : { file: file.value, sheet: pickSheet })
    sheets.value = preview.value.sheets
    sheet.value = preview.value.sheet
  } catch (e: any) {
    preview.value = null
    sheets.value = e?.response?.data?.sheets || []
    sheet.value = e?.response?.data?.sheet || ''
    error.value = apiError(e, 'Không đọc được bảng tính, vui lòng thử lại.')
  } finally {
    loading.value = false
  }
}

function pick(f?: File | null) {
  if (!f) return
  file.value = f
  sheets.value = []
  void read()
}

function back() {
  preview.value = null
  error.value = ''
  sheets.value = []
}

async function save() {
  if (!preview.value) return
  saving.value = true
  error.value = ''
  try {
    result.value = await importProductSheet(props.siteId, preview.value.rows, updateExisting.value, publishNew.value)
    emit('done')
  } catch (e) {
    error.value = apiError(e, 'Nhập sản phẩm thất bại, vui lòng thử lại.')
  } finally {
    saving.value = false
  }
}

async function template() {
  try {
    await downloadExcel(`/storefront/sites/${props.siteId}/products/export`, 'Mẫu nhập sản phẩm', { template: 1 })
  } catch (e: any) {
    error.value = e.message
  }
}

const stockText = (n: number) => (n < 0 ? 'Không giới hạn' : String(n))
</script>

<template>
  <div class="fixed inset-0 z-[60] flex items-start justify-center overflow-auto bg-black/50 p-4" @click.self="!saving && emit('close')">
    <div class="my-6 w-full max-w-4xl rounded-2xl bg-white shadow-2xl">
      <div class="flex items-center justify-between border-b border-slate-100 px-6 py-4">
        <div>
          <h2 class="text-base font-extrabold">Nhập sản phẩm từ Google Sheet / Excel</h2>
          <p class="text-xs text-slate-500">Bạn xem trước sẽ thêm và sửa những gì rồi mới lưu.</p>
        </div>
        <button type="button" class="rounded-lg p-1.5 hover:bg-slate-100" :disabled="saving" @click="emit('close')"><X class="h-4 w-4" /></button>
      </div>

      <p v-if="error" class="mx-6 mt-4 rounded-xl bg-rose-50 px-4 py-2 text-sm font-semibold text-rose-700" data-testid="sheet-error">{{ error }}</p>

      <!-- Xong -->
      <div v-if="result" class="space-y-4 p-6">
        <div class="flex items-center gap-3 rounded-xl bg-emerald-50 px-4 py-3 text-emerald-800">
          <CheckCircle2 class="h-6 w-6 shrink-0" />
          <p class="text-sm font-bold" data-testid="sheet-result">Đã thêm {{ result.created }} sản phẩm mới và cập nhật {{ result.updated }} sản phẩm.</p>
        </div>
        <p v-if="result.created && !publishNew" class="text-sm text-slate-600">Sản phẩm mới đang ở trạng thái Ẩn (trừ khi bảng ghi "Đang bán"). Bạn xem lại rồi bật bán trong danh sách.</p>
        <div v-if="result.failed.length" class="space-y-1 rounded-xl bg-amber-50 p-3 text-xs text-amber-900">
          <p class="font-bold">{{ result.failed.length }} sản phẩm chưa nhập được:</p>
          <p v-for="f in result.failed" :key="f.line" data-i18n="skip">{{ f.name }}<template v-if="!f.error.startsWith('Dòng')"> (dòng {{ f.line }})</template>: {{ f.error }}</p>
        </div>
        <div class="flex justify-end">
          <button type="button" class="rounded-xl bg-emerald-600 px-5 py-2 text-sm font-bold text-white hover:bg-emerald-700" @click="emit('close')">Xong</button>
        </div>
      </div>

      <!-- Bước 1: chọn nguồn -->
      <div v-else-if="!preview" class="space-y-4 p-6">
        <div class="inline-flex rounded-xl bg-slate-100 p-1 text-xs font-bold">
          <button type="button" class="inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5" :class="tab === 'link' ? 'bg-white text-emerald-700 shadow-sm' : 'text-slate-500'" @click="tab = 'link'">
            <Link2 class="h-3.5 w-3.5" /> Link Google Sheet
          </button>
          <button type="button" class="inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5" :class="tab === 'file' ? 'bg-white text-emerald-700 shadow-sm' : 'text-slate-500'" data-testid="sheet-tab-file" @click="tab = 'file'">
            <FileSpreadsheet class="h-3.5 w-3.5" /> File Excel / CSV
          </button>
        </div>

        <div v-if="tab === 'link'" class="space-y-2">
          <div class="flex flex-col gap-2 sm:flex-row">
            <input v-model="url" class="min-w-0 flex-1 rounded-xl border border-slate-200 px-3 py-2.5 text-sm" placeholder="https://docs.google.com/spreadsheets/d/..." data-testid="sheet-url" @keydown.enter="read()" />
            <button type="button" class="inline-flex items-center justify-center gap-2 rounded-xl bg-emerald-600 px-5 py-2 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-60" :disabled="loading" @click="read()">
              <Loader2 v-if="loading" class="h-4 w-4 animate-spin" /> Đọc sheet
            </button>
          </div>
          <p class="rounded-lg bg-slate-50 px-3 py-2 text-xs leading-relaxed text-slate-500">
            Trong Google Sheet bấm Chia sẻ, chọn "Bất kỳ ai có đường liên kết" (Người xem), mở đúng trang tính cần nhập rồi sao chép link trên thanh địa chỉ. Nhập xong bạn có thể tắt chia sẻ.
          </p>
        </div>

        <div v-else>
          <label
            class="flex cursor-pointer flex-col items-center gap-2 rounded-2xl border-2 border-dashed px-4 py-10 text-center text-sm"
            :class="dragging ? 'border-emerald-500 bg-emerald-50' : 'border-slate-200 hover:bg-slate-50'"
            @dragover.prevent="dragging = true"
            @dragleave="dragging = false"
            @drop.prevent="dragging = false; pick($event.dataTransfer?.files?.[0])"
          >
            <Loader2 v-if="loading" class="h-8 w-8 animate-spin text-emerald-600" />
            <Upload v-else class="h-8 w-8 text-slate-400" />
            <span class="font-bold text-slate-700">Bấm để chọn hoặc kéo thả file vào đây</span>
            <span class="text-xs text-slate-500">.xlsx hoặc .csv, tối đa 8 MB</span>
            <span v-if="file" class="text-xs font-semibold text-emerald-700" data-i18n="skip">{{ file.name }}</span>
            <input type="file" class="hidden" accept=".xlsx,.xlsm,.csv,.tsv,.txt" data-testid="sheet-file" @change="pick(($event.target as HTMLInputElement).files?.[0]); ($event.target as HTMLInputElement).value = ''" />
          </label>
        </div>

        <label v-if="sheets.length > 1" class="flex items-center gap-2 text-sm font-semibold">
          <span>Trang tính</span>
          <select v-model="sheet" class="rounded-lg border border-slate-200 px-2 py-1.5 text-sm" data-i18n="skip" @change="read(sheet)"><option v-for="s in sheets" :key="s" :value="s">{{ s }}</option></select>
        </label>

        <div class="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-200 px-4 py-3">
          <p class="min-w-0 flex-1 text-xs leading-relaxed text-slate-600">
            Bảng cần có dòng tiêu đề với ít nhất cột Tên sản phẩm và Giá bán. Các cột khác: SKU, Giá gốc, Giá nhập, Tồn kho, Màu, Size, Danh mục, Link ảnh, Mô tả, Thẻ, Trạng thái. Mỗi màu / size ghi một dòng.
          </p>
          <button type="button" class="inline-flex items-center gap-1.5 rounded-xl border border-emerald-200 px-3 py-2 text-xs font-bold text-emerald-700 hover:bg-emerald-50" @click="template"><Download class="h-3.5 w-3.5" /> Tải file mẫu</button>
        </div>
      </div>

      <!-- Bước 2: xem trước -->
      <div v-else class="space-y-4 p-6">
        <div class="flex flex-wrap items-center gap-2 text-xs font-bold" data-testid="sheet-summary">
          <span class="rounded-full bg-emerald-50 px-3 py-1 text-emerald-700">{{ nCreate }} sản phẩm mới</span>
          <span class="rounded-full bg-sky-50 px-3 py-1 text-sky-700">{{ nUpdate }} sản phẩm đã có</span>
          <span v-if="nError" class="rounded-full bg-rose-50 px-3 py-1 text-rose-700">{{ nError }} sản phẩm lỗi, sẽ bỏ qua</span>
          <select v-if="sheets.length > 1" v-model="sheet" class="ml-auto rounded-lg border border-slate-200 px-2 py-1.5" title="Trang tính" data-i18n="skip" @change="read(sheet)"><option v-for="s in sheets" :key="s" :value="s">{{ s }}</option></select>
        </div>

        <p v-if="preview.truncated" class="flex items-center gap-2 rounded-xl bg-amber-50 px-3 py-2 text-xs font-semibold text-amber-800"><AlertTriangle class="h-4 w-4 shrink-0" /> Bảng quá dài nên chỉ đọc {{ preview.max_rows }} dòng đầu tiên.</p>
        <div v-if="preview.plan.unused_columns.length" class="rounded-xl bg-slate-50 px-3 py-2 text-xs text-slate-600">
          <span class="font-bold">Cột không dùng:</span> <span data-i18n="skip">{{ preview.plan.unused_columns.join(', ') }}</span>
        </div>
        <div v-if="preview.plan.new_categories.length" class="rounded-xl bg-slate-50 px-3 py-2 text-xs text-slate-600">
          <span class="font-bold">Danh mục sẽ tạo mới:</span> <span data-i18n="skip">{{ preview.plan.new_categories.join(', ') }}</span>
        </div>

        <div class="max-h-[45vh] overflow-auto rounded-xl border border-slate-200">
          <table class="w-full min-w-[640px] text-sm">
            <thead class="sticky top-0 bg-slate-50 text-left text-xs font-bold text-slate-500">
              <tr>
                <th class="px-3 py-2">Dòng</th>
                <th class="px-3 py-2">Sản phẩm</th>
                <th class="px-3 py-2 text-right">Giá bán</th>
                <th class="px-3 py-2 text-right">Tồn kho</th>
                <th class="px-3 py-2">Kết quả</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-slate-100">
              <tr v-for="it in sorted" :key="it.line" :class="{ 'bg-rose-50/50': it.action === 'error', 'opacity-50': it.action === 'update' && !updateExisting }" data-testid="sheet-row">
                <td class="px-3 py-2 align-top text-xs text-slate-400">{{ it.line }}</td>
                <td class="px-3 py-2 align-top">
                  <div class="flex items-start gap-2">
                    <img v-if="it.image_url" :src="safeImg(it.image_url)" alt="" loading="lazy" referrerpolicy="no-referrer" class="h-9 w-9 shrink-0 rounded-lg object-cover" />
                    <div class="min-w-0" data-i18n="skip">
                      <div class="font-semibold">{{ it.name || '-' }}</div>
                      <div v-if="it.sku" class="text-xs text-slate-500">{{ it.sku }}</div>
                      <div v-for="(n, i) in it.notes" :key="i" class="text-xs text-amber-700">{{ n }}</div>
                    </div>
                  </div>
                </td>
                <td class="whitespace-nowrap px-3 py-2 text-right align-top font-semibold">{{ it.action === 'error' ? '' : adminMoney(it.price) }}</td>
                <td class="px-3 py-2 text-right align-top">
                  <template v-if="it.action !== 'error'">
                    <div>{{ stockText(it.stock) }}</div>
                    <div v-if="it.variants" class="text-xs text-slate-500">{{ it.variants }} phân loại</div>
                  </template>
                </td>
                <td class="px-3 py-2 align-top text-xs font-bold">
                  <span v-if="it.action === 'create'" class="text-emerald-700">Thêm mới</span>
                  <span v-else-if="it.action === 'update'" class="text-sky-700">{{ updateExisting ? 'Cập nhật' : 'Bỏ qua' }}</span>
                  <span v-else class="font-semibold text-rose-700">{{ it.error }}</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <div class="space-y-2">
          <label v-if="nUpdate" class="flex items-start gap-2 text-sm">
            <input v-model="updateExisting" type="checkbox" class="mt-1" data-testid="sheet-update" />
            <span><span class="font-semibold">Cập nhật sản phẩm đã có</span><span class="block text-xs text-slate-500">Khớp theo mã hệ thống, SKU hoặc tên. Ô để trống thì giữ nguyên dữ liệu cũ.</span></span>
          </label>
          <label v-if="nCreate" class="flex items-start gap-2 text-sm">
            <input v-model="publishNew" type="checkbox" class="mt-1" />
            <span><span class="font-semibold">Hiện sản phẩm mới trên website ngay</span><span class="block text-xs text-slate-500">Không chọn thì sản phẩm mới ở trạng thái Ẩn, trừ khi bảng có cột Trạng thái.</span></span>
          </label>
        </div>

        <div class="flex flex-wrap justify-between gap-2 border-t border-slate-100 pt-4">
          <button type="button" class="rounded-xl border border-slate-200 px-4 py-2 text-sm font-bold text-slate-600 hover:bg-slate-50" :disabled="saving" @click="back">Chọn bảng khác</button>
          <button type="button" class="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-5 py-2 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-60" :disabled="saving || loading || !nSave" data-testid="sheet-save" @click="save">
            <Loader2 v-if="saving" class="h-4 w-4 animate-spin" /> Nhập {{ nSave }} sản phẩm
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
