package handlers

// Test kiểm tra SEO toàn website + dữ liệu có cấu trúc + trường SEO riêng của sản phẩm.
//   TEST_DATABASE_URL=postgres://fbcrm:fbcrm_secret_password@localhost:5432/fbcrm_x_test?sslmode=disable go test ./internal/handlers -run 'SEOAudit|SEOSchema|ProductSEO' -p 1 -v

import (
	"fmt"
	"strings"
	"testing"

	"fb-multipage-crm/internal/models"

	"github.com/gin-gonic/gin"
)

func newAuditEnv(t *testing.T) *seoEnv {
	t.Helper()
	e := newSEOEnv(t)
	e.db.Exec("TRUNCATE product_categories, product_category_links RESTART IDENTITY CASCADE")
	g := e.r.Group("/pg", func(c *gin.Context) {
		uid := uint(7)
		if c.GetHeader("X-U") == "8" {
			uid = 8
		}
		c.Set("user_id", uid)
	})
	g.GET("/sites/:id/seo/audit", e.h.SEOAudit)
	g.PUT("/sites/:id/seo/page/:pid", e.h.SavePageSEO)
	g.PUT("/sites/:id/seo/site", e.h.SaveSiteSEO)
	return e
}

func (e *seoEnv) audit(source string) map[string]any {
	code, out := e.api("GET", "/seo/audit?source="+source, nil)
	if code != 200 {
		panic(fmt.Sprintf("audit %s: %d %v", source, code, out))
	}
	return out
}

func entitiesOf(rep map[string]any, group string) []map[string]any {
	arr, _ := rep[group].([]any)
	out := make([]map[string]any, 0, len(arr))
	for _, a := range arr {
		out = append(out, a.(map[string]any))
	}
	return out
}

func entityNamed(rep map[string]any, group, name string) map[string]any {
	for _, en := range entitiesOf(rep, group) {
		if en["name"] == name {
			return en
		}
	}
	return nil
}

// checkOf: kết quả "<id>" của một đối tượng (trang / sản phẩm / danh mục / nhóm site) dạng "variant/status"
func checkOf(ent map[string]any, id string) string {
	for _, c := range checksOf(ent) {
		if c["id"] == id {
			return fmt.Sprintf("%v/%v", c["v"], c["status"])
		}
	}
	return "-"
}

func checksOf(ent map[string]any) []map[string]any {
	arr, _ := ent["checks"].([]any)
	out := make([]map[string]any, 0, len(arr))
	for _, a := range arr {
		out = append(out, a.(map[string]any))
	}
	return out
}

func words(n int) string { return strings.TrimSpace(strings.Repeat("từ ", n)) }

func TestSEOAuditMath(t *testing.T) {
	cs := []auditCheck{{Weight: 4, Status: "pass"}, {Weight: 4, Status: "error"}}
	if got := scoreOf(cs); got != 50 {
		t.Fatalf("pass + error cùng trọng số phải 50, được %d", got)
	}
	if got := scoreOf([]auditCheck{{Weight: 2, Status: "warn"}, {Weight: 2, Status: "info"}}); got != 70 {
		t.Fatalf("warn 50%% + info 90%%: %d", got)
	}
	if scoreOf(nil) != 100 {
		t.Fatal("không có mục nào = 100")
	}
	for score, want := range map[int]string{100: "A", 90: "A", 89: "B", 75: "B", 74: "C", 55: "C", 54: "D", 0: "D"} {
		if got := gradeOf(score); got != want {
			t.Errorf("gradeOf(%d) = %s, want %s", score, got, want)
		}
	}
}

func TestSEOAuditContentHelpers(t *testing.T) {
	// H1: hero có tiêu đề → "one"; không có hero thì richtext có tiêu đề được nâng thành H1; section tắt không tính
	hero := blk("h", "hero", map[string]interface{}{"title": "Chào mừng"})
	rich := blk("r", "richtext", map[string]interface{}{"heading": "Về chúng tôi", "body": "x"})
	off := blk("o", "hero", map[string]interface{}{"title": "Tắt"})
	off.Enabled = false
	for name, c := range map[string]struct {
		in   []StorefrontBlock
		want string
	}{
		"hero":      {[]StorefrontBlock{rich, hero}, "one"},
		"promoted":  {[]StorefrontBlock{rich}, "promoted"},
		"off":       {[]StorefrontBlock{off}, "none"},
		"empty":     {nil, "none"},
		"hero rỗng": {[]StorefrontBlock{blk("h2", "hero", map[string]interface{}{"title": "  "})}, "none"},
	} {
		if got := h1Variant(c.in); got != c.want {
			t.Errorf("h1Variant %s = %s, want %s", name, got, c.want)
		}
	}
	// ảnh không alt: đúng theo cách StoreRenderer vẽ (alt của từng loại section)
	blocks := []StorefrontBlock{
		blk("1", "image", map[string]interface{}{"image_url": "https://a/x.jpg"}),                  // thiếu alt
		blk("2", "image", map[string]interface{}{"image_url": "https://a/x.jpg", "alt": "Có alt"}), // đủ
		blk("3", "image_text", map[string]interface{}{"image_url": "https://a/y.jpg"}),             // thiếu heading
		blk("4", "gallery", map[string]interface{}{"items": []interface{}{
			map[string]interface{}{"image_url": "https://a/1.jpg", "caption": "Chú thích"},
			map[string]interface{}{"image_url": "https://a/2.jpg"}, // thiếu
			map[string]interface{}{"caption": "không ảnh"},
		}}),
		blk("5", "hero", map[string]interface{}{"image_url": "https://a/h.jpg"}), // thiếu title
	}
	if got := imagesWithoutAlt(blocks); got != 4 {
		t.Fatalf("imagesWithoutAlt = %d, want 4", got)
	}
	blocks[0].Enabled = false
	if got := imagesWithoutAlt(blocks); got != 3 {
		t.Fatalf("section tắt không tính: %d", got)
	}
	// đếm từ: bỏ qua link / màu / kiểu, tính chữ khách đọc được, bỏ section tắt
	text := []StorefrontBlock{
		blk("a", "richtext", map[string]interface{}{"heading": "Một hai ba", "body": "<p>bốn năm sáu</p>", "style": "wide", "color": "#ffffff", "button_link": "https://x.vn/a b c d"}),
		blk("b", "richtext", map[string]interface{}{"body": "bảy tám chín"}),
	}
	text[1].Enabled = false
	if got := pageWords(text); got != 6 {
		t.Fatalf("pageWords = %d, want 6", got)
	}
}

// Kiểm tra từng mục của trang, sản phẩm, danh mục và kỹ thuật theo đúng dữ liệu
func TestSEOAuditChecks(t *testing.T) {
	e := newAuditEnv(t)
	_, out := e.api("GET", "", nil)
	hid := uint(out["pages"].([]any)[0].(map[string]any)["id"].(float64))
	about, _ := e.newPage("about")
	faq, _ := e.newPage("privacy")
	dupA, _ := e.newPage("terms")
	dupB, _ := e.newPage("payment")

	homeBlocks := []StorefrontBlock{
		blk("h1", "hero", map[string]interface{}{"title": "Mỹ phẩm thảo dược", "subtitle": "Mỹ phẩm thảo dược chăm sóc da nhạy cảm dịu nhẹ an toàn cho cả gia đình mỗi ngày"}),
		blk("r1", "richtext", map[string]interface{}{"heading": "Vì sao chọn chúng tôi", "body": words(160)}),
	}
	aboutBlocks := []StorefrontBlock{
		blk("a1", "richtext", map[string]interface{}{"heading": "Câu chuyện", "body": words(40)}),
		blk("a2", "image", map[string]interface{}{"image_url": "https://cdn.example.com/a.jpg"}), // thiếu alt
	}
	thin := []StorefrontBlock{blk("f1", "richtext", map[string]interface{}{"body": "Quá ngắn"})} // không H1, ít chữ
	e.api("PUT", "/draft", map[string]any{"pages": []any{
		map[string]any{"id": hid, "draft_blocks_json": marshalBlocks(homeBlocks)},
		map[string]any{"id": about, "draft_blocks_json": marshalBlocks(aboutBlocks),
			"draft_settings_json": `{"seo_title":"` + strings.Repeat("Tiêu đề rất dài ", 6) + `","seo_description":"Mô tả ngắn quá"}`},
		map[string]any{"id": faq, "draft_blocks_json": marshalBlocks(thin), "draft_settings_json": `{"noindex":true}`},
		map[string]any{"id": dupA, "draft_blocks_json": marshalBlocks(homeBlocks), "draft_settings_json": `{"seo_title":"Trùng tiêu đề giữa hai trang này","seo_description":"` + words(25) + `"}`},
		map[string]any{"id": dupB, "draft_blocks_json": marshalBlocks(homeBlocks), "draft_settings_json": `{"seo_title":"Trùng tiêu đề giữa hai trang này","seo_description":"` + words(25) + `"}`},
	}})

	// sản phẩm: một đầy đủ, một mỏng
	good := models.Product{StorefrontID: e.sf.ID, UserID: 7, Name: "Kem dưỡng", Description: "<p>" + words(70) + "</p>", Price: 250000, Stock: 10, IsActive: true,
		ImageURL: "https://cdn.example.com/kem.jpg", SKU: "KEM-1", MediaJSON: `[{"type":"image","url":"https://cdn.example.com/kem.jpg"},{"type":"image","url":"https://cdn.example.com/kem2.jpg"},{"type":"video","url":"https://cdn.example.com/kem.mp4"}]`, SEOTitle: "Kem dưỡng ẩm thảo dược", SEODescription: words(30)}
	e.db.Create(&good)
	bad := models.Product{StorefrontID: e.sf.ID, UserID: 7, Name: "Sản phẩm mỏng", Description: "", Price: 0, Stock: -1, IsActive: true}
	e.db.Create(&bad)
	e.db.Create(&models.Product{StorefrontID: e.sf.ID, UserID: 7, Name: "Đã ẩn", Price: 1, Stock: -1, IsActive: false})
	e.db.Model(&models.Product{}).Where("name = ?", "Đã ẩn").Update("is_active", false)
	// danh mục: một có sản phẩm, một rỗng
	var withProd, empty models.ProductCategory
	withProd = models.ProductCategory{StorefrontID: e.sf.ID, Name: "Chăm sóc da", Slug: "cham-soc-da", IsActive: true, Description: words(30)}
	empty = models.ProductCategory{StorefrontID: e.sf.ID, Name: "Danh mục trống", Slug: "trong", IsActive: true}
	e.db.Create(&withProd)
	e.db.Create(&empty)
	e.db.Exec("INSERT INTO product_category_links (category_id, product_id) VALUES (?, ?)", withProd.ID, good.ID)

	rep := e.audit("draft")
	if rep["source"] != "draft" {
		t.Fatalf("source: %v", rep["source"])
	}
	home := entityNamed(rep, "pages", "Trang chủ")
	if home == nil || home["home"] != true || home["path"] != "/" {
		t.Fatalf("trang chủ: %v", home)
	}
	if ex, _ := home["excerpt"].(string); !strings.Contains(ex, "Mỹ phẩm thảo dược") || len([]rune(ex)) > 1500 {
		t.Errorf("trang chủ phải có đoạn trích nội dung cho AI: %q", ex)
	}
	if got := checkOf(home, "h1"); got != "one/pass" {
		t.Errorf("home h1 = %s", got)
	}
	if got := checkOf(home, "title"); got != "home_default/warn" {
		t.Errorf("home title (chưa đặt tiêu đề riêng) = %s", got)
	}
	if got := checkOf(home, "desc"); got != "auto/info" {
		t.Errorf("home desc tự rút = %s", got)
	}
	if got := checkOf(home, "content"); got != "ok/pass" {
		t.Errorf("home content = %s", got)
	}

	var aboutE, faqE, dupE map[string]any
	for _, p := range entitiesOf(rep, "pages") {
		switch uint(p["id"].(float64)) {
		case about:
			aboutE = p
		case faq:
			faqE = p
		case dupA:
			dupE = p
		}
	}
	if got := checkOf(aboutE, "title"); got != "long/warn" {
		t.Errorf("about title dài = %s", got)
	}
	if got := checkOf(aboutE, "desc"); got != "short/warn" {
		t.Errorf("about desc ngắn = %s", got)
	}
	if got := checkOf(aboutE, "h1"); got != "promoted/pass" {
		t.Errorf("about h1 (richtext được nâng) = %s", got)
	}
	if got := checkOf(aboutE, "alt"); got != "missing/warn" {
		t.Errorf("about alt = %s", got)
	}
	if got := checkOf(aboutE, "orphan"); got != "orphan/info" {
		t.Errorf("about chưa có liên kết tới = %s", got)
	}
	if got := checkOf(faqE, "h1"); got != "none/warn" {
		t.Errorf("trang mỏng không có H1 = %s", got)
	}
	if got := checkOf(faqE, "content"); got != "thin/error" {
		t.Errorf("trang mỏng = %s", got)
	}
	if got := checkOf(faqE, "noindex"); got != "on/info" {
		t.Errorf("noindex = %s", got)
	}
	if faqE["indexable"] != false {
		t.Errorf("trang noindex phải indexable=false")
	}
	if got := checkOf(faqE, "dup_title"); got != "-" {
		t.Errorf("trang noindex không xét trùng tiêu đề: %s", got)
	}
	if got := checkOf(dupE, "dup_title"); got != "dup/warn" {
		t.Errorf("trùng tiêu đề = %s", got)
	}
	if got := checkOf(dupE, "dup_desc"); got != "dup/warn" {
		t.Errorf("trùng mô tả = %s", got)
	}
	if n, _ := checksOf(dupE)[0]["p"].(map[string]any); n == nil {
		_ = n // tiêu đề mục đầu có thông số độ dài
	}

	// sản phẩm
	g := entityNamed(rep, "products", "Kem dưỡng")
	b := entityNamed(rep, "products", "Sản phẩm mỏng")
	if entityNamed(rep, "products", "Đã ẩn") != nil {
		t.Fatal("sản phẩm đã ẩn không được kiểm tra")
	}
	for id, want := range map[string]string{"ptitle": "custom/pass", "pdesc": "custom/pass", "pcontent": "ok/pass", "pimage": "many/pass", "pprice": "ok/pass", "psku": "ok/pass", "pcat": "ok/pass", "pdup": "unique/pass", "previews": "none/info"} {
		if got := checkOf(g, id); got != want {
			t.Errorf("sản phẩm tốt %s = %s, want %s", id, got, want)
		}
	}
	for id, want := range map[string]string{"pdesc": "none/error", "pcontent": "thin/error", "pimage": "none/error", "pprice": "zero/error", "psku": "missing/info", "pcat": "none/info"} {
		if got := checkOf(b, id); got != want {
			t.Errorf("sản phẩm mỏng %s = %s, want %s", id, got, want)
		}
	}
	if g["score"].(float64) <= b["score"].(float64) {
		t.Errorf("điểm sản phẩm tốt (%v) phải cao hơn sản phẩm mỏng (%v)", g["score"], b["score"])
	}
	if g["eff_title"] != "Kem dưỡng ẩm thảo dược" || b["eff_title"] != "Sản phẩm mỏng – Shop thử" {
		t.Errorf("tiêu đề khách thấy: %v / %v", g["eff_title"], b["eff_title"])
	}

	// danh mục
	c1 := entityNamed(rep, "categories", "Chăm sóc da")
	c2 := entityNamed(rep, "categories", "Danh mục trống")
	if got := checkOf(c1, "cprods"); got != "ok/pass" {
		t.Errorf("danh mục có sản phẩm = %s", got)
	}
	if got := checkOf(c2, "cprods"); got != "empty/warn" {
		t.Errorf("danh mục rỗng = %s", got)
	}
	if got := checkOf(c2, "cdesc"); got != "none/warn" {
		t.Errorf("danh mục không mô tả = %s", got)
	}

	// kỹ thuật + tổng
	site := rep["site"].(map[string]any)
	if got := checkOf(site, "published"); got != "yes/pass" {
		t.Errorf("published = %s", got)
	}
	if got := checkOf(site, "site_noindex"); got != "off/pass" {
		t.Errorf("site_noindex = %s", got)
	}
	if got := checkOf(site, "site_desc"); got != "none/warn" {
		t.Errorf("site_desc = %s", got)
	}
	if got := checkOf(site, "domain"); got != "none/info" {
		t.Errorf("domain = %s", got)
	}
	if got := checkOf(site, "sitemap"); got != "ok/pass" {
		t.Errorf("sitemap = %s", got)
	}
	score := rep["score"].(float64)
	if score <= 0 || score >= 100 || rep["grade"] == "" {
		t.Fatalf("tổng điểm / hạng: %v %v", score, rep["grade"])
	}
	counts := rep["counts"].(map[string]any)
	if counts["error"].(float64) == 0 || counts["pass"].(float64) == 0 || counts["warn"].(float64) == 0 {
		t.Fatalf("đếm theo mức: %v", counts)
	}
	// trang điểm thấp xếp trước (việc cần làm nhất ở trên)
	ps := entitiesOf(rep, "pages")
	for i := 1; i < len(ps); i++ {
		if ps[i]["score"].(float64) < ps[i-1]["score"].(float64) {
			t.Fatalf("trang chưa xếp theo điểm tăng dần: %v", ps)
		}
	}
}

// Liên kết gãy, tên miền, noindex cả website, hết trang để vào sitemap
func TestSEOAuditSiteLevel(t *testing.T) {
	e := newAuditEnv(t)
	_, out := e.api("GET", "", nil)
	hid := uint(out["pages"].([]any)[0].(map[string]any)["id"].(float64))
	menus := `[{"id":"main","name":"Menu chính","items":[{"label":"Hỏng","link":"page:khong-co"},{"label":"Danh mục hỏng","link":"category:9999"},{"label":"Ổn","link":"page:home"}]}]`
	e.api("PUT", "/draft", map[string]any{"draft_menus_json": menus, "pages": []any{map[string]any{"id": hid, "draft_blocks_json": marshalBlocks([]StorefrontBlock{
		blk("c1", "cta", map[string]interface{}{"title": "Mua", "button_link": "page:cung-khong-co"}),
	})}}})
	site := e.audit("draft")["site"].(map[string]any)
	var links map[string]any
	for _, c := range checksOf(site) {
		if c["id"] == "links" {
			links = c
		}
	}
	if links == nil || links["v"] != "broken" || links["status"] != "error" {
		t.Fatalf("liên kết gãy: %v", links)
	}
	if n := links["p"].(map[string]any)["n"].(float64); n != 3 {
		t.Fatalf("số liên kết gãy = %v, want 3", n)
	}

	// tên miền riêng: pending → cảnh báo, active → đạt
	e.db.Model(&models.Storefront{}).Where("id = ?", e.sf.ID).Updates(map[string]any{"domain": "shop.example.vn", "domain_status": "pending"})
	if got := checkOf(e.audit("draft")["site"].(map[string]any), "domain"); got != "pending/warn" {
		t.Errorf("domain pending = %s", got)
	}
	e.db.Model(&models.Storefront{}).Where("id = ?", e.sf.ID).Update("domain_status", "active")
	rep := e.audit("draft")
	if got := checkOf(rep["site"].(map[string]any), "domain"); got != "active/pass" {
		t.Errorf("domain active = %s", got)
	}
	if rep["sitemap_url"] != "https://shop.example.vn/sitemap.xml" {
		t.Errorf("sitemap_url = %v", rep["sitemap_url"])
	}

	// ẩn cả website → lỗi và sitemap trống
	if code, o := e.api("PUT", "/seo/site", map[string]any{"noindex": true}); code != 200 || o["noindex"] != true {
		t.Fatalf("ẩn cả website: %d %v", code, o)
	}
	site = e.audit("draft")["site"].(map[string]any)
	if got := checkOf(site, "site_noindex"); got != "on/error" {
		t.Errorf("site_noindex = %s", got)
	}
	if got := checkOf(site, "sitemap"); got != "empty/error" {
		t.Errorf("sitemap rỗng = %s", got)
	}
}

// Bản nháp và bản đã xuất bản được kiểm tra riêng; sửa nhanh chỉ ghi vào nháp
func TestSEOAuditDraftVsPublishedAndQuickFix(t *testing.T) {
	e := newAuditEnv(t)
	about, _ := e.newPage("about")
	e.api("POST", "/publish", nil) // xuất bản bản mặc định (chưa có SEO riêng)
	code, out := e.api("PUT", fmt.Sprintf("/seo/page/%d", about), map[string]any{"seo_title": "Giới thiệu thương hiệu mỹ phẩm thảo dược", "seo_description": words(24)})
	if code != 200 || out["seo_title"] != "Giới thiệu thương hiệu mỹ phẩm thảo dược" {
		t.Fatalf("sửa nhanh: %d %v", code, out)
	}
	find := func(rep map[string]any) map[string]any {
		for _, p := range entitiesOf(rep, "pages") {
			if uint(p["id"].(float64)) == about {
				return p
			}
		}
		return nil
	}
	d := find(e.audit("draft"))
	p := find(e.audit("published"))
	if d == nil || p == nil {
		t.Fatalf("thiếu trang: %v %v", d, p)
	}
	if d["seo_title"] != "Giới thiệu thương hiệu mỹ phẩm thảo dược" || p["seo_title"] != "" {
		t.Fatalf("nháp có tiêu đề mới, bản xuất bản chưa: %v / %v", d["seo_title"], p["seo_title"])
	}
	if checkOf(d, "title") != "custom/pass" || checkOf(p, "title") != "auto/pass" {
		t.Fatalf("title: nháp %s, xuất bản %s", checkOf(d, "title"), checkOf(p, "title"))
	}
	// sửa nhanh giữ nguyên cài đặt landing + chỉ đổi trường được gửi
	e.api("PUT", "/draft", map[string]any{"pages": []any{map[string]any{"id": about, "draft_settings_json": `{"seo_title":"A","hide_header":true,"noindex":false}`}}})
	if code, _ := e.api("PUT", fmt.Sprintf("/seo/page/%d", about), map[string]any{"seo_description": "Mô tả mới", "noindex": true}); code != 200 {
		t.Fatalf("sửa mô tả: %d", code)
	}
	var pg models.StorefrontPage
	e.db.First(&pg, about)
	st := parseSettings(pg.DraftSettingsJSON)
	if st.SEOTitle != "A" || st.SEODescription != "Mô tả mới" || !st.NoIndex || !st.HideHeader {
		t.Fatalf("giữ trường không gửi: %+v", st)
	}
	if pub := parseSettings(pg.PublishedSettingsJSON); pub.SEODescription != "" || pub.NoIndex {
		t.Fatalf("sửa nhanh không được đụng bản xuất bản: %+v", pub)
	}
	// chuỗi rỗng = quay về tự động; HTML bị bỏ; ảnh không an toàn bị bỏ
	e.api("PUT", fmt.Sprintf("/seo/page/%d", about), map[string]any{"seo_title": "", "seo_description": "<b>Đậm</b>\r\nxuống dòng", "seo_image": "javascript:alert(1)"})
	e.db.First(&pg, about)
	st = parseSettings(pg.DraftSettingsJSON)
	if st.SEOTitle != "" || st.SEODescription != "Đậm xuống dòng" || st.SEOImage != "" {
		t.Fatalf("làm sạch: %+v", st)
	}

	// SEO cả website: chỉ trường được gửi đổi
	if code, o := e.api("PUT", "/seo/site", map[string]any{"description": "Mô tả cả website", "image": "https://cdn.example.com/s.jpg"}); code != 200 || o["description"] != "Mô tả cả website" || o["noindex"] != false {
		t.Fatalf("seo site: %d %v", code, o)
	}
	if code, o := e.api("PUT", "/seo/site", map[string]any{"noindex": true}); code != 200 || o["description"] != "Mô tả cả website" || o["noindex"] != true {
		t.Fatalf("giữ mô tả: %d %v", code, o)
	}
	var sf models.Storefront
	e.db.First(&sf, e.sf.ID)
	if s := parseSiteSEO(sf.PublishedSEOJSON); s.Description != "" {
		t.Fatalf("bản xuất bản không được đổi: %+v", s)
	}
}

func TestSEOAuditOwnership(t *testing.T) {
	e := newAuditEnv(t)
	about, _ := e.newPage("about")
	other := models.Storefront{UserID: 8, Slug: "shop-khac", SiteTitle: "Shop khác"}
	e.db.Create(&other)
	otherHome := models.StorefrontPage{StorefrontID: other.ID, Slug: "home", Title: "Trang chủ", Kind: models.PageKindHome, IsVisible: true}
	e.db.Create(&otherHome)

	if code, _ := e.call("GET", fmt.Sprintf("/pg/sites/%d/seo/audit", e.sf.ID), "8", nil); code != 404 {
		t.Fatalf("người khác xem audit: %d", code)
	}
	if code, _ := e.call("PUT", fmt.Sprintf("/pg/sites/%d/seo/page/%d", e.sf.ID, about), "8", map[string]any{"seo_title": "Hack"}); code != 404 {
		t.Fatalf("người khác sửa SEO trang: %d", code)
	}
	if code, _ := e.call("PUT", fmt.Sprintf("/pg/sites/%d/seo/site", e.sf.ID), "8", map[string]any{"noindex": true}); code != 404 {
		t.Fatalf("người khác sửa SEO site: %d", code)
	}
	// trang của website khác không sửa được qua website của mình
	if code, _ := e.api("PUT", fmt.Sprintf("/seo/page/%d", otherHome.ID), map[string]any{"seo_title": "Hack"}); code != 404 {
		t.Fatalf("sửa trang của website khác: %d", code)
	}
	var back models.StorefrontPage
	e.db.First(&back, otherHome.ID)
	if parseSettings(back.DraftSettingsJSON).SEOTitle != "" {
		t.Fatal("trang của người khác bị sửa")
	}
	// trang mẫu sản phẩm không có SEO riêng
	var tpl models.StorefrontPage
	tpl = models.StorefrontPage{StorefrontID: e.sf.ID, Slug: "mau-sp", Title: "Mẫu", Kind: models.PageKindProduct, IsVisible: true}
	e.db.Create(&tpl)
	if code, _ := e.api("PUT", fmt.Sprintf("/seo/page/%d", tpl.ID), map[string]any{"seo_title": "x"}); code != 400 {
		t.Fatalf("mẫu sản phẩm: %d", code)
	}
}

// Trường SEO riêng của sản phẩm: lưu, làm sạch, và thành tiêu đề / mô tả khách thấy
func TestProductSEOFields(t *testing.T) {
	e := newAuditEnv(t)
	w, out := e.do("POST", e.base()+"/products", map[string]any{"name": "Áo thun", "price": 120000, "stock": 5, "seo_title": " Áo thun\r\ncotton  cao cấp ", "seo_description": "<b>Áo thun</b> cotton thoáng mát"})
	if code := w.Code; code != 201 && code != 200 {
		t.Fatalf("tạo sản phẩm: %d %v", code, out)
	}
	prod := out["product"].(map[string]any)
	pid := uint(prod["id"].(float64))
	if prod["seo_title"] != "Áo thun cotton cao cấp" || prod["seo_description"] != "Áo thun cotton thoáng mát" {
		t.Fatalf("làm sạch SEO sản phẩm: %v / %v", prod["seo_title"], prod["seo_description"])
	}
	e.api("POST", "/publish", nil)
	m := e.seo(fmt.Sprintf("/p/%d", pid))
	if m["title"] != "Áo thun cotton cao cấp" || m["description"] != "Áo thun cotton thoáng mát" {
		t.Fatalf("SEO khách thấy: %v / %v", m["title"], m["description"])
	}
	// PATCH nhanh (từ trang kiểm tra SEO): chỉ đổi trường gửi lên
	if w, _ := e.do("PATCH", fmt.Sprintf("%s/products/%d", e.base(), pid), map[string]any{"seo_description": "Mô tả mới ngắn gọn"}); w.Code != 200 {
		t.Fatalf("patch: %d", w.Code)
	}
	var p models.Product
	e.db.First(&p, pid)
	if p.SEOTitle != "Áo thun cotton cao cấp" || p.SEODescription != "Mô tả mới ngắn gọn" || p.Name != "Áo thun" {
		t.Fatalf("patch giữ trường khác: %+v", p)
	}
	// xoá → quay về tự động
	e.do("PATCH", fmt.Sprintf("%s/products/%d", e.base(), pid), map[string]any{"seo_title": "", "seo_description": ""})
	m = e.seo(fmt.Sprintf("/p/%d", pid))
	if m["title"] != "Áo thun – Shop thử" {
		t.Fatalf("quay về tự động: %v", m["title"])
	}
	// PUT không gửi trường SEO thì không xoá SEO đã đặt (con trỏ: nil = giữ)
	e.do("PATCH", fmt.Sprintf("%s/products/%d", e.base(), pid), map[string]any{"seo_title": "Giữ lại"})
	e.do("PUT", fmt.Sprintf("%s/products/%d", e.base(), pid), map[string]any{"name": "Áo thun v2", "price": 120000, "stock": 5})
	e.db.First(&p, pid)
	if p.SEOTitle != "Giữ lại" || p.Name != "Áo thun v2" {
		t.Fatalf("PUT thiếu trường SEO phải giữ nguyên: %+v", p)
	}
}

// Dữ liệu có cấu trúc: chỉ đánh dấu những gì khách thấy trên trang
func TestSEOSchemaData(t *testing.T) {
	e := newAuditEnv(t)
	_, out := e.api("GET", "", nil)
	hid := uint(out["pages"].([]any)[0].(map[string]any)["id"].(float64))
	faqBlock := blk("q1", "faq", map[string]interface{}{"items": []interface{}{
		map[string]interface{}{"q": "Giao hàng bao lâu?", "a": "Từ 2 đến 4 ngày làm việc."},
		map[string]interface{}{"q": "Không có câu trả lời", "a": ""},
	}})
	offFaq := blk("q2", "faq", map[string]interface{}{"items": []interface{}{map[string]interface{}{"q": "Đã tắt?", "a": "Khách không thấy."}}})
	offFaq.Enabled = false
	e.api("PUT", "/draft", map[string]any{
		"draft_shared_json": marshalBlocks([]StorefrontBlock{blk("f", "footer", map[string]interface{}{
			"phone": "0901 234 567", "socials": map[string]interface{}{"facebook_link": "https://facebook.com/shop", "tiktok_link": "http://khong-https.vn", "zalo_link": "https://zalo.me/123"}})}),
		"pages": []any{map[string]any{"id": hid, "draft_blocks_json": marshalBlocks([]StorefrontBlock{faqBlock, offFaq})}},
	})
	cat := models.ProductCategory{StorefrontID: e.sf.ID, Name: "Thời trang", Slug: "thoi-trang", IsActive: true}
	e.db.Create(&cat)
	p := models.Product{StorefrontID: e.sf.ID, UserID: 7, Name: "Áo sơ mi", Description: "<p>Áo sơ mi cotton thoáng mát.</p>", Price: 300000, Stock: 3, IsActive: true}
	e.db.Create(&p)
	e.db.Exec("INSERT INTO product_category_links (category_id, product_id) VALUES (?, ?)", cat.ID, p.ID)
	for i, r := range []int{5, 4} {
		e.db.Create(&models.ProductReview{StorefrontID: e.sf.ID, ProductID: p.ID, UserID: 7, AuthorName: fmt.Sprintf("Khách %d", i), Rating: r, Body: "Tốt", IsVisible: true})
	}
	e.api("POST", "/publish", nil)

	m := e.seo("/")
	faq, _ := m["faq"].([]any)
	if len(faq) != 1 || faq[0].(map[string]any)["q"] != "Giao hàng bao lâu?" {
		t.Fatalf("FAQ chỉ lấy cặp đủ câu hỏi + trả lời của section đang bật: %v", m["faq"])
	}
	social, _ := m["social"].([]any)
	if len(social) != 2 || m["phone"] != "0901 234 567" {
		t.Fatalf("mạng xã hội chỉ nhận https + số điện thoại: %v %v", m["social"], m["phone"])
	}

	m = e.seo(fmt.Sprintf("/p/%d", p.ID))
	crumbs, _ := m["breadcrumbs"].([]any)
	if len(crumbs) != 3 || crumbs[1].(map[string]any)["path"] != "/c/thoi-trang" || crumbs[2].(map[string]any)["path"] != fmt.Sprintf("/p/%d", p.ID) {
		t.Fatalf("breadcrumb Trang chủ › Danh mục › Sản phẩm: %v", m["breadcrumbs"])
	}
	pr := m["product"].(map[string]any)
	if pr["rating"] != nil {
		t.Fatalf("chưa có mẫu trang sản phẩm hiện đánh giá thì không được đánh dấu số sao: %v", pr["rating"])
	}
	// thêm mẫu sản phẩm có section Đánh giá → số sao THẬT xuất hiện
	tpl := models.StorefrontPage{StorefrontID: e.sf.ID, Slug: "mau-sp", Title: "Mẫu", Kind: models.PageKindProduct, IsVisible: true, PublishedVisible: true,
		PublishedBlocksJSON: marshalBlocks([]StorefrontBlock{blk("rv", "reviews", map[string]interface{}{"source": "auto"})})}
	e.db.Create(&tpl)
	m = e.seo(fmt.Sprintf("/p/%d", p.ID))
	pr = m["product"].(map[string]any)
	rt, _ := pr["rating"].(map[string]any)
	if rt == nil || rt["count"] != float64(2) || rt["value"] != 4.5 {
		t.Fatalf("số sao thật: %v", pr["rating"])
	}
	// section Đánh giá chỉ hiện đánh giá của một sản phẩm khác → sản phẩm này không được đánh dấu
	e.db.Model(&tpl).Update("published_blocks_json", marshalBlocks([]StorefrontBlock{blk("rv", "reviews", map[string]interface{}{"source": "product", "product_id": float64(p.ID + 99)})}))
	m = e.seo(fmt.Sprintf("/p/%d", p.ID))
	if m["product"].(map[string]any)["rating"] != nil {
		t.Fatalf("đánh giá của sản phẩm khác: %v", m["product"])
	}
	// trang tĩnh có breadcrumb 2 cấp; trang chủ không có
	about, aboutSlug := e.newPage("about")
	_ = about
	e.api("POST", "/publish", nil)
	if cs, _ := e.seo("/pages/" + aboutSlug)["breadcrumbs"].([]any); len(cs) != 2 {
		t.Fatalf("breadcrumb trang tĩnh: %v", cs)
	}
	if cs, _ := e.seo("/")["breadcrumbs"].([]any); len(cs) != 0 {
		t.Fatalf("trang chủ không có breadcrumb: %v", cs)
	}
}
