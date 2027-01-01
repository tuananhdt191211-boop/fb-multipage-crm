# Giao diện trang quản trị

Áp dụng cho mọi trang của PagePilot (đăng nhập, Tổng quan, hộp thư, đăng bài, website...). **Không** áp dụng cho web bán hàng
công khai (`public-*`) và trình chỉnh sửa web (`site-edit`), vì hai nơi này hiện giao diện của khách.

## Cách bật

`router/index.ts` đặt thuộc tính `data-admin` trên `<html>` theo trang đang mở. `src/admin-theme.css` chỉ có hiệu lực khi có
thuộc tính đó: nó đổi **giá trị** các biến Tailwind (`slate`, `emerald`, `teal`, `indigo`, độ đậm chữ, bo góc), nên các trang
giữ nguyên tên lớp. Muốn đổi màu toàn hệ thống thì sửa file này, không sửa từng trang.

## Quy ước

- **Một màu nhấn**: `emerald-600` cho nút chính, mục đang chọn, số tin chưa đọc. `teal` và `indigo` trong trang quản trị đều trỏ về
  màu này. Hổ phách = cần chú ý, đỏ = lỗi hoặc xoá.
- **Mỗi Fanpage một màu** (`lib/pageColor.ts`, `components/PageTag.vue`): cố định theo Page ID, dùng ở Tổng quan, Hộp thư, Fanpage.
  Có 8 màu nên nhiều Page có thể trùng; luôn kèm hai chữ cái đầu hoặc tên Page. Ảnh đại diện khách để xám để không lẫn với màu Page.
- Thẻ phẳng, viền mảnh `slate-200`, không đổ bóng. Bóng (`shadow-lg` trở lên) chỉ cho hộp thoại và menu nổi.
- Không dùng nền chuyển màu, nhãn IN HOA giãn chữ, chữ dưới 11px.
- Ô nhập `uppercase` (mã giảm giá) vẫn in hoa; các nhãn `uppercase` khác hiển thị chữ thường.

## Menu trái

`AppShell.vue`: danh sách trang và quyền nằm ở `items`; nhóm hiển thị nằm ở `groupDefs`. Trang mới chưa khai báo nhóm sẽ hiện
trong "Quản lý".

## Chuyển động giao diện (Motion)

Lấy cảm hứng từ chuyển động dashboard hiện đại, nhưng giữ nguyên bố cục và màu sắc PagePilot:
- Menu trái có một vệt chọn dùng chung trượt theo mục đang mở, tự đo lại khi thu gọn, đổi quyền hoặc đổi kích thước cửa sổ.
- Khung trang fade nhẹ khi đổi đường dẫn (220ms), không tạo lại component theo URL, không can thiệp form, modal, điều hướng hoặc scroll.
- Tổng quan, Thống kê website và AI Agent có các thẻ xuất hiện lần lượt. Số thống kê đếm mượt từ giá trị cũ tới dữ liệu thực tế mới; trình đọc màn hình nhận giá trị cuối chính xác. Biểu đồ theo ngày mở cột từ chân và chuyển chiều cao khi đổi chỉ số, phễu mua hàng chuyển chiều rộng.
- Chỉ hiệu ứng định danh `pp-motion-*` trong `admin-motion.css`, giới hạn độ trễ tối đa 200ms; không đưa thư viện animation mới, không chạy hiệu ứng lặp liên tục. MotionNumber hủy requestAnimationFrame khi tháo component. Tôn trọng `prefers-reduced-motion` của hệ điều hành, không thay đổi web bán hàng hoặc trình chỉnh sửa của khách.
- Kiểm thử bằng `node scripts/e2e-admin-motion.mjs` (Chromium headless, API giả lập, không dùng dữ liệu production) sau khi cài npm; có thể dùng `CHROME_PATH` để chọn Chromium/Chrome.
