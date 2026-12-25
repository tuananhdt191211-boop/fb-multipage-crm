<script setup lang="ts">
// Phân tích chiến dịch: máy chủ xếp loại tốt / cần xem lại / theo dõi thêm, AI viết nhận xét. Chỉ gợi ý, không tự đổi gì.
import { computed, ref } from 'vue'
import { Bot, Lightbulb, Loader2, Sparkles } from 'lucide-vue-next'
import { adsApi, platformBadge, platformName, type AdAnalysis } from '../lib/ads'

const data = ref<AdAnalysis | null>(null)
const loading = ref(false)
const error = ref('')

async function run() {
  if (loading.value) return
  loading.value = true
  error.value = ''
  try {
    data.value = await adsApi.analysis(true)
  } catch (e: any) {
    error.value = e?.response?.data?.error || 'Không phân tích được. Hãy thử lại.'
  } finally {
    loading.value = false
  }
}

const groups = computed(() =>
  [
    { key: 'good', title: 'Chiến dịch tốt', cls: 'text-emerald-700' },
    { key: 'bad', title: 'Cần xem lại', cls: 'text-rose-700' },
    { key: 'watch', title: 'Theo dõi thêm', cls: 'text-slate-600' }
  ]
    .map((g) => ({ ...g, items: (data.value?.items || []).filter((i) => i.verdict === g.key) }))
    .filter((g) => g.items.length)
)
const day = (s: string) => `${s.slice(8)}/${s.slice(5, 7)}`
</script>

<template>
  <section class="space-y-4 rounded-2xl border border-slate-200 bg-white p-4" data-testid="analysis">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div>
        <h2 class="text-sm font-extrabold">Chiến dịch nào đang hiệu quả?</h2>
        <p v-if="data" class="text-xs text-slate-500" data-i18n="skip">{{ day(data.from) }} – {{ day(data.to) }}</p>
        <p v-else class="text-xs text-slate-500">Xếp loại các chiến dịch đang bật và gợi ý cách tối ưu.</p>
      </div>
      <button class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-3 py-2 text-xs font-bold text-white hover:bg-slate-700 disabled:opacity-50" :disabled="loading" data-testid="analyze" @click="run"><Loader2 v-if="loading" class="h-3.5 w-3.5 animate-spin" /><Sparkles v-else class="h-3.5 w-3.5" /> {{ data ? 'Phân tích lại' : 'Phân tích' }}</button>
    </div>
    <p v-if="error" role="alert" class="rounded-xl bg-rose-50 px-4 py-2 text-sm font-semibold text-rose-600">{{ error }}</p>
    <template v-if="data">
      <p v-for="e in data.errors" :key="e" class="rounded-xl bg-amber-50 px-4 py-2 text-xs text-amber-900" data-i18n="skip">{{ e }}</p>
      <div v-if="data.ai" class="rounded-xl bg-indigo-50 px-4 py-3 text-sm text-indigo-950" data-testid="ai">
        <div class="mb-1 flex items-center gap-1.5 text-xs font-extrabold"><Bot class="h-3.5 w-3.5" /> Nhận xét của AI</div>
        <p data-i18n="skip">{{ data.ai }}</p>
        <ul v-if="data.ai_tips.length" class="mt-1.5 list-disc space-y-1 pl-5" data-i18n="skip"><li v-for="t in data.ai_tips" :key="t">{{ t }}</li></ul>
      </div>
      <p v-else-if="data.ai_error" class="text-xs text-slate-500">AI chưa nhận xét được lần này. Phần xếp loại bên dưới vẫn đầy đủ.</p>
      <p v-if="!data.items.length && !data.errors.length" class="text-sm text-slate-500">Không có chiến dịch nào đang bật và tiêu tiền trong kỳ này.</p>
      <div v-for="g in groups" :key="g.key" class="space-y-2" :data-testid="`verdict-${g.key}`">
        <h3 class="text-xs font-extrabold" :class="g.cls">{{ g.title }}</h3>
        <ul class="divide-y divide-slate-100">
          <li v-for="i in g.items" :key="`${i.account}-${i.id}`" class="space-y-1 py-2 text-sm">
            <div class="flex flex-wrap items-center gap-2"><strong class="break-words" data-i18n="skip">{{ i.name }}</strong><span class="rounded-full px-2 py-0.5 text-[10px] font-bold" :class="platformBadge(i.platform)" data-i18n="skip">{{ platformName(i.platform) }}</span></div>
            <p class="text-xs text-slate-600" data-i18n="skip">{{ i.reason }}</p>
            <p v-if="i.tip" class="flex items-start gap-1.5 text-xs font-semibold"><Lightbulb class="mt-0.5 h-3.5 w-3.5 shrink-0 text-amber-500" /> <span data-i18n="skip">{{ i.tip }}</span></p>
          </li>
        </ul>
      </div>
    </template>
  </section>
</template>
