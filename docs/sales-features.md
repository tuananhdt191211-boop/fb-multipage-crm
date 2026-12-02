# Tính năng bán hàng: mã giảm giá, thanh miễn phí ship, đếm ngược flash sale, popup mã giảm giá

Code: `backend-go/internal/handlers/shop_discounts.go` (mã giảm giá), `site_sales_blocks.go` (làm sạch 2 section), phần nối trong `shop_orders.go`;
web: `lib/discountCode.ts`, `lib/checkoutConfig.ts`, `components/store/{FreeShipBar,CountdownSection,DiscountPopup,DiscountsPanel}.vue`, `PublicCheckoutView.vue`.
Test: `shop_discounts_test.go` (Go, cần `TEST_DATABASE_URL`), `web-vue/scripts/e2e-sales.mjs` (trình duyệt thật; `SHOT=1` chụp màn hình).

## Mã giảm giá

Bảng `shop_discounts` (mỗi website một tập mã, `(storefront_id, code)` duy nhất): `kind` = `percent` (1–100) | `fixed` (số tiền VND) | `freeship`,
`min_subtotal`, `max_uses` (0 = không giới hạn), `used_count`, `starts_at` / `ends_at` (tuỳ chọn), `paused`, `note` (nội bộ). Mã chuẩn hoá **chữ HOA**,
`^[A-Z0-9][A-Z0-9_-]{2,31}$`; tối đa 200 mã / website. Chữ mã **không đổi được** sau khi tạo (đơn cũ đã lưu mã này).

**Cách tính (máy chủ, `ShopDiscount.compute`)** — không bao giờ tin số tiền từ trình duyệt:
`percent`: `tạm tính × % / 100` (làm tròn xuống); `fixed`: số tiền cố định; cả hai không vượt quá **tạm tính**. `freeship`: giảm đúng **phí ship** của đơn
(đơn đã miễn phí ship thì mã báo `no_shipping`). Tổng đơn = tạm tính + phí ship − giảm giá; `shipping_fee` vẫn ghi phí ship gốc, giảm giá ghi riêng
(`discount_code`, `discount_amount`). Thứ tự kiểm tra: tạm dừng → chưa bắt đầu → hết hạn → hết lượt → giỏ trống → đơn tối thiểu.

**Lý do lỗi là MÃ cố định** (`not_found`, `paused`, `not_started`, `expired`, `used_up`, `min_subtotal`, `no_shipping`) để trang khách dịch đúng ngôn ngữ của khách
(`dr_*` trong `lib/i18n.ts` / `i18nEn.ts`); câu tiếng Việt trong `error` chỉ là dự phòng.

**Lượt dùng** trừ **trong cùng transaction tạo đơn** bằng `UPDATE … WHERE used_count < max_uses AND paused = false` (nguyên tử: 6 đơn cùng lúc cho mã còn 1 lượt → đúng 1 đơn thành công,
các đơn còn lại rollback, kho không bị trừ). Huỷ đơn **hoàn lại** 1 lượt (một lần, cờ `shop_orders.discount_released`); mở lại đơn đã huỷ trừ lại.

**Đơn 0đ** (giảm 100% đơn đã miễn phí ship) chỉ đặt được bằng COD: PayPal / Stripe / VNPay không nhận 0đ.

API: công khai `GET /storefront/public/discount?slug&code&subtotal&shipping` (chỉ **xem trước**, trả `{valid, kind, value, discount}` hoặc `{valid:false, reason}`;
giới hạn 25 lần thử / 10 phút / IP để không dò mã); `POST /public/orders` nhận `discount_code`. Chủ shop: `GET|POST /sites/:id/discounts`, `PUT|DELETE /sites/:id/discounts/:did`
(ghi chỉ `OwnerOnly`: ảnh hưởng doanh thu). Mã của website khác luôn báo `not_found`.

**Trang thanh toán** (`PublicCheckoutView`): ô nhập mã, tự áp dụng mã đã lưu, tính lại khi đổi giỏ / phí ship (mã không còn đủ điều kiện thì gỡ; mã đã lưu mà trước đó thiếu đơn tối thiểu thì tự áp lại),
dòng "Giảm giá (MÃ)", gỡ mã. Mã đến từ: popup (lưu `localStorage pp_disc_<slug>`), hoặc link **`…/?discount=MÃ`** (cũng nhận `?coupon=`) — `captureDiscountFromUrl` chạy trong `loadPublicSite`
nên mở trang nào của website cũng nhớ mã, tiện gắn vào link quảng cáo. Mã hết hạn / không có / hết lượt thì bị quên luôn (không hỏi lại). Trang cảm ơn và chi tiết đơn của chủ shop hiện dòng giảm giá.
Quản lý ở tab **Mã giảm giá** của trang Đơn hàng (`DiscountsPanel.vue`): tạo / sửa / tạm dừng / xoá, số lượt dùng, sao chép mã và link tự áp mã.

## Thanh miễn phí ship

`FreeShipBar.vue`: "Mua thêm X để được miễn phí vận chuyển" + thanh tiến độ, dùng `free_ship_from` / `shipping_fee` trong cài đặt thanh toán (`GET /public/checkout-config`, nhớ 60 giây ở `lib/checkoutConfig.ts`).
Hiện ở **giỏ hàng trượt**, **trang giỏ hàng** và **trang thanh toán**; shop không đặt mức miễn phí (hoặc không thu phí ship) thì không hiện. Tính theo **tạm tính** (chưa trừ mã giảm giá).

## Section "Đếm ngược flash sale" (`countdown`)

Đồng hồ chạy tới **hạn THẬT** `end_at` (lưu giờ UTC; ô chọn ở bảng cài đặt theo múi giờ máy chủ shop đang dùng, có nút "Kết thúc sau 1 / 3 / 7 ngày"). **Cố ý không có kiểu "hết giờ lại reset cho mỗi khách"**
(đếm ngược giả tạo áp lực mua, trái với cách làm của repo với đánh giá giả). Hết giờ: `expired_mode = message` hiện dòng "đã kết thúc" (tuỳ chỉnh), `hide` ẩn section với khách
(trình chỉnh sửa vẫn thấy, mờ đi). Chưa đặt hạn: khách không thấy gì, trình chỉnh sửa nhắc đặt hạn. Đồng hồ dùng giờ máy khách (mốc tuyệt đối nên không lệch múi giờ).

## Section "Popup mã giảm giá" (`popup`)

Không chiếm chỗ trong trang; trên web thật tự hiện hộp thoại theo `trigger`: `delay` (sau N giây), `scroll` (khi cuộn tới N%), `exit` (chuột rời lên mép trên; điện thoại không có chuột → 20 giây).
Mỗi khách chỉ thấy lại sau `show_again_days` ngày (`localStorage pp_popup_<slug>_<id>`). `collect_email` bật: xin email (cùng API `/public/subscribe` với section Đăng ký email) rồi mới hiện mã;
tắt: hiện mã luôn. Mã hiện ra được lưu để thanh toán tự áp dụng. Bảng cài đặt gợi ý các mã đang chạy của website và **cảnh báo nếu gõ mã chưa tạo**.
Trong trình chỉnh sửa: thẻ nhỏ + nút "Xem thử popup" (xem thử **không** lưu email / mã / ghi nhớ gì).

## Gotcha

- Máy chủ làm sạch 2 section ở `sanitizeBlocksJSON` (`normalizeCountdown`, `normalizePopup`): `end_at` phải là RFC3339 hợp lệ (đổi về UTC), chọn giá trị lạ → mặc định, số ép vào khoảng, chuỗi cắt độ dài, mã popup phải đúng định dạng mã (không thì bỏ).
- Thêm khoá không phải chữ cho khách đọc vào `SKIP_KEYS` (`lib/i18n.ts`): `end_at`, `expired_mode`, `trigger`, **`code`** (nếu bị dịch thì khách gõ sai mã).
- GORM: `ShopDiscount.Paused` không đặt `default` (bool default → false thành true khi tạo); sửa mã dùng `Select("*").Omit(...)` để ghi cả giá trị 0 / false / nil.
- `GET /public/discount` nhận tạm tính / phí ship từ trình duyệt chỉ để **xem trước**; số tiền thật do `CreatePublicOrder` tính lại.
- Thêm bảng → `shop_discounts` đã nằm trong danh sách TRUNCATE của `product_media_test.go`; test phải reset `orderLimiter` / `discountLimiter`.
- Lỗi máy chủ trả `discount_error` (mã lý do) kèm `error`; trang thanh toán gỡ mã và báo bằng ngôn ngữ của khách.

## Chưa làm

Mã chỉ dùng một lần cho mỗi khách / email, mã áp cho một số sản phẩm hoặc danh mục, mã cộng dồn, tự động tặng mã (không cần nhập), báo cáo doanh thu theo mã, thông báo "vừa có người mua" (chỉ dùng đơn thật),
bán kèm / combo, xem nhanh sản phẩm, đếm ngược theo từng sản phẩm.
