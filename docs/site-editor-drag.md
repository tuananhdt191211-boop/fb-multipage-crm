# Trình chỉnh sửa web: kéo thả section

Code: `web-vue/src/views/StoreBuilderView.vue` (trạng thái kéo, xử lý cảm ứng, phím tắt) và `components/store/StoreRenderer.vue` (vạch chỉ báo,
thanh công cụ trên từng section). Test: `web-vue/scripts/e2e-section-drag.mjs` (trình duyệt thật, có cảm ứng giả lập).

## Ba cách kéo, một bộ trạng thái

Trạng thái chung: `drag` (`{kind:'move', index}` hoặc `{kind:'new', type}`), `dragActive`, `listDropIndex` (chỗ thả trong danh sách bên trái),
`canvasDrop` (chỗ thả trên trang: section + phía trên/dưới). Mọi cách kết thúc bằng `dropAt(index)` với `index` là vị trí chèn trong `blocks`.

1. **Chuột (kéo thả HTML5):** cả hàng section ở cột trái kéo được (`draggable` trên hàng, không chỉ tay cầm ⋮⋮); tay cầm + tên section trên thanh công cụ
   của từng section ở trang cũng kéo được; thẻ trong tab "Thêm" kéo vào trang. Hình "ma" khi kéo là thẻ nhỏ ghi tên section (`setPillDragImage`),
   không phải ảnh cả section dài hàng nghìn px.
2. **Cảm ứng / bút (iPad, điện thoại):** HTML5 drag **không chạy trên cảm ứng**, nên tự xử lý bằng pointer events (`onDragPointerDown` …
   `onTouchEnd`): tay cầm bắt đầu kéo sau ~120ms hoặc khi trượt > 6px (tay cầm có `touch-none`); cả hàng / thẻ thư viện phải bấm giữ ~300ms, vuốt nhanh
   thì vẫn cuộn danh sách (huỷ nếu trượt > 10px trước khi giữ đủ lâu). Khi đang kéo: `touchmove` bị `preventDefault` (listener **không-passive** gắn ở `document`),
   menu chuột phải bị chặn, kéo sát mép (56px) của khung `[data-scroll]` thì tự cuộn, thả ra ngoài mọi vùng thả = huỷ, Esc = huỷ. Chỗ thả tính bằng
   `document.elementFromPoint` với các thuộc tính `data-list-area` / `data-list-row` (danh sách), `data-canvas-area` / `data-pp-sec` (trang).
3. **Bàn phím:** chọn một section rồi bấm `Alt + ↑ / ↓`. Hàng đang chọn trong danh sách hiện sẵn nút lên / xuống / ẩn / nhân đôi / xoá (cảm ứng không có "rê chuột").

## Gotcha

- **Đừng gỡ tay cầm đang kéo khỏi trang.** Trước đây thanh công cụ dùng `v-if="... && !dragActive"` nên bị gỡ ngay khi bắt đầu kéo; Chrome không báo `dragend`
  cho phần tử nguồn đã bị gỡ → trạng thái kéo bị kẹt. Giờ chỉ ẩn bằng `invisible`.
- Sau khi kéo xong bằng cảm ứng có thể còn một cú `click` ngay sau đó (thẻ thư viện tự thêm section): `justDragged` chặn trong 400ms.
- Section bị đổi chỗ vẫn phải qua `normalizeLayout()`: đầu trang / dải thông báo luôn ở trên cùng, chân trang luôn ở dưới cùng.
- Chuỗi tiếng Việt mới ở giao diện quản trị → `npm run i18n:extract`, `--missing`, `--merge`, `i18n:check` (xem `src/i18n/README.md`).
- e2e: `Input.dispatchTouchEvent` cho cảm ứng thật; kéo chuột HTML5 được thử bằng `DragEvent` + `DataTransfer` tạo trong trang (CDP không điều khiển được
  kéo thả HTML5 gốc ở chế độ headless). Đo toạ độ **điểm đích sau điểm bắt đầu và không cuộn**, nếu không điểm bắt đầu bị xê dịch.
  `SHOT=1` chụp màn hình lúc đang kéo. Trên Windows script tắt cả cây tiến trình bằng `taskkill /T /F`, nếu không `vite preview` mồ côi sẽ giữ cổng và phục vụ bản build cũ.

## Chưa làm (đã bàn, chờ ưu tiên)

Editor dùng tốt trên iPad / điện thoại (thu gọn cột trái / phải, toàn màn hình, xem thử iPad ngang 1024px), giao diện giống Shopify hơn (thư viện thêm
section có ảnh xem trước + tìm kiếm, sao chép / dán section giữa các trang, "section của tôi", mẫu trang dựng sẵn), tính năng bán hàng mới (đếm ngược flash sale,
thanh miễn phí ship, popup mã giảm giá, thông báo "vừa có người mua", bán kèm / combo, xem nhanh sản phẩm).
