package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"fb-multipage-crm/internal/models"

	"github.com/gin-gonic/gin"
	"github.com/xuri/excelize/v2"
)

func TestSheetNumberParsing(t *testing.T) {
	money := map[string]int64{
		"120000": 120000, "120.000": 120000, "120,000": 120000, "1.200.000 ₫": 1200000, "120.000đ": 120000, "1,200,000.00": 1200000, "1.200.000,50 VNĐ": 1200001,
		"120k": 120000, "1,5 triệu": 1500000, "2tr": 2000000, "99 000": 99000, "0": 0, "120000.00": 120000,
	}
	for in, want := range money {
		if got, ok := parseSheetMoney(in); !ok || got != want {
			t.Errorf("parseSheetMoney(%q) = %d, %v; muốn %d", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "liên hệ", "$12.50", "12 USD", "-5000", "1.2.3", "12.0000", "1e9", "99999999999999"} {
		if got, ok := parseSheetMoney(bad); ok {
			t.Errorf("parseSheetMoney(%q) phải báo lỗi, nhận %d", bad, got)
		}
	}
	for in, want := range map[string]int{"5": 5, "1.000": 1000, "-1": -1, "Không giới hạn": -1, "∞": -1, "Hết hàng": 0} {
		if got, ok := parseSheetStock(in); !ok || got != want {
			t.Errorf("parseSheetStock(%q) = %d, %v", in, got, ok)
		}
	}
	if _, ok := parseSheetStock("2.5"); ok {
		t.Error("tồn kho lẻ phải báo lỗi")
	}
}

func TestGoogleSheetLinks(t *testing.T) {
	id := "1AbCdEfGhIjKlMnOpQrStUvWxYz_0123456789-xyz"
	for in, want := range map[string]string{
		"https://docs.google.com/spreadsheets/d/" + id + "/edit?usp=sharing":      "https://docs.google.com/spreadsheets/d/" + id + "/export?format=csv",
		"https://docs.google.com/spreadsheets/d/" + id + "/edit?gid=12#gid=345":   "https://docs.google.com/spreadsheets/d/" + id + "/export?format=csv&gid=345",
		"https://docs.google.com/spreadsheets/u/1/d/" + id + "/edit#gid=0":        "https://docs.google.com/spreadsheets/d/" + id + "/export?format=csv&gid=0",
		"https://docs.google.com/spreadsheets/d/e/2PACX-" + id + "/pubhtml?gid=7": "https://docs.google.com/spreadsheets/d/e/2PACX-" + id + "/pub?gid=7&output=csv&single=true",
	} {
		if got, err := googleSheetCSVURL(in); err != nil || got != want {
			t.Errorf("%s\n nhận %s (%v)\n muốn %s", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "https://evil.example.com/spreadsheets/d/" + id, "https://docs.google.com.evil.com/spreadsheets/d/" + id, "https://docs.google.com/document/d/" + id, "file:///etc/passwd", "https://docs.google.com/spreadsheets/d/../../x"} {
		if got, err := googleSheetCSVURL(bad); err == nil {
			t.Errorf("%q phải bị từ chối, nhận %s", bad, got)
		}
	}
}

func makeXLSX(t *testing.T, sheets map[string][][]any, order ...string) []byte {
	t.Helper()
	f := excelize.NewFile()
	for i, n := range order {
		if i == 0 {
			_ = f.SetSheetName("Sheet1", n)
		} else if _, err := f.NewSheet(n); err != nil {
			t.Fatal(err)
		}
		for r, row := range sheets[n] {
			ref, _ := excelize.CoordinatesToCellName(1, r+1)
			if err := f.SetSheetRow(n, ref, &row); err != nil {
				t.Fatal(err)
			}
		}
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestReadSheetFile(t *testing.T) {
	data := makeXLSX(t, map[string][][]any{
		"Trống": {},
		"Hàng":  {{"Tên", "Giá", "Mã vạch"}, {"A", 49999.995, 8938501230001.0}, {"B", "120.000", "0123"}, {}, {"C", 1.5e6, ""}},
	}, "Trống", "Hàng")
	d, err := readSheetFile(data, "")
	if err != nil {
		t.Fatal(err)
	}
	if d.Sheet != "Hàng" || len(d.Sheets) != 2 {
		t.Fatalf("phải tự chọn trang có dữ liệu: %+v", d)
	}
	want := "[[Tên Giá Mã vạch] [A 50000.00 8938501230001] [B 120.000 0123] [] [C 1500000]]"
	if got := fmt.Sprint(d.Rows); got != want && got != strings.Replace(want, "50000.00", "49999.99", 1) {
		t.Fatalf("nhận %s", got)
	}
	if _, err := readSheetFile(data, "Không có"); err == nil {
		t.Fatal("trang không tồn tại phải báo lỗi")
	}
	for name, b := range map[string][]byte{"trống": {}, "xls cũ": {0xD0, 0xCF, 0x11, 0xE0, 1}, "zip hỏng": []byte("PK\x03\x04hỏng"), "nhị phân": {0xff, 0xfe, 0x00, 0x41}} {
		if _, err := readSheetFile(b, ""); err == nil {
			t.Errorf("file %s phải báo lỗi", name)
		}
	}
	d, err = readSheetFile([]byte(bomChar+"Tên;Giá\r\n\"Bàn; ghế\";120.000\r\n"), "")
	if err != nil || fmt.Sprint(d.Rows) != "[[Tên Giá] [Bàn; ghế 120.000]]" {
		t.Fatalf("CSV dấu chấm phẩy: %v %v", d, err)
	}
	var big strings.Builder
	big.WriteString("Tên,Giá\n")
	for i := 0; i < maxSheetRows+5; i++ {
		fmt.Fprintf(&big, "SP %d,1000\n", i)
	}
	if d, _ = readSheetFile([]byte(big.String()), ""); !d.Truncated || len(d.Rows) != maxSheetRows+1 {
		t.Fatalf("phải dừng ở %d dòng dữ liệu, nhận %d", maxSheetRows, len(d.Rows)-1)
	}
}

type sheetEnv struct{ *productEnv }

func newSheetEnv(t *testing.T) *sheetEnv {
	e := newProductEnv(t)
	migrateCategories(e.db)
	e.db.Exec("TRUNCATE product_categories, product_category_links, site_subscribers RESTART IDENTITY CASCADE")
	importLimiter.Lock()
	delete(importLimiter.hits, 7)
	importLimiter.Unlock()
	g := e.r.Group("/api/v1/storefront/sites/:id", func(c *gin.Context) { c.Set("user_id", uint(7)) })
	g.GET("/products/export", e.h.ExportProducts)
	g.POST("/products/sheet/preview", e.h.PreviewProductSheet)
	g.POST("/products/sheet/import", e.h.ImportProductSheet)
	g.GET("/orders/export", e.h.ExportOrders)
	g.GET("/subscribers/export", e.h.ExportSubscribers)
	return &sheetEnv{e}
}

type previewOut struct {
	Plan      sheetPlan  `json:"plan"`
	Rows      [][]string `json:"rows"`
	Sheets    []string   `json:"sheets"`
	Truncated bool       `json:"truncated"`
	Error     string     `json:"error"`
}

func (e *sheetEnv) preview(t *testing.T, name string, data []byte) (int, previewOut) {
	t.Helper()
	w, _ := e.upload(e.base()+"/products/sheet/preview", "file", name, data, nil)
	var out previewOut
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func (e *sheetEnv) commit(t *testing.T, rows [][]string, update, publish bool) map[string]any {
	t.Helper()
	w, out := e.do("POST", e.base()+"/products/sheet/import", map[string]any{"rows": rows, "update_existing": update, "publish_new": publish})
	if w.Code != 200 {
		t.Fatalf("import %d %s", w.Code, w.Body.String())
	}
	return out
}

func (e *sheetEnv) export(t *testing.T, path string) *excelize.File {
	t.Helper()
	w, _ := e.do("GET", e.base()+path, nil)
	if w.Code != 200 || w.Header().Get("Content-Type") != xlsxMime {
		t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
	}
	f, err := excelize.OpenReader(bytes.NewReader(w.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (e *sheetEnv) byName(t *testing.T, name string) models.Product {
	t.Helper()
	var p models.Product
	if err := e.db.Where("name = ?", name).First(&p).Error; err != nil {
		t.Fatalf("không có sản phẩm %q: %v", name, err)
	}
	p.Variants = loadVariants(e.db, p.ID)
	return p
}

func TestProductSheetImport(t *testing.T) {
	e := newSheetEnv(t)
	csv := "Danh sách hàng tháng 12\n" +
		"Tên sản phẩm,Giá bán (VNĐ),Tồn kho,Mã SP,Màu,Size,Danh mục,Ảnh,Nhà cung cấp\n" +
		"Bình nước,\"120.000 đ\",15,BN1,,,Gia dụng; Đồ bếp,\"https://a.vn/w_1,h_2/1.jpg,https://a.vn/2.jpg\",X\n" +
		"Áo thun,150k,3,,Đen,M,Áo,,X\n" +
		",160000,,,Đen,L,,,\n" +
		"Áo thun,150000,7,,Trắng,M,,,\n" +
		"Ly sứ,liên hệ,1,,,,,,\n" +
		"Chén,,1,,,,,,\n"
	code, pv := e.preview(t, "hang.csv", []byte(csv))
	if code != 200 {
		t.Fatalf("preview %d %+v", code, pv)
	}
	var n int64
	if e.db.Model(&models.Product{}).Count(&n); n != 0 {
		t.Fatal("xem trước không được lưu")
	}
	got := []string{}
	for _, it := range pv.Plan.Items {
		got = append(got, fmt.Sprintf("%s:%s:%d:%d", it.Name, it.Action, it.Price, it.Variants))
	}
	if s := strings.Join(got, "|"); s != "Bình nước:create:120000:0|Áo thun:create:150000:3|Ly sứ:error:0:0|Chén:error:0:0" {
		t.Fatalf("kế hoạch: %s", s)
	}
	if fmt.Sprint(pv.Plan.Unused) != "[Nhà cung cấp]" || fmt.Sprint(pv.Plan.NewCats) != "[Gia dụng Đồ bếp Áo]" {
		t.Fatalf("cột bỏ qua %v, danh mục mới %v", pv.Plan.Unused, pv.Plan.NewCats)
	}
	out := e.commit(t, pv.Rows, true, false)
	if out["created"] != 2.0 || len(out["failed"].([]any)) != 2 {
		t.Fatalf("%v", out)
	}
	p := e.byName(t, "Bình nước")
	if p.IsActive || p.Price != 120000 || p.Stock != 15 || p.SKU != "BN1" || len(p.Media) != 2 || p.Media[0].URL != "https://a.vn/w_1,h_2/1.jpg" {
		t.Fatalf("%+v", p)
	}
	var links int64
	if e.db.Model(&models.ProductCategoryLink{}).Where("product_id = ?", p.ID).Count(&links); links != 2 {
		t.Fatalf("phải gắn 2 danh mục, có %d", links)
	}
	a := e.byName(t, "Áo thun")
	if len(a.Options) != 2 || a.Options[0].Name != "Màu" || len(a.Variants) != 3 || a.Variants[1].Price != 160000 || a.Variants[1].Stock != -1 || a.Price != 150000 || a.Stock != -1 {
		t.Fatalf("%+v", a)
	}

	// Nhập lại lần nữa: cập nhật, không tạo trùng; tắt "cập nhật" thì bỏ qua
	if out = e.commit(t, pv.Rows, false, false); out["created"] != 0.0 || out["skipped"] != 2.0 {
		t.Fatalf("%v", out)
	}
	if out = e.commit(t, pv.Rows, true, false); out["created"] != 0.0 || out["updated"] != 2.0 {
		t.Fatalf("%v", out)
	}
	if e.db.Model(&models.Product{}).Count(&n); n != 2 {
		t.Fatalf("nhập lại tạo trùng: %d", n)
	}
	if e.db.Model(&models.ProductCategory{}).Count(&n); n != 3 {
		t.Fatalf("danh mục bị trùng: %d", n)
	}
}

func TestProductSheetUpdateKeepsOtherData(t *testing.T) {
	e := newSheetEnv(t)
	w, _ := e.do("POST", e.base()+"/products", map[string]any{"name": "Áo", "description": "<p>Đẹp</p>", "tags": "hot", "is_active": true,
		"media":   []map[string]any{{"type": "image", "url": "https://a.vn/1.jpg", "alt": "bìa"}, {"type": "video", "url": "https://a.vn/v.mp4"}},
		"options": []map[string]any{{"name": "Màu sắc", "values": []string{"Đen", "Trắng"}}},
		"variants": []map[string]any{{"option_values": []string{"Đen"}, "price": 100000, "stock": 5, "sku": "A-D", "cost_price": 1},
			{"option_values": []string{"Trắng"}, "price": 110000, "stock": 6, "sku": "A-T"}}})
	if w.Code != 201 {
		t.Fatal(w.Body.String())
	}
	before := e.byName(t, "Áo")

	// Chỉ có SKU + giá + tồn: sửa đúng biến thể, mọi thứ khác giữ nguyên
	out := e.commit(t, [][]string{{"SKU", "Giá bán", "Tồn kho"}, {"a-t", "125000", ""}, {"A-D", "", "9"}}, true, false)
	if out["updated"] != 1.0 {
		t.Fatalf("%v", out)
	}
	p := e.byName(t, "Áo")
	if p.Variants[0].Price != 100000 || p.Variants[0].Stock != 9 || p.Variants[1].Price != 125000 || p.Variants[1].Stock != 6 || p.Stock != 15 {
		t.Fatalf("%+v", p.Variants)
	}
	if p.Variants[0].ID != before.Variants[0].ID || p.Variants[0].CostPrice != 1 || p.Description != before.Description || p.Tags != "hot" || !p.IsActive || p.MediaJSON != before.MediaJSON {
		t.Fatalf("dữ liệu khác bị đổi: %+v", p)
	}

	// Cột "Màu" khớp nhóm "Màu sắc"; biến thể mới được thêm, biến thể không nhắc tới giữ nguyên; thay ảnh vẫn giữ video
	out = e.commit(t, [][]string{{"Tên", "Màu", "Giá", "Hình ảnh"}, {"áo", "Xanh", "130000", "https://a.vn/9.jpg"}}, true, false)
	if out["updated"] != 1.0 {
		t.Fatalf("%v", out)
	}
	e.db.First(&p, p.ID)
	p.Variants = loadVariants(e.db, p.ID)
	if len(p.Variants) != 3 || p.Variants[2].Title != "Xanh" || len(p.Options) != 1 || len(p.Media) != 2 || p.Media[0].URL != "https://a.vn/9.jpg" || p.Media[1].Type != "video" {
		t.Fatalf("%+v", p)
	}

	// Giá không ghi rõ phân loại thì không được đoán; mã hệ thống của website khác không được đụng tới
	other := models.Storefront{UserID: 8, Slug: "khac", SiteTitle: "Khác"}
	e.db.Create(&other)
	foreign := models.Product{StorefrontID: other.ID, UserID: 8, Name: "Của người khác", Price: 5}
	e.db.Create(&foreign)
	_, pv := e.preview(t, "x.csv", []byte(fmt.Sprintf("Mã hệ thống,Tên sản phẩm,Giá bán\n%d,,999\n%d,Đổi tên,999\n%d,Áo,1\n", foreign.ID, foreign.ID, p.ID)))
	if len(pv.Plan.Items) != 2 || pv.Plan.Items[0].Action != "error" && pv.Plan.Items[0].Action != "create" || pv.Plan.Items[1].Price != 100000 || len(pv.Plan.Items[1].Notes) != 1 {
		b, _ := json.Marshal(pv.Plan)
		t.Fatalf("%s", b)
	}
	e.commit(t, pv.Rows, true, true)
	e.db.First(&foreign, foreign.ID)
	if foreign.Price != 5 || foreign.Name != "Của người khác" {
		t.Fatalf("đã sửa sản phẩm của website khác: %+v", foreign)
	}
	if w, _ := e.do("GET", fmt.Sprintf("/api/v1/storefront/sites/%d/products/export", other.ID), nil); w.Code == 200 {
		t.Fatal("không được xuất website của người khác")
	}
}

func TestProductSheetErrors(t *testing.T) {
	e := newSheetEnv(t)
	if code, pv := e.preview(t, "a.csv", []byte("a,b\n1,2\n")); code != 422 || pv.Error == "" {
		t.Fatalf("%d %+v", code, pv)
	}
	_, pv := e.preview(t, "a.csv", []byte("Tên,Giá,SKU,Màu,Trạng thái\nA,1000,S1,,Đang bán\nB,2000,s1,,\nC,1000,,Đỏ,\nC,1000,,đỏ,\nD,1000,,Đỏ,lạ\n"))
	got := []string{}
	for _, it := range pv.Plan.Items {
		got = append(got, it.Name+":"+it.Action+":"+it.Error+strings.Join(it.Notes, ";"))
	}
	want := []string{"A:create:", "B:error:SKU trùng với dòng 2.", "C:error:Dòng 5: Phân loại trùng với dòng 4."}
	for i, s := range want {
		if got[i] != s {
			t.Fatalf("nhận %q", got)
		}
	}
	if len(got) != 4 || !strings.HasPrefix(got[3], "D:create:") || len(pv.Plan.Items[3].Notes) != 2 {
		t.Fatalf("nhận %q", got)
	}
	// Trang đầu chỉ là ghi chú: tự chọn trang có bảng sản phẩm
	xl := makeXLSX(t, map[string][][]any{"Ghi chú": {{"Hàng của shop"}}, "Hàng": {{"Tên", "Giá"}, {"X", 5000}}}, "Ghi chú", "Hàng")
	if code, pv := e.preview(t, "a.xlsx", xl); code != 200 || pv.Plan.Items[0].Name != "X" {
		t.Fatalf("%d %+v", code, pv)
	}
	// Trạng thái ghi trong bảng thắng lựa chọn chung; sản phẩm không ghi thì theo publish_new
	e.commit(t, pv.Rows, true, false)
	if !e.byName(t, "A").IsActive || e.byName(t, "D").IsActive {
		t.Fatal("sai trạng thái hiển thị")
	}
	// Vượt số sản phẩm tối đa
	var b strings.Builder
	b.WriteString("Tên,Giá\n")
	for i := 0; i < maxProductsPerSite; i++ {
		fmt.Fprintf(&b, "SP %d,1000\n", i)
	}
	_, pv = e.preview(t, "a.csv", []byte(b.String()))
	out := e.commit(t, pv.Rows, true, false)
	if out["created"] != float64(maxProductsPerSite-2) || len(out["failed"].([]any)) != 2 {
		t.Fatalf("created %v, failed %d", out["created"], len(out["failed"].([]any)))
	}
}

func TestProductSheetRoundTrip(t *testing.T) {
	e := newSheetEnv(t)
	long := "<p>" + strings.Repeat("dài ", 12000) + "</p>"
	for _, b := range []map[string]any{
		{"name": "=1+1", "price": 120000, "compare_price": 150000, "stock": 0, "sku": "007", "barcode": "0893", "description": long, "tags": "a, b", "is_active": true,
			"media": []map[string]any{{"type": "image", "url": "https://a.vn/1.jpg"}, {"type": "video", "url": "https://a.vn/v.mp4"}, {"type": "image", "url": "https://a.vn/2.jpg"}}, "seo_title": "T", "source_url": "https://x.vn/1"},
		{"name": "Áo", "description": "<h2>Áo</h2><p>x</p>", "options": []map[string]any{{"name": "Màu", "values": []string{"Đen", "Trắng"}}, {"name": "Size", "values": []string{"M"}}},
			"variants": []map[string]any{{"option_values": []string{"Đen", "M"}, "price": 1000, "stock": -1, "image_url": "https://a.vn/d.jpg"}, {"option_values": []string{"Trắng", "M"}, "price": 2000, "stock": 3, "sku": "T"}}},
	} {
		if w, _ := e.do("POST", e.base()+"/products", b); w.Code != 201 {
			t.Fatal(w.Body.String())
		}
	}
	snap := func() string {
		var ps []models.Product
		e.db.Order("id").Find(&ps)
		for i := range ps {
			ps[i].Variants = loadVariants(e.db, ps[i].ID)
			ps[i].UpdatedAt = time.Time{}
			for k := range ps[i].Variants {
				ps[i].Variants[k].UpdatedAt = time.Time{}
			}
		}
		b, _ := json.Marshal(ps)
		return string(b)
	}
	before := snap()
	w, _ := e.do("GET", e.base()+"/products/export", nil)
	code, pv := e.preview(t, "x.xlsx", w.Body.Bytes())
	if code != 200 || len(pv.Plan.Items) != 2 || len(pv.Plan.Unused) != 0 {
		t.Fatalf("%d %+v", code, pv.Plan)
	}
	if out := e.commit(t, pv.Rows, true, true); out["updated"] != 2.0 {
		t.Fatalf("%v", out)
	}
	if after := snap(); after != before {
		t.Fatalf("xuất rồi nhập lại phải không đổi gì:\n%.1500s\n%.1500s", before, after)
	}
	// File mẫu phải nhập được
	w, _ = e.do("GET", e.base()+"/products/export?template=1", nil)
	if _, pv = e.preview(t, "mau.xlsx", w.Body.Bytes()); len(pv.Plan.Items) != 2 || pv.Plan.Items[0].Variants != 2 || pv.Plan.Items[0].Error+pv.Plan.Items[1].Error != "" {
		t.Fatalf("file mẫu: %+v", pv)
	}
}

func TestGoogleSheetFetch(t *testing.T) {
	e := newSheetEnv(t)
	mode := "ok"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case mode == "private" && r.URL.Path != "/login":
			http.Redirect(w, r, "/login", http.StatusFound)
		case mode == "private":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, "<html>Sign in</html>")
		case mode == "404":
			w.WriteHeader(404)
		default:
			w.Header().Set("Content-Type", "text/csv")
			fmt.Fprintf(w, "Tên,Giá\nTừ sheet %s,\"120.000 ₫\"\n", r.URL.Query().Get("gid"))
		}
	}))
	defer srv.Close()
	oldBase, oldClient, oldPorts := googleSheetBase, sheetFetchClient, allowCustomFetchPorts
	googleSheetBase, sheetFetchClient, allowCustomFetchPorts = srv.URL, func() *http.Client { return srv.Client() }, true
	defer func() { googleSheetBase, sheetFetchClient, allowCustomFetchPorts = oldBase, oldClient, oldPorts }()

	link := map[string]string{"url": "https://docs.google.com/spreadsheets/d/1AbCdEfGhIjKlMnOpQrStUvWxYz/edit#gid=42"}
	get := func() (int, previewOut) {
		w, _ := e.upload(e.base()+"/products/sheet/preview", "none", "x", nil, link)
		var out previewOut
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	if code, out := get(); code != 200 || out.Plan.Items[0].Name != "Từ sheet 42" || out.Plan.Items[0].Price != 120000 {
		t.Fatalf("%d %+v", code, out)
	}
	mode = "private"
	if code, out := get(); code != 422 || !strings.Contains(out.Error, "riêng tư") {
		t.Fatalf("%d %+v", code, out)
	}
	mode = "404"
	if code, out := get(); code != 422 || !strings.Contains(out.Error, "Không tìm thấy") {
		t.Fatalf("%d %+v", code, out)
	}
}

func TestExportOrdersAndSubscribers(t *testing.T) {
	e := newSheetEnv(t)
	at := time.Date(2026, 12, 24, 20, 30, 0, 0, time.UTC) // 03:30 ngày 25 giờ Việt Nam
	for i, st := range []string{"new", "completed"} {
		o := ShopOrder{StorefrontID: e.sf.ID, UserID: 7, Code: fmt.Sprintf("DH%d", i), AccessToken: "x", CustomerName: "=HYPERLINK(\"http://x\")", Phone: "0912345678", Status: st,
			PaymentMethod: "cod", PaymentStatus: "unpaid", Total: 250000, CreatedAt: at,
			ItemsJSON: `[{"name":"Áo","variant_title":"Đen","price":100000,"qty":2,"line_total":200000},{"name":"Mũ","price":50000,"qty":1,"line_total":50000}]`}
		if err := e.db.Create(&o).Error; err != nil {
			t.Fatal(err)
		}
	}
	f := e.export(t, "/orders/export?status=completed")
	rows, _ := f.GetRows("Đơn hàng")
	if len(rows) != 2 || rows[1][0] != "DH1" || rows[1][1] != "25/12/2026 03:30" || rows[1][2] != "Hoàn thành" || rows[1][3] != "=HYPERLINK(\"http://x\")" || rows[1][4] != "0912345678" || rows[1][8] != "Áo (Đen) x2\nMũ x1" || rows[1][13] != "250,000" {
		t.Fatalf("%q", rows)
	}
	if fm, _ := f.GetCellFormula("Đơn hàng", "D2"); fm != "" {
		t.Fatal("chữ khách nhập không được thành công thức")
	}
	if rows, _ = f.GetRows("Chi tiết sản phẩm"); len(rows) != 3 {
		t.Fatalf("%q", rows)
	}
	e.db.Create(&SiteSubscriber{StorefrontID: e.sf.ID, Email: "a@b.vn"})
	if rows, _ = e.export(t, "/subscribers/export").GetRows("Email đăng ký"); len(rows) != 2 || rows[1][0] != "a@b.vn" {
		t.Fatalf("%q", rows)
	}
}
