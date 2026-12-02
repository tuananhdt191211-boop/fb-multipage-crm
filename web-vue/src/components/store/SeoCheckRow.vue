<script setup lang="ts">
// Một dòng kết quả kiểm tra SEO: biểu tượng mức độ + tên mục + câu mô tả + cách sửa (+ chỗ đặt nút sửa nhanh)
import { computed } from 'vue'
import { AlertTriangle, CheckCircle2, Info, XCircle } from 'lucide-vue-next'
import { checkText, type AuditCheck } from '../../lib/seoAudit'

const props = defineProps<{ check: AuditCheck }>()
const t = computed(() => checkText(props.check))
</script>

<template>
  <li class="flex items-start gap-2 py-1.5" :data-testid="`audit-check-${check.id}`" :data-status="check.status" :data-v="check.v">
    <CheckCircle2 v-if="check.status === 'pass'" class="mt-0.5 h-4 w-4 shrink-0 text-emerald-500" />
    <Info v-else-if="check.status === 'info'" class="mt-0.5 h-4 w-4 shrink-0 text-sky-500" />
    <AlertTriangle v-else-if="check.status === 'warn'" class="mt-0.5 h-4 w-4 shrink-0 text-amber-500" />
    <XCircle v-else class="mt-0.5 h-4 w-4 shrink-0 text-rose-500" />
    <div class="min-w-0 flex-1 space-y-0.5">
      <div class="text-xs font-extrabold" :class="check.status === 'pass' ? 'text-slate-500' : 'text-slate-800'">{{ t.label }}</div>
      <div class="break-words text-xs leading-relaxed" :class="check.status === 'pass' ? 'text-slate-400' : 'text-slate-600'">{{ t.msg }}</div>
      <div v-if="t.tip" class="flex gap-1 text-xs leading-relaxed text-indigo-700"><span aria-hidden="true">→</span><span>{{ t.tip }}</span></div>
      <slot />
    </div>
  </li>
</template>
