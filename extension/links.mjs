export function destination(kind, input) {
  try {
    const url = new URL(input)
    if (url.protocol !== 'https:' || url.username || url.password || url.port) return ''
    const fb = ['facebook.com','www.facebook.com','m.facebook.com'].includes(url.hostname)
    const messenger = ['messenger.com','www.messenger.com'].includes(url.hostname)
    const path = url.pathname
    if (kind === 'page' && url.hostname === 'business.facebook.com' && path === '/latest/inbox/all') {
      const page = url.searchParams.get('asset_id')
      const user = url.searchParams.get('selected_item_id')
      if (/^\d+$/.test(page || '') && /^\d+$/.test(user || ''))
        return 'https://business.facebook.com/latest/inbox/all?asset_id=' + page + '&selected_item_id=' + user
    }
    if (kind === 'personal' && ((fb && /^\/messages\/(e2ee\/)?t\/[\w.-]+\/?$/.test(path))
      || (messenger && /^\/(e2ee\/)?t\/[\w.-]+\/?$/.test(path)))) return url.origin + path
    if (kind === 'group' && fb && /^\/groups\/[\w.-]+\/?$/.test(path))
      return 'https://www.facebook.com/groups/' + path.split('/')[2] + '/'
  } catch { /* Incomplete input */ }
  return ''
}

export function windowHint(time, now = Date.now()) {
  const age = now - Date.parse(time)
  if (!Number.isFinite(age) || age < 0) return 'Chưa rõ thời điểm khách nhắn. Hãy kiểm tra hội thoại.'
  if (age < 86400000) return 'Khách nhắn trong vòng 24 giờ theo dữ liệu đã tải.'
  if (age < 604800000) return 'Đã qua 24 giờ. Chỉ hỗ trợ thủ công khi đủ điều kiện. Không dùng thẻ hỗ trợ để tiếp thị.'
  return 'Từ 7 ngày trở lên. Kiểm tra quyền liên hệ và sự đồng ý của khách trước khi tiếp tục.'
}
