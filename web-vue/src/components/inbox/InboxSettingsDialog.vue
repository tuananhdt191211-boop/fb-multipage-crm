<script setup lang="ts">
// Cài đặt Hộp thư (chỉ chủ tài khoản): quản lý thẻ khách + cách chia khách cho nhân viên.
import { computed, reactive, ref } from 'vue'
import { Check, Pencil, Plus, Settings2, Trash2, X } from 'lucide-vue-next'
import { apiMessage, createTag, deleteTag, inboxMeta, loadInboxMeta, saveInboxSettings, TAG_COLORS, tagStyle, updateTag } from '../../lib/inboxCrm'

const emit = defineEmits<{ close: []; changed: [] }>()

const staff = computed(() => inboxMeta.assignees.filter((a) => a.role === 'staff'))
const draft = reactive({
  staff_only_assigned: inboxMeta.settings.staff_only_assigned,
  auto_assign: inboxMeta.settings.auto_assign,
  auto_assign_user_ids: [...inboxMeta.settings.auto_assign_user_ids],
  auto_hide_phone: inboxMeta.settings.auto_hide_phone,
  auto_hide_links: inboxMeta.settings.auto_hide_links,
  auto_hide_keywords: inboxMeta.settings.auto_hide_keywords
})
const saving = ref(false)
const savedNote = ref('')
const err = ref('')

async function saveAssign() {
  saving.value = true
  err.value = ''
  savedNote.value = ''
  try {
    await saveInboxSettings({ ...inboxMeta.settings, ...draft, auto_assign_user_ids: [...draft.auto_assign_user_ids] })
    savedNote.value = 'Đã lưu cài đặt.'
    emit('changed')
  } catch (e) {
    err.value = apiMessage(e, 'Không lưu được cài đặt.')
  } finally {
    saving.value = false
  }
}
function toggleStaff(id: number) {
  draft.auto_assign_user_ids = draft.auto_assign_user_ids.includes(id) ? draft.auto_assign_user_ids.filter((x) => x !== id) : [...draft.auto_assign_user_ids, id]
}

// Thẻ
const newName = ref('')
const newColor = ref<string>('emerald')
const editing = ref(0)
const editName = ref('')
const editColor = ref('slate')
const tagErr = ref('')

async function addTag() {
  const name = newName.value.trim()
  if (!name) return
  tagErr.value = ''
  try {
    await createTag(name, newColor.value)
    newName.value = ''
    emit('changed')
  } catch (e) {
    tagErr.value = apiMessage(e, 'Không tạo được thẻ.')
  }
}
function startEdit(t: { id: number; name: string; color: string }) {
  editing.value = t.id
  editName.value = t.name
  editColor.value = t.color
  tagErr.value = ''
}
async function saveEdit() {
  try {
    await updateTag(editing.value, editName.value.trim(), editColor.value)
    editing.value = 0
    emit('changed')
  } catch (e) {
    tagErr.value = apiMessage(e, 'Không lưu được thẻ.')
  }
}
async function removeTag(id: number) {
  if (!window.confirm('Xoá thẻ này? Thẻ sẽ được gỡ khỏi tất cả khách.')) return
  try {
    await deleteTag(id)
    await loadInboxMeta(true)
    emit('changed')
  } catch (e) {
    tagErr.value = apiMessage(e, 'Không xoá được thẻ.')
  }
}
</script>

<template>
  <div class="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4" data-testid="inbox-settings" @click.self="emit('close')">
    <div class="max-h-[90dvh] w-full max-w-xl overflow-y-auto rounded-2xl bg-white p-6 shadow-xl">
      <div class="flex items-start justify-between gap-3">
        <div>
          <h2 class="flex items-center gap-2 text-base font-extrabold"><Settings2 class="h-5 w-5 text-emerald-600" /> Thẻ khách & chia khách</h2>
          <p class="mt-0.5 text-xs text-slate-500">Phân loại khách bằng thẻ, giao khách cho nhân viên và để hệ thống tự chia khách mới.</p>
        </div>
        <button class="rounded-lg p-1.5 hover:bg-slate-100" aria-label="Đóng" @click="emit('close')"><X class="h-5 w-5" /></button>
      </div>

      <!-- Chia khách -->
      <section class="mt-5 space-y-3 rounded-xl bg-slate-50 p-4" data-testid="assign-settings">
        <h3 class="text-sm font-extrabold">Chia khách cho nhân viên</h3>
        <label class="flex items-start gap-2.5 text-xs">
          <input v-model="draft.staff_only_assigned" type="checkbox" class="mt-0.5 h-4 w-4 accent-emerald-600" data-testid="opt-only-assigned" />
          <span><b class="text-slate-800">Nhân viên chỉ thấy khách được giao cho mình</b><br /><span class="text-slate-500">Tránh hai người cùng trả lời một khách. Chủ tài khoản luôn thấy tất cả.</span></span>
        </label>
        <label class="flex items-start gap-2.5 text-xs">
          <input v-model="draft.auto_assign" type="checkbox" class="mt-0.5 h-4 w-4 accent-emerald-600" data-testid="opt-auto-assign" />
          <span><b class="text-slate-800">Tự động chia khách mới</b><br /><span class="text-slate-500">Khách nhắn lần đầu được giao cho nhân viên đang giữ ít khách chưa chốt nhất.</span></span>
        </label>
        <div v-if="draft.auto_assign" class="ml-6 space-y-1.5">
          <p class="text-[11px] font-bold uppercase tracking-wide text-slate-400">Chia cho ai? (không chọn = tất cả nhân viên)</p>
          <p v-if="!staff.length" class="text-xs text-amber-700">Chưa có nhân viên nào được cấp Hộp thư. Hãy thêm nhân viên ở mục Nhân viên.</p>
          <label v-for="s in staff" :key="s.id" class="flex items-center gap-2 text-xs">
            <input type="checkbox" class="h-4 w-4 accent-emerald-600" :checked="draft.auto_assign_user_ids.includes(s.id)" @change="toggleStaff(s.id)" />
            <span class="font-semibold text-slate-800" data-i18n="skip">{{ s.name }}</span>
            <span class="text-slate-400">· {{ s.open_count }} khách đang giữ</span>
          </label>
        </div>
        <div class="flex items-center justify-end gap-3">
          <span v-if="savedNote" class="text-xs font-semibold text-emerald-700">{{ savedNote }}</span>
          <span v-if="err" class="text-xs font-semibold text-red-600">{{ err }}</span>
          <button class="rounded-xl bg-emerald-600 px-4 py-2 text-xs font-bold text-white hover:bg-emerald-700 disabled:opacity-50" :disabled="saving" data-testid="assign-save" @click="saveAssign">Lưu cài đặt chia khách</button>
        </div>
      </section>

      <!-- Bình luận: tự ẩn -->
      <section class="mt-5 space-y-3 rounded-xl bg-slate-50 p-4" data-testid="comment-settings">
        <h3 class="text-sm font-extrabold">Bình luận: tự ẩn</h3>
        <p class="text-xs text-slate-500">Bình luận khớp luật sẽ được ẩn ngay trên Facebook (người khác không thấy) nhưng nhân viên vẫn thấy và xử lý được trong tab Bình luận.</p>
        <label class="flex items-start gap-2.5 text-xs">
          <input v-model="draft.auto_hide_phone" type="checkbox" class="mt-0.5 h-4 w-4 accent-emerald-600" data-testid="opt-hide-phone" />
          <span><b class="text-slate-800">Có số điện thoại</b><br /><span class="text-slate-500">Bảo vệ thông tin khách, tránh đối thủ lấy số. Bạn vẫn thấy số để gọi lại.</span></span>
        </label>
        <label class="flex items-start gap-2.5 text-xs">
          <input v-model="draft.auto_hide_links" type="checkbox" class="mt-0.5 h-4 w-4 accent-emerald-600" data-testid="opt-hide-links" />
          <span><b class="text-slate-800">Có liên kết</b><br /><span class="text-slate-500">Chặn quảng cáo / spam dẫn sang website khác.</span></span>
        </label>
        <label class="block space-y-1 text-xs">
          <b class="text-slate-800">Có các từ khoá sau (mỗi dòng một từ)</b>
          <textarea v-model="draft.auto_hide_keywords" rows="3" maxlength="2000" class="w-full resize-y rounded-lg border border-slate-200 bg-white px-3 py-2 text-xs outline-none focus:border-emerald-500" placeholder="bán sỉ&#10;đa cấp&#10;cá độ" data-testid="opt-hide-keywords" />
        </label>
        <div class="flex items-center justify-end">
          <button class="rounded-xl bg-emerald-600 px-4 py-2 text-xs font-bold text-white hover:bg-emerald-700 disabled:opacity-50" :disabled="saving" data-testid="comment-settings-save" @click="saveAssign">Lưu luật tự ẩn</button>
        </div>
      </section>

      <!-- Thẻ -->
      <section class="mt-5" data-testid="tag-settings">
        <h3 class="text-sm font-extrabold">Thẻ khách</h3>
        <p class="mt-0.5 text-xs text-slate-500">Nhân viên cũng tạo và gắn được thẻ; chỉ chủ tài khoản đổi tên hoặc xoá thẻ.</p>
        <div class="mt-3 flex flex-wrap items-center gap-2">
          <input v-model="newName" class="min-w-0 flex-1 rounded-xl border border-slate-200 px-3 py-2 text-xs outline-none focus:border-emerald-500" placeholder="Tên thẻ mới, ví dụ: Khách VIP, Hỏi giá, Đã chốt" maxlength="30" data-testid="new-tag-name" @keydown.enter.prevent="addTag" />
          <div class="flex items-center gap-1">
            <button v-for="c in TAG_COLORS" :key="c" type="button" class="h-4 w-4 rounded-full ring-offset-1" :class="[tagStyle(c).dot, newColor === c ? 'ring-2 ring-slate-700' : '']" :aria-label="c" @click="newColor = c" />
          </div>
          <button class="inline-flex items-center gap-1 rounded-xl bg-emerald-600 px-3 py-2 text-xs font-bold text-white hover:bg-emerald-700" data-testid="new-tag-add" @click="addTag"><Plus class="h-3.5 w-3.5" /> Thêm</button>
        </div>
        <p v-if="tagErr" class="mt-2 rounded-lg bg-red-50 px-3 py-1.5 text-xs font-semibold text-red-700">{{ tagErr }}</p>
        <ul class="mt-3 divide-y divide-slate-100">
          <li v-for="t in inboxMeta.tags" :key="t.id" class="flex items-center gap-2 py-2 text-xs" data-testid="tag-row">
            <template v-if="editing === t.id">
              <input v-model="editName" class="min-w-0 flex-1 rounded-lg border border-slate-200 px-2.5 py-1.5 text-xs outline-none focus:border-emerald-500" maxlength="30" @keydown.enter.prevent="saveEdit" />
              <div class="flex items-center gap-1">
                <button v-for="c in TAG_COLORS" :key="c" type="button" class="h-3.5 w-3.5 rounded-full ring-offset-1" :class="[tagStyle(c).dot, editColor === c ? 'ring-2 ring-slate-700' : '']" :aria-label="c" @click="editColor = c" />
              </div>
              <button class="rounded-lg p-1.5 text-emerald-700 hover:bg-emerald-50" aria-label="Lưu" title="Lưu" @click="saveEdit"><Check class="h-4 w-4" /></button>
              <button class="rounded-lg p-1.5 text-slate-500 hover:bg-slate-100" aria-label="Huỷ" title="Huỷ" @click="editing = 0"><X class="h-4 w-4" /></button>
            </template>
            <template v-else>
              <span class="inline-flex items-center gap-1 rounded-md border px-1.5 py-0.5 text-[11px] font-bold" :class="tagStyle(t.color).chip"><span class="h-1.5 w-1.5 rounded-full" :class="tagStyle(t.color).dot" /><span data-i18n="skip">{{ t.name }}</span></span>
              <span class="flex-1 text-slate-400">{{ t.count }} khách</span>
              <button class="rounded-lg p-1.5 text-slate-500 hover:bg-slate-100" aria-label="Sửa" title="Sửa" @click="startEdit(t)"><Pencil class="h-3.5 w-3.5" /></button>
              <button class="rounded-lg p-1.5 text-rose-500 hover:bg-rose-50" aria-label="Xoá" title="Xoá" data-testid="tag-delete" @click="removeTag(t.id)"><Trash2 class="h-3.5 w-3.5" /></button>
            </template>
          </li>
        </ul>
        <p v-if="!inboxMeta.tags.length" class="mt-3 text-xs text-slate-400">Chưa có thẻ nào.</p>
      </section>
    </div>
  </div>
</template>
