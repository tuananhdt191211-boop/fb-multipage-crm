# Quản lý quảng cáo Facebook Ads / Google Ads

Trang **Quảng cáo** (`/ads`): kết nối nhiều tài khoản quảng cáo, xem chi phí và kết quả từng chiến dịch, bật / tắt, đổi ngân sách hằng ngày.
Khác với [ad-tracking.md](ad-tracking.md) (gửi đơn hàng về nền tảng) và chi phí nhập tay ở trang Thống kê (`analytics_ads.go`).

Chỉ **chủ tài khoản** dùng được (`OwnerOnly`), nhân viên không thấy trang này. Admin "xem như khách" chỉ đọc.

## Lấy khoá kết nối

**Facebook** (cần app loại Business có Marketing API)
1. Cài đặt doanh nghiệp Meta → Người dùng hệ thống → tạo người dùng.
2. Gán tài khoản quảng cáo cho người dùng đó, quyền quản lý chiến dịch.
3. Tạo mã: chọn app, tick `ads_read` + `ads_management`, thời hạn "Không bao giờ". Dán mã vào PagePilot.

Quản lý tài khoản quảng cáo của chính mình thì mức truy cập mặc định (Limited) là đủ, nhưng Meta giới hạn lượt gọi rất chặt.
Quản lý tài khoản của **người khác** (bán PagePilot cho khách) cần App Review để lên Full access.

**Google** (từ 9/2026 không còn developer token; quyền đi theo dự án Google Cloud)
1. Google Cloud Console: bật Google Ads API, xin quyền **Explorer** ở trang tổng quan của API (2.880 lượt / ngày với tài khoản thật).
2. Tạo tài khoản dịch vụ, tải khoá JSON.
3. Google Ads → Quản trị → Quyền truy cập và bảo mật: thêm email tài khoản dịch vụ, quyền Standard. Thêm vào tài khoản quản lý (MCC) thì
   PagePilot tự thấy các tài khoản con.

## Cách hoạt động

- `ads.go`: API, bộ đệm, nhật ký. `ads_meta.go` / `ads_google.go`: phần riêng của từng nền tảng (interface `adsPlatform`).
- Bảng `ad_accounts` (khoá mã hoá bằng `security.EncryptSecret`, không trả về trình duyệt) và `ad_changes` (nhật ký ai đổi gì).
  Chiến dịch và số liệu **không lưu** trong database: đọc trực tiếp, đệm 5 phút trong RAM (bấm Làm mới: tối thiểu 20 giây).
- Trước mỗi thay đổi, máy chủ đọc lại trạng thái hiện tại từ nền tảng và kiểm tra id thuộc đúng tài khoản đang chọn.
- Ngân sách mới gấp hơn 3 lần hiện tại → `409 confirm_big`, phải xác nhận lại.
- Mất mạng khi đang ghi → báo "chưa chắc đã áp dụng", không báo thất bại.
- Lỗi token trả `400` (mã `reconnect`), **không** trả `401`: giao diện hiểu 401 là hết phiên đăng nhập.

## Dễ sai

- **Đơn vị tiền:** Meta trả `spend` theo đơn vị chính nhưng `daily_budget` theo đơn vị nhỏ nhất; VND / JPY / KRW... không chia 100 (`metaCurrencyUnit`). Google dùng micro (× 1.000.000).
- **Lượt mua Meta** xuất hiện dưới nhiều `action_type`: lấy một loại (`metaPurchase`), không cộng dồn.
- Ngân sách Facebook có thể nằm ở **nhóm quảng cáo**: chiến dịch có `budget = null`, sửa ở nhóm.
- Ngân sách Google **dùng chung** và ngân sách **tổng** (trọn đời) chỉ xem, không sửa ở đây.
- Chiến dịch đã xoá vẫn hiện nếu có chi phí trong kỳ, để tổng khớp với nền tảng.
- **Phiên bản API** là hằng số ở đầu `ads_meta.go` (v26.0) và `ads_google.go` (v26, Google dự kiến tắt khoảng 11/2027). Cả hai hết hạn sau khoảng một năm: nâng hằng số rồi chạy lại test.

## Chưa làm

Tạo quảng cáo mới; tự đưa chi phí vào ROAS của trang Thống kê website; sửa ngân sách trọn đời; OAuth "Đăng nhập với Facebook / Google" thay cho dán khoá.

## Kiểm thử

`go test ./internal/handlers -run '^TestAds'` (cần `TEST_DATABASE_URL`, nền tảng giả). Chạy cả hệ thống với máy chủ giả: đặt `FB_ADS_BASE`, `GOOGLE_ADS_BASE`, `GOOGLE_ADS_TOKEN_URL`.
