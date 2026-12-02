package handlers

// Mẫu trang sản phẩm kéo thả (giai đoạn 3).
//
// Mẫu là một "trang" kind = product trong storefront_pages: có nội dung nháp / đã xuất bản, cài đặt landing (ẩn đầu / chân trang) như mọi trang,
// nhưng KHÔNG có địa chỉ riêng — mọi sản phẩm dùng mẫu đó hiển thị tại /p/<id>. Mẫu chứa các section riêng của trang sản phẩm
// (product_main = ảnh + thông tin + biến thể + nút mua, product_description, product_related) cùng mọi section thường (câu hỏi, đánh giá...).
//   - Website chưa có mẫu nào: trang sản phẩm dùng bố cục dựng sẵn (giữ nguyên như trước, không cần chuyển dữ liệu).
//   - Mẫu mặc định = mẫu đứng đầu (position nhỏ nhất) đã xuất bản; sản phẩm có thể chọn mẫu khác (products.page_template_id).
//   - Mẫu không bao giờ nằm trong danh sách trang công khai, sitemap, SEO /pages/<slug>.

import (
	"fb-multipage-crm/internal/models"

	"github.com/gin-gonic/gin"
)

const maxProductTemplates = 5

// Các loại trang có địa chỉ riêng /pages/<slug> (mẫu sản phẩm thì không)
var routablePageKinds = []string{models.PageKindPage, models.PageKindPolicy}

func isProductKind(kind string) bool { return kind == models.PageKindProduct }

// countPages đếm số trang cùng nhóm (mẫu sản phẩm và trang thường có giới hạn riêng)
func countPages(pages []models.StorefrontPage, product bool) int {
	n := 0
	for _, p := range pages {
		if isProductKind(p.Kind) == product {
			n++
		}
	}
	return n
}

func productMain(over map[string]interface{}) StorefrontBlock {
	d := map[string]interface{}{
		"layout": "gallery_left", "gallery_style": "thumbs_bottom", "gallery_ratio": "square", "gallery_zoom": true, "gallery_sticky": true,
		"show_breadcrumb": true, "show_badge": true, "show_summary": false, "show_description": false,
		"show_sku": true, "show_stock": true, "show_quantity": true, "show_buy_now": true,
		"option_style": "buttons", "color_swatches": true, "trust_mode": "default", "sticky_mobile": false,
	}
	for k, v := range over {
		d[k] = v
	}
	return blk(newBlockID("product_main"), "product_main", d)
}

func productDescription(over map[string]interface{}) StorefrontBlock {
	d := map[string]interface{}{"heading": "", "layout": "plain"}
	for k, v := range over {
		d[k] = v
	}
	return blk(newBlockID("product_description"), "product_description", d)
}

// productReviews: section đánh giá thật của sản phẩm — khách chỉ thấy khi sản phẩm có ít nhất một đánh giá đang hiện
func productReviews() StorefrontBlock {
	return blk(newBlockID("reviews"), "reviews", map[string]interface{}{
		"heading": "", "source": "auto", "product_id": 0, "layout": "list", "per_page": 6, "sort": "featured",
		"show_summary": true, "show_filters": true, "show_media": true, "show_variant": true, "show_source": true, "show_product": true,
	})
}

func productRelated() StorefrontBlock {
	return blk(newBlockID("product_related"), "product_related", map[string]interface{}{"heading": "", "count": 4})
}

func init() {
	pageTemplates["product-default"] = pageTemplate{
		Key: "product-default", Title: "Mẫu sản phẩm", Slug: "mau-san-pham", Kind: models.PageKindProduct, Order: 30,
		Desc: "Ảnh + thông tin + biến thể + nút mua, mô tả, đánh giá của khách (tự ẩn khi chưa có) và sản phẩm liên quan.",
		Blocks: func(string) []StorefrontBlock {
			return []StorefrontBlock{productMain(nil), productDescription(nil), productReviews(), productRelated()}
		},
	}
	pageTemplates["product-landing"] = pageTemplate{
		Key: "product-landing", Title: "Mẫu sản phẩm bán hàng dài", Slug: "mau-san-pham-ban-hang", Kind: models.PageKindProduct, Order: 31,
		Desc: "Trang bán hàng một sản phẩm: ảnh xếp dọc, lợi ích, đánh giá, hỏi đáp, thanh mua cố định trên điện thoại.",
		Blocks: func(string) []StorefrontBlock {
			return []StorefrontBlock{
				productMain(map[string]interface{}{"gallery_style": "stack", "show_summary": true, "sticky_mobile": true}),
				blk(newBlockID("icon_strip"), "icon_strip", map[string]interface{}{
					"items": []map[string]string{
						{"icon": "truck", "title": "Giao hàng nhanh", "text": "Toàn quốc 2–4 ngày"},
						{"icon": "refresh", "title": "Đổi trả dễ dàng", "text": "Trong 7 ngày nếu lỗi"},
						{"icon": "shield", "title": "Chính hãng", "text": "Kiểm tra hàng trước khi thanh toán"},
					},
				}),
				productDescription(map[string]interface{}{"layout": "plain"}),
				blk(newBlockID("testimonials"), "testimonials", map[string]interface{}{
					"heading": "Khách hàng nói gì", "layout": "grid",
					"items": []map[string]string{
						{"name": "Chị Lan", "quote": "Sản phẩm đúng như mô tả, dùng rất ưng ý. Sẽ ủng hộ tiếp!"},
						{"name": "Anh Minh", "quote": "Giao hàng nhanh, đóng gói cẩn thận."},
						{"name": "Chị Hương", "quote": "Chất lượng tốt so với giá tiền."},
					},
				}),
				blk(newBlockID("faq"), "faq", map[string]interface{}{
					"heading": "Câu hỏi thường gặp",
					"items": []map[string]string{
						{"q": "Tôi có được kiểm tra hàng trước khi thanh toán không?", "a": "Có. Bạn được kiểm tra hàng khi nhận và chỉ thanh toán khi hài lòng."},
						{"q": "Bao lâu thì nhận được hàng?", "a": "Nội thành 1–2 ngày, các tỉnh khác 2–4 ngày làm việc."},
						{"q": "Đổi trả như thế nào?", "a": "Liên hệ cửa hàng trong 7 ngày kể từ khi nhận hàng nếu sản phẩm lỗi hoặc giao sai."},
					},
				}),
				productRelated(),
			}
		},
	}
}

// productTemplateFor: mẫu áp cho một sản phẩm — mẫu sản phẩm đó chọn (nếu còn và đã xuất bản), không thì mẫu mặc định (đứng đầu), không có thì nil
func (h *StorefrontHandler) productTemplateFor(sf *models.Storefront, templateID uint) *models.StorefrontPage {
	var pages []models.StorefrontPage
	h.DB.Where("storefront_id = ? AND kind = ? AND published_visible = ?", sf.ID, models.PageKindProduct, true).
		Order("position ASC, id ASC").Find(&pages)
	if len(pages) == 0 {
		return nil
	}
	for i := range pages {
		if templateID != 0 && pages[i].ID == templateID {
			return &pages[i]
		}
	}
	return &pages[0]
}

// validTemplateID: id mẫu hợp lệ của website (kind product), không thì 0 (= mẫu mặc định)
func (h *StorefrontHandler) validTemplateID(sf *models.Storefront, id uint) uint {
	if id == 0 {
		return 0
	}
	var n int64
	h.DB.Model(&models.StorefrontPage{}).Where("id = ? AND storefront_id = ? AND kind = ?", id, sf.ID, models.PageKindProduct).Count(&n)
	if n == 0 {
		return 0
	}
	return id
}

// ProductTemplateInfo cho giao diện: trả mẫu đã xuất bản kèm sản phẩm (dùng trong GetPublicProduct)
func templateOut(p *models.StorefrontPage) gin.H {
	if p == nil {
		return nil
	}
	return gin.H{"id": p.ID, "blocks_json": p.PublishedBlocksJSON, "settings_json": p.PublishedSettingsJSON}
}
