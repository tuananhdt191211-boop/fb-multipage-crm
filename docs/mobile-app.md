# App PagePilot trên điện thoại (PWA)

App là chính web quản trị, cài được lên màn hình chính của iPhone và Android. Không qua App Store / CH Play, không cần tài khoản nhà phát triển,
và tự có bản mới mỗi khi web được cập nhật.

## Các phần

| Tệp | Việc |
|---|---|
| `public/manifest.json`, `public/app-icons/` | Tên, biểu tượng, lối tắt của app |
| `public/sw.js` | Service worker: lưu khung giao diện để mất mạng vẫn mở được app |
| `src/lib/pwa.ts` | Gắn manifest, đăng ký service worker, trạng thái cài đặt, tải lại khi gặp tệp của bản web cũ |
| `src/components/MobileNav.vue` | Thanh menu dưới đáy, bảng "Thêm", lời mời cài app và các bước cài (nằm trong `AppShell.vue`) |

## Quy tắc phải giữ

- **Chỉ giao diện quản trị mới là app.** Tên miền riêng của khách và `/s/:slug` không được gắn manifest, biểu tượng hay service worker của PagePilot (`initPwa` tự bỏ qua),
  và `sw.js` không đụng tới `/s/...`.
- **Không lưu dữ liệu API** (tin nhắn, khách hàng, đơn hàng) trong service worker. Nó chỉ lưu `/` và `/assets/*`.
- Mở trang luôn lấy bản mới trên mạng trước; bản đã lưu chỉ dùng khi mất mạng hoặc mạng chậm quá 5 giây. Đổi cách lưu thì đổi tên `CACHE` trong `sw.js`.
- Cloudflare Pages trả `index.html` với mã 200 cho tệp không tồn tại, nên `sw.js` không lưu phản hồi HTML vào chỗ của `/assets/*`.
- Phần tử dính đáy màn hình trong trang quản trị phải tính từ `var(--pp-tabbar)` (chiều cao thanh menu, bằng 0 trên máy tính). Hộp thoại dùng `z-50` để nằm trên thanh menu (`z-30`).
- Hộp thư trên điện thoại: mở hội thoại là một bước lịch sử (`?chat=1`) để nút quay lại của máy về danh sách; thanh menu ẩn trong lúc đó (`chatOpen`).
- Trang mới thêm vào `items` của `AppShell.vue` tự có trong bảng "Thêm".

## Giới hạn

- iPhone giữ phiên đăng nhập của app tách khỏi Safari, nên sau khi cài phải đăng nhập lại một lần.
- Trình duyệt bên trong Facebook, Messenger, Zalo không cài được; màn hình hướng dẫn mở bằng Safari / Chrome.
- Chưa có thông báo đẩy khi app đang đóng.
