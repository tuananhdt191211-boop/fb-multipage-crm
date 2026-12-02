// Kiểm tra SEO toàn website: kiểu dữ liệu, gọi API và CHỮ hiển thị.
// Máy chủ chỉ trả mã kiểm tra + thông số (id, v, status, p); chữ nằm ở đây để dịch được cùng giao diện quản trị
// (mỗi câu là MỘT chuỗi / một mẫu `${...}` nguyên vẹn, không ghép từng mảnh, để bộ trích chuỗi lấy đủ câu).
import { api } from './api'

export type AuditStatus = 'pass' | 'info' | 'warn' | 'error'

export interface AuditCheck {
  id: string
  v: string
  status: AuditStatus
  weight: number
  p?: Record<string, any>
}

export interface AuditEntity {
  kind: 'page' | 'product' | 'category'
  id: number
  name: string
  path: string
  score: number
  indexable: boolean
  home?: boolean
  seo_title: string
  seo_description: string
  eff_title: string
  eff_description: string
  excerpt?: string
  checks: AuditCheck[]
}

export interface AuditReport {
  source: 'draft' | 'published'
  generated_at: string
  score: number
  grade: 'A' | 'B' | 'C' | 'D'
  counts: Record<AuditStatus, number>
  site: { score: number; count: number; checks: AuditCheck[] }
  pages: AuditEntity[]
  products: AuditEntity[]
  categories: AuditEntity[]
  pages_score: number
  products_score: number
  categories_score: number
  truncated: boolean
  site_url: string
  sitemap_url: string
  published: boolean
}

export const seoAuditApi = {
  async get(siteId: number | string, source: 'draft' | 'published'): Promise<AuditReport> {
    const { data } = await api.get<AuditReport>(`/storefront/sites/${siteId}/seo/audit`, { params: { source } })
    return data
  },
  async savePage(siteId: number | string, pageId: number, body: { seo_title?: string; seo_description?: string; seo_image?: string; noindex?: boolean }) {
    const { data } = await api.put(`/storefront/sites/${siteId}/seo/page/${pageId}`, body)
    return data
  },
  async saveSite(siteId: number | string, body: { description?: string; image?: string; noindex?: boolean }) {
    const { data } = await api.put(`/storefront/sites/${siteId}/seo/site`, body)
    return data
  },
  async saveProduct(siteId: number | string, productId: number, body: { seo_title?: string; seo_description?: string }) {
    const { data } = await api.patch(`/storefront/sites/${siteId}/products/${productId}`, body)
    return data
  }
}

// HTML → chữ thuần (mô tả sản phẩm gửi cho AI viết SEO)
export function htmlToPlain(html: string): string {
  return (html || '')
    .replace(/<(script|style)[^>]*>[\s\S]*?<\/\1>/gi, ' ')
    .replace(/<[^>]+>/g, ' ')
    .replace(/&nbsp;/g, ' ')
    .replace(/&amp;/g, '&')
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>')
    .replace(/&quot;/g, '"')
    .replace(/\s+/g, ' ')
    .trim()
}

export const TITLE_MAX = 60
export const DESC_MIN = 70
export const DESC_MAX = 160

// ---------------------------------------------------------------- Chữ hiển thị

const LABELS: Record<string, string> = {
  title: 'Tiêu đề trên Google',
  desc: 'Mô tả trên Google',
  dup_title: 'Tiêu đề không trùng',
  dup_desc: 'Mô tả không trùng',
  h1: 'Tiêu đề chính (H1)',
  content: 'Độ dài nội dung',
  alt: 'Mô tả ảnh (alt)',
  noindex: 'Cho Google lập chỉ mục',
  orphan: 'Có liên kết dẫn tới trang',
  ptitle: 'Tiêu đề trên Google',
  pdesc: 'Mô tả trên Google',
  pcontent: 'Nội dung mô tả',
  pimage: 'Ảnh sản phẩm',
  pprice: 'Giá bán',
  psku: 'Mã SKU',
  pstock: 'Tồn kho',
  previews: 'Đánh giá của khách',
  pcat: 'Danh mục',
  pdup: 'Tiêu đề không trùng',
  ctitle: 'Tiêu đề trên Google',
  cdesc: 'Mô tả danh mục',
  cprods: 'Có sản phẩm',
  cimage: 'Ảnh danh mục',
  cdup: 'Tiêu đề không trùng',
  published: 'Website đã xuất bản',
  site_noindex: 'Không ẩn khỏi Google',
  domain: 'Tên miền riêng',
  site_desc: 'Mô tả mặc định',
  site_image: 'Ảnh chia sẻ mặc định',
  sitemap: 'Sơ đồ website (sitemap)',
  links: 'Liên kết trong menu và trang',
  nav: 'Menu điều hướng',
  policy: 'Trang chính sách',
  contact: 'Thông tin liên hệ',
  schema: 'Dữ liệu có cấu trúc',
  https: 'Kết nối an toàn (HTTPS)',
  robots: 'robots.txt'
}

export interface CheckText {
  label: string
  msg: string
  tip: string // cách sửa ("" nếu đã đạt)
}

export function checkLabel(id: string): string {
  return LABELS[id] || id
}

// Câu mô tả kết quả + cách sửa của một mục kiểm tra
export function checkText(c: AuditCheck): CheckText {
  const p = c.p || {}
  const len = Number(p.len ?? 0)
  const max = Number(p.max ?? TITLE_MAX)
  const n = Number(p.n ?? 0)
  const words = Number(p.words ?? 0)
  const domain = String(p.domain ?? '')
  const label = checkLabel(c.id)
  const key = `${c.id}:${c.v}`
  let msg = ''
  let tip = ''
  switch (key) {
    // ---- Trang
    case 'title:long':
      msg = `Tiêu đề dài ${len} ký tự — Google chỉ hiện khoảng ${max} ký tự đầu, phần sau bị cắt.`
      tip = 'Rút gọn lại, đặt từ khoá chính ở đầu câu.'
      break
    case 'title:short':
      msg = `Tiêu đề chỉ ${len} ký tự — hơi ngắn, chưa tận dụng hết chỗ hiển thị trên Google.`
      tip = 'Viết khoảng 30–60 ký tự gồm từ khoá chính và tên cửa hàng.'
      break
    case 'title:home_default':
      msg = `Trang chủ đang dùng tên website làm tiêu đề (${len} ký tự).`
      tip = 'Đặt tiêu đề riêng: tên thương hiệu + sản phẩm chính + lợi ích nổi bật.'
      break
    case 'title:auto':
      msg = `Tiêu đề tự tạo từ tên trang và tên website (${len} ký tự).`
      break
    case 'title:custom':
      msg = `Tiêu đề riêng, ${len} ký tự.`
      break
    case 'desc:none':
      msg = 'Chưa có mô tả — Google sẽ tự chọn một đoạn chữ trong trang, thường không hấp dẫn.'
      tip = 'Viết 1–2 câu khoảng 70–160 ký tự có từ khoá chính và lời mời hành động (có thể nhờ AI).'
      break
    case 'desc:site':
      msg = 'Đang dùng mô tả chung của cả website — giống hệt các trang khác.'
      tip = 'Viết mô tả riêng cho trang này để mỗi trang có một lý do để khách bấm vào.'
      break
    case 'desc:auto':
      msg = `Mô tả tự lấy từ nội dung trang (${len} ký tự).`
      tip = 'Tự viết sẽ hấp dẫn hơn, có thể nhờ AI viết giúp.'
      break
    case 'desc:short':
      msg = `Mô tả chỉ ${len} ký tự — hơi ngắn.`
      tip = 'Viết khoảng 70–160 ký tự.'
      break
    case 'desc:long':
      msg = `Mô tả dài ${len} ký tự — Google chỉ hiện khoảng ${DESC_MAX} ký tự.`
      tip = 'Rút gọn, đưa ý quan trọng lên đầu.'
      break
    case 'desc:ok':
      msg = `Mô tả ${len} ký tự — độ dài tốt.`
      break
    case 'dup_title:dup':
      msg = `${n} trang đang dùng cùng một tiêu đề — Google khó biết trang nào quan trọng hơn.`
      tip = 'Mỗi trang cần một tiêu đề riêng.'
      break
    case 'dup_title:unique':
      msg = 'Tiêu đề không trùng với trang nào khác.'
      break
    case 'dup_desc:dup':
      msg = `${n} trang đang dùng cùng một mô tả.`
      tip = 'Viết mô tả khác nhau cho từng trang.'
      break
    case 'dup_desc:unique':
      msg = 'Mô tả không trùng với trang nào khác.'
      break
    case 'h1:none':
      msg = 'Trang chưa có tiêu đề chính (H1) — Google dùng H1 để hiểu trang nói về điều gì.'
      tip = 'Thêm section “Banner chữ + ảnh” có tiêu đề, hoặc section “Văn bản” có tiêu đề.'
      break
    case 'h1:one':
      msg = 'Có đúng một tiêu đề chính (H1) từ section Banner chữ + ảnh.'
      break
    case 'h1:promoted':
      msg = 'Tiêu đề của section Văn bản đầu tiên đang được dùng làm tiêu đề chính (H1).'
      break
    case 'content:thin':
      msg = `Trang chỉ có khoảng ${words} từ — quá ít để Google đánh giá là trang có giá trị.`
      tip = 'Bổ sung nội dung hữu ích: giới thiệu, lợi ích, câu hỏi thường gặp (nên trên 150 từ).'
      break
    case 'content:short':
      msg = `Nội dung khoảng ${words} từ — nên có từ 150 từ trở lên.`
      tip = 'Thêm đoạn giới thiệu hoặc section Câu hỏi thường gặp.'
      break
    case 'content:ok':
      msg = `Nội dung khoảng ${words} từ.`
      break
    case 'alt:missing':
      msg = `${n} ảnh chưa có mô tả (alt) — Google và người khiếm thị không biết ảnh nói gì.`
      tip = 'Điền tiêu đề / chú thích / “Mô tả ảnh” cho từng ảnh trong trình chỉnh sửa.'
      break
    case 'alt:ok':
      msg = 'Mọi ảnh đều có mô tả.'
      break
    case 'noindex:home':
      msg = 'Trang chủ đang bị ẩn khỏi Google (noindex) — khách sẽ không tìm thấy cửa hàng.'
      tip = 'Tắt “Ẩn trang này khỏi Google” nếu muốn khách tìm thấy cửa hàng.'
      break
    case 'noindex:on':
      msg = 'Trang đang được ẩn khỏi Google (noindex) và không nằm trong sơ đồ website.'
      tip = 'Đúng cho trang cảm ơn, trang nội bộ. Nếu muốn khách tìm thấy trang này, hãy bỏ ẩn.'
      break
    case 'noindex:off':
      msg = 'Google được phép lập chỉ mục trang này.'
      break
    case 'orphan:orphan':
      msg = 'Chưa có menu hay nút nào dẫn tới trang này — khách và Google khó tìm thấy.'
      tip = 'Thêm trang vào menu đầu trang hoặc chân trang.'
      break
    case 'orphan:linked':
      msg = 'Đã có liên kết dẫn tới trang.'
      break

    // ---- Sản phẩm
    case 'ptitle:long':
      msg = `Tiêu đề dài ${len} ký tự — sẽ bị cắt trên Google (khoảng ${max} ký tự).`
      tip = 'Rút gọn hoặc đặt tiêu đề SEO riêng cho sản phẩm.'
      break
    case 'ptitle:custom':
      msg = `Tiêu đề riêng, ${len} ký tự.`
      break
    case 'ptitle:auto':
      msg = `Tiêu đề tự tạo: tên sản phẩm – tên website (${len} ký tự).`
      break
    case 'pdesc:none':
      msg = 'Sản phẩm chưa có mô tả — trên Google sẽ không có đoạn giới thiệu nào.'
      tip = 'Viết mô tả sản phẩm hoặc đặt mô tả SEO riêng.'
      break
    case 'pdesc:short':
      msg = `Mô tả chỉ ${len} ký tự — hơi ngắn.`
      tip = 'Viết khoảng 70–160 ký tự nêu công dụng và điểm khác biệt.'
      break
    case 'pdesc:custom':
      msg = `Mô tả SEO riêng, ${len} ký tự.`
      break
    case 'pdesc:auto':
      msg = `Mô tả tự lấy từ phần mô tả sản phẩm (${len} ký tự).`
      break
    case 'pcontent:thin':
      msg = `Phần mô tả sản phẩm chỉ khoảng ${words} từ — quá ít.`
      tip = 'Mô tả chi tiết công dụng, chất liệu, cách dùng, bảo hành (nên từ 50 từ).'
      break
    case 'pcontent:short':
      msg = `Phần mô tả sản phẩm khoảng ${words} từ — nên có từ 50 từ trở lên.`
      tip = 'Thêm chi tiết giúp khách quyết định mua.'
      break
    case 'pcontent:ok':
      msg = `Phần mô tả sản phẩm khoảng ${words} từ.`
      break
    case 'pimage:none':
      msg = 'Sản phẩm chưa có ảnh — không có ảnh khi chia sẻ link và khó bán hàng.'
      tip = 'Thêm ít nhất một ảnh rõ nét.'
      break
    case 'pimage:one':
      msg = 'Chỉ có 1 ảnh — nên thêm vài ảnh hoặc video để khách tin tưởng hơn.'
      tip = 'Thêm ảnh chụp từ nhiều góc, ảnh đang dùng.'
      break
    case 'pimage:many':
      msg = `Có ${n} ảnh.`
      break
    case 'pprice:zero':
      msg = 'Giá đang bằng 0 — Google sẽ hiện sản phẩm miễn phí và khách dễ hiểu nhầm.'
      tip = 'Nhập giá bán thật.'
      break
    case 'pprice:ok':
      msg = 'Đã có giá bán.'
      break
    case 'psku:missing':
      msg = 'Chưa có mã SKU — không bắt buộc, nhưng giúp Google nhận diện sản phẩm.'
      tip = 'Nhập mã hàng của bạn (vd. KEM-01).'
      break
    case 'psku:ok':
      msg = 'Đã có mã SKU.'
      break
    case 'pstock:out':
      msg = 'Sản phẩm đang hết hàng — Google hiện “Hết hàng” và khách sẽ rời đi.'
      tip = 'Nhập thêm hàng hoặc ẩn sản phẩm nếu ngừng bán.'
      break
    case 'pstock:ok':
      msg = 'Sản phẩm còn hàng.'
      break
    case 'previews:none':
      msg = 'Chưa có đánh giá nào — sản phẩm có đánh giá thật sẽ được Google hiện số sao.'
      tip = 'Mời khách đã mua để lại đánh giá, hoặc nhập đánh giá có ghi rõ nguồn.'
      break
    case 'previews:hidden':
      msg = `Có ${n} đánh giá nhưng trang sản phẩm chưa hiện chúng, nên Google không nhận số sao.`
      tip = 'Thêm section “Đánh giá sản phẩm” vào mẫu trang sản phẩm rồi Xuất bản.'
      break
    case 'previews:ok':
      msg = `${n} đánh giá thật đang hiện trên trang — Google có thể hiện số sao.`
      break
    case 'pcat:none':
      msg = 'Chưa thuộc danh mục nào — thêm vào danh mục để khách dễ tìm và Google hiểu cấu trúc cửa hàng.'
      tip = 'Gán sản phẩm vào một danh mục.'
      break
    case 'pcat:ok':
      msg = 'Đã thuộc danh mục.'
      break
    case 'pdup:dup':
      msg = `${n} sản phẩm có cùng tiêu đề trên Google.`
      tip = 'Đặt tiêu đề SEO riêng để phân biệt.'
      break
    case 'pdup:unique':
      msg = 'Tiêu đề không trùng sản phẩm nào khác.'
      break

    // ---- Danh mục
    case 'ctitle:long':
      msg = `Tiêu đề dài ${len} ký tự — sẽ bị cắt trên Google (khoảng ${max} ký tự).`
      tip = 'Đặt tên danh mục ngắn gọn hơn.'
      break
    case 'ctitle:ok':
      msg = `Tiêu đề tự tạo: tên danh mục – tên website (${len} ký tự).`
      break
    case 'cdesc:none':
      msg = 'Danh mục chưa có mô tả — nên có 1–2 câu giới thiệu để Google hiểu danh mục này bán gì.'
      tip = 'Thêm mô tả trong phần quản lý danh mục.'
      break
    case 'cdesc:short':
      msg = `Mô tả danh mục chỉ ${len} ký tự — hơi ngắn.`
      tip = 'Viết khoảng 60–160 ký tự.'
      break
    case 'cdesc:ok':
      msg = `Mô tả danh mục ${len} ký tự.`
      break
    case 'cprods:empty':
      msg = 'Danh mục chưa có sản phẩm nào — trang trống và không được đưa vào sơ đồ website.'
      tip = 'Thêm sản phẩm vào danh mục hoặc ẩn danh mục.'
      break
    case 'cprods:ok':
      msg = `Có ${n} sản phẩm.`
      break
    case 'cimage:none':
      msg = 'Danh mục chưa có ảnh đại diện — link chia sẻ sẽ dùng ảnh mặc định.'
      tip = 'Thêm ảnh trong phần quản lý danh mục.'
      break
    case 'cimage:ok':
      msg = 'Đã có ảnh đại diện.'
      break
    case 'cdup:dup':
      msg = `${n} danh mục có cùng tiêu đề.`
      tip = 'Đổi tên để phân biệt.'
      break
    case 'cdup:unique':
      msg = 'Tiêu đề không trùng danh mục nào khác.'
      break

    // ---- Kỹ thuật
    case 'published:no':
      msg = 'Website chưa được xuất bản — Google không thấy gì cả.'
      tip = 'Mở trình chỉnh sửa và bấm Xuất bản.'
      break
    case 'published:yes':
      msg = 'Website đã được xuất bản.'
      break
    case 'site_noindex:on':
      msg = 'Cả website đang bị ẩn khỏi Google — khách sẽ không tìm thấy cửa hàng khi tìm kiếm.'
      tip = 'Tắt tuỳ chọn này khi bạn sẵn sàng công khai.'
      break
    case 'site_noindex:off':
      msg = 'Website được phép xuất hiện trên Google.'
      break
    case 'domain:active':
      msg = `Đang dùng tên miền riêng ${domain} — tốt cho thương hiệu và thứ hạng.`
      break
    case 'domain:pending':
      msg = `Tên miền ${domain} chưa kết nối xong (đang chờ trỏ DNS) — Google vẫn thấy địa chỉ tạm của hệ thống.`
      tip = 'Mở phần Tên miền và làm theo hướng dẫn trỏ DNS.'
      break
    case 'domain:none':
      msg = 'Chưa có tên miền riêng — đang dùng địa chỉ mặc định của hệ thống.'
      tip = 'Tên miền riêng giúp xây thương hiệu và thứ hạng ổn định hơn. Kết nối trong phần Tên miền.'
      break
    case 'site_desc:none':
      msg = 'Chưa có mô tả mặc định cho cả website — trang nào thiếu mô tả sẽ không có gì để hiện.'
      tip = 'Viết 1–2 câu giới thiệu cửa hàng (khoảng 70–160 ký tự).'
      break
    case 'site_desc:ok':
      msg = `Đã có mô tả mặc định (${len} ký tự).`
      break
    case 'site_image:none':
      msg = 'Chưa có ảnh chia sẻ mặc định và chưa có logo — link gửi qua Facebook, Zalo sẽ không có ảnh.'
      tip = 'Chọn ảnh chia sẻ trong tab SEO của trình chỉnh sửa hoặc thêm logo.'
      break
    case 'site_image:ok':
      msg = 'Đã có ảnh chia sẻ mặc định hoặc logo.'
      break
    case 'sitemap:empty':
      msg = 'Sơ đồ website (sitemap) đang trống — Google không có trang nào để lập chỉ mục.'
      tip = 'Bỏ ẩn website / trang và thêm sản phẩm.'
      break
    case 'sitemap:ok':
      msg = `Sơ đồ website có ${n} đường dẫn, tự cập nhật khi bạn xuất bản.`
      break
    case 'links:broken': {
      const ex = Array.isArray(p.examples) ? (p.examples as string[]).join(', ') : ''
      msg = `${n} liên kết trong menu hoặc trang đang dẫn tới nơi không tồn tại: ${ex}`
      tip = 'Sửa hoặc xoá các liên kết này để khách không gặp trang lỗi.'
      break
    }
    case 'links:ok':
      msg = 'Mọi liên kết tới trang / danh mục trong menu và nội dung đều còn dùng được.'
      break
    case 'nav:few':
      msg = `Menu điều hướng chỉ có ${n} mục — nên có ít nhất 3 mục để khách và Google đi tới các trang chính.`
      tip = 'Thêm các mục: Sản phẩm, Giới thiệu, Liên hệ, Chính sách.'
      break
    case 'nav:ok':
      msg = `Menu điều hướng có ${n} mục.`
      break
    case 'policy:none':
      msg = 'Chưa có trang chính sách (đổi trả, vận chuyển, bảo mật...) — khách, Google và Facebook cần các trang này để tin cậy cửa hàng.'
      tip = 'Thêm trang từ mẫu có sẵn trong tab Trang của trình chỉnh sửa.'
      break
    case 'policy:ok':
      msg = `Có ${n} trang chính sách.`
      break
    case 'contact:none':
      msg = 'Chưa có số điện thoại, email hoặc địa chỉ — thông tin liên hệ giúp khách tin tưởng hơn.'
      tip = 'Điền thông tin liên hệ ở chân trang hoặc section Liên hệ.'
      break
    case 'contact:ok':
      msg = 'Đã có thông tin liên hệ.'
      break
    case 'schema:ok':
      msg = 'Dữ liệu có cấu trúc (JSON-LD) tự được thêm: tổ chức, sản phẩm, đường dẫn breadcrumb, câu hỏi thường gặp và số sao đánh giá thật.'
      break
    case 'https:ok':
      msg = 'Website phục vụ qua kết nối an toàn HTTPS.'
      break
    case 'robots:ok':
      msg = 'robots.txt và sơ đồ website tự tạo, không cần làm gì thêm.'
      break
    default:
      msg = label
  }
  return { label, msg, tip: c.status === 'pass' ? '' : tip }
}

// Tên ngắn của một vấn đề (cho danh sách "Nên sửa trước"); không có thì dùng tên mục kiểm tra
const ISSUE: Record<string, string> = {
  'title:long': 'Tiêu đề trang quá dài',
  'title:short': 'Tiêu đề trang quá ngắn',
  'title:home_default': 'Trang chủ chưa có tiêu đề riêng',
  'desc:none': 'Trang chưa có mô tả',
  'desc:site': 'Trang dùng mô tả chung của website',
  'desc:auto': 'Mô tả trang đang tự lấy từ nội dung',
  'desc:short': 'Mô tả trang quá ngắn',
  'desc:long': 'Mô tả trang quá dài',
  'dup_title:dup': 'Trang trùng tiêu đề',
  'dup_desc:dup': 'Trang trùng mô tả',
  'h1:none': 'Trang chưa có tiêu đề chính (H1)',
  'content:thin': 'Trang quá ít nội dung',
  'content:short': 'Trang nên có thêm nội dung',
  'alt:missing': 'Trang có ảnh chưa mô tả (alt)',
  'noindex:home': 'Trang chủ đang bị ẩn khỏi Google',
  'orphan:orphan': 'Trang chưa có liên kết dẫn tới',
  'ptitle:long': 'Sản phẩm có tiêu đề quá dài',
  'pdesc:none': 'Sản phẩm chưa có mô tả',
  'pdesc:short': 'Sản phẩm có mô tả quá ngắn',
  'pcontent:thin': 'Sản phẩm có mô tả quá ít chữ',
  'pcontent:short': 'Sản phẩm nên có mô tả dài hơn',
  'pimage:none': 'Sản phẩm chưa có ảnh',
  'pimage:one': 'Sản phẩm chỉ có 1 ảnh',
  'pprice:zero': 'Sản phẩm có giá bằng 0',
  'psku:missing': 'Sản phẩm chưa có mã SKU',
  'pstock:out': 'Sản phẩm đã hết hàng',
  'previews:hidden': 'Có đánh giá nhưng trang chưa hiện',
  'previews:none': 'Sản phẩm chưa có đánh giá',
  'pcat:none': 'Sản phẩm chưa thuộc danh mục',
  'pdup:dup': 'Sản phẩm trùng tiêu đề',
  'ctitle:long': 'Danh mục có tiêu đề quá dài',
  'cdesc:none': 'Danh mục chưa có mô tả',
  'cdesc:short': 'Danh mục có mô tả quá ngắn',
  'cprods:empty': 'Danh mục chưa có sản phẩm',
  'cimage:none': 'Danh mục chưa có ảnh',
  'cdup:dup': 'Danh mục trùng tiêu đề',
  'published:no': 'Website chưa được xuất bản',
  'site_noindex:on': 'Cả website đang bị ẩn khỏi Google',
  'domain:pending': 'Tên miền riêng chưa kết nối xong',
  'site_desc:none': 'Website chưa có mô tả mặc định',
  'site_image:none': 'Website chưa có ảnh chia sẻ',
  'sitemap:empty': 'Sơ đồ website đang trống',
  'links:broken': 'Có liên kết dẫn tới nơi không tồn tại',
  'nav:few': 'Menu điều hướng có quá ít mục'
}

export function issueTitle(c: AuditCheck): string {
  return ISSUE[`${c.id}:${c.v}`] || checkLabel(c.id)
}

// ---------------------------------------------------------------- Cách sửa

// Loại thao tác sửa nhanh cho một mục kiểm tra chưa đạt
export type FixKind = 'title' | 'desc' | 'editor' | 'products' | 'domain' | 'site_noindex' | 'page_noindex' | 'site_desc' | 'none'

export function fixKind(entityKind: AuditEntity['kind'] | 'site', c: AuditCheck): FixKind {
  if (c.status === 'pass') return 'none'
  switch (c.id) {
    case 'title':
    case 'dup_title':
    case 'ptitle':
    case 'pdup':
      return 'title'
    case 'desc':
    case 'dup_desc':
    case 'pdesc':
      return 'desc'
    case 'site_desc':
      return 'site_desc'
    case 'site_noindex':
      return 'site_noindex'
    case 'noindex':
      return c.v === 'home' ? 'page_noindex' : 'none'
    case 'domain':
      return 'domain'
    case 'pcontent':
    case 'pimage':
    case 'pprice':
    case 'psku':
    case 'pstock':
    case 'pcat':
    case 'cdesc':
    case 'cprods':
    case 'cimage':
    case 'cdup':
    case 'ctitle':
      return 'products'
    case 'previews':
    case 'h1':
    case 'content':
    case 'alt':
    case 'orphan':
    case 'published':
    case 'site_image':
    case 'links':
    case 'nav':
    case 'policy':
    case 'contact':
    case 'sitemap':
      return entityKind === 'product' ? 'products' : 'editor'
  }
  return 'none'
}

export const STATUS_RANK: Record<AuditStatus, number> = { error: 3, warn: 2, info: 1, pass: 0 }

export function statusLabel(s: AuditStatus): string {
  return s === 'error' ? 'Lỗi' : s === 'warn' ? 'Cảnh báo' : s === 'info' ? 'Gợi ý' : 'Đạt'
}

export function scoreColor(score: number): string {
  return score >= 90 ? 'text-emerald-600' : score >= 75 ? 'text-lime-600' : score >= 55 ? 'text-amber-600' : 'text-rose-600'
}

export function scoreBg(score: number): string {
  return score >= 90 ? 'bg-emerald-500' : score >= 75 ? 'bg-lime-500' : score >= 55 ? 'bg-amber-500' : 'bg-rose-500'
}

// ---------------------------------------------------------------- Xuất CSV

function csvCell(v: unknown): string {
  const s = String(v ?? '')
  return /[",\n\r]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
}

const KIND_LABEL = { site: 'Website', page: 'Trang', product: 'Sản phẩm', category: 'Danh mục' } as const

export function auditToCsv(rep: AuditReport): string {
  const rows: string[][] = [['Loại', 'Tên', 'Đường dẫn', 'Điểm', 'Mục kiểm tra', 'Mức', 'Kết quả', 'Cách sửa']]
  const addChecks = (kind: keyof typeof KIND_LABEL, name: string, path: string, score: number, checks: AuditCheck[]) => {
    for (const c of checks) {
      const t = checkText(c)
      rows.push([KIND_LABEL[kind], name, path, String(score), t.label, statusLabel(c.status), t.msg, t.tip])
    }
  }
  addChecks('site', rep.site_url, '/', rep.site.score, rep.site.checks)
  for (const e of rep.pages) addChecks('page', e.name, e.path, e.score, e.checks)
  for (const e of rep.products) addChecks('product', e.name, e.path, e.score, e.checks)
  for (const e of rep.categories) addChecks('category', e.name, e.path, e.score, e.checks)
  return '﻿' + rows.map((r) => r.map(csvCell).join(',')).join('\r\n')
}
