<script setup lang="ts">
import { Download } from 'lucide-vue-next'
import { useAuthStore } from '../stores/auth.stores'
const auth = useAuthStore()
</script>
<template>
  <main class="ext mx-auto max-w-4xl space-y-5 p-4 text-slate-900 sm:p-6 lg:py-8">
    <RouterLink to="/" class="text-sm text-slate-600 lg:hidden">← Tổng quan</RouterLink>
    <header class="flex flex-wrap items-center justify-between gap-4 rounded-2xl bg-emerald-800 p-6 text-white">
      <div class="max-w-xl">
      <h1 class="text-xl font-semibold">Tiện ích Facebook</h1>
      <p class="mt-1 text-sm text-emerald-100">Duyệt một lần để đăng ảnh và video từ AI Agent vào nhiều nhóm theo lịch.</p>
      </div>
      <a class="inline-flex h-10 items-center gap-2 rounded-lg bg-white px-4 text-sm font-semibold text-emerald-900 transition-colors hover:bg-emerald-50" download href="/PagePilot-Facebook.zip"><Download class="size-4"/>Tải tiện ích cho Chrome và Edge</a>
    </header>
    <section>
      <h2>Cài đặt một lần</h2>
      <ol class="list-decimal space-y-2 pl-5">
        <li>Giải nén tệp ZIP và giữ lại thư mục.</li>
        <li>Mở <code>chrome://extensions</code> hoặc <code>edge://extensions</code>. Bật chế độ nhà phát triển.</li>
        <li>Chọn Load unpacked và mở thư mục chứa manifest.json. Ghim tiện ích rồi tải lại PagePilot.</li>
      </ol>
    </section>
    <section>
      <h2>Inbox Pro 3.2 · Chẩn đoán và quét hộp thư</h2>
      <p>Chọn Chẩn đoán trong tiện ích để quét cả hai kênh và tải báo cáo JSON. Quét không gửi tin. Để thử giao tin, chỉ chọn tài khoản nhận do bạn kiểm soát. Mỗi kênh cần xác nhận riêng.</p>
      <p>Mở một tab Messenger hoặc Meta Business Suite cho mỗi hộp thư. Trong chế độ độc lập, chọn Quét lịch sử hộp thư. Tiện ích tự cuộn danh sách, lọc hoạt động quá 24 giờ và mở lần lượt các hội thoại bạn duyệt. Có thể đánh dấu đã đọc.</p>
      <p>Chỉ quét được các liên kết Facebook tải và hiển thị. Hội thoại thiếu mốc thời gian xác minh được sẽ bị bỏ qua. Bạn vẫn có thể dùng chế độ đọc từng tab.</p>
      <p>Mở từng hội thoại Messenger hoặc Meta Business Suite trong các tab cùng cửa sổ. Chọn Chạy độc lập trong tiện ích, đọc các tab, chọn khách và duyệt nội dung một lần. Không cần khóa API.</p>
      <p>Chỉ gửi khi khách đã đồng ý và Facebook cho phép, kể cả sau 24 giờ. Tiện ích chỉ ghi nhận thao tác bấm gửi. Kiểm tra kết quả trong hội thoại.</p>
    </section>
    <div class="grid gap-4 md:grid-cols-2">
      <section>
        <h2>Fanpage · Sau 24 giờ</h2>
        <p>Để tự gửi, chọn khách Phân vân hoặc Chăm lại trong hộp thư. Tạo chiến dịch trả phí cho khách đã đăng ký nhận tin, đặt giới hạn khách và ngân sách. Máy chủ xử lý hàng đợi kể cả khi đóng trình duyệt.</p>
        <RouterLink v-if="auth.can('broadcasts')" class="mb-3 block" to="/broadcasts?mode=followup">Tạo chiến dịch chăm lại →</RouterLink>
        <p>Mở hội thoại và soạn bản nháp. Ngay tại tab đó, bấm biểu tượng tiện ích và chọn Lấy bản nháp từ tab PagePilot.</p>
        <p>Kiểm tra lần cuối khách nhắn và quyền trả lời trong Meta Business Suite. Tiện ích không mở lại thời hạn gửi tin. Chỉ tiếp thị khi có sự đồng ý và quyền phù hợp.</p>
        <RouterLink v-if="auth.can('inbox')" to="/inbox">Mở hộp thư →</RouterLink>
      </section>
      <section>
        <h2>Facebook cá nhân</h2>
        <p>Trong tiện ích, chọn Tin nhắn · Cá nhân. Dán liên kết cuộc trò chuyện Messenger và nhập lời nhắn.</p>
        <p>Chọn Sao chép và mở Facebook. Kiểm tra người nhận trước khi dán và gửi.</p>
      </section>
      <section>
        <h2>Đăng hội nhóm</h2>
        <p>Tại bản nháp AI Agent hoặc video đang xem trước, mở tiện ích và chọn Lịch đăng nhóm. Chọn ảnh, video, nhóm và giờ đăng rồi duyệt một lần. Giữ trình duyệt mở, đăng nhập đúng tài khoản và để tab nhóm hoạt động khi đến giờ.</p>
        <p>Để tự đăng văn bản, nhập đúng tên hiển thị và chọn Tự đăng vào nhóm này. Cho phép truy cập Facebook khi được hỏi. Giữ tab mở và kiểm tra kết quả, kể cả khi bài cần quản trị viên duyệt.</p>
        <p>Chọn Đăng hội nhóm, nhập tên và đường dẫn nhóm rồi lưu. Chuyển sang đúng danh tính cá nhân hoặc Fanpage trên Facebook.</p>
        <p>Nếu muốn đăng thủ công, tải MP4 trong Video Autopilot và mở xem trước. Lấy bản nháp từ tab đó, chọn nhóm rồi đính kèm MP4 trên Facebook.</p>
        <RouterLink v-if="auth.isOwner && auth.can('agents') && auth.can('ai') && auth.can('sites')" to="/agents/social-video">Video Autopilot →</RouterLink>
      </section>
      <section>
        <h2>Quyền riêng tư</h2>
        <p>Tên và liên kết nhóm được lưu chung trong hồ sơ trình duyệt này. Tránh lưu nhóm riêng tư trên máy dùng chung.</p>
        <p>Tiện ích không lưu bản nháp khi đóng. Nội dung đã sao chép vẫn nằm trong bộ nhớ tạm.</p>
      </section>
    </div>
  </main>
</template>
<style scoped>
.ext section { background: white; border: 1px solid var(--color-slate-200); border-radius: 12px; padding: 20px; font-size: 14px; line-height: 1.65; }
.ext h2 { font-size: 16px; font-weight: 600; margin-bottom: 8px; }
.ext section p { margin-bottom: 12px; color: var(--color-slate-700); max-width: 70ch; }
.ext section p:last-child { margin-bottom: 0; }
.ext section a { color: var(--color-emerald-700); font-weight: 600; }
.ext code { background: var(--color-slate-100); border-radius: 4px; padding: 2px 5px; font-size: 13px; }
</style>
