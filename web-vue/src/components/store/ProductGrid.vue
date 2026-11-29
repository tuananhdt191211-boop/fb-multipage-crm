<script setup lang="ts">
// Lưới thẻ sản phẩm dùng ở trang danh mục, giỏ hàng và trang cảm ơn (mỗi thẻ dẫn tới trang sản phẩm)
import { money, priceLabel, t } from '../../lib/i18n'
import { storePath } from '../../lib/storeHost'
import { safeImg } from '../../lib/safeUrl'
import type { PublicProduct } from '../../types/store'

defineProps<{ products: PublicProduct[]; slug: string; accent: string }>()
</script>

<template>
  <div class="grid grid-cols-2 gap-3 sm:grid-cols-3 sm:gap-5 lg:grid-cols-4">
    <router-link
      v-for="p in products"
      :key="p.id"
      :to="storePath(slug, `/p/${p.id}`)"
      class="group overflow-hidden rounded-2xl border border-slate-200/80 bg-white transition hover:shadow-lg"
      data-testid="product-card"
    >
      <div class="relative aspect-square overflow-hidden bg-slate-100">
        <img v-if="safeImg(p.image_url)" :src="safeImg(p.image_url)" :alt="p.name" loading="lazy" class="h-full w-full object-cover transition duration-500 group-hover:scale-105" />
        <span v-if="!p.in_stock" class="absolute left-2 top-2 rounded-full bg-slate-900/80 px-2.5 py-1 text-[11px] font-bold text-white">{{ t('out_of_stock') }}</span>
      </div>
      <div class="space-y-1 p-3">
        <div class="line-clamp-2 text-sm font-semibold text-slate-800">{{ p.name }}</div>
        <div class="flex flex-wrap items-baseline gap-x-2">
          <span class="font-bold" :style="{ color: accent }">{{ priceLabel(p) }}</span>
          <span v-if="p.compare_price > p.price && !p.variant_count" class="text-xs text-slate-400 line-through">{{ money(p.compare_price) }}</span>
        </div>
      </div>
    </router-link>
  </div>
</template>
