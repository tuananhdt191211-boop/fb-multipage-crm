<script setup lang="ts">
// Thẻ của một khách: hiện các thẻ đã gắn, bấm "Thẻ" để chọn / bỏ chọn hoặc gõ tên để tạo thẻ mới ngay tại chỗ.
import { computed, ref } from 'vue'
import { Check, Plus, Tag, X } from 'lucide-vue-next'
import { apiMessage, createTag, inboxMeta, setConversationTags, TAG_COLORS, tagStyle } from '../../lib/inboxCrm'

const props = defineProps<{ convId: number; tagIds: number[] }>()
const emit = defineEmits<{ changed: [ids: number[]] }>()

const open = ref(false)
const busy = ref(false)
const err = ref('')
const query = ref('')

const current = computed(() => props.tagIds.map((id) => inboxMeta.tags.find((t) => t.id === id)).filter((t): t is NonNullable<typeof t> => !!t))
const shown = computed(() => {
  const q = query.value.trim().toLowerCase()
  return inboxMeta.tags.filter((t) => !q || t.name.toLowerCase().includes(q))
})
const canCreate = computed(() => {
  const q = query.value.trim()
  return !!q && !inboxMeta.tags.some((t) => t.name.toLowerCase() === q.toLowerCase())
})

async function apply(ids: number[]) {
  if (busy.value) return
  busy.value = true
  err.value = ''
  try {
    emit('changed', await setConversationTags(props.convId, ids))
  } catch (e) {
    err.value = apiMessage(e, 'Không lưu được thẻ.')
  } finally {
    busy.value = false
  }
}

function toggle(id: number) {
  void apply(props.tagIds.includes(id) ? props.tagIds.filter((x) => x !== id) : [...props.tagIds, id])
}

async function createAndAdd() {
  const name = query.value.trim()
  if (!name || busy.value) return
  err.value = ''
  try {
    const t = await createTag(name, TAG_COLORS[(inboxMeta.tags.length + 1) % TAG_COLORS.length]!)
    query.value = ''
    await apply([...props.tagIds, t.id])
  } catch (e) {
    err.value = apiMessage(e, 'Không tạo được thẻ.')
  }
}

function onEnter() {
  if (canCreate.value) void createAndAdd()
  else if (shown.value.length === 1) toggle(shown.value[0]!.id)
}
</script>

<template>
  <div class="relative flex flex-wrap items-center gap-1" data-testid="tag-picker">
    <span
      v-for="t in current"
      :key="t.id"
      class="inline-flex items-center gap-1 rounded-md border px-1.5 py-0.5 text-[11px] font-bold"
      :class="tagStyle(t.color).chip"
      data-testid="conv-tag"
    >
      <span class="h-1.5 w-1.5 rounded-full" :class="tagStyle(t.color).dot" />
      <span data-i18n="skip">{{ t.name }}</span>
      <button type="button" class="-mr-0.5 rounded hover:bg-black/10" aria-label="Bỏ thẻ" title="Bỏ thẻ" @click="toggle(t.id)"><X class="h-3 w-3" /></button>
    </span>
    <button
      type="button"
      class="inline-flex items-center gap-1 rounded-md border border-dashed border-slate-300 px-1.5 py-0.5 text-[11px] font-semibold text-slate-500 hover:border-emerald-500 hover:text-emerald-700"
      data-testid="tag-open"
      @click="open = !open"
    >
      <Tag class="h-3 w-3" /> {{ current.length ? 'Thẻ' : 'Gắn thẻ' }}
    </button>

    <template v-if="open">
      <div class="fixed inset-0 z-30" @click="open = false" />
      <div class="absolute left-0 top-full z-40 mt-1 w-64 rounded-xl border border-slate-200 bg-white p-2 shadow-xl" data-testid="tag-popover">
        <input
          v-model="query"
          class="w-full rounded-lg border border-slate-200 px-2.5 py-1.5 text-xs outline-none focus:border-emerald-500"
          placeholder="Tìm thẻ hoặc gõ tên thẻ mới..."
          maxlength="30"
          autocomplete="off"
          data-testid="tag-input"
          @keydown.enter.prevent="onEnter"
        />
        <div class="mt-1.5 max-h-52 overflow-y-auto">
          <button
            v-for="t in shown"
            :key="t.id"
            type="button"
            class="flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-left text-xs hover:bg-slate-50"
            data-testid="tag-option"
            @click="toggle(t.id)"
          >
            <span class="h-2 w-2 shrink-0 rounded-full" :class="tagStyle(t.color).dot" />
            <span class="min-w-0 flex-1 truncate font-semibold text-slate-800" data-i18n="skip">{{ t.name }}</span>
            <span class="text-[10px] text-slate-400">{{ t.count }}</span>
            <Check v-if="tagIds.includes(t.id)" class="h-3.5 w-3.5 text-emerald-600" />
          </button>
          <p v-if="!shown.length && !canCreate" class="px-2 py-3 text-center text-[11px] text-slate-400">Chưa có thẻ nào. Gõ tên để tạo thẻ đầu tiên.</p>
        </div>
        <button v-if="canCreate" type="button" class="mt-1 flex w-full items-center gap-1.5 rounded-lg bg-emerald-50 px-2 py-1.5 text-xs font-bold text-emerald-800 hover:bg-emerald-100" data-testid="tag-create" @click="createAndAdd">
          <Plus class="h-3.5 w-3.5 shrink-0" /> <span>Tạo thẻ mới và gắn cho khách này:</span> <b class="truncate" data-i18n="skip">{{ query.trim() }}</b>
        </button>
        <p v-if="err" class="mt-1 rounded-lg bg-red-50 px-2 py-1 text-[11px] font-semibold text-red-700">{{ err }}</p>
      </div>
    </template>
  </div>
</template>
