# OmniVoice cho PagePilot

Dịch vụ Python chạy riêng, dùng [OmniVoice](https://github.com/k2-fsa/OmniVoice) ở chế độ thiết kế giọng nam hoặc nữ. Mỗi câu được tạo độc lập nên âm sắc có thể thay đổi. Không nhận tệp giọng mẫu. Bảy mã ngôn ngữ của PagePilot được đối chiếu với [danh sách của dự án](https://github.com/k2-fsa/OmniVoice/blob/master/docs/lang_id_name_map.tsv). Xác minh điều kiện sử dụng mô hình và chi phí hạ tầng trước khi triển khai.

## Cài đặt

Dùng máy có FFmpeg, Git, Python 3.11 và phần cứng phù hợp. Cài torch và torchaudio theo hướng dẫn của OmniVoice cho thiết bị của bạn. Chạy từ thư mục này trong môi trường Python riêng.

```sh
python -m venv .venv
. .venv/bin/activate
# Cài torch và torchaudio phù hợp trước bước sau
python -m pip install -r requirements.txt
python -m pip install httpx
python -B test_bridge.py
```

Đặt bí mật PAGEPILOT_OMNIVOICE_TOKEN bằng trình quản lý bí mật, cùng giá trị ngẫu nhiên trên hai dịch vụ, tối thiểu 32 ký tự ASCII. Có thể tạo bằng `openssl rand -hex 32`. Không ghi khóa vào Git hoặc frontend. Đặt OMNI_DEVICE là `cuda:0` cho NVIDIA hoặc `mps` cho Apple Silicon. Khởi động một tiến trình, chờ tải mô hình lần đầu.

```sh
python -m uvicorn server:app --host 127.0.0.1 --port 8091 --workers 1 --no-access-log
curl -fsS http://127.0.0.1:8091/health
```

Đặt dịch vụ sau reverse proxy HTTPS có giới hạn tốc độ và kích thước thân yêu cầu 8 KiB, hạn chế truy cập từ backend và không ghi nội dung hay header xác thực vào log. Khi backend chạy ở Render, localhost của máy Mac không thể làm URL cho Render. Dịch vụ cần trực tuyến mỗi lúc tới lịch.

Trên backend Go đặt PAGEPILOT_OMNIVOICE_URL bằng URL gốc HTTPS của dịch vụ, không kèm /v1/audio/speech, và khai báo token trên. HTTP chỉ dùng thử trên cùng máy qua 127.0.0.1 hoặc localhost. Khởi động lại backend. Không cần chỉnh AI_BASE_URL hoặc AI_API_KEY. Xem [các bước dùng trên PagePilot](../../docs/video-studio.md#omnivoice-độc-lập).

## Kiểm tra

Test cục bộ dùng mô hình giả và FFmpeg thật. Khi triển khai, thử một câu ngắn ở Tạo video rồi nghe lại MP3 trước khi duyệt kế hoạch. Mỗi cảnh tự động có thời hạn gọi dịch vụ 30 giây, tạo giọng thủ công 90 giây. Phản hồi 401 báo lỗi token, 429 báo dịch vụ đang bận, 502 báo không tạo được âm thanh. Không tự gửi lại hoặc chuyển sang dịch vụ chat.
