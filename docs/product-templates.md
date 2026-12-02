# Mẫu trang sản phẩm kéo thả (giai đoạn 3)

Trang sản phẩm `/s/<slug>/p/<id>` giờ do **mẫu** quyết định và thiết kế bằng kéo thả như mọi trang — trong cùng trình chỉnh sửa. Ảnh nhiều + video, biến thể Màu / Size, giá theo biến thể, giỏ hàng… đã có từ trước (xem `product-variants.md`, `media-storage.md`) và **nằm sẵn trong section "Thông tin sản phẩm"**, nên không phải làm lại trang sản phẩm lần hai.

## Mẫu là gì

- Một "trang" `kind = product` trong `storefront_pages` (xem `site-pages.md`): có nội dung nháp / đã xuất bản, cài đặt landing (ẩn đầu / chân trang) và dùng chung đầu / chân trang của website. **Không có địa chỉ riêng**: mọi sản phẩm dùng mẫu đó hiển thị tại `/p/<id>`.
- Tối đa **5 mẫu** mỗi website (trang thường vẫn 30, đếm riêng). Mẫu **mặc định** = mẫu đứng đầu danh sách đã xuất bản ("Đặt làm mặc định" đưa lên đầu). Mỗi sản phẩm có thể chọn mẫu khác (`products.page_template_id`, ô "Mẫu trang sản phẩm" ở Quản lý sản phẩm); mẫu bị xoá / chưa xuất bản thì sản phẩm rơi về mẫu mặc định.
- **Website chưa có mẫu nào**: trang sản phẩm dùng bố cục dựng sẵn `DEFAULT_PRODUCT_BLOCKS` (`lib/productCtx.ts`) = cùng các section như mẫu `product-default`: ảnh (dính khi cuộn) + thông tin, **mô tả cả bề ngang bên dưới**, **Đánh giá** (tự ẩn khi chưa có), sản phẩm liên quan. (Trước 2026-12-02 mô tả nằm trong cột thông tin hẹp → cột ảnh trống cả trang, và không có section Đánh giá nên dòng ★ bấm vào không tới đâu.)
- **Mở nhanh để sửa**: trình chỉnh sửa nhận `?page=product&preview=<id>` — chọn mẫu mặc định, chưa có thì tự tạo `product-default`. Nút "Bố cục trang sản phẩm" (đầu trang Quản lý sản phẩm) và "Kéo thả bố cục trang chi tiết" (trong form sửa sản phẩm) mở đường dẫn này ở tab mới; ô chọn trang có nút "Tuỳ chỉnh trang chi tiết sản phẩm" khi chưa có mẫu. Mẫu chỉ áp cho khách **sau khi Xuất bản** (`published_visible`).
- Mẫu không bao giờ xuất hiện ở danh sách trang công khai, sitemap, `/pages/<slug>`, menu hay gợi ý liên kết `page:`. SEO của trang sản phẩm vẫn lấy từ tên + mô tả từng sản phẩm (xem `site-seo.md`).

## Tạo mẫu

Trình chỉnh sửa → ô chọn trang → **Thêm trang** → nhóm *Mẫu trang sản phẩm*:

| Mẫu | Nội dung |
|---|---|
| **Mẫu sản phẩm** | Thông tin sản phẩm + Mô tả + Sản phẩm liên quan |
| **Mẫu sản phẩm bán hàng dài** | Ảnh xếp dọc, tóm tắt, thanh mua cố định trên điện thoại, dải biểu tượng lợi ích, mô tả, đánh giá, hỏi đáp, sản phẩm liên quan |

Thêm / bớt / kéo thả mọi section thường (câu hỏi, đánh giá, ảnh, HTML…) như trang khác. Có thêm nhóm section **Trang sản phẩm** (chỉ hiện khi đang sửa mẫu): *Thông tin sản phẩm* (mỗi mẫu một cái, không xoá / nhân đôi được), *Mô tả sản phẩm*, *Sản phẩm liên quan*.

**Xem thử**: thanh "Xem thử với" phía trên khung trang chọn một sản phẩm thật (đủ ảnh / video / Màu / Size như khách thấy) hoặc "Sản phẩm mẫu" (có Màu × Size để thử ô màu). Chọn Màu / Size bấm được; nút mua chỉ chạy trên website thật. Chế độ máy tính / tablet / điện thoại của trình chỉnh sửa hoạt động (bố cục dùng container query).

## Các section

**Thông tin sản phẩm** (`product_main`) — gồm bộ sưu tập ảnh và cột thông tin:

- Bố cục: ảnh trái / phải; tỉ lệ khung vuông / dọc 4:5 / ngang 4:3; kiểu ảnh: ảnh lớn + dải nhỏ **bên dưới**, **bên trái**, hoặc **xếp dọc** tất cả ảnh / video (trang bán hàng dài); **bấm ảnh để phóng to** (toàn màn hình, mũi tên / phím ← → / Esc).
- Phân loại: nút bấm hoặc danh sách thả; nhóm tên "Màu" / "Color" tự hiện **ô tròn** — theo ảnh của biến thể nếu có, không thì theo tên màu (bảng ~50 tên Việt / Anh trong `lib/productCtx.ts`, hoặc mã `#rrggbb` trong tên giá trị), không nhận ra thì nút chữ. Giá trị hết hàng gạch chéo, tổ hợp không tồn tại nét đứt, chọn biến thể có ảnh thì bộ sưu tập nhảy tới ảnh đó.
- Công tắc: đường dẫn trang chủ, nhãn giảm giá %, tóm tắt, mô tả ngay trong cột thông tin, báo còn / hết hàng, số lượng, nút "Mua ngay", SKU; chữ nút tuỳ chỉnh.
- Dòng cam kết: mặc định (đã có sẵn bản dịch của giao diện), tự viết (biểu tượng + chữ, dịch như chữ website) hoặc ẩn.
- **Bảng size**: nội dung nhập ở cài đặt, nút hiện cạnh nhóm phân loại cuối cùng (không phải nhóm Màu), mở hộp thoại.
- **Thanh mua cố định** trên điện thoại: hiện giá + nút thêm giỏ khi nút mua chính đã cuộn khỏi màn hình.

**Bố cục bên trong "Thông tin sản phẩm" (kéo thả bằng chuột, 2026-12-02)** — các phần `title, rating, price, summary, options, stock, buy, trust, sku, description`
(`PRODUCT_PARTS` trong `lib/productCtx.ts`) nằm ở **cột thông tin** (`data.info_order`) hoặc **bên dưới ảnh** (`data.gallery_order`); phần thiếu trong cả hai (dữ liệu cũ) tự nối vào cuối cột thông tin theo thứ tự mặc định (`productPartLayout`), nên mẫu cũ hiển thị y như trước.
- Trên trang (trình chỉnh sửa): rê chuột vào một phần → thanh nhỏ có tay cầm (kéo đổi chỗ / kéo sang vùng "dưới ảnh"), nút ⇄ (chuyển cột), con mắt (ẩn / hiện — dùng các cờ `show_*`; `options` và `buy` không ẩn được). Nhãn "Ảnh sản phẩm" kéo sang cột kia = đổi bên (`layout`). Thay đổi đi qua sự kiện `patch` → `edit` của StoreRenderer nên hoàn tác / lưu nháp như mọi chỉnh sửa. Bảng cài đặt có danh sách tương đương (↑ ↓ ⇄ 👁, "Về mặc định").
- Lưới dùng 3 ô: ảnh, cột thông tin (`row-span-2` khi có phần dưới ảnh), phần dưới ảnh → trên điện thoại thứ tự là ảnh → thông tin → phần dưới ảnh (giá / nút mua không bị đẩy xuống dưới mô tả).
- `gallery_width` narrow / half / wide; `gallery_sticky` (mặc định bật) chỉ có tác dụng khi không có phần nào dưới ảnh và không dùng kiểu xếp dọc. `gallery_style` lưu `thumbs_bottom` / `thumbs_left` / `stack` và được ánh xạ sang `ProductGallery` (trước đây `thumbs_left` bị bỏ qua — lỗi đã sửa).
- Khách không thấy phần không có nội dung (vd. tóm tắt trống, ★ khi chưa có đánh giá); trình chỉnh sửa hiện mờ kèm nhãn "Trống".

**Mô tả sản phẩm** (`product_description`): văn bản liền hoặc khung thu gọn / mở ra; tiêu đề tuỳ chỉnh. **Sản phẩm liên quan** (`product_related`): 4 / 6 / 8 sản phẩm, ưu tiên cùng thẻ (tag).

## Kỹ thuật

- Backend: `models.PageKindProduct`, `site_product_templates.go` (mẫu dựng sẵn, `productTemplateFor`, `validTemplateID`), `routablePageKinds` thay mọi chỗ "trừ trang chủ" ở trang công khai / sitemap / SEO; `GET /storefront/public/products/:pid` trả thêm `template {id, blocks_json, settings_json}` (null = bố cục dựng sẵn); `productReq.page_template_id` là con trỏ (client cũ không gửi thì giữ nguyên) và chỉ nhận mẫu của đúng website.
- Frontend: `ProductMain.vue` / `ProductDescription.vue` / `ProductRelated.vue` được `StoreRenderer` vẽ khi có prop `product`; `PublicProductView.vue` chỉ còn nạp dữ liệu + chọn bố cục (mẫu hoặc `DEFAULT_BLOCKS`); `ProductGallery.vue` có `thumbs` / `ratio` / `zoom`; trình chỉnh sửa tải sản phẩm xem thử qua API quản trị và đổi sang dạng khách thấy (`adminToPublicProduct`).
- Bản dịch: chữ trong section mẫu dịch như mọi section (gắn theo id, gộp vào tab Ngôn ngữ cùng các trang khác); chữ cố định (Thêm vào giỏ, Bảng size…) lấy từ từ điển giao diện cửa hàng.

## Chưa làm

Chọn mẫu theo danh mục / thẻ tự động, mẫu có nhiều cột / nhóm lồng nhau, đánh giá sao thật từ khách mua, "thường mua cùng", cắt / xoay ảnh trong trình chỉnh sửa, bảng size theo từng sản phẩm (hiện theo mẫu).

## Kiểm thử

- `go test ./internal/handlers -run ProductTemplate` (tạo mẫu + giới hạn 5, loại khỏi trang công khai / sitemap / SEO, chọn mẫu theo sản phẩm, mẫu mặc định = đứng đầu, id mẫu website khác bị bỏ, client cũ không mất lựa chọn).
- E2E trình duyệt `scratchpad/e2e/product_tpl_e2e.mjs` (63 kiểm tra): bố cục dựng sẵn giữ hành vi cũ, ô màu / phóng to, kéo thả + cài đặt trong trình chỉnh sửa, thanh mua cố định, mẫu riêng cho từng sản phẩm, landing ẩn đầu / chân trang.
