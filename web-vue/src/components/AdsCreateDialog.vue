<script setup lang="ts">
// Tạo chiến dịch mới. Chiến dịch luôn được tạo ở trạng thái tắt, nên bấm Tạo chưa tốn tiền.
import { computed, onMounted, ref, watch } from 'vue'
import { ImagePlus, Loader2, X } from 'lucide-vue-next'
import { adsApi, dayBack, money, platformName, type AdAccount, type AdGoal, type AdPlace, type AdPost } from '../lib/ads'

const props = defineProps<{ accounts: AdAccount[] }>()
const emit = defineEmits<{ close: []; created: [account: AdAccount] }>()

const accountId = ref(props.accounts[0].id)
const account = computed(() => props.accounts.find((a) => a.id === accountId.value)!)
const isMeta = computed(() => account.value.platform === 'meta')

const goals = computed<{ key: AdGoal; label: string; hint: string }[]>(() =>
  isMeta.value
    ? [
        { key: 'messages', label: 'Nhận tin nhắn', hint: 'Khách bấm vào quảng cáo là mở Messenger của Trang.' },
        { key: 'post', label: 'Tăng tương tác bài viết', hint: 'Quảng cáo một bài đã đăng trên Trang.' },
        { key: 'traffic', label: 'Đưa khách vào website', hint: 'Tối ưu lượt nhấp vào đường dẫn của bạn.' },
        { key: 'sales', label: 'Bán hàng trên website', hint: 'Tối ưu lượt mua. Website phải gắn pixel và có sự kiện mua hàng.' }
      ]
    : [
        { key: 'clicks', label: 'Nhiều lượt nhấp', hint: 'Quảng cáo tìm kiếm, hợp khi mới chạy và chưa có chuyển đổi.' },
        { key: 'conversions', label: 'Nhiều chuyển đổi', hint: 'Tài khoản Google Ads phải cài theo dõi chuyển đổi trước.' }
      ]
)
const goal = ref<AdGoal>('messages')
const name = ref('')
const budget = ref<number | null>(null)
const endDate = ref('')
const url = ref('')
const places = ref<AdPlace[]>([])

// Facebook
const pages = ref<{ id: string; name: string }[]>([])
const pixels = ref<{ id: string; name: string }[]>([])
const pageId = ref('')
const pixelId = ref('')
const posts = ref<AdPost[]>([])
const postId = ref('')
const text = ref('')
const headline = ref('')
const cta = ref('SHOP_NOW')
const image = ref('') // data URL JPEG
const ageMin = ref(18)
const ageMax = ref(65)
const gender = ref('')

// Google: mỗi dòng một mục
const headlines = ref('')
const descriptions = ref('')
const keywords = ref('')
const match = ref('PHRASE')
const lines = (s: string) => s.split('\n').map((x) => x.trim()).filter(Boolean)
const tooLong = (s: string, n: number) => lines(s).filter((x) => [...x].length > n)

const error = ref('')
const saving = ref(false)
const loadingInfo = ref(false)
const loadingPosts = ref(false)
const apiErr = (e: any, fb: string) => e?.response?.data?.error || fb

// Đổi tài khoản / Trang liên tục: chỉ nhận câu trả lời của lần chọn mới nhất
async function loadAccount() {
  const id = accountId.value
  goal.value = goals.value[0].key
  places.value = [isMeta.value ? { id: 'VN', name: 'Việt Nam', type: 'country' } : { id: '2704', name: 'Việt Nam', type: 'country' }]
  pages.value = pixels.value = posts.value = []
  pageId.value = pixelId.value = postId.value = error.value = ''
  found.value = []
  if (!isMeta.value) return
  loadingInfo.value = true
  try {
    const o = await adsApi.createOptions(id)
    if (id !== accountId.value) return
    pages.value = o.pages
    pixels.value = o.pixels
    pageId.value = o.pages[0]?.id || ''
    pixelId.value = o.pixels[0]?.id || ''
  } catch (e) {
    if (id === accountId.value) error.value = apiErr(e, 'Không tải được danh sách Trang.')
  } finally {
    if (id === accountId.value) loadingInfo.value = false
  }
}

async function loadPosts() {
  posts.value = []
  postId.value = ''
  if (goal.value !== 'post' || !pageId.value) return
  const key = `${accountId.value}|${pageId.value}`
  const current = () => key === `${accountId.value}|${pageId.value}`
  loadingPosts.value = true
  error.value = ''
  try {
    const list = await adsApi.posts(accountId.value, pageId.value)
    if (current()) posts.value = list
  } catch (e) {
    if (current()) error.value = apiErr(e, 'Không tải được bài viết.')
  } finally {
    if (current()) loadingPosts.value = false
  }
}
watch(accountId, loadAccount)
watch([goal, pageId], loadPosts)

// ---- Khu vực hiển thị
const placeQuery = ref('')
const found = ref<AdPlace[]>([])
const searching = ref(false)
async function findPlaces() {
  if (!placeQuery.value.trim() || searching.value) return
  searching.value = true
  error.value = ''
  try {
    found.value = await adsApi.locations(accountId.value, placeQuery.value.trim())
    if (!found.value.length) error.value = 'Không tìm thấy khu vực này. Hãy thử tên khác.'
  } catch (e) {
    error.value = apiErr(e, 'Không tìm được khu vực.')
  } finally {
    searching.value = false
  }
}
function addPlace(p: AdPlace) {
  // Chọn tỉnh / thành thì bỏ "cả nước" đi, nếu không quảng cáo vẫn chạy toàn quốc
  const rest = p.type === 'country' ? places.value : places.value.filter((x) => x.type !== 'country')
  if (!rest.some((x) => x.id === p.id)) places.value = [...rest, p]
  found.value = []
  placeQuery.value = ''
}

// ---- Ảnh: thu nhỏ và đổi sang JPG ngay trên máy khách để gửi nhanh, nhận được cả WebP
async function pickImage(ev: Event) {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  error.value = ''
  try {
    const bmp = await createImageBitmap(file)
    const k = Math.min(1, 2048 / Math.max(bmp.width, bmp.height))
    const cv = document.createElement('canvas')
    cv.width = Math.round(bmp.width * k)
    cv.height = Math.round(bmp.height * k)
    const g = cv.getContext('2d')!
    g.fillStyle = '#fff'
    g.fillRect(0, 0, cv.width, cv.height)
    g.drawImage(bmp, 0, 0, cv.width, cv.height)
    image.value = cv.toDataURL('image/jpeg', 0.9)
  } catch {
    error.value = 'Không đọc được ảnh này. Hãy chọn ảnh JPG hoặc PNG.'
  }
}

const needsUrl = computed(() => !isMeta.value || goal.value === 'traffic' || goal.value === 'sales')

async function submit() {
  if (saving.value) return
  saving.value = true
  error.value = ''
  const a = account.value
  try {
    await adsApi.create(a.id, {
      goal: goal.value,
      name: name.value,
      budget: Number(budget.value) || 0,
      end_date: endDate.value,
      places: places.value,
      url: needsUrl.value ? url.value.trim() : '',
      page_id: pageId.value,
      post_id: postId.value,
      pixel_id: pixelId.value,
      text: text.value,
      headline: headline.value,
      cta: cta.value,
      image: goal.value === 'post' || !isMeta.value ? null : image.value.split(',')[1] || null,
      age_min: Number(ageMin.value) || 0,
      age_max: Number(ageMax.value) || 0,
      gender: gender.value,
      headlines: lines(headlines.value),
      descriptions: lines(descriptions.value),
      keywords: lines(keywords.value),
      match: match.value
    })
    emit('created', a)
  } catch (e) {
    error.value = apiErr(e, 'Không tạo được chiến dịch. Hãy bấm Làm mới để kiểm tra trước khi thử lại.')
  } finally {
    saving.value = false
  }
}

function close() {
  if (saving.value) return
  if ((name.value || text.value || headlines.value) && !window.confirm('Đóng và bỏ nội dung đang nhập?')) return
  emit('close')
}
onMounted(loadAccount)

const input = 'w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-sm font-normal'
const label = 'block space-y-1.5 text-sm font-bold'
</script>

<template>
  <div class="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/50 p-4" @keydown.esc="close">
    <form role="dialog" aria-modal="true" aria-label="Tạo chiến dịch" class="flex max-h-[92vh] w-full max-w-2xl flex-col rounded-2xl bg-white" data-testid="create-dialog" @submit.prevent="submit">
      <div class="flex items-center justify-between border-b border-slate-100 px-5 py-4">
        <h2 class="text-base font-extrabold">Tạo chiến dịch</h2>
        <button type="button" class="rounded-lg p-1.5 text-slate-500 hover:bg-slate-100" aria-label="Đóng" @click="close"><X class="h-4 w-4" /></button>
      </div>

      <div class="space-y-5 overflow-y-auto px-5 py-4">
        <label :class="label">
          <span>Tài khoản quảng cáo</span>
          <select v-model.number="accountId" :class="input" data-testid="create-account" data-i18n="skip"><option v-for="a in accounts" :key="a.id" :value="a.id">{{ platformName(a.platform) }} · {{ a.name }}</option></select>
        </label>

        <fieldset class="space-y-1.5">
          <legend class="text-sm font-bold">Mục tiêu</legend>
          <div class="grid gap-2 sm:grid-cols-2">
            <label v-for="g in goals" :key="g.key" class="flex cursor-pointer gap-2 rounded-xl border p-3" :class="goal === g.key ? 'border-emerald-500 bg-emerald-50' : 'border-slate-200 hover:bg-slate-50'">
              <input v-model="goal" type="radio" name="goal" :value="g.key" class="mt-0.5 accent-emerald-600" :data-testid="`goal-${g.key}`" />
              <span><span class="block text-sm font-bold">{{ g.label }}</span><span class="block text-xs text-slate-600">{{ g.hint }}</span></span>
            </label>
          </div>
        </fieldset>

        <label :class="label"><span>Tên chiến dịch</span><input v-model="name" required maxlength="200" :class="input" data-testid="create-name" /></label>

        <!-- Facebook -->
        <template v-if="isMeta">
          <div v-if="loadingInfo" class="flex items-center gap-2 text-sm text-slate-500"><Loader2 class="h-4 w-4 animate-spin" /> Đang tải danh sách Trang...</div>
          <p v-else-if="!pages.length" class="rounded-xl bg-amber-50 px-3 py-2 text-sm text-amber-900">Chưa thấy Trang nào. Hãy gán Trang cho người dùng hệ thống trong Cài đặt doanh nghiệp Meta, rồi tạo lại token.</p>
          <label v-else :class="label"><span>Trang Facebook</span><select v-model="pageId" :class="input" data-testid="create-page"><option v-for="p in pages" :key="p.id" :value="p.id" data-i18n="skip">{{ p.name }}</option></select></label>

          <div v-if="goal === 'post'" class="space-y-1.5">
            <div class="text-sm font-bold">Bài viết</div>
            <div v-if="loadingPosts" class="flex items-center gap-2 text-sm text-slate-500"><Loader2 class="h-4 w-4 animate-spin" /> Đang tải bài viết...</div>
            <p v-else-if="!posts.length" class="text-sm text-slate-500">Trang này chưa có bài viết nào.</p>
            <div v-else class="max-h-64 space-y-1.5 overflow-y-auto rounded-xl border border-slate-200 p-2">
              <label v-for="p in posts" :key="p.id" class="flex cursor-pointer items-center gap-3 rounded-lg p-2" :class="postId === p.id ? 'bg-emerald-50' : 'hover:bg-slate-50'">
                <input v-model="postId" type="radio" name="post" :value="p.id" class="accent-emerald-600" :data-testid="`post-${p.id}`" />
                <img v-if="p.image" :src="p.image" alt="" class="h-12 w-12 shrink-0 rounded-lg object-cover" />
                <span class="min-w-0"><span class="line-clamp-2 text-sm" data-i18n="skip">{{ p.text || '—' }}</span><span class="text-xs text-slate-500" data-i18n="skip">{{ new Date(p.created).toLocaleDateString('vi-VN') }}</span></span>
              </label>
            </div>
          </div>

          <template v-else>
            <label :class="label"><span>Nội dung quảng cáo</span><textarea v-model="text" rows="4" required maxlength="5000" :class="input" data-testid="create-text" /></label>
            <label :class="label"><span>Tiêu đề (không bắt buộc)</span><input v-model="headline" maxlength="255" :class="input" data-testid="create-headline" /></label>
            <div class="space-y-1.5">
              <div class="text-sm font-bold">Ảnh quảng cáo</div>
              <label class="flex cursor-pointer items-center gap-3 rounded-xl border border-dashed border-slate-300 p-3 text-sm hover:bg-slate-50">
                <img v-if="image" :src="image" alt="Ảnh đã chọn" class="h-20 w-20 rounded-lg object-cover" data-testid="create-preview" />
                <ImagePlus v-else class="h-6 w-6 text-slate-400" />
                <span class="font-bold text-emerald-700">{{ image ? 'Đổi ảnh' : 'Chọn ảnh' }}</span>
                <input type="file" accept="image/*" class="sr-only" data-testid="create-image" @change="pickImage" />
              </label>
              <p class="text-xs text-slate-500">Nên dùng ảnh vuông, từ 1080 x 1080.</p>
            </div>
            <label v-if="goal === 'sales'" :class="label">
              <span>Pixel</span>
              <select v-if="pixels.length" v-model="pixelId" :class="input"><option v-for="p in pixels" :key="p.id" :value="p.id" data-i18n="skip">{{ p.name }}</option></select>
              <span v-else class="block text-sm font-normal text-amber-700">Tài khoản này chưa có pixel. Hãy tạo pixel trong Trình quản lý sự kiện của Meta.</span>
            </label>
            <label v-if="needsUrl" :class="label">
              <span>Nút kêu gọi</span>
              <select v-model="cta" :class="input"><option value="SHOP_NOW">Mua ngay</option><option value="ORDER_NOW">Đặt hàng ngay</option><option value="LEARN_MORE">Tìm hiểu thêm</option><option value="SIGN_UP">Đăng ký</option><option value="CONTACT_US">Liên hệ</option></select>
            </label>
          </template>
        </template>

        <!-- Google -->
        <template v-else>
          <label :class="label">
            <span>Từ khoá, mỗi dòng một từ</span>
            <textarea v-model="keywords" rows="4" required :class="input" data-testid="create-keywords" />
          </label>
          <label :class="label">
            <span>Kiểu khớp từ khoá</span>
            <select v-model="match" :class="input"><option value="PHRASE">Khớp cụm từ (nên dùng)</option><option value="EXACT">Khớp chính xác, ít người xem hơn</option><option value="BROAD">Khớp rộng, nhiều người xem hơn</option></select>
          </label>
          <label :class="label">
            <span>Tiêu đề, mỗi dòng một tiêu đề (3 đến 15 dòng, tối đa 30 ký tự)</span>
            <textarea v-model="headlines" rows="4" required :class="input" data-testid="create-headlines" />
            <span v-if="tooLong(headlines, 30).length" class="block text-xs text-rose-600"><span>Dài quá 30 ký tự:</span> <span data-i18n="skip">{{ tooLong(headlines, 30).join(' | ') }}</span></span>
          </label>
          <label :class="label">
            <span>Mô tả, mỗi dòng một mô tả (2 đến 4 dòng, tối đa 90 ký tự)</span>
            <textarea v-model="descriptions" rows="3" required :class="input" data-testid="create-descriptions" />
            <span v-if="tooLong(descriptions, 90).length" class="block text-xs text-rose-600"><span>Dài quá 90 ký tự:</span> <span data-i18n="skip">{{ tooLong(descriptions, 90).join(' | ') }}</span></span>
          </label>
        </template>

        <label v-if="needsUrl" :class="label"><span>Đường dẫn trang đích</span><input v-model="url" type="url" required placeholder="https://" :class="input" data-testid="create-url" /></label>

        <div class="space-y-1.5">
          <div class="text-sm font-bold">Khu vực hiển thị</div>
          <div class="flex flex-wrap gap-1.5" data-testid="places">
            <span v-for="p in places" :key="p.id" class="inline-flex items-center gap-1 rounded-full bg-slate-100 py-1 pl-3 pr-1.5 text-xs font-bold"><span data-i18n="skip">{{ p.name }}</span><button type="button" class="rounded-full p-0.5 hover:bg-slate-200" aria-label="Bỏ khu vực" @click="places = places.filter((x) => x.id !== p.id)"><X class="h-3 w-3" /></button></span>
          </div>
          <div class="flex gap-2">
            <input v-model="placeQuery" placeholder="Tìm tỉnh, thành phố, quốc gia" aria-label="Tìm khu vực" :class="input" data-testid="place-query" @keydown.enter.prevent="findPlaces" />
            <button type="button" class="inline-flex shrink-0 items-center gap-2 rounded-xl border border-slate-200 px-4 py-2 text-sm font-bold hover:bg-slate-50 disabled:opacity-50" :disabled="searching || !placeQuery.trim()" data-testid="place-find" @click="findPlaces"><Loader2 v-if="searching" class="h-4 w-4 animate-spin" /> Tìm</button>
          </div>
          <ul v-if="found.length" class="max-h-44 divide-y divide-slate-100 overflow-y-auto rounded-xl border border-slate-200">
            <li v-for="p in found" :key="p.id"><button type="button" class="w-full px-3 py-2 text-left text-sm hover:bg-slate-50" data-testid="place-result" data-i18n="skip" @click="addPlace(p)">{{ p.name }}</button></li>
          </ul>
        </div>

        <div v-if="isMeta" class="grid gap-3 sm:grid-cols-3">
          <label :class="label"><span>Từ tuổi</span><input v-model.number="ageMin" type="number" min="18" max="65" required :class="input" /></label>
          <label :class="label"><span>Đến tuổi</span><input v-model.number="ageMax" type="number" min="18" max="65" required :class="input" /></label>
          <label :class="label"><span>Giới tính</span><select v-model="gender" :class="input"><option value="">Tất cả</option><option value="female">Nữ</option><option value="male">Nam</option></select></label>
        </div>

        <div class="grid gap-3 sm:grid-cols-2">
          <label :class="label">
            <span>Ngân sách mỗi ngày</span>
            <input v-model.number="budget" type="number" min="0" step="any" required :class="input" data-testid="create-budget" />
            <span v-if="budget" class="block text-xs font-normal text-slate-600" data-i18n="skip">{{ money(Number(budget), account.currency) }}</span>
          </label>
          <label :class="label"><span>Ngày kết thúc (không bắt buộc)</span><input v-model="endDate" type="date" :min="dayBack(0)" :class="input" /></label>
        </div>
        <p class="text-xs text-slate-500">Quảng cáo tuyển dụng, nhà đất, tài chính hoặc chính trị phải khai báo riêng. Hãy tạo các loại này trong trình quản lý của Facebook hoặc Google.</p>
      </div>

      <div class="space-y-3 border-t border-slate-100 px-5 py-4">
        <p v-if="error" role="alert" class="rounded-xl bg-rose-50 px-4 py-2 text-sm font-semibold text-rose-600" data-testid="create-error">{{ error }}</p>
        <div class="flex flex-wrap items-center justify-between gap-3">
          <p class="text-sm text-slate-600">Chiến dịch được tạo ở trạng thái tắt. Bạn bật thì mới bắt đầu tốn tiền.</p>
          <button class="ml-auto inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-4 py-2 text-sm font-bold text-white hover:bg-emerald-700 disabled:opacity-50" :disabled="saving || !places.length" data-testid="create-save"><Loader2 v-if="saving" class="h-4 w-4 animate-spin" /> {{ saving ? 'Đang tạo...' : 'Tạo chiến dịch' }}</button>
        </div>
      </div>
    </form>
  </div>
</template>
