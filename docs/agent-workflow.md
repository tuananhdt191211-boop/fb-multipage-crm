# Quy trình AI Agent tổng thể — PagePilot

Đây là lớp điều phối bổ sung trên Product Agent, Creative/Marketing Agent, Sales Agent và các công cụ website/đăng bài hiện có. Không tự đăng, tự gửi tin, tạo đơn, thu tiền hoặc thay đổi quảng cáo. Không thay đổi công tắc meta hoặc AI Auto cũ.

## Sử dụng

1. Admin vào AI Agent, bật tạo bản nháp sản phẩm và Sales Agent (quyền đăng/gửi thật tách riêng).
2. Owner bật Agent của workspace và nhập giọng thương hiệu. Mở **Quy trình AI Agent** ở đầu trang hoặc `/agents/workflow`.
3. Bật điều phối; nếu muốn, bật tự tiếp nhận sản phẩm mới và dựng media từ ảnh thật. Tiếp nhận kho đang bán của website đã xuất bản hoặc chọn sản phẩm riêng. Tự tiếp nhận không gọi Gemini media tính phí. Nhóm thủ công có thể chọn Gemini nếu dịch vụ sẵn sàng và xác nhận chi phí.
4. Theo dõi hàng đợi: chờ hạn mức → chờ xử lý → tạo nháp → chờ duyệt. Dùng ưu tiên cao, hủy hoặc đưa lại vào hàng đợi nếu bị chặn. Mở chiến dịch liên kết để xem và duyệt toàn bộ nội dung, ảnh/video và lịch của chiến dịch một lần. Từng bài vẫn báo trạng thái đăng thực tế.
5. Trong quy trình, ánh xạ mỗi Fanpage với đúng website bằng API Sales Agent hiện có; chỉ bật auto draft khi webhook xác thực sẵn sàng. Danh sách bản nháp tư vấn 24 giờ chỉ là tổng quan, mở hội thoại để xem và xác nhận từng tin mới nhất. Mọi kiểm tra live của Sales Agent vẫn giữ.
6. Đơn hàng và thống kê chuyển đến màn hình website sẵn có. Xem báo cáo chiến dịch trên chi tiết chiến dịch đã duyệt. Báo cáo không phải ROAS toàn kênh.

Trang `/help` hướng dẫn toàn bộ chức năng dự án, có chủ đề quy trình, video Agent, xử lý nhiều sản phẩm và xử lý lỗi. Dùng cùng danh mục dịch quản trị hiện có.

## Hàng đợi và giới hạn

- Hai bảng mới `agent_workflow_settings` và `agent_workflow_items`, tự migrate; nếu migration thất bại, Product Agent cũ vẫn chạy.
- Điều phối mặc định tắt. Khi bật auto enroll, hook sản phẩm mới đủ điều kiện lưu bền vững item theo workspace/site/product, không trực tiếp tạo campaign và không mất sản phẩm vượt quota. Mỗi item một sản phẩm, tối đa 1.000 item mỗi yêu cầu nhận hàng loạt; các item trùng không bị thêm lại.
- Giữ trần 3 campaign/24h/workspace hiện có (bao gồm manual và legacy). Promotion và manual cùng khóa profile workspace. Worker claim từng item trong transaction, kiểm tra quyền, trạng thái sản phẩm/site, liên kết campaign hiện có phù hợp (cùng fingerprint, đủ yêu cầu media), hoặc tạo campaign mới và audit. Không dùng AI trước khi được tiếp nhận quota. Ưu tiên cao trước rồi FIFO trong mức ưu tiên.
- Worker đọc các workspace có việc chờ, quét theo con trỏ để tránh chặn các workspace khác; thức khi thêm item/lưu cài đặt/bật runtime. Khi không có việc được tiếp nhận, ngủ tối đa 15 phút để không giữ Neon thức. Việc hết quota được thử lại sau khi cửa sổ 24h giải phóng, không auto nâng hạn mức.
- Tắt workflow chỉ ngừng tiếp nhận từ hàng đợi, không hủy campaign đã nhận. Tắt profile bằng thao tác cũ hủy item waiting/blocked và lịch pending như trước. Tắt toàn hệ thống ngừng xử lý mới; yêu cầu đang thực hiện có thể hoàn tất. Workflow không tự bật các cờ publish/send.
- Hook sau commit vẫn best-effort: nếu server crash trước khi ghi intake dùng bulk intake để bổ sung. Khi bật auto enroll, lần xuất bản website mới cũng tiếp nhận các sản phẩm đủ điều kiện đã nhập trước đó. Không tự quét toàn bộ website cũ ngoài thao tác bulk. Hủy và retry item trước admission không hủy/xóa sản phẩm; đã admission thì dùng thao tác chiến dịch cũ.
- Nếu media Gemini đã chọn nhưng backend mất cấu hình trước admission, item blocked để người dùng kiểm tra. Auto media thông thường cần R2/S3 và FFmpeg, Gemini cần backend cấu hình riêng. Giữ quota và chống gọi lại tác vụ media tính phí của worker cũ; không có cam kết nhà cung cấp luôn sinh được video.

## API

Cùng nhóm owner-only `/api/v1/agents`, yêu cầu tính năng Agents, Sites, AI. Chế độ xem như khách chỉ đọc.
- GET /workflow?offset=0&status=waiting (status tùy chọn; 50 item/trang): config, counts, stages, trạng thái campaign/post, quota.
- PUT /workflow: enabled, auto_enroll, creative, revision (optimistic lock).
- POST /workflow/enqueue: site_id, all hoặc product_ids, creative, generative, confirm_cost (bắt buộc khi yêu cầu Gemini).
- POST /workflow/items/:id: action = prioritize/normal/cancel/retry (chỉ item chưa admission).
- GET /workflow/sales (thêm quyền Inbox): metadata tối thiểu, counts và cài đặt Fanpage, không gửi nội dung tin nhắn hay thông tin khách.
- /inbox?conversation=:id chỉ mở hội thoại trong danh sách đã được API cấp quyền. /agents?campaign=:id kiểm tra scope qua API detail sẵn có.

Kiểm thử tích hợp cần PostgreSQL DB độc lập có tên kết thúc bằng _test:
```sh
cd backend-go
TEST_DATABASE_URL='postgres://user:password@localhost:5432/pagepilot_test?sslmode=disable' go test ./internal/handlers -run 'TestAgentWorkflowQueue|TestAgentCampaignLifecycle|TestAgentRuntimeSwitchboard|TestSalesAgentLifecycle' -count=1 -v
go test ./...
cd ../web-vue
npm run i18n:check
npx vue-tsc --noEmit -p tsconfig.app.json
npm run build
```
