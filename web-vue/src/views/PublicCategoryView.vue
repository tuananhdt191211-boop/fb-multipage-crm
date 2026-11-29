<script setup lang="ts">
// Trang danh mục — /s/:slug/c/:cat (tên miền riêng: /c/:cat). Lọc từ danh sách sản phẩm đã tải ở trang chủ (mỗi sản phẩm mang category_ids).
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ChevronRight, Loader2 } from 'lucide-vue-next'
import PublicShell from '../components/store/PublicShell.vue'
import ProductGrid from '../components/store/ProductGrid.vue'
import { currentSlug, storePath } from '../lib/storeHost'
import { loadPublicSite, localizeSite } from '../lib/publicSite'
import { applyPublicSeo } from '../lib/seoHead'
import { sortProducts } from '../lib/categories'
import { CATEGORY_SORTS, type CategorySort } from '../lib/shopPages'
import { t } from '../lib/i18n'
import { useCart } from '../lib/cart'
import { safeImg } from '../lib/safeUrl'
import type { PublicSiteData } from '../types/store'

const route = useRoute()
const slug = computed(() => currentSlug(route.params.slug))
const catSlug = computed(() => String(route.params.cat || '').toLowerCase())
const rawSite = ref<PublicSiteData | null>(null)
const site = computed(() => (rawSite.value ? localizeSite(rawSite.value) : null))
const loading = ref(true)
const errorMsg = ref('')
const sort = ref<CategorySort>('manual')

const category = computed(() => site.value?.categories.find((c) => c.slug === catSlug.value) || null)
const products = computed(() => {
  const c = category.value
  if (!c || !site.value) return []
  return sortProducts(site.value.products.filter((p) => (p.category_ids || []).includes(c.id)), sort.value)
})
const accent = computed(() => site.value?.primary_color || '#059669')
const sortLabel: Record<CategorySort, 'sort_manual' | 'sort_newest' | 'sort_price_asc' | 'sort_price_desc'> = {
  manual: 'sort_manual',
  newest: 'sort_newest',
  price_asc: 'sort_price_asc',
  price_desc: 'sort_price_desc'
}

async function load() {
  loading.value = true
  errorMsg.value = ''
  try {
    rawSite.value = await loadPublicSite({ slug: slug.value })
    sort.value = rawSite.value.shop.category.default_sort
    useCart(rawSite.value.slug).syncWith(rawSite.value.products)
    const c = category.value
    document.title = `${c ? c.name : t('category_not_found')} – ${rawSite.value.site_title}`
    void applyPublicSeo(rawSite.value.slug, '/c/' + catSlug.value) // không có danh mục / đang ẩn: máy chủ trả noindex
    window.scrollTo({ top: 0 })
  } catch (e: any) {
    errorMsg.value = e?.response?.data?.error || t('shop_not_found')
  } finally {
    loading.value = false
  }
}

watch(() => [route.params.slug, route.params.cat], load, { immediate: true })
</script>

<template>
  <div v-if="loading" class="flex min-h-screen items-center justify-center gap-2 text-sm text-slate-500"><Loader2 class="h-5 w-5 animate-spin" /> {{ t('loading') }}</div>
  <div v-else-if="!site" class="py-24 text-center text-sm font-semibold text-rose-600">{{ errorMsg }}</div>
  <PublicShell v-else :site="site">
    <div v-if="!category" class="mx-auto max-w-2xl px-6 py-24 text-center" data-testid="category-missing">
      <p class="font-semibold text-slate-700">{{ t('category_not_found') }}</p>
      <router-link :to="storePath(site.slug)" class="mt-4 inline-block rounded-full px-5 py-2.5 text-sm font-bold text-white" :style="{ backgroundColor: accent }">{{ t('back_home') }}</router-link>
    </div>

    <div v-else class="mx-auto max-w-6xl px-5 py-8 sm:px-8 sm:py-12" data-testid="category-page">
      <!-- Đường dẫn -->
      <nav class="mb-5 flex flex-wrap items-center gap-1 text-xs text-slate-500" aria-label="breadcrumb">
        <router-link :to="storePath(site.slug)" class="hover:underline">{{ t('home') }}</router-link>
        <ChevronRight class="h-3 w-3" />
        <span>{{ t('categories') }}</span>
        <ChevronRight class="h-3 w-3" />
        <span class="font-semibold text-slate-700">{{ category.name }}</span>
      </nav>

      <!-- Đầu trang danh mục -->
      <header class="mb-8 overflow-hidden rounded-3xl" :class="safeImg(category.image_url) ? 'relative min-h-[11rem] sm:min-h-[14rem]' : 'bg-slate-50 p-6 sm:p-8'">
        <template v-if="safeImg(category.image_url)">
          <img :src="safeImg(category.image_url)" :alt="category.name" class="absolute inset-0 h-full w-full object-cover" />
          <div class="absolute inset-0 bg-gradient-to-t from-black/70 via-black/20 to-transparent" />
        </template>
        <div class="space-y-2" :class="safeImg(category.image_url) ? 'relative flex min-h-[11rem] flex-col justify-end p-6 text-white sm:min-h-[14rem] sm:p-8' : ''">
          <h1 class="text-2xl font-extrabold tracking-tight sm:text-4xl" :class="safeImg(category.image_url) ? '' : 'text-slate-900'" data-testid="category-title">{{ category.name }}</h1>
          <p v-if="category.description" class="max-w-3xl whitespace-pre-line text-sm leading-relaxed sm:text-base" :class="safeImg(category.image_url) ? 'text-white/90' : 'text-slate-600'">{{ category.description }}</p>
        </div>
      </header>

      <!-- Các danh mục khác -->
      <div v-if="site.categories.length > 1" class="mb-6 flex flex-wrap gap-2" data-testid="category-chips">
        <router-link
          v-for="c in site.categories"
          :key="c.id"
          :to="storePath(site.slug, `/c/${c.slug}`)"
          class="rounded-full border px-4 py-1.5 text-sm font-semibold transition"
          :class="c.id === category.id ? 'text-white' : 'border-slate-200 text-slate-700 hover:bg-slate-50'"
          :style="c.id === category.id ? { backgroundColor: accent, borderColor: accent } : undefined"
        >{{ c.name }}</router-link>
      </div>

      <!-- Số sản phẩm + sắp xếp -->
      <div class="mb-5 flex items-center justify-between gap-3">
        <span class="text-sm text-slate-500" data-testid="category-count">{{ t('items_count', { n: products.length }) }}</span>
        <label v-if="products.length > 1" class="flex items-center gap-2 text-sm text-slate-600">
          <span>{{ t('sort_by') }}</span>
          <select v-model="sort" class="rounded-full border border-slate-300 bg-white px-3 py-1.5 text-sm font-semibold text-slate-800 outline-none focus:border-slate-500" data-testid="category-sort">
            <option v-for="m in CATEGORY_SORTS" :key="m" :value="m">{{ t(sortLabel[m]) }}</option>
          </select>
        </label>
      </div>

      <ProductGrid v-if="products.length" :products="products" :slug="site.slug" :accent="accent" />
      <div v-else class="rounded-3xl bg-slate-50 py-16 text-center" data-testid="category-empty">
        <p class="font-semibold text-slate-700">{{ t('category_empty') }}</p>
        <router-link :to="storePath(site.slug)" class="mt-4 inline-block rounded-full px-6 py-3 text-sm font-bold text-white" :style="{ backgroundColor: accent }">{{ t('continue_shopping') }}</router-link>
      </div>
    </div>
  </PublicShell>
</template>
