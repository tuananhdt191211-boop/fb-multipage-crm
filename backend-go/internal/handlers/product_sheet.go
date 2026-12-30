package handlers

// Nhập / xuất sản phẩm bằng bảng tính (docs/sheet-import-export.md).
//   - Xuất: mỗi biến thể một dòng; file xuất ra sửa xong nhập lại được (khớp theo cột "Mã hệ thống").
//   - Nhập 2 bước: XEM TRƯỚC (đọc file / link, không lưu) → giao diện gửi lại đúng các dòng đã đọc để LƯU. Cả hai bước dùng chung planProductSheet
//     nên những gì xem trước là những gì được lưu.
//   - Nguyên tắc an toàn: ô trống = giữ nguyên dữ liệu đang có; biến thể không có trong bảng thì giữ nguyên; giá không đọc được là lỗi
//     (không bao giờ tự thành 0đ); sản phẩm mới để ẨN trừ khi chủ shop chọn khác.

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"fb-multipage-crm/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Cột của bảng sản phẩm: tên cột sau normHeader (bỏ dấu, bỏ khoảng trắng). Tên đầu tiên trong mỗi nhóm là tên dùng khi xuất.
var productSheetCols = map[string][]string{
	"id":       {"mahethong"},
	"name":     {"tensanpham", "ten", "tenhang", "tenhanghoa", "tenmathang", "sanpham", "name", "title", "productname", "product"},
	"price":    {"giaban", "gia", "giabanle", "giale", "dongia", "giakhuyenmai", "price", "saleprice", "variantprice"},
	"compare":  {"giagoc", "giathitruong", "gianiemyet", "giachuagiam", "compareprice", "compareatprice", "variantcompareatprice"},
	"cost":     {"gianhap", "giavon", "cost", "costprice", "costperitem"},
	"stock":    {"tonkho", "ton", "soluong", "soluongton", "sl", "kho", "stock", "quantity", "qty", "inventory", "variantinventoryqty"},
	"sku":      {"sku", "masanpham", "mahang", "masp", "mahanghoa", "variantsku"},
	"barcode":  {"mavach", "barcode", "variantbarcode"},
	"images":   {"linkanh", "anh", "hinhanh", "hinh", "anhsanpham", "image", "images", "imageurl", "imagesrc", "linkhinhanh"},
	"desc":     {"mota", "motasanpham", "chitiet", "noidung", "description", "body", "bodyhtml"},
	"cats":     {"danhmuc", "nhomhang", "loaisanpham", "category", "categories", "productcategory", "type"},
	"tags":     {"the", "tag", "tags", "nhan"},
	"active":   {"trangthai", "hienthi", "status", "active", "published"},
	"source":   {"linknguon", "nguonhang", "sourceurl"},
	"seotitle": {"tieudeseo", "seotitle"},
	"seodesc":  {"motaseo", "seodescription"},
	"varimage": {"anhphanloai", "anhbienthe", "variantimage"},
	"opt1name": {"tenphanloai1", "option1name"},
	"opt1":     {"giatri1", "option1value"},
	"opt2name": {"tenphanloai2", "option2name"},
	"opt2":     {"giatri2", "option2value"},
	"opt3name": {"tenphanloai3", "option3name"},
	"opt3":     {"giatri3", "option3value"},
}

// optionKind: cột "Màu", "Size"... trong bảng tính thường gặp được hiểu là phân loại; trả về loại để khớp "Màu" với "Màu sắc"
func optionKind(name string) string {
	switch normHeader(name) {
	case "mau", "mausac", "color", "colour":
		return "color"
	case "size", "kichco", "kichthuoc", "co":
		return "size"
	case "phanloai", "bienthe", "loai", "variant", "variation":
		return "type"
	}
	return ""
}

var parenRe = regexp.MustCompile(`\([^)]*\)`)

type productSheetHeader struct {
	row    int            // vị trí dòng tiêu đề
	cols   map[string]int // khoá cột → vị trí
	loose  []looseOption  // cột "Màu", "Size"...
	Used   []string       // tên cột nhận ra
	Unused []string       // tên cột bỏ qua
}

type looseOption struct {
	name string
	col  int
}

func detectProductHeader(rows [][]string) (*productSheetHeader, string) {
	for ri := 0; ri < len(rows) && ri < 15; ri++ {
		h := &productSheetHeader{row: ri, cols: map[string]int{}}
		for ci, raw := range rows[ri] {
			if raw == "" {
				continue
			}
			n := normHeader(parenRe.ReplaceAllString(raw, ""))
			found := ""
			for key, syn := range productSheetCols {
				for _, s := range syn {
					if s == n {
						found = key
					}
				}
			}
			_, dup := h.cols[found]
			switch {
			case found != "" && !dup:
				h.cols[found] = ci
				h.Used = append(h.Used, raw)
			case found == "" && optionKind(raw) != "" && len(h.loose) < maxOptionGroups:
				h.loose = append(h.loose, looseOption{truncRunes(raw, 40), ci})
				h.Used = append(h.Used, raw)
			default:
				h.Unused = append(h.Unused, truncRunes(raw, 60))
			}
		}
		_, name := h.cols["name"]
		_, id := h.cols["id"]
		_, sku := h.cols["sku"]
		if len(h.Used) >= 2 && (name || id || sku) {
			if h.Unused == nil {
				h.Unused = []string{}
			}
			return h, ""
		}
	}
	return nil, "Không tìm thấy dòng tiêu đề cột. Bảng cần có cột \"Tên sản phẩm\" và \"Giá bán\" (bấm Tải file mẫu để xem cách đặt cột)."
}

// ----------------------------------------------------------------- Đọc giá trị trong ô

var (
	groupedNumRe = regexp.MustCompile(`^\d{1,3}(?:[.,\s]\d{3})+(?:[.,]\d{1,2})?$`)
	simpleNumRe  = regexp.MustCompile(`^\d+(?:[.,]\d{1,2})?$`)
	shortNumRe   = regexp.MustCompile(`^(\d+(?:[.,]\d{1,3})?)\s*(k|nghìn|ngàn|tr|triệu)$`)
)

// parseSheetNumber hiểu "120000", "120.000", "1,200,000.00". Không đoán: không rõ thì trả false.
func parseSheetNumber(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	if !groupedNumRe.MatchString(s) && !simpleNumRe.MatchString(s) {
		return 0, false
	}
	dec := ""
	if i := strings.LastIndexAny(s, ".,"); i >= 0 && len(s)-i-1 <= 2 {
		s, dec = s[:i], "."+s[i+1:]
	}
	f, err := strconv.ParseFloat(strings.NewReplacer(".", "", ",", "", " ", "").Replace(s)+dec, 64)
	if neg {
		f = -f
	}
	return f, err == nil
}

// parseSheetMoney đọc giá VND: "120.000đ", "120k", "1,5 triệu"
func parseSheetMoney(raw string) (int64, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	for _, u := range []string{"vnđ", "vnd", "đồng", "₫", "đ"} {
		s = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(s, u), u))
	}
	mul := 1.0
	var f float64
	var ok bool
	if m := shortNumRe.FindStringSubmatch(s); m != nil {
		mul = 1000
		if strings.HasPrefix(m[2], "tr") {
			mul = 1e6
		}
		v, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64)
		f, ok = v, err == nil
	} else {
		f, ok = parseSheetNumber(s)
	}
	f *= mul
	if !ok || f < 0 || f > 10000000000 {
		return 0, false
	}
	return int64(f + 0.5), true
}

func parseSheetStock(raw string) (int, bool) {
	switch n := normHeader(raw); {
	case raw == "∞" || n == "khonggioihan" || n == "unlimited" || n == "vohan":
		return -1, true
	case n == "hethang":
		return 0, true
	}
	f, ok := parseSheetNumber(raw)
	if !ok || f != float64(int64(f)) || f < -1 || f > 1000000 {
		return 0, false
	}
	return int(f), true
}

func parseSheetActive(raw string) (active, ok bool) {
	switch normHeader(raw) {
	case "dangban", "hien", "hienthi", "dangbanhang", "co", "yes", "true", "1", "x", "active", "ban", "conhang", "published":
		return true, true
	case "an", "khong", "no", "false", "0", "hidden", "draft", "nhap", "ngungban", "ngung", "tamngung", "tamngungban", "archived", "inactive":
		return false, true
	}
	return false, false
}

// splitImageCell tách nhiều link ảnh trong một ô. Dấu phẩy có thể nằm TRONG link nên chỉ tách khi phía sau là một link mới.
func splitImageCell(raw string) (urls []string, bad int) {
	s := strings.NewReplacer(",http", "\nhttp", ";http", "\nhttp", ",/", "\n/", ";/", "\n/", "|", "\n").Replace(raw)
	for _, p := range strings.Fields(s) {
		p = strings.Trim(p, ",;")
		if p == "" {
			continue
		}
		if u := safeMediaURL(p); u != "" {
			urls = append(urls, u)
		} else {
			bad++
		}
	}
	return dedupeStrings(urls, maxProductMedia), bad
}

// mergeImages thay bộ ảnh theo bảng tính, giữ chữ mô tả của ảnh cũ và giữ nguyên video.
func mergeImages(old []models.ProductMedia, urls []string) []models.ProductMedia {
	alt := map[string]string{}
	var cur []string
	var videos []models.ProductMedia
	for _, m := range old {
		if m.Type == "image" {
			alt[m.URL] = m.Alt
			cur = append(cur, m.URL)
		} else {
			videos = append(videos, m)
		}
	}
	if strings.Join(cur, "\n") == strings.Join(urls, "\n") {
		return old // không đổi: giữ đúng thứ tự ảnh xen video
	}
	out := make([]models.ProductMedia, 0, len(urls)+len(videos))
	for _, u := range urls {
		if len(out)+len(videos) >= maxProductMedia {
			break
		}
		out = append(out, models.ProductMedia{Type: "image", URL: u, Alt: alt[u]})
	}
	return append(out, videos...)
}

// ----------------------------------------------------------------- Lập kế hoạch nhập

type sheetItem struct {
	Line      int      `json:"line"`   // dòng đầu tiên của sản phẩm trong bảng
	Action    string   `json:"action"` // create | update | error
	ProductID uint     `json:"product_id"`
	Name      string   `json:"name"`
	Price     int64    `json:"price"`
	Stock     int      `json:"stock"`
	SKU       string   `json:"sku"`
	ImageURL  string   `json:"image_url"`
	Variants  int      `json:"variants"`
	Error     string   `json:"error"`
	Notes     []string `json:"notes"`

	rows    []int // vị trí dòng trong bảng
	base    *models.Product
	req     productReq
	cats    []string // tên danh mục muốn gắn (nil = giữ nguyên)
	hasStat bool     // bảng có ghi trạng thái cho sản phẩm này
}

type sheetPlan struct {
	Items   []*sheetItem `json:"items"`
	Used    []string     `json:"used_columns"`
	Unused  []string     `json:"unused_columns"`
	NewCats []string     `json:"new_categories"`
}

type sheetPlanner struct {
	rows     [][]string
	head     *productSheetHeader
	variants map[uint][]models.ProductVariant
}

func (p *sheetPlanner) cell(ri int, key string) string {
	if ci, ok := p.head.cols[key]; ok && ci < len(p.rows[ri]) {
		return p.rows[ri][ci]
	}
	return ""
}

type optPair struct{ name, value string }

// options đọc phân loại của một dòng; explicit = lấy từ cột "Giá trị 1..3" (không phải cột "Màu", "Size" tự do)
func (p *sheetPlanner) options(ri int) (out []optPair, explicit bool) {
	for _, k := range []string{"opt1", "opt2", "opt3"} {
		if v := p.cell(ri, k); v != "" {
			out = append(out, optPair{p.cell(ri, k+"name"), v})
		}
	}
	if len(out) > 0 {
		return out, true
	}
	for _, l := range p.head.loose {
		if l.col < len(p.rows[ri]) && p.rows[ri][l.col] != "" {
			out = append(out, optPair{l.name, p.rows[ri][l.col]})
		}
	}
	return out, false
}

// planProductSheet đọc các dòng và quyết định từng sản phẩm sẽ được tạo mới, cập nhật hay báo lỗi. lock = true khi gọi trong giao dịch lưu:
// khoá các sản phẩm của website để đơn hàng đặt cùng lúc không bị ghi đè tồn kho.
func planProductSheet(db *gorm.DB, sf *models.Storefront, rows [][]string, lock bool) (*sheetPlan, string, error) {
	head, msg := detectProductHeader(rows)
	if msg != "" {
		return nil, msg, nil
	}
	q := db.Where("storefront_id = ?", sf.ID).Order("id ASC")
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var products []models.Product
	if err := q.Find(&products).Error; err != nil {
		return nil, "", err
	}
	var vars []models.ProductVariant
	if err := db.Where("storefront_id = ?", sf.ID).Order("position ASC, id ASC").Find(&vars).Error; err != nil {
		return nil, "", err
	}
	var cats []models.ProductCategory
	if err := db.Where("storefront_id = ?", sf.ID).Find(&cats).Error; err != nil {
		return nil, "", err
	}

	p := &sheetPlanner{rows: rows, head: head, variants: map[uint][]models.ProductVariant{}}
	byID := map[uint]*models.Product{}
	type hit struct {
		id uint
		n  int // số sản phẩm khác nhau trùng khoá: >1 là mơ hồ, không khớp
	}
	bySKU, byName := map[string]hit{}, map[string]hit{}
	put := func(m map[string]hit, k string, id uint) {
		if k = strings.ToLower(strings.TrimSpace(k)); k == "" {
			return
		}
		if h, ok := m[k]; !ok {
			m[k] = hit{id, 1}
		} else if h.id != id {
			m[k] = hit{h.id, h.n + 1}
		}
	}
	for i := range products {
		pr := &products[i]
		byID[pr.ID] = pr
		put(bySKU, pr.SKU, pr.ID)
		put(byName, pr.Name, pr.ID)
	}
	for _, v := range vars {
		p.variants[v.ProductID] = append(p.variants[v.ProductID], v)
		put(bySKU, v.SKU, v.ProductID)
	}
	find := func(ri int) *models.Product {
		if n, err := strconv.ParseUint(p.cell(ri, "id"), 10, 32); err == nil && byID[uint(n)] != nil {
			return byID[uint(n)]
		}
		if h := bySKU[strings.ToLower(p.cell(ri, "sku"))]; h.n == 1 {
			return byID[h.id]
		}
		if h := byName[strings.ToLower(p.cell(ri, "name"))]; h.n == 1 {
			return byID[h.id]
		}
		return nil
	}

	// Gom các dòng của cùng một sản phẩm (mỗi biến thể một dòng)
	plan := &sheetPlan{Items: []*sheetItem{}, Used: head.Used, Unused: head.Unused, NewCats: []string{}}
	groups := map[string]*sheetItem{}
	var last *sheetItem
	for ri := head.row + 1; ri < len(rows); ri++ {
		if blankRow(rows[ri]) {
			continue
		}
		name, id := p.cell(ri, "name"), p.cell(ri, "id")
		opts, _ := p.options(ri)
		base := find(ri)
		if base == nil && name == "" && id == "" && len(opts) > 0 && last != nil { // dòng biến thể để trống tên: thuộc sản phẩm phía trên
			last.rows = append(last.rows, ri)
			continue
		}
		key := fmt.Sprintf("row:%d", ri)
		switch {
		case base != nil:
			key = fmt.Sprintf("p:%d", base.ID)
		case id != "":
			key = "id:" + id
		case name != "" && len(opts) > 0:
			key = "name:" + strings.ToLower(name)
		}
		it := groups[key]
		if it == nil {
			it = &sheetItem{Line: ri + 1, base: base, Action: "create", Notes: []string{}}
			if base != nil {
				it.Action, it.ProductID = "update", base.ID
			}
			groups[key] = it
			plan.Items = append(plan.Items, it)
		}
		it.rows = append(it.rows, ri)
		last = it
	}

	catByName := map[string]bool{}
	for _, c := range cats {
		catByName[strings.ToLower(c.Name)] = true
	}
	newCat := map[string]bool{}
	created, newSKU := 0, map[string]int{}
	for _, it := range plan.Items {
		it.Error = p.build(it, catByName)
		if it.Name == "" {
			it.Name = p.cell(it.rows[0], "name")
		}
		if it.Error == "" && it.base == nil {
			if created++; len(products)+created > maxProductsPerSite {
				it.Error = fmt.Sprintf("Website chỉ chứa tối đa %d sản phẩm.", maxProductsPerSite)
			}
			if k := strings.ToLower(it.SKU); it.Error == "" && k != "" {
				if line, dup := newSKU[k]; dup {
					it.Error = fmt.Sprintf("SKU trùng với dòng %d.", line)
				} else {
					newSKU[k] = it.Line
				}
			}
		}
		if it.Error != "" {
			it.Action = "error"
			continue
		}
		for _, n := range it.cats {
			if k := strings.ToLower(n); !catByName[k] && !newCat[k] {
				newCat[k] = true
				plan.NewCats = append(plan.NewCats, n)
			}
		}
	}
	if len(plan.Items) == 0 {
		return nil, "Bảng chưa có dòng sản phẩm nào dưới dòng tiêu đề.", nil
	}
	if len(cats)+len(plan.NewCats) > maxCategoriesPerSite {
		return nil, fmt.Sprintf("Bảng tạo thêm %d danh mục, vượt quá tối đa %d danh mục của website.", len(plan.NewCats), maxCategoriesPerSite), nil
	}
	return plan, "", nil
}

func (p *sheetPlanner) splitCategories(raw string, known map[string]bool) []string {
	parts := []string{raw}
	if !known[strings.ToLower(raw)] { // tên danh mục có thể chứa dấu phẩy: khớp nguyên cụm trước
		sep := ","
		if strings.ContainsAny(raw, ";|\n") {
			sep = ";|\n"
		}
		parts = strings.FieldsFunc(raw, func(r rune) bool { return strings.ContainsRune(sep, r) })
	}
	seen, out := map[string]bool{}, []string{}
	for _, s := range parts {
		s = plainLine(s, maxCategoryNameRunes)
		if k := strings.ToLower(s); s != "" && !seen[k] {
			seen[k] = true
			out = append(out, s)
		}
	}
	return out
}

// build dựng yêu cầu lưu cho một sản phẩm từ các dòng của nó. Trả về thông báo lỗi (rỗng = hợp lệ).
func (p *sheetPlanner) build(it *sheetItem, knownCats map[string]bool) string {
	at := func(ri int) string { return fmt.Sprintf("Dòng %d: ", ri+1) }
	// Thông tin chung: lấy ô không trống đầu tiên trong các dòng của sản phẩm
	first := func(key string) string {
		for _, ri := range it.rows {
			if v := p.cell(ri, key); v != "" {
				return v
			}
		}
		return ""
	}
	r := &it.req
	var existing []models.ProductVariant
	var opts []models.ProductOption
	if b := it.base; b != nil {
		active := b.IsActive
		*r = productReq{Name: b.Name, Description: descriptionOut(b.Description), Price: b.Price, ComparePrice: b.ComparePrice, Media: b.Media, ImageURL: b.ImageURL,
			Stock: b.Stock, IsActive: &active, SortOrder: b.SortOrder, SKU: b.SKU, Barcode: b.Barcode, CostPrice: b.CostPrice, SourceURL: b.SourceURL, Tags: b.Tags}
		if len(b.Options) > 0 && len(p.variants[b.ID]) > 0 { // cùng quy tắc với lúc đặt hàng: có cả nhóm phân loại lẫn biến thể
			existing = p.variants[b.ID]
			for _, o := range b.Options {
				opts = append(opts, models.ProductOption{Name: o.Name, Values: append([]string{}, o.Values...)})
			}
		}
	} else {
		r.Stock = -1
	}
	for key, dst := range map[string]*string{"name": &r.Name, "desc": &r.Description, "source": &r.SourceURL, "tags": &r.Tags} {
		if v := first(key); v != "" {
			*dst = v
		}
	}
	if r.Name == "" {
		return "Thiếu tên sản phẩm."
	}
	it.Name = r.Name
	if v := first("source"); v != "" && cleanSourceURL(v) == "" {
		it.Notes = append(it.Notes, "Link nguồn không hợp lệ nên bỏ qua.")
		r.SourceURL = ""
		if it.base != nil {
			r.SourceURL = it.base.SourceURL
		}
	}
	if v := first("seotitle"); v != "" {
		r.SEOTitle = &v
	}
	if v := first("seodesc"); v != "" {
		r.SEODescription = &v
	}
	if v := first("images"); v != "" {
		urls, bad := splitImageCell(v)
		if bad > 0 {
			it.Notes = append(it.Notes, "Có ô ảnh không phải link (http...) nên bỏ qua.")
		}
		if len(urls) > 0 {
			r.Media = mergeImages(r.Media, urls)
		}
	}
	if v := first("active"); v != "" {
		if a, ok := parseSheetActive(v); ok {
			r.IsActive, it.hasStat = &a, true
		} else {
			it.Notes = append(it.Notes, fmt.Sprintf("Không hiểu trạng thái \"%s\" nên bỏ qua (dùng: Đang bán hoặc Ẩn).", truncRunes(v, 40)))
		}
	}
	if v := first("cats"); v != "" {
		it.cats = p.splitCategories(v, knownCats)
	}

	// Số tiền và tồn kho của một dòng; con trỏ nil = ô trống
	type nums struct {
		price, compare, cost *int64
		stock                *int
	}
	readNums := func(ri int) (n nums, msg string) {
		for _, f := range []struct {
			key, label string
			dst        **int64
		}{{"price", "Giá bán", &n.price}, {"compare", "Giá gốc", &n.compare}, {"cost", "Giá nhập", &n.cost}} {
			v := p.cell(ri, f.key)
			if v == "" {
				continue
			}
			m, ok := parseSheetMoney(v)
			if !ok {
				return n, at(ri) + fmt.Sprintf("%s \"%s\" không đọc được (nhập số tiền VND, vd. 120000).", f.label, truncRunes(v, 40))
			}
			*f.dst = &m
		}
		if v := p.cell(ri, "stock"); v != "" {
			s, ok := parseSheetStock(v)
			if !ok {
				return n, at(ri) + fmt.Sprintf("Tồn kho \"%s\" không đọc được (nhập số nguyên, -1 nếu không giới hạn).", truncRunes(v, 40))
			}
			n.stock = &s
		}
		return n, ""
	}

	// Dòng nào là biến thể?
	variantRows := false
	for _, ri := range it.rows {
		o, explicit := p.options(ri)
		if len(o) > 0 && (explicit || len(it.rows) > 1 || len(existing) > 0) {
			variantRows = true
		} else if len(o) > 0 {
			it.Notes = append(it.Notes, "Chỉ có một dòng nên cột phân loại (Màu, Size...) được bỏ qua.")
		}
	}

	if !variantRows && len(existing) == 0 { // sản phẩm thường
		if len(it.rows) > 1 {
			return fmt.Sprintf("Sản phẩm xuất hiện nhiều lần trong bảng (dòng %d và %d).", it.rows[0]+1, it.rows[1]+1)
		}
		n, msg := readNums(it.rows[0])
		if msg != "" {
			return msg
		}
		if n.price == nil && it.base == nil {
			return "Thiếu giá bán."
		}
		setInt64(&r.Price, n.price)
		setInt64(&r.ComparePrice, n.compare)
		setInt64(&r.CostPrice, n.cost)
		if n.stock != nil {
			r.Stock = *n.stock
		}
		if v := first("sku"); v != "" {
			r.SKU = v
		}
		if v := first("barcode"); v != "" {
			r.Barcode = v
		}
		if msg := r.normalize(); msg != "" {
			return msg
		}
		it.Price, it.Stock, it.SKU, it.ImageURL = r.Price, r.Stock, r.SKU, r.ImageURL
		return ""
	}

	// Sản phẩm có biến thể: bắt đầu từ các biến thể đang có rồi sửa / thêm theo từng dòng
	list := make([]variantReq, 0, len(existing)+len(it.rows))
	for _, v := range existing {
		list = append(list, variantReq{ID: v.ID, OptionValues: v.OptionValues(len(opts)), SKU: v.SKU, Barcode: v.Barcode, Price: v.Price, ComparePrice: v.ComparePrice,
			CostPrice: v.CostPrice, Stock: v.Stock, ImageURL: v.ImageURL})
	}
	if len(opts) == 0 { // nhóm phân loại lấy từ dòng biến thể đầu tiên
		for _, ri := range it.rows {
			if pairs, _ := p.options(ri); len(pairs) > 0 {
				for k, o := range pairs {
					name := o.name
					if name == "" {
						name = fmt.Sprintf("Phân loại %d", k+1)
					}
					opts = append(opts, models.ProductOption{Name: name})
				}
				break
			}
		}
	}
	touched := map[int]int{} // biến thể → dòng đã sửa nó (bắt trùng dòng)
	for _, ri := range it.rows {
		n, msg := readNums(ri)
		if msg != "" {
			return msg
		}
		pairs, _ := p.options(ri)
		idx := -1
		if len(pairs) == 0 {
			sku := p.cell(ri, "sku")
			for i, v := range list {
				if sku != "" && strings.EqualFold(v.SKU, sku) {
					if idx >= 0 {
						return at(ri) + "SKU này thuộc nhiều phân loại, hãy ghi rõ phân loại."
					}
					idx = i
				}
			}
			if idx < 0 {
				if len(it.rows) > 1 && len(existing) == 0 {
					return at(ri) + "Thiếu giá trị phân loại (Màu, Size...)."
				}
				if n != (nums{}) {
					it.Notes = append(it.Notes, "Sản phẩm có phân loại: giá và tồn kho phải ghi ở dòng của từng phân loại, nên giữ nguyên.")
				}
				continue
			}
		} else {
			vals, msg := alignOptions(opts, pairs)
			if msg != "" {
				return at(ri) + msg
			}
			for i, v := range list {
				if variantKey(v.OptionValues) == variantKey(vals) {
					idx = i
				}
			}
			if idx < 0 {
				nv := variantReq{OptionValues: vals, Price: -1, Stock: -1}
				if it.base != nil && len(existing) == 0 { // sản phẩm thường đang chuyển sang có phân loại: ô giá trống thì lấy giá hiện tại
					nv.Price, nv.ComparePrice, nv.CostPrice = it.base.Price, it.base.ComparePrice, it.base.CostPrice
				}
				list = append(list, nv)
				idx = len(list) - 1
				for k, v := range vals {
					opts[k].Values = append(opts[k].Values, v) // trùng thì cleanProductOptions khử
				}
			}
		}
		if line, dup := touched[idx]; dup {
			return at(ri) + fmt.Sprintf("Phân loại trùng với dòng %d.", line)
		}
		touched[idx] = ri + 1
		v := &list[idx]
		setInt64(&v.Price, n.price)
		setInt64(&v.ComparePrice, n.compare)
		setInt64(&v.CostPrice, n.cost)
		if n.stock != nil {
			v.Stock = *n.stock
		}
		if v.Price < 0 {
			return at(ri) + "Thiếu giá bán."
		}
		if s := p.cell(ri, "sku"); s != "" {
			v.SKU = s
		}
		if s := p.cell(ri, "barcode"); s != "" {
			v.Barcode = s
		}
		if s := safeMediaURL(p.cell(ri, "varimage")); s != "" {
			v.ImageURL = s
		}
	}
	r.Options, r.Variants = &opts, &list
	if msg := r.normalize(); msg != "" {
		return msg
	}
	it.Price, _, _, it.Stock = aggregateVariants(r.vars)
	it.SKU, it.ImageURL, it.Variants = r.SKU, r.ImageURL, len(r.vars)
	return ""
}

func setInt64(dst *int64, v *int64) {
	if v != nil {
		*dst = *v
	}
}

// alignOptions xếp giá trị phân loại của một dòng theo đúng thứ tự nhóm của sản phẩm: khớp theo tên, theo loại (Màu = Màu sắc = Color), rồi theo vị trí.
func alignOptions(opts []models.ProductOption, pairs []optPair) ([]string, string) {
	if len(pairs) != len(opts) {
		names := make([]string, len(opts))
		for i, o := range opts {
			names[i] = o.Name
		}
		return nil, fmt.Sprintf("Cần đủ %d phân loại: %s.", len(opts), strings.Join(names, ", "))
	}
	vals := make([]string, len(opts))
	for i, o := range opts {
		for _, pr := range pairs {
			if pr.name != "" && (normHeader(pr.name) == normHeader(o.Name) || (optionKind(pr.name) != "" && optionKind(pr.name) == optionKind(o.Name))) {
				vals[i] = truncRunes(pr.value, 60)
			}
		}
	}
	matched := 0
	for _, v := range vals {
		if v != "" {
			matched++
		}
	}
	if matched == len(opts) {
		return vals, ""
	}
	if matched > 0 {
		return nil, "Tên phân loại không khớp với các dòng khác của sản phẩm."
	}
	for i, pr := range pairs {
		vals[i] = truncRunes(pr.value, 60)
	}
	return vals, ""
}

// ----------------------------------------------------------------- API nhập

func (h *StorefrontHandler) sheetImportAllowed(c *gin.Context) (*models.Storefront, bool) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return nil, false
	}
	uid, _ := extractUserID(c)
	if !allowImport(uid) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "Bạn thao tác quá nhanh, vui lòng thử lại sau ít phút."})
		return nil, false
	}
	return sf, true
}

// PreviewProductSheet POST /api/v1/storefront/sites/:id/products/sheet/preview — multipart: file | url, sheet (tên trang tính).
// Chỉ đọc và phân tích, KHÔNG lưu. Trả về cả các dòng đã đọc để bước lưu dùng lại đúng dữ liệu người dùng đã xem.
func (h *StorefrontHandler) PreviewProductSheet(c *gin.Context) {
	sf, ok := h.sheetImportAllowed(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxSheetFileBytes+(64<<10))
	if err := c.Request.ParseMultipartForm(maxSheetFileBytes); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "File quá lớn (tối đa 8 MB) hoặc không hợp lệ."})
		return
	}
	defer func() { _ = c.Request.MultipartForm.RemoveAll() }()

	var data *sheetData
	var err error
	if link := strings.TrimSpace(c.PostForm("url")); link != "" {
		data, err = fetchGoogleSheet(link)
	} else {
		file, _, ferr := c.Request.FormFile("file")
		if ferr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Hãy chọn file Excel / CSV hoặc dán link Google Sheet."})
			return
		}
		defer file.Close()
		raw, rerr := io.ReadAll(io.LimitReader(file, maxSheetFileBytes+1))
		if rerr != nil || len(raw) > maxSheetFileBytes {
			c.JSON(http.StatusBadRequest, gin.H{"error": "File quá lớn (tối đa 8 MB) hoặc không hợp lệ."})
			return
		}
		data, err = readSheetFile(raw, c.PostForm("sheet"))
		if err == nil && c.PostForm("sheet") == "" { // trang đầu chỉ là ghi chú / bìa: tự tìm trang có bảng sản phẩm
			if _, msg := detectProductHeader(data.Rows); msg != "" {
				for _, name := range data.Sheets[:min(len(data.Sheets), 10)] {
					if name == data.Sheet {
						continue
					}
					if other, oerr := readSheetFile(raw, name); oerr == nil {
						if _, m := detectProductHeader(other.Rows); m == "" {
							data = other
							break
						}
					}
				}
			}
		}
	}
	if err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		return
	}
	sheets := data.Sheets
	if sheets == nil {
		sheets = []string{}
	}
	plan, msg, err := planProductSheet(h.DB, sf, data.Rows, false)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Không tải được danh sách sản phẩm."})
		return
	}
	if msg != "" { // vẫn trả danh sách trang tính để người dùng chọn trang khác
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": msg, "sheets": sheets, "sheet": data.Sheet})
		return
	}
	c.JSON(http.StatusOK, gin.H{"plan": plan, "rows": data.Rows, "sheets": sheets, "sheet": data.Sheet, "truncated": data.Truncated, "max_rows": maxSheetRows})
}

var errSheetPlan = errors.New("sheet plan")

// ImportProductSheet POST /api/v1/storefront/sites/:id/products/sheet/import {rows, update_existing, publish_new}
// Lưu trong một giao dịch: lỗi giữa chừng thì không sản phẩm nào bị thay đổi. Dòng lỗi được bỏ qua và báo lại.
func (h *StorefrontHandler) ImportProductSheet(c *gin.Context) {
	sf, ok := h.sheetImportAllowed(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 3*maxSheetFileBytes)
	var req struct {
		Rows           [][]string `json:"rows"`
		UpdateExisting bool       `json:"update_existing"`
		PublishNew     bool       `json:"publish_new"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.Rows) > maxSheetScanRows {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ hoặc quá lớn."})
		return
	}
	d, filled := &sheetData{}, 0
	for _, row := range req.Rows {
		if !d.addRow(row, &filled) {
			break
		}
	}

	var created, updated, skipped int
	failed := []*sheetItem{}
	planMsg := ""
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		plan, msg, err := planProductSheet(tx, sf, d.Rows, true)
		if err != nil {
			return err
		}
		if msg != "" {
			planMsg = msg
			return errSheetPlan
		}
		th := &StorefrontHandler{DB: tx, Cfg: h.Cfg}
		catIDs, err := th.sheetCategoryIDs(sf)
		if err != nil {
			return err
		}
		for _, it := range plan.Items {
			if it.Action == "error" {
				failed = append(failed, it)
				continue
			}
			if it.base != nil && !req.UpdateExisting {
				skipped++
				continue
			}
			var p models.Product
			if it.base != nil {
				p = *it.base
			} else {
				p = models.Product{StorefrontID: sf.ID, UserID: sf.UserID, IsActive: req.PublishNew}
			}
			it.req.apply(&p)
			if it.req.IsActive != nil {
				p.IsActive = *it.req.IsActive
			}
			if it.base != nil {
				err = tx.Save(&p).Error
				updated++
			} else {
				err = tx.Create(&p).Error
				created++
			}
			if err != nil {
				return err
			}
			if !it.req.keepVars {
				if err := syncVariants(tx, &p, it.req.vars); err != nil {
					return err
				}
			}
			if it.cats != nil {
				if err := th.linkSheetCategories(sf, p.ID, it.cats, catIDs); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if errors.Is(err, errSheetPlan) {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": planMsg})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Lưu sản phẩm thất bại, chưa có sản phẩm nào bị thay đổi. Vui lòng thử lại."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"created": created, "updated": updated, "skipped": skipped, "failed": failed})
}

func (h *StorefrontHandler) sheetCategoryIDs(sf *models.Storefront) (map[string]uint, error) {
	var cats []models.ProductCategory
	if err := h.DB.Where("storefront_id = ?", sf.ID).Order("position DESC, id DESC").Find(&cats).Error; err != nil {
		return nil, err
	}
	ids := map[string]uint{}
	for _, c := range cats {
		ids[strings.ToLower(c.Name)] = c.ID
	}
	return ids, nil
}

// linkSheetCategories thay danh mục của sản phẩm theo tên trong bảng; danh mục chưa có thì tạo mới.
func (h *StorefrontHandler) linkSheetCategories(sf *models.Storefront, pid uint, names []string, ids map[string]uint) error {
	if err := h.DB.Where("product_id = ?", pid).Delete(&models.ProductCategoryLink{}).Error; err != nil {
		return err
	}
	links := []models.ProductCategoryLink{}
	for _, n := range names {
		k := strings.ToLower(n)
		if ids[k] == 0 {
			cat := models.ProductCategory{StorefrontID: sf.ID, UserID: sf.UserID, Slug: h.uniqueCategorySlug(sf.ID, slugify(n), 0), Name: n, Position: len(ids), IsActive: true}
			if err := h.DB.Create(&cat).Error; err != nil {
				return err
			}
			ids[k] = cat.ID
		}
		links = append(links, models.ProductCategoryLink{ProductID: pid, CategoryID: ids[k]})
	}
	if len(links) == 0 {
		return nil
	}
	return h.DB.Create(&links).Error
}

// ----------------------------------------------------------------- Xuất sản phẩm

var productExportCols = []xlsxCol{
	{"Mã hệ thống", 13}, {"Tên sản phẩm", 40}, {"SKU", 16}, {"Tên phân loại 1", 15}, {"Giá trị 1", 14}, {"Tên phân loại 2", 15}, {"Giá trị 2", 14}, {"Tên phân loại 3", 15}, {"Giá trị 3", 14},
	{"Giá bán", 13}, {"Giá gốc", 13}, {"Giá nhập", 13}, {"Tồn kho", 14}, {"Trạng thái", 12}, {"Danh mục", 24}, {"Thẻ", 20}, {"Mã vạch", 16}, {"Link ảnh", 40}, {"Ảnh phân loại", 30},
	{"Mô tả", 50}, {"Link nguồn", 30}, {"Tiêu đề SEO", 30}, {"Mô tả SEO", 40},
}

// roundTrip: ô dài hơn giới hạn của Excel thì để TRỐNG (nhập lại = giữ nguyên) thay vì cắt cụt rồi ghi đè bản đầy đủ khi nhập lại.
func roundTrip(s string) string {
	if excelLen(s) > maxExcelCell {
		return ""
	}
	return s
}

func stockCell(n int) any {
	if n < 0 {
		return "Không giới hạn"
	}
	return n
}

// ExportProducts GET /api/v1/storefront/sites/:id/products/export[?template=1] — template: file mẫu có vài dòng ví dụ
func (h *StorefrontHandler) ExportProducts(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	s := xlsxSheet{Name: "Sản phẩm", Cols: productExportCols}
	if c.Query("template") == "1" {
		s.Rows = [][]any{
			{"", "Áo thun cotton (ví dụ)", "AT-DEN-M", "Màu", "Đen", "Size", "M", "", "", int64(159000), int64(199000), int64(80000), 20, "Ẩn", "Áo thun", "áo, cotton", "", "", "", "Áo thun cotton 100%, form rộng.", "", "", ""},
			{"", "Áo thun cotton (ví dụ)", "AT-DEN-L", "Màu", "Đen", "Size", "L", "", "", int64(159000), int64(199000), int64(80000), 15, "", "", "", "", "", "", "", "", "", ""},
			{"", "Bình giữ nhiệt 500ml (ví dụ)", "BGN-500", "", "", "", "", "", "", int64(250000), "", int64(140000), "Không giới hạn", "Ẩn", "Đồ gia dụng", "", "", "", "", "Giữ nóng 12 giờ, giữ lạnh 24 giờ.", "", "", ""},
		}
		sendXLSX(c, "mau-nhap-san-pham", []xlsxSheet{s})
		return
	}

	var products []models.Product
	if err := h.DB.Where("storefront_id = ?", sf.ID).Order("sort_order ASC, id ASC").Find(&products).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Không tải được danh sách sản phẩm."})
		return
	}
	var vars []models.ProductVariant
	h.DB.Where("storefront_id = ?", sf.ID).Order("position ASC, id ASC").Find(&vars)
	byProduct := map[uint][]models.ProductVariant{}
	for _, v := range vars {
		byProduct[v.ProductID] = append(byProduct[v.ProductID], v)
	}
	catNames := map[uint][]string{}
	for _, cat := range h.adminCategories(sf) {
		for _, pid := range cat.ProductIDs {
			catNames[pid] = append(catNames[pid], cat.Name)
		}
	}
	zeroBlank := func(n int64) any { // 0 = không có: để trống cho dễ nhìn
		if n == 0 {
			return ""
		}
		return n
	}
	for _, p := range products {
		status := "Ẩn"
		if p.IsActive {
			status = "Đang bán"
		}
		imgs := []string{}
		for _, m := range p.Media {
			if m.Type == "image" {
				imgs = append(imgs, m.URL)
			}
		}
		common := []any{status, strings.Join(catNames[p.ID], "; "), p.Tags}
		tail := []any{roundTrip(descriptionOut(p.Description)), p.SourceURL, p.SEOTitle, p.SEODescription}
		images := roundTrip(strings.Join(imgs, "\n"))
		vs := byProduct[p.ID]
		if len(p.Options) == 0 || len(vs) == 0 {
			row := []any{int(p.ID), p.Name, p.SKU, "", "", "", "", "", "", p.Price, zeroBlank(p.ComparePrice), zeroBlank(p.CostPrice), stockCell(p.Stock)}
			row = append(append(row, common...), p.Barcode, images, "")
			s.Rows = append(s.Rows, append(row, tail...))
			continue
		}
		for i, v := range vs {
			row := []any{int(p.ID), p.Name, v.SKU}
			vals := v.OptionValues(3)
			for k := 0; k < 3; k++ {
				if k < len(p.Options) {
					row = append(row, p.Options[k].Name, vals[k])
				} else {
					row = append(row, "", "")
				}
			}
			row = append(row, v.Price, zeroBlank(v.ComparePrice), zeroBlank(v.CostPrice), stockCell(v.Stock))
			if i == 0 {
				row = append(append(row, common...), v.Barcode, images, v.ImageURL)
				row = append(row, tail...)
			} else {
				row = append(row, "", "", "", v.Barcode, "", v.ImageURL, "", "", "", "")
			}
			s.Rows = append(s.Rows, row)
		}
	}
	sendXLSX(c, "san-pham", []xlsxSheet{s})
}
