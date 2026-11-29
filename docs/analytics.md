# Thống kê website bán hàng

Trang quản trị: **Website bán hàng → Thống kê** (`/sites/:id/analytics`). Gồm xem trực tiếp, chỉ số chính, biểu đồ theo ngày,
phễu thanh toán, giỏ hàng bỏ dở, nguồn truy cập, sản phẩm, lượt click, tìm kiếm, thiết bị, quốc gia, giờ cao điểm.

## Cách hoạt động

```
trình duyệt khách ──(lô sự kiện, text/plain)──▶ POST /api/v1/storefront/public/track ──▶ store_sessions + store_events
chủ shop ──▶ GET /storefront/sites/:id/analytics | /analytics/live | /analytics/abandoned
đơn hàng ──(track_sid)──▶ shop_orders.track_sid  → doanh thu theo nguồn / thiết bị / nước
```

- **Phiên** (`store_sessions`): một lượt truy cập, quá 30 phút im lặng thì là phiên mới. Lưu nguồn (utm / tên miền giới thiệu),
  kênh, thiết bị, trình duyệt, nước (ước lượng), bước xa nhất trong phễu (`stage`), bước hiện tại (`last_event`, `last_path`) và
  giỏ hàng gần nhất (tối đa 10 dòng: sản phẩm, số lượng, giá, tên).
- **Sự kiện** (`store_events`): xem trang, xem sản phẩm, thêm / bỏ giỏ, mở giỏ, từng bước thanh toán, click, tìm kiếm, đổi thị trường.
  Heartbeat 40 giây/lần (chỉ khi tab đang mở và khách còn thao tác) chỉ cập nhật `last_seen`, không tạo dòng sự kiện.
- **Đơn hàng** do máy chủ ghi nhận (`order_placed`): không phụ thuộc trình duyệt.

### Các bước phễu (`stage`)

| stage | Sự kiện | Ý nghĩa |
|---|---|---|
| 1 | `product_view` | Xem sản phẩm |
| 2 | `add_to_cart` | Thêm vào giỏ |
| 3 | `checkout_start` | Mở trang thanh toán |
| 4 | `checkout_info` | Bắt đầu gõ thông tin giao hàng |
| 5 | `checkout_info_done` | Điền đủ họ tên + số điện thoại + địa chỉ |
| 6 | `checkout_payment` | Chọn phương thức thanh toán |
| 7 | `checkout_submit` | Bấm đặt hàng / thanh toán |
| 8 | `order_placed` | Đơn đã tạo (máy chủ) |

Khi khách đặt hàng mà không gõ gì (thông tin điền sẵn, phương thức mặc định) thì trang thanh toán tự bù các bước 4–6 trước bước 7
để phễu không bị hụt. **Bỏ dở** = đã tới bước 2–7, chưa đặt hàng và im lặng quá 30 phút.

## Riêng tư

- Không lưu IP, họ tên, số điện thoại, email, địa chỉ. Đường dẫn bị bỏ tham số (`?t=<token>`), trang đơn hàng gộp thành `/order/*`.
- Mã ẩn danh (`pp_vid`, `pp_sess_<slug>`) nằm ở localStorage của khách. Tôn trọng **Do Not Track**; không theo dõi chủ shop đang đăng
  nhập (có `access_token`) hay trình duyệt đặt `localStorage.pp_notrack = '1'`.
- Nước chỉ là ước lượng từ vùng ngôn ngữ trình duyệt (hoặc header `CF-IPCountry` nếu web chạy sau Cloudflare).
- Bot / công cụ kiểm tra (Googlebot, Lighthouse, curl...) bị bỏ qua theo User-Agent.

## Giới hạn & dọn dữ liệu

- Mỗi IP tối đa 90 lô/phút, mỗi website 6000 sự kiện/phút, mỗi lô tối đa 25 sự kiện / 32 KB.
- Mỗi ngày xoá sự kiện > 60 ngày và phiên > 180 ngày (`RunAnalyticsJanitor`) để không làm đầy database (Neon free 0,5–1 GB).
- Tra website theo slug có đệm 60 giây nên mỗi lô chỉ tốn 1 lần ghi phiên (upsert) + 1 lần ghi sự kiện, không có truy vấn đọc.

## Phân tích bằng AI

Nút **Phân tích số liệu** trong trang Thống kê → `POST /storefront/sites/:id/analytics/insights?from=&to=&tzo=&lang=[&refresh=1]`
(`backend-go/internal/handlers/analytics_insights.go`). Trả về: tình trạng chung (tốt / cần theo dõi / cần xử lý), 3–6 nhận định
có mức độ, 2–5 việc nên làm có độ ưu tiên.

- Máy chủ **tự tính** mọi con số (so với kỳ trước, bước rơi nhiều nhất của phễu, nguồn / chiến dịch `utm_campaign` đông mà không ra
  đơn, sản phẩm xem / thêm giỏ nhiều mà chưa ai mua, từ khoá tìm không ra kết quả, giờ cao điểm...) rồi chỉ nhờ AI diễn giải và
  xếp thứ tự việc nên làm. Lời nhắn cấm AI tự tính hay bịa số, và dặn rõ: **chi phí quảng cáo chưa được theo dõi** nên AI không được
  khuyên ngân sách hay nói quảng cáo lời / lỗ — chỉ so sánh tỉ lệ chuyển đổi và gợi ý chỗ cần kiểm tra (đối tượng, mẫu quảng cáo, trang đích).
- Dữ liệu gửi AI chỉ là số liệu tổng hợp (không có mã khách, mã phiên, IP, thông tin liên hệ). Tên nguồn / chiến dịch / từ khoá do
  khách hoặc đường dẫn quảng cáo tự đặt nên bị cắt ngắn, gộp một dòng, và AI được dặn coi là dữ liệu chứ không phải lệnh.
- Dữ liệu ít (dưới 50 lượt hoặc dưới 5 đơn) thì AI phải nói rõ là chỉ mang tính tham khảo; chưa có dữ liệu thì trả 400 mà không tốn lượt AI.
- AI trả lời bằng ngôn ngữ giao diện của người dùng (`lang`). Kết quả được ép về đúng khuôn (độ dài, giá trị `severity`/`priority`) trước khi trả về.
- Tiết kiệm khoá AI dùng chung: cùng (website, ngôn ngữ, bộ số liệu) thì dùng lại kết quả trong **30 phút** (trong bộ nhớ, mất khi máy
  chủ khởi động lại); nút "Phân tích lại" gửi `refresh=1` để ép AI đọc lại; mỗi khách hàng tối đa **20 lượt gọi AI / giờ** (429 `rate_limited`).
- Số liệu đầu vào dùng chung hàm `overviewData` với trang Thống kê, nên hai nơi luôn khớp nhau.

## Cảnh báo bất thường (không dùng AI)

`analytics_alerts.go` (`detectAlerts`) chạy trên đúng số liệu của `/analytics` và trả `alerts` (mã + mức độ + số liệu; giao diện tự viết câu
chữ theo ngôn ngữ). So kỳ đang xem với kỳ liền trước cùng độ dài: đơn / doanh thu / lượt truy cập giảm mạnh, tỉ lệ chuyển đổi tụt, tỉ lệ
thoát tăng, hôm nay chưa có khách trong khi các ngày trước đều có. Không cần so sánh: đặt hàng lỗi (`checkout_error` nhãn `order_failed`),
bấm đặt hàng mà không ra đơn, và quảng cáo (tiêu tiền mà không có lượt / không ra đơn, ROAS < 1, kéo nhiều lượt trả phí mà 0 đơn).
Kỳ đang xem chưa kết thúc ("Hôm nay") thì kỳ trước được co theo phần thời gian đã qua; mới qua chưa tới một nửa thì bỏ qua các cảnh báo
"giảm so với kỳ trước" để không báo động giả buổi sáng. Cảnh báo cũng được gửi kèm cho AI phân tích.

## Chi phí quảng cáo → CPA / ROAS

Mục **Quảng cáo & chiến dịch** (`analytics_ads.go`). Hệ thống không kéo được chi phí từ Facebook / Google nên chủ shop tự nhập: nút
**Nhập chi phí quảng cáo** mở hộp thoại (`AdSpendDialog.vue`), mỗi khoản = số tiền (VND) cho một khoảng ngày của một cặp
(`utm_source`, `utm_campaign`) — bảng `ad_spends`, API `GET/POST /sites/:id/ad-spends`, `PUT/DELETE /sites/:id/ad-spends/:sid`.

- Khi xem một khoảng ngày bất kỳ, khoản chi được **chia đều theo ngày** rồi lấy phần trùng với khoảng đang xem; nhiều khoản cùng cặp thì cộng dồn.
- Ghép theo (nguồn, chiến dịch) không phân biệt hoa thường; chiến dịch trống = quảng cáo không gắn `utm_campaign`.
- Mỗi dòng: chi phí, lượt, đơn, doanh thu, CR, chi phí / đơn (CPA), **ROAS** = doanh thu / chi phí. Dòng đã nhập chi phí mà chưa có lượt nào
  vẫn hiện (dấu hiệu gắn utm sai). ROAS < 1 tô đỏ; chưa trừ giá vốn nên ROAS > 1 chưa chắc đã có lãi.
- Đơn chỉ gắn được với quảng cáo khi trình duyệt khách bật theo dõi (`track_sid`) nên doanh thu / ROAS có thể thấp hơn thực tế.
- Xoá website thì xoá luôn các khoản chi phí.

## Thêm sự kiện mới

1. Thêm vào `trackTypes` (`backend-go/internal/handlers/analytics.go`) và vào `TrackType` (`web-vue/src/lib/analytics.ts`).
2. Gọi `track('tên', {...})` ở nơi xảy ra.
3. Muốn click của một nút hiện tên ổn định (không đổi theo ngôn ngữ) thì gắn `data-track="tên_ổn_định"` và thêm nhãn ở `clickLabels`
   trong `SiteAnalyticsView.vue`.

## Chưa làm

Lưu thông tin liên hệ của khách bỏ dở (để gọi chốt đơn) — cần cân nhắc quyền riêng tư / đồng ý của khách; tự kéo chi phí từ Facebook Ads
API (hiện nhập tay); gửi cảnh báo bất thường qua email / Messenger (hiện chỉ hiện trong trang Thống kê); cohort / khách hàng quay lại theo tài khoản.
