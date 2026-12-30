# Tạo bài tự động (ảnh AI, ảnh thường, video) rồi chờ duyệt

Mục "Tạo bài tự động" (`/auto-content`): khách lập **kế hoạch** (sản phẩm, số ảnh AI / ảnh thường / video mỗi ngày, Fanpage, khung giờ). Tới giờ, hệ thống tự viết chú thích, làm ảnh, dựng video và xếp giờ đăng. Khách chỉ **duyệt**. Bài chưa duyệt không bao giờ được đăng: chỉ khi duyệt mới sinh `ScheduledPost` cho bộ lập lịch có sẵn (`PostHandler`).

## Mã nguồn

- `models/content.go`: `content_plans`, `content_items` (`making → review → approved`, hoặc `rejected` / `failed` / `expired`), `content_photos` (`source` khách tải lên, `ai` ảnh AI gốc, `out` thành phẩm), `content_ai_uses`.
- `handlers/content_auto.go`: API `/api/v1/content` (`RequireFeature(posts)`, mọi truy vấn theo `wsID(c)`) và lưu ảnh. `content_worker.go`: vòng nền. `content_draw.go`: vẽ ảnh. `content_ai.go`: viết chữ, tạo ảnh AI.
- Web: `views/AutoContentView.vue`, `components/content/*`, `lib/autoContent.ts`.

## Một lượt chạy (`fillPlan`)

1. **Ngày đăng**: giờ tạo sớm hơn giờ bắt đầu đăng → đăng trong ngày, ngược lại → ngày hôm sau (`contentTargetDay`). Máy chủ chạy trễ thì làm ít bài hơn, không dồn. Nếu khách đã bấm "Tạo ngay" cho ngày đó thì lượt tự chạy chỉ bù cho đủ số bài. "Tạo ngay" bắt đầu sau 30 phút và được tràn sang hôm sau.
2. Còn tồn từ 2 ngày bài chưa duyệt thì **tạm nghỉ**, để không tốn phí AI cho bài không ai xem.
3. AI chữ viết tiêu đề, chú thích, mô tả cảnh; tránh 40 tiêu đề gần nhất. AI lỗi → dùng bài mẫu của khách; không có bài mẫu → để trống, và bài trống chú thích **không duyệt được**.
4. Ảnh thường: chọn cặp (ảnh, kiểu) ít dùng nhất. Kiểu: giữ nguyên, chữ trên ảnh, dải màu, khung màu, ghép nhiều ảnh.
5. Video: dùng lại `mixPool` và vòng dựng của "Tạo video" (xem `video-studio.md`). Kho đoạn hay lưu ở `pool_json`, AI chỉ xem lại khi video gốc hoặc mô tả thay đổi. Mỗi ngày trộn bản mới, không trùng quá 80% với 100 video gần nhất của kế hoạch; hết cách trộn thì báo khách thêm video gốc.
6. Mọi bài của một lượt lưu trong một transaction ở cuối. Khởi động lại giữa chừng → chạy lại, quá 2 lần thì dừng.

Chữ trên ảnh và chữ mở đầu video do **máy chủ vẽ** vì lúc chạy không có trình duyệt nào mở. Phông Be Vietnam Pro nhúng trong `handlers/fonts` (giấy phép OFL). Ký tự phông không có, như emoji, bị bỏ khỏi ảnh.

## Duyệt

- Giờ hẹn đã qua thì `freeSlot` xếp vào giờ trống gần nhất trong khung giờ, cách bài khác cùng Fanpage ít nhất 20 phút.
- "Duyệt tất cả" gửi `max_id` để không duyệt nhầm bài sinh ra sau khi mở trang.
- Sửa chữ trên ảnh AI chỉ vẽ lại chữ (dùng ảnh gốc đã lưu), không gọi AI lần nữa. "Làm lại" ảnh AI thì gọi AI và tính vào giới hạn.
- "Huỷ duyệt" được khi bài chưa đăng. Bỏ video chỉ xoá tệp, giữ dòng `video_projects` để không trộn lại bản đó.
- Bài không ai duyệt sau 7 ngày hết hạn; tệp của bài đã đăng xoá sau 3 ngày.
- Kế hoạch bật "Báo Telegram" dùng bot đã nối ở trang Quảng cáo (`AdsHandler.SendTelegram`).

## Lưu trữ

Có R2 / S3: ảnh ở `content/`. Chưa có: ảnh nằm trong PostgreSQL, tối đa 50 ảnh và 20 video mỗi ngày mỗi kế hoạch. Facebook tải ảnh từ `/api/v1/content/media/<khoá>.jpg` nên đường dẫn này công khai; khoá ngẫu nhiên, không đoán được.

## Ảnh AI (tốn phí)

Khoá Muse và Gemini điền ở trang **Khoá API** (`/admin/keys`, chỉ admin, `handlers/admin_keys.go`): app thử khoá rồi mới lưu, dùng ngay, ưu tiên hơn biến môi trường. Khoá mã hoá trong bảng `system_secrets` bằng `JWT_SECRET` (đổi `JWT_SECRET` thì phải điền lại), API chỉ trả 4 ký tự cuối. Khoá Gemini điền ở đây dùng cho cả ảnh và cảnh video.

| Biến | Ý nghĩa |
|---|---|
| `MUSE_API_KEY` | Khoá Muse của Meta, tạo ở <https://dev.meta.ai>. Dùng cho cả ảnh AI và cảnh video AI |
| `GEMINI_IMAGE_API_KEY` | Khoá Gemini có bật thanh toán. Không đặt thì dùng `GEMINI_VIDEO_API_KEY`; không có khoá nào (kể cả Muse) = tắt ảnh AI |
| `AI_IMAGE_DAILY_LIMIT` | Số ảnh AI mỗi khách mỗi ngày (giờ Việt Nam), mặc định 20. Ảnh lỗi không tính |
| `MUSE_IMAGE_MODEL` | Ép dùng một model Muse; mặc định thử `muse-image-2.0`, `muse-image-1.0` |
| `AI_IMAGE_MODEL` | Ép dùng một model Gemini; mặc định thử `gemini-nano-banana-2.1`, `gemini-3.1-flash-lite-image`, `gemini-3.1-flash-image` |

Giá lúc viết (12/2026): khoảng 0,034 USD mỗi ảnh 1K, <https://ai.google.dev/pricing>. Tài liệu: <https://ai.google.dev/gemini-api/docs/image-generation>. Ảnh Gemini có dấu chìm SynthID.

**Muse** (`handlers/muse.go`): khoảng 0,01 USD mỗi ảnh, <https://dev.meta.ai/docs/pricing-rate-limits>. Có ảnh sản phẩm thì gọi `/images/edits`, không thì `/images/generations`; `size` chỉ quyết định tỉ lệ khung. Kế hoạch chọn dịch vụ ở `ai_engine`: rỗng = tự chọn (Muse trước vì rẻ hơn, lỗi thì sang Gemini), chọn đích danh thì không chuyển sang dịch vụ kia, trừ khi khoá của nó đã bị gỡ. Meta chỉ mở API ở một số nơi (<https://dev.meta.ai/legal/geographic-use-policy>); Việt Nam không nằm trong danh sách cấm nhưng chưa thử đăng ký.

## Giới hạn đã biết

- Gọi Gemini, Muse tạo ảnh và đăng Facebook mới kiểm bằng máy chủ giả.
- Vòng nền cần máy chủ luôn chạy; Render gói miễn phí ngủ thì trễ lượt.

## Kiểm thử

`go test ./internal/handlers -run Content -p 1` (cần `TEST_DATABASE_URL`, ffmpeg). Chạy cả hệ thống với AI giả: đặt `GEMINI_IMAGE_BASE`, `MUSE_API_BASE`, `AI_BASE_URL`. Phần Muse: `-run Muse`.
