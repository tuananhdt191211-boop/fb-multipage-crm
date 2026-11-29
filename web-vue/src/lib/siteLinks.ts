// Liên kết do chủ shop nhập trong cài đặt trang mua hàng (vd. nút ở trang cảm ơn) → đường dẫn thật khi khách xem.
// Hỗ trợ: #neo (về trang chủ rồi cuộn tới đúng phần), page:<trang>, category:<id>, đường dẫn tương đối, http(s) / mailto / tel.
import { CATEGORY_LINK_RE, categorySlugById } from './categories'
import { PAGE_LINK_RE } from './pages'
import { safeHref } from './safeUrl'
import { storePath } from './storeHost'

export function resolveSiteLink(siteSlug: string, raw: string | undefined, fallback = ''): string {
  const v = (raw || '').trim()
  if (!v) return fallback
  const pm = PAGE_LINK_RE.exec(v)
  if (pm) {
    const slug = pm[1]!.toLowerCase()
    return storePath(siteSlug, slug === 'home' ? '' : `/pages/${slug}`)
  }
  const cm = CATEGORY_LINK_RE.exec(v)
  if (cm) {
    const slug = categorySlugById(siteSlug, Number(cm[1]))
    return slug ? storePath(siteSlug, `/c/${slug}`) : fallback
  }
  if (v.length > 1 && v.startsWith('#')) return storePath(siteSlug, '') + v
  return safeHref(v, fallback)
}

// Liên kết ngoài (http(s) mở tab mới) hay trong cùng web (dùng router-link)
export function isExternalLink(href: string): boolean {
  return /^(https?:|mailto:|tel:)/i.test(href)
}
