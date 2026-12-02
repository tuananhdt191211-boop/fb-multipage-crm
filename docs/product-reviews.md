# Đánh giá sản phẩm & video khách review

Hai section mới cho web bán hàng: **Đánh giá sản phẩm** (`reviews`) — số sao, ảnh khách gửi, lọc, phân trang; nhập từ AliExpress / 1688 / file CSV
hoặc tự thêm — và **Video khách review** (`video_reviews`) — video khách dùng thử / trải nghiệm.

## Nguyên tắc (đọc trước khi sửa)

- **Đánh giá là dữ liệu "sống"** như sản phẩm / danh mục: bảng `product_reviews`, sửa xong khách thấy ngay, **không qua bản nháp / xuất bản**.
  Cài đặt của section (tiêu đề, bố cục, bật / tắt từng phần) thì vẫn là nội dung trang → đi theo nháp / xuất bản như mọi section.
- **Luôn ghi nguồn.** Mỗi đánh giá có `source` (`manual` | `aliexpress` | `1688` | `taobao` | `shopee` | `other`). Section mặc định hiện nhãn
  "Đánh giá từ AliExpress" (công tắc *Ghi nguồn*, mặc định bật) cho các sàn có tên riêng — đánh giá lấy từ sàn khác không phải của khách đã mua ở cửa
  hàng, nên không được trình bày như thể là khách của shop. Chỉ `manual` mới là "khách của shop" do chủ shop tự khai.
- **Không có AI bịa đánh giá.** AI chỉ (1) *tách* đánh giá thật từ nội dung chủ shop dán vào (prompt cấm bịa tên / số / đánh giá) và (2) *dịch* nếu chủ shop chọn.
- **Nhập luôn 2 bước:** xem trước (máy chủ lấy / đọc, **không lưu**) → chủ shop chọn / sửa → lưu hàng loạt. Chống trùng: chỉ mục duy nhất
  `(storefront_id, product_id, source, source_id) WHERE source_id <> ''`; `source_id` là mã gốc của sàn hoặc băm (tên + số sao + nội dung) với CSV / dán.
- Chưa làm (cố ý): khách tự gửi đánh giá "đã mua hàng" trên web, JSON-LD `AggregateRating` cho Google (cần đánh giá thật của khách đã mua mới an toàn
  về chính sách của Google), tự dịch nội dung đánh giá theo thị trường của khách.

## Mô hình dữ liệu

`models.ProductReview` — `product_id = 0` là đánh giá chung của cả cửa hàng. Giới hạn: 5000 đánh giá / website, 2000 / sản phẩm, nội dung tối đa 2000 ký tự,
tối đa 6 ảnh / video mỗi đánh giá (`ReviewMedia`: `image` | `video` (file) | `embed`). `IsVisible` **không** có tag `default:true` (GORM biến `false` thành `true` khi `Create`).
Xoá sản phẩm / website xoá luôn đánh giá của nó.

## API

Công khai (không đăng nhập): `GET /api/v1/storefront/public/reviews?slug=&pid=&page=&limit=&filter=all|photo|1..5&sort=featured|newest|top` →
`{summary:{count,avg,dist[5],with_media}, reviews, total, page, limit}`. `pid` trống / 0 = cả cửa hàng (kèm `product_name`). Chỉ trả đánh giá đang hiện của website đã xuất bản.
`GET /storefront/public/products/:pid` có thêm `product.rating = {count, avg, ...}` cho dòng ★ cạnh tên sản phẩm.

Chủ shop (`/api/v1/storefront/sites/:id/...`, cùng phân quyền tenant): `GET /reviews` (lọc `product_id`, `status`, `rating`, `source`, `q`; kèm `products` tóm tắt và `stats` theo sản phẩm đang lọc),
`POST /reviews`, `PUT /reviews/:rid`, `DELETE /reviews/:rid`, `POST /reviews/bulk {ids, action: show|hide|feature|unfeature|delete}`,
`POST /reviews/import/preview`, `POST /reviews/bulk-create`.

## Nhập đánh giá

| Cách | Cách hoạt động | Giới hạn |
|---|---|---|
| **Link AliExpress** | Máy chủ gọi API đánh giá công khai của AliExpress (`feedback.aliexpress.com/pc/searchEvaluation.do`): số sao (thang 20–100), nội dung gốc + bản dịch của sàn, ngày, phân loại, ảnh khách. Lọc số sao tối thiểu / chỉ có ảnh, tối đa 300 | AliExpress có thể chặn IP máy chủ (Render) → báo rõ và gợi ý dùng cách dán. Đã chạy được từ máy dev |
| **Dán từ 1688 / Taobao / Shopee / trang bất kỳ** | Các sàn này chặn máy chủ (xác thực trượt / bắt đăng nhập) nên chủ shop mở trang bằng trình duyệt của mình, Ctrl+A → Ctrl+C, dán vào ô. Giao diện đổi HTML đã dán thành chữ + dấu `[ảnh: URL]` ngay cạnh từng đánh giá; AI (`aiExtractReviews`) tách thành danh sách, tuỳ chọn dịch sang tiếng Việt | Tối đa ~45.000 ký tự mỗi lần (5 đoạn × 9.000); dùng khoá AI của hệ thống |
| **File CSV** | Judge.me, Shopify, Loox, Excel...: tự nhận dấu phân cách `, ; tab`, BOM, cột (tên, số sao, nội dung, ngày, phân loại, ảnh, video — tiếng Anh hoặc tiếng Việt có dấu), số sao dạng `5`, `4/5`, `★★★★`, `80` (thang 100). Không rõ số sao thì tạm 5★ và gắn cờ `rating_guess` để chủ shop kiểm tra | ~600KB, 300 dòng / lần |

Tuỳ chọn *Tải ảnh khách về thư viện*: dùng lại `ImportSiteMedia` (SSRF-safe). Mặc định chỉ bật khi đã cấu hình R2/S3 — nếu không, ảnh vào PostgreSQL và bị giới hạn 600 ảnh / website
(ảnh không tải được thì giữ link gốc; thẻ `<img>` dùng `referrerpolicy="no-referrer"` để chống chặn hotlink).
Mọi gọi ra ngoài đều qua `newSafeHTTPClient` / `fetchLimited` và `allowImport`.

## Lấy đánh giá kèm khi nhập sản phẩm (2026-12-02)

Hộp **Nhập sản phẩm** (`ProductImportDialog.vue`), sau khi đọc xong sản phẩm, tự gọi `POST /reviews/import/preview` với `product_id = 0` (chỉ xem trước):
link AliExpress → `mode: aliexpress` (30 đánh giá); dán trang (1688 / Taobao...) → `mode: paste` với chữ của chính trang đã dán (`htmlToReviewText` + `reviewSlice`
cắt từ chỗ có từ khoá đánh giá cho vừa ~45.000 ký tự). Không thấy đánh giá (trang 1688 thường để đánh giá ở thẻ riêng) → nút "Dán trang đánh giá / file CSV"
mở `ReviewImportDialog` ở chế độ `pick-only` (điền sẵn link / nguồn, không lưu, trả danh sách qua `picked`). Đánh giá đã chọn đi theo `ImportResult.reviews`
→ form sản phẩm giữ ở `pendingReviews` (tính là "chưa lưu") → sau khi tạo sản phẩm gọi `bulk-create` với id mới; lỗi thì form ở lại, coi như đang sửa sản phẩm vừa tạo.
Form sửa sản phẩm có khối **Đánh giá** (số đánh giá + ★ trung bình, "Lấy đánh giá từ trang nguồn" với `source_url`). Mỗi sản phẩm có đánh giá riêng và section
`reviews` (`source: auto`) trên trang chi tiết hiện đúng đánh giá của sản phẩm đó — kể cả website chưa có mẫu (bố cục dựng sẵn nay có section này).

## Hai section

**`reviews`** (`ReviewsSection.vue`): tổng quan (điểm TB + biểu đồ số sao, bấm một dòng để lọc), chip lọc (có ảnh / từng số sao, có kèm số lượng), sắp xếp, bố cục danh sách / lưới / trượt,
"Xem thêm đánh giá" (phân trang phía máy chủ), xem ảnh / video khách gửi trong khung lớn (←/→/Esc). `source`: `auto` (trang sản phẩm → sản phẩm đó, trang khác → cả cửa hàng, kèm tên sản phẩm) | `site` | `product` + `product_id`.
**Khách chỉ thấy section khi có ít nhất một đánh giá đang hiện** (không để lại khoảng trống). Trong trình chỉnh sửa (`siteId` được truyền xuống `StoreRenderer`) section đọc đánh giá thật bằng API quản lý nên xem trước được cả khi chưa xuất bản.
Mẫu trang sản phẩm mặc định (`product-default`) tạo mới đã có sẵn section này; mẫu cũ thì thêm tay. `product_main` có công tắc *Điểm đánh giá ★ cạnh tên sản phẩm* (`show_rating`, mặc định bật, bấm cuộn tới `#reviews`).

**`video_reviews`** (`VideoReviewsSection.vue`): danh sách tối đa 24 video, mỗi mục `name, caption, url, poster_url, link, link_label`. Máy chủ (`normalizeVideoReviews`) nhận diện `url` rồi ghi thêm `kind` (`file` | `embed`) + `src`:
YouTube (`youtube-nocookie.com`, tự có ảnh bìa), Vimeo, TikTok (`/video/<id>`), Instagram (`reel`/`p`/`tv`), Facebook (`watch`, `reel`, `…/videos/<id>`), file `.mp4/.webm/.mov`. Link rút gọn (`fb.watch`, `vm.tiktok.com`) chưa hỗ trợ.
Khách chỉ thấy mục có link hợp lệ; trình chỉnh sửa thấy đủ để sửa. Bấm khung mới nạp trình phát (trang nhẹ), mỗi lúc một video; khung nhúng chỉ nhận đúng các địa chỉ đã chuẩn hoá (`EMBED_OK`) và có `sandbox`.
**Tải video từ máy lên** (nút *Tải lên* ở từng mục của section và nút *Tải video lên* trong hộp thêm / sửa từng đánh giá): cần cấu hình R2/S3 (xem `media-storage.md`) vì ổ đĩa của máy chủ bị xoá mỗi lần khởi động lại; chưa cấu hình thì nút bị khoá kèm hướng dẫn và vẫn dán link được. Máy chủ nhận MP4 / MOV / M4V (nhận diện hộp `ftyp`, lưu thành `.mp4`) và WebM, tối đa 80MB; ảnh bìa tự chụp từ video nếu trình duyệt đọc được codec. `lib/reviews.ts › resolveVideo` lặp lại phép nhận diện để xem trước ngay khi vừa dán; **máy chủ là bên quyết định**.

Các khoá `kind`, `src`, `sort`, `ratio` nằm trong `SKIP_KEYS` của `lib/i18n.ts` để không bị đưa đi dịch như chữ cho khách đọc.

## Quản lý

Trang `/sites/:id/reviews` (`SiteReviewsView.vue`; nút **Đánh giá** ở danh sách website và trong trình chỉnh sửa): lọc theo sản phẩm / hiện-ẩn / số sao / nguồn / từ khoá, chọn nhiều để Hiện · Ẩn · Ghim · Xoá,
thêm / sửa tay (`ReviewEditDialog.vue`: ảnh tải lên hoặc dán link, video bằng link), nhập (`ReviewImportDialog.vue`).

## Kiểm thử

- Go: `go test ./internal/handlers -run 'Review|VideoReviews'` (cần `TEST_DATABASE_URL` tới database `*_test`): nhận diện link video, làm sạch, CRUD + API công khai + thống kê, phân quyền giữa các tài khoản,
  nhập CSV, nhập AliExpress (máy chủ giả với dữ liệu thật đã lưu), dán + AI giả, làm sạch block `video_reviews`.
- Trình duyệt: `node web-vue/scripts/e2e-reviews.mjs` (backend thật + web build + Edge headless; tạo / xoá database `fbcrm_rev_e2e`, cần Docker Postgres `fb_crm_postgres`): trang sản phẩm (★, lọc, xem thêm, khung xem ảnh, nhãn nguồn, đánh giá ẩn không lộ),
  sản phẩm chưa có đánh giá (section tự ẩn), video (không nạp trình phát tới khi bấm, link sai bị ẩn), trang quản lý (lọc, ẩn, thêm, sửa, nhập CSV hai bước + chống trùng), trình chỉnh sửa xem trước đánh giá thật.
  Thêm `S3_E2E=1` (kèm `docker run scality/s3server` ở cổng 18000 và bucket `pp-e2e` như `media-storage.md`) để thử **tải video từ máy lên** thật; không đặt thì kiểm tra trạng thái “chưa cấu hình kho” (nút khoá + hướng dẫn).
