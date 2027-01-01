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

- Máy chủ thật có thể dùng **ffmpeg 5.1** (runtime gốc của Render, Debian 12) chứ không phải 6.1 như Dockerfile. Hai bản khác nhau ở cách nối bộ lọc âm thanh, nên sau `loudnorm` phải ghi rõ `aformat=channel_layouts=stereo`. Đổi bộ lọc thì thử cả hai bản; đặt thư mục chứa ffmpeg 5.1 lên đầu `PATH` rồi chạy test. Lỗi ffmpeg được ghi đầy đủ ở log `[video] ffmpeg lỗi`.

## AI tự cắt ghép (`handlers/video_plan.go`)

- `POST /videos/ai-edit {clip_ids, seconds, brief}` chạy nền, giao diện hỏi `GET /videos/ai-edit/:id` mỗi 2 giây. Kết quả là **bản nháp** đưa vào trình cắt ghép để khách xem lại; không tự dựng, không tự đăng. Bản nháp chỉ nằm trong RAM.
- Máy chủ lấy tối đa 40 khung hình (cạnh 384px) và 8 phút tiếng (WAV 8kHz) rồi gửi cho **AI chữ có sẵn của hệ thống** (`callChatAI`, phần `image_url` + `input_audio`). Model không nghe được thì tự gửi lại chỉ hình. Hình và tiếng của khách vì vậy được gửi tới nhà cung cấp AI đang cấu hình.
- `cleanPlan` không tin AI: bỏ video / mốc thời gian sai, khúc trùng, giữ tổng dưới 1,3 lần độ dài yêu cầu; `snapCut` dời điểm cắt vào chỗ ngừng nói gần đó.
- AI lỗi, không xem được hình hoặc quá 5 phút → `simplePlan` chia đều các video, giao diện ghi rõ đây là bản đơn giản.
- `VideoHandler.heavy` khoá chung giữa bước này và bước dựng để không chạy hai việc ffmpeg nặng cùng lúc.

## Tạo hàng loạt (`handlers/video_batch.go`, `components/video/Batch*.vue`)

- Luồng: `POST /videos/ai-edit {batch: true}` trả **kho đoạn hay** (tối đa 80 đoạn 2–5 giây, có vai trò mở đầu / kết), câu mở đầu và chú thích → khách xem lại → `POST /videos/batches` trộn thành tối đa 200 `video_projects` có `batch_id`. AI chỉ được gọi một lần cho cả loạt.
- `mixPool`: hai video bất kỳ không chung quá 80% thời lượng; kho đoạn không đủ thì **tạo ít hơn và báo rõ**, không tạo bản trùng. Khác biệt đến từ cảnh, thứ tự, chữ, nhạc thật; cố ý không thêm mẹo đổi mã tệp để qua mặt bộ lọc trùng lặp.
- Mỗi video chỉ đăng lên **một** Page (`batchSlots`), giãn đều trong khung giờ Việt Nam, tối đa 25 video mỗi Page mỗi ngày trong một loạt (Meta giới hạn 30 Reels / 24 giờ cho mỗi Page qua `video_reels`; tài liệu không nói rõ về `/videos` mà hệ thống đang dùng). Dựng trễ hơn giờ hẹn thì bài sau cách bài trước cùng Page 30 phút (`lateSlot`), không đăng dồn.
- Nhanh nhờ `cachedSegment`: đoạn giống hệt trong cùng loạt chỉ dựng một lần (vì vậy hàng loạt không dùng hiệu ứng mờ dần). Đo thật ngày 24/12/2026: 200 video 20 giây từ 10 video mẫu 1080p, máy chủ giới hạn 1 nhân CPU → 12 phút, đỉnh RAM 258MB (tính cả backend), 2,5GB trên kho; hai video bất kỳ chung nhau tối đa 44% thời lượng. Video quay thật nặng hơn có thể chậm hơn. Gói Render 0,5 CPU chậm khoảng gấp đôi, 0,1 CPU (miễn phí) khoảng gấp mười.
- Chữ mở đầu nằm một bản ở `video_batches.overlays_json`, vòng dựng nạp một lần; danh sách chính không trả từng video của loạt mà chỉ trả số đếm, để ít tốn băng thông database.
- Video lẻ luôn được dựng trước video hàng loạt. Chưa có R2 / S3 thì mỗi loạt tối đa 20 video.
- Dung lượng khoảng 12MB mỗi video 20 giây (200 video ≈ 2,4GB). `cleanBatches` xoá tệp sau 3 ngày kể từ khi đăng, 7 ngày nếu không đăng hoặc đăng lỗi.
- Xoá loạt khi đang dựng: `errProjectGone` bảo đảm không để lại tệp hay bài đăng mồ côi.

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

`go test ./internal/handlers -run 'Video(Studio|Render|Speech|AI|Plan|Batch)' -p 1` (cần `TEST_DATABASE_URL`, ffmpeg, ffprobe): dựng thật bằng ffmpeg, hình khớp tiếng, bỏ khoảng lặng, tự lên lịch, dựng lại, quyền theo khách, Gemini giả, AI tự cắt ghép (AI giả), tạo hàng loạt.

## Bàn dựng và lời thoại

Vào **Tạo video → Tạo một video**, chọn tệp nguồn hoặc chạy AI tự cắt ghép. Bàn dựng xuất hiện khi có cảnh. Thu gọn để dùng lại màn hình xem từng đoạn. Các nút cắt đầu, cắt cuối và tách dùng vị trí con trỏ trên trục thời gian sau khi đổi tốc độ. Mỗi phần giữ lại phải dài ít nhất 0,3 giây nguồn, tối đa 12 cảnh. Hai nút cạnh Phát lùi hoặc tiến một khung theo thước phút, giây, khung hình (30 fps). Có thể kéo cảnh hoặc dùng nút trái, phải.

Hoàn tác và làm lại lưu tối đa 50 thay đổi của bản dựng, tiêu đề và chú thích trong phiên. Xóa tệp khỏi thư viện hoặc tạo video đơn thành công sẽ xóa lịch sử. Lịch sử không hoàn tác việc đăng bài, tạo tệp giọng hoặc gửi yêu cầu dựng. Dự án đã dựng có thể mở sửa nếu còn tệp nguồn.

### Biên tập bằng AI

- Chọn hướng dựng và nhập thông tin sản phẩm chính xác. AI gợi ý thứ tự, đoạn cắt, chữ, chú thích và kịch bản thuyết minh. Nếu chỉ cần chép lời gốc, bật tùy chọn phụ đề trước khi chạy AI. Mỗi cảnh có một câu, không canh từng từ. Kiểm tra lời và điểm cắt trước khi xuất. Nếu mô hình chỉ nhận hình hoặc cảnh vượt ngoài phần âm thanh được phân tích, phụ đề tương ứng để trống.
- Sửa nội dung, chọn vị trí và kiểu chữ trên từng cảnh. Chữ được ghép trực tiếp vào MP4. Nút xuất SRT lưu thêm tệp phụ đề theo khung hình. Phải tắt tự bỏ im lặng để xuất SRT vì độ dài cảnh sau xử lý có thể thay đổi.
- Tải riêng giọng đọc MP3, M4A hoặc WAV. Nếu máy chủ đã cấu hình dịch vụ hỗ trợ /audio/speech, khóa AI, PAGEPILOT_BUSINESS_TTS_MODEL và PAGEPILOT_BUSINESS_TTS_VOICE, chủ workspace có thể xác nhận tạo giọng AI. Giới hạn 600 ký tự, 10 yêu cầu mỗi 24 giờ cho mỗi workspace, tính cả yêu cầu lỗi. Có thể phát sinh phí tại nhà cung cấp. File giọng được dùng lại khi xuất nhiều bản. Thay đổi văn bản không tự tạo lại giọng.
- Giọng bắt đầu ở giây 0, không lặp và dừng khi hết video. Nhạc nền có thể lặp. Chỉnh âm lượng từng lớp hoặc tắt tiếng gốc theo cảnh. Xem trước trên trình duyệt chỉ mang tính gần đúng, nhất là khi đổi nguồn, bỏ im lặng, chuyển cảnh và cân âm. Kiểm tra MP4 trước khi đăng.

### Xuất đa định dạng và làm hàng loạt

Chọn một hoặc nhiều tỷ lệ 9:16, 4:5, 1:1 và 16:9. Mỗi bản có chữ được vẽ lại theo khung riêng và là một dự án MP4 không tự đăng. Xem và tải tại **Video đã tạo**. Nếu hàng đợi đầy, các tỷ lệ đã nhận thành công được bỏ chọn. Kiểm tra danh sách trước khi thử tiếp, nhất là khi mất kết nối. Việc xuất không thay đổi lịch hay quyền đăng của AI Agent.

Trong **Tạo hàng loạt**, sau bước AI chọn đoạn, mở **Chỉnh kho cảnh trước khi trộn** để xem thử, sửa đầu cuối, đổi vai trò mở đầu, nội dung chính hoặc kết thúc, tắt tiếng, bỏ và khôi phục các cảnh. Giữ tối thiểu hai đoạn để trộn.

Kiểm thử trình duyệt sau khi build bằng Python với Playwright, FFmpeg và biến CHROME_BIN trỏ tới Chromium, chạy scripts/test-video-editor.py trong web-vue. Kiểm thử Go tích hợp chỉ dùng TEST_DATABASE_URL trỏ tới PostgreSQL thử nghiệm riêng có tên kết thúc bằng _test vì test xóa dữ liệu thử. Dùng dịch vụ AI mô phỏng để tránh phí và không kết nối tài khoản mạng xã hội thật.

## Video Studio trong AI Agent

Mở **AI Agent → Video Autopilot** tại `/agents/social-video` bằng tài khoản chủ workspace. Chọn website đã xuất bản, sản phẩm có ảnh và còn hàng, giờ đầu và chu kỳ 8, 12, 24 hoặc 48 giờ. Bật **Video Studio · Dựng tự động**. Chế độ này thay thế lựa chọn sinh cảnh Gemini cho kế hoạch đó. Các kế hoạch cũ giữ nguyên cho đến khi chủ workspace duyệt thay đổi.

- Chọn tiếng Việt, Anh, Pháp, Tây Ban Nha, Đức, Bồ Đào Nha hoặc Indonesia. Thứ tự nhấn là thứ tự luân phiên của riêng mỗi sản phẩm. Với A, B và hai tiếng Việt, Anh, bốn lượt lần lượt là A Việt, B Việt, A Anh, B Anh. Lượt đã vào hàng đợi vẫn tính một lượt nếu dựng lỗi. Duyệt kế hoạch mới sẽ bắt đầu lại vòng.
- Mỗi lượt, AI viết bài và ba câu ngắn theo ngôn ngữ yêu cầu. Video Studio dùng tối đa ba ảnh, lặp ảnh nếu thiếu, chuyển cảnh và gắn phụ đề cố định theo từng cảnh vào MP4 dọc 720 × 1280, 30 fps. Không tự dùng nhạc. Nên kiểm tra chất lượng dịch và phát âm trên sản phẩm mẫu trước khi mở rộng.
- Tùy chọn giọng đọc dùng tối đa ba yêu cầu tính phí mỗi lượt, kể cả khi không đăng được. Đây là yêu cầu theo lịch, tách khỏi giới hạn tạo tệp giọng thủ công trong thư viện. Mỗi cảnh chừa khoảng đệm theo thời lượng giọng. Nếu tạo giọng thất bại, tệp không hợp lệ hoặc giọng dài hơn 12 giây mỗi cảnh, Agent không gửi video đó.
- Quản trị viên có thể mở **Cấu hình dịch vụ giọng đọc**. Kiểm tra đúng nhà cung cấp đang dùng, giữ nguyên API Key, URL và model chat, nhập model giọng và mã giọng đa ngôn ngữ rồi lưu. Cấu hình AI áp dụng toàn hệ thống. Dịch vụ cần hỗ trợ POST /audio/speech và MP3. Nút chạy thử AI kiểm tra chat. Có thể thử giọng riêng ở mục Tạo video trước khi duyệt lịch. Nếu để trống cả hai trường, hệ thống dùng PAGEPILOT_BUSINESS_TTS_MODEL và PAGEPILOT_BUSINESS_TTS_VOICE nếu có. Biến PAGEPILOT_BUSINESS_TTS_VOICE_VI, _EN, _FR, _ES, _DE, _PT, _ID cho phép chọn giọng riêng theo ngôn ngữ, ưu tiên hơn giọng chung.
- Chọn các tài khoản đã kết nối và duyệt một lần. Mỗi kênh nhận cùng phiên bản trong một lượt. Facebook Page, Instagram Reels và YouTube dùng quyền và chế độ hiển thị của kênh. TikTok có thể xuất tệp hoặc chuyển vào hộp thư để hoàn tất trên ứng dụng. Direct Post vẫn cần duyệt từng video. Kiểm tra kết quả từng kênh trong lịch sử. Tạm dừng để hủy các lượt chưa gửi, thao tác này không thu hồi nội dung đã gửi.

## OmniVoice độc lập

Xem [hướng dẫn cài dịch vụ](../services/omnivoice/README.md). OmniVoice nhận nội dung lời đọc, ngôn ngữ và lựa chọn nam hoặc nữ, dùng địa chỉ và khóa riêng, không thay đổi dịch vụ chat. Khóa lưu trên máy chủ. Mục chọn hiển thị mờ nếu chưa khai báo kết nối. Trạng thái cấu hình không bảo đảm máy chủ đang trực tuyến.

1. **Tạo video → Lời thoại và giọng đọc**. Chọn OmniVoice, ngôn ngữ khớp với văn bản đã nhập, nhấn Tạo giọng AI rồi nghe thử. Mục này không tự dịch lời nhập thủ công.
2. **AI Agent → Video Autopilot → Video Studio**. Chọn các ngôn ngữ, chọn OmniVoice trong Nguồn giọng đọc, bật Thêm giọng đọc AI theo từng cảnh và duyệt lịch. Không nhập thông tin OmniVoice vào ô API Key AI chat.
3. Để quay về dịch vụ mặc định, đổi nguồn và duyệt lại kế hoạch. Khi có lỗi, không tự chuyển nội dung sang nhà cung cấp khác.
