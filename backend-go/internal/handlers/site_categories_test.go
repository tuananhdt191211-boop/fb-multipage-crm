package handlers

// Test giai đoạn 4: danh mục sản phẩm, cài đặt trang mua hàng (giỏ hàng / cảm ơn / danh mục), SEO + sitemap của trang danh mục.
//   TEST_DATABASE_URL=postgres://fbcrm:fbcrm_secret_password@localhost:5432/fbcrm_test?sslmode=disable go test ./internal/handlers -run 'Categor|ShopPages' -v

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"fb-multipage-crm/internal/models"
)

func newCategoryEnv(t *testing.T) *productEnv {
	t.Helper()
	e := newProductEnv(t)
	e.db.Exec("TRUNCATE product_categories, product_category_links RESTART IDENTITY CASCADE")
	adm := e.r.Group("/api/v1/storefront", func(c *gin.Context) { c.Set("user_id", uint(7)) })
	adm.GET("/sites/:id/categories", e.h.ListCategories)
	adm.POST("/sites/:id/categories", e.h.CreateCategory)
	adm.PUT("/sites/:id/categories/order", e.h.ReorderCategories)
	adm.PATCH("/sites/:id/categories/:cid", e.h.UpdateCategory)
	adm.DELETE("/sites/:id/categories/:cid", e.h.DeleteCategory)
	adm.PUT("/sites/:id/categories/:cid/products", e.h.SetCategoryProducts)
	adm.PUT("/sites/:id/products/:pid/categories", e.h.SetProductCategories)
	adm.PUT("/sites/:id/draft", e.h.SaveSiteDraft)
	adm.POST("/sites/:id/publish", e.h.PublishSite)
	adm.DELETE("/sites/:id", e.h.DeleteSite)
	e.r.GET("/api/v1/storefront/public/seo", e.h.GetPublicSEO)
	e.r.GET("/api/v1/storefront/public/sitemap.xml", e.h.GetPublicSitemap)
	return e
}

func (e *productEnv) prod(name string, active bool) uint {
	p := models.Product{StorefrontID: e.sf.ID, UserID: e.uid, Name: name, Price: 100000, Stock: -1, IsActive: active}
	if err := e.db.Create(&p).Error; err != nil {
		panic(err)
	}
	if !active { // bool có default ở DB có thể biến false thành true khi Create
		e.db.Model(&p).Update("is_active", false)
	}
	return p.ID
}

func (e *productEnv) site(id uint) string { return fmt.Sprintf("/api/v1/storefront/sites/%d", id) }

func catID(out map[string]any) uint {
	c, _ := out["category"].(map[string]any)
	f, _ := c["id"].(float64)
	return uint(f)
}

func TestCategoryCRUDAndSlugs(t *testing.T) {
	e := newCategoryEnv(t)
	base := e.site(e.sf.ID) + "/categories"

	w, out := e.do("POST", base, map[string]any{"name": "  Giường  ngủ "})
	if w.Code != http.StatusCreated {
		t.Fatalf("tạo: %d %v", w.Code, out)
	}
	c1 := out["category"].(map[string]any)
	if c1["slug"] != "giuong-ngu" || c1["name"] != "Giường ngủ" || c1["is_active"] != true {
		t.Fatalf("slug / tên / hiển thị: %v", c1)
	}
	// Trùng tên → đường dẫn tự thêm số, không lỗi
	w, out = e.do("POST", base, map[string]any{"name": "Giường ngủ", "is_active": false})
	if w.Code != http.StatusCreated || out["category"].(map[string]any)["slug"] != "giuong-ngu-2" || out["category"].(map[string]any)["is_active"] != false {
		t.Fatalf("trùng tên: %d %v", w.Code, out)
	}
	// Tên toàn ký tự lạ → đường dẫn mặc định
	w, out = e.do("POST", base, map[string]any{"name": "床"})
	if w.Code != http.StatusCreated || !strings.HasPrefix(out["category"].(map[string]any)["slug"].(string), "danh-muc") {
		t.Fatalf("tên không có chữ Latinh: %d %v", w.Code, out)
	}
	for body, want := range map[string]int{
		`{"name":""}`:                             400,
		`{"name":"x","slug":"Bad Slug"}`:          400,
		`{"name":"x","slug":"giuong-ngu"}`:        409,
		`{"name":"x","image_url":"javascript:1"}`: 201, // ảnh không an toàn bị bỏ chứ không báo lỗi
	} {
		var b map[string]any
		_ = json.Unmarshal([]byte(body), &b)
		if w, _ := e.do("POST", base, b); w.Code != want {
			t.Errorf("POST %s = %d, want %d", body, w.Code, want)
		}
	}
	var cat models.ProductCategory
	e.db.Where("name = ? AND image_url = ?", "x", "").First(&cat)
	if cat.ID == 0 {
		t.Fatal("ảnh javascript: phải bị lọc")
	}

	// Sửa: tên, mô tả (bỏ thẻ), đường dẫn; đường dẫn trùng bị từ chối
	id1 := uint(c1["id"].(float64))
	w, out = e.do("PATCH", fmt.Sprintf("%s/%d", base, id1), map[string]any{"description": "<b>Nội thất</b>\r\nphòng ngủ", "slug": "giuong"})
	if w.Code != 200 || out["category"].(map[string]any)["slug"] != "giuong" {
		t.Fatalf("sửa: %d %v", w.Code, out)
	}
	var back models.ProductCategory
	e.db.First(&back, id1)
	if strings.Contains(back.Description, "\r") || back.Description == "" {
		t.Fatalf("mô tả: %q", back.Description)
	}
	if w, _ := e.do("PATCH", fmt.Sprintf("%s/%d", base, id1), map[string]any{"slug": "giuong-ngu-2"}); w.Code != 409 {
		t.Fatalf("đường dẫn trùng khi sửa: %d", w.Code)
	}
	// Đổi cùng đường dẫn của chính nó thì được
	if w, _ := e.do("PATCH", fmt.Sprintf("%s/%d", base, id1), map[string]any{"slug": "giuong"}); w.Code != 200 {
		t.Fatalf("giữ nguyên đường dẫn: %d", w.Code)
	}

	// Xếp thứ tự + danh sách
	_, list := e.do("GET", base, nil)
	cats := list["categories"].([]any)
	var ids []uint
	for i := len(cats) - 1; i >= 0; i-- {
		ids = append(ids, uint(cats[i].(map[string]any)["id"].(float64)))
	}
	if w, _ := e.do("PUT", base+"/order", map[string]any{"ids": ids}); w.Code != 200 {
		t.Fatalf("xếp thứ tự: %d", w.Code)
	}
	_, list = e.do("GET", base, nil)
	if uint(list["categories"].([]any)[0].(map[string]any)["id"].(float64)) != ids[0] {
		t.Fatalf("thứ tự không đổi: %v", list)
	}

	// Xoá
	if w, _ := e.do("DELETE", fmt.Sprintf("%s/%d", base, id1), nil); w.Code != 200 {
		t.Fatalf("xoá: %d", w.Code)
	}
	if w, _ := e.do("DELETE", fmt.Sprintf("%s/%d", base, id1), nil); w.Code != 404 {
		t.Fatalf("xoá lần hai: %d", w.Code)
	}
}

func TestCategoryOwnership(t *testing.T) {
	e := newCategoryEnv(t)
	other := models.Storefront{UserID: 99, Slug: "other-shop", SiteTitle: "Shop khác", IsPublished: true}
	e.db.Create(&other)
	oc := models.ProductCategory{StorefrontID: other.ID, UserID: 99, Slug: "bi-mat", Name: "Bí mật", IsActive: true}
	e.db.Create(&oc)
	op := models.Product{StorefrontID: other.ID, UserID: 99, Name: "SP của người khác", IsActive: true}
	e.db.Create(&op)
	mine := e.prod("SP của tôi", true)

	if w, _ := e.do("GET", e.site(other.ID)+"/categories", nil); w.Code != 404 {
		t.Fatalf("xem danh mục của website người khác: %d", w.Code)
	}
	if w, _ := e.do("POST", e.site(other.ID)+"/categories", map[string]any{"name": "Xâm nhập"}); w.Code != 404 {
		t.Fatalf("tạo danh mục ở website người khác: %d", w.Code)
	}
	if w, _ := e.do("PATCH", fmt.Sprintf("%s/categories/%d", e.site(e.sf.ID), oc.ID), map[string]any{"name": "Chiếm"}); w.Code != 404 {
		t.Fatalf("sửa danh mục của người khác qua website của mình: %d", w.Code)
	}
	if w, _ := e.do("DELETE", fmt.Sprintf("%s/categories/%d", e.site(e.sf.ID), oc.ID), nil); w.Code != 404 {
		t.Fatalf("xoá danh mục của người khác: %d", w.Code)
	}
	// Không gắn được sản phẩm / danh mục của website khác
	mc := e.mustCategory("Của tôi")
	if w, _ := e.do("PUT", fmt.Sprintf("%s/categories/%d/products", e.site(e.sf.ID), mc), map[string]any{"product_ids": []uint{mine, op.ID}}); w.Code != 400 {
		t.Fatalf("gắn sản phẩm của người khác: %d", w.Code)
	}
	if w, _ := e.do("PUT", fmt.Sprintf("%s/products/%d/categories", e.site(e.sf.ID), mine), map[string]any{"category_ids": []uint{mc, oc.ID}}); w.Code != 400 {
		t.Fatalf("gắn danh mục của người khác: %d", w.Code)
	}
	var n int64
	e.db.Model(&models.ProductCategoryLink{}).Count(&n)
	if n != 0 {
		t.Fatalf("không được ghi liên kết nào khi bị từ chối, có %d", n)
	}
	if w, _ := e.do("PUT", fmt.Sprintf("%s/products/%d/categories", e.site(e.sf.ID), op.ID), map[string]any{"category_ids": []uint{mc}}); w.Code != 404 {
		t.Fatalf("gắn danh mục cho sản phẩm của người khác: %d", w.Code)
	}
}

func (e *productEnv) mustCategory(name string) uint {
	_, out := e.do("POST", e.site(e.sf.ID)+"/categories", map[string]any{"name": name})
	return catID(out)
}

func TestCategoryPublicPayloadSEOAndSitemap(t *testing.T) {
	e := newCategoryEnv(t)
	a, b, hidden := e.prod("Giường A", true), e.prod("Giường B", true), e.prod("Giường đã ẩn", false)
	bed := e.mustCategory("Giường ngủ")
	closet := e.mustCategory("Tủ quần áo")
	secret := e.mustCategory("Nội bộ")
	e.do("PATCH", fmt.Sprintf("%s/categories/%d", e.site(e.sf.ID), bed), map[string]any{"description": "Giường gỗ sồi, bảo hành 5 năm, giao lắp tận nơi trên toàn quốc."})
	e.do("PATCH", fmt.Sprintf("%s/categories/%d", e.site(e.sf.ID), secret), map[string]any{"is_active": false})

	// Gắn từ hai phía; thay toàn bộ
	if w, _ := e.do("PUT", fmt.Sprintf("%s/categories/%d/products", e.site(e.sf.ID), bed), map[string]any{"product_ids": []uint{a, b, hidden, a}}); w.Code != 200 {
		t.Fatalf("gắn sản phẩm: %d", w.Code)
	}
	if w, _ := e.do("PUT", fmt.Sprintf("%s/products/%d/categories", e.site(e.sf.ID), a), map[string]any{"category_ids": []uint{bed, closet, secret}}); w.Code != 200 {
		t.Fatalf("gắn danh mục: %d", w.Code)
	}
	_, list := e.do("GET", e.site(e.sf.ID)+"/categories", nil)
	for _, c := range list["categories"].([]any) {
		m := c.(map[string]any)
		if uint(m["id"].(float64)) == bed && len(m["product_ids"].([]any)) != 3 {
			t.Fatalf("danh mục Giường phải có 3 sản phẩm (kể cả đã ẩn, để chủ shop thấy): %v", m)
		}
	}

	_, pub := e.do("GET", "/api/v1/storefront/public?slug=test-shop", nil)
	cats := pub["categories"].([]any)
	if len(cats) != 2 {
		t.Fatalf("công khai chỉ có danh mục đang hiện: %v", cats)
	}
	first := cats[0].(map[string]any)
	if first["name"] != "Giường ngủ" || first["count"].(float64) != 2 || first["slug"] != "giuong-ngu" {
		t.Fatalf("danh mục đầu: %v (sản phẩm đã ẩn không được tính)", first)
	}
	if cats[1].(map[string]any)["count"].(float64) != 1 {
		t.Fatalf("danh mục Tủ: %v", cats[1])
	}
	for _, p := range pub["products"].([]any) {
		m := p.(map[string]any)
		ids, _ := m["category_ids"].([]any)
		if m["name"] == "Giường A" && len(ids) != 2 { // bed + closet, KHÔNG có danh mục ẩn
			t.Fatalf("category_ids của Giường A: %v", ids)
		}
		if m["name"] == "Giường B" && len(ids) != 1 {
			t.Fatalf("category_ids của Giường B: %v", ids)
		}
		if m["category_ids"] == nil {
			t.Fatalf("category_ids phải luôn là mảng: %v", m)
		}
	}

	// SEO
	seo := func(path string) map[string]any {
		_, o := e.do("GET", "/api/v1/storefront/public/seo?slug=test-shop&path="+path, nil)
		return o
	}
	s := seo("/c/giuong-ngu")
	if s["title"] != "Giường ngủ – Shop thử" || s["noindex"] == true || !strings.Contains(s["description"].(string), "Giường gỗ sồi") {
		t.Fatalf("SEO danh mục: %v", s)
	}
	for _, p := range []string{"/c/noi-bo", "/c/khong-co", "/cart", "/checkout"} {
		if o := seo(p); o["noindex"] != true {
			t.Errorf("%s phải noindex: %v", p, o)
		}
	}

	// Sitemap: chỉ danh mục đang hiện và có sản phẩm đang bán
	e.mustCategory("Rỗng")
	req := httptest.NewRequest("GET", "/api/v1/storefront/public/sitemap.xml?slug=test-shop&origin=https://x.vn&prefix=/s/test-shop", nil)
	rec := httptest.NewRecorder()
	e.r.ServeHTTP(rec, req)
	xml := rec.Body.String()
	for _, want := range []string{"/s/test-shop/c/giuong-ngu</loc>", "/s/test-shop/c/tu-quan-ao</loc>"} {
		if !strings.Contains(xml, want) {
			t.Errorf("sitemap thiếu %s:\n%s", want, xml)
		}
	}
	for _, bad := range []string{"/c/noi-bo", "/c/rong"} {
		if strings.Contains(xml, bad) {
			t.Errorf("sitemap không được có %s", bad)
		}
	}

	// Xoá danh mục: sản phẩm còn nguyên, liên kết mất
	e.do("DELETE", fmt.Sprintf("%s/categories/%d", e.site(e.sf.ID), bed), nil)
	var prods, links int64
	e.db.Model(&models.Product{}).Count(&prods)
	e.db.Model(&models.ProductCategoryLink{}).Where("category_id = ?", bed).Count(&links)
	if prods != 3 || links != 0 {
		t.Fatalf("sau khi xoá danh mục: %d sản phẩm, %d liên kết", prods, links)
	}
}

func TestShopPagesSettings(t *testing.T) {
	// thuần: lọc dữ liệu
	got := sanitizeShopJSON(`{"cart":{"title":"<b>Giỏ</b>  của   bạn","note":"` + strings.Repeat("a", 500) + `"},
		"thanks":{"title":"Cảm ơn!","message":"Dòng 1\r\nDòng 2","cta_label":"Nhắn Zalo","cta_link":"javascript:alert(1)"},
		"category":{"default_sort":"hack"}}`)
	var s ShopPages
	_ = json.Unmarshal([]byte(got), &s)
	if s.Cart.Title != "Giỏ của bạn" || len([]rune(s.Cart.Note)) != 400 {
		t.Fatalf("giỏ hàng: %+v", s.Cart)
	}
	if s.Thanks.CtaLink != "" || s.Thanks.CtaLabel != "" {
		t.Fatalf("nút có link không an toàn phải bị bỏ cả nhãn: %+v", s.Thanks)
	}
	if strings.Contains(s.Thanks.Message, "\r") || !strings.Contains(s.Thanks.Message, "\n") {
		t.Fatalf("lời cảm ơn giữ xuống dòng: %q", s.Thanks.Message)
	}
	if s.Category.DefaultSort != "manual" {
		t.Fatalf("kiểu sắp xếp lạ phải về mặc định: %q", s.Category.DefaultSort)
	}
	if ok := sanitizeShopJSON(`{"thanks":{"cta_label":"Zalo","cta_link":"category:12"}}`); !strings.Contains(ok, `"cta_link":"category:12"`) || !strings.Contains(ok, `"cta_label":"Zalo"`) {
		t.Fatalf("link tới danh mục hợp lệ: %s", ok)
	}
	for _, raw := range []string{"", "không phải json", "[]", "null"} {
		if o := sanitizeShopJSON(raw); !strings.Contains(o, `"default_sort":"manual"`) {
			t.Errorf("%q → %s", raw, o)
		}
	}
	for in, want := range map[string]string{
		"category:12": "category:12", "CATEGORY:007": "category:7", "category:": "", "category:0": "", "category:000": "", "category:abc": "",
		"category:1 2": "", "category:12345678901": "", "category:-1": "",
	} {
		if g := safeLink(in); g != want {
			t.Errorf("safeLink(%q) = %q, want %q", in, g, want)
		}
	}
}

// Cài đặt đi theo nháp → xuất bản: khách chỉ thấy bản đã xuất bản
func TestShopPagesDraftPublish(t *testing.T) {
	e := newCategoryEnv(t)
	url := e.site(e.sf.ID)
	w, out := e.do("PUT", url+"/draft", map[string]any{"draft_shop_json": `{"cart":{"title":"Giỏ nháp"},"thanks":{"title":"Cảm ơn nha"}}`})
	if w.Code != 200 {
		t.Fatalf("lưu nháp: %d %v", w.Code, out)
	}
	if _, pub := e.do("GET", "/api/v1/storefront/public?slug=test-shop", nil); strings.Contains(fmt.Sprint(pub["shop_json"]), "Giỏ nháp") {
		t.Fatalf("khách không được thấy bản nháp: %v", pub["shop_json"])
	}
	// Lưu nháp không gửi shop thì không đổi
	e.do("PUT", url+"/draft", map[string]any{"site_title": "Shop thử"})
	var sf models.Storefront
	e.db.First(&sf, e.sf.ID)
	if !strings.Contains(sf.DraftShopJSON, "Giỏ nháp") {
		t.Fatalf("lưu nháp không có shop không được xoá cài đặt: %q", sf.DraftShopJSON)
	}
	if w, out := e.do("POST", url+"/publish", nil); w.Code != 200 {
		t.Fatalf("xuất bản: %d %v", w.Code, out)
	}
	_, pub := e.do("GET", "/api/v1/storefront/public?slug=test-shop", nil)
	raw, _ := pub["shop_json"].(string)
	var s ShopPages
	_ = json.Unmarshal([]byte(raw), &s)
	if s.Cart.Title != "Giỏ nháp" || s.Thanks.Title != "Cảm ơn nha" || s.Category.DefaultSort != "manual" {
		t.Fatalf("sau xuất bản: %s", raw)
	}
}

func TestDeleteSiteRemovesCategories(t *testing.T) {
	e := newCategoryEnv(t)
	p := e.prod("SP", true)
	c := e.mustCategory("Danh mục")
	e.do("PUT", fmt.Sprintf("%s/categories/%d/products", e.site(e.sf.ID), c), map[string]any{"product_ids": []uint{p}})
	if w, _ := e.do("DELETE", e.site(e.sf.ID), nil); w.Code != 200 {
		t.Fatalf("xoá website: %d", w.Code)
	}
	var cats, links int64
	e.db.Model(&models.ProductCategory{}).Count(&cats)
	e.db.Model(&models.ProductCategoryLink{}).Count(&links)
	if cats != 0 || links != 0 {
		t.Fatalf("còn lại %d danh mục, %d liên kết", cats, links)
	}
}
