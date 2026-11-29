<script setup lang="ts">
// Quản lý danh mục sản phẩm của một website: thêm / sửa / ẩn / xoá / xếp thứ tự, ảnh + mô tả, và chọn sản phẩm cho từng danh mục.
// Danh mục là dữ liệu "sống" như sản phẩm: mỗi thao tác lưu ngay (không qua bản nháp / xuất bản).
import { computed, ref, watch } from 'vue'
import { ChevronDown, ChevronUp, Eye, EyeOff, Loader2, Plus, Search, Trash2, X } from 'lucide-vue-next'
import { api } from '../../lib/api'
import { MAX_CATEGORIES, type AdminCategory } from '../../lib/categories'
import { safeImg } from '../../lib/safeUrl'
import { storePath } from '../../lib/storeHost'
import ImageField from './ImageField.vue'

const props = defineProps<{
  siteId: number | string
  siteSlug?: string
  products: { id: number; name: string; image_url: string; is_active: boolean }[]
  modelValue: AdminCategory[]
}>()
const emit = defineEmits<{ (e: 'update:modelValue', v: AdminCategory[]): void; (e: 'close'): void }>()

const base = computed(() => `/storefront/sites/${props.siteId}`)
const list = computed(() => props.modelValue)

const selectedId = ref<number | null>(null)
const selected = computed(() => list.value.find((c) => c.id === selectedId.value) || null)
const newName = ref('')
const busy = ref(false)
const errorMsg = ref('')
const okMsg = ref('')
const productSearch = ref('')

const form = ref({ name: '', slug: '', description: '', image_url: '', is_active: true })
const picked = ref<Set<number>>(new Set())

function fail(err: any, fallback: string) {
  errorMsg.value = err?.response?.data?.error || fallback
  okMsg.value = ''
}

function loadForm(c: AdminCategory | null) {
  if (!c) return
  form.value = { name: c.name, slug: c.slug, description: c.description || '', image_url: c.image_url || '', is_active: c.is_active }
  picked.value = new Set(c.product_ids)
  productSearch.value = ''
  errorMsg.value = ''
  okMsg.value = ''
}

function select(c: AdminCategory) {
  selectedId.value = c.id
  loadForm(c)
}

// Mở sẵn danh mục đầu tiên
watch(
  () => props.modelValue.length,
  () => {
    if (selectedId.value && !list.value.some((c) => c.id === selectedId.value)) selectedId.value = null
    if (!selectedId.value && list.value[0]) select(list.value[0])
  },
  { immediate: true }
)

const visibleProducts = computed(() => {
  const q = productSearch.value.trim().toLowerCase()
  return props.products.filter((p) => !q || p.name.toLowerCase().includes(q))
})

const detailsDirty = computed(() => {
  const c = selected.value
  if (!c) return false
  const f = form.value
  return f.name !== c.name || f.slug !== c.slug || f.description !== (c.description || '') || f.image_url !== (c.image_url || '') || f.is_active !== c.is_active
})
const productsDirty = computed(() => {
  const c = selected.value
  if (!c) return false
  return picked.value.size !== c.product_ids.length || c.product_ids.some((id) => !picked.value.has(id))
})

function replaceAll(cats: AdminCategory[]) {
  emit('update:modelValue', cats)
}

async function create() {
  const name = newName.value.trim()
  if (!name) return
  busy.value = true
  errorMsg.value = ''
  try {
    const { data } = await api.post<{ category: AdminCategory }>(`${base.value}/categories`, { name })
    replaceAll([...list.value, data.category])
    newName.value = ''
    select(data.category)
  } catch (err) {
    fail(err, 'Không tạo được danh mục.')
  } finally {
    busy.value = false
  }
}

async function saveDetails() {
  const c = selected.value
  if (!c) return
  if (!form.value.name.trim()) {
    errorMsg.value = 'Hãy nhập tên danh mục.'
    return
  }
  busy.value = true
  errorMsg.value = ''
  okMsg.value = ''
  try {
    const f = form.value
    const { data } = await api.patch<{ category: AdminCategory }>(`${base.value}/categories/${c.id}`, {
      name: f.name,
      slug: f.slug,
      description: f.description,
      image_url: f.image_url,
      is_active: f.is_active
    })
    replaceAll(list.value.map((x) => (x.id === c.id ? { ...x, ...data.category, product_ids: x.product_ids } : x)))
    loadForm(list.value.find((x) => x.id === c.id) || null)
    okMsg.value = 'Đã lưu danh mục.'
  } catch (err) {
    fail(err, 'Lưu danh mục thất bại.')
  } finally {
    busy.value = false
  }
}

async function saveProducts() {
  const c = selected.value
  if (!c) return
  busy.value = true
  errorMsg.value = ''
  okMsg.value = ''
  try {
    const { data } = await api.put<{ categories: AdminCategory[] }>(`${base.value}/categories/${c.id}/products`, { product_ids: [...picked.value] })
    replaceAll(data.categories)
    picked.value = new Set(data.categories.find((x) => x.id === c.id)?.product_ids || [])
    okMsg.value = 'Đã lưu sản phẩm của danh mục.'
  } catch (err) {
    fail(err, 'Lưu sản phẩm của danh mục thất bại.')
  } finally {
    busy.value = false
  }
}

async function remove(c: AdminCategory) {
  if (!window.confirm(`Xoá danh mục "${c.name}"? Sản phẩm trong danh mục không bị xoá.`)) return
  busy.value = true
  errorMsg.value = ''
  try {
    await api.delete(`${base.value}/categories/${c.id}`)
    replaceAll(list.value.filter((x) => x.id !== c.id))
  } catch (err) {
    fail(err, 'Xoá danh mục thất bại.')
  } finally {
    busy.value = false
  }
}

async function move(c: AdminCategory, dir: -1 | 1) {
  const ids = list.value.map((x) => x.id)
  const i = ids.indexOf(c.id)
  const j = i + dir
  if (i < 0 || j < 0 || j >= ids.length) return
  ;[ids[i], ids[j]] = [ids[j]!, ids[i]!]
  busy.value = true
  try {
    const { data } = await api.put<{ categories: AdminCategory[] }>(`${base.value}/categories/order`, { ids })
    replaceAll(data.categories)
  } catch (err) {
    fail(err, 'Lưu thứ tự danh mục thất bại.')
  } finally {
    busy.value = false
  }
}

function toggleProduct(id: number) {
  const s = new Set(picked.value)
  if (s.has(id)) s.delete(id)
  else s.add(id)
  picked.value = s
}

function pickAll(on: boolean) {
  picked.value = on ? new Set([...picked.value, ...visibleProducts.value.map((p) => p.id)]) : new Set([...picked.value].filter((id) => !visibleProducts.value.some((p) => p.id === id)))
}

function close() {
  if ((detailsDirty.value || productsDirty.value) && !window.confirm('Bạn có thay đổi chưa lưu. Đóng và bỏ các thay đổi?')) return
  emit('close')
}
</script>

<template>
  <div class="fixed inset-0 z-50 overflow-auto bg-black/40 p-4" @click.self="close" data-testid="category-manager">
    <div class="mx-auto my-4 w-full max-w-4xl rounded-2xl bg-white shadow-2xl">
      <div class="flex items-center justify-between rounded-t-2xl border-b border-slate-200 px-6 py-4">
        <div>
          <h2 class="text-lg font-extrabold text-slate-900">Danh mục sản phẩm</h2>
          <p class="text-xs text-slate-500">Mỗi danh mục có trang riêng trên website (/c/…). Sửa xong khách thấy ngay, không cần xuất bản.</p>
        </div>
        <button class="rounded-lg p-1.5 text-slate-400 hover:bg-slate-100" @click="close"><X class="h-5 w-5" /></button>
      </div>

      <div class="grid grid-cols-1 gap-0 md:grid-cols-[260px_1fr]">
        <!-- Danh sách -->
        <div class="space-y-3 border-b border-slate-200 p-4 md:border-b-0 md:border-r">
          <form class="flex gap-2" @submit.prevent="create">
            <input v-model="newName" maxlength="120" placeholder="Tên danh mục mới" class="min-w-0 flex-1 rounded-xl border border-slate-300 px-3 py-2 text-sm" data-testid="category-new-name" />
            <button type="submit" :disabled="busy || !newName.trim() || list.length >= MAX_CATEGORIES" class="inline-flex items-center rounded-xl bg-emerald-600 px-3 text-white hover:bg-emerald-700 disabled:opacity-50" title="Thêm danh mục" data-testid="category-add"><Plus class="h-4 w-4" /></button>
          </form>
          <p v-if="!list.length" class="rounded-xl bg-slate-50 px-3 py-6 text-center text-xs text-slate-500">Chưa có danh mục nào. Nhập tên rồi bấm dấu + để tạo.</p>
          <ul class="space-y-1.5">
            <li
              v-for="c in list"
              :key="c.id"
              class="flex cursor-pointer items-center gap-2 rounded-xl border px-2.5 py-2 text-sm transition"
              :class="c.id === selectedId ? 'border-emerald-500 bg-emerald-50' : 'border-slate-200 hover:bg-slate-50'"
              data-testid="category-row"
              @click="select(c)"
            >
              <div class="h-9 w-9 shrink-0 overflow-hidden rounded-lg bg-slate-100">
                <img v-if="safeImg(c.image_url)" :src="safeImg(c.image_url)" alt="" class="h-full w-full object-cover" />
              </div>
              <div class="min-w-0 flex-1">
                <div class="truncate font-bold" :class="c.is_active ? 'text-slate-800' : 'text-slate-400 line-through'">{{ c.name }}</div>
                <div class="text-[11px] text-slate-500">{{ c.product_ids.length }} sản phẩm</div>
              </div>
              <component :is="c.is_active ? Eye : EyeOff" class="h-3.5 w-3.5 shrink-0 text-slate-400" />
              <div class="flex shrink-0 flex-col">
                <button class="text-slate-400 hover:text-slate-800 disabled:opacity-30" :disabled="busy || list[0]?.id === c.id" title="Đưa lên" @click.stop="move(c, -1)"><ChevronUp class="h-3.5 w-3.5" /></button>
                <button class="text-slate-400 hover:text-slate-800 disabled:opacity-30" :disabled="busy || list[list.length - 1]?.id === c.id" title="Đưa xuống" @click.stop="move(c, 1)"><ChevronDown class="h-3.5 w-3.5" /></button>
              </div>
            </li>
          </ul>
        </div>

        <!-- Chi tiết -->
        <div class="space-y-5 p-5">
          <p v-if="!selected" class="py-16 text-center text-sm text-slate-500">Chọn một danh mục bên trái để chỉnh sửa.</p>
          <template v-else>
            <div class="space-y-3">
              <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <label class="space-y-1">
                  <span class="text-xs font-bold text-slate-600">Tên danh mục</span>
                  <input v-model="form.name" maxlength="120" class="w-full rounded-xl border border-slate-300 px-3 py-2 text-sm" data-testid="category-name" />
                </label>
                <label class="space-y-1">
                  <span class="text-xs font-bold text-slate-600">Đường dẫn</span>
                  <div class="flex items-center rounded-xl border border-slate-300 bg-white pl-3 text-sm text-slate-400">
                    /c/<input v-model="form.slug" maxlength="80" class="min-w-0 flex-1 rounded-r-xl px-1 py-2 text-slate-800 outline-none" data-testid="category-slug" />
                  </div>
                </label>
              </div>
              <label class="block space-y-1">
                <span class="text-xs font-bold text-slate-600">Mô tả (hiện ở đầu trang danh mục, và làm mô tả SEO)</span>
                <textarea v-model="form.description" rows="3" maxlength="2000" class="w-full rounded-xl border border-slate-300 px-3 py-2 text-sm" data-testid="category-desc" />
              </label>
              <ImageField v-model="form.image_url" :site-id="siteId" label="Ảnh danh mục (không bắt buộc)" />
              <label class="flex items-center gap-2 text-sm font-semibold text-slate-700">
                <input v-model="form.is_active" type="checkbox" class="h-4 w-4" /> Hiện trên website
              </label>
              <p v-if="siteSlug" class="text-[11px] text-slate-400">Liên kết khi nhập vào menu / nút: <code class="rounded bg-slate-100 px-1">category:{{ selected.id }}</code> (đổi đường dẫn không làm gãy liên kết) · Địa chỉ: {{ storePath(siteSlug, '/c/' + form.slug) }}</p>
              <div class="flex items-center gap-2">
                <button :disabled="busy || !detailsDirty" class="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-4 py-2 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-50" data-testid="category-save" @click="saveDetails">
                  <Loader2 v-if="busy" class="h-4 w-4 animate-spin" /> Lưu danh mục
                </button>
                <button :disabled="busy" class="inline-flex items-center gap-1 rounded-xl border border-rose-200 px-3 py-2 text-sm font-bold text-rose-600 hover:bg-rose-50" @click="remove(selected)"><Trash2 class="h-4 w-4" /> Xoá</button>
              </div>
            </div>

            <!-- Sản phẩm trong danh mục -->
            <div class="space-y-3 border-t border-slate-200 pt-4">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <h3 class="text-sm font-extrabold text-slate-800">Sản phẩm trong danh mục <span class="font-semibold text-slate-400">({{ picked.size }})</span></h3>
                <div class="flex items-center gap-2 text-xs font-bold">
                  <button class="text-emerald-700 hover:underline" @click="pickAll(true)">Chọn tất cả</button>
                  <button class="text-slate-500 hover:underline" @click="pickAll(false)">Bỏ chọn</button>
                </div>
              </div>
              <div v-if="products.length > 6" class="relative">
                <Search class="pointer-events-none absolute left-3 top-2.5 h-4 w-4 text-slate-400" />
                <input v-model="productSearch" class="w-full rounded-xl border border-slate-200 py-2 pl-9 pr-3 text-sm" placeholder="Tìm sản phẩm..." />
              </div>
              <p v-if="!products.length" class="rounded-xl bg-slate-50 px-3 py-4 text-center text-xs text-slate-500">Website chưa có sản phẩm nào.</p>
              <ul class="max-h-64 space-y-1 overflow-auto rounded-xl border border-slate-200 p-1.5">
                <li v-for="p in visibleProducts" :key="p.id">
                  <label class="flex cursor-pointer items-center gap-2.5 rounded-lg px-2 py-1.5 hover:bg-slate-50" data-testid="category-product">
                    <input type="checkbox" :checked="picked.has(p.id)" class="h-4 w-4" @change="toggleProduct(p.id)" />
                    <div class="h-8 w-8 shrink-0 overflow-hidden rounded-md bg-slate-100">
                      <img v-if="safeImg(p.image_url)" :src="safeImg(p.image_url)" alt="" referrerpolicy="no-referrer" class="h-full w-full object-cover" />
                    </div>
                    <span class="min-w-0 flex-1 truncate text-sm" :class="p.is_active ? 'text-slate-800' : 'text-slate-400'">{{ p.name }}</span>
                    <span v-if="!p.is_active" class="rounded-full bg-slate-100 px-2 py-0.5 text-[10px] font-bold text-slate-500">Đã ẩn</span>
                  </label>
                </li>
              </ul>
              <button :disabled="busy || !productsDirty" class="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-4 py-2 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-50" data-testid="category-save-products" @click="saveProducts">
                <Loader2 v-if="busy" class="h-4 w-4 animate-spin" /> Lưu sản phẩm của danh mục
              </button>
            </div>
          </template>
          <p v-if="errorMsg" class="rounded-xl bg-rose-50 px-3 py-2 text-sm font-semibold text-rose-600" data-testid="category-error">{{ errorMsg }}</p>
          <p v-if="okMsg" class="rounded-xl bg-emerald-50 px-3 py-2 text-sm font-semibold text-emerald-700">{{ okMsg }}</p>
        </div>
      </div>
    </div>
  </div>
</template>
