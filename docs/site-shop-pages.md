# Website nhiều trang — giai đoạn 4: trang giỏ hàng, trang cảm ơn, danh mục sản phẩm

Tiếp nối `site-pages.md` và `site-seo.md`. Thêm ba trang "mua hàng" cho website của khách, bố cục **cố định theo giao diện** (dùng chung đầu / chân trang, kiểu chữ, màu chủ đạo); chủ shop chỉ chỉnh vài ô chữ ở tab **Mua hàng** của trình chỉnh sửa.

| Trang | Địa chỉ | Tên route | Ghi chú |
|---|---|---|---|
| Giỏ hàng | `/s/<slug>/cart` (tên miền riêng: `/cart`) | `public-cart` | `noindex`, bị `robots.txt` chặn |
| Cảm ơn | `/s/<slug>/order/<mã>?t=<token>` (tên miền riêng: `/order/<mã>`) | `public-order` | chính là trang kết quả đặt hàng đã có, nâng cấp khi đặt thành công |
| Danh mục | `/s/<slug>/c/<đường-dẫn>` (tên miền riêng: `/c/<đường-dẫn>`) | `public-category` | có SEO riêng, vào sitemap |

Link cũ dạng `/s/<slug>/cart` và `/s/<slug>/c/<đường-dẫn>` mở trên tên miền riêng được chuyển về đường dẫn ngắn.

## Danh mục sản phẩm

- Bảng `product_categories` (tên, đường dẫn, mô tả chữ thuần, ảnh, thứ tự, hiện / ẩn) và bảng nối `product_category_links` (**một sản phẩm thuộc nhiều danh mục**). Đường dẫn duy nhất trong website, chữ thường không dấu (`giuong-ngu`); không nhập thì tự sinh từ tên, trùng thì thêm `-2`, `-3`…
- Danh mục là **dữ liệu sống như sản phẩm**: sửa xong khách thấy ngay, không qua bản nháp / xuất bản. Tối đa **100 danh mục** / website.
- Quản lý ở trang **Sản phẩm → Danh mục** (`CategoryManager.vue`): thêm / sửa / ẩn / xoá / lên-xuống, ảnh + mô tả, chọn sản phẩm cho từng danh mục; trong form sản phẩm có ô chọn danh mục (lưu bằng API riêng sau khi lưu sản phẩm); danh sách sản phẩm có bộ lọc theo danh mục. Xoá danh mục **không** xoá sản phẩm.
- Trang chủ (`GET /storefront/public`) trả thêm `categories: [{id, slug, name, description, image_url, count}]` (chỉ danh mục **đang hiện**, `count` = số sản phẩm đang bán) và mỗi sản phẩm có `category_ids`. Trang danh mục lọc từ danh sách sản phẩm đã tải nên **không cần API riêng cho từng danh mục**.
- Trang danh mục: đường dẫn (Trang chủ › Danh mục › Tên), đầu trang (ảnh nếu có + mô tả), các danh mục khác dạng nút, số sản phẩm, sắp xếp (Nổi bật / Mới nhất / Giá thấp → cao / Giá cao → thấp; mặc định theo cài đặt), lưới sản phẩm, trạng thái rỗng, "không tìm thấy" (danh mục ẩn / không có → `noindex`).
- **Liên kết**: trong mọi ô liên kết (menu, nút, chân trang, banner, nút trang cảm ơn…) viết `category:<id>` (gợi ý có sẵn trong ô liên kết). Dùng **id** nên đổi đường dẫn danh mục không làm gãy liên kết (khác `page:<đường-dẫn>`). Máy chủ chấp nhận dạng này ở `safeLink`; khi khách xem, `StoreRenderer` / `lib/siteLinks.ts` đổi thành `/c/<đường-dẫn>` (danh mục đã xoá / đang ẩn → không dẫn đi đâu).
- **SEO**: tiêu đề `<tên danh mục> – <tên website>`, mô tả = mô tả danh mục (rút ≤ 155 ký tự) → mô tả mặc định của website; ảnh chia sẻ = ảnh danh mục. Sitemap có `/c/<đường-dẫn>` của danh mục đang hiện **và có ít nhất một sản phẩm đang bán**.
- **Bản dịch**: tên + mô tả của danh mục đang hiện được coi là "section giả" `cat-<id>` nên tab Ngôn ngữ và nút Xuất bản tự dịch như mọi chữ khác.

## Trang giỏ hàng

Danh sách dòng (ảnh, tên → trang sản phẩm, phân loại, đơn giá, tăng / giảm số lượng, thành tiền, xoá), tóm tắt (tạm tính, thanh tiến độ **miễn phí vận chuyển** nếu cửa hàng có đặt mức miễn phí, lời nhắn của shop, nút Thanh toán, Tiếp tục mua sắm), gợi ý "Có thể bạn cũng thích" (sản phẩm còn hàng chưa có trong giỏ, ưu tiên cùng danh mục / thẻ). Khi mở trang, giỏ được đối chiếu với giá / tồn kho mới nhất giống trang thanh toán (dòng hết hàng bị bỏ kèm thông báo). Ngăn giỏ trượt ở đầu trang **vẫn dùng** để xem nhanh, có thêm nút **Xem giỏ hàng**.

## Trang cảm ơn

Không thêm route mới: trang kết quả đặt hàng `/order/<mã>?t=<token>` (cũng là trang VNPay / PayPal / Stripe chuyển khách về) khi **đặt thành công** hiện thêm: tiêu đề + lời cảm ơn, "Bước tiếp theo" (3 bước), chi tiết đơn, nút phụ do chủ shop đặt (vd. "Nhắn Zalo cho shop") và gợi ý sản phẩm. Trạng thái chờ thanh toán / thất bại giữ nguyên. Địa chỉ này dùng được làm trang "chuyển đổi" khi chạy quảng cáo.

## Cài đặt (tab "Mua hàng")

Lưu ở `storefronts.{draft,published}_shop_json`, đi theo **nháp → xuất bản** như theme / bản dịch (`SaveSiteDraft` nhận `draft_shop_json`, `PublishSite` sao sang đã xuất bản; máy chủ lọc bằng `sanitizeShopJSON`). Công khai trả ở `shop_json`.

| Trang | Ô chỉnh |
|---|---|
| Giỏ hàng | tiêu đề (trống = "Giỏ hàng"), lời nhắn dưới tổng tiền (≤ 400 ký tự), ẩn gợi ý sản phẩm |
| Cảm ơn | tiêu đề (≤ 100), lời cảm ơn nhiều dòng (≤ 800), nút phụ (chữ ≤ 40 + liên kết qua `safeLink`; không có liên kết hợp lệ thì không hiện nút), ẩn gợi ý sản phẩm |
| Danh mục | kiểu sắp xếp mặc định (`manual` / `newest` / `price_asc` / `price_desc`; giá trị lạ → `manual`) |

Các chữ trong cài đặt được dịch như mọi chữ khác (section giả `sys-cart`, `sys-thanks`); `default_sort` nằm trong danh sách khoá **không dịch**. Chữ cố định của ba trang (`view_cart`, `thanks_title`, `sort_*`…) nằm trong `UI_VI` / `UI_EN` (`lib/i18n.ts`, `lib/i18nEn.ts`) và được AI dịch sang các ngôn ngữ khác ở tab Ngôn ngữ.

## API

Chủ shop (`/api/v1/storefront/sites/:id/...`, cùng phân quyền theo khách hàng; mọi truy vấn lọc theo website của chủ shop): `GET|POST /categories`, `PATCH|DELETE /categories/:cid`, `PUT /categories/order {ids}`, `PUT /categories/:cid/products {product_ids}` (thay toàn bộ), `PUT /products/:pid/categories {category_ids}` (thay toàn bộ). Gắn sản phẩm / danh mục của website khác bị từ chối (`400`), không ghi gì.

## Kiểm thử

- `go test ./internal/handlers -run 'Categor|ShopPages|DeleteSiteRemoves'` — tạo / sửa / đường dẫn (trùng, sai, tên không có chữ Latinh), quyền sở hữu giữa hai chủ shop, gắn sản phẩm hai chiều, dữ liệu công khai (danh mục ẩn, sản phẩm ẩn không được tính), SEO + sitemap, lọc cài đặt, nháp → xuất bản, xoá website dọn danh mục.
- E2E trình duyệt (Edge headless): danh mục (sắp xếp, chip, rỗng, ẩn), giỏ hàng (số lượng, xoá, thanh toán, ngăn giỏ → trang giỏ), trang cảm ơn (tiêu đề, lời cảm ơn, nút `category:<id>`, gợi ý, sai token), quản lý danh mục, chọn danh mục trong form sản phẩm, tab Mua hàng (lưu nháp / xuất bản), tên miền riêng (`/cart`, `/c/<slug>`, link cũ chuyển hướng).

## Chưa làm

Danh mục lồng nhau (cha / con), lọc theo giá / thẻ trên trang danh mục, phân trang (hiện hiện toàn bộ sản phẩm của danh mục), SEO riêng (tiêu đề / mô tả tuỳ chỉnh) cho từng danh mục, tự thêm danh mục vào menu, chuyển hướng 301 khi đổi đường dẫn danh mục, sự kiện thống kê riêng cho trang cảm ơn.
