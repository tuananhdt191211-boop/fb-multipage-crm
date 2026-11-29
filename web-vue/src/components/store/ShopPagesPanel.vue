<script setup lang="ts">
// Tab "Mua hàng" của trình chỉnh sửa: cài đặt trang giỏ hàng, trang cảm ơn sau khi đặt hàng và trang danh mục.
// Bố cục các trang này cố định theo giao diện của website; ở đây chỉ chỉnh vài ô. Đi theo bản nháp → xuất bản như mọi cài đặt khác.
import { ShoppingCart, PartyPopper, FolderTree } from 'lucide-vue-next'
import { CATEGORY_SORTS, type CategorySort, type ShopPages } from '../../lib/shopPages'

defineProps<{ shop: ShopPages; categoryCount: number; manageHref: string }>()

const lbl = 'text-[11px] font-bold text-slate-600'
const inp = 'w-full rounded-lg border border-slate-200 px-2.5 py-1.5 text-sm'
const sortLabels: Record<CategorySort, string> = {
  manual: 'Thứ tự chủ shop đặt (nổi bật)',
  newest: 'Mới nhất',
  price_asc: 'Giá thấp đến cao',
  price_desc: 'Giá cao đến thấp'
}
// Khách đổi được kiểu sắp xếp ngay trên trang danh mục; đây chỉ là kiểu mặc định khi mở trang
</script>

<template>
  <div class="space-y-4" data-testid="shop-panel">
    <p class="text-[11px] leading-relaxed text-slate-500">Giỏ hàng, trang cảm ơn và trang danh mục dùng bố cục cố định theo giao diện website (cùng đầu / chân trang). Ở đây bạn chỉnh các ô chữ xuất hiện trên các trang đó.</p>

    <!-- Giỏ hàng -->
    <section class="space-y-2 rounded-xl border border-slate-200 p-3">
      <h3 class="flex items-center gap-1.5 text-xs font-extrabold text-slate-800"><ShoppingCart class="h-3.5 w-3.5" /> Trang giỏ hàng</h3>
      <label class="block space-y-1">
        <span :class="lbl">Tiêu đề (để trống = “Giỏ hàng”)</span>
        <input v-model="shop.cart.title" maxlength="80" :class="inp" data-testid="shop-cart-title" />
      </label>
      <label class="block space-y-1">
        <span :class="lbl">Lời nhắn dưới tổng tiền (vd. chính sách đổi trả)</span>
        <textarea v-model="shop.cart.note" rows="2" maxlength="400" :class="inp" placeholder="Đổi trả miễn phí trong 7 ngày" data-testid="shop-cart-note" />
      </label>
      <label class="flex items-center gap-2 text-xs font-semibold text-slate-700"><input v-model="shop.cart.hide_related" type="checkbox" /> Ẩn gợi ý “Có thể bạn cũng thích”</label>
    </section>

    <!-- Trang cảm ơn -->
    <section class="space-y-2 rounded-xl border border-slate-200 p-3">
      <h3 class="flex items-center gap-1.5 text-xs font-extrabold text-slate-800"><PartyPopper class="h-3.5 w-3.5" /> Trang cảm ơn (sau khi đặt hàng)</h3>
      <label class="block space-y-1">
        <span :class="lbl">Tiêu đề (để trống = “Cảm ơn bạn đã đặt hàng!”)</span>
        <input v-model="shop.thanks.title" maxlength="100" :class="inp" data-testid="shop-thanks-title" />
      </label>
      <label class="block space-y-1">
        <span :class="lbl">Lời cảm ơn / hướng dẫn thêm</span>
        <textarea v-model="shop.thanks.message" rows="3" maxlength="800" :class="inp" placeholder="Cảm ơn bạn đã tin tưởng shop! Nhân viên sẽ gọi xác nhận trong vòng 30 phút." data-testid="shop-thanks-message" />
      </label>
      <div class="grid grid-cols-2 gap-2">
        <label class="block space-y-1">
          <span :class="lbl">Nút phụ: chữ</span>
          <input v-model="shop.thanks.cta_label" maxlength="40" :class="inp" placeholder="Nhắn Zalo cho shop" data-testid="shop-thanks-cta-label" />
        </label>
        <label class="block space-y-1">
          <span :class="lbl">Nút phụ: liên kết</span>
          <input v-model="shop.thanks.cta_link" list="pp-page-links" :class="inp" placeholder="https://zalo.me/..." data-testid="shop-thanks-cta-link" />
        </label>
      </div>
      <label class="flex items-center gap-2 text-xs font-semibold text-slate-700"><input v-model="shop.thanks.hide_related" type="checkbox" /> Ẩn gợi ý sản phẩm</label>
      <p class="text-[11px] text-slate-400">Địa chỉ trang: /order/&lt;mã đơn&gt; (dùng được làm trang “chuyển đổi” khi chạy quảng cáo).</p>
    </section>

    <!-- Danh mục -->
    <section class="space-y-2 rounded-xl border border-slate-200 p-3">
      <h3 class="flex items-center gap-1.5 text-xs font-extrabold text-slate-800"><FolderTree class="h-3.5 w-3.5" /> Trang danh mục</h3>
      <label class="block space-y-1">
        <span :class="lbl">Sắp xếp mặc định</span>
        <select v-model="shop.category.default_sort" :class="inp" data-testid="shop-category-sort">
          <option v-for="m in CATEGORY_SORTS" :key="m" :value="m">{{ sortLabels[m] }}</option>
        </select>
      </label>
      <p class="text-[11px] leading-relaxed text-slate-500">
        {{ categoryCount ? `Website có ${categoryCount} danh mục.` : 'Website chưa có danh mục.' }}
        Tạo / sửa danh mục và chọn sản phẩm cho từng danh mục ở trang
        <router-link :to="manageHref" class="font-bold text-indigo-600 hover:underline" data-testid="shop-manage-categories">Sản phẩm → Danh mục</router-link>.
        Để liên kết tới một danh mục từ menu hoặc nút, chọn mục “category:…” trong gợi ý của ô liên kết.
      </p>
    </section>
  </div>
</template>
