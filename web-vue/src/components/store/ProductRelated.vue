<script setup lang="ts">
// Section "Sản phẩm liên quan" của mẫu trang sản phẩm: các sản phẩm khác của cửa hàng (ưu tiên cùng thẻ), tối đa 4 / 6 / 8.
import { computed } from 'vue'
import { priceLabel, t } from '../../lib/i18n'
import { storePath } from '../../lib/storeHost'
import { safeImg } from '../../lib/safeUrl'
import type { PublicProduct, StoreBlock } from '../../types/store'

const props = defineProps<{ blk: StoreBlock; product: PublicProduct | null; products?: PublicProduct[]; accent: string; siteSlug?: string; editable?: boolean }>()
const d = computed(() => props.blk.data || {})
const count = computed(() => Math.min(8, Math.max(2, Number(d.value.count) || 4)))
const heading = computed(() => String(d.value.heading || '').trim() || t('related'))
const items = computed(() => {
  const cur = props.product
  const others = (props.products || []).filter((p) => p.id !== cur?.id)
  const tags = new Set((cur?.tags || []).map((x) => x.toLowerCase()))
  const same = others.filter((p) => (p.tags || []).some((x) => tags.has(x.toLowerCase())))
  const rest = others.filter((p) => !same.includes(p))
  return [...same, ...rest].slice(0, count.value)
})
const link = (id: number) => (props.siteSlug && !props.editable ? storePath(props.siteSlug, `/p/${id}`) : '')
</script>

<template>
  <section v-if="items.length" class="space-y-6" data-testid="product-related">
    <h2 class="text-xl font-extrabold text-slate-900">{{ heading }}</h2>
    <div class="grid grid-cols-2 gap-3 @3xl:grid-cols-4 @3xl:gap-5">
      <component
        :is="link(p.id) ? 'router-link' : 'div'"
        v-for="p in items"
        :key="p.id"
        :to="link(p.id) || undefined"
        class="group overflow-hidden rounded-2xl border border-slate-200/80 bg-white transition hover:shadow-lg"
      >
        <div class="aspect-square overflow-hidden bg-slate-100">
          <img v-if="safeImg(p.image_url)" :src="safeImg(p.image_url)" :alt="p.name" loading="lazy" class="h-full w-full object-cover transition group-hover:scale-105" />
        </div>
        <div class="p-3">
          <div class="line-clamp-2 text-sm font-semibold text-slate-800">{{ p.name }}</div>
          <div class="mt-1 font-bold" :style="{ color: accent }">{{ priceLabel(p) }}</div>
        </div>
      </component>
    </div>
  </section>
</template>
