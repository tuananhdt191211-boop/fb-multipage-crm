<script setup lang="ts">
// Section "Mô tả sản phẩm" của mẫu trang sản phẩm: mô tả đầy đủ (HTML đã lọc) dạng văn bản liền hoặc thu gọn / mở ra.
import { computed } from 'vue'
import { ChevronDown } from 'lucide-vue-next'
import { t } from '../../lib/i18n'
import { toRichHtml } from '../../lib/richHtml'
import type { PublicProduct, StoreBlock } from '../../types/store'

const props = defineProps<{ blk: StoreBlock; product: PublicProduct | null; editable?: boolean }>()
const d = computed(() => props.blk.data || {})
const html = computed(() => toRichHtml(props.product?.description || ''))
const heading = computed(() => String(d.value.heading || '').trim() || t('description'))
const showHeading = computed(() => d.value.show_heading !== false)
</script>

<template>
  <div v-if="html || editable" data-testid="product-description">
    <details v-if="d.layout === 'accordion'" class="group rounded-2xl border border-slate-200 bg-white" open>
      <summary class="flex cursor-pointer list-none items-center justify-between gap-3 px-5 py-4 text-base font-bold text-slate-900">
        {{ heading }} <ChevronDown class="h-5 w-5 text-slate-400 transition group-open:rotate-180" />
      </summary>
      <div class="border-t border-slate-100 px-5 py-4"><div v-if="html" class="pp-prose" v-html="html" /><p v-else class="text-sm text-slate-400">—</p></div>
    </details>
    <template v-else>
      <h2 v-if="showHeading" class="mb-3 text-xl font-extrabold text-slate-900">{{ heading }}</h2>
      <div v-if="html" class="pp-prose" v-html="html" />
      <p v-else class="text-sm text-slate-400">—</p>
    </template>
  </div>
</template>
