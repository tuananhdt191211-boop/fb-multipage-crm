# AI Agent — Product Launch MVP

Bản triển khai bước đầu của thiết kế tự động hóa bán hàng PagePilot (base main 12a22cc).
**Không bật đăng bài thật theo mặc định.** Agent không dùng token Facebook trực tiếp,
không tự chạy quảng cáo, nhắn tin, thay đổi đơn hàng/giá/tồn kho hoặc tiêu ngân sách quảng cáo.

## Luồng dùng

1. Admin cấp feature **AI Agent**, **Website bán hàng**, **AI** cho owner; cần **Lên lịch đăng bài** để duyệt lịch.
2. Owner mở AI Agent từ menu hoặc từ danh sách sản phẩm. Bật Agent, cấu hình giọng thương hiệu; chọn tùy chọn tự tạo bản nháp khi thêm/bật sản phẩm nếu cần.
3. Chọn website, sản phẩm, mục tiêu; bấm tạo bản nháp. Nếu bật tự tạo nháp, hook của CreateProduct/UpdateProduct/PatchProduct tự xếp hàng với mục tiêu sales khi sản phẩm đang bán, còn hàng và website đã xuất bản (kể cả sản phẩm do staff hợp lệ tạo). Mỗi sản phẩm tối đa một chiến dịch tự sinh, vẫn có thể tạo chiến dịch thủ công. Worker đọc tên và mô tả sản phẩm, tạo mô tả, SEO, 1–3 caption, FAQ và kịch bản video. Chỉ gửi các dữ kiện và giọng thương hiệu này đến AI provider đã cấu hình.
4. Kiểm tra sự thật, chỉnh sửa và lưu bản nháp. Lưu có revision để chống ghi đè khi mở nhiều tab.
5. Khi server cho phép đăng, owner chọn tối đa 5 Fanpage đã kết nối, thời điểm đầu tiên (giờ máy người dùng), khoảng cách 60–1440 phút, tùy chọn cập nhật 2 trường SEO. Chọn xác nhận đã kiểm tra rồi duyệt.
6. Backend tạo ScheduledPost trong cùng transaction phê duyệt, thêm URL sản phẩm HTTPS có UTM. Scheduler hiện tại đăng các bài dạng text + link vào thời gian đã duyệt. FAQ, mô tả mới và video script vẫn chỉ là bản nháp.
7. Theo dõi kết quả từng bài trong AI Agent. Hủy chiến dịch để hủy các bài pending; hủy không thể hoàn tác SEO đã áp dụng hoặc bài đã gửi Meta. Tắt Agent hủy mọi chiến dịch đang hoạt động và lịch pending của workspace. Request đang gửi có thể hoàn tất.

## Bật/tắt trực tiếp trong PagePilot (Admin)

Mở **AI Agent → Bật/tắt Agent toàn hệ thống**. Bật tạo bản nháp sản phẩm và/hoặc Sales Agent, bấm **Lưu cấu hình hệ thống**. Không cần vào Render hoặc restart backend sau từng lần thay đổi. Chủ workspace vẫn phải bật Agent và chọn cấu hình riêng như trước.
Hai công tắc đăng Fanpage thật / gửi tin thật tách riêng, yêu cầu xác nhận rõ ràng khi bật. Không tự duyệt nội dung. Việc tắt công tắc dừng nhận việc mới và kiểm tra quyền ngay trước request AI/Meta; request đã bắt đầu có thể hoàn tất. Các lịch đã duyệt/tác vụ đang chờ có thể tiếp tục khi bật lại (hãy hủy trước nếu không muốn tiếp tục).
Chỉ Admin đang hoạt động, không ở chế độ xem như khách, có quyền GET/PUT `/api/v1/admin/agent-runtime`. Một dòng cấu hình có revision, người cập nhật cuối và thời gian lưu trong bảng mới `agent_runtime_settings`. Nếu chưa lưu lần nào, các cờ môi trường cũ là giá trị mặc định; sau khi lưu, database ưu tiên. Không lưu API key trong bảng này. Khi đọc database lỗi, Agent khóa an toàn. Worker được đánh thức ngay khi lưu, vẫn giữ cơ chế ngủ dài để tiết kiệm Neon.
Tùy chọn vận hành khẩn cấp `PAGEPILOT_AGENTS_EMERGENCY_STOP=true` vô hiệu cả bốn công tắc, ưu tiên hơn DB. Đây là cờ vận hành hiếm khi cần; sử dụng UI cho bật/tắt thường ngày.

## Bật ở staging (giá trị mặc định nếu chưa lưu trong UI)

Cấu hình backend bằng .env.local (không commit key) hoặc biến môi trường nơi deploy:
```dotenv
PAGEPILOT_AGENT_ENABLED=true
PAGEPILOT_AGENT_PUBLISH_ENABLED=false
# Sử dụng cấu hình AI hiện có (UI admin hoặc biến AI_BASE_URL, AI_API_KEY, AI_MODEL).
# FRONTEND_URL phải là origin HTTPS của frontend hệ thống (không phải origin tên miền cửa hàng)
# khi muốn duyệt lịch đăng thật.
```
Khởi động lại backend. Feature AI Agent mặc định nằm trong tập "tất cả" của tài khoản có features=null; tài khoản có list feature cụ thể cần admin thêm agents. Profile workspace luôn tắt đến khi owner bật. Cài đặt thử với tài khoản và sản phẩm test; chỉ sau khi đã chạy tests và xem kết quả, đặt PAGEPILOT_AGENT_PUBLISH_ENABLED=true trên một môi trường được phép đăng. Không dùng DB, Fanpage hay API key production để thử.

Các bảng agent_profiles, agent_campaigns, agent_audits và cột scheduled_posts.agent_campaign_id được thêm bởi AutoMigrate khi server chạy. Backup DB trước migration. Nếu migration Agent lỗi, API không cho tạo job và log báo lỗi. Kiểm tra log / migration trước mở quyền. Dữ liệu không tự bị xóa khi tắt tính năng.

## API (prefix /api/v1/agents, JWT + tenancy + owner + agents + sites + ai)

| Method | Path | Body |
|---|---|---|
| GET | /profile | |
| PUT | /profile | enabled, brand_voice, auto_draft |
| GET | /campaigns | |
| POST | /campaigns | site_id, product_id, goal (sales/awareness/messages), request_key |
| GET | /campaigns/:id | |
| PUT | /campaigns/:id/draft | revision, draft |
| POST | /campaigns/:id/retry | |
| POST | /campaigns/:id/cancel | |
| POST | /campaigns/:id/approve | revision, page_ids, start_at (RFC3339), gap_minutes, apply_seo |

Trạng thái: queued → generating → ready → scheduled; failed có thể retry tối đa 2 tổng attempts; cancelled là terminal. Khi đã scheduled, xem trạng thái từng bài (pending, processing, published, partial, failed, cancelled), không dựa vào trạng thái campaign để kết luận đã đăng. Chưa có lưu doanh thu/ROAS riêng cho campaign.
Cơ chế: transaction khóa profile; request_key duy nhất theo workspace; giới hạn 3 campaign/24h/workspace; worker claim FOR UPDATE SKIP LOCKED, lease 2 phút, fencing bằng attempt. Crash trong thời gian generation: lease hết hạn thì failed, chủ shop mới được retry. Model call một request với timeout và output cap.
Hook tự tạo nháp chạy sau khi commit sản phẩm, để việc lưu sản phẩm không phụ thuộc Agent. Nếu DB lỗi, website chưa xuất bản, hết hàng hoặc đã hết quota, có thể không sinh chiến dịch; mở AI Agent tạo thủ công. Chưa có outbox atomic/replay hay hook khi xuất bản cả website.
Không có retry tự động khi đăng Meta thất bại hoặc kết quả mơ hồ (tránh đăng trùng). Worker đăng bài hiện có chưa có recovery/reconciliation an toàn nếu process crash ở processing; cần đối soát Meta thủ công. Wake là in-process; khi chạy nhiều instance, job có thể phải đợi vòng quét idle tối đa 15 phút; nên chạy 1 instance backend ở MVP.
Đăng bài có kiểm tra owner còn hoạt động, các feature còn hiệu lực, Agent enabled, campaign đã duyệt, Fanpage thuộc workspace, thông tin sản phẩm chưa đổi, site đang publish và sản phẩm còn hàng. Kiểm tra ngay trước request Meta nhưng không thể thu hồi request đã gửi.

## Thay đổi an toàn liên quan

- OAuth đăng nhập Facebook vẫn tự đồng bộ Fanpage như trước, nhưng chỉ sau khi định danh chủ workspace, kiểm tra quyền/giới hạn Page và không ghi đè Page của workspace khác. Luồng gộp thủ công giữ nguyên.
- Worker đăng bài scope truy vấn page theo workspace, chỉ page còn kết nối. Bài Agent không được "Đăng ngay" hoặc xóa ở lịch đăng thủ công; quản lý từ Agent Center.
- PublishNow của bài thường kiểm tra trạng thái pending/failed theo cập nhật có điều kiện; tránh bấm trùng khi đang processing.
- Model chỉ tạo JSON nháp, không có tool SQL, HTTP tùy ý hay quyền gửi tin và quảng cáo.
- Owner và admin xem như khách tuân theo middleware hiện có; admin xem như khách chỉ đọc.

## Kiểm thử và deploy

Chạy ở máy có Go SDK đáp ứng phiên bản trong go.mod và Node/npm. Chú ý base repo khai báo Go 1.27.4 nhưng Dockerfile hiện dùng image 1.23-alpine; cần xác nhận toolchain phù hợp khi build (không chỉnh phiên bản dependency của dự án trong patch này).
```sh
cd backend-go
gofmt -w internal/agents internal/models/agent.go internal/handlers/agent*.go
go test ./internal/agents -v
# DB test riêng có tên kết thúc _test, KHÔNG chạy trên DB thật:
TEST_DATABASE_URL='postgres://user:password@localhost:5432/pagepilot_test?sslmode=disable' go test ./internal/handlers -run TestAgentCampaignLifecycle -v
go test ./...
go build ./cmd/server
cd ../web-vue
npm install
npm run i18n:check
npm run build
node scripts/test-seo-functions.mjs
```
Kiểm tra UI thủ công trên staging: tắt flag, bật chế độ nháp, thử tạo từ màn hình sản phẩm, không duyệt được khi thiếu quyền, cancel, chọn Fanpage, preview nội dung, duyệt với Fanpage test và xem ScheduledPost.
Môi trường soạn patch chưa có Go SDK, Vite và dependency Vue/TypeScript. Vì vậy Go unit/integration, production build, kiểm thử UI và i18n extractor chưa được chạy; bản dịch en được thêm thủ công. Kiểm tra cú pháp script TypeScript tách từ Vue đạt (không thay thế kiểm tra compiler SFC). Bộ test SEO JavaScript sẵn có (14 test) đã pass. Không xác nhận production-ready và chưa có deploy nào.

## Phạm vi còn lại

Các bước tiếp theo: outbox/replay sự kiện sản phẩm và website, media/video thật, hội thoại Inbox có kiểm soát, lead scoring/kho tri thức, đơn hàng + chăm sóc theo consent và chính sách Meta, quảng cáo có ngân sách cứng và duyệt, báo cáo attribution/ROI, giám sát job và đối soát idempotency ở Meta. Tính năng này là vertical slice sản phẩm → nháp → duyệt → lịch đăng hữu cơ, không phải tự động toàn bộ quy trình bán hàng.

## Chiến dịch đa phương tiện (ảnh + video + lịch đăng)

- Khi tạo chiến dịch, chọn **Tạo ảnh quảng cáo và video ngắn từ ảnh sản phẩm** (UI mặc định bật). Owner có thể bật riêng tùy chọn **Tự chuẩn bị ảnh và video cho chiến dịch tự động** trong profile; mặc định tắt để không tự tiêu tài nguyên.
- Worker dùng tối đa ba ảnh có trong catalogue của đúng sản phẩm, kiểm tra giới hạn tệp/ảnh và tải URL qua client chống SSRF. Từ ảnh thật, tạo poster vuông 1080×1080 nền trung tính, video slideshow dọc 720×1280 (3 giây/cảnh), không âm nhạc. Không gọi model ảnh/video tính phí, không bịa hình dáng sản phẩm. JPG/PNG/GIF/WebP được hỗ trợ; định dạng không đọc được sẽ bỏ qua.
- Thành phẩm lưu vào bucket R2/S3 đã cấu hình bằng biến môi trường backend (prefix `agent/`, khóa ngẫu nhiên). Không lưu video vào Neon. Khi chưa có kho, FFmpeg bị lỗi hoặc không có ảnh hợp lệ, vẫn giữ nội dung nháp và ảnh/video gốc HTTPS nếu có; UI báo rõ nguyên nhân. Không tự thêm tệp do model chỉ định.
- Khi duyệt, chọn định dạng từng caption: văn bản, ảnh, video; mặc định gợi ý ảnh cho bài 1, video cho bài 2 nếu có. API `POST /agents/campaigns` thêm `creative: true`, `PUT /profile` thêm `auto_creative`, `POST /campaigns/:id/approve` thêm mảng `media` (none/image/video theo vị trí bài). Không nhận URL media từ client. Backend lưu lịch cùng giao dịch duyệt và kiểm tra lại media đã duyệt trước khi gửi Meta.
- Job có media lease tối đa 5 phút, giai đoạn ảnh/video giới hạn 100 giây; giữ quota 3 chiến dịch/24h/workspace. Nếu job bị hủy, sản phẩm đổi hoặc ghi kết quả thất bại, cố gắng xóa tệp đã tạo. Các tệp đã lưu thành công dùng cho preview/lịch đăng; nên cấu hình lifecycle riêng cho prefix `agent/` từ 45 ngày trở lên (lịch tối đa 30 ngày). Không tự thay đổi bucket production.
- Cần FFmpeg có libx264, R2/S3 public HTTPS và ảnh sản phẩm hợp lệ mới tạo được video thực. Đây là video dựng từ ảnh, không phải video sinh cảnh bằng Gemini/Muse. Mọi nội dung vẫn phải được duyệt; không tự bật đăng thật.

### Marketing Agent — sinh nội dung AI và đo hiệu quả

- Khi tạo chiến dịch thủ công, chủ workspace có thể chọn **Sinh ảnh và video bằng Gemini AI**. Mặc định tắt; tự tạo bản nháp từ sản phẩm không gọi dịch vụ media tính phí.
- Máy chủ cần `PAGEPILOT_AGENT_AI_MEDIA_ENABLED=true`, `GEMINI_IMAGE_API_KEY`, `AI_IMAGE_MODEL` (model Gemini hỗ trợ xuất ảnh), `GEMINI_VIDEO_API_KEY`, model video phù hợp (`AI_VIDEO_MODEL` nếu cần), kho R2/S3 công khai như mục media và FFmpeg. Không đặt khóa API trong frontend hoặc repository.
- Agent gửi ảnh tham chiếu sản phẩm đến Gemini, yêu cầu giữ đúng sản phẩm và không thêm công dụng/giá/nhãn mới. Video 9:16 được bỏ audio trước khi lưu. Ảnh/video cần được người dùng xem và duyệt trước khi lập lịch. Nếu lỗi, sử dụng bản dựng cục bộ hoặc ảnh/video có sẵn nếu có; hiển thị cảnh báo.
- Tối đa một lần khởi tạo sinh media trên mỗi chiến dịch (một ảnh và một cảnh video); không tự gửi lại sau lỗi/crash, kể cả khi thử lại chiến dịch. Giới hạn chung 3 chiến dịch/24h/workspace bao gồm chiến dịch tự động; giới hạn này riêng với Video Studio. Provider có thể tính phí cả khi lỗi; cần đặt ngân sách/hạn mức phía Google. Khi tắt Agent, yêu cầu đã gửi có thể hoàn tất ở provider, nhưng không tự đăng.
- Mở chiến dịch đã duyệt → **Hiệu quả chiến dịch** → **Xem báo cáo**. API GET `/agents/campaigns/:id/metrics` chỉ trả số liệu của workspace sở hữu chiến dịch và website. Báo cáo đếm phiên Facebook UTM `agent_<id>` từ lúc duyệt, phiên thêm giỏ, phiên đặt hàng, đơn chưa hủy, đơn đã thanh toán và giá trị (VND). Tỷ lệ chuyển đổi là phiên có đơn chưa hủy / phiên truy cập. Không cộng đơn của nguồn khác, website khác hoặc workspace khác.
- Số liệu phụ thuộc tính năng theo dõi của website, UTM và thời gian lưu phiên (180 ngày); không phải toàn bộ đơn hàng, lượt hiển thị Facebook, lợi nhuận hay ROAS. Không ước tính số liệu chưa có. Lỗi truy vấn báo lỗi thay vì hiện số 0.
