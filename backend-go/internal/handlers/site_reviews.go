package handlers

// Đánh giá sản phẩm (giai đoạn 5):
//   - Chủ shop tự thêm đánh giá, hoặc nhập từ AliExpress / 1688 / Taobao / file CSV (xem site_review_import.go), có ảnh + video của khách.
//   - Section "Đánh giá sản phẩm" (block `reviews`) hiện điểm trung bình, biểu đồ số sao, bộ lọc, danh sách có ảnh / video; section
//     "Video khách hàng review" (block `video_reviews`) là dải video trải nghiệm (YouTube / TikTok / Facebook / Instagram / file tải lên).
//   - Đánh giá là dữ liệu "sống" như sản phẩm: sửa / ẩn / xoá xong khách thấy ngay (không qua bản nháp / xuất bản).
//   - Đánh giá nhập từ nơi khác luôn mang nhãn nguồn (source); section có công tắc hiện nhãn "Từ AliExpress" cho khách thấy.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"fb-multipage-crm/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	maxReviewsPerSite    = 5000
	maxReviewsPerProduct = 2000
	maxReviewBodyRunes   = 2000
	maxReviewMedia       = 6
	reviewPublicPageMax  = 30
)

var reviewSources = map[string]string{
	"manual": "Khách của shop", "aliexpress": "AliExpress", "1688": "1688", "taobao": "Taobao", "shopee": "Shopee", "other": "Nguồn khác",
}

func migrateReviews(db *gorm.DB) {
	_ = db.AutoMigrate(&models.ProductReview{})
	// chống nhập trùng: cùng cửa hàng + sản phẩm + nguồn + mã gốc chỉ có một dòng
	db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_review_source ON product_reviews (storefront_id, product_id, source, source_id) WHERE source_id <> ''`)
}

// ----------------------------------------------------------------- Link video mở rộng (TikTok / Facebook / Instagram)

var (
	tiktokIDRe = regexp.MustCompile(`^\d{15,22}$`)
	igCodeRe   = regexp.MustCompile(`^[A-Za-z0-9_-]{5,20}$`)
	fbNameRe   = regexp.MustCompile(`^[A-Za-z0-9._-]{1,80}$`)
	fbIDRe     = regexp.MustCompile(`^\d{5,25}$`)
)

// parseReviewVideoLink nhận link video của khách: ngoài YouTube / Vimeo / file .mp4 (parseVideoLink) còn TikTok, Facebook, Instagram.
// Trả (loại, địa chỉ nhúng, ảnh bìa tự có, ok). Loại "embed" = khung nhúng; "video" = file phát trực tiếp.
func parseReviewVideoLink(raw string) (typ, link, poster string, ok bool) {
	if t, l, p, ok := parseVideoLink(raw); ok {
		return t, l, p, true
	}
	v := safeMediaURL(raw)
	if v == "" || strings.HasPrefix(v, "/") {
		return "", "", "", false
	}
	u, err := url.Parse(v)
	if err != nil || u.Host == "" {
		return "", "", "", false
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	segs := strings.Split(strings.Trim(u.Path, "/"), "/")
	switch host {
	case "tiktok.com", "m.tiktok.com":
		for i, s := range segs {
			if s == "video" && i+1 < len(segs) && tiktokIDRe.MatchString(segs[i+1]) {
				return "embed", "https://www.tiktok.com/embed/v2/" + segs[i+1], "", true
			}
		}
	case "instagram.com":
		if len(segs) >= 2 && (segs[0] == "reel" || segs[0] == "reels" || segs[0] == "p" || segs[0] == "tv") && igCodeRe.MatchString(segs[1]) {
			return "embed", "https://www.instagram.com/reel/" + segs[1] + "/embed", "", true
		}
	case "facebook.com", "m.facebook.com", "web.facebook.com", "fb.watch":
		var canon string
		switch {
		case host == "fb.watch":
			return "", "", "", false // link rút gọn: không biết trang đích, cần link đầy đủ
		case len(segs) >= 1 && segs[0] == "watch" && fbIDRe.MatchString(u.Query().Get("v")):
			canon = "https://www.facebook.com/watch/?v=" + u.Query().Get("v")
		case len(segs) >= 2 && segs[0] == "reel" && fbIDRe.MatchString(segs[1]):
			canon = "https://www.facebook.com/reel/" + segs[1]
		case len(segs) >= 3 && fbNameRe.MatchString(segs[0]) && segs[1] == "videos" && fbIDRe.MatchString(segs[2]):
			canon = "https://www.facebook.com/" + segs[0] + "/videos/" + segs[2]
		}
		if canon != "" {
			return "embed", "https://www.facebook.com/plugins/video.php?show_text=false&href=" + url.QueryEscape(canon), "", true
		}
	}
	return "", "", "", false
}

// ----------------------------------------------------------------- Làm sạch dữ liệu một đánh giá

type reviewReq struct {
	ProductID  *uint                `json:"product_id"` // con trỏ: không gửi = giữ nguyên
	AuthorName string               `json:"author_name"`
	Country    string               `json:"country"`
	Rating     int                  `json:"rating"`
	Title      string               `json:"title"`
	Body       string               `json:"body"`
	Variant    string               `json:"variant"`
	Media      []models.ReviewMedia `json:"media"`
	Source     string               `json:"source"`
	SourceID   string               `json:"source_id"`
	SourceURL  string               `json:"source_url"`
	ReviewedAt string               `json:"reviewed_at"` // YYYY-MM-DD hoặc RFC3339
	IsVisible  *bool                `json:"is_visible"`
	IsFeatured *bool                `json:"is_featured"`
}

// cleanReviewText: văn bản thuần (bỏ thẻ HTML), giữ xuống dòng, gọn khoảng trắng, cắt độ dài
func cleanReviewText(s string, max int) string {
	s = strings.ReplaceAll(htmlToText(s), "\r", "")
	var out []string
	blank := 0
	for _, ln := range strings.Split(s, "\n") {
		ln = strings.Join(strings.Fields(ln), " ")
		if ln == "" {
			blank++
			if blank > 1 || len(out) == 0 {
				continue
			}
		} else {
			blank = 0
		}
		out = append(out, ln)
	}
	return truncRunes(strings.TrimSpace(strings.Join(out, "\n")), max)
}

func cleanReviewMedia(in []models.ReviewMedia) []models.ReviewMedia {
	out := make([]models.ReviewMedia, 0, len(in))
	for _, m := range in {
		if len(out) >= maxReviewMedia {
			break
		}
		if strings.EqualFold(m.Type, "image") {
			if u := safeMediaURL(m.URL); u != "" {
				out = append(out, models.ReviewMedia{Type: "image", URL: u})
			}
			continue
		}
		if typ, link, poster, ok := parseReviewVideoLink(m.URL); ok {
			if p := safeMediaURL(m.Poster); p != "" {
				poster = p
			}
			out = append(out, models.ReviewMedia{Type: typ, URL: link, Poster: poster})
		}
	}
	return out
}

func parseReviewDate(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02", "02/01/2006", "2/1/2006", "02-01-2006", "2006/01/02", "02 Jan 2006", "2 Jan 2006", "Jan 2, 2006"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// apply ghi dữ liệu (đã làm sạch) vào một đánh giá; trả thông báo lỗi tiếng Việt nếu không hợp lệ
func (r *reviewReq) apply(p *models.ProductReview, isNew bool) string {
	name := oneLine(r.AuthorName, 120)
	if name == "" {
		name = "Khách hàng"
	}
	if r.Rating < 1 || r.Rating > 5 {
		return "Số sao phải từ 1 đến 5."
	}
	body := cleanReviewText(r.Body, maxReviewBodyRunes)
	media := cleanReviewMedia(r.Media)
	if body == "" && len(media) == 0 && oneLine(r.Title, 160) == "" {
		return "Đánh giá cần có nội dung, tiêu đề hoặc ảnh / video."
	}
	src := strings.ToLower(strings.TrimSpace(r.Source))
	if _, ok := reviewSources[src]; !ok {
		src = "manual"
	}
	p.AuthorName, p.Country = name, oneLine(r.Country, 40)
	p.Rating = r.Rating
	p.Title, p.Body, p.Variant = oneLine(r.Title, 160), body, oneLine(r.Variant, 200)
	p.Media = media
	if mb, err := jsonMarshal(media); err == nil {
		p.MediaJSON = mb
	}
	if isNew || r.Source != "" {
		p.Source = src
	}
	if isNew {
		p.SourceID = truncRunes(strings.TrimSpace(r.SourceID), 80)
		p.SourceURL = cleanSourceURL(r.SourceURL)
	}
	now := time.Now()
	if t, ok := parseReviewDate(r.ReviewedAt); ok && t.Year() >= 2000 {
		if t.After(now) {
			t = now
		}
		p.ReviewedAt = t
	} else if p.ReviewedAt.IsZero() {
		p.ReviewedAt = now
	}
	if r.IsVisible != nil {
		p.IsVisible = *r.IsVisible
	} else if isNew {
		p.IsVisible = true
	}
	if r.IsFeatured != nil {
		p.IsFeatured = *r.IsFeatured
	}
	return ""
}

// resolveReviewProduct: id sản phẩm phải thuộc website (0 = đánh giá chung của cửa hàng)
func (h *StorefrontHandler) resolveReviewProduct(sf *models.Storefront, id uint) (uint, bool) {
	if id == 0 {
		return 0, true
	}
	var n int64
	h.DB.Model(&models.Product{}).Where("id = ? AND storefront_id = ?", id, sf.ID).Count(&n)
	return id, n > 0
}

// reviewRoom: số đánh giá còn thêm được (theo giới hạn website và sản phẩm)
func (h *StorefrontHandler) reviewRoom(siteID, productID uint) int {
	var site, prod int64
	h.DB.Model(&models.ProductReview{}).Where("storefront_id = ?", siteID).Count(&site)
	h.DB.Model(&models.ProductReview{}).Where("storefront_id = ? AND product_id = ?", siteID, productID).Count(&prod)
	room := maxReviewsPerSite - int(site)
	if r := maxReviewsPerProduct - int(prod); r < room {
		room = r
	}
	if room < 0 {
		room = 0
	}
	return room
}

// createReviews tạo nhiều đánh giá (thêm tay / nhập hàng loạt): bỏ qua dòng không hợp lệ hoặc trùng (cùng nguồn + mã gốc)
func (h *StorefrontHandler) createReviews(sf *models.Storefront, productID uint, drafts []reviewReq) (created, skipped int, errs []string) {
	room := h.reviewRoom(sf.ID, productID)
	if room == 0 {
		return 0, len(drafts), []string{fmt.Sprintf("Đã đạt giới hạn đánh giá (%d mỗi sản phẩm, %d mỗi website).", maxReviewsPerProduct, maxReviewsPerSite)}
	}
	// các mã gốc đã có (để bỏ qua trùng)
	have := map[string]bool{}
	var ids []string
	for _, d := range drafts {
		if s := strings.TrimSpace(d.SourceID); s != "" {
			ids = append(ids, s)
		}
	}
	if len(ids) > 0 {
		var rows []models.ProductReview
		h.DB.Select("source, source_id").Where("storefront_id = ? AND product_id = ? AND source_id IN ?", sf.ID, productID, ids).Find(&rows)
		for _, r := range rows {
			have[r.Source+"|"+r.SourceID] = true
		}
	}
	for i, d := range drafts {
		if created >= room {
			skipped += len(drafts) - i
			errs = append(errs, "Đã đạt giới hạn số đánh giá, các đánh giá còn lại bị bỏ qua.")
			break
		}
		src := strings.ToLower(strings.TrimSpace(d.Source))
		if _, ok := reviewSources[src]; !ok {
			src = "manual"
		}
		if sid := strings.TrimSpace(d.SourceID); sid != "" && have[src+"|"+sid] {
			skipped++
			continue
		}
		p := models.ProductReview{StorefrontID: sf.ID, UserID: sf.UserID, ProductID: productID}
		if msg := d.apply(&p, true); msg != "" {
			skipped++
			if len(errs) < 5 {
				errs = append(errs, fmt.Sprintf("Đánh giá #%d: %s", i+1, msg))
			}
			continue
		}
		if err := h.DB.Create(&p).Error; err != nil {
			skipped++ // thường là trùng (chỉ mục duy nhất) khi hai yêu cầu chạy cùng lúc
			continue
		}
		have[p.Source+"|"+p.SourceID] = true
		created++
	}
	return created, skipped, errs
}

// ----------------------------------------------------------------- Thống kê số sao

type ratingStats struct {
	Count     int64    `json:"count"`
	Avg       float64  `json:"avg"`
	Dist      [5]int64 `json:"dist"` // Dist[0] = số đánh giá 1 sao ... Dist[4] = 5 sao
	WithMedia int64    `json:"with_media"`
}

// reviewStats: thống kê các đánh giá ĐANG HIỆN của một sản phẩm (productID = 0: cả cửa hàng)
func (h *StorefrontHandler) reviewStats(siteID, productID uint) ratingStats {
	var st ratingStats
	var rows []struct {
		Rating int
		N      int64
	}
	q := h.DB.Model(&models.ProductReview{}).Select("rating, COUNT(*) AS n").Where("storefront_id = ? AND is_visible = ?", siteID, true)
	if productID > 0 {
		q = q.Where("product_id = ?", productID)
	}
	q.Group("rating").Scan(&rows)
	var sum int64
	for _, r := range rows {
		if r.Rating >= 1 && r.Rating <= 5 {
			st.Dist[r.Rating-1] = r.N
			st.Count += r.N
			sum += int64(r.Rating) * r.N
		}
	}
	if st.Count > 0 {
		st.Avg = float64(int(float64(sum)/float64(st.Count)*10+0.5)) / 10
	}
	mq := h.DB.Model(&models.ProductReview{}).Where("storefront_id = ? AND is_visible = ? AND media_json LIKE ?", siteID, true, `%"url"%`)
	if productID > 0 {
		mq = mq.Where("product_id = ?", productID)
	}
	mq.Count(&st.WithMedia)
	return st
}

// ----------------------------------------------------------------- Công khai

func publicReview(r models.ProductReview) gin.H {
	media := r.Media
	if media == nil {
		media = []models.ReviewMedia{}
	}
	return gin.H{
		"id": r.ID, "name": r.AuthorName, "country": r.Country, "rating": r.Rating, "title": r.Title, "body": r.Body, "variant": r.Variant,
		"media": media, "source": r.Source, "date": r.ReviewedAt.UTC().Format("2006-01-02"), "featured": r.IsFeatured, "product_id": r.ProductID,
	}
}

// GetPublicReviews GET /api/v1/storefront/public/reviews?slug=...&pid=...&page=1&limit=10&filter=all|photo|1..5&sort=featured|newest|top
// pid = 0 hoặc bỏ trống: đánh giá của cả cửa hàng (kèm tên sản phẩm); có pid: đánh giá của sản phẩm đó.
func (h *StorefrontHandler) GetPublicReviews(c *gin.Context) {
	sf, ok := h.findPublishedSite(c)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "Không tìm thấy cửa hàng."})
		return
	}
	pid, _ := strconv.Atoi(c.Query("pid"))
	if pid < 0 {
		pid = 0
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "10"))
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > reviewPublicPageMax {
		limit = 10
	}
	q := h.DB.Model(&models.ProductReview{}).Where("storefront_id = ? AND is_visible = ?", sf.ID, true)
	if pid > 0 {
		q = q.Where("product_id = ?", pid)
	}
	switch f := c.DefaultQuery("filter", "all"); f {
	case "photo":
		q = q.Where("media_json LIKE ?", `%"url"%`)
	case "1", "2", "3", "4", "5":
		q = q.Where("rating = ?", f)
	}
	switch c.DefaultQuery("sort", "featured") {
	case "newest":
		q = q.Order("reviewed_at DESC, id DESC")
	case "top":
		q = q.Order("rating DESC, reviewed_at DESC, id DESC")
	default:
		q = q.Order("is_featured DESC, reviewed_at DESC, id DESC")
	}
	var total int64
	q.Count(&total)
	var rows []models.ProductReview
	q.Offset((page - 1) * limit).Limit(limit).Find(&rows)

	names := map[uint]string{}
	if pid == 0 && len(rows) > 0 {
		var pids []uint
		for _, r := range rows {
			pids = append(pids, r.ProductID)
		}
		var prods []models.Product
		h.DB.Select("id, name").Where("storefront_id = ? AND id IN ?", sf.ID, pids).Find(&prods)
		for _, p := range prods {
			names[p.ID] = p.Name
		}
	}
	out := make([]gin.H, 0, len(rows))
	for _, r := range rows {
		j := publicReview(r)
		if pid == 0 {
			j["product_name"] = names[r.ProductID]
		}
		out = append(out, j)
	}
	c.Header("Cache-Control", "public, max-age=30")
	c.JSON(http.StatusOK, gin.H{"summary": h.reviewStats(sf.ID, uint(pid)), "reviews": out, "total": total, "page": page, "limit": limit})
}

// ----------------------------------------------------------------- Quản lý (chủ shop)

func (h *StorefrontHandler) loadOwnedReview(c *gin.Context, sf *models.Storefront) (models.ProductReview, bool) {
	var r models.ProductReview
	id, err := strconv.Atoi(c.Param("rid"))
	if err != nil || id <= 0 || h.DB.Where("id = ? AND storefront_id = ?", id, sf.ID).Limit(1).Find(&r).RowsAffected == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Không tìm thấy đánh giá."})
		return r, false
	}
	return r, true
}

// ListReviews GET /api/v1/storefront/sites/:id/reviews?product_id=&status=visible|hidden&q=&rating=&source=&page=&limit=
func (h *StorefrontHandler) ListReviews(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "30"))
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 30
	}
	q := h.DB.Model(&models.ProductReview{}).Where("storefront_id = ?", sf.ID)
	var statsPID uint // thống kê theo sản phẩm đang lọc (0 = cả cửa hàng): trình chỉnh sửa xem trước đúng số liệu khách sẽ thấy
	if v := c.Query("product_id"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			q = q.Where("product_id = ?", n)
			statsPID = uint(n)
		}
	}
	switch c.Query("status") {
	case "visible":
		q = q.Where("is_visible = ?", true)
	case "hidden":
		q = q.Where("is_visible = ?", false)
	}
	if v := c.Query("rating"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 5 {
			q = q.Where("rating = ?", n)
		}
	}
	if v := c.Query("source"); v != "" {
		if _, ok := reviewSources[v]; ok {
			q = q.Where("source = ?", v)
		}
	}
	if v := oneLine(c.Query("q"), 80); v != "" {
		like := "%" + strings.ToLower(v) + "%"
		q = q.Where("LOWER(author_name) LIKE ? OR LOWER(body) LIKE ? OR LOWER(title) LIKE ?", like, like, like)
	}
	var total int64
	q.Count(&total)
	var rows []models.ProductReview
	q.Order("reviewed_at DESC, id DESC").Offset((page - 1) * limit).Limit(limit).Find(&rows)

	var prods []models.Product
	h.DB.Select("id, name").Where("storefront_id = ?", sf.ID).Order("id ASC").Find(&prods)
	names := map[uint]string{}
	for _, p := range prods {
		names[p.ID] = p.Name
	}
	type perProduct struct {
		ProductID uint    `json:"product_id"`
		Name      string  `json:"name"`
		Count     int64   `json:"count"`
		Hidden    int64   `json:"hidden"`
		Avg       float64 `json:"avg"`
	}
	var grp []struct {
		ProductID uint
		N         int64
		Hidden    int64
		Avg       float64
	}
	h.DB.Model(&models.ProductReview{}).Select("product_id, COUNT(*) AS n, SUM(CASE WHEN is_visible THEN 0 ELSE 1 END) AS hidden, AVG(rating) AS avg").
		Where("storefront_id = ?", sf.ID).Group("product_id").Order("n DESC").Scan(&grp)
	summary := make([]perProduct, 0, len(grp))
	for _, g := range grp {
		nm := names[g.ProductID]
		if g.ProductID == 0 {
			nm = "Đánh giá chung của cửa hàng"
		}
		summary = append(summary, perProduct{g.ProductID, nm, g.N, g.Hidden, float64(int(g.Avg*10+0.5)) / 10})
	}
	out := make([]gin.H, 0, len(rows))
	for _, r := range rows {
		out = append(out, gin.H{
			"id": r.ID, "product_id": r.ProductID, "product_name": names[r.ProductID], "author_name": r.AuthorName, "country": r.Country, "rating": r.Rating,
			"title": r.Title, "body": r.Body, "variant": r.Variant, "media": r.Media, "source": r.Source, "source_url": r.SourceURL,
			"reviewed_at": r.ReviewedAt.UTC().Format("2006-01-02"), "is_visible": r.IsVisible, "is_featured": r.IsFeatured,
		})
	}
	c.JSON(http.StatusOK, gin.H{"reviews": out, "total": total, "page": page, "limit": limit, "products": summary,
		"stats": h.reviewStats(sf.ID, statsPID), "max_per_site": maxReviewsPerSite, "max_per_product": maxReviewsPerProduct})
}

// CreateReview POST /api/v1/storefront/sites/:id/reviews
func (h *StorefrontHandler) CreateReview(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	var req reviewReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	var pid uint
	if req.ProductID != nil {
		pid = *req.ProductID
	}
	pid, valid := h.resolveReviewProduct(sf, pid)
	if !valid {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Sản phẩm không thuộc website này."})
		return
	}
	if h.reviewRoom(sf.ID, pid) == 0 {
		c.JSON(http.StatusForbidden, gin.H{"error": fmt.Sprintf("Đã đạt giới hạn đánh giá (%d mỗi sản phẩm, %d mỗi website).", maxReviewsPerProduct, maxReviewsPerSite), "code": "limit_reached"})
		return
	}
	p := models.ProductReview{StorefrontID: sf.ID, UserID: sf.UserID, ProductID: pid}
	if msg := req.apply(&p, true); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}
	if err := h.DB.Create(&p).Error; err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": "Không lưu được đánh giá (có thể bị trùng)."})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"review": p})
}

// UpdateReview PUT /api/v1/storefront/sites/:id/reviews/:rid
func (h *StorefrontHandler) UpdateReview(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	p, ok := h.loadOwnedReview(c, sf)
	if !ok {
		return
	}
	var req reviewReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	if req.ProductID != nil && *req.ProductID != p.ProductID {
		pid, valid := h.resolveReviewProduct(sf, *req.ProductID)
		if !valid {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Sản phẩm không thuộc website này."})
			return
		}
		p.ProductID = pid
	}
	if msg := req.apply(&p, false); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}
	if err := h.DB.Save(&p).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Lưu đánh giá thất bại."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"review": p})
}

// DeleteReview DELETE /api/v1/storefront/sites/:id/reviews/:rid
func (h *StorefrontHandler) DeleteReview(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	p, ok := h.loadOwnedReview(c, sf)
	if !ok {
		return
	}
	h.DB.Delete(&models.ProductReview{}, p.ID)
	c.JSON(http.StatusOK, gin.H{"message": "Đã xoá đánh giá."})
}

// BulkReviews POST /api/v1/storefront/sites/:id/reviews/bulk {ids:[...], action: show|hide|delete|feature|unfeature}
func (h *StorefrontHandler) BulkReviews(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	var req struct {
		IDs    []uint `json:"ids"`
		Action string `json:"action"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.IDs) == 0 || len(req.IDs) > 500 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ (chọn 1–500 đánh giá)."})
		return
	}
	q := h.DB.Model(&models.ProductReview{}).Where("storefront_id = ? AND id IN ?", sf.ID, req.IDs)
	var res *gorm.DB
	switch req.Action {
	case "show":
		res = q.Update("is_visible", true)
	case "hide":
		res = q.Update("is_visible", false)
	case "feature":
		res = q.Update("is_featured", true)
	case "unfeature":
		res = q.Update("is_featured", false)
	case "delete":
		res = h.DB.Where("storefront_id = ? AND id IN ?", sf.ID, req.IDs).Delete(&models.ProductReview{})
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "Thao tác không hợp lệ."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"affected": res.RowsAffected})
}

// ----------------------------------------------------------------- Video khách hàng review (block video_reviews)

const maxVideoReviewItems = 24

// normalizeVideoReviews làm sạch section "Video khách hàng review": mỗi mục có url (link dán) → kind + src (địa chỉ phát / nhúng đã chuẩn hoá).
// Link không hỗ trợ: giữ mục nhưng kind rỗng (trình chỉnh sửa báo lỗi, khách không thấy mục đó).
func normalizeVideoReviews(data map[string]interface{}) {
	arr, _ := data["items"].([]interface{})
	out := make([]interface{}, 0, len(arr))
	for _, raw := range arr {
		if len(out) >= maxVideoReviewItems {
			break
		}
		m, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		link, _ := m["url"].(string)
		item := map[string]interface{}{"kind": "", "src": ""}
		for _, k := range []string{"name", "caption", "link_label"} {
			if s, _ := m[k].(string); s != "" {
				item[k] = oneLine(s, 160)
			}
		}
		for _, k := range []string{"link", "poster_url"} {
			if s, _ := m[k].(string); s != "" {
				item[k] = s // đã qua safeLink / safeMediaURL ở sanitizeValue
			}
		}
		item["url"] = link
		if typ, src, poster, ok := parseReviewVideoLink(link); ok {
			if typ == "video" {
				item["kind"] = "file"
			} else {
				item["kind"] = "embed"
			}
			item["src"] = src
			if p, _ := item["poster_url"].(string); p == "" && poster != "" {
				item["poster_url"] = poster
			}
		}
		out = append(out, item)
	}
	data["items"] = out
}

func jsonMarshal(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}
