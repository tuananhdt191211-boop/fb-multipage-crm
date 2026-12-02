// Thư viện theme mặc định: mỗi theme là một "bộ giao diện" hoàn chỉnh — màu chủ đạo + font + độ đậm tiêu đề +
// tông xám (nền / viền / chữ phụ) + bo góc + màu nền trang. Bấm một lần là cả website đổi phong cách.
// Theme CHỈ đổi giao diện (CSS + màu chủ đạo), không đụng tới nội dung các section nên áp dụng / đổi lại bất cứ lúc nào.
// Màu chủ đạo đã chọn để chữ trắng trên nút đạt tương phản ≥ 4.5:1.
import type { SiteTheme } from '../types/store'

export interface ThemeDef {
  id: string // khớp SiteTheme.preset; chỉ chữ thường, số, gạch ngang (backend lọc theo ^[a-z0-9-]{1,30}$)
  name: string
  desc: string
  primary: string
  theme: SiteTheme
}

const t = (id: string, theme: Omit<SiteTheme, 'preset'>): SiteTheme => ({ preset: id, ...theme })

export const THEME_LIBRARY: ThemeDef[] = [
  {
    id: 'default',
    name: 'Mặc định',
    desc: 'Sạch sẽ, xanh lá, phù hợp mọi ngành',
    primary: '#059669',
    theme: t('default', {})
  },
  {
    id: 'minimal',
    name: 'Tối giản',
    desc: 'Đen trắng, vuông vức, tập trung vào sản phẩm',
    primary: '#18181b',
    theme: t('minimal', {
      heading_font: 'Inter',
      body_font: 'Inter',
      neutral: 'zinc',
      radius: 'sharp',
      bg: '#ffffff',
      tags: { h1: { weight: '700', ls: -0.5 }, h2: { weight: '700', ls: -0.3 } }
    })
  },
  {
    id: 'luxe',
    name: 'Sang trọng',
    desc: 'Chữ có chân, vàng đồng, nền kem ấm',
    primary: '#8a6a2f',
    theme: t('luxe', {
      heading_font: 'Playfair Display',
      body_font: 'Lora',
      neutral: 'stone',
      radius: 'slight',
      bg: '#faf8f4',
      tags: { h1: { weight: '600', ls: 0.3 }, h2: { weight: '600', ls: 0.3 } }
    })
  },
  {
    id: 'beauty',
    name: 'Mỹ phẩm',
    desc: 'Hồng phấn nhẹ nhàng, bo tròn, thanh lịch',
    primary: '#b4577a',
    theme: t('beauty', {
      heading_font: 'Cormorant Garamond',
      body_font: 'Be Vietnam Pro',
      neutral: 'rose',
      radius: 'round',
      bg: '#fffafb',
      tags: { h1: { weight: '600', ls: 0.5 }, h2: { weight: '600', ls: 0.5 } }
    })
  },
  {
    id: 'fashion',
    name: 'Thời trang',
    desc: 'Tiêu đề in hoa giãn chữ, đen sắc nét',
    primary: '#18181b',
    theme: t('fashion', {
      heading_font: 'Montserrat',
      body_font: 'Inter',
      neutral: 'zinc',
      radius: 'sharp',
      bg: '#ffffff',
      tags: { h1: { weight: '700', ls: 1.5, upper: true }, h2: { weight: '700', ls: 1, upper: true } }
    })
  },
  {
    id: 'organic',
    name: 'Tự nhiên',
    desc: 'Xanh lá dịu, bo tròn, hợp thực phẩm sạch, thảo dược',
    primary: '#4a7c3f',
    theme: t('organic', {
      heading_font: 'Lora',
      body_font: 'Nunito',
      neutral: 'sage',
      radius: 'round',
      bg: '#f9fbf7',
      tags: { h1: { weight: '700' }, h2: { weight: '700' } }
    })
  },
  {
    id: 'tech',
    name: 'Công nghệ',
    desc: 'Xanh dương hiện đại, hơi bo, gọn gàng',
    primary: '#2563eb',
    theme: t('tech', {
      heading_font: 'Lexend',
      body_font: 'Inter',
      neutral: 'ocean',
      radius: 'slight',
      bg: '#ffffff',
      tags: { h1: { weight: '700', ls: -0.5 }, h2: { weight: '600', ls: -0.3 } }
    })
  },
  {
    id: 'cafe',
    name: 'Ấm cúng',
    desc: 'Nâu cà phê, nền kem, hợp quán ăn, bánh, đồ thủ công',
    primary: '#a4531f',
    theme: t('cafe', {
      heading_font: 'Playfair Display',
      body_font: 'Mulish',
      neutral: 'sand',
      radius: 'round',
      bg: '#fbf6ee',
      tags: { h1: { weight: '700' }, h2: { weight: '700' } }
    })
  },
  {
    id: 'kids',
    name: 'Mẹ và bé',
    desc: 'Hồng ngọt ngào, chữ tròn vui mắt, bo tròn nhiều',
    primary: '#c2437a',
    theme: t('kids', {
      heading_font: 'Quicksand',
      body_font: 'Nunito',
      neutral: 'rose',
      radius: 'round',
      bg: '#fff8fb',
      tags: { h1: { weight: '700' }, h2: { weight: '700' } }
    })
  },
  {
    id: 'sport',
    name: 'Thể thao',
    desc: 'Đỏ cam mạnh mẽ, chữ in hoa dày, vuông vức',
    primary: '#d9381e',
    theme: t('sport', {
      heading_font: 'Oswald',
      body_font: 'Roboto',
      neutral: 'zinc',
      radius: 'sharp',
      bg: '#ffffff',
      tags: { h1: { weight: '700', upper: true, ls: 0.5 }, h2: { weight: '600', upper: true, ls: 0.5 } }
    })
  },
  {
    id: 'health',
    name: 'Sức khoẻ',
    desc: 'Xanh ngọc tin cậy, sạch sẽ, hợp y tế và dược phẩm',
    primary: '#0f766e',
    theme: t('health', {
      heading_font: 'Be Vietnam Pro',
      body_font: 'Be Vietnam Pro',
      neutral: 'ocean',
      radius: 'round',
      bg: '#f6fafc',
      tags: { h1: { weight: '800' }, h2: { weight: '700' } }
    })
  }
]

export function themeDef(id?: string): ThemeDef | undefined {
  return THEME_LIBRARY.find((d) => d.id === id)
}

// Theme mẫu đang dùng: theo mã đã lưu; theme trống (website mới) coi như "Mặc định"
export function activeThemeId(theme: SiteTheme | null | undefined): string {
  if (!theme || !Object.keys(theme).length) return 'default'
  return theme.preset && themeDef(theme.preset) ? theme.preset : ''
}
