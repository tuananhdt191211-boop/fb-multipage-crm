# Nhập / xuất bằng Google Sheet, Excel

| Ở đâu | Làm được gì |
|---|---|
| **Sản phẩm → Nhập từ Sheet / Excel** | Thêm mới / cập nhật hàng loạt từ link Google Sheet, file `.xlsx` hoặc `.csv` |
| **Sản phẩm → Xuất file** | Toàn bộ sản phẩm, mỗi phân loại một dòng. Sửa xong nhập lại được |
| **Đơn hàng → Xuất file** | Theo bộ lọc đang chọn. Hai trang tính: đơn hàng, và chi tiết từng món |
| **Email đăng ký → Xuất file** | Danh sách email |
| **Hộp thư → Xuất file** | Hồ sơ khách (tên, SĐT, địa chỉ, trạng thái, thẻ, ghi chú, người phụ trách) theo Fanpage đang chọn |

## Nhập sản phẩm: quy tắc

- **Hai bước.** `POST .../products/sheet/preview` chỉ đọc và phân tích; giao diện gửi lại đúng các dòng đã đọc cho `POST .../products/sheet/import`.
  Cả hai dùng chung `planProductSheet` nên xem trước thế nào thì lưu thế ấy. Lưu trong một giao dịch, khoá các sản phẩm của website để không ghi đè tồn kho của đơn vừa đặt.
- Dòng tiêu đề được tìm trong 15 dòng đầu; tên cột không phân biệt hoa thường / dấu, bỏ phần trong ngoặc (`productSheetCols`). Cột lạ được báo là "không dùng".
  Cột tên chung chung `ID` **cố ý không nhận**: số thứ tự tự đánh có thể trùng mã sản phẩm và ghi đè nhầm. Chỉ nhận `Mã hệ thống` (có trong file xuất).
- Khớp sản phẩm đã có: `Mã hệ thống` → SKU (cả SKU của phân loại) → tên trùng hẳn. SKU / tên trùng ở nhiều sản phẩm thì không khớp.
- **Ô trống = giữ nguyên.** Phân loại không có trong bảng cũng giữ nguyên (không xoá). Thay ảnh vẫn giữ video.
- Giá, tồn kho không đọc được là **lỗi**, không bao giờ tự thành 0. Nhận `120000`, `120.000đ`, `120k`, `1,5 triệu`; ngoại tệ thì báo lỗi.
- Sản phẩm mới mặc định **Ẩn**, trừ khi bảng có cột Trạng thái hoặc chủ shop chọn hiện ngay.
- Phân loại: cột `Màu`, `Size`... hoặc `Tên phân loại 1..3` + `Giá trị 1..3`; mỗi phân loại một dòng.
- Giới hạn: file 8 MB (bung ra tối đa 40 MB), 2.000 dòng, 200 sản phẩm / website. File `.xls` đời cũ phải lưu lại thành `.xlsx`.

## Bẫy khi sửa code

- Ô số trong Excel phải đọc kèm kiểu ô (`plainNumber`): `49999.995` là số, còn `120.000` gõ dạng chữ là 120 nghìn.
- Excel giới hạn 32.767 ký tự / ô. Khi xuất sản phẩm, mô tả dài hơn được để **trống** (`roundTrip`) để nhập lại không ghi đè bằng bản cụt.
- Ô chữ luôn ghi dạng chữ: tên khách kiểu `=HYPERLINK(...)` không thành công thức, số điện thoại không mất số 0.
- Link Google Sheet chỉ nhận `docs.google.com`, tải qua `newSafeHTTPClient`. Sheet riêng tư thì Google trả trang đăng nhập (HTML) và được báo rõ.
- Xuất khách dùng chung `conversationQuery` với danh sách: nhân viên bị giới hạn chỉ xuất được khách được giao.

## Chuyển thành Google Sheet

Trình duyệt xin quyền `drive.file` (chỉ thấy file do ứng dụng tạo), tải file Excel thẳng lên Drive và Drive đổi thành Sheet (`lib/sheetIo.ts`). Mã truy cập không đi qua máy chủ.
Cần làm một lần trong Google Cloud Console, cùng dự án với `GOOGLE_CLIENT_ID` đang dùng cho đăng nhập Google:

1. **APIs & Services → Library**: bật **Google Drive API**.
2. **Credentials → OAuth client**: thêm địa chỉ trang quản trị vào **Authorized JavaScript origins**.
3. **OAuth consent screen → Data access**: thêm scope `.../auth/drive.file`.

Chưa cấu hình thì nút vẫn dùng được: tải file Excel về và hiện 3 bước mở bằng Google Sheet.

## Kiểm thử

`go test ./internal/handlers -run 'Sheet|Export'` (cần `TEST_DATABASE_URL`). Google được giả lập trong test.
