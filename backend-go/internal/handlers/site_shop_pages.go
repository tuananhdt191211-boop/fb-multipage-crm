package handlers

// Trang mua hàng của website (giai đoạn 4): giỏ hàng (/cart), trang cảm ơn sau khi đặt hàng (/order/<mã>) và trang danh mục (/c/<đường-dẫn>).
// Bố cục cố định theo giao diện; chủ shop chỉnh vài ô ở tab "Mua hàng" của trình chỉnh sửa. Cài đặt đi theo bản nháp → xuất bản
// (storefronts.{draft,published}_shop_json) và các chữ trong đó được dịch như mọi chữ khác (giao diện coi chúng là "section giả").

import "encoding/json"

type ShopPages struct {
	Cart struct {
		Title       string `json:"title"`        // tiêu đề trang giỏ hàng (trống = "Giỏ hàng")
		Note        string `json:"note"`         // lời nhắn dưới tổng tiền (vd. chính sách đổi trả)
		HideRelated bool   `json:"hide_related"` // ẩn "Có thể bạn cũng thích"
	} `json:"cart"`
	Thanks struct {
		Title       string `json:"title"`     // trống = "Đặt hàng thành công!"
		Message     string `json:"message"`   // lời cảm ơn / hướng dẫn thêm
		CtaLabel    string `json:"cta_label"` // nút phụ, vd. "Nhắn Zalo cho shop"
		CtaLink     string `json:"cta_link"`
		HideRelated bool   `json:"hide_related"` // ẩn gợi ý sản phẩm
	} `json:"thanks"`
	Category struct {
		DefaultSort string `json:"default_sort"` // manual | newest | price_asc | price_desc
	} `json:"category"`
}

var shopSortModes = map[string]bool{"manual": true, "newest": true, "price_asc": true, "price_desc": true}

// sanitizeShopJSON: chuỗi JSON cài đặt đã lọc (rỗng / lỗi → mặc định). Link qua safeLink, chữ cắt gọn.
func sanitizeShopJSON(raw string) string {
	var s ShopPages
	if len(raw) <= 64*1024 {
		_ = json.Unmarshal([]byte(raw), &s)
	}
	s.Cart.Title = plainLine(s.Cart.Title, 80)
	s.Cart.Note = plainText(s.Cart.Note, 400)
	s.Thanks.Title = plainLine(s.Thanks.Title, 100)
	s.Thanks.Message = plainText(s.Thanks.Message, 800)
	s.Thanks.CtaLabel = plainLine(s.Thanks.CtaLabel, 40)
	s.Thanks.CtaLink = safeLink(s.Thanks.CtaLink)
	if s.Thanks.CtaLink == "" {
		s.Thanks.CtaLabel = "" // nút không có đích thì không hiện
	}
	if !shopSortModes[s.Category.DefaultSort] {
		s.Category.DefaultSort = "manual"
	}
	b, _ := json.Marshal(s)
	return string(b)
}
