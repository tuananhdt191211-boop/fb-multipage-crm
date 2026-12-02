# Thanh toán thủ công: Zelle, Venmo, Check

Cho khách (thường ở Mỹ) trả bằng Zelle / Venmo / Check. Khách tự chuyển tiền rồi **bắt buộc** nhập tên của mình trên giao dịch và
gửi ảnh; chủ shop xem ảnh, đối chiếu với tiền đã nhận rồi bấm xác nhận. Không có cổng thanh toán nào xác nhận tự động.

Code: `backend-go/internal/handlers/shop_manual_pay.go` (+ phần nối trong `shop_orders.go`), giao diện khách ở
`PublicCheckoutView.vue` / `PublicOrderView.vue`, giao diện chủ shop ở `SiteOrdersView.vue`.
Test: `shop_manual_pay_test.go` (Go, cần `TEST_DATABASE_URL`), `web-vue/scripts/e2e-manual-pay.mjs` (trình duyệt thật).

## Chủ shop cài đặt (tab "Thanh toán & ship")

Mỗi cách (Zelle / Venmo / Check) có: bật/tắt, **ảnh QR** (chọn từ thư viện ảnh hoặc tải lên), **tên tài khoản** (`*_account`, bắt buộc
khi bật; Check là tên ghi ở dòng "trả cho"), **lời nhắn** (không bắt buộc; địa chỉ nhận check nếu có thì ghi ở đây).
Riêng **Zelle** có thêm **số điện thoại hoặc Gmail** nhận tiền (`zelle_contact`, bắt buộc khi bật, đúng dạng email hoặc 7 – 15 chữ số;
Venmo / Check không có ô này, máy chủ bỏ qua nếu gửi lên). Giao diện kiểm tra trước khi gửi, máy chủ kiểm tra lại (`cleanManual`).
Cấu hình đã lưu trước khi có luật này (vd. chỉ có QR) vẫn chạy cho tới khi chủ shop lưu lại (`manualReady` cố ý dễ tính).
Đổi tài khoản / QR lúc nào cũng được, khách thấy ngay (`GET /public/checkout-config` trả `zelle` / `venmo` / `check`, `null` nếu tắt).
Khách thấy từng dòng có nút sao chép: tên tài khoản (Check: "Make the check payable to"), và với Zelle thêm số điện thoại / Gmail.

**Ảnh QR / hướng dẫn** (`*_qr_url`) hiện **to** ở trên cùng khung thanh toán (tối đa ~430px trên máy tính, full chiều ngang trên điện thoại);
bấm vào ảnh thì mở khung phóng to toàn màn hình (`components/store/ImageZoom.vue`: bấm nền / nút X / Esc để đóng). Ảnh tải lên qua thư viện ảnh
được nén tối đa 1920px nên chủ shop nên dùng ảnh gốc rõ nét (≥ 800px).
**Check** có thêm **2 ảnh check mẫu** (`check_sample_front_url`, `check_sample_back_url`, không bắt buộc) để khách xem cách điền và chụp;
hiện xếp dọc, mỗi ảnh full chiều ngang để đọc được chữ trên tờ check, bấm để phóng to. Chỉ Check có ảnh mẫu (Zelle / Venmo bị bỏ nếu gửi lên).
Link ảnh đi qua `safeMediaURL` (chỉ http(s) hoặc đường dẫn tương đối).
Đơn lưu lại thông tin khách đã thấy lúc đặt (`shop_orders.pay_to` = `Tên · số điện thoại/Gmail`), nên đã đổi cổng vẫn đối chiếu được đơn cũ.

Bật Zelle / Venmo / Check **không** ép phải bật COD: nếu chỉ bật các cách này thì COD tự tắt (`anyManualReady`).

## Luồng của khách

1. Chọn Zelle / Venmo / Check → thấy số tiền **USD** phải chuyển (tỉ giá hôm nay, cùng nguồn máy chủ dùng khi chốt đơn),
   QR + tài khoản + lời nhắn của shop.
2. Chuyển tiền (Check: viết và ký check), rồi nhập **tên của mình** (tên tài khoản Zelle / Venmo, hoặc tên in trên check) và gửi ảnh:
   - Zelle / Venmo: 1 ảnh chụp màn hình chuyển tiền thành công (`side = proof`).
   - Check: ảnh **2 mặt** (`front` + `back`).
3. Ảnh tải lên **ngay khi chọn** (`POST /public/payment-proofs`, multipart `slug`, `side`, `file`, `replace?`) và trả về mã `ref` ngẫu nhiên.
   Đơn (`POST /public/orders`) chỉ gửi `payer_name` + `proof_refs`. Máy chủ kiểm tra lại khi tạo đơn (`validateManualPayment`):
   tên ≥ 2 ký tự, ảnh đúng mặt, chưa gắn vào đơn nào, thuộc đúng website. Gọi API trực tiếp cũng không bỏ qua được.
4. Đổi giữa Zelle / Venmo / Check thì giao diện bỏ ảnh cũ (ảnh của app này không dùng cho app kia).
5. Trang đơn hàng báo "đã nhận ảnh, chờ shop xác nhận", không có nút "Thanh toán lại".

## Trạng thái đơn & kho

- Đơn tạo với `payment_status = pending`, `status = new`; **kho trừ ngay khi đặt** (như COD, vì khách đã chuyển tiền); huỷ đơn thì hoàn kho,
  mở lại thì trừ lại.
- Chủ shop mở đơn → xem tên + ảnh → "Xác nhận đã nhận tiền" (`PATCH /orders/:oid {payment_status:"paid"}`) → `paid` + `paid_at`
  và gửi sự kiện Purchase về Meta / GA4 (một lần mỗi đơn). Trước khi xác nhận thì **không** bắn Purchase.
- Số tiền USD chốt lúc đặt nằm ở `currency` / `foreign_minor` (như PayPal / Stripe). Nếu lúc đó lấy không được tỉ giá thì vẫn nhận đơn
  (chủ shop nhìn số tiền trên ảnh).

## Ảnh minh chứng là dữ liệu riêng tư

Ảnh check có số tài khoản + routing; ảnh chuyển khoản có tên và số tiền. Vì vậy:

- Lưu trong bảng riêng `order_payment_proofs` (PostgreSQL, cột `data`), **không** đi qua thư viện ảnh công khai (`site_media` / R2).
- Chỉ chủ shop đã đăng nhập xem được: `GET /storefront/sites/:id/orders/:oid/proofs/:pid` (kiểm tra đúng website + đúng đơn),
  trả `Cache-Control: private, no-store`. Giao diện tải bằng axios (blob) vì thẻ `<img>` không gửi được token.
- Giao diện nén ảnh về JPEG ≤ ~1,9MB trước khi gửi (`prepareProofImage`); việc vẽ lại qua canvas cũng xoá EXIF (vị trí GPS).
  Máy chủ nhận tối đa 2MB, chỉ nhận JPG / PNG / WEBP / GIF (nhận dạng theo nội dung).
- Chống làm đầy database: tối đa 12 ảnh / 10 phút / IP, tối đa 60 ảnh chưa gắn đơn mỗi website; ảnh mồ côi (khách tải lên rồi bỏ đi)
  bị xoá sau 6 giờ ở lần tải lên kế tiếp.
- Hiện **chưa có** cơ chế tự xoá ảnh của đơn cũ: mỗi ảnh thường 100 – 500KB, theo dõi dung lượng Neon nếu bán nhiều.

## Số điện thoại

Số điện thoại chỉ nhận số Việt Nam (`phoneRe`). Với Zelle / Venmo / Check, máy chủ nhận thêm số quốc tế
(`+1 (415) 555-1234` → `+14155551234`, 7 – 15 chữ số, `intlPhoneRe`). COD / VNPay / PayPal / Stripe vẫn dùng quy tắc cũ.

## Gotcha

- **e2e trên Windows:** `npx vite preview` chạy qua `cmd.exe`, `p.kill()` một mình để sót server giữ cổng 4275 và phục vụ bản build CŨ ở lần chạy sau
  (số đo / kết quả sai mà không báo lỗi). Script đã tắt cả cây tiến trình bằng `taskkill /T /F`; các e2e khác (`e2e-ad-tracking`, `e2e-reviews`) còn kiểu cũ,
  nếu kết quả lạ thì kiểm tra cổng bằng `Get-NetTCPConnection -LocalPort <cổng>`. `SHOT=1` chụp màn hình trang thanh toán (`shot-*.png`) để xem bằng mắt.
- Thêm bảng mới → đã thêm `order_payment_proofs` vào danh sách TRUNCATE trong `product_media_test.go` và reset `proofLimiter`.
- Mỗi lần gọi tạo đơn (kể cả lỗi) đều tính vào giới hạn 8 đơn / 10 phút / IP: test phải reset `orderLimiter` trước mỗi lần gọi.
- ID ảnh minh chứng và ID `site_media` là hai dãy số khác nhau (đừng dùng một cái để thử cái kia).
- Thêm chuỗi tiếng Việt mới ở giao diện quản trị → `npm run i18n:extract`, `--missing`, `--merge`, `i18n:check`.
  Chữ của web khách nằm ở `lib/i18n.ts` (`mp_*`, `method_*`, `*_desc`) và `lib/i18nEn.ts`.
