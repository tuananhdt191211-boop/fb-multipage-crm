<script setup lang="ts">
import { computed, nextTick, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  ArrowLeft, ArrowRight, BookOpen, Bot, CalendarClock, CircleHelp, Clapperboard, Globe, Layers,
  ListChecks, Megaphone, MessageSquare, Package, Search, ShieldCheck, TrendingUp, X
} from 'lucide-vue-next'
import { guideTopics, type GuideLink, type GuideTopic } from '../lib/guideContent'
import { translateString, ui } from '../lib/uiI18n'
import { useAuthStore } from '../stores/auth.stores'

const auth = useAuthStore()
const route = useRoute()
const router = useRouter()
const query = ref('')
const heading = ref<HTMLElement | null>(null)
const icons: Record<string, typeof BookOpen> = {
  start: BookOpen, workflow: ListChecks, pages: Layers, shop: Globe, agents: Bot, 'agent-media': Clapperboard, catalog: Package,
  sales: Bot, inbox: MessageSquare, content: CalendarClock, competitors: TrendingUp,
  ads: Megaphone, access: ShieldCheck, faq: CircleHelp
}
const selected = computed(() => guideTopics.find(topic => topic.id === route.query.topic) ?? guideTopics[0]!)
const position = computed(() => guideTopics.indexOf(selected.value))
const previous = computed(() => guideTopics[position.value - 1])
const nextTopic = computed(() => guideTopics[position.value + 1])

function normalized(value: string) {
  return value.toLowerCase().normalize('NFD').replace(/[\u0300-\u036f]/g, '').replace(/đ/g, 'd').trim()
}
const matches = computed(() => {
  const words = normalized(query.value).split(/\s+/).filter(Boolean)
  if (!words.length) return []
  // The shared UI translation catalog loads asynchronously; rerun search when the language/dictionary changes.
  void ui.lang
  void ui.count
  return guideTopics.filter(topic => {
    const fields = [topic.title, topic.summary, ...topic.blocks.flatMap(b => [b.title, ...b.steps, b.note || ''])]
    const haystack = normalized(fields.map(s => s + ' ' + (translateString(s) ?? '')).join(' '))
    return words.every(word => haystack.includes(word))
  })
})
const searching = computed(() => Boolean(query.value.trim()))

async function selectTopic(topic: GuideTopic) {
  query.value = ''
  if (route.query.topic !== topic.id) {
    await router.replace({ name: 'guide', query: topic.id === 'start' ? {} : { topic: topic.id } })
  }
  await nextTick()
  heading.value?.focus({ preventScroll: true })
  heading.value?.scrollIntoView({ block: 'nearest' })
}

function canOpen(link: GuideLink) {
  if (link.admin && (!auth.isAdmin || auth.viewing)) return false
  if (link.owner && !auth.isOwner) return false
  if (link.feature && !auth.can(link.feature)) return false
  if ((link.path === '/agents' || link.path === '/agents/workflow') && (!auth.can('sites') || !auth.can('ai'))) return false
  if (link.path === '/team' && (auth.isAdmin || auth.viewing)) return false
  return true
}
const links = computed(() => selected.value.links.filter(canOpen))
</script>

<template>
  <main class="min-h-dvh bg-slate-50 px-4 py-6 text-slate-900 md:px-8 md:py-8" data-testid="guide-page">
    <div class="mx-auto max-w-[1280px]">
      <router-link to="/" class="inline-flex items-center gap-1.5 text-sm font-medium text-slate-500 hover:text-emerald-700">
        <ArrowLeft class="h-4 w-4" aria-hidden="true" /> Tổng quan
      </router-link>
      <header class="mb-7 mt-4 flex flex-col gap-5 sm:flex-row sm:items-end sm:justify-between">
        <div class="max-w-2xl">
          <h1 class="text-2xl font-extrabold tracking-tight sm:text-3xl">Hướng dẫn sử dụng</h1>
          <p class="mt-2 text-sm leading-relaxed text-slate-600">Tìm hiểu cách thiết lập và vận hành PagePilot, từ kết nối Fanpage đến AI Agent và bán hàng.</p>
        </div>
        <div class="relative w-full shrink-0 sm:w-72">
          <label for="guide-search" class="sr-only">Tìm trong hướng dẫn</label>
          <Search class="pointer-events-none absolute left-3 top-3 h-5 w-5 text-slate-400" aria-hidden="true" />
          <input id="guide-search" v-model="query" type="search" placeholder="Tìm trong hướng dẫn..." data-testid="guide-search"
            class="w-full rounded-xl border border-slate-200 bg-white py-3 pl-10 pr-10 text-sm placeholder:text-slate-400 focus:border-emerald-400 focus:outline-none" />
          <button v-if="query" type="button" aria-label="Xóa tìm kiếm" class="absolute right-2 top-2 rounded-lg p-2 text-slate-500 hover:bg-slate-100" @click="query = ''"><X class="h-4 w-4" aria-hidden="true" /></button>
        </div>
      </header>

      <div class="grid min-w-0 gap-5 xl:grid-cols-[260px_minmax(0,1fr)]">
        <nav aria-label="Chủ đề hướng dẫn" class="min-w-0 self-start rounded-2xl border border-slate-200 bg-white p-3 xl:sticky xl:top-6" data-testid="guide-topics">
          <h2 class="mb-2 px-2 text-xs font-bold uppercase tracking-wider text-slate-500">Chủ đề hướng dẫn</h2>
          <div class="grid grid-cols-2 gap-1 sm:grid-cols-3 xl:grid-cols-1">
            <button v-for="topic in guideTopics" :key="topic.id" type="button" :data-topic="topic.id" :aria-current="!searching && selected.id === topic.id ? 'page' : undefined"
              class="flex min-w-0 items-center gap-2.5 rounded-xl px-2.5 py-2.5 text-left text-xs font-semibold leading-snug transition-colors sm:text-sm"
              :class="!searching && selected.id === topic.id ? 'bg-emerald-50 text-emerald-800' : 'text-slate-600 hover:bg-slate-50 hover:text-slate-900'"
              @click="selectTopic(topic)">
              <component :is="icons[topic.id]" class="h-[18px] w-[18px] shrink-0" :class="!searching && selected.id === topic.id ? 'text-emerald-600' : 'text-slate-400'" aria-hidden="true" />
              <span>{{ topic.title }}</span>
            </button>
          </div>
        </nav>

        <div v-if="searching" class="min-w-0 rounded-2xl border border-slate-200 bg-white p-5 sm:p-7" data-testid="guide-results">
          <div class="mb-4 flex items-center justify-between gap-3">
            <h2 class="text-lg font-extrabold">Kết quả tìm kiếm</h2>
            <span class="text-xs font-semibold text-slate-500">{{ matches.length }} chủ đề</span>
          </div>
          <p v-if="!matches.length" role="status" class="rounded-xl bg-slate-50 p-5 text-sm leading-relaxed text-slate-600">Không tìm thấy chủ đề phù hợp. Thử từ khóa khác hoặc chọn một chủ đề trong danh sách.</p>
          <div v-else class="grid gap-3">
            <button v-for="topic in matches" :key="topic.id" type="button" class="flex items-start gap-3 rounded-xl border border-slate-200 p-4 text-left hover:border-emerald-300 hover:bg-emerald-50/30" @click="selectTopic(topic)">
              <component :is="icons[topic.id]" class="mt-0.5 h-5 w-5 shrink-0 text-emerald-600" aria-hidden="true" />
              <span class="min-w-0 flex-1"><span class="block text-sm font-bold text-slate-900">{{ topic.title }}</span><span class="mt-1 block text-sm leading-relaxed text-slate-600">{{ topic.summary }}</span></span>
              <ArrowRight class="mt-0.5 h-4 w-4 shrink-0 text-slate-400" aria-hidden="true" />
            </button>
          </div>
        </div>

        <article v-else :key="selected.id" class="min-w-0 overflow-hidden rounded-2xl border border-slate-200 bg-white" data-testid="guide-article">
          <div class="border-b border-emerald-100 bg-gradient-to-br from-emerald-50 to-white px-5 py-6 sm:px-8 sm:py-8">
            <div class="mb-4 flex h-12 w-12 items-center justify-center rounded-2xl bg-white text-emerald-700 ring-1 ring-emerald-200">
              <component :is="icons[selected.id]" class="h-6 w-6" aria-hidden="true" />
            </div>
            <h2 ref="heading" tabindex="-1" class="text-xl font-extrabold leading-snug tracking-tight sm:text-2xl" data-testid="guide-topic-heading">{{ selected.title }}</h2>
            <p class="mt-2 max-w-3xl text-sm leading-relaxed text-slate-600">{{ selected.summary }}</p>
            <div v-if="links.length" class="mt-5 flex flex-wrap gap-2">
              <router-link v-for="link in links" :key="link.path" :to="link.path" class="inline-flex items-center gap-2 rounded-lg bg-white px-3.5 py-2 text-xs font-bold text-emerald-800 ring-1 ring-emerald-200 transition hover:bg-emerald-100">
                {{ link.label }} <ArrowRight class="h-3.5 w-3.5" aria-hidden="true" />
              </router-link>
            </div>
          </div>

          <div class="space-y-7 px-5 py-6 sm:px-8 sm:py-8">
            <section v-for="block in selected.blocks" :key="block.title">
              <h3 class="flex items-start gap-2 text-base font-extrabold leading-snug text-slate-900"><ListChecks class="mt-0.5 h-5 w-5 shrink-0 text-emerald-600" aria-hidden="true" /><span>{{ block.title }}</span></h3>
              <ol class="mt-3 space-y-3 pl-1">
                <li v-for="(step, index) in block.steps" :key="step" class="flex items-start gap-3 text-sm leading-6 text-slate-700">
                  <span class="mt-0.5 flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-slate-100 text-xs font-bold text-slate-600" aria-hidden="true">{{ index + 1 }}</span>
                  <span>{{ step }}</span>
                </li>
              </ol>
              <div v-if="block.note" class="mt-4 flex items-start gap-2.5 rounded-xl border border-amber-200 bg-amber-50/80 p-4 text-sm leading-relaxed text-amber-900">
                <ShieldCheck class="mt-0.5 h-5 w-5 shrink-0" aria-hidden="true" /><span>{{ block.note }}</span>
              </div>
            </section>
          </div>
          <footer class="grid grid-cols-2 gap-3 border-t border-slate-100 px-5 py-4 sm:px-8">
            <button v-if="previous" type="button" class="flex min-w-0 items-center gap-2 rounded-xl p-2 text-left text-xs font-bold text-slate-600 hover:bg-slate-50" @click="selectTopic(previous)">
              <ArrowLeft class="h-4 w-4 shrink-0" aria-hidden="true" /><span><span class="block font-medium text-slate-400">Chủ đề trước</span>{{ previous.title }}</span>
            </button>
            <span v-else />
            <button v-if="nextTopic" type="button" class="flex min-w-0 items-center justify-end gap-2 rounded-xl p-2 text-right text-xs font-bold text-emerald-700 hover:bg-emerald-50" @click="selectTopic(nextTopic)">
              <span><span class="block font-medium text-slate-400">Chủ đề tiếp theo</span>{{ nextTopic.title }}</span><ArrowRight class="h-4 w-4 shrink-0" aria-hidden="true" />
            </button>
          </footer>
        </article>
      </div>
    </div>
  </main>
</template>
