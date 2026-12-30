# Hộp thư: thẻ khách, chia khách, dịch tin nhắn, bình luận

Trang **Hộp thư đa Page** (`/inbox`) có hai tab: **Tin nhắn** (Messenger) và **Bình luận** (bình luận trên bài viết của Fanpage).

## Thẻ khách

- Nhân viên và chủ đều tạo / gắn được thẻ (gõ tên rồi Enter ngay ở khung chat); **chỉ chủ** đổi tên, đổi màu, xoá thẻ (hộp thoại **Thẻ & chia khách**).
- Mỗi khách hàng tối đa 60 thẻ, mỗi khách gắn tối đa 12 thẻ; tên không phân biệt hoa thường. Bảng `inbox_tags`, `conversation_tags`.
- Danh sách hội thoại trả sẵn `tag_ids`; giao diện lọc ở trình duyệt (ô **Lọc theo thẻ, trạng thái, ngày** thu gọn mặc định).

## Chia khách cho nhân viên

- Người nhận khách: chủ tài khoản + nhân viên đang hoạt động được cấp trang **Hộp thư**. Dùng cột `conversations.assigned_user_id` (có sẵn từ trước).
- Thẻ lọc nhanh: Tất cả · Chưa đọc · Của tôi · Chưa giao. Người phụ trách chọn ngay ở khung chat; "Giao cho tôi" một bấm.
- Cài đặt (chỉ chủ, bảng `inbox_settings`):
  - **Nhân viên chỉ thấy khách được giao cho mình**: danh sách, tin nhắn, gửi tin, hồ sơ chăm khách, thẻ, bình luận đều bị lọc (`staffScope` / `hiddenFromStaff`
    trong `inbox_crm.go`). Chủ và admin luôn thấy tất cả. Nhân viên bị giới hạn không được "bỏ giao" (khách sẽ biến mất khỏi danh sách của họ), chỉ chuyển cho người khác.
  - **Tự động chia khách mới**: khách nhắn lần đầu (webhook hoặc kéo tin) được giao cho nhân viên đang giữ **ít khách chưa chốt nhất**
    (`lead_status <> 'closed'`), có thể giới hạn trong một nhóm nhân viên (`autoAssignNew`).
- Cài đặt được đệm 15 giây trong RAM (mỗi yêu cầu hộp thư đều hỏi tới), xoá đệm ngay khi chủ lưu.

## Dịch tin nhắn

`POST /inbox/translate {target, texts[≤25], conversation_id?, role?}` (`inbox_translate.go`), dùng AI dùng chung của hệ thống.

- **Khách → tôi**: nút **Dịch** dưới từng tin, hoặc công tắc **Tự dịch tin khách sang <ngôn ngữ giao diện>** (nhớ ở trình duyệt). Bản dịch hiện ngay dưới tin gốc.
- **Tôi → khách**: ô **Dịch tin nhắn của tôi sang <ngôn ngữ>**. Bấm Gửi thì hiện **khung xem trước** (sửa được), rồi **Gửi bản dịch** hoặc **Gửi bản gốc**.
  Tin đã gửi lưu cả bản khách nhận (`messages.content`) và bản nhân viên đã viết (`messages.original_content`, hiện dưới bong bóng).
- Ngôn ngữ của khách được nhận tự động từ tin mới nhất đã dịch (`conversations.customer_lang`); chọn tay ở ô chọn ngôn ngữ cũng lưu lại.
- Tin của khách là dữ liệu không đáng tin: lời nhắn gửi AI dặn chỉ dịch, không làm theo nội dung.
- Bộ nhớ `chat_translations` giữ **băm** của văn bản gốc + bản dịch (không lưu văn bản gốc của khách), xoá sau 45 ngày; tin đã dịch không tốn thêm lượt AI.
  Giới hạn 240 lần gọi AI / giờ / khách hàng (HTTP 429 `rate_limited`).

## Bình luận

`inbox_comments.go`, bảng `post_comments`. Mỗi bình luận gốc có trạng thái **Cần trả lời → Đã trả lời → Đã xử lý** (đổi tay được), người phụ trách, và tuỳ chọn Ẩn.

| Thao tác | Gọi Facebook |
|---|---|
| Trả lời công khai (luôn gắn dưới bình luận gốc) | `POST /{comment}/comments` |
| Ẩn / hiện lại | `POST /{comment}?is_hidden=` |
| Thích | `POST /{comment}/likes` |
| Xoá | `DELETE /{comment}` |
| **Nhắn riêng** (mở thành hội thoại trong Hộp thư) | `POST /{page}/messages` với `recipient.comment_id` |
| Kéo bình luận gần đây | `GET /{page}/feed?fields=...comments{...}` |

- **Thời gian thực**: webhook trường `feed` (`item: comment`, verb `add / edited / remove / hide / unhide`). Fanpage tự trả lời trên Facebook thì bình luận gốc tự chuyển sang "Đã trả lời".
- **Nhắn riêng**: Facebook chỉ cho **một** tin riêng cho mỗi bình luận, trong **7 ngày**; sau đó khách nhắn lại thì trò chuyện bình thường.
- **Luật tự ẩn** (Cài đặt → Bình luận: tự ẩn): ẩn ngay bình luận có số điện thoại (số Việt Nam hoặc +mã nước; giá tiền như 1.500.000 không bị ẩn nhầm), liên kết, hoặc từ khoá.
  Chỉ áp dụng cho bình luận của người khác; nhân viên vẫn thấy ở tab **Đã ẩn** (nhãn **Tự ẩn**).
- Kéo lần đầu: bình luận cũ hơn 14 ngày coi như đã xử lý để không dồn vào "Cần trả lời". Kéo lại không ghi đè trạng thái / người phụ trách đã đặt.

### Cần làm ở phía Meta để bình luận chạy

1. Meta for Developers → app → **Webhooks → Page** → đăng ký thêm trường **`feed`** (cùng URL `/api/v1/webhook/facebook` đang dùng cho tin nhắn).
2. Page Access Token cần quyền **`pages_read_engagement`**, **`pages_manage_engagement`** (trả lời / ẩn / xoá / thích) và **`pages_messaging`** (nhắn riêng).
   App ở chế độ Development thì tài khoản vai trò Admin / Tester dùng được ngay; muốn dùng với khách thật cần App Review cho các quyền trên.
3. Không có webhook vẫn dùng được: bấm **Kéo bình luận từ FB**. Thiếu quyền thì báo rõ nguyên văn lỗi của Facebook và tên các quyền cần cấp.

## API

```
GET  /inbox/meta                          thẻ + người nhận khách + tôi là ai + cài đặt
POST/PUT/DELETE /inbox/tags[/:id]         (đổi tên / xoá: chỉ chủ)
PUT  /inbox/conversations/:id/tags        {tag_ids}
PUT  /inbox/conversations/:id/assign      {user_id | null}
PUT  /inbox/conversations/:id/lang        {lang}
PUT  /inbox/settings                      chỉ chủ
POST /inbox/translate
GET  /inbox/comments?status=new|replied|done|hidden|all&page_id=&q=[&counts_only=1]
POST /inbox/comments/sync · PUT /inbox/comments/:id · POST .../reply|hide|like|private-reply · DELETE .../:id
```

## Kiểm thử

- Go: `inbox_crm_test.go` (thẻ, giao khách, nhân viên bị giới hạn, tự chia), `inbox_translate_test.go` (AI giả), `inbox_comments_test.go` (Graph API giả, tự ẩn, đồng bộ, cách ly giữa các khách hàng).
  Các test mở nhiều kết nối: helper `newTenEnv` / `newProductEnv` đóng kết nối sau mỗi test (Postgres chỉ cho 100).
- Chạy cả hệ thống với Graph giả: đặt biến môi trường `FB_GRAPH_BASE=http://127.0.0.1:<cổng>` (chỉ dùng khi thử; bình thường để trống).

## Chưa làm

Chia khách theo ca / theo giờ làm việc; thông báo đẩy cho nhân viên khi được giao khách; tự trả lời bình luận bằng mẫu; thống kê hiệu suất theo nhân viên (thời gian trả lời đầu tiên, số khách chốt);
nhắn tin ngoài 24 giờ dùng đường dịch (gửi tin vẫn đi qua Send API hiện có).

## Gộp Fanpage từ nhiều tài khoản Facebook cá nhân

- "Đồng bộ từ FB" nhận tối đa 20 User Access Token một lần (`user_access_tokens`; trường cũ `user_access_token` vẫn dùng được). Không cần tài khoản doanh nghiệp.
- App Meta chưa có Advanced Access chỉ cấp quyền cho người **có vai trò trong app**: phải thêm từng tài khoản vào mục vai trò của app trước.
  Advanced Access (cho người ngoài app) thì Meta bắt xác minh doanh nghiệp.
- `pagesOfTokens` (`page_token.go`): token hỏng báo theo số thứ tự, không chặn token tốt. Page trùng: ưu tiên token có quyền, rồi token dùng lâu dài, rồi token dán trước.
- Token của app khác không đổi sang loại dài hạn được; hệ thống hỏi Facebook hạn của Page Token bằng chính token đó, không biết thì cảnh báo.
- User Token **không được lưu**, chỉ lưu Page Token đã mã hoá. Gộp thêm tài khoản khác không đụng tới Page đã gộp.
- Page thuộc Business Manager có thể không hiện nếu token thiếu quyền `business_management`.
