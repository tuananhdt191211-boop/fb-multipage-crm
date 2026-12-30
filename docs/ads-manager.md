# Quản lý quảng cáo Facebook Ads / Google Ads / TikTok Ads

Trang **Quảng cáo** (`/ads`): kết nối nhiều tài khoản quảng cáo, xem chi phí và kết quả từng chiến dịch, tạo, xoá, bật / tắt, đổi ngân sách hằng ngày.
Khác với [ad-tracking.md](ad-tracking.md) (gửi đơn hàng về nền tảng) và chi phí nhập tay ở trang Thống kê (`analytics_ads.go`).

Chỉ **chủ tài khoản** dùng được (`OwnerOnly`), nhân viên không thấy trang này. Admin "xem như khách" chỉ đọc.

## Lấy khoá kết nối

**Facebook, tài khoản cá nhân** (không cần tài khoản doanh nghiệp): thêm từng tài khoản vào mục vai trò của app, lấy token bằng Graph API Explorer
với các quyền ở bước 3 dưới đây, dán mỗi dòng một token. Token được đổi sang loại ~60 ngày; hết hạn thì dán lại.

**Facebook, người dùng hệ thống** (cần app loại Business có Marketing API)
1. Cài đặt doanh nghiệp Meta → Người dùng hệ thống → tạo người dùng.
2. Gán tài khoản quảng cáo **và Trang** cho người dùng đó, quyền quản lý chiến dịch / quảng cáo.
3. Tạo mã: chọn app, tick `ads_read`, `ads_management`, `pages_show_list`, `pages_read_engagement`, `pages_manage_ads`, thời hạn "Không bao giờ".
   Dán mã vào PagePilot. Token chỉ có hai quyền `ads_*` vẫn xem / bật / tắt được, nhưng có thể không tạo được quảng cáo mới.

App Meta phải ở chế độ **Live**: app đang phát triển thì Meta không cho tạo nội dung quảng cáo.

Quản lý tài khoản quảng cáo của chính mình thì mức truy cập mặc định (Limited) là đủ, nhưng Meta giới hạn lượt gọi rất chặt.
Quản lý tài khoản của **người khác** (bán PagePilot cho khách) cần App Review để lên Full access.

**Google** (từ 9/2026 không còn developer token; quyền đi theo dự án Google Cloud)
1. Google Cloud Console: bật Google Ads API, xin quyền **Explorer** ở trang tổng quan của API (2.880 lượt / ngày với tài khoản thật).
2. Tạo tài khoản dịch vụ, tải khoá JSON.
3. Google Ads → Quản trị → Quyền truy cập và bảo mật: thêm email tài khoản dịch vụ, quyền Standard. Thêm vào tài khoản quản lý (MCC) thì
   PagePilot tự thấy các tài khoản con.

**TikTok** (API for Business; TikTok duyệt nhà phát triển rồi duyệt app, mỗi lần vài ngày làm việc)
1. Đăng ký ở https://business-api.tiktok.com/portal bằng email theo tên miền công ty (Gmail dễ bị từ chối) và website cùng tên miền.
2. Tạo app: các quyền Ad Account Management, Ads Management, Creative Management, Pixel Management, Reporting. Redirect URL là `https://<địa chỉ app>/ads`
   (hộp kết nối hiện sẵn để chép).
3. App được duyệt: mở advertiser authorization URL ở trang app, chọn tài khoản quảng cáo, đồng ý. TikTok chuyển về `/ads?auth_code=...`, trang tự mở hộp kết nối.
4. Nhập App ID, Secret, bấm Kiểm tra trong 1 giờ. Có thể dán thẳng access token thay cho địa chỉ.

## Nhiều tài khoản

- Hộp kết nối nhận tối đa 20 mã / khoá một lần (`credentials`, trường cũ `credential` vẫn dùng được). Mỗi mã được kiểm tra riêng: mã hỏng báo theo số thứ tự, không chặn mã tốt.
- Mỗi dòng `ad_accounts` giữ đúng khoá của nó. Hai mã cùng mở một tài khoản: lấy mã dán trước, trừ khi chỉ mã sau dùng được.
- Bảng "So sánh tài khoản" (`AdsAccountTable.vue`) dùng lại số liệu đã tải, bấm một dòng để lọc. Bộ lọc nhận cả tên nền tảng.

## Riêng TikTok

- `ads_tiktok.go`, `ads_tiktok_create.go`. Lỗi trả HTTP 200 với `code` khác 0. Ngân sách theo đơn vị chính của tiền tài khoản.
- **Mã uỷ quyền chỉ đổi được một lần**, mà xem trước và lưu đều gọi `prepare`: token đổi được giữ trong RAM 1 giờ. Máy chủ khởi động lại giữa hai bước thì phải uỷ quyền lại.
- Báo cáo phải lọc `STATUS_ALL`, nếu không TikTok bỏ mục đã xoá và tổng bị thiếu. Mỗi lần hỏi tối đa 365 ngày.
- `conversion` của TikTok là sự kiện nhóm quảng cáo tối ưu (có thể chỉ là lượt nhấp) nên không dùng; đếm `complete_payment` + `onsite_shopping`.
  `total_complete_payment_rate` là **tổng giá trị đơn**, không phải tỉ lệ. TikTok từ chối một chỉ số thì hỏi lại với chỉ số cơ bản (`statsAny`).
- Chiến dịch Smart+ kiểu mới dùng đường dẫn `/smart_plus/...`: `change()` tự thử lại ở đó khi đường thường từ chối.
- Tạo: video tải lên (tối đa 100 MB, ghi tạm ra đĩa rồi gửi tiếp) hoặc video đã đăng (Spark Ads). Ảnh bìa do trình duyệt cắt từ chính video, vì TikTok bắt cùng tỉ lệ.
  Ngân sách ở chiến dịch kiểu "trung bình ngày": một ngày có thể tiêu tới 125%. Nhóm tuổi luôn gửi rõ, bỏ trống thì TikTok chạy cả 13–17 tuổi.
- Không có hạn mức tài khoản qua API cho nhà quảng cáo thường: dùng hạn mức PagePilot canh.
- **GMV Max (TikTok Shop) chưa đọc, chưa tắt được**: nằm ở nhóm API khác. Hạn mức cũng không canh loại này.
- Danh sách trường lấy từ tài liệu và SDK của TikTok, mới thử với máy chủ giả, **chưa thử tài khoản thật**.

## Cách hoạt động

- `ads.go`: API, bộ đệm, nhật ký. `ads_meta.go` / `ads_google.go` / `ads_tiktok.go`: phần riêng của từng nền tảng (interface `adsPlatform`).
- Bảng `ad_accounts` (khoá mã hoá bằng `security.EncryptSecret`, không trả về trình duyệt) và `ad_changes` (nhật ký ai đổi gì).
  Chiến dịch và số liệu **không lưu** trong database: đọc trực tiếp, đệm 5 phút trong RAM (bấm Làm mới: tối thiểu 20 giây).
- Trước mỗi thay đổi, máy chủ đọc lại trạng thái hiện tại từ nền tảng và kiểm tra id thuộc đúng tài khoản đang chọn.
- Ngân sách mới gấp hơn 3 lần hiện tại → `409 confirm_big`, phải xác nhận lại.
- Mất mạng khi đang ghi → báo "chưa chắc đã áp dụng", không báo thất bại.
- Lỗi `502` / `504` của ứng dụng được `middleware.KeepGatewayErrors` đổi thành `500`: Cloudflare trước Render thay nội dung 502 / 504 nên khách không đọc được lý do.
- Lỗi token trả `400` (mã `reconnect`), **không** trả `401`: giao diện hiểu 401 là hết phiên đăng nhập.

## Chọn chỉ số

Danh sách chỉ số và ba bộ dựng sẵn nằm ở `metricCols` / `metricPresets` (`web-vue/src/lib/ads.ts`), áp cho cả ô tổng lẫn bảng. Lựa chọn nhớ trong
`localStorage` theo người dùng (đổi máy phải chọn lại). Chỉ số có `only`: nền tảng khác hiện "—", ô tổng chỉ tính các nền tảng có số đó.
Không có lượt tiếp cận / tần suất: hai số này không cộng được từ nhóm lên chiến dịch, phải gọi thêm API riêng.

## Hạn mức chi tiêu

`ads_limit.go`, `AdsLimitDialog.vue`. Hai loại độc lập:

- **Trên Facebook** (`spend_cap` của tài khoản): Facebook tự dừng quảng cáo, chắc chắn nhất. Bẫy đơn vị: **đọc** ra theo xu, **ghi** vào theo đơn vị chính.
  Gỡ phải dùng `spend_cap_action=delete` (gửi 0 không có tác dụng). Sau mỗi lần ghi máy chủ đọc lại và báo lỗi nếu số khác với số đã nhập.
  Đặt hạn mức mới có thể làm Facebook đếm lại số đã tiêu từ 0, nên giao diện luôn hiện số vừa đọc lại.
- **PagePilot canh** theo ngày / tháng, mọi nền tảng (Google không cho đặt hạn mức tài khoản qua API nếu không có hồ sơ thanh toán phù hợp).
  `RunLimits` hỏi số đã tiêu 15 phút một lần, báo ở 80% và 100% qua bot của phần báo cáo, và tắt mọi chiến dịch đang bật nếu khách chọn.
  Không tự bật lại. Khách tự bật lại trong cùng kỳ thì PagePilot không tắt nữa.
- Chỉ canh được khi máy chủ đang thức (Render gói miễn phí sẽ ngủ), và số liệu nền tảng tới chậm nên có thể tiêu lố một ít.
- `limit_mark` = kỳ + mức đã xử lý (80, 99 = đang tắt dở, 100). Cập nhật có điều kiện để hai máy chủ chạy song song lúc deploy không báo trùng.
- Danh sách tài khoản có hạn mức giữ trong RAM; đường ghi nào đổi hạn mức hay token phải gọi `limitsChanged()`.

## Quy đổi tiền tệ

- `ads_currency.go`, `AdsCurrencyPanel.vue`. Lưu ở `ad_alerts.display_currency` / `custom_rates` theo không gian dữ liệu, dùng cho bảng, phân tích và báo cáo Telegram / Zalo.
- Tỉ giá tự động lấy chung nguồn với website (`vndRates`, 6 giờ một lần); khách có thể tự nhập. Áp một tỉ giá hiện tại cho mọi ngày, nên số quy đổi chỉ để tham khảo.
- **Chỉ đổi số hiển thị.** Ngân sách gửi lên nền tảng và nhật ký thay đổi luôn theo tiền gốc của tài khoản. Không có tỉ giá thì giữ tiền gốc, không hiện 0.
- Số liệu trong bộ đệm dùng chung: `adsConvert` phải trả bản sao. Mục tiêu chi phí được đổi cùng số liệu trước khi xếp loại.

## Tạo và xoá chiến dịch

- `ads_create.go` (kiểm tra dữ liệu, API), `ads_meta_create.go`, `ads_google_create.go`. Mỗi lần tạo: một chiến dịch, một nhóm, một quảng cáo, ngân sách ngày ở chiến dịch.
- **Luôn tạo ở trạng thái tắt.** Chỉ chiến dịch tắt, nhóm và quảng cáo bên trong đều bật, nên khách gạt một công tắc là chạy.
- Facebook: nhận tin nhắn (Messenger), tương tác bài có sẵn, đưa khách vào website, bán hàng qua pixel. Thứ tự gọi: ảnh → nội dung → chiến dịch → nhóm → quảng cáo;
  hỏng sau khi đã có chiến dịch thì tự xoá chiến dịch đó.
- Khách để tuổi / giới tính mặc định → bật Advantage+ audience. Đã chọn tuổi / giới tính → tắt, vì Advantage+ chỉ coi chúng là gợi ý.
- Google: chỉ quảng cáo **tìm kiếm**, gửi một yêu cầu `googleAds:mutate` nên tạo được hết hoặc không tạo gì. Khai là không chứa quảng cáo chính trị EU.
- `special_ad_categories` luôn rỗng: quảng cáo tuyển dụng, nhà đất, tài chính, chính trị phải tạo ở trình quản lý của nền tảng (giao diện có nhắc).
- Bài có sẵn đọc bằng token Trang đã nối trong PagePilot, không có thì xin token Trang bằng token quảng cáo.
- Xoá không khôi phục được; máy chủ kiểm tra id thuộc đúng tài khoản rồi mới xoá, có ghi nhật ký.

## Phân tích và báo cáo Telegram, Zalo

- `ads_analysis.go`: máy chủ xếp loại từng chiến dịch **đang bật** (tốt / cần xem lại / theo dõi thêm) theo quy tắc cố định; AI chỉ viết nhận xét,
  lỗi AI thì báo cáo vẫn gửi. **Không có chỗ nào tự bật / tắt hay đổi ngân sách.**
- Thước đo: nhiều tin nhắn hơn đơn → giá mỗi tin nhắn; có giá trị đơn → ROAS; còn lại → giá mỗi chuyển đổi. Mốc so sánh theo thứ tự: mục tiêu khách đặt →
  các chiến dịch cùng loại **trong cùng tài khoản** → kỳ trước.
- Tốt: hơn mốc từ 20% (hoặc đạt mục tiêu tự đặt), ít nhất 5 kết quả, ROAS không dưới 1. Kém: thua mốc từ 30%, hoặc tiêu gấp 3 lần giá thường thấy mà 0 kết quả.
  Chiến dịch tiếp cận / lượt nhấp / khách tiềm năng không bị chê "chưa ra kết quả" (`adsReachOnly`; lead chưa được đếm).
- Mục tiêu ROAS mặc định là 3 (khách chỉnh được, 0 = tự so), để tài khoản chỉ có một chiến dịch bán hàng vẫn xếp loại được.
- Kỳ phân tích tính tới **hết hôm qua** để không so ngày dở dang.
- `ads_telegram.go`, bảng `ad_alerts`: mỗi khách tự tạo bot ở @BotFather (mã bot được mã hoá, nằm trong URL nên phải khớp `botTokenRe`). `RunAlerts` ngủ tới lượt kế tiếp;
  nhận lượt bằng `UPDATE ... WHERE next_run_at <= now` nên hai máy chủ cùng chạy cũng chỉ gửi một tin. Lỗi thì thử lại sau 30 phút, tối đa 3 lần mỗi ngày.
- `ads_zalo.go`: dùng **Zalo Bot** (tạo ở Zalo Bot Manager, miễn phí, có hạn mức tháng), không dùng Official Account (trả phí theo năm, chỉ nhắn được
  cho người vừa tương tác trong 7 ngày). Tin tối đa 2.000 ký tự nên báo cáo được chia tối đa 3 tin. `getUpdates` trả mỗi lần một tin, hết giờ chờ báo mã 408.
  Tìm nơi nhận chờ 30 giây (`zaloWait`) vì khách thường nhắn sau khi bấm. Bot đang đặt webhook thì `getUpdates` không trả tin: báo khách tạo bot khác, không tự gỡ webhook.
  Trong nhóm, bot chỉ nhận tin có nhắc tên nó.
- Hai kênh dùng chung lịch và mục tiêu. Một kênh lỗi thì `pending` ghi tên kênh đó, lần thử lại chỉ gửi kênh còn thiếu.
- Render gói miễn phí ngủ khi không có truy cập: tin sẽ gửi bù khi máy chủ thức dậy, có thể trễ giờ.

## Dễ sai

- **Đơn vị tiền:** Meta trả `spend` theo đơn vị chính nhưng `daily_budget` theo đơn vị nhỏ nhất; VND / JPY / KRW... không chia 100 (`metaCurrencyUnit`). Google dùng micro (× 1.000.000).
- **Lượt mua Meta** xuất hiện dưới nhiều `action_type`: lấy một loại (`metaPurchase`), không cộng dồn.
- Ngân sách Facebook có thể nằm ở **nhóm quảng cáo**: chiến dịch có `budget = null`, sửa ở nhóm.
- Ngân sách Google **dùng chung** và ngân sách **tổng** (trọn đời) chỉ xem, không sửa ở đây.
- Chiến dịch đã xoá vẫn hiện nếu có chi phí trong kỳ, để tổng khớp với nền tảng.
- **Phiên bản API** là hằng số ở đầu `ads_meta.go` (v26.0) và `ads_google.go` (v26, Google dự kiến tắt khoảng 11/2027). Cả hai hết hạn sau khoảng một năm: nâng hằng số rồi chạy lại test.

## Chưa làm

Sửa nội dung / đối tượng của quảng cáo đã tạo; quảng cáo video, băng chuyền, WhatsApp; Google ngoài quảng cáo tìm kiếm; tự đưa chi phí vào ROAS của trang Thống kê website; sửa ngân sách trọn đời; TikTok GMV Max, quảng cáo tin nhắn TikTok; OAuth "Đăng nhập với Facebook / Google" thay cho dán khoá.

## Kiểm thử

`go test ./internal/handlers -run '^TestAds'` (cần `TEST_DATABASE_URL`, nền tảng giả). Chạy cả hệ thống với máy chủ giả: đặt `FB_ADS_BASE`, `GOOGLE_ADS_BASE`, `GOOGLE_ADS_TOKEN_URL`, `TIKTOK_ADS_BASE`, `TELEGRAM_API_BASE`, `ZALO_BOT_BASE`.
