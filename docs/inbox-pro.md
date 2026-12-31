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

## Chế độ độc lập từ phiên bản 3.0

1. Mở từng hội thoại một đối một trong các tab cùng cửa sổ Chrome. Dùng đường dẫn /messages/t/ hoặc /messages/e2ee/t/ trên www.facebook.com, /t/ hoặc /e2ee/t/ trên www.messenger.com với mã số hội thoại. Với Fanpage, mở business.facebook.com/latest/inbox/all có cả asset_id và selected_item_id. Chọn đúng hộp thư Messenger, không chọn bình luận hoặc Instagram.
2. Bấm biểu tượng tiện ích, chọn **Inbox Pro 3.0 · Chạy độc lập**. Chọn kênh, bấm **Đọc các tab đang mở** và cấp quyền cho trang cần dùng. Không cần tài khoản PagePilot, khóa Meta hay máy chủ. Vẫn cần Internet và đăng nhập Facebook.
3. Kiểm tra đúng người gửi và người nhận bằng **Xem tab**. Chỉ chọn khách đã đồng ý và còn được phép liên hệ. Không thay đổi tài khoản hoặc hội thoại trong lúc chạy. Soạn văn bản, xem từng bản cá nhân hóa, đánh dấu xác nhận rồi duyệt một lần. Giữ tab tiện ích và các tab khách mở. Có thể dừng sau lượt hiện tại.
4. Tiện ích thử nhập văn bản và bấm Gửi lần lượt. Nếu không xác minh được giao diện hoặc người nhận, hãy kiểm tra tab và bản nháp trước khi tiếp tục. Chỉ số đã bấm gửi không xác nhận tin được giao. Tiện ích lưu dấu nhận dạng hội thoại đã băm và thời điểm thử trên máy để ngăn lặp trong 24 giờ. Dấu này có thể tồn tại sau 24 giờ cho đến khi xóa dữ liệu tiện ích.

Chế độ này chỉ làm việc với các tab đã mở. Không quét toàn bộ lịch sử, không tự tính thời hạn 24 giờ, không kiểm tra được mọi giới hạn của tài khoản và không mở lại quyền nhắn tin. Khi có quyền trả lời sau 24 giờ, thao tác vẫn phụ thuộc vào giao diện Facebook. Không dùng để lách giới hạn. Tránh gửi hàng loạt trước khi đã kiểm tra một hội thoại thử của mình. Các chế độ CRM, bản nháp thủ công và lịch nhóm vẫn sử dụng riêng.

## Quét lịch sử từ một tab mỗi hộp thư (3.1)

1. Mở danh sách hội thoại tại www.messenger.com, www.facebook.com/messages/ hoặc business.facebook.com/latest/inbox/all có asset_id. Chọn hộp thư Messenger, bỏ bộ lọc, mở đúng tài khoản và để danh sách hiện trên màn hình. Với nhiều Fanpage, dùng một tab cho mỗi Page. Với nhiều nick cá nhân, dùng từng hồ sơ Chrome riêng.
2. Trong tiện ích chọn **Chạy độc lập**, chọn kênh và bấm **Quét lịch sử hộp thư**. Tiện ích tự cuộn từ đầu, ghi nhận các liên kết hội thoại xuất hiện trên giao diện, loại trùng và cố gắng trả thanh cuộn về vị trí cũ. Có thể dừng để hủy. Không cần mở tab từng khách. Chế độ **Đọc các tab đang mở** của 3.0 vẫn hoạt động riêng.
3. Kiểm tra danh sách. Mốc trên 24 giờ dựa trên hoạt động gần nhất hiển thị, kể cả tin của chính bạn. Không suy đoán từ những nhãn như “hôm qua”. Bộ lọc có thể bỏ sót khách. Đây không phải bằng chứng khách đã đồng ý nhận tin. Chỉ chọn hội thoại một đối một bạn có quyền liên hệ, loại nhóm chat và người đã từ chối.
4. Xem trước, xác nhận quyền và duyệt một lần. Tiện ích mở từng hội thoại đã chọn ở nền, có thể đánh dấu đã đọc. Trước khi bấm gửi, tiện ích kiểm tra lại tên, liên kết, ô soạn và mốc thời gian có thể đọc được. Khi gặp lỗi hãy xem lại tab đang mở. Nếu không thấy cảnh báo và ô soạn trống sau khi bấm, tiện ích đóng tab nền vừa tạo. Thao tác này không xác nhận đã giao tin.

Phạm vi phụ thuộc giao diện. Mỗi hộp thư sử dụng một danh sách có liên kết phù hợp, tối đa 3.000 bước cuộn, dừng khi vị trí, chiều cao và số liên kết ổn định sau nhiều lượt. Không thể xác nhận đã đọc hết máy chủ. Không bao gồm thư mục bị ẩn, tin bị xóa, mục không có liên kết, dữ liệu chưa tải hoặc giao diện chưa hỗ trợ. Không tải nội dung tin nhắn về máy chủ PagePilot. Không mở lại quyền nhắn tin quá hạn. Chế độ này chưa được xác minh với tài khoản thật.

## Chẩn đoán trên Chrome (3.2)

Mở **Chẩn đoán · Quét và gửi thử** từ biểu tượng tiện ích. Đây là màn hình riêng. Không cần tài khoản CRM hoặc cấu hình Meta API. Nếu nâng cấp, giải nén bản mới vào thư mục cũ, tải lại tiện ích trong chrome://extensions và mở lại các tab tiện ích.

1. Mở một danh sách Messenger cá nhân và một hộp thư Messenger của Fanpage trong Meta Business Suite ở cùng cửa sổ Chrome. Chọn đúng Page. Bỏ bộ lọc. Dùng từng hồ sơ Chrome riêng nếu có nhiều tài khoản cá nhân.
2. Bấm **Quét cả hai kênh**. Chỉ cấp quyền trang cho tiện ích khi bạn đồng ý. Thao tác quét không bấm gửi. So sánh số lượng với tổng độc lập của cùng danh sách nếu có. Chênh lệch là tổng nhập trừ tổng quét. Số lượng khớp không chứng minh mọi hội thoại đều có mặt.
3. Để thử gửi thật, chọn riêng một hội thoại một đối một do bạn kiểm soát trên từng kênh, đã quá 24 giờ và được phép nhận tin. Kiểm tra tên, Page, mã hội thoại rút gọn và nội dung trước khi xác nhận. Nếu không có tài khoản thử phù hợp, bỏ qua bước này và xuất báo cáo quét. Không dùng khách hàng làm người nhận thử.
4. Giữ nguyên tab vừa mở. Tiện ích kiểm tra lại thời gian và tên, dùng chung khóa chống gửi lặp với chế độ độc lập. Có thể đánh dấu đã đọc hoặc để lại bản nháp khi Facebook thay đổi giao diện. Một lượt thử chỉ bấm gửi tối đa một lần mỗi kênh. Khi không rõ kết quả, kiểm tra tab thủ công. Không tự thử lại.
5. Bấm **Đọc lại trạng thái** để kiểm tra lại đúng tin thử mà không gửi nữa. Chỉ đánh dấu xác nhận khi bạn thực sự thấy cùng mã thử trên tài khoản nhận. Nếu Facebook không hiển thị biên nhận nhận diện được, kết quả vẫn chưa xác minh.
6. Chọn **Tải báo cáo JSON** trước khi quét lại hoặc đóng tab. Mở phần xem dữ liệu trước khi chia sẻ file trong chat. Báo cáo chỉ được tải về khi bấm nút, không tự chuyển tới ChatGPT. Không cần gửi ảnh hộp thư, cookie hoặc mật khẩu.

### Đọc báo cáo

- personal và page ghi số hội thoại duy nhất, hoạt động quá 24 giờ, gần đây và chưa rõ thời gian. Mốc thời gian có thể là tin gần nhất do chính bạn gửi.
- visible_end chỉ là cuối danh sách hiển thị. rejectedObservations đếm lượt quan sát liên kết không phù hợp, có thể lặp khi cuộn. Không dùng số đó như số khách bị thiếu.
- no_inbox, list_unrecognized, tab_unavailable, tab_read_error, stalled và step_limit giúp phân biệt tab không phù hợp, không nhận diện danh sách, lỗi đọc và danh sách dừng tải.
- test.stage cho biết bước xử lý. unknown_attempt nghĩa là có thể đã bấm gửi. clicked chỉ xác nhận thao tác. receipt là nhãn Facebook quan sát được trong dòng có đúng nội dung thử. sent, delivered, seen và failed lần lượt là đã gửi, đã giao, đã xem và báo lỗi. none hoặc unavailable không chứng minh thất bại. recipientConfirmed là xác nhận thủ công riêng của người kiểm tra.
