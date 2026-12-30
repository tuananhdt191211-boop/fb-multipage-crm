# Quét bài Facebook để đăng lại

Mục "Quét bài để đăng" (`/quet-bai`): quét bài có sẵn của Fanpage, lọc, chọn, sửa chữ (tay hoặc AI), chọn Fanpage nhận và khung giờ. Mỗi bài thành một `ScheduledPost` cho bộ lập lịch có sẵn (`PostHandler`). Không bài nào được đăng nếu khách chưa bấm "Duyệt và lên lịch".

Khác với "Tự động đăng" (`auto-post.md`): bên đó theo dõi kênh nguồn và tự đăng **video** mới; ở đây khách chọn từng bài, gồm ảnh, nhiều ảnh, video, chữ.

## Facebook cho quét gì (kiểm tra tài liệu Meta tháng 12/2026)

| Nguồn | Được không |
|---|---|
| Fanpage đã kết nối | Được, bằng token của chính Fanpage đó |
| Fanpage của người khác | Chỉ khi app Meta được duyệt [Page Public Content Access](https://developers.facebook.com/documentation/development/features-reference/page-public-content-access) (App Review + xác minh doanh nghiệp). Mục đích Meta ghi là phân tích và hiển thị bài, không nhắc tới đăng lại, nên có thể bị từ chối |
| Nhóm | Không. [Groups API đã bị gỡ 22/4/2024](https://developers.facebook.com/documentation/development/graph-api/changelog/version19.0), kể cả với quản trị viên nhóm |

**Không cào trang facebook.com.** Meta [chỉ cho lấy dữ liệu tự động qua graph.facebook.com](https://developers.facebook.com/documentation/development/terms-and-policies/automated-data-collection). Nguồn không đọc được thì khách dùng "Thêm bài bằng tay" (chép chữ, tải ảnh / video lên).

## Mã nguồn

- `handlers/fb_repost.go`: API `/api/v1/reposts` (`RequireFeature(posts)`): `GET ""`, `POST /scan` (một nguồn, 50 bài mỗi lần, `after` để đọc tiếp), `POST /rewrite`, `POST /schedule`. Test: `fb_repost_test.go`.
- Web: `views/RepostView.vue`, `components/RepostDialog.vue`, `components/RepostManualDialog.vue`, `lib/reposts.ts`.

## Điều cần giữ

- **Link ảnh / video của Facebook chỉ sống vài ngày.** `scheduled_posts.source_post_id` + `media_json` giữ bài gốc; `repostMediaFor` xin link mới ngay trước khi đăng, không được thì dùng link cũ. Ảnh, video không lưu trên máy chủ của ta.
- Bài nhiều ảnh: `publishAlbum` tải từng ảnh với `published=false` rồi ghép bằng `attached_media`. API không cho trộn ảnh và video nên bài lẫn lộn chỉ lấy ảnh. Tối đa 10 ảnh.
- `repostSlot` tìm chỗ trống giữa các bài đã xếp của **từng** Fanpage (khác `autoPostSlot`, vốn luôn xếp sau bài cuối).
- Mặc định không đăng lại lên chính Fanpage gốc. "Đã đăng lại" suy ra từ `source_post_id`, không có bảng riêng.
- Bài không thuộc Fanpage đã kết nối phải có `rights = true`. Máy chủ tự xác định theo mã Fanpage trong `source_id`, không tin trường `own` từ trình duyệt.
- Ảnh / video tải lên bằng tay nằm ở `uploads/posts` như bài lên lịch thường: máy chủ Render khởi động lại là mất nếu không gắn ổ đĩa.

## Cấu hình quyền đăng bài

Mặc định đăng nhập Facebook giữ nguyên quyền đang dùng. Sau khi ứng dụng Meta được duyệt quyền `pages_manage_posts`, đặt biến môi trường backend `FACEBOOK_PUBLISHING_ENABLED=true`, khởi động lại rồi kết nối lại Fanpage để cấp token mới. Nếu chưa được duyệt, giữ biến này ở trạng thái tắt để không làm gián đoạn đăng nhập. Token đã cấp theo cách thủ công vẫn hoạt động nếu có quyền đăng bài.

## Kiểm thử

`go test ./internal/handlers -run Repost -p 1` (cần `TEST_DATABASE_URL`).
