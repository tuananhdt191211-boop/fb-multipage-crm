# Tạo video (cắt ghép + cảnh AI) rồi tự đăng

Mục "Tạo video" (`/video-studio`): khách tải video lên (hoặc để AI tạo cảnh) → cắt, ghép, thêm chữ, nhạc → máy chủ dựng thành một MP4 → tự đưa vào bộ lập lịch đăng Fanpage có sẵn (`PostHandler`). Phần này **không tự gọi Facebook**: nó chỉ tạo `ScheduledPost` (`media_type=video`).

## Mã nguồn

- `models/video.go`: `video_clips` (tệp nguồn: `upload` / `ai` / `music`) và `video_projects` (video thành phẩm + cách đăng).
- `handlers/video_studio.go`: API `/api/v1/videos` (`RequireFeature(posts)`, mọi truy vấn theo `wsID(c)`) và vòng dựng nền.
- `handlers/video_render.go`: ffmpeg. `handlers/video_ai.go`: tạo cảnh AI, viết chữ + chú thích.
- Web: `views/VideoStudioView.vue`, `components/video/*`, `lib/videoStudio.ts`.

## Dựng video

- Mỗi lúc **một** video, từng đoạn một (720p, 30 khung/giây), rồi nối không nén lại và trộn nhạc. Đo được: nguồn 1080p tốn khoảng 180MB RAM, 4K khoảng 300MB. Video thành phẩm tối đa 3 phút, 12 đoạn, mỗi tệp nguồn 150MB / 15 phút.
- **Chữ do trình duyệt vẽ** (`drawText`) thành PNG trong suốt đúng cỡ khung hình; máy chủ chỉ chồng lên. Nhờ vậy chữ xem trước giống thành phẩm và Docker không cần cài phông chữ. PNG nằm trong `overlays_json`; chữ gốc nằm trong `spec_json` để mở sửa tiếp.
- "Tự bỏ đoạn im lặng": `silencedetect` (-35dB, từ 0,6 giây), chừa 0,15 giây mỗi bên. Điểm cắt tính theo số khung hình và khối âm thanh dài đúng một khung (44100/30 = 1470 mẫu) nên tiếng không lệch hình. Đoạn gần như im lặng hoàn toàn được giữ nguyên.
- Tệp khách tải lên luôn đi qua `safeInput` (`-protocol_whitelist file`, `-format_whitelist`): chặn tệp danh sách phát giả dạng video đọc tệp khác hoặc gọi địa chỉ nội bộ. Đừng gọi ffmpeg / ffprobe trên tệp khách mà bỏ qua hàm này.
- Máy chủ khởi động lại giữa chừng → tự xếp hàng dựng lại; sau 2 lần dở dang thì báo lỗi (thường do hết bộ nhớ) để không lặp mãi.
- Dựng lại một video đang hẹn giờ thì bài đăng được trỏ sang tệp mới, không sinh bài thứ hai. Xoá video gỡ luôn bài chưa đăng.

## AI tự cắt ghép (`handlers/video_plan.go`)

- `POST /videos/ai-edit {clip_ids, seconds, brief}` chạy nền, giao diện hỏi `GET /videos/ai-edit/:id` mỗi 2 giây. Kết quả là **bản nháp** đưa vào trình cắt ghép để khách xem lại; không tự dựng, không tự đăng. Bản nháp chỉ nằm trong RAM.
- Máy chủ lấy tối đa 40 khung hình (cạnh 384px) và 8 phút tiếng (WAV 8kHz) rồi gửi cho **AI chữ có sẵn của hệ thống** (`callChatAI`, phần `image_url` + `input_audio`). Model không nghe được thì tự gửi lại chỉ hình. Hình và tiếng của khách vì vậy được gửi tới nhà cung cấp AI đang cấu hình.
- `cleanPlan` không tin AI: bỏ video / mốc thời gian sai, khúc trùng, giữ tổng dưới 1,3 lần độ dài yêu cầu; `snapCut` dời điểm cắt vào chỗ ngừng nói gần đó.
- AI lỗi, không xem được hình hoặc quá 5 phút → `simplePlan` chia đều các video, giao diện ghi rõ đây là bản đơn giản.
- `VideoHandler.heavy` khoá chung giữa bước này và bước dựng để không chạy hai việc ffmpeg nặng cùng lúc.

## Lưu trữ

- Có R2 / S3 (xem `media-storage.md`): tệp nguồn và thành phẩm lưu ở kho, bài đăng dùng link công khai của kho. Bản trên đĩa là bản tạm, xoá sau 1 ngày và tải lại khi cần.
- **Chưa có kho:** chỉ nằm ở `uploads/videos` trên máy chủ và **mất khi Render deploy / khởi động lại**, kể cả video đang hẹn giờ. Giao diện có cảnh báo. Không lưu video vào PostgreSQL.

## Cảnh AI (tốn phí)

| Biến | Ý nghĩa |
|---|---|
| `GEMINI_VIDEO_API_KEY` | Khoá Gemini API có bật thanh toán. **Không đặt = tắt**; cố ý không dùng chung khoá AI chữ để không phát sinh phí ngoài ý muốn |
| `AI_VIDEO_DAILY_LIMIT` | Số cảnh mỗi khách trong 24 giờ, mặc định 5. Cảnh lỗi không tính, cảnh đã xoá vẫn tính |
| `AI_VIDEO_MODEL` | Ép dùng một model; mặc định thử `gemini-omni-1.2-flash` rồi `gemini-omni-1.1-flash` |

Dùng Interactions API (`POST /v1beta/interactions`, `delivery: "uri"`), tài liệu: <https://ai.google.dev/gemini-api/docs/omni>. Veo 3.1 đã bị Google ngừng ngày 22/10/2026. Mô tả tiếng Việt được AI chữ đổi sang tiếng Anh trước vì model chỉ hỗ trợ đầy đủ tiếng Anh. Tài liệu không có trường độ dài nên số giây chỉ là gợi ý trong câu mô tả. Khoá chỉ được gửi tới đúng máy chủ Gemini.

## Giới hạn đã biết

- Phần gọi Gemini mới được kiểm bằng máy chủ giả, chưa gọi thật (cần khoá trả phí).
- Video HDR của iPhone được chuyển thẳng sang màu thường nên có thể hơi nhạt. HEVC dựng được nhưng vài trình duyệt không xem trước được.
- Chưa có hiệu ứng chuyển cảnh chồng hình, phụ đề tự động, lồng tiếng AI.

## Kiểm thử

`go test ./internal/handlers -run 'Video(Studio|Render|Speech|AI|Plan)' -p 1` (cần `TEST_DATABASE_URL`, ffmpeg, ffprobe): dựng thật bằng ffmpeg, hình khớp tiếng, bỏ khoảng lặng, tự lên lịch, dựng lại, quyền theo khách, Gemini giả, AI tự cắt ghép (AI giả).
