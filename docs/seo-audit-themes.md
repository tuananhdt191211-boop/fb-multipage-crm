# Kiểm tra SEO toàn website, dữ liệu có cấu trúc, SEO sản phẩm và thư viện theme

Tiếp nối `site-seo.md`. Gồm bốn phần: **(1) trang Kiểm tra SEO**, **(2) dữ liệu có cấu trúc (JSON-LD) mạnh hơn**, **(3) tiêu đề / mô tả SEO riêng của sản phẩm + đúng một thẻ H1**, **(4) thư viện theme mặc định**.

## 1. Kiểm tra SEO toàn website

Màn hình `/sites/:id/seo` (nút "Kiểm tra SEO" ở danh sách website và trong tab SEO của trình chỉnh sửa). Quét **trang chủ + các trang hiện, sản phẩm đang bán (tối đa 500), danh mục đang hiện** và phần kỹ thuật của website, chấm 0–100, hạng A–D, danh sách "Nên sửa trước", xuất CSV, sửa nhanh ngay tại chỗ.

### API (`seo_audit.go`)

| | |
|---|---|
| `GET /storefront/sites/:id/seo/audit?source=draft\|published` | báo cáo. `draft` (mặc định) = bản **nháp** đang sửa; `published` = bản Google đang thấy. Sản phẩm / danh mục là dữ liệu sống nên hai bản giống nhau ở phần đó |
| `PUT /storefront/sites/:id/seo/page/:pid {seo_title?, seo_description?, seo_image?, noindex?}` | sửa nhanh SEO một trang, ghi vào **bản nháp** (giữ nguyên cài đặt landing). Con trỏ: không gửi = giữ; chuỗi rỗng = quay về tự động. Trang mẫu sản phẩm → 400 |
| `PUT /storefront/sites/:id/seo/site {description?, image?, noindex?}` | sửa nhanh SEO mặc định của cả website, ghi vào nháp |
| `PATCH /storefront/sites/:id/products/:pid {seo_title?, seo_description?}` | sửa nhanh SEO sản phẩm (dữ liệu sống) |

Cả ba route ghi bản nháp **không** `OwnerOnly` (nhân viên cũng sửa nháp được, như `PUT /draft`). Mọi route qua `loadOwned` nên người khác nhận 404.

### Máy chủ chỉ trả MÃ, chữ nằm ở giao diện

Mỗi mục kiểm tra là `{id, v, status, weight, p}`: `id` = loại (`title`, `desc`, `h1`, `pimage`…), `v` = biến thể kết quả (`long`, `none`, `ok`…), `status` ∈ `pass|info|warn|error`, `p` = thông số (độ dài, số lượng, ví dụ liên kết gãy…). Câu chữ + cách sửa nằm ở `web-vue/src/lib/seoAudit.ts#checkText` — **mỗi câu là một chuỗi / mẫu `${}` nguyên vẹn** để bộ trích chuỗi i18n lấy đủ câu và dịch được. Thêm mục kiểm tra mới = thêm `l.add(id, v, ...)` ở Go **và** một `case 'id:v'` trong `checkText` (+ tên ngắn trong `ISSUE` nếu muốn lên danh sách "Nên sửa trước", + `fixKind`). Chạy `npm run i18n:extract` / `--missing` / `--merge` sau đó.

### Chấm điểm

`pass` = 100% trọng số, `info` = 90%, `warn` = 50%, `error` = 0%. Điểm của một đối tượng = tổng có trọng số. Điểm tổng = **kỹ thuật 25% + trang 35% + sản phẩm 30% + danh mục 10%**; nhóm không có dữ liệu thì chia lại cho các nhóm còn lại. Hạng: A ≥ 90, B ≥ 75, C ≥ 55, D còn lại. Trong mỗi nhóm, điểm thấp xếp trước.

Các mục (id): **trang** `title desc dup_title dup_desc h1 content alt noindex orphan`; **sản phẩm** `ptitle pdesc pcontent pimage pprice psku pstock previews pcat pdup`; **danh mục** `ctitle cdesc cprods cimage cdup`; **kỹ thuật** `published site_noindex domain site_desc site_image sitemap links nav policy contact schema https robots`.

### Quy tắc đã chọn (đừng đổi nếu không đổi cả hai phía)

- **Tiêu đề / mô tả khách thấy** tính đúng như `seoFor` (cùng thứ tự ưu tiên). Nếu đổi `seoFor` thì đổi cả `buildSEOAudit`.
- **H1**: `h1Variant` — H1 là tiêu đề của section `hero` đầu tiên có tiêu đề; không có thì tiêu đề của `richtext` đầu tiên có tiêu đề (**được nâng thành H1**); không có nữa thì trang không có H1 (cảnh báo). Phía vẽ: `StoreRenderer.vue#h1BlockId` làm đúng như vậy (các tiêu đề còn lại là `h2`; trang sản phẩm đã có `h1` là tên sản phẩm trong `ProductMain.vue` nên hero / richtext không lấy H1). Hai phía phải khớp.
- **Ảnh không alt**: `imagesWithoutAlt` theo cách renderer tự điền alt: `image`→`alt`, `gallery`→`caption`, `image_text`→`heading`, `hero`→`title`, `banner`→tiêu đề của slide. Section tắt không tính.
- **Số từ** (`pageWords`): chỉ chữ khách đọc được, bỏ khoá link / màu / kiểu (`auditKeySkipped`), bỏ HTML.
- **Đánh giá** (`previews`): có đánh giá nhưng mẫu trang sản phẩm đã xuất bản không có section Đánh giá hiện đánh giá của chính sản phẩm → cảnh báo (vì khi đó Google không nhận số sao, xem phần 2).
- **Liên kết gãy**: `page:<slug>` tới trang không có / ẩn, `category:<id>` tới danh mục không có / ẩn; gom từ section dùng chung, mọi trang và các menu.
- **Không gợi ý đánh giá giả**: câu hướng dẫn là "mời khách đã mua để lại đánh giá, hoặc nhập đánh giá có ghi rõ nguồn".
- `excerpt` (≤ 1500 ký tự chữ đầu trang, chỉ có ở **trang**) để nút "AI viết giúp" ngay trong trang kiểm tra dùng `POST /seo/suggest` mà không cần tải nội dung; sản phẩm thì tải mô tả theo yêu cầu.

### Giao diện

`SiteSeoAuditView.vue` (điểm, "Nên sửa trước", thẻ Tổng quan / Toàn website / Trang / Sản phẩm / Danh mục, lọc, tìm, phân trang sản phẩm 20/trang, CSV có BOM), `SeoAuditEntity.vue` (một dòng + khung sửa nhanh + AI), `SeoCheckRow.vue`. Sửa nhanh **trang** chỉ bật khi đang xem **bản nháp** (đang xem bản xuất bản thì có gợi ý chuyển sang nháp). Từ trang kiểm tra mở trình chỉnh sửa đúng trang: `/sites/:id/edit?pg=<id trang>&tab=seo` (`StoreBuilderView.vue#onMounted`).

Tên trang / sản phẩm trong báo cáo gắn `data-i18n="skip"` (nội dung của khách không bị bộ dịch giao diện chạm vào).

## 2. Dữ liệu có cấu trúc (JSON-LD)

Tính ở `site_seo_schema.go` (vào `seoMeta`), dựng JSON-LD ở `web-vue/src/lib/seoTags.ts` (dùng chung Cloudflare Function và trình duyệt).

**Nguyên tắc: chỉ đánh dấu những gì khách thật sự thấy trên trang** (quy định của Google về dữ liệu có cấu trúc, vi phạm có thể bị phạt thủ công):

- **BreadcrumbList**: sản phẩm = Trang chủ › Danh mục đầu tiên đang hiện › Sản phẩm; trang tĩnh = Trang chủ › Trang; danh mục = Trang chủ › Danh mục. Cần ≥ 2 cấp.
- **FAQPage**: chỉ các cặp hỏi / đáp đầy đủ trong section FAQ **đang bật** của chính trang đó (tối đa 10).
- **Product.aggregateRating**: chỉ khi mẫu trang sản phẩm **đã xuất bản** có section Đánh giá đang hiện đánh giá của **chính sản phẩm** (`source` trống / `auto`, hoặc `product` đúng `product_id`) và có đánh giá thật hiện (`reviewStats`). Không có mẫu → không có sao.
- **Organization**: thêm `sameAs` (mạng xã hội trong chân trang, **chỉ link https**) và `contactPoint` (số điện thoại của chân trang / section Liên hệ).

## 3. SEO riêng của sản phẩm

`products.seo_title` (≤ 160) và `products.seo_description` (≤ 320). Rỗng = tự động (`<tên> – <tên website>` và tóm tắt mô tả). `productReq` dùng **con trỏ** nên `PUT` thiếu trường không xoá SEO đã đặt; `PatchProduct` cũng nhận hai trường này (cho sửa nhanh). Ô nhập nằm ở trang kiểm tra SEO (chưa có trong form sản phẩm).

## 4. Thư viện theme mặc định

Tab **Giao diện** → `ThemeGallery.vue`: 11 theme (`lib/themeLibrary.ts`: Mặc định, Tối giản, Sang trọng, Mỹ phẩm, Thời trang, Tự nhiên, Công nghệ, Ấm cúng, Mẹ và bé, Thể thao, Sức khoẻ). Bấm một lần đổi **màu chủ đạo + font + độ đậm tiêu đề + tông xám + bo góc + nền trang**; có **Hoàn tác**, và phần "Tuỳ chỉnh nhanh" (bo góc, tông xám, nền). Theme **chỉ đổi giao diện (CSS + màu chủ đạo), không đụng nội dung section**.

### Cách hoạt động

`SiteTheme` (lưu ở `storefronts.{draft,published}_theme_json`) có thêm `preset` (mã theme), `radius` (`sharp|slight|round`), `neutral` (`zinc|stone|sand|sage|rose|ocean`), `bg` (`#rrggbb`). `themeCss()` (`lib/theme.ts`) ghi đè **biến CSS ngay trên `.pp-store`**:

- website chỉ dùng họ màu **`slate`** của Tailwind v4 cho nền / viền / chữ phụ (549 chỗ, không có `gray`/`zinc`…), nên đổi `--color-slate-50…950` là đổi cả "tông" website — không cần sửa từng class;
- bo góc: `--radius-sm…3xl` mà `rounded-md … rounded-3xl` đọc (`rounded-full` vẫn tròn hẳn: nhãn, chấm, ảnh đại diện);
- nền: `.pp-store { background-color }`. `<style>` chèn vào trang **không nằm trong cascade layer** nên thắng utility `bg-white` của Tailwind (nằm trong `@layer utilities`).

Màu chủ đạo vẫn là `site.primary_color` (mỗi theme ghi cả hai). Màu chủ đạo của từng theme đã chọn để chữ trắng trên nút đạt tương phản ≥ 4.5:1; tông xám chữ (500+) cũng ≥ 4.5:1 trên nền trắng.

### An toàn + đồng bộ

Backend (`sanitizeThemeJSON`) chỉ nhận **đúng tên** đã định nghĩa (`allowedThemeNeutral`, `allowedThemeRadius`, mã theme `^[a-z0-9-]{1,30}$`) và `bg` dạng hex — không có chuỗi CSS tự do nào đi qua. Test `TestThemeLibraryMatchesBackend` đọc `themeLibrary.ts` + `theme.ts` và kiểm tra mọi tên tông xám / bo góc / font / màu của frontend đều nằm trong danh sách cho phép của backend (và số lượng khớp), nếu không theme sẽ bị bộ lọc cắt mất khi lưu.

**Thêm một theme:** thêm vào `THEME_LIBRARY` (id duy nhất, màu chủ đạo đủ tương phản), chạy `npm run i18n:extract` + dịch tên / mô tả. **Thêm một tông xám / bo góc:** thêm vào `NEUTRALS` / `RADII` (`theme.ts`), thêm vào `allowedThemeNeutral` / `allowedThemeRadius` (`site_theme.go`) và kiểu `ThemeNeutral` / `ThemeRadius` (`types/store.ts`).

### Gotcha

- `ThemeTypography` (bộ font gợi ý, nút "Mặc định" của kiểu chữ) **giữ nguyên tông** của theme (`toneOf`): đổi font / đặt lại kiểu chữ không được xoá bo góc, tông xám, nền.
- Theme **tối (dark mode) chưa làm**: `bg-white` / `text-white` dùng chung biến `--color-white` nên đảo màu sẽ làm chữ trên nút màu chủ đạo hỏng; cần tách riêng trước.
- Nút / thẻ dùng `rounded-full` (viên thuốc) không đổi theo "Sắc cạnh".

## Chưa làm

- Chọn theme ngay lúc tạo website (hiện chọn trong trình chỉnh sửa).
- Đổi giao diện đầu / chân trang theo theme (hiện chỉ CSS toàn trang).
- Ô SEO riêng trong form sản phẩm (hiện chỉnh ở trang Kiểm tra SEO).
- Theme tối.
- Kiểm tra SEO theo từ khoá mục tiêu / theo dõi thứ hạng (cần Google Search Console).

## Kiểm thử

- Go: `seo_audit_test.go` (`SEOAuditMath/ContentHelpers/Checks/SiteLevel/DraftVsPublishedAndQuickFix/Ownership`, `ProductSEOFields`, `SEOSchemaData`), `site_theme_test.go` (`SanitizeThemeTokens`, `ThemeLibraryMatchesBackend`) — `go test ./internal/handlers -run 'SEOAudit|SEOSchema|ProductSEO|Theme' -p 1` (cần `TEST_DATABASE_URL` cho nhóm có DB).
- Trình duyệt: `node scripts/e2e-seo-theme.mjs` (`SHOT=1` chụp màn hình): trang kiểm tra SEO (điểm, lọc, sửa nhanh nháp / sản phẩm, bản nháp so với xuất bản, AI chưa cấu hình, CSV, ẩn cả website), đúng một H1 mỗi trang, thư viện theme (áp dụng, hoàn tác, tuỳ chỉnh nhanh, lưu + xuất bản, web công khai nhận theme). Cổng 18295 / 4278, database tạm `fbcrm_seotheme_e2e`.
- `node scripts/test-seo-functions.mjs` (Function chèn SEO) vẫn chạy được với JSON-LD mới.
