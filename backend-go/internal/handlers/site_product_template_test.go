package handlers

// Giai đoạn 3: mẫu trang sản phẩm (kind = product).
//   TEST_DATABASE_URL=postgres://fbcrm:fbcrm_secret_password@localhost:5432/fbcrm_test?sslmode=disable go test ./internal/handlers -run ProductTemplate -v

import (
	"fmt"
	"strings"
	"testing"

	"fb-multipage-crm/internal/models"
)

func (e *seoEnv) newProduct(extra map[string]any) uint {
	body := map[string]any{"name": "Áo thun", "price": 190000, "stock": -1, "is_active": true}
	for k, v := range extra {
		body[k] = v
	}
	w, out := e.do("POST", e.base()+"/products", body)
	if w.Code != 201 {
		panic(fmt.Sprintf("tạo sản phẩm: %d %s", w.Code, w.Body.String()))
	}
	return uint(out["product"].(map[string]any)["id"].(float64))
}

func (e *seoEnv) publicProduct(id uint) map[string]any {
	_, out := e.call("GET", fmt.Sprintf("/api/v1/storefront/public/products/%d?slug=test-shop", id), "", nil)
	return out
}

func templateBlocksOf(out map[string]any) []StorefrontBlock {
	t, _ := out["template"].(map[string]any)
	if t == nil {
		return nil
	}
	return blocksFrom(t["blocks_json"])
}

func TestProductTemplateCreateAndLimits(t *testing.T) {
	e := newSEOEnv(t)
	code, out := e.api("POST", "/pages", map[string]any{"template": "product-default"})
	if code != 201 {
		t.Fatalf("tạo mẫu: %d %v", code, out)
	}
	p := out["page"].(map[string]any)
	if p["kind"] != "product" || p["slug"] != "mau-san-pham" || p["is_visible"] != true || p["published_visible"] != false {
		t.Fatalf("mẫu: %v", p)
	}
	if got := typesOf(blocksFrom(p["draft_blocks_json"])); got != "product_main,product_description,reviews,product_related" {
		t.Fatalf("mẫu mặc định: %s", got)
	}
	main := blocksFrom(p["draft_blocks_json"])[0].Data
	if main["gallery_style"] != "thumbs_bottom" || main["color_swatches"] != true || main["trust_mode"] != "default" {
		t.Fatalf("product_main mặc định: %v", main)
	}
	_, out = e.api("POST", "/pages", map[string]any{"template": "product-landing", "title": "Mẫu bán hàng dài"})
	land := out["page"].(map[string]any)
	lb := blocksFrom(land["draft_blocks_json"])
	if lb[0].Type != "product_main" || lb[0].Data["gallery_style"] != "stack" || lb[0].Data["sticky_mobile"] != true || typesOf(lb) != "product_main,icon_strip,product_description,testimonials,faq,product_related" {
		t.Fatalf("mẫu landing: %s", typesOf(lb))
	}
	// giới hạn riêng: 5 mẫu; trang thường không bị tính vào
	for i := 0; i < 3; i++ {
		if code, _ = e.api("POST", "/pages", map[string]any{"template": "product-default"}); code != 201 {
			t.Fatalf("mẫu thứ %d: %d", i+3, code)
		}
	}
	if code, out = e.api("POST", "/pages", map[string]any{"template": "product-default"}); code != 403 || !strings.Contains(str(out["error"]), "mẫu trang sản phẩm") {
		t.Fatalf("vượt 5 mẫu: %d %v", code, out)
	}
	if code, _ = e.api("POST", "/pages", map[string]any{"template": "blank", "title": "Trang thường"}); code != 201 {
		t.Fatalf("trang thường vẫn tạo được dù đủ 5 mẫu: %d", code)
	}
	// nhân bản mẫu: giữ kind, nhưng cũng bị giới hạn 5
	if code, _ = e.api("POST", fmt.Sprintf("/pages/%d/duplicate", uint(p["id"].(float64))), nil); code != 403 {
		t.Fatalf("nhân bản khi đủ 5 mẫu: %d", code)
	}
	_, get := e.api("GET", "", nil)
	if get["max_product_templates"] != float64(maxProductTemplates) || len(get["page_templates"].([]any)) < 10 {
		t.Fatalf("GetSite: %v", get["max_product_templates"])
	}
	// xoá một mẫu rồi nhân bản được, bản sao vẫn là mẫu sản phẩm
	e.api("DELETE", fmt.Sprintf("/pages/%d", uint(land["id"].(float64))), nil)
	code, out = e.api("POST", fmt.Sprintf("/pages/%d/duplicate", uint(p["id"].(float64))), nil)
	if code != 201 || out["page"].(map[string]any)["kind"] != "product" {
		t.Fatalf("nhân bản mẫu: %d %v", code, out)
	}
	// block section sản phẩm được lưu; loại lạ vẫn bị từ chối
	pid := uint(p["id"].(float64))
	good := marshalBlocks([]StorefrontBlock{tb("a", "product_main"), tb("b", "product_description"), tb("c", "product_related"), tb("d", "faq")})
	if code, out = e.api("PUT", "/draft", map[string]any{"pages": []any{map[string]any{"id": pid, "draft_blocks_json": good}}}); code != 200 {
		t.Fatalf("lưu section sản phẩm: %d %v", code, out)
	}
	if code, _ = e.api("PUT", "/draft", map[string]any{"pages": []any{map[string]any{"id": pid, "draft_blocks_json": `[{"id":"x","type":"product_hack","enabled":true,"data":{}}]`}}}); code != 400 {
		t.Fatalf("loại lạ: %d", code)
	}
}

// Mẫu sản phẩm không bao giờ lộ ra thành trang công khai, danh sách trang, sitemap, SEO /pages/...
func TestProductTemplateIsNotAPublicPage(t *testing.T) {
	e := newSEOEnv(t)
	_, out := e.api("POST", "/pages", map[string]any{"template": "product-default"})
	tpl := out["page"].(map[string]any)
	slug := tpl["slug"].(string)
	about, aboutSlug := e.newPage("about")
	_ = about
	e.api("POST", "/publish", nil)
	if code, _ := e.public(slug); code != 404 {
		t.Fatalf("mẫu mở được như trang công khai: %d", code)
	}
	home := e.publicHome()
	list := pagesOfResp(home)
	if len(list) != 1 || list[0]["slug"] != aboutSlug {
		t.Fatalf("danh sách trang công khai lẫn mẫu: %v", list)
	}
	_, xml := e.sitemap("&origin=https://a.com&prefix=")
	if strings.Contains(xml, "/pages/"+slug) || !strings.Contains(xml, "/pages/"+aboutSlug) {
		t.Fatalf("sitemap: %s", xml)
	}
	if m := e.seo("/pages/" + slug); m["noindex"] != true {
		t.Fatalf("SEO của mẫu phải noindex: %v", m)
	}
	// quản trị: mẫu luôn "hiện", không ẩn được
	e.api("PATCH", fmt.Sprintf("/pages/%d", uint(tpl["id"].(float64))), map[string]any{"is_visible": false, "title": "Mẫu của tôi"})
	var pg models.StorefrontPage
	e.db.First(&pg, uint(tpl["id"].(float64)))
	if !pg.IsVisible || pg.Title != "Mẫu của tôi" {
		t.Fatalf("mẫu: %+v", pg)
	}
	// trang chủ vẫn là trang chủ duy nhất; mẫu không làm hỏng việc xoá trang thường
	if code, _ := e.api("DELETE", fmt.Sprintf("/pages/%d", about), nil); code != 200 {
		t.Fatalf("xoá trang: %d", code)
	}
}

func TestProductTemplateResolutionPerProduct(t *testing.T) {
	e := newSEOEnv(t)
	prod := e.newProduct(nil)

	// chưa có mẫu nào: giao diện dùng bố cục dựng sẵn
	if out := e.publicProduct(prod); out["template"] != nil || out["product"] == nil {
		t.Fatalf("chưa có mẫu: %v", out["template"])
	}
	_, o1 := e.api("POST", "/pages", map[string]any{"template": "product-default", "title": "Mẫu A"})
	a := o1["page"].(map[string]any)
	aID := uint(a["id"].(float64))
	_, o2 := e.api("POST", "/pages", map[string]any{"template": "product-landing", "title": "Mẫu B"})
	b := o2["page"].(map[string]any)
	bID := uint(b["id"].(float64))
	// chưa xuất bản → chưa áp
	if out := e.publicProduct(prod); out["template"] != nil {
		t.Fatalf("mẫu chưa xuất bản mà đã áp: %v", out["template"])
	}
	e.api("POST", "/publish", nil)
	out := e.publicProduct(prod)
	if got := typesOf(templateBlocksOf(out)); got != "product_main,product_description,reviews,product_related" || out["template"].(map[string]any)["id"] != float64(aID) {
		t.Fatalf("mẫu mặc định = mẫu đứng đầu: %s", got)
	}
	// sản phẩm chọn mẫu B
	w, upd := e.do("PUT", fmt.Sprintf("%s/products/%d", e.base(), prod), map[string]any{"name": "Áo thun", "price": 190000, "stock": -1, "page_template_id": bID})
	if w.Code != 200 || upd["product"].(map[string]any)["page_template_id"] != float64(bID) {
		t.Fatalf("chọn mẫu: %d %s", w.Code, w.Body.String())
	}
	if got := typesOf(templateBlocksOf(e.publicProduct(prod))); !strings.HasPrefix(got, "product_main,icon_strip") {
		t.Fatalf("mẫu riêng của sản phẩm: %s", got)
	}
	// client cũ không gửi page_template_id → giữ nguyên lựa chọn
	e.do("PUT", fmt.Sprintf("%s/products/%d", e.base(), prod), map[string]any{"name": "Áo thun 2", "price": 190000, "stock": -1})
	if out = e.publicProduct(prod); out["template"].(map[string]any)["id"] != float64(bID) {
		t.Fatalf("mất lựa chọn mẫu khi client cũ lưu: %v", out["template"])
	}
	// id mẫu của website khác / không phải mẫu sản phẩm → về 0 (mặc định)
	other := models.Storefront{UserID: 7, Slug: "other-tpl", SiteTitle: "Khác"}
	e.db.Create(&other)
	foreign := models.StorefrontPage{StorefrontID: other.ID, Slug: "mau", Title: "Mẫu ngoài", Kind: models.PageKindProduct, IsVisible: true}
	e.db.Create(&foreign)
	_, upd = e.do("PUT", fmt.Sprintf("%s/products/%d", e.base(), prod), map[string]any{"name": "Áo thun", "price": 190000, "stock": -1, "page_template_id": foreign.ID})
	if upd["product"].(map[string]any)["page_template_id"] != float64(0) {
		t.Fatalf("mẫu của website khác phải bị bỏ: %v", upd["product"].(map[string]any)["page_template_id"])
	}
	_, upd = e.do("PUT", fmt.Sprintf("%s/products/%d", e.base(), prod), map[string]any{"name": "Áo thun", "price": 190000, "stock": -1, "page_template_id": uint(aID) + 99999})
	if upd["product"].(map[string]any)["page_template_id"] != float64(0) {
		t.Fatalf("id không tồn tại: %v", upd["product"])
	}
	e.do("PUT", fmt.Sprintf("%s/products/%d", e.base(), prod), map[string]any{"name": "Áo thun", "price": 190000, "stock": -1, "page_template_id": bID})
	// xoá mẫu đã chọn → rơi về mẫu mặc định
	e.api("DELETE", fmt.Sprintf("/pages/%d", bID), nil)
	e.api("POST", "/publish", nil)
	if out = e.publicProduct(prod); out["template"].(map[string]any)["id"] != float64(aID) {
		t.Fatalf("xoá mẫu đã chọn phải về mẫu mặc định: %v", out["template"])
	}
	// đổi thứ tự: mẫu đứng đầu mới là mặc định
	_, o3 := e.api("POST", "/pages", map[string]any{"template": "product-landing", "title": "Mẫu C"})
	cID := uint(o3["page"].(map[string]any)["id"].(float64))
	e.api("PUT", "/pages/order", map[string]any{"ids": []uint{cID, aID}})
	e.api("POST", "/publish", nil)
	if out = e.publicProduct(prod); out["template"].(map[string]any)["id"] != float64(cID) {
		t.Fatalf("mẫu đứng đầu = mặc định: %v", out["template"])
	}
	// cài đặt landing của mẫu (ẩn đầu / chân trang) đi cùng mẫu
	e.api("PUT", "/draft", map[string]any{"pages": []any{map[string]any{"id": cID, "draft_settings_json": `{"hide_header":true,"hide_footer":true}`}}})
	e.api("POST", "/publish", nil)
	if s := parseSettings(str(e.publicProduct(prod)["template"].(map[string]any)["settings_json"])); !s.HideHeader || !s.HideFooter {
		t.Fatalf("settings của mẫu: %+v", s)
	}
	// sản phẩm không tồn tại / bị tắt vẫn 404
	if w, _ := e.do("GET", fmt.Sprintf("/api/v1/storefront/public/products/%d?slug=test-shop", prod+999), nil); w.Code != 404 {
		t.Fatalf("sản phẩm lạ: %d", w.Code)
	}
}
