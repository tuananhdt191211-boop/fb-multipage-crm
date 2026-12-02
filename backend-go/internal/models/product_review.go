package models

import (
	"encoding/json"
	"time"

	"gorm.io/gorm"
)

// ReviewMedia là một ảnh / video đính kèm đánh giá (ảnh khách chụp, video trải nghiệm).
type ReviewMedia struct {
	Type   string `json:"type"`             // image | video | embed (YouTube / Vimeo / TikTok / Facebook / Instagram)
	URL    string `json:"url"`              // ảnh / file video / địa chỉ nhúng
	Poster string `json:"poster,omitempty"` // ảnh bìa của video
}

// ProductReview là một đánh giá sản phẩm: chủ shop tự thêm, nhập từ AliExpress / 1688 / Taobao / file CSV...
// Là dữ liệu "sống" như sản phẩm: sửa xong khách thấy ngay (không qua bản nháp / xuất bản).
type ProductReview struct {
	ID           uint   `gorm:"primaryKey" json:"id"`
	StorefrontID uint   `gorm:"not null;index:idx_review_site_prod,priority:1" json:"storefront_id"`
	ProductID    uint   `gorm:"not null;default:0;index:idx_review_site_prod,priority:2" json:"product_id"` // 0 = đánh giá chung của cửa hàng
	UserID       uint   `gorm:"index;not null" json:"user_id"`
	AuthorName   string `gorm:"size:120;not null" json:"author_name"`
	Country      string `gorm:"size:40" json:"country"`
	Rating       int    `gorm:"not null" json:"rating"` // 1–5
	Title        string `gorm:"size:160" json:"title"`
	Body         string `gorm:"type:text" json:"body"`
	Variant      string `gorm:"size:200" json:"variant"` // phân loại khách đã mua, vd. "Màu: Đen / Size: M"

	MediaJSON string        `gorm:"type:text" json:"-"`
	Media     []ReviewMedia `gorm:"-" json:"media"`

	// Nguồn: manual (khách của shop) | aliexpress | 1688 | taobao | shopee | other. SourceID dùng chống nhập trùng khi nhập lại.
	Source    string `gorm:"size:20;not null;default:'manual'" json:"source"`
	SourceID  string `gorm:"size:80" json:"source_id"`
	SourceURL string `gorm:"type:text" json:"source_url"`

	ReviewedAt time.Time `gorm:"index" json:"reviewed_at"`    // ngày đánh giá hiển thị cho khách
	IsVisible  bool      `gorm:"not null" json:"is_visible"`  // ẩn = khách không thấy (không đặt default:true — GORM sẽ biến false thành true khi Create)
	IsFeatured bool      `gorm:"not null" json:"is_featured"` // ghim lên đầu
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// AfterFind dựng Media từ MediaJSON.
func (r *ProductReview) AfterFind(_ *gorm.DB) error {
	r.Media = nil
	if r.MediaJSON != "" {
		_ = json.Unmarshal([]byte(r.MediaJSON), &r.Media)
	}
	if r.Media == nil {
		r.Media = []ReviewMedia{}
	}
	return nil
}
