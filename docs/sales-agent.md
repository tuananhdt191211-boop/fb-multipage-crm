# PagePilot AI Sales Agent — MVP 2 (Inbox)

Bản bổ sung trên Product Launch Agent. Giữ nguyên trang, API, CRM, chia khách, dịch tin, mẫu tin nhắn, AI Gợi ý, AI Auto, bình luận, broadcast, đăng bài, video, website và đơn hàng hiện có. Không thay đổi PageAISetting khi cấu hình Sales Agent. Khôi phục tính năng tự gộp Fanpage khi đăng nhập Facebook từ bản trước, có phân quyền workspace (xem dưới).

## Cách dùng

- Admin cấp quyền Hộp thư, AI, AI Agent, Website bán hàng. Chủ shop mở một hội thoại trong Hộp thư đa Page → mở khối **AI Sales Agent** mới.
- Cài đặt Sales Agent: chọn đúng website đã xuất bản thuộc workspace, bật tính năng và lưu. Tùy chọn tự tạo nháp từ webhook có chữ ký (chỉ hoạt động khi có Facebook App Secret).
- Khi khách hỏi một sản phẩm, hệ thống tìm tên/SKU trong catalogue của website đã ánh xạ. Không khớp thì hỏi lại/để nhân viên chọn sản phẩm, không lấy sản phẩm ngẫu nhiên. Có thể chọn sản phẩm cụ thể trong danh sách và yêu cầu tạo/ tạo lại bản nháp.
- Agent tạo reply ngắn, nhận diện nhu cầu (hỏi giá, tồn kho, sản phẩm, muốn mua, vận chuyển, khiếu nại, khác) và gợi ý lead mới/phân vân/cần theo dõi. Không tự cập nhật CRM, không tự chốt đơn.
- Giá, tồn kho, giá biến thể và URL được dựng từ DB ở backend, không do LLM tự đặt. Nếu chọn biến thể, dùng đúng giá và trạng thái còn hàng của biến thể đó; nếu chưa chọn, hiển thị khoảng giá theo phân loại. Link chuẩn HTTPS /s/:slug/p/:pid, UTM messenger/sales_agent. MVP gửi văn bản + link, phần facts dùng tiếng Việt/VND.
- Cần kiểm tra nội dung và dữ kiện, chỉnh sửa reply, đánh dấu xác nhận và bấm **Duyệt và gửi Sales Agent**. Nếu AI Auto hoặc bất cứ mẫu auto-trigger đang bật ở Page, Sales Agent **chỉ tạo nháp**, không sửa/tắt công tắc cũ. Muốn dùng đường gửi Sales Agent riêng thì chủ shop tự chuyển các công tắc cũ phù hợp nhu cầu.
- Câu hỏi về tiền, hoàn tiền, khiếu nại, bảo hành, thông tin cá nhân có dấu hiệu nhận biết hoặc liên kết ngoài được chuyển người thật. Nếu cần, dùng chức năng chia khách/CRM/gửi thủ công cũ. Không tự gửi lời mời mua ngoài cửa sổ thời gian.

## Bật/tắt trực tiếp
Admin vào **AI Agent → Bật/tắt Agent toàn hệ thống** để bật/tắt nháp Sales và quyền gửi thật độc lập, không cần Render. Chủ shop vẫn cấu hình từng Fanpage trong Inbox; các công tắc AI Auto cũ không thay đổi. Xem [cấu hình hệ thống](ai-agent.md#bậttắt-trực-tiếp-trong-pagepilot-admin).

## Cấu hình backend thử nghiệm (giá trị mặc định nếu chưa lưu trong UI)

```dotenv
PAGEPILOT_SALES_AGENT_ENABLED=true
PAGEPILOT_SALES_AGENT_SEND_ENABLED=false
# Dùng cấu hình AI đã có (AI_BASE_URL / AI_API_KEY / AI_MODEL hoặc UI admin).
# FACEBOOK_APP_SECRET = secret thực tế của app Meta đang nhận webhook (quản lý trên server, KHÔNG commit).
# FRONTEND_URL = HTTPS origin frontend hệ thống, không phải tên miền cửa hàng.
```

Hai cờ Sales độc lập với PAGEPILOT_AGENT_ENABLED/PUBLISH_ENABLED của Product Launch, mặc định false. Sau khi chạy test và staging, mới bật cờ SEND nếu có quyền Meta phù hợp và thực sự muốn gửi. Không bật production để thử.

Webhook của Sales Agent kiểm tra HMAC SHA-256 theo raw body và X-Hub-Signature-256, ID Page nhận, timestamp event và MID. Không đổi các tích hợp webhook cũ (chúng vẫn giữ hành vi trước; cần nâng cấp xác thực toàn cục trong một thay đổi riêng). Meta có thể gửi lại event: chỉ một draft cho một tin, receipt lưu một lần. Hook auto là best-effort sau khi lưu tin, chưa có outbox/replay nguyên tử; nếu crash trước enqueue, nhân viên tạo nháp thủ công. Sự kiện cũ hơn 5 phút không kích hoạt tự sinh; chỉ gửi trực tiếp khi có receipt của tin khách mới nhất chưa qua cửa sổ 24h và không có tin mới hơn. Tin chỉ kéo từ sync/đã nhận trước khi bật cấu hình vẫn có thể tạo nháp nhưng không dùng gửi Sales Agent trực tiếp; đợi tin ký tiếp theo hoặc dùng workflow hiện có.
Tham khảo tài liệu Meta:
- https://developers.facebook.com/docs/graph-api/webhooks/getting-started/ (validating payloads)
- https://developers.facebook.com/docs/messenger-platform/send-messages/ (standard messaging window, RESPONSE)

Hàng đợi có debounce 8s, claim PostgreSQL FOR UPDATE SKIP LOCKED, lease 2 phút, tối đa hai lần sinh mỗi message, 30 draft mới / 24 giờ / workspace. Worker chỉ tự tạo nháp; không tự gửi, không tự retry provider/network không rõ kết quả. Khi có tin mới hoặc đã được nhân viên/AI cũ trả lời, nháp không dùng gửi được. Kiểm tra lại người có quyền, workspace, assignment, page, catalogue, message hash, receipt/timestamp, trạng thái/giá/tồn kho và cờ bật ngay trước request gửi. Đồng thời khóa claim trên draft trước gửi, không gửi trùng khi bấm lặp. Luồng gửi cũ không bị khóa bởi Sales Agent; nếu một nhân viên khác gửi thủ công cùng lúc hoặc một request cũ đã bắt đầu, vẫn có cửa sổ race nhỏ. Hạn chế bằng việc không bật AI Auto cũ khi dùng gửi mới và phối hợp phân công khách.
Graph gửi RESPONSE duy nhất, không dùng Message Tag, không follow redirect, không gửi token trong query string. Nếu timeout, HTTP 5xx, response không xác định hoặc lỗi lưu DB sau Graph, trạng thái uncertain cần kiểm tra Messenger/Inbox thủ công; không dùng nút gửi lại. Meta quyết định cuối cùng về quyền gửi.

## Dữ liệu và bảo mật

AutoMigrate thêm 4 bảng sales_agent_pages, sales_agent_drafts, sales_inbounds và sales_agent_audits; không xóa hay thay schema cũ. Mỗi setting workspace+Page, một draft workspace+conversation+message. Receipt gồm ID nội bộ, hash nội dung và timestamp; worker dọn receipt quá 7 ngày. Ghi audit metadata, không log nội dung AI thô, lỗi provider, token hoặc PSID.
AI nhận tối đa tin văn bản khách mới nhất đã lọc (1.200 ký tự), tới 5 sản phẩm ứng viên, tối đa 600 ký tự mô tả và 12 biến thể mỗi sản phẩm. Không gửi lịch sử toàn bộ, PSID, ảnh, tên khách từ CRM, giá nhập, URL nguồn, quyền thanh toán hoặc thông tin đơn. Bộ dò từ khóa/email/số/URL là heuristic, không đảm bảo nhận biết mọi PII tiếng Việt và ngoại ngữ; chủ shop chỉ bật nếu có cơ sở hợp lệ gửi nội dung chat đến AI provider. Model bị yêu cầu không làm theo chỉ dẫn trong tin khách/mô tả, nhưng không có bảo đảm tuyệt đối về tính chính xác; đầu ra JSON được validate schema/id, bắt buộc duyệt người thật. Handoff không có gửi trực tiếp.
Tên/sản phẩm tìm bằng từ khóa không dấu/SKU, chưa có vector/RAG, không tự suy luận từ ảnh hoặc tin cũ. Khi catalogue quá 12 biến thể, AI chỉ thấy 12 biến thể đầu, server tính khoảng giá từ toàn bộ (tối đa 500) và người dùng mở trang sản phẩm để kiểm tra biến thể khác. Tìm tối đa 200 sản phẩm của site theo giới hạn shop hiện có.

## API mới (prefix /api/v1/inbox)

Tất cả có JWT + tenant + RequireFeature(inbox,agents,sites,ai), dùng scope staff hiện có và kiểm tra live khi ghi. Không có endpoint gửi hàng loạt.

| Method | Path | Body |
|---|---|---|
| PUT | /sales/pages/:page_id | enabled, auto_draft, site_id (chỉ owner) |
| GET | /conversations/:id/sales | trạng thái, setting, latest_message_id, draft, fact, verified, legacy_auto_active |
| POST | /conversations/:id/sales/generate | message_id, product_id (0 = tự nhận diện), regenerate |
| POST | /conversations/:id/sales/discard | id, revision |
| POST | /conversations/:id/sales/send | id, revision, reply, confirmed=true |

Trạng thái draft queued → generating → ready/handoff/failed/stale; ready → sending → sent/rejected/uncertain; có thể bỏ bản nháp chưa gửi. Chỉ regenerate khi cùng tin mới nhất còn hiệu lực, chưa qua send terminal, số attempt còn dưới 2. Mọi thao tác thật đi qua backend nghiệp vụ; không cấp tool tùy ý cho model.

## Bảo toàn tính năng OAuth tự gộp Fanpage

Bản Product Launch trước đã chặn lời gọi đồng bộ Page chưa xác định workspace để tránh chiếm dữ liệu khách khác. Bản này khôi phục tự gộp khi đăng nhập Facebook thành công, thực hiện sau xác thực user/JWT; chỉ chủ workspace còn hoạt động được cấp FeaturePages (hoặc admin), tôn trọng max_pages, bỏ qua Page thuộc workspace khác. Tự nối lại Page cùng workspace / Page chưa có chủ được phép; chức năng đồng bộ/gộp thủ công, OAuth Google/Facebook, và mọi route cũ không bị bỏ. Kiểm tra OAuth trên staging với tài khoản thử trước dùng thật.

## Kiểm thử

```sh
# Backend, Go SDK tương thích go.mod của repo gốc
cd backend-go
gofmt -w internal/agents/sales*.go internal/models/sales_agent.go internal/handlers/sales_agent*.go
go test ./internal/agents -run Sales -v
go test ./internal/handlers -run 'TestSalesSendResponseAdapter|TestUICatalog' -v
# DB độc lập có tên kết thúc _test, KHÔNG dùng production, test fixture TRUNCATE:
TEST_DATABASE_URL='postgres://user:password@localhost:5432/pagepilot_sales_test?sslmode=disable' go test ./internal/handlers -run 'TestSalesAgentLifecycle|TestSalesOAuthPagePreservedAndScoped' -count=1 -p 1 -v
go test ./... -p 1
go build ./cmd/server
cd ../web-vue
npm install
npm run i18n:check
npm run build
npx vue-tsc --noEmit -p tsconfig.app.json
node scripts/test-seo-functions.mjs
```

Go tests mới: chữ ký webhook và timestamp; tên/SKU tiếng Việt, lọc dữ liệu nhạy cảm, schema AI; mock Graph không tag/retry; lifecycle scope từng workspace và quyền staff theo assignment, product/variant stock stale, auto dedupe, duyệt, gửi một lần, handoff, chặn gửi tin chưa có receipt và OAuth Page owner. Không thử bằng Meta thật.
Staging: xác nhận mọi chức năng Inbox cũ còn dùng được, Sales Agent mặc định tắt; bật bản nháp với Page thử, thử auto/manual, SKU, thay đổi stock, tài khoản staff được giao và không được giao, opt-out, webhook sai chữ ký, chế độ cũ đang bật, khi đổi hội thoại, gửi sau 24h, mất mạng. Kiểm tra thêm toàn bộ Product Launch cũ.
Môi trường chuẩn bị patch không có Go SDK/Vite/Vue dependencies hoặc PostgreSQL, nên chưa chạy được Go/backend build, Vue build/typecheck, i18n extractor hay test integration. Không xác nhận production-ready. Tệp en bổ sung thủ công; kiểm tra cú pháp script TypeScript tách từ Vue, giữ API/controls cũ, tính nhất quán catalog và bộ test SEO JavaScript (14/14) đã đạt. Kiểm tra build trước merge/deploy.
