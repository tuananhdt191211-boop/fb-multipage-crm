<script setup lang="ts">
// Trang sản phẩm /s/:slug/p/:pid: bố cục do MẪU TRANG SẢN PHẨM của website quyết định (kéo thả trong trình chỉnh sửa).
// Website chưa có mẫu nào thì dùng bố cục dựng sẵn bên dưới (ảnh + thông tin + mô tả trong cột thông tin + sản phẩm liên quan) — như trước đây.
import { currentSlug, storePath } from '../lib/storeHost'
import { computed, onMounted, ref, watch } from 'vue'
import { track } from '../lib/analytics'
import { useRoute } from 'vue-router'
import { Loader2 } from 'lucide-vue-next'
import PublicShell from '../components/store/PublicShell.vue'
import StoreRenderer from '../components/store/StoreRenderer.vue'
import { loadPublicProductPage, loadPublicSite, localizeSite, type ProductTemplate } from '../lib/publicSite'
import { localizeBlocks, localizeProducts, t } from '../lib/i18n'
import { applyPublicSeo } from '../lib/seoHead'
import type { PublicProduct, PublicSiteData, StoreBlock } from '../types/store'

const route = useRoute()
const slug = computed(() => currentSlug(route.params.slug))
const rawSite = ref<PublicSiteData | null>(null)
const site = computed(() => (rawSite.value ? localizeSite(rawSite.value) : null))
const loading = ref(true)
const errorMsg = ref('')

// Chi tiết (mô tả đầy đủ, ảnh / video) lấy riêng; danh sách của trang chủ chỉ có bản tóm tắt
const detail = ref<PublicProduct | null>(null)
const template = ref<ProductTemplate | null>(null)
const product = computed<PublicProduct | null>(() => {
  const base = site.value?.products.find((p) => String(p.id) === String(route.params.pid)) || null
  if (!detail.value || (base && base.id !== detail.value.id)) return base
  const full = localizeProducts([detail.value])[0]!
  return base ? { ...base, ...full, name: full.name || base.name } : null
})

// Bố cục dựng sẵn khi website chưa có mẫu (giống trang cũ: mô tả nằm trong cột thông tin)
const DEFAULT_BLOCKS: StoreBlock[] = [
  {
    id: 'default-product-main',
    type: 'product_main',
    enabled: true,
    data: { show_breadcrumb: true, show_description: true, color_swatches: true, gallery_zoom: true, gallery_style: 'thumbs_bottom', trust_mode: 'default' }
  },
  { id: 'default-product-related', type: 'product_related', enabled: true, data: { count: 4 } }
]
const blocks = computed<StoreBlock[]>(() => {
  const list = template.value?.blocks.filter((b) => b.enabled !== false)
  return list?.length ? localizeBlocks(list) : DEFAULT_BLOCKS
})
const hideTop = computed(() => !!template.value?.settings.hide_header)
const hideBottom = computed(() => !!template.value?.settings.hide_footer)

function setTitle() {
  if (product.value && rawSite.value) document.title = `${product.value.name} – ${rawSite.value.site_title}`
}

async function load() {
  loading.value = true
  try {
    rawSite.value = await loadPublicSite({ slug: slug.value })
    await loadDetail()
    setTitle()
    void applyPublicSeo(rawSite.value.slug, '/p/' + String(route.params.pid))
  } catch (e: any) {
    errorMsg.value = e?.response?.data?.error || t('shop_not_found')
  } finally {
    loading.value = false
  }
}

async function loadDetail() {
  detail.value = null
  template.value = null
  try {
    const r = await loadPublicProductPage(slug.value, String(route.params.pid))
    detail.value = r.product
    template.value = r.template
  } catch {
    detail.value = null // vẫn xem được bản tóm tắt từ danh sách
  }
  // Thống kê: khách xem sản phẩm (chỉ khi sản phẩm có thật)
  if (product.value) track('product_view', { pid: product.value.id, l: detail.value?.name || product.value.name })
}

watch(
  () => route.params.pid,
  async () => {
    window.scrollTo({ top: 0 })
    await loadDetail()
    setTitle()
    if (rawSite.value) void applyPublicSeo(rawSite.value.slug, '/p/' + String(route.params.pid))
  }
)
onMounted(load)
</script>

<template>
  <div v-if="loading" class="flex min-h-screen items-center justify-center gap-2 text-sm text-slate-500"><Loader2 class="h-5 w-5 animate-spin" /> {{ t('loading') }}</div>
  <div v-else-if="!site" class="py-24 text-center text-sm font-semibold text-rose-600">{{ errorMsg }}</div>
  <PublicShell v-else :site="site" :hide-top="hideTop" :hide-bottom="hideBottom">
    <div v-if="!product" class="mx-auto max-w-6xl px-5 py-20 text-center sm:px-8">
      <p class="font-semibold text-slate-700">{{ t('product_missing') }}</p>
      <router-link :to="storePath(site.slug)" class="mt-4 inline-block rounded-full px-5 py-2.5 text-sm font-bold text-white" :style="{ backgroundColor: site.primary_color }">{{ t('back_home') }}</router-link>
    </div>
    <StoreRenderer
      v-else
      :site-title="site.site_title"
      :primary-color="site.primary_color"
      :theme="site.theme"
      :logo-url="site.logo_url"
      :blocks="blocks"
      :products="site.products"
      :site-slug="site.slug"
      :product="product"
      :raw-product="detail"
    />
  </PublicShell>
</template>
