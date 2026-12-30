// Xuất dữ liệu ra Excel / Google Sheet và nhập sản phẩm từ bảng tính (docs/sheet-import-export.md)
import { api } from './api'

export interface SheetItem {
  line: number
  action: 'create' | 'update' | 'error'
  product_id: number
  name: string
  price: number
  stock: number
  sku: string
  image_url: string
  variants: number
  error: string
  notes: string[]
}

export interface SheetPreview {
  plan: { items: SheetItem[]; used_columns: string[]; unused_columns: string[]; new_categories: string[] }
  rows: string[][]
  sheets: string[]
  sheet: string
  truncated: boolean
  max_rows: number
}

export interface SheetImportResult {
  created: number
  updated: number
  skipped: number
  failed: SheetItem[]
}

export async function previewProductSheet(siteId: number | string, src: { file?: File | null; url?: string; sheet?: string }): Promise<SheetPreview> {
  const fd = new FormData()
  if (src.url) fd.append('url', src.url)
  else if (src.file) fd.append('file', src.file)
  if (src.sheet) fd.append('sheet', src.sheet)
  const { data } = await api.post<SheetPreview>(`/storefront/sites/${siteId}/products/sheet/preview`, fd, { headers: { 'Content-Type': 'multipart/form-data' }, timeout: 120000 })
  return data
}

export async function importProductSheet(siteId: number | string, rows: string[][], updateExisting: boolean, publishNew: boolean): Promise<SheetImportResult> {
  const { data } = await api.post<SheetImportResult>(`/storefront/sites/${siteId}/products/sheet/import`, { rows, update_existing: updateExisting, publish_new: publishNew }, { timeout: 180000 })
  return data
}

// ------------------------------------------------------------ Xuất

type Params = Record<string, string | number | undefined>

async function fetchXlsx(path: string, params?: Params): Promise<Blob> {
  try {
    const { data } = await api.get(path, { params, responseType: 'blob', timeout: 180000 })
    return data as Blob
  } catch (e: any) {
    // responseType blob: thông báo lỗi của máy chủ cũng nằm trong blob
    const body = e?.response?.data
    if (body instanceof Blob) {
      const msg = await body.text().then((t) => JSON.parse(t).error).catch(() => '')
      if (msg) throw new Error(msg)
    }
    throw new Error('Xuất file thất bại, vui lòng thử lại.')
  }
}

const datedName = (name: string) => {
  const d = new Date()
  return `${name} ${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

export async function downloadExcel(path: string, name: string, params?: Params) {
  const url = URL.createObjectURL(await fetchXlsx(path, params))
  const a = document.createElement('a')
  a.href = url
  a.download = `${datedName(name)}.xlsx`
  a.click() // không gắn vào trang: cú bấm giả này không được tính là "bấm ra ngoài" làm đóng menu
  setTimeout(() => URL.revokeObjectURL(url), 10000)
}

// ------------------------------------------------------------ Google Sheet
// Tạo Google Sheet ngay trong Drive của người dùng: trình duyệt xin quyền `drive.file` (chỉ thấy file do ứng dụng tạo), rồi tải thẳng file
// Excel lên Drive và nhờ Drive chuyển thành Sheet. Mã truy cập chỉ nằm trong trình duyệt, không gửi về máy chủ của mình.

const GIS_SRC = 'https://accounts.google.com/gsi/client'
let clientIdP: Promise<string> | null = null
let gisP: Promise<void> | null = null
let token = { value: '', expires: 0 }

function loadGis(): Promise<void> {
  if (!gisP) {
    gisP = new Promise<void>((resolve, reject) => {
      const s = document.createElement('script')
      s.src = GIS_SRC
      s.async = true
      s.onload = () => resolve()
      s.onerror = () => {
        gisP = null
        s.remove()
        reject(new Error('gis'))
      }
      document.head.appendChild(s)
    })
  }
  return gisP
}

/** Chuẩn bị trước khi bấm: cửa sổ đăng nhập Google phải mở ngay trong lúc bấm, chờ tải script thì trình duyệt sẽ chặn. */
export async function prepareGoogle(configPath: string): Promise<string> {
  if (!clientIdP) {
    clientIdP = api.get<{ google_client_id: string }>(configPath).then((r) => r.data.google_client_id || '').catch(() => {
      clientIdP = null
      return ''
    })
  }
  const id = await clientIdP
  if (!id) return ''
  return loadGis().then(() => id).catch(() => '')
}

function requestToken(clientId: string): Promise<string> {
  if (token.value && Date.now() < token.expires) return Promise.resolve(token.value)
  return new Promise((resolve, reject) => {
    const google = (window as any).google
    if (!google?.accounts?.oauth2) return reject(new Error('gis'))
    google.accounts.oauth2
      .initTokenClient({
        client_id: clientId,
        scope: 'https://www.googleapis.com/auth/drive.file',
        callback: (r: any) => {
          if (!r?.access_token) return reject(new Error('denied'))
          token = { value: r.access_token, expires: Date.now() + (Number(r.expires_in) || 0) * 1000 - 60000 }
          resolve(r.access_token)
        },
        error_callback: () => reject(new Error('denied'))
      })
      .requestAccessToken()
  })
}

/** Trả về link Google Sheet vừa tạo. */
export async function createGoogleSheet(clientId: string, path: string, name: string, params?: Params): Promise<string> {
  const access = await requestToken(clientId)
  const xlsx = await fetchXlsx(path, params)
  const form = new FormData()
  form.append('metadata', new Blob([JSON.stringify({ name: datedName(name), mimeType: 'application/vnd.google-apps.spreadsheet' })], { type: 'application/json' }))
  form.append('file', xlsx)
  const res = await fetch('https://www.googleapis.com/upload/drive/v3/files?uploadType=multipart&fields=id,webViewLink', { method: 'POST', headers: { Authorization: `Bearer ${access}` }, body: form })
  if (!res.ok) {
    if (res.status === 401) token = { value: '', expires: 0 }
    throw new Error('drive')
  }
  const out = await res.json()
  return out.webViewLink || `https://docs.google.com/spreadsheets/d/${out.id}/edit`
}
