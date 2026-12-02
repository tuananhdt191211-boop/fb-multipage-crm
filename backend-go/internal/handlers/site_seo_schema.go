package handlers

// Dữ liệu có cấu trúc (JSON-LD) cho Google: đường dẫn breadcrumb, câu hỏi thường gặp (FAQ), số sao đánh giá THẬT của sản phẩm,
// mạng xã hội + số điện thoại của cửa hàng. Chỉ tính toán dữ liệu thô ở đây (seoMeta); việc dựng JSON-LD nằm ở web/src/lib/seoTags.ts
// để Cloudflare Function và trình duyệt dùng chung.
//
// Nguyên tắc: chỉ đánh dấu những gì KHÁCH THẬT SỰ THẤY trên trang (quy định của Google về dữ liệu có cấu trúc):
//   - FAQ: chỉ câu hỏi trong section "Câu hỏi thường gặp" đang bật của chính trang đó;
//   - số sao: chỉ khi trang sản phẩm có section "Đánh giá sản phẩm" đang bật và hiển thị đánh giá của chính sản phẩm đó.

import (
	"strings"

	"fb-multipage-crm/internal/models"
)

type seoCrumb struct {
	Name string `json:"name"`
	Path string `json:"path"` // đường dẫn trong website: "/", "/pages/<trang>", "/c/<danh-mục>", "/p/<id>"
}

type seoFAQ struct {
	Q string `json:"q"`
	A string `json:"a"`
}

type seoRating struct {
	Value float64 `json:"value"`
	Count int     `json:"count"`
}

const homeCrumbName = "Trang chủ"

// faqOfBlocks gom câu hỏi / trả lời từ các section "Câu hỏi thường gặp" đang bật (tối đa 10 cặp, chữ thuần)
func faqOfBlocks(blocks []StorefrontBlock) []seoFAQ {
	var out []seoFAQ
	for _, b := range blocks {
		if !b.Enabled || b.Type != "faq" {
			continue
		}
		items, _ := b.Data["items"].([]interface{})
		for _, it := range items {
			m, ok := it.(map[string]interface{})
			if !ok || len(out) >= 10 {
				continue
			}
			q, _ := m["q"].(string)
			a, _ := m["a"].(string)
			q, a = oneLine(q, 200), oneLine(a, 600)
			if q != "" && a != "" {
				out = append(out, seoFAQ{Q: q, A: a})
			}
		}
	}
	return out
}

// storeContact: mạng xã hội (chỉ link https) + số điện thoại của cửa hàng, lấy từ chân trang dùng chung và section Liên hệ của trang chủ
func storeContact(sharedJSON, homeJSON string) (social []string, phone string) {
	seen := map[string]bool{}
	add := func(raw string) {
		u := strings.TrimSpace(raw)
		if strings.HasPrefix(strings.ToLower(u), "https://") && len(u) <= 300 && !seen[u] {
			seen[u] = true
			social = append(social, u)
		}
	}
	for _, b := range parseBlocks(sharedJSON) {
		if !b.Enabled || b.Type != "footer" {
			continue
		}
		if socials, ok := b.Data["socials"].(map[string]interface{}); ok {
			for _, k := range []string{"facebook_link", "instagram_link", "tiktok_link", "youtube_link", "zalo_link"} {
				if s, ok := socials[k].(string); ok {
					add(s)
				}
			}
		}
		if p, ok := b.Data["phone"].(string); ok && phone == "" {
			phone = oneLine(p, 30)
		}
	}
	for _, b := range parseBlocks(homeJSON) {
		if b.Enabled && b.Type == "contact" && phone == "" {
			if p, ok := b.Data["phone"].(string); ok {
				phone = oneLine(p, 30)
			}
		}
	}
	return social, phone
}

// productShowsReviews: trang sản phẩm này (mẫu đã xuất bản) có section Đánh giá đang hiện đánh giá của CHÍNH sản phẩm không
func (h *StorefrontHandler) productShowsReviews(sf *models.Storefront, p models.Product) bool {
	tpl := h.productTemplateFor(sf, p.PageTemplateID)
	if tpl == nil {
		return false
	}
	return reviewsBlockShows(parseBlocks(tpl.PublishedBlocksJSON), p.ID)
}

// reviewsBlockShows: trong các section của mẫu trang sản phẩm có section Đánh giá đang bật hiện đánh giá của sản phẩm productID không
func reviewsBlockShows(blocks []StorefrontBlock, productID uint) bool {
	for _, b := range blocks {
		if !b.Enabled || b.Type != "reviews" {
			continue
		}
		src, _ := b.Data["source"].(string)
		switch src {
		case "", "auto":
			return true // trang sản phẩm: tự hiện đánh giá của sản phẩm đang xem
		case "product":
			if id, ok := b.Data["product_id"].(float64); ok && uint(id) == productID {
				return true
			}
		}
	}
	return false
}

// firstCategoryOf: danh mục đang hiện đầu tiên của sản phẩm (cho breadcrumb Trang chủ › Danh mục › Sản phẩm)
func (h *StorefrontHandler) firstCategoryOf(siteID, productID uint) (models.ProductCategory, bool) {
	var cat models.ProductCategory
	n := h.DB.Table("product_categories").
		Joins("JOIN product_category_links l ON l.category_id = product_categories.id").
		Where("l.product_id = ? AND product_categories.storefront_id = ? AND product_categories.is_active = ?", productID, siteID, true).
		Order("product_categories.position ASC, product_categories.id ASC").Limit(1).Find(&cat).RowsAffected
	return cat, n > 0
}
