# Tự động đăng từ kênh nguồn

Mục "Tự động đăng" (`/auto-post`): khách gắn một **kênh nguồn** (TikTok / YouTube / Fanpage đã thêm ở "Phân tích đối thủ") vào một hoặc nhiều **Fanpage của mình** bằng một **luật**. Hệ thống tự quét video mới → tự tải → AI viết lại chú thích → tự lên lịch và đăng. Khách không phải bấm gì sau khi tạo luật.

Trước đây khách phải tự bấm Đồng bộ kênh, tự chọn bài, tự nhờ AI viết lại, tự tải video và tự lên lịch từng bài (`PostSchedulerView`). Phần "lên lịch" cũ vẫn còn và **vẫn là nơi thật sự đăng lên Facebook**: tự động đăng chỉ tạo ra các `ScheduledPost` cho bộ lập lịch có sẵn.

## Mô hình dữ liệu (`models/autopost.go`)

- `auto_post_rules` — một luật: kênh nguồn (`source_id` = `CompetitorPage.ID`), Fanpage đăng (`page_ids_json`), kiểu chú thích (`ai` | `original`), dặn thêm cho AI, câu kêu gọi cuối bài, ghi nguồn, **lịch** (`daily_limit`, `window_start/end`, `min_gap_min`, `timezone`, `check_every_min`), bộ lọc (`min_views`), mốc `start_from`, `backfill_left`, trạng thái chạy (`next_check_at`, `last_sync_at`, `last_error`, `consec_fails`, bộ đếm).
- `auto_post_items` — mỗi video đi qua một luật: vừa là **hàng chờ**, vừa là **nhật ký**, vừa **chống đăng trùng** (chỉ mục duy nhất `(rule_id, source_post_id)`). Trạng thái: `queued → processing → scheduled → published`, hoặc `failed` / `skipped`.
- **GORM:** không đặt `default:` cho số nguyên / bool vì `0` / `false` là giá trị hợp lệ (vd. `window_start = 0`); mặc định gán trong `applyRuleReq`.

## Luồng (`autopost_worker.go`)

Vòng nền `loop()` (một goroutine, khởi động trong `NewAutoPostHandler`) ngủ tới đúng lúc luật kế tiếp cần chạy (tối đa `idleSleep` 15 phút, đánh thức bằng `autopostWake` khi có luật mới / bật / "Chạy ngay") để Neon được nghỉ khi không có luật nào bật. Mỗi lượt `runRule`:

1. **Đối soát** video `scheduled` với `ScheduledPost`: đã đăng → `published` (xoá file tạm, tăng `total_posted`, `consec_fails = 0`); lỗi → **tự thử lại một lần sau 30 phút** (đưa bài về `pending`), lỗi lần nữa → `failed`.
2. **Quét kênh nguồn** theo chu kỳ (`check_every_min`): dùng lại nguyên các hàm quét của "Phân tích đối thủ" (`syncYouTubeFeed` / `syncTikTokProfile` / `syncFacebookPage`) qua một `gin` test context (`syncSource`) nên không nhân đôi code. Lần quét lỗi → `last_error`, nhưng hàng chờ đã có vẫn được xử lý. TikTok trả 200 kèm cảnh báo khi không lấy được video nào (bị chặn) → được đổi thành **lỗi rõ ràng** (không để luật im lặng).
3. **Đưa video mới vào hàng chờ** (`enqueue`): chỉ video đăng **sau** `start_from` (không đăng ồ ạt video cũ), đủ `min_views`, có link; Fanpage chỉ lấy bài có link dạng video / reel. `backfill_left` = N video mới nhất có sẵn đăng ngay lượt đầu (dùng một lần). Hàng chờ tối đa 20 (video cũ hơn bị `skipped`).
4. **Xử lý hàng chờ** (tối đa 3 video / lượt): chọn giờ đăng bằng `autoPostSlot` (thuần, có test) rồi **chỉ chuẩn bị video khi giờ đó trong vòng 1 giờ tới** (không tải trước cả ngày → đỡ tốn ổ đĩa). Chuẩn bị = tải video → chú thích → tạo `ScheduledPost` (`media_type=video`, `media_url=/uploads/auto/...`) → `schedulerWake.Wake()`.
5. Tính `next_check_at` = sớm nhất của (chu kỳ quét, lúc cần đối soát, lúc tới giờ xử lý video đang chờ), tối thiểu +1 phút.

### Chọn giờ đăng (`autoPostSlot`)

Sớm nhất thoả: sau (bài đã xếp cuối cùng + `min_gap_min`), trong khung giờ `[window_start, window_end)` theo múi giờ của luật, và ngày đó chưa đủ `daily_limit` bài. Khi phải dời tới đầu khung giờ thì cộng thêm jitter ngẫu nhiên (tối đa 10 phút và ≤ 1/4 khung) để không đăng đúng phóc một giờ mỗi ngày. Múi giờ nằm trong danh sách `autoTimezones` (có `time/tzdata` nhúng sẵn).

## An toàn (vì khách muốn "tự động hoàn toàn")

- **Không đăng trùng** (chỉ mục duy nhất), **giới hạn bài mỗi ngày** (1–20), khung giờ, khoảng cách tối thiểu giữa hai bài, hàng chờ tối đa 20.
- **Tự tạm dừng** khi 3 video **liên tiếp** lỗi (token hết hạn, nguồn chặn…) để không đăng lỗi hàng loạt; thông báo ở thẻ luật. Bật lại thì xoá bộ đếm lỗi.
- **Tạm dừng khẩn cấp** (`POST /pause-all`) và tạm dừng / xoá từng luật dùng `pullBack`: bài đã lên lịch nhưng chưa đăng bị **gỡ khỏi bộ lập lịch** và video về hàng chờ (giữ file + chú thích), nên không có bài nào tự đăng sau khi khách đã dừng; bật lại thì dùng tiếp file đó, không tải lại.
- Lỗi chuẩn bị video (tải, Fanpage ngắt kết nối…): thử lại sau 30 / 60 phút, đủ 3 lần thì `failed`. Khách bấm "Thử lại" / "Bỏ qua" ở nhật ký.
- Fanpage của luật luôn được kiểm lại theo `workspace_id` + `is_connected` mỗi lần chuẩn bị bài; mọi API qua `wsID(c)`.
- Video kẹt `processing` quá 20 phút (khởi động lại giữa chừng) quay về hàng chờ; file trong `uploads/auto` quá 3 ngày bị dọn.
- UI nhắc rõ: đăng lại video của người khác dễ vướng **bản quyền** và Facebook có thể giảm tiếp cận Fanpage; nên dùng kênh của chính khách / được phép, bật AI viết lại + ghi nguồn.

## Tải video (`autopost_media.go`)

- **TikTok**: `tikwmGet("/api/", {url, hd:1})` (tikwm hoặc RapidAPI khi có `RAPIDAPI_KEY`) lấy link mp4 không logo → tải về đĩa; lỗi thì thử `yt-dlp` nếu có.
- **YouTube / Facebook / Instagram**: `yt-dlp` (`--max-filesize 150M`, mp4). **Dockerfile đã cài `yt-dlp` (bản mới nhất mỗi lần build) + `ffmpeg` + `python3`.** Trước đây production không có `yt-dlp` nên nút tải video từ link cũng báo lỗi.
- Tải bằng `downloadToFile`: ghi thẳng ra đĩa (không nạp vào RAM), tối đa 150 MB, qua `newSafeHTTPClient` + `checkFetchURL` (chống SSRF), ghi `.part` rồi đổi tên; `validVideoFile` kiểm tra đủ lớn và có `ftyp` ở byte 4–8 (tránh đăng nhầm trang lỗi HTML).
- **`uploadVideoToPage` (đăng video lên Fanpage) giờ truyền thẳng từ đĩa** với `Content-Length` (phần đầu multipart + file + phần đuôi) thay vì `os.ReadFile` + bộ đệm — gói miễn phí chỉ có ~512 MB RAM. Dùng chung cho bài đăng thủ công. `fbGraphVideoBase` là biến để test trỏ sang máy chủ giả.

## Chú thích

`captionMode = ai`: `AIHandler.callUniversalChatAI` (cùng cấu hình AI của hệ thống) với lời nhắn: viết lại tự nhiên, không sao chép, không nhắc tên kênh gốc, **không bịa giá / khuyến mãi / chứng nhận**, trả JSON `{caption}`. AI lỗi / chưa cấu hình / trả sai định dạng → **tự dùng chú thích gốc** và ghi `note` ở nhật ký. Sau đó ghép `append_text` (câu kêu gọi) + dòng `Nguồn: <kênh>` nếu bật, cắt 5000 ký tự (`finalizeCaption`).

## API (`/api/v1/autopost`, `RequireFeature(posts)`, mọi thao tác theo `wsID(c)`)

`GET ""` (luật + kênh nguồn + Fanpage + múi giờ + `ai_ready` + `ytdlp_ready`), `GET /items?rule_id=&status=&limit=`, `POST /rules`, `PUT /rules/:id` (chỉ đổi trường được gửi), `DELETE /rules/:id`, `POST /rules/:id/active {active}`, `POST /rules/:id/run` ("Chạy ngay": xoá mốc quét để ép quét lại), `POST /pause-all`, `POST /items/:id/retry`, `POST /items/:id/skip`. Mỗi khách tối đa 10 luật, mỗi luật tối đa 10 Fanpage.

## Cấu hình máy chủ

- `RAPIDAPI_KEY` (+ `RAPIDAPI_TIKTOK_HOST`): **gần như bắt buộc cho TikTok** — tikwm miễn phí bị Cloudflare chặn (xem `explore_handler.go`); không có thì lần quét báo "TikTok đang chặn quét kênh này". Cũng có `OUTBOUND_PROXY_URL`, `TIKWM_API_BASE`.
- `AUTOPOST_START_DELAY_SEC`: độ trễ trước khi vòng nền bắt đầu (mặc định 45 giây; chỉ dùng cho thử nghiệm).
- Máy chủ phải **luôn chạy**: vòng nền (cũng như bộ lập lịch đăng bài cũ) không chạy khi Render gói miễn phí ngủ đông.

## Giới hạn đã biết / chưa làm

- **Reels** chưa làm (khách chọn "video thường"): dùng `/videos`; Reels cần quy trình `video_reels` (start / transfer / finish).
- **YouTube từ IP máy chủ (datacenter)** hay bị YouTube chặn ("Sign in to confirm you're not a bot"). Khi đó video lỗi `failed` kèm lý do; cần cookies (chưa làm). TikTok và Facebook ít bị hơn.
- Video quá dài / > 150 MB bị bỏ (lỗi `failed`).
- Lỗi lưu trong DB (`last_error`, lỗi của video) hiển thị **tiếng Việt** cho mọi ngôn ngữ giao diện (không qua bộ dịch).
- Chưa có thống kê hiệu quả bài đăng tự động (chỉ đếm bài đăng / lỗi); chưa tự chọn giờ vàng theo tương tác.

## Kiểm thử

- Go (`autopost_test.go`): `AutoPostSlot` (giờ đăng: khung giờ, giãn cách, giới hạn ngày, qua đêm, jitter), `AutoPostHelpers`, `AutoPostRuleAPI` (kiểm tra dữ liệu, quyền theo khách, giới hạn số luật), `AutoPostQueueScheduleAndReconcile`, `AutoPostDailyLimitAndWindow`, `AutoPostBackfillAndInactive`, `AutoPostSyncError…`, `AutoPostFailuresRetryThenFailThenAutoPause`, `AutoPostPublishFailureRetriesOnceThenFails`, `AutoPostPauseAndResume`, `AutoPostRejectsDisconnectedPage`, `AutoPostSyncSourceAdapter` (RSS YouTube giả), `AutoPostSyncSourceTikTokBlocked`, `TikTokDownloadViaTikwm` (tikwm giả + SSRF + giới hạn dung lượng), `UploadVideoStreamsFromDisk` (Facebook giả: nội dung multipart + `Content-Length`) — `go test ./internal/handlers -run 'AutoPost|TikTokDownload|UploadVideoStream' -p 1` (cần `TEST_DATABASE_URL`).
- Trình duyệt: `node scripts/e2e-autopost.mjs` (`SHOT=1` chụp ảnh): tạo luật (thêm kênh ngay trong hộp thoại, kiểm tra dữ liệu), bật / tắt, "Chạy ngay" (vòng nền thật chạy, lỗi quét được ghi rõ), nhật ký (trạng thái, lọc, thử lại, bỏ qua), tạm dừng khẩn cấp gỡ bài khỏi lịch, sửa, xoá. Cổng 18296 / 4279, database tạm `fbcrm_autopost_e2e`. Việc tải video + đăng lên Facebook thật không chạy trong e2e (test ở Go).
