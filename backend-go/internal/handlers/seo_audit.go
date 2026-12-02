package handlers

// Kiểm tra SEO toàn website (GET /api/v1/storefront/sites/:id/seo/audit?source=draft|published).
// ---------------------------------------------------------------------------
// - Quét trang chủ + các trang, sản phẩm đang bán, danh mục đang hiện và cấu hình kỹ thuật của website, theo ĐÚNG những gì Google / khách thật sự thấy
//   (tiêu đề / mô tả tính cùng quy tắc với seoFor; thẻ H1 và ảnh alt theo cách StoreRenderer vẽ trang).
// - source=draft (mặc định): kiểm tra bản NHÁP chủ shop đang sửa, để sửa xong rồi mới Xuất bản; source=published: bản khách đang thấy.
//   Sản phẩm / danh mục là dữ liệu sống (không có nháp) nên hai chế độ giống nhau ở phần đó.
// - Máy chủ chỉ trả MÃ kiểm tra + thông số (id, v, status, p): chữ hiển thị nằm ở giao diện (web/src/lib/seoAuditText.ts) để dịch được.
// - Điểm 0–100: mỗi mục có trọng số; pass = 100%, info = 90%, warn = 50%, error = 0%.
// - Có hai API sửa nhanh ghi vào BẢN NHÁP (không tự xuất bản): PUT /seo/page/:pid và PUT /seo/site; sản phẩm dùng PATCH /products/:pid.

import (
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"fb-multipage-crm/internal/models"

	"github.com/gin-gonic/gin"
)

const (
	auditMaxProducts   = 500
	seoTitleMax        = 60
	seoDescMax         = 160
	seoDescMin         = 70
	seoTitleMinCustom  = 25
	seoPageWordsOK     = 150
	seoPageWordsThin   = 60
	seoProductWordsOK  = 50
	seoProductWordsMin = 20
)

type auditCheck struct {
	ID     string         `json:"id"`     // loại kiểm tra: title, desc, h1...
	V      string         `json:"v"`      // biến thể kết quả: ok, long, none...
	Status string         `json:"status"` // pass | info | warn | error
	Weight int            `json:"weight"`
	P      map[string]any `json:"p,omitempty"` // thông số để giao diện ghép câu (độ dài, số lượng...)
}

type auditEntity struct {
	Kind      string       `json:"kind"` // page | product | category
	ID        uint         `json:"id"`
	Name      string       `json:"name"`
	Path      string       `json:"path"`
	Score     int          `json:"score"`
	Indexable bool         `json:"indexable"`
	Home      bool         `json:"home,omitempty"`
	SEOTitle  string       `json:"seo_title"`       // giá trị đang đặt riêng (để sửa nhanh)
	SEODesc   string       `json:"seo_description"` //
	EffTitle  string       `json:"eff_title"`       // tiêu đề / mô tả khách thấy trên Google
	EffDesc   string       `json:"eff_description"` //
	Checks    []auditCheck `json:"checks"`
	Excerpt   string       `json:"excerpt,omitempty"` // trang: đoạn chữ đầu trang (cho AI viết SEO)
}

type auditGroup struct {
	Score  int          `json:"score"`
	Count  int          `json:"count"`
	Checks []auditCheck `json:"checks,omitempty"`
}

type auditReport struct {
	Source      string         `json:"source"`
	GeneratedAt time.Time      `json:"generated_at"`
	Score       int            `json:"score"`
	Grade       string         `json:"grade"` // A | B | C | D
	Counts      map[string]int `json:"counts"`
	Site        auditGroup     `json:"site"`
	Pages       []auditEntity  `json:"pages"`
	Products    []auditEntity  `json:"products"`
	Categories  []auditEntity  `json:"categories"`
	PagesScore  int            `json:"pages_score"`
	ProdsScore  int            `json:"products_score"`
	CatsScore   int            `json:"categories_score"`
	Truncated   bool           `json:"truncated"` // có hơn auditMaxProducts sản phẩm: chỉ kiểm tra những sản phẩm đầu
	SiteURL     string         `json:"site_url"`
	SitemapURL  string         `json:"sitemap_url"`
	Published   bool           `json:"published"`
}

func statusFactor(s string) float64 {
	switch s {
	case "pass":
		return 1
	case "info":
		return 0.9
	case "warn":
		return 0.5
	}
	return 0
}

type auditList struct{ checks []auditCheck }

func (l *auditList) add(id, v, status string, weight int, p map[string]any) {
	l.checks = append(l.checks, auditCheck{ID: id, V: v, Status: status, Weight: weight, P: p})
}

func scoreOf(checks []auditCheck) int {
	var got, all float64
	for _, c := range checks {
		w := float64(c.Weight)
		all += w
		got += w * statusFactor(c.Status)
	}
	if all == 0 {
		return 100
	}
	return int(got/all*100 + 0.5)
}

func avgScore(es []auditEntity) int {
	if len(es) == 0 {
		return 0
	}
	n := 0
	for _, e := range es {
		n += e.Score
	}
	return int(float64(n)/float64(len(es)) + 0.5)
}

func gradeOf(score int) string {
	switch {
	case score >= 90:
		return "A"
	case score >= 75:
		return "B"
	case score >= 55:
		return "C"
	}
	return "D"
}

// ----------------------------------------------------------------- Đọc nội dung trang

var wordRe = regexp.MustCompile(`\p{L}[\p{L}\p{N}'’-]*`)

// Khoá KHÔNG phải chữ cho khách đọc (giống SKIP_KEYS ở web/src/lib/i18n.ts)
var auditSkipKeys = map[string]bool{
	"style": true, "_text": true, "layout": true, "type": true, "icon": true, "source": true, "buy_mode": true, "right_mode": true,
	"account_style": true, "brand_size": true, "height": true, "image_side": true, "align": true, "html": true, "embed": true, "pad": true,
	"bg": true, "text_color": true, "color": true, "css": true, "id": true, "socials": true, "price": true, "compare_price": true,
	"phone": true, "email": true, "url": true, "link": true, "href": true, "video": true, "map": true, "map_embed": true, "logo_height": true,
	"columns_count": true, "bg_focus": true, "speed": true, "tags": true, "default_sort": true, "kind": true, "src": true, "sort": true,
	"ratio": true, "end_at": true, "expired_mode": true, "trigger": true, "code": true, "brand_name": true, "company": true, "address": true,
}

func auditKeySkipped(k string) bool {
	if auditSkipKeys[k] {
		return true
	}
	for _, suf := range []string{"_url", "_link", "_embed", "_id", "_color"} {
		if strings.HasSuffix(k, suf) {
			return true
		}
	}
	return false
}

// walkBlockText gọi fn với từng đoạn chữ khách đọc được trong dữ liệu section (bỏ link, màu, kiểu...), theo thứ tự ổn định:
// tiêu đề / phụ đề trước, rồi các khoá còn lại theo bảng chữ cái.
func walkBlockText(v any, key string, fn func(string)) {
	switch t := v.(type) {
	case string:
		if !auditKeySkipped(key) && !strings.HasPrefix(t, "http") {
			if txt := strings.TrimSpace(htmlToText(t)); txt != "" {
				fn(txt)
			}
		}
	case []interface{}:
		for _, x := range t {
			walkBlockText(x, key, fn)
		}
	case map[string]interface{}:
		keys := make([]string, 0, len(t))
		for k := range t {
			if !auditKeySkipped(k) {
				keys = append(keys, k)
			}
		}
		rank := func(k string) int {
			switch k {
			case "heading", "title":
				return 0
			case "subtitle":
				return 1
			}
			return 2
		}
		sort.Slice(keys, func(i, j int) bool {
			if ri, rj := rank(keys[i]), rank(keys[j]); ri != rj {
				return ri < rj
			}
			return keys[i] < keys[j]
		})
		for _, k := range keys {
			walkBlockText(t[k], k, fn)
		}
	}
}

// pageWords: số từ khách đọc được trong các section đang bật của trang
func pageWords(blocks []StorefrontBlock) int {
	n := 0
	for _, b := range blocks {
		if b.Enabled {
			walkBlockText(b.Data, "", func(s string) { n += len(wordRe.FindAllString(s, -1)) })
		}
	}
	return n
}

// pageExcerpt: đoạn chữ đầu trang (tối đa max ký tự) để AI viết tiêu đề / mô tả SEO ngay trong trang kiểm tra
func pageExcerpt(blocks []StorefrontBlock, max int) string {
	var parts []string
	total := 0
	for _, b := range blocks {
		if !b.Enabled || total >= max {
			continue
		}
		walkBlockText(b.Data, "", func(s string) {
			if total < max {
				parts = append(parts, s)
				total += utf8.RuneCountInString(s) + 1
			}
		})
	}
	return cutRunes(strings.Join(parts, "\n"), max)
}

// h1Variant: thẻ H1 của trang theo cách StoreRenderer vẽ — H1 là tiêu đề của section Banner chữ + ảnh (Hero) đầu tiên có tiêu đề;
// không có thì dùng tiêu đề của section Văn bản đầu tiên có tiêu đề; không có nữa thì trang không có H1.
func h1Variant(blocks []StorefrontBlock) string {
	for _, b := range blocks {
		if b.Enabled && b.Type == "hero" {
			if s, _ := b.Data["title"].(string); strings.TrimSpace(s) != "" {
				return "one"
			}
		}
	}
	for _, b := range blocks {
		if b.Enabled && b.Type == "richtext" {
			if s, _ := b.Data["heading"].(string); strings.TrimSpace(s) != "" {
				return "promoted"
			}
		}
	}
	return "none"
}

// imagesWithoutAlt: số ảnh trong các section đang bật mà StoreRenderer sẽ vẽ với alt rỗng
func imagesWithoutAlt(blocks []StorefrontBlock) int {
	str := func(m map[string]interface{}, k string) string {
		s, _ := m[k].(string)
		return strings.TrimSpace(s)
	}
	n := 0
	for _, b := range blocks {
		if !b.Enabled {
			continue
		}
		switch b.Type {
		case "image":
			if str(b.Data, "image_url") != "" && str(b.Data, "alt") == "" {
				n++
			}
		case "hero":
			if str(b.Data, "image_url") != "" && str(b.Data, "title") == "" {
				n++
			}
		case "image_text":
			if str(b.Data, "image_url") != "" && str(b.Data, "heading") == "" {
				n++
			}
		case "gallery":
			items, _ := b.Data["items"].([]interface{})
			for _, it := range items {
				if m, ok := it.(map[string]interface{}); ok && str(m, "image_url") != "" && str(m, "caption") == "" {
					n++
				}
			}
		case "banner":
			slides, _ := b.Data["slides"].([]interface{})
			for _, it := range slides {
				if m, ok := it.(map[string]interface{}); ok && str(m, "image_url") != "" && str(m, "heading") == "" {
					n++
				}
			}
		}
	}
	return n
}

// collectLinks gom mọi liên kết (khoá link / *_link / href) trong dữ liệu section hoặc menu
func collectLinks(v any, key string, out *[]string) {
	switch t := v.(type) {
	case string:
		k := strings.ToLower(key)
		if k == "link" || k == "href" || strings.HasSuffix(k, "_link") {
			if s := strings.TrimSpace(t); s != "" {
				*out = append(*out, s)
			}
		}
	case []interface{}:
		for _, x := range t {
			collectLinks(x, key, out)
		}
	case map[string]interface{}:
		for k, x := range t {
			collectLinks(x, k, out)
		}
	}
}

func menuLinks(raw string) []string {
	var menus []siteMenu
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &menus)
	}
	var out []string
	var walk func(items []menuItem)
	walk = func(items []menuItem) {
		for _, it := range items {
			if s := strings.TrimSpace(it.Link); s != "" {
				out = append(out, s)
			}
			walk(it.Children)
		}
	}
	for _, m := range menus {
		walk(m.Items)
	}
	return out
}

// ----------------------------------------------------------------- Dựng báo cáo

type auditPage struct {
	p       models.StorefrontPage
	slug    string
	title   string
	visible bool
	st      PageSettings
	blocks  []StorefrontBlock
	home    bool
}

func (h *StorefrontHandler) buildSEOAudit(sf *models.Storefront, published bool) auditReport {
	rep := auditReport{Source: "draft", GeneratedAt: time.Now(), Counts: map[string]int{"error": 0, "warn": 0, "info": 0, "pass": 0}, Published: sf.IsPublished}
	if published {
		rep.Source = "published"
	}
	siteJSON, sharedJSON, menusJSON := sf.DraftSEOJSON, sf.DraftSharedJSON, sf.DraftMenusJSON
	if published {
		siteJSON, sharedJSON, menusJSON = sf.PublishedSEOJSON, sf.PublishedSharedJSON, sf.PublishedMenusJSON
	}
	siteSEO := parseSiteSEO(siteJSON)
	shared := parseBlocks(sharedJSON)

	// ---- Trang
	var pages []auditPage
	for _, p := range h.pagesOf(sf) {
		if p.Kind != models.PageKindHome && p.Kind != models.PageKindPage && p.Kind != models.PageKindPolicy {
			continue
		}
		ap := auditPage{p: p, home: p.Kind == models.PageKindHome}
		if published {
			ap.slug, ap.title, ap.visible = p.PublishedSlug, p.PublishedTitle, p.PublishedVisible || ap.home
			ap.st, ap.blocks = parseSettings(p.PublishedSettingsJSON), parseBlocks(p.PublishedBlocksJSON)
		} else {
			ap.slug, ap.title, ap.visible = p.Slug, p.Title, p.IsVisible || ap.home
			ap.st, ap.blocks = parseSettings(p.DraftSettingsJSON), parseBlocks(p.DraftBlocksJSON)
		}
		if ap.visible {
			pages = append(pages, ap)
		}
	}

	// ---- Danh mục + sản phẩm
	var cats []models.ProductCategory
	h.DB.Where("storefront_id = ? AND is_active = ?", sf.ID, true).Order("position ASC, id ASC").Find(&cats)
	catIDs := map[uint]bool{}
	for _, c := range cats {
		catIDs[c.ID] = true
	}
	var prods []models.Product
	h.DB.Select("id, name, LEFT(description, 8000) AS description, price, image_url, stock, sku, seo_title, seo_description, media_json, page_template_id").
		Where("storefront_id = ? AND is_active = ?", sf.ID, true).Order("sort_order ASC, id ASC").Limit(auditMaxProducts + 1).Find(&prods)
	if len(prods) > auditMaxProducts {
		prods, rep.Truncated = prods[:auditMaxProducts], true
	}
	reviewCnt := map[uint]int64{}
	var rrows []struct {
		ProductID uint
		N         int64
	}
	h.DB.Model(&models.ProductReview{}).Select("product_id, COUNT(*) AS n").Where("storefront_id = ? AND is_visible = ? AND product_id > 0", sf.ID, true).Group("product_id").Scan(&rrows)
	for _, r := range rrows {
		reviewCnt[r.ProductID] = r.N
	}
	inCat := map[uint]bool{}
	catProducts := map[uint]int{}
	var lrows []struct {
		ProductID  uint
		CategoryID uint
	}
	h.DB.Table("product_category_links l").Select("l.product_id, l.category_id").
		Joins("JOIN products p ON p.id = l.product_id").Where("p.storefront_id = ? AND p.is_active = ?", sf.ID, true).Scan(&lrows)
	for _, l := range lrows {
		if catIDs[l.CategoryID] {
			inCat[l.ProductID] = true
			catProducts[l.CategoryID]++
		}
	}
	// mẫu trang sản phẩm → có hiện section Đánh giá không (tính một lần cho mỗi mẫu)
	tplBlocks := map[uint][]StorefrontBlock{}
	tplLoaded := map[uint]bool{}
	blocksOfTemplate := func(id uint) []StorefrontBlock {
		if !tplLoaded[id] {
			tplLoaded[id] = true
			if t := h.productTemplateFor(sf, id); t != nil {
				tplBlocks[id] = parseBlocks(t.PublishedBlocksJSON)
			}
		}
		return tplBlocks[id]
	}

	// ---- Liên kết nội bộ: gom mọi liên kết trong phần dùng chung, mọi trang, menu
	var links []string
	for _, b := range shared {
		collectLinks(b.Data, "", &links)
	}
	for _, ap := range pages {
		for _, b := range ap.blocks {
			collectLinks(b.Data, "", &links)
		}
	}
	links = append(links, menuLinks(menusJSON)...)
	slugs := map[string]bool{"home": true}
	for _, ap := range pages {
		if !ap.home {
			slugs[ap.slug] = true
		}
	}
	inbound := map[string]bool{}
	var broken []string
	seenBroken := map[string]bool{}
	for _, l := range links {
		low := strings.ToLower(l)
		switch {
		case strings.HasPrefix(low, "page:"):
			slug := strings.TrimSpace(low[5:])
			inbound[slug] = true
			if !slugs[slug] && !seenBroken[l] {
				seenBroken[l] = true
				broken = append(broken, l)
			}
		case strings.HasPrefix(low, "category:"):
			id, _ := strconv.Atoi(strings.TrimSpace(low[9:]))
			if !catIDs[uint(id)] && !seenBroken[l] {
				seenBroken[l] = true
				broken = append(broken, l)
			}
		}
	}

	// ---- Trang: tiêu đề / mô tả khách thấy
	type eff struct{ title, desc, descSrc string }
	pageEff := make([]eff, len(pages))
	titleCount, descCount := map[string]int{}, map[string]int{}
	norm := func(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
	for i, ap := range pages {
		var e eff
		if ap.home {
			e.title = firstNonEmpty(ap.st.SEOTitle, sf.SiteTitle)
		} else {
			e.title = firstNonEmpty(ap.st.SEOTitle, ap.title+" – "+sf.SiteTitle)
		}
		switch {
		case ap.st.SEODescription != "":
			e.desc, e.descSrc = ap.st.SEODescription, "custom"
		case siteSEO.Description != "":
			e.desc, e.descSrc = siteSEO.Description, "site"
		case autoDescription(ap.blocks) != "":
			e.desc, e.descSrc = autoDescription(ap.blocks), "auto"
		}
		e.title, e.desc = oneLine(e.title, 160), oneLine(e.desc, 320)
		pageEff[i] = e
		if !ap.st.NoIndex && !siteSEO.NoIndex {
			titleCount[norm(e.title)]++
			if e.desc != "" {
				descCount[norm(e.desc)]++
			}
		}
	}

	runeLen := func(s string) int { return utf8.RuneCountInString(s) }
	sitemapPages := 0
	for i, ap := range pages {
		e := pageEff[i]
		ent := auditEntity{Kind: "page", ID: ap.p.ID, Name: ap.title, Home: ap.home, Path: "/pages/" + ap.slug, Indexable: !ap.st.NoIndex && !siteSEO.NoIndex,
			SEOTitle: ap.st.SEOTitle, SEODesc: ap.st.SEODescription, EffTitle: e.title, EffDesc: e.desc, Excerpt: pageExcerpt(ap.blocks, 1500)}
		if ap.home {
			ent.Path = "/"
		}
		if ent.Indexable {
			sitemapPages++
		}
		var l auditList
		tl := runeLen(e.title)
		switch {
		case tl > seoTitleMax:
			l.add("title", "long", "warn", 4, map[string]any{"len": tl, "max": seoTitleMax})
		case ap.st.SEOTitle != "" && tl < seoTitleMinCustom:
			l.add("title", "short", "warn", 4, map[string]any{"len": tl})
		case ap.home && ap.st.SEOTitle == "":
			l.add("title", "home_default", "warn", 4, map[string]any{"len": tl})
		case ap.st.SEOTitle == "":
			l.add("title", "auto", "pass", 4, map[string]any{"len": tl})
		default:
			l.add("title", "custom", "pass", 4, map[string]any{"len": tl})
		}
		dl := runeLen(e.desc)
		switch {
		case e.desc == "":
			l.add("desc", "none", "error", 4, nil)
		case e.descSrc == "site":
			l.add("desc", "site", "warn", 4, map[string]any{"len": dl})
		case e.descSrc == "auto":
			l.add("desc", "auto", "info", 4, map[string]any{"len": dl})
		case dl < seoDescMin:
			l.add("desc", "short", "warn", 4, map[string]any{"len": dl})
		case dl > seoDescMax+5:
			l.add("desc", "long", "warn", 4, map[string]any{"len": dl})
		default:
			l.add("desc", "ok", "pass", 4, map[string]any{"len": dl})
		}
		if ent.Indexable {
			if n := titleCount[norm(e.title)]; n > 1 {
				l.add("dup_title", "dup", "warn", 2, map[string]any{"n": n})
			} else {
				l.add("dup_title", "unique", "pass", 2, nil)
			}
			if e.desc != "" {
				if n := descCount[norm(e.desc)]; n > 1 {
					l.add("dup_desc", "dup", "warn", 1, map[string]any{"n": n})
				} else {
					l.add("dup_desc", "unique", "pass", 1, nil)
				}
			}
		}
		switch v := h1Variant(ap.blocks); v {
		case "none":
			l.add("h1", "none", "warn", 3, nil)
		default:
			l.add("h1", v, "pass", 3, nil)
		}
		words := pageWords(ap.blocks)
		switch {
		case words < seoPageWordsThin && ap.home:
			l.add("content", "thin", "warn", 3, map[string]any{"words": words})
		case words < seoPageWordsThin:
			l.add("content", "thin", "error", 3, map[string]any{"words": words})
		case words < seoPageWordsOK:
			l.add("content", "short", "info", 3, map[string]any{"words": words})
		default:
			l.add("content", "ok", "pass", 3, map[string]any{"words": words})
		}
		if n := imagesWithoutAlt(ap.blocks); n > 0 {
			l.add("alt", "missing", "warn", 2, map[string]any{"n": n})
		} else {
			l.add("alt", "ok", "pass", 2, nil)
		}
		switch {
		case ap.st.NoIndex && ap.home:
			l.add("noindex", "home", "error", 5, nil)
		case ap.st.NoIndex:
			l.add("noindex", "on", "info", 1, nil)
		default:
			l.add("noindex", "off", "pass", 1, nil)
		}
		if !ap.home {
			if inbound[ap.slug] {
				l.add("orphan", "linked", "pass", 1, nil)
			} else {
				l.add("orphan", "orphan", "info", 1, nil)
			}
		}
		ent.Checks, ent.Score = l.checks, scoreOf(l.checks)
		rep.Pages = append(rep.Pages, ent)
	}

	// ---- Sản phẩm
	pTitleCount := map[string]int{}
	effP := make([]string, len(prods))
	for i, p := range prods {
		effP[i] = oneLine(firstNonEmpty(p.SEOTitle, p.Name+" – "+sf.SiteTitle), 160)
		pTitleCount[norm(effP[i])]++
	}
	for i, p := range prods {
		sum := productSummary(p.Description)
		desc := oneLine(firstNonEmpty(p.SEODescription, cutWords(sum, 155), siteSEO.Description), 320)
		ent := auditEntity{Kind: "product", ID: p.ID, Name: p.Name, Path: "/p/" + strconv.Itoa(int(p.ID)), Indexable: !siteSEO.NoIndex,
			SEOTitle: p.SEOTitle, SEODesc: p.SEODescription, EffTitle: effP[i], EffDesc: desc}
		if ent.Indexable {
			sitemapPages++
		}
		var l auditList
		tl := runeLen(effP[i])
		switch {
		case tl > seoTitleMax:
			l.add("ptitle", "long", "warn", 3, map[string]any{"len": tl, "max": seoTitleMax})
		case p.SEOTitle != "":
			l.add("ptitle", "custom", "pass", 3, map[string]any{"len": tl})
		default:
			l.add("ptitle", "auto", "pass", 3, map[string]any{"len": tl})
		}
		dl := runeLen(desc)
		switch {
		case desc == "":
			l.add("pdesc", "none", "error", 4, nil)
		case dl < seoDescMin:
			l.add("pdesc", "short", "warn", 4, map[string]any{"len": dl})
		case p.SEODescription != "":
			l.add("pdesc", "custom", "pass", 4, map[string]any{"len": dl})
		default:
			l.add("pdesc", "auto", "pass", 4, map[string]any{"len": dl})
		}
		words := len(wordRe.FindAllString(htmlToText(p.Description), -1))
		switch {
		case words < seoProductWordsMin:
			l.add("pcontent", "thin", "error", 3, map[string]any{"words": words})
		case words < seoProductWordsOK:
			l.add("pcontent", "short", "warn", 3, map[string]any{"words": words})
		default:
			l.add("pcontent", "ok", "pass", 3, map[string]any{"words": words})
		}
		images := 0
		for _, m := range p.Media {
			if m.Type == "image" && strings.TrimSpace(m.URL) != "" {
				images++
			}
		}
		if images == 0 && strings.TrimSpace(p.ImageURL) != "" {
			images = 1
		}
		switch {
		case images == 0:
			l.add("pimage", "none", "error", 3, nil)
		case images == 1:
			l.add("pimage", "one", "info", 3, nil)
		default:
			l.add("pimage", "many", "pass", 3, map[string]any{"n": images})
		}
		if p.Price <= 0 {
			l.add("pprice", "zero", "error", 3, nil)
		} else {
			l.add("pprice", "ok", "pass", 3, nil)
		}
		if strings.TrimSpace(p.SKU) == "" {
			l.add("psku", "missing", "info", 1, nil)
		} else {
			l.add("psku", "ok", "pass", 1, nil)
		}
		if p.Stock == 0 {
			l.add("pstock", "out", "info", 1, nil)
		} else {
			l.add("pstock", "ok", "pass", 1, nil)
		}
		shows := reviewsBlockShows(blocksOfTemplate(p.PageTemplateID), p.ID)
		switch n := reviewCnt[p.ID]; {
		case n == 0:
			l.add("previews", "none", "info", 2, nil)
		case !shows:
			l.add("previews", "hidden", "warn", 2, map[string]any{"n": n})
		default:
			l.add("previews", "ok", "pass", 2, map[string]any{"n": n})
		}
		if inCat[p.ID] {
			l.add("pcat", "ok", "pass", 1, nil)
		} else {
			l.add("pcat", "none", "info", 1, nil)
		}
		if n := pTitleCount[norm(effP[i])]; n > 1 {
			l.add("pdup", "dup", "warn", 2, map[string]any{"n": n})
		} else {
			l.add("pdup", "unique", "pass", 2, nil)
		}
		ent.Checks, ent.Score = l.checks, scoreOf(l.checks)
		rep.Products = append(rep.Products, ent)
	}

	// ---- Danh mục
	cTitleCount := map[string]int{}
	for _, c := range cats {
		cTitleCount[norm(c.Name+" – "+sf.SiteTitle)]++
	}
	for _, c := range cats {
		title := oneLine(c.Name+" – "+sf.SiteTitle, 160)
		desc := oneLine(firstNonEmpty(cutWords(oneLine(c.Description, 400), 155), siteSEO.Description), 320)
		ent := auditEntity{Kind: "category", ID: c.ID, Name: c.Name, Path: "/c/" + c.Slug, Indexable: !siteSEO.NoIndex, EffTitle: title, EffDesc: desc}
		if ent.Indexable && catProducts[c.ID] > 0 {
			sitemapPages++
		}
		var l auditList
		if tl := runeLen(title); tl > seoTitleMax {
			l.add("ctitle", "long", "warn", 2, map[string]any{"len": tl, "max": seoTitleMax})
		} else {
			l.add("ctitle", "ok", "pass", 2, map[string]any{"len": tl})
		}
		cd := runeLen(oneLine(c.Description, 400))
		switch {
		case cd == 0:
			l.add("cdesc", "none", "warn", 3, nil)
		case cd < 60:
			l.add("cdesc", "short", "info", 3, map[string]any{"len": cd})
		default:
			l.add("cdesc", "ok", "pass", 3, map[string]any{"len": cd})
		}
		if n := catProducts[c.ID]; n == 0 {
			l.add("cprods", "empty", "warn", 3, nil)
		} else {
			l.add("cprods", "ok", "pass", 3, map[string]any{"n": n})
		}
		if strings.TrimSpace(c.ImageURL) == "" {
			l.add("cimage", "none", "info", 1, nil)
		} else {
			l.add("cimage", "ok", "pass", 1, nil)
		}
		if n := cTitleCount[norm(c.Name+" – "+sf.SiteTitle)]; n > 1 {
			l.add("cdup", "dup", "warn", 1, map[string]any{"n": n})
		} else {
			l.add("cdup", "unique", "pass", 1, nil)
		}
		ent.Checks, ent.Score = l.checks, scoreOf(l.checks)
		rep.Categories = append(rep.Categories, ent)
	}

	// ---- Kỹ thuật / toàn website
	var s auditList
	if sf.IsPublished {
		s.add("published", "yes", "pass", 5, nil)
	} else {
		s.add("published", "no", "error", 5, nil)
	}
	if siteSEO.NoIndex {
		s.add("site_noindex", "on", "error", 5, nil)
	} else {
		s.add("site_noindex", "off", "pass", 5, nil)
	}
	dom := strings.ToLower(strings.TrimSpace(sf.Domain))
	switch {
	case dom != "" && sf.DomainStatus == "active":
		s.add("domain", "active", "pass", 2, map[string]any{"domain": dom})
	case dom != "":
		s.add("domain", "pending", "warn", 2, map[string]any{"domain": dom})
	default:
		s.add("domain", "none", "info", 2, nil)
	}
	if siteSEO.Description == "" {
		s.add("site_desc", "none", "warn", 3, nil)
	} else {
		s.add("site_desc", "ok", "pass", 3, map[string]any{"len": runeLen(siteSEO.Description)})
	}
	if siteSEO.Image == "" && strings.TrimSpace(sf.LogoURL) == "" {
		s.add("site_image", "none", "warn", 2, nil)
	} else {
		s.add("site_image", "ok", "pass", 2, nil)
	}
	sitemapURLs := sitemapPages
	if siteSEO.NoIndex {
		sitemapURLs = 0
	}
	rep.SiteURL, rep.SitemapURL = h.siteBaseURL(sf), ""
	if rep.SiteURL != "" {
		if cb := canonicalBase(sf); cb != "" {
			rep.SitemapURL = cb + "/sitemap.xml"
		} else {
			rep.SitemapURL = rep.SiteURL + "/sitemap.xml"
		}
	}
	if sitemapURLs == 0 {
		s.add("sitemap", "empty", "error", 3, nil)
	} else {
		s.add("sitemap", "ok", "pass", 3, map[string]any{"n": sitemapURLs})
	}
	if len(broken) > 0 {
		ex := broken
		if len(ex) > 5 {
			ex = ex[:5]
		}
		s.add("links", "broken", "error", 3, map[string]any{"n": len(broken), "examples": ex})
	} else {
		s.add("links", "ok", "pass", 3, nil)
	}
	navN := 0
	for _, b := range shared {
		if b.Enabled && b.Type == "header" {
			if mid, _ := b.Data["menu_id"].(string); mid != "" {
				navN += len(menuLinks(menusJSON))
			} else if items, ok := b.Data["nav_items"].([]interface{}); ok {
				navN += len(items)
			}
		}
	}
	if navN < 3 {
		s.add("nav", "few", "warn", 2, map[string]any{"n": navN})
	} else {
		s.add("nav", "ok", "pass", 2, map[string]any{"n": navN})
	}
	policies := 0
	for _, ap := range pages {
		if ap.p.Kind == models.PageKindPolicy {
			policies++
		}
	}
	if policies == 0 {
		s.add("policy", "none", "info", 2, nil)
	} else {
		s.add("policy", "ok", "pass", 2, map[string]any{"n": policies})
	}
	hasContact := false
	for _, b := range shared {
		if b.Enabled && b.Type == "footer" {
			for _, k := range []string{"phone", "email", "address"} {
				if v, _ := b.Data[k].(string); strings.TrimSpace(v) != "" {
					hasContact = true
				}
			}
		}
	}
	for _, ap := range pages {
		for _, b := range ap.blocks {
			if b.Enabled && b.Type == "contact" {
				for _, k := range []string{"phone", "email", "address"} {
					if v, _ := b.Data[k].(string); strings.TrimSpace(v) != "" {
						hasContact = true
					}
				}
			}
		}
	}
	if hasContact {
		s.add("contact", "ok", "pass", 1, nil)
	} else {
		s.add("contact", "none", "info", 1, nil)
	}
	s.add("schema", "ok", "pass", 1, nil)
	s.add("https", "ok", "pass", 1, nil)
	s.add("robots", "ok", "pass", 1, nil)
	rep.Site = auditGroup{Score: scoreOf(s.checks), Count: len(s.checks), Checks: s.checks}

	// ---- Tổng điểm: kỹ thuật 25%, trang 35%, sản phẩm 30%, danh mục 10% (nhóm không có dữ liệu thì chia lại cho các nhóm còn lại)
	rep.PagesScore, rep.ProdsScore, rep.CatsScore = avgScore(rep.Pages), avgScore(rep.Products), avgScore(rep.Categories)
	type part struct {
		w     float64
		score int
		has   bool
	}
	parts := []part{{25, rep.Site.Score, true}, {35, rep.PagesScore, len(rep.Pages) > 0}, {30, rep.ProdsScore, len(rep.Products) > 0}, {10, rep.CatsScore, len(rep.Categories) > 0}}
	var sum, wsum float64
	for _, p := range parts {
		if p.has {
			sum += p.w * float64(p.score)
			wsum += p.w
		}
	}
	if wsum > 0 {
		rep.Score = int(sum/wsum + 0.5)
	}
	rep.Grade = gradeOf(rep.Score)

	count := func(cs []auditCheck) {
		for _, c := range cs {
			rep.Counts[c.Status]++
		}
	}
	count(rep.Site.Checks)
	for _, group := range [][]auditEntity{rep.Pages, rep.Products, rep.Categories} {
		for _, e := range group {
			count(e.Checks)
		}
	}
	// Trong mỗi nhóm: điểm thấp lên trước (việc cần làm nhất ở trên cùng)
	for _, g := range []*[]auditEntity{&rep.Pages, &rep.Products, &rep.Categories} {
		sort.SliceStable(*g, func(i, j int) bool { return (*g)[i].Score < (*g)[j].Score })
	}
	if rep.Pages == nil {
		rep.Pages = []auditEntity{}
	}
	if rep.Products == nil {
		rep.Products = []auditEntity{}
	}
	if rep.Categories == nil {
		rep.Categories = []auditEntity{}
	}
	return rep
}

// siteBaseURL: địa chỉ gốc của website (tên miền riêng đang chạy, không thì địa chỉ của hệ thống kèm /s/<slug>)
func (h *StorefrontHandler) siteBaseURL(sf *models.Storefront) string {
	if cb := canonicalBase(sf); cb != "" {
		return cb
	}
	if h.Cfg != nil && strings.TrimSpace(h.Cfg.FrontendURL) != "" {
		return strings.TrimRight(strings.TrimSpace(h.Cfg.FrontendURL), "/") + "/s/" + sf.Slug
	}
	return ""
}

// ----------------------------------------------------------------- API

// SEOAudit GET /api/v1/storefront/sites/:id/seo/audit?source=draft|published
func (h *StorefrontHandler) SEOAudit(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, h.buildSEOAudit(sf, c.Query("source") == "published"))
}

// SavePageSEO PUT /api/v1/storefront/sites/:id/seo/page/:pid — sửa nhanh tiêu đề / mô tả / ảnh chia sẻ / noindex của một trang, ghi vào BẢN NHÁP
// (giữ nguyên cài đặt landing page). Con trỏ: trường không gửi thì không đổi; chuỗi rỗng = quay về tự động.
func (h *StorefrontHandler) SavePageSEO(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	var page models.StorefrontPage
	if h.DB.Where("id = ? AND storefront_id = ?", c.Param("pid"), sf.ID).First(&page).Error != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Không tìm thấy trang."})
		return
	}
	if page.Kind != models.PageKindHome && page.Kind != models.PageKindPage && page.Kind != models.PageKindPolicy {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Trang này không có SEO riêng."})
		return
	}
	var req struct {
		SEOTitle       *string `json:"seo_title"`
		SEODescription *string `json:"seo_description"`
		SEOImage       *string `json:"seo_image"`
		NoIndex        *bool   `json:"noindex"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	st := parseSettings(page.DraftSettingsJSON)
	if req.SEOTitle != nil {
		st.SEOTitle = *req.SEOTitle
	}
	if req.SEODescription != nil {
		st.SEODescription = *req.SEODescription
	}
	if req.SEOImage != nil {
		st.SEOImage = *req.SEOImage
	}
	if req.NoIndex != nil {
		st.NoIndex = *req.NoIndex
	}
	st = cleanSettings(st)
	if err := h.DB.Model(&models.StorefrontPage{}).Where("id = ?", page.ID).Update("draft_settings_json", settingsJSON(st)).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Lưu SEO của trang thất bại."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"seo_title": st.SEOTitle, "seo_description": st.SEODescription, "seo_image": st.SEOImage, "noindex": st.NoIndex})
}

// SaveSiteSEO PUT /api/v1/storefront/sites/:id/seo/site — sửa nhanh SEO mặc định của cả website (mô tả, ảnh chia sẻ, ẩn cả website), ghi vào BẢN NHÁP
func (h *StorefrontHandler) SaveSiteSEO(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	var req struct {
		Description *string `json:"description"`
		Image       *string `json:"image"`
		NoIndex     *bool   `json:"noindex"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	s := parseSiteSEO(sf.DraftSEOJSON)
	if req.Description != nil {
		s.Description = *req.Description
	}
	if req.Image != nil {
		s.Image = *req.Image
	}
	if req.NoIndex != nil {
		s.NoIndex = *req.NoIndex
	}
	raw, _ := json.Marshal(s)
	clean := sanitizeSiteSEOJSON(string(raw))
	if err := h.DB.Model(&models.Storefront{}).Where("id = ?", sf.ID).Update("draft_seo_json", clean).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Lưu SEO của website thất bại."})
		return
	}
	out := parseSiteSEO(clean)
	c.JSON(http.StatusOK, gin.H{"description": out.Description, "image": out.Image, "noindex": out.NoIndex})
}
