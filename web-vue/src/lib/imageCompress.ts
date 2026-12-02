// Thu nhỏ & nén ảnh ngay trên trình duyệt trước khi tải lên (giữ nguyên GIF để không mất chuyển động)
export interface PreparedImage {
  file: File
  width: number
  height: number
}

const MAX_SIDE = 1920

function loadImage(file: File): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    const url = URL.createObjectURL(file)
    const img = new Image()
    img.onload = () => {
      URL.revokeObjectURL(url)
      resolve(img)
    }
    img.onerror = () => {
      URL.revokeObjectURL(url)
      reject(new Error('Không đọc được ảnh'))
    }
    img.src = url
  })
}

// Ảnh minh chứng thanh toán của khách (ảnh chụp màn hình chuyển tiền, ảnh check): luôn mã hoá lại thành JPEG nhẹ
// (máy chủ nhận tối đa 2MB). Vẽ lại qua canvas cũng xoá dữ liệu EXIF của ảnh chụp (vị trí GPS, kiểu máy).
// Ném Error('not-image') nếu trình duyệt không đọc được file (vd. HEIC trên Chrome), Error('too-big') nếu vẫn quá nặng.
const PROOF_MAX_BYTES = 1_900_000
const PROOF_ATTEMPTS = [
  { side: 1600, q: 0.85 },
  { side: 1600, q: 0.7 },
  { side: 1200, q: 0.7 },
  { side: 900, q: 0.6 }
]

export async function prepareProofImage(file: File): Promise<File> {
  if (!file.type.startsWith('image/') || file.type === 'image/svg+xml') throw new Error('not-image')
  let img: HTMLImageElement
  try {
    img = await loadImage(file)
  } catch {
    throw new Error('not-image')
  }
  for (const a of PROOF_ATTEMPTS) {
    const scale = Math.min(1, a.side / Math.max(img.naturalWidth, img.naturalHeight))
    const canvas = document.createElement('canvas')
    canvas.width = Math.max(1, Math.round(img.naturalWidth * scale))
    canvas.height = Math.max(1, Math.round(img.naturalHeight * scale))
    const ctx = canvas.getContext('2d')
    if (!ctx) throw new Error('not-image')
    ctx.fillStyle = '#fff' // JPEG không có nền trong suốt: ảnh PNG trong suốt sẽ bị đen nếu không tô nền trắng
    ctx.fillRect(0, 0, canvas.width, canvas.height)
    ctx.drawImage(img, 0, 0, canvas.width, canvas.height)
    const blob: Blob | null = await new Promise((r) => canvas.toBlob(r, 'image/jpeg', a.q))
    if (blob && blob.size <= PROOF_MAX_BYTES) return new File([blob], 'proof.jpg', { type: 'image/jpeg' })
  }
  throw new Error('too-big')
}

export async function prepareImage(file: File): Promise<PreparedImage> {
  if (!file.type.startsWith('image/') || file.type === 'image/svg+xml') {
    throw new Error('Chỉ nhận ảnh JPG, PNG, GIF hoặc WEBP')
  }
  const img = await loadImage(file)
  let { naturalWidth: w, naturalHeight: h } = img

  if (file.type === 'image/gif') return { file, width: w, height: h }

  const scale = Math.min(1, MAX_SIDE / Math.max(w, h))
  // Ảnh nhỏ và nhẹ thì giữ nguyên
  if (scale === 1 && file.size < 400 * 1024) return { file, width: w, height: h }

  w = Math.round(w * scale)
  h = Math.round(h * scale)
  const canvas = document.createElement('canvas')
  canvas.width = w
  canvas.height = h
  const ctx = canvas.getContext('2d')
  if (!ctx) return { file, width: img.naturalWidth, height: img.naturalHeight }
  ctx.drawImage(img, 0, 0, w, h)

  const blob: Blob | null = await new Promise((r) => canvas.toBlob(r, 'image/webp', 0.85))
  if (!blob || blob.size >= file.size) return { file, width: img.naturalWidth, height: img.naturalHeight }

  const name = file.name.replace(/\.[^.]+$/, '') + '.webp'
  return { file: new File([blob], name, { type: 'image/webp' }), width: w, height: h }
}
