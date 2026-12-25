# Theo dõi quảng cáo (Facebook / Google)

Dành cho chủ shop chạy quảng cáo: gửi **đơn hàng thật** về Facebook và Google để thuật toán tối ưu đúng người mua, và biết đơn đến từ chiến dịch nào.

Trang quản trị: **Website bán hàng → nút "Quảng cáo"** của từng website (`TrackingDialog.vue`). Chỉ chủ tài khoản được lưu.

## Cách hoạt động

```
khách ──▶ web bán hàng ──(pixel, nếu đã đồng ý cookie)──▶ Meta Pixel / GA4 / Google Ads      (ViewContent, AddToCart, InitiateCheckout, Purchase)
khách đặt hàng ──(attr: fbc, fbp, gclid, ga_client, consent)──▶ POST /storefront/public/orders ──▶ shop_orders.attr_json
máy chủ ──(Purchase, đã băm email / SĐT)──▶ Meta Conversions API + GA4 Measurement Protocol        (site_tracking.go)
```

- **Loại trùng:** pixel trên trình duyệt và máy chủ dùng cùng mã — Meta `eventID = purchase_<mã đơn>`, GA4 `transaction_id = <mã đơn>`.
- **Khi nào gửi Purchase từ máy chủ:** đơn COD ngay khi đặt; đơn trả trước (VNPay / PayPal / Stripe) khi đã thanh toán
  (`markOrderPaid`, IPN VNPay). Mỗi đơn đúng một lần (`shop_orders.ads_sent`: `sending` → `done` / `failed` / `skipped`; `ads_log` ghi kết quả).
  Website chưa cấu hình thì không đánh dấu gì (đơn cũ không bị gửi bù).
- **Đồng ý cookie** (`consent_mode`): `auto` (mặc định — hỏi khách ở EU / EEA / Anh / Thuỵ Sĩ hoặc khi không đoán được nước), `always`, `off`.
  Chưa đồng ý (hoặc "Do Not Track" / Global Privacy Control) ⇒ không nạp pixel, không lưu mã click, đơn gửi `consent=false` và máy chủ **không gửi gì**.
  Chế độ `off` luôn gửi.
- **Mã click:** `fbclid` → `fbc` (`fb.1.<ms>.<fbclid>`), cookie `_fbp`, `gclid / gbraid / wbraid / ttclid`, `client_id` + `session_id` của GA4 (cookie `_ga`, `_ga_<ID>`).
  Lưu 90 ngày trong trình duyệt (chỉ sau khi đồng ý). IP + trình duyệt của khách lúc đặt cũng được lưu trong `attr_json` để gửi kèm.
- **Riêng tư:** chỉ email / SĐT / họ tên **đã băm SHA-256** (chuẩn hoá theo Meta: email chữ thường; SĐT chỉ số, số VN `0…` → `84…`) rời máy chủ.
  Khoá bí mật (token Conversions API, API secret GA4) mã hoá bằng `security.EncryptSecret`, không bao giờ trả về trình duyệt.

## Cài đặt

| Mục | Lấy ở đâu |
|---|---|
| Pixel ID + Access Token Conversions API | Events Manager → Pixel → Cài đặt → Conversions API → tạo access token |
| Test Event Code | Events Manager → Test events (chỉ dùng cho nút **Gửi thử**) |
| GA4 Measurement ID + API secret | GA4 → Admin → Data streams → chọn luồng web → Measurement Protocol API secrets |
| Google Ads ID (`AW-…`) + nhãn chuyển đổi | Google Ads → Goals → Conversions → chuyển đổi "Mua hàng" → Tag setup |

Nút **Gửi thử** gửi một đơn giả: Meta nhận kèm `test_event_code` (không tính vào số liệu thật), GA4 đi qua endpoint `/debug/mp/collect` và báo lỗi cấu hình. Danh sách **"Đơn hàng gửi gần đây"** cho biết đơn nào đã gửi / lỗi / bỏ qua.

Tab **Tạo link quảng cáo** sinh tham số UTM đúng macro của từng nền tảng (Facebook `{{campaign.name}}`, Google ValueTrack `{campaignid}`, TikTok `__CAMPAIGN_NAME__`).
Tên chiến dịch Facebook khớp với chi phí nhập tay ở trang Thống kê (ghép theo `utm_campaign`).

## Mã tuỳ chỉnh (GTM, TikTok…) — chỉ trên tên miền riêng

Website dạng `/s/<slug>` **dùng chung origin với trang quản trị** (token đăng nhập nằm trong `localStorage`): cho chủ shop chạy JavaScript tuỳ ý ở đó là lộ token của admin / khách khác.
Vì vậy:
- chỉ lưu được khi website có tên miền riêng thật (`hasCustomDomain`, không phải tên miền hệ thống / `*.pages.dev`) đã `active` hoặc `manual`;
- `GET /storefront/public/tracking` chỉ trả `head_code` khi header `Origin` trùng đúng tên miền đó (kèm `Vary: Origin`), và `adTracking.ts` chỉ chạy khi `location.hostname` trùng;
- Meta Pixel / GA4 / Google Ads do mã của hệ thống nạp, chỉ nhận ID đã kiểm tra định dạng, nên dùng được ở mọi nơi.

Khi chủ shop đang đăng nhập quản trị trên cùng trình duyệt, pixel **không bắn** (như bộ thống kê) — thử bằng cửa sổ ẩn danh.

## Chưa làm / hướng tiếp

- Đưa chi phí từ trang Quảng cáo ([ads-manager.md](ads-manager.md)) vào ROAS của trang Thống kê (hiện vẫn nhập tay).
- Gửi cả ViewContent / AddToCart / InitiateCheckout qua Conversions API (hiện chỉ Purchase đi từ máy chủ).
- Gắn đơn với quảng cáo "nhắn tin Messenger" qua `ad_id` trong webhook.
- TikTok Events API; Google Ads offline conversion bằng `gclid` (hiện Google Ads dựa vào tag trên trình duyệt + GA4).
- Trừ giá vốn / tỉ lệ hoàn COD vào ROAS.

## Kiểm thử

- `go test ./internal/handlers -run Tracking` (cần `TEST_DATABASE_URL`, máy chủ Meta / GA4 giả): băm dữ liệu, kiểm tra cài đặt, đơn COD gửi đúng nội dung, đồng ý cookie, đơn trả trước chỉ gửi khi đã thanh toán, lỗi Meta được ghi lại, nút gửi thử, mã tuỳ chỉnh chỉ trao cho đúng tên miền.
- E2E trình duyệt: `node web-vue/scripts/e2e-ad-tracking.mjs` (backend thật + web build + Edge headless qua CDP, cần Docker Postgres `fb_crm_postgres`; xem đầu file). 5 kịch bản / ~45 kiểm tra: banner, nạp pixel sau đồng ý, PageView / ViewContent / AddToCart / InitiateCheckout / Purchase (một lần, đúng `eventID`), `attr` gửi kèm đơn (fbc dựng từ fbclid, gclid), từ chối, `off`, tự động theo nước (Pháp hỏi / Việt Nam không hỏi), chủ shop đang đăng nhập.
