<script setup lang="ts">
// Người phụ trách một khách: chọn một nhân viên (hoặc chủ tài khoản), "Giao cho tôi" bằng một bấm, hoặc bỏ giao.
import { computed, ref } from 'vue'
import { Check, UserCheck } from 'lucide-vue-next'
import { apiMessage, assigneeById, assignConversation, inboxMeta } from '../../lib/inboxCrm'

const props = defineProps<{ convId: number; assignedUserId?: number | null }>()
const emit = defineEmits<{ changed: [userId: number | null] }>()

const open = ref(false)
const busy = ref(false)
const err = ref('')

const current = computed(() => assigneeById(props.assignedUserId))
// Nhân viên bị giới hạn "chỉ thấy khách được giao" thì không được bỏ giao (khách sẽ biến mất khỏi danh sách của họ)
const canUnassign = computed(() => inboxMeta.me.role !== 'staff' || !inboxMeta.settings.staff_only_assigned)
const iAmAssignee = computed(() => inboxMeta.assignees.some((a) => a.id === inboxMeta.me.id))

const initials = (name: string) =>
  name
    .trim()
    .split(/\s+/)
    .slice(-2)
    .map((w) => w[0] || '')
    .join('')
    .toUpperCase() || '?'

async function pick(userId: number | null) {
  if (busy.value) return
  busy.value = true
  err.value = ''
  try {
    emit('changed', await assignConversation(props.convId, userId))
    open.value = false
  } catch (e) {
    err.value = apiMessage(e, 'Không giao được khách.')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="relative" data-testid="assignee-picker">
    <button
      type="button"
      class="inline-flex items-center gap-1.5 rounded-lg border px-2 py-1 text-[11px] font-bold transition"
      :class="current ? 'border-emerald-300 bg-emerald-50 text-emerald-800' : 'border-dashed border-slate-300 text-slate-500 hover:border-emerald-500 hover:text-emerald-700'"
      data-testid="assignee-open"
      @click="open = !open"
    >
      <span v-if="current" class="flex h-4 w-4 items-center justify-center rounded-full bg-emerald-600 text-[8px] font-bold text-white" data-i18n="skip">{{ initials(current.name) }}</span>
      <UserCheck v-else class="h-3.5 w-3.5" />
      <span v-if="current" data-i18n="skip">{{ current.name }}</span>
      <span v-else>Chưa giao</span>
    </button>

    <template v-if="open">
      <div class="fixed inset-0 z-30" @click="open = false" />
      <div class="absolute left-0 top-full z-40 mt-1 w-60 rounded-xl border border-slate-200 bg-white p-1.5 shadow-xl" data-testid="assignee-popover">
        <button v-if="iAmAssignee && assignedUserId !== inboxMeta.me.id" type="button" class="flex w-full items-center gap-2 rounded-lg bg-emerald-50 px-2 py-1.5 text-left text-xs font-bold text-emerald-800 hover:bg-emerald-100" data-testid="assign-me" @click="pick(inboxMeta.me.id)">
          <UserCheck class="h-3.5 w-3.5" /> Giao cho tôi
        </button>
        <div class="mt-1 max-h-60 overflow-y-auto">
          <button
            v-for="a in inboxMeta.assignees"
            :key="a.id"
            type="button"
            class="flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-left text-xs hover:bg-slate-50"
            data-testid="assignee-option"
            @click="pick(a.id)"
          >
            <span class="flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-slate-200 text-[9px] font-bold text-slate-700" data-i18n="skip">{{ initials(a.name) }}</span>
            <span class="min-w-0 flex-1">
              <span class="block truncate font-semibold text-slate-800" data-i18n="skip">{{ a.name }}</span>
              <span class="block text-[10px] text-slate-400">{{ a.role === 'owner' ? 'Chủ tài khoản' : 'Nhân viên' }} · {{ a.open_count }} khách đang giữ</span>
            </span>
            <Check v-if="assignedUserId === a.id" class="h-3.5 w-3.5 text-emerald-600" />
          </button>
        </div>
        <button v-if="assignedUserId && canUnassign" type="button" class="mt-1 w-full rounded-lg border-t border-slate-100 px-2 py-1.5 text-left text-xs font-semibold text-slate-500 hover:bg-red-50 hover:text-red-600" data-testid="assign-none" @click="pick(null)">Bỏ giao (chưa ai phụ trách)</button>
        <p v-if="err" class="mt-1 rounded-lg bg-red-50 px-2 py-1 text-[11px] font-semibold text-red-700">{{ err }}</p>
      </div>
    </template>
  </div>
</template>
