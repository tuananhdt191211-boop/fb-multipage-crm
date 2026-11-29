package models

import "time"

// ProductCategory là một danh mục sản phẩm của website (vd. "Giường ngủ", "Tủ quần áo"). Có trang riêng /c/<slug>.
// Danh mục là dữ liệu "sống" giống sản phẩm: sửa xong khách thấy ngay, không qua bản nháp / xuất bản.
type ProductCategory struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	StorefrontID uint      `gorm:"not null;uniqueIndex:idx_cat_site_slug,priority:1" json:"storefront_id"`
	UserID       uint      `gorm:"index;not null" json:"user_id"`
	Slug         string    `gorm:"size:80;not null;uniqueIndex:idx_cat_site_slug,priority:2" json:"slug"` // đường dẫn: /c/<slug>
	Name         string    `gorm:"size:160;not null" json:"name"`
	Description  string    `gorm:"type:text" json:"description"` // chữ thuần, hiện đầu trang danh mục
	ImageURL     string    `gorm:"type:text" json:"image_url"`
	Position     int       `gorm:"not null;default:0" json:"position"`
	IsActive     bool      `gorm:"not null" json:"is_active"` // ẩn = khách không mở được (không đặt default:true — GORM sẽ biến false thành true khi Create)
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// ProductCategoryLink gắn sản phẩm vào danh mục (một sản phẩm có thể ở nhiều danh mục).
type ProductCategoryLink struct {
	ProductID  uint `gorm:"primaryKey" json:"product_id"`
	CategoryID uint `gorm:"primaryKey;index" json:"category_id"`
}
