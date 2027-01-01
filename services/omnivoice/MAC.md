# OmniVoice từ máy Mac

Dành cho Mac Apple Silicon chạy Terminal ở chế độ arm64, có Python 3.11 hoặc 3.12 hoặc uv. Chưa kiểm thử trên macOS thật. Nếu cần Python, dùng bộ cài chính thức của Python 3.12 tại https://www.python.org/downloads/macos/. Chuẩn bị tối thiểu 8 GB dung lượng trống và kết nối Internet. Không cần khóa API giọng nói, máy chủ thuê hay mở cổng. Vẫn cần tài khoản PagePilot có quyền sử dụng AI Agent. Chi phí của các dịch vụ khác như viết bài AI giữ nguyên.

1. Vào https://fb-multipage-crm.pages.dev/agents/social-video#mac bằng tài khoản chủ workspace, tải bộ cài và giải nén.
2. Mở PagePilot.command. Đây là tập lệnh chưa ký. Nếu macOS yêu cầu, kiểm tra nguồn và nội dung trước khi chạy. Có thể dùng Terminal, nhập bash và một khoảng trắng, kéo PagePilot.command vào cửa sổ rồi nhấn Enter. Không dùng sudo. Chương trình tạo môi trường riêng trong ~/Library/Application Support/PagePilot/OmniVoice và lưu mô hình vào bộ nhớ đệm Hugging Face.
3. Khi Terminal hỏi mã, chọn Tạo mã ghép Mac. Dán mã vào Terminal và nhấn Enter. Mã không hiển thị khi dán. Không gửi mã qua chat. Lần đầu chờ tải hơn 3 GB trọng số. Sau khi nạp, chương trình kết nối ra PagePilot bằng HTTPS. Trạng thái trên web cập nhật sau khoảng 20–30 giây. Không đóng Terminal khi sử dụng.
4. Vào Tạo video, thêm clip, mở phần lời đọc và chọn OmniVoice Mac, nam hoặc nữ. Chọn ngôn ngữ tương ứng, nhập một câu ngắn, tạo giọng rồi nghe lại. Dùng bản thử trước khi duyệt lịch thật.
5. Trong Video Autopilot, bật Video Studio, chọn ngôn ngữ, chọn OmniVoice Mac và bật Thêm giọng đọc AI. Chỉ duyệt kế hoạch nếu muốn đăng thật.

Mã ghép cho phép nhận lời đọc và trả âm thanh cho một workspace. Chương trình không lưu mã vào tệp. Khi chạy lại có thể tạo mã mới. Mã mới vô hiệu hóa mã cũ. Chọn Thu hồi mã và ngắt Mac để hủy quyền. Nhấn Ctrl+C để dừng chương trình trên máy. Khi Mac ngủ, mất mạng hoặc máy chủ khởi động lại, lượt dựng có thể lỗi. Chương trình giữ máy không tự ngủ khi đang chạy, nhưng đóng nắp máy vẫn làm Mac ngủ. Tránh đóng nắp máy khi đến lịch. Không tự gửi sang dịch vụ giọng khác. Nếu MPS không tương thích, chạy lại với OMNI_DEVICE=cpu trước lệnh bash trong Terminal.

Nếu không kết nối được, xem dòng báo trong Terminal:

- **Không thể mở vì nhà phát triển chưa được xác định:** bộ cài chưa có chữ ký Apple. Nhấn OK, rồi chạy bằng lệnh bash trong Terminal như bước 2.
- **Mã kết nối hết hiệu lực:** tạo mã ghép mới trên web rồi chạy lại.
- **Không xác minh được chứng chỉ HTTPS:** tải lại bộ cài mới nhất, kiểm tra ngày giờ của Mac, VPN hoặc phần mềm diệt virus.
- **Máy chủ tạm thời chưa sẵn sàng (502, 503):** máy chủ đang khởi động hoặc cơ sở dữ liệu tạm ngắt. Để Terminal mở, chương trình tự nối lại.

Bộ cài này hỗ trợ backend PagePilot một tiến trình. Máy chủ chỉ lưu mã băm của mã ghép. Lời thoại chuyển qua bộ nhớ tạm tới Mac, không ghi vào hàng đợi lâu dài. Mỗi workspace xử lý một yêu cầu giọng Mac tại một thời điểm. Giới hạn chờ 50 giây mỗi cảnh và 90 giây cho lời đọc thủ công. Mô hình gốc tại https://github.com/k2-fsa/OmniVoice.
