# Inbox Pro

Chủ workspace mở [Inbox Pro](https://fb-multipage-crm.pages.dev/inbox-pro) và chọn Fanpage đã đồng bộ hộp thư. Công cụ dùng tối đa 2.000 khách từ dữ liệu CRM của Page. Nếu thiếu khách, hãy kiểm tra đồng bộ trong Hộp thư rồi tải lại danh sách.

## Chuẩn bị chiến dịch

1. Chọn kênh gửi, lọc khách và đánh dấu những người muốn liên hệ. Kiểm tra tổng đã chọn kể cả khi đổi bộ lọc.
2. Soạn tin với `{{full_name}}` và `{{page}}`, xem trước từng khách. Khi đính kèm ảnh hoặc video, kiểm tra đúng tệp trước khi xác nhận.
3. Kiểm tra lại thời điểm, số người và chi phí nếu chọn kênh trả phí. Chỉ xác nhận khi đã sẵn sàng gửi thật.
4. Theo dõi tại CSKH tự động. Nếu danh sách hết hiệu lực, tải lại và chọn lại khách. Đừng tạo lại chiến dịch trước khi kiểm tra kết quả lần trước.

Thời hạn trả lời tính từ tin nhắn gần nhất của khách. Hệ thống chừa 15 phút trước mốc 24 giờ. Khách đã chốt hoặc thiếu dữ liệu hợp lệ bị loại. Kênh trả phí cần đăng ký hợp lệ của khách, trạng thái CRM phù hợp và cấu hình Meta trên máy chủ. Việc khách từng hỏi mua chưa đủ để gửi quá 24 giờ. Tạo chiến dịch thành công chưa đảm bảo tin tới người nhận.

## Bảng bên Chrome

Tải PagePilot-Facebook.zip từ website và giải nén. Mở `chrome://extensions`, bật chế độ nhà phát triển và chọn Tải tiện ích đã giải nén. Khi nâng cấp bản cài thủ công, giữ nguyên đường dẫn thư mục cũ, cập nhật tệp và bấm Tải lại tiện ích để tránh mất dữ liệu lịch cũ. Làm mới tab Inbox Pro, bấm biểu tượng PagePilot và mở bảng bên. Chọn khách, chuẩn bị mẫu và chuyển về website để duyệt. Bảng bên không tự gửi. Facebook cá nhân vẫn dùng chức năng hỗ trợ soạn tin cũ.

## Kiểm thử

Chạy `node --test extension/*.test.mjs` và build web bằng `npm run build` trong web-vue. Dùng Python có Playwright và đặt CHROME_BIN trỏ đến Chromium để chạy các tệp test_*.py trong extension. Chạy `go test ./...` trong backend-go. Chỉ đặt TEST_DATABASE_URL tới PostgreSQL thử nghiệm riêng vì bài kiểm thử xóa dữ liệu bảng thử.
