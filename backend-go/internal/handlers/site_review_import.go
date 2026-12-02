package handlers

// Nhập đánh giá sản phẩm từ nơi khác (giai đoạn 5). Luôn là 2 bước: XEM TRƯỚC (máy chủ lấy / đọc, KHÔNG lưu) rồi chủ shop chọn
// những đánh giá muốn giữ → lưu hàng loạt (POST /reviews/bulk-create). Các nguồn:
//   - AliExpress (link sản phẩm): lấy từ API đánh giá công khai của AliExpress (số sao, nội dung, ảnh khách, phân loại). Nếu máy chủ bị chặn
//     (captcha / giới hạn) thì báo và hướng dẫn dùng cách dán nội dung.
//   - 1688 / Taobao / Shopee / trang bất kỳ: các trang này chặn máy chủ (captcha trượt, bắt đăng nhập) nên chủ shop DÁN nội dung phần đánh
//     giá (Ctrl+A, Ctrl+C trong trình duyệt của họ) → AI tách thành từng đánh giá (tên, số sao, nội dung, ngày, phân loại, ảnh nếu có).
//   - File CSV (Judge.me, Shopify, Excel xuất ra CSV...): nhận diện cột tự động (tên, số sao, nội dung, ngày, ảnh...).
// Tuỳ chọn dịch sang tiếng Việt bằng AI. Đánh giá nhập về mang nhãn nguồn; chống nhập trùng theo (nguồn, mã gốc).

import (
	"crypto/sha1"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"fb-multipage-crm/internal/models"

	"github.com/gin-gonic/gin"
)

const (
	maxReviewImport      = 300
	maxReviewImportBytes = 600 << 10
	maxPasteChunkRunes   = 9000
	maxPasteChunks       = 5
)

// bomChar: ký tự BOM đầu file (Excel / Windows hay thêm vào file CSV)
var bomChar = string(rune(0xFEFF))

// aliexpressFeedbackURL: API đánh giá công khai của AliExpress (biến để test trỏ tới máy chủ giả)
var aliexpressFeedbackURL = "https://feedback.aliexpress.com/pc/searchEvaluation.do"

// reviewFetchClient: client lấy đánh giá từ nguồn ngoài (test thay bằng client cho phép 127.0.0.1)
var reviewFetchClient = func() *http.Client { return newSafeHTTPClient(30 * time.Second) }

type reviewDraft struct {
	reviewReq
	Duplicate   bool `json:"duplicate"`    // đã có trong cửa hàng (cùng nguồn + mã gốc): giao diện bỏ chọn sẵn
	Translated  bool `json:"translated"`   // nội dung đã được AI dịch
	RatingGuess bool `json:"rating_guess"` // nguồn không có số sao rõ ràng, tạm đặt 5 — chủ shop cần xem lại
}

// ----------------------------------------------------------------- AliExpress

var (
	aeProductRe = regexp.MustCompile(`/(?:item|i)/(\d{8,20})`)
	aeShipsRe   = regexp.MustCompile(`(?i)\s*ships\s*from\s*:.*$`)
)

func aliexpressProductID(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	if m := aeProductRe.FindStringSubmatch(u.Path); m != nil {
		return m[1]
	}
	if id := u.Query().Get("productId"); regexp.MustCompile(`^\d{8,20}$`).MatchString(id) {
		return id
	}
	return ""
}

type aeReview struct {
	BuyerName        string      `json:"buyerName"`
	BuyerCountry     string      `json:"buyerCountry"`
	BuyerEval        int         `json:"buyerEval"` // 20 / 40 / 60 / 80 / 100
	BuyerFeedback    string      `json:"buyerFeedback"`
	BuyerTranslation string      `json:"buyerTranslationFeedback"`
	EvalDate         string      `json:"evalDate"`
	SkuInfo          string      `json:"skuInfo"`
	Images           []string    `json:"images"`
	EvaluationIDStr  string      `json:"evaluationIdStr"`
	EvaluationID     json.Number `json:"evaluationId"`
}

type aeResponse struct {
	Data struct {
		TotalNum      int        `json:"totalNum"`
		TotalPage     int        `json:"totalPage"`
		EvaViewList   []aeReview `json:"evaViewList"`
		ProductStatis struct {
			Avg   float64 `json:"evarageStar"`
			Total int     `json:"totalNum"`
		} `json:"productEvaluationStatistic"`
	} `json:"data"`
}

// aeVariant: "Color:Black Ships From:China Mainland" → "Màu: Black" (bỏ phần kho gửi hàng)
func aeVariant(sku string) string {
	sku = aeShipsRe.ReplaceAllString(strings.TrimSpace(sku), "")
	sku = strings.NewReplacer("Color:", "Màu: ", "Colour:", "Màu: ", "color:", "Màu: ", "màu:", "Màu: ", "Size:", "Size: ", "size:", "Size: ").Replace(sku)
	return oneLine(sku, 200)
}

func aeToDraft(r aeReview, productURL string) (reviewDraft, bool) {
	rating := int(math.Round(float64(r.BuyerEval) / 20))
	if rating < 1 {
		rating = 1
	}
	if rating > 5 {
		rating = 5
	}
	text := strings.TrimSpace(r.BuyerTranslation)
	if text == "" {
		text = strings.TrimSpace(r.BuyerFeedback)
	}
	var media []models.ReviewMedia
	for _, im := range r.Images {
		if u := safeMediaURL(strings.Replace(im, "http://", "https://", 1)); u != "" {
			media = append(media, models.ReviewMedia{Type: "image", URL: u})
		}
	}
	if text == "" && len(media) == 0 {
		return reviewDraft{}, false // chỉ có số sao, không có nội dung: không đáng hiện
	}
	name := oneLine(r.BuyerName, 120)
	if name == "" || strings.EqualFold(name, "AliExpress Shopper") {
		name = "Khách hàng"
	}
	id := strings.TrimSpace(r.EvaluationIDStr)
	if id == "" {
		id = r.EvaluationID.String()
	}
	d := reviewDraft{reviewReq: reviewReq{
		AuthorName: name, Country: oneLine(r.BuyerCountry, 40), Rating: rating, Body: text, Variant: aeVariant(r.SkuInfo), Media: media,
		Source: "aliexpress", SourceID: id, SourceURL: productURL,
	}}
	if t, ok := parseReviewDate(r.EvalDate); ok {
		d.ReviewedAt = t.Format("2006-01-02")
	}
	return d, true
}

// fetchAliExpressReviews lấy tối đa `count` đánh giá (lọc theo số sao tối thiểu / chỉ có ảnh). Lỗi → (nil, thông báo cho người dùng).
func fetchAliExpressReviews(productID, productURL string, count, minRating int, onlyPhotos bool) (drafts []reviewDraft, total int, avg float64, warn string) {
	client := reviewFetchClient()
	filter := "all"
	if onlyPhotos {
		filter = "image"
	}
	const pageSize = 50
	for page := 1; page <= 8 && len(drafts) < count; page++ {
		q := url.Values{"productId": {productID}, "lang": {"en_US"}, "country": {"US"}, "page": {strconv.Itoa(page)}, "pageSize": {strconv.Itoa(pageSize)}, "filter": {filter}, "sort": {"complex_default"}}
		body, _, _, err := fetchLimited(client, aliexpressFeedbackURL+"?"+q.Encode(), 4<<20, map[string]string{
			"Accept": "application/json,text/plain,*/*", "Accept-Language": "en-US,en;q=0.9",
			"User-Agent": "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120 Safari/537.36",
		})
		if err != nil {
			if len(drafts) > 0 {
				return drafts, total, avg, "AliExpress ngừng trả dữ liệu giữa chừng, chỉ lấy được một phần."
			}
			return nil, 0, 0, "Không lấy được đánh giá từ AliExpress: " + shortErr(err) + ". Hãy dùng cách “Dán nội dung” hoặc file CSV."
		}
		var res aeResponse
		if err := json.Unmarshal(body, &res); err != nil {
			if len(drafts) > 0 {
				return drafts, total, avg, "AliExpress trả dữ liệu không đọc được ở các trang sau, chỉ lấy được một phần."
			}
			return nil, 0, 0, "AliExpress không trả dữ liệu đánh giá (có thể đang chặn máy chủ). Hãy dùng cách “Dán nội dung” hoặc file CSV."
		}
		total, avg = res.Data.TotalNum, res.Data.ProductStatis.Avg
		for _, r := range res.Data.EvaViewList {
			if d, ok := aeToDraft(r, productURL); ok && d.Rating >= minRating {
				drafts = append(drafts, d)
				if len(drafts) >= count {
					break
				}
			}
		}
		if len(res.Data.EvaViewList) < pageSize || (res.Data.TotalPage > 0 && page >= res.Data.TotalPage) {
			break
		}
	}
	return drafts, total, avg, ""
}

// ----------------------------------------------------------------- CSV

func normHeader(s string) string {
	s = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(s, bomChar)))
	var b strings.Builder
	for _, r := range s {
		for _, t := range viTable { // "Nội dung" → "noidung" (cột tiếng Việt có dấu cũng nhận được)
			if strings.ContainsRune(t.chars, r) {
				r = t.base
				break
			}
		}
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r > 127 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var csvCols = map[string][]string{
	"author":  {"author", "name", "reviewername", "reviewer", "customer", "customername", "buyername", "buyer", "user", "tên", "hoten", "nguoidanhgia", "ten"},
	"rating":  {"rating", "stars", "star", "score", "reviewrating", "sao", "diem", "sosao", "danhgia"},
	"title":   {"title", "reviewtitle", "headline", "tieude"},
	"body":    {"body", "review", "reviewbody", "content", "text", "comment", "feedback", "reviewcontent", "noidung", "binhluan", "nhanxet", "reviewtext"},
	"date":    {"date", "reviewdate", "createdat", "reviewedat", "time", "ngay", "ngaydanhgia", "created"},
	"variant": {"variant", "variation", "sku", "option", "skuinfo", "phanloai", "options"},
	"country": {"country", "quocgia", "location"},
	"images":  {"images", "imageurls", "pictureurls", "photos", "photourls", "picture", "image", "anh", "hinhanh", "reviewimages"},
	"video":   {"video", "videourl", "videourls"},
}

func csvDelimiter(first string) rune {
	best, n := ',', strings.Count(first, ",")
	if c := strings.Count(first, ";"); c > n {
		best, n = ';', c
	}
	if c := strings.Count(first, "\t"); c > n {
		best = '\t'
	}
	return best
}

var imgSplitRe = regexp.MustCompile(`[,;|\s]+`)

func parseRatingCell(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	if n := strings.Count(s, "★") + strings.Count(s, "⭐"); n > 0 {
		return min(n, 5), true
	}
	if i := strings.Index(s, "/"); i > 0 {
		s = s[:i]
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(strings.Fields(strings.ReplaceAll(s, ",", "."))[0]), 64)
	if err != nil {
		return 0, false
	}
	n := int(math.Round(f))
	if f > 5 && f <= 100 { // thang 100 (AliExpress: 20..100)
		n = int(math.Round(f / 20))
	}
	if n < 1 || n > 5 {
		return 0, false
	}
	return n, true
}

// parseReviewCSV đọc file CSV (dấu phân cách , ; hoặc tab; dòng đầu là tiêu đề cột). Trả đánh giá + cảnh báo.
func parseReviewCSV(text string) ([]reviewDraft, []string) {
	text = strings.TrimSpace(strings.TrimPrefix(text, bomChar))
	if text == "" {
		return nil, []string{"File trống."}
	}
	first := text
	if i := strings.IndexAny(text, "\r\n"); i > 0 {
		first = text[:i]
	}
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = csvDelimiter(first)
	r.LazyQuotes = true
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil && len(rows) < 2 {
		return nil, []string{"Không đọc được file CSV: " + shortErr(err)}
	}
	if len(rows) < 2 {
		return nil, []string{"File CSV cần dòng tiêu đề cột và ít nhất một dòng đánh giá."}
	}
	idx := map[string]int{}
	for ci, h := range rows[0] {
		nh := normHeader(h)
		for key, syn := range csvCols {
			if _, done := idx[key]; done {
				continue
			}
			for _, s := range syn {
				if nh == s {
					idx[key] = ci
					break
				}
			}
		}
	}
	if _, ok := idx["body"]; !ok {
		if _, ok2 := idx["title"]; !ok2 {
			return nil, []string{"Không tìm thấy cột nội dung đánh giá. Hãy đặt tiêu đề cột là: review, content, body hoặc nội dung (và rating, author, date, images...)."}
		}
	}
	get := func(row []string, key string) string {
		if i, ok := idx[key]; ok && i < len(row) {
			return strings.TrimSpace(row[i])
		}
		return ""
	}
	var out []reviewDraft
	var warns []string
	guessed := 0
	for ri, row := range rows[1:] {
		if len(out) >= maxReviewImport {
			warns = append(warns, fmt.Sprintf("Chỉ đọc %d đánh giá đầu tiên.", maxReviewImport))
			break
		}
		d := reviewDraft{reviewReq: reviewReq{
			AuthorName: get(row, "author"), Country: get(row, "country"), Title: get(row, "title"), Body: get(row, "body"), Variant: get(row, "variant"), ReviewedAt: get(row, "date"),
		}}
		if d.Body == "" && d.Title == "" {
			continue
		}
		if n, ok := parseRatingCell(get(row, "rating")); ok {
			d.Rating = n
		} else {
			d.Rating, d.RatingGuess = 5, true
			guessed++
		}
		for _, im := range imgSplitRe.Split(get(row, "images"), -1) {
			if u := safeMediaURL(im); u != "" && strings.HasPrefix(u, "http") {
				d.Media = append(d.Media, models.ReviewMedia{Type: "image", URL: u})
			}
		}
		if v := get(row, "video"); v != "" {
			d.Media = append(d.Media, models.ReviewMedia{Type: "video", URL: v})
		}
		_ = ri
		out = append(out, d)
	}
	if guessed > 0 {
		warns = append(warns, fmt.Sprintf("%d đánh giá không có số sao rõ ràng nên tạm đặt 5 sao — hãy xem lại.", guessed))
	}
	return out, warns
}

// ----------------------------------------------------------------- Dán nội dung (1688, Taobao, Shopee, trang bất kỳ) → AI

type aiReview struct {
	Author  string   `json:"author"`
	Rating  *float64 `json:"rating"`
	Text    string   `json:"text"`
	Date    string   `json:"date"`
	Variant string   `json:"variant"`
	Country string   `json:"country"`
	Images  []string `json:"image_urls"`
}

func chunkRunes(s string, size, maxChunks int) []string {
	r := []rune(s)
	var out []string
	for i := 0; i < len(r) && len(out) < maxChunks; i += size {
		end := i + size
		if end > len(r) {
			end = len(r)
		}
		out = append(out, string(r[i:end]))
	}
	return out
}

func (h *StorefrontHandler) aiExtractReviews(chunk, langName string, translate bool) ([]aiReview, error) {
	task := "Keep every review text in its original language."
	if translate {
		task = "Translate each review text and variant into natural, faithful " + langName + " (keep brand names, model numbers and numbers)."
	}
	system := "You extract customer product reviews from the text of a web page (copied from 1688, Taobao, AliExpress, Shopee, Amazon or a similar shop). " +
		"The text is noisy: it contains menus, product details, prices and recommendations — IGNORE everything that is not a customer review. " +
		"Return ONLY a JSON object: {\"reviews\": [{\"author\": string, \"rating\": number|null, \"text\": string, \"date\": string|null, \"variant\": string|null, \"country\": string|null, \"image_urls\": [string]}]}. " +
		"Rules: one array item per review, in page order, at most 60; author: the reviewer's displayed name (may be masked like 'a***b'), or empty; " +
		"rating: integer 1-5 if the review shows stars/score (a 100-point score maps to 1-5), else null — never guess; " +
		"text: the review content only (no author/date/variant lines); skip reviews with no text; date as YYYY-MM-DD if shown, else null; " +
		"variant: the purchased option (color/size) if shown, else null; image_urls: only full http(s) image URLs that appear in the text, else []. " +
		task + " Never invent reviews, names or numbers."
	reply, err := h.AI.callUniversalChatAI(system, chunk, true)
	if err != nil {
		return nil, err
	}
	raw, err := parseAIObject(reply)
	if err != nil {
		return nil, errAIBadFormat
	}
	b, _ := json.Marshal(raw["reviews"])
	var out []aiReview
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, errAIBadFormat
	}
	return out, nil
}

func (h *StorefrontHandler) extractPastedReviews(text, source, langName string, translate bool) ([]reviewDraft, []string) {
	if h.AI == nil {
		return nil, []string{"Chưa cấu hình AI nên chưa tách được đánh giá từ nội dung dán. Hãy dùng file CSV hoặc thêm tay."}
	}
	var out []reviewDraft
	var warns []string
	guessed := 0
	deadline := time.Now().Add(translateBudget)
	for ci, chunk := range chunkRunes(text, maxPasteChunkRunes, maxPasteChunks) {
		if time.Now().After(deadline) {
			warns = append(warns, "Hết thời gian xử lý, chỉ đọc được một phần nội dung đã dán.")
			break
		}
		rs, err := h.aiExtractReviews(chunk, langName, translate)
		if err != nil {
			warns = append(warns, fmt.Sprintf("AI chưa đọc được phần %d của nội dung dán: %s", ci+1, shortErr(err)))
			continue
		}
		for _, a := range rs {
			if strings.TrimSpace(a.Text) == "" || len(out) >= maxReviewImport {
				continue
			}
			d := reviewDraft{reviewReq: reviewReq{AuthorName: a.Author, Country: a.Country, Body: a.Text, Variant: a.Variant, ReviewedAt: a.Date, Source: source}, Translated: translate}
			if a.Rating != nil {
				v := *a.Rating
				if v > 5 && v <= 100 {
					v = v / 20
				}
				if n := int(math.Round(v)); n >= 1 && n <= 5 {
					d.Rating = n
				}
			}
			if d.Rating == 0 {
				d.Rating, d.RatingGuess = 5, true
				guessed++
			}
			for _, im := range a.Images {
				if u := safeMediaURL(im); u != "" && strings.HasPrefix(u, "http") {
					d.Media = append(d.Media, models.ReviewMedia{Type: "image", URL: u})
				}
			}
			out = append(out, d)
		}
	}
	if guessed > 0 {
		warns = append(warns, fmt.Sprintf("%d đánh giá không thấy số sao trong nội dung dán nên tạm đặt 5 sao — hãy xem lại và sửa số sao cho đúng.", guessed))
	}
	return out, warns
}

// ----------------------------------------------------------------- Dịch

var viLetterRe = regexp.MustCompile(`[àáạảãâầấậẩẫăằắặẳẵèéẹẻẽêềếệểễìíịỉĩòóọỏõôồốộổỗơờớợởỡùúụủũưừứựửữỳýỵỷỹđ]`)

func looksVietnamese(s string) bool { return len(viLetterRe.FindAllString(strings.ToLower(s), 3)) >= 2 }

// translateDrafts dịch nội dung (và tiêu đề) sang tiếng Việt bằng AI cho những đánh giá chưa phải tiếng Việt. Không dịch được thì giữ nguyên.
func (h *StorefrontHandler) translateDrafts(drafts []reviewDraft) (warn string) {
	if h.AI == nil {
		return "Chưa cấu hình AI nên chưa dịch được. Nội dung giữ nguyên ngôn ngữ gốc."
	}
	type item struct {
		key, text string
		idx       int
		isTitle   bool
	}
	var items []item
	for i := range drafts {
		if drafts[i].Translated {
			continue
		}
		if b := drafts[i].Body; b != "" && !looksVietnamese(b) {
			items = append(items, item{fmt.Sprintf("b%d", i), cutRunes(b, 1500), i, false})
		}
		if t := drafts[i].Title; t != "" && !looksVietnamese(t) {
			items = append(items, item{fmt.Sprintf("t%d", i), t, i, true})
		}
	}
	deadline := time.Now().Add(translateBudget)
	failed := 0
	for start := 0; start < len(items); start += 20 {
		end := start + 20
		if end > len(items) {
			end = len(items)
		}
		if time.Now().After(deadline) {
			failed += len(items) - start
			break
		}
		batch := map[string]string{}
		for _, it := range items[start:end] {
			batch[it.key] = it.text
		}
		res, err := h.aiTranslateBatch("Vietnamese", batch)
		if err != nil {
			failed += end - start
			continue
		}
		for _, it := range items[start:end] {
			tr := strings.TrimSpace(res[strings.ToLower(it.key)])
			if tr == "" {
				failed++
				continue
			}
			if it.isTitle {
				drafts[it.idx].Title = tr
			} else {
				drafts[it.idx].Body = tr
			}
			drafts[it.idx].Translated = true
		}
	}
	if failed > 0 {
		return fmt.Sprintf("Còn %d đoạn chưa dịch được (AI bận hoặc hết thời gian) — giữ nguyên ngôn ngữ gốc.", failed)
	}
	return ""
}

// ----------------------------------------------------------------- Handlers

func reviewSourceID(name string, rating int, body string) string {
	sum := sha1.Sum([]byte(strings.ToLower(strings.TrimSpace(name)) + "|" + strconv.Itoa(rating) + "|" + strings.ToLower(truncRunes(strings.Join(strings.Fields(body), " "), 160))))
	return "h-" + hex.EncodeToString(sum[:])[:16]
}

// ImportReviewsPreview POST /api/v1/storefront/sites/:id/reviews/import/preview
// {mode: aliexpress|paste|csv, product_id, source?, url?, text?, csv?, count?, min_rating?, only_photos?, translate?}
// → {reviews: [...], warnings: [...], total_available?, blocked?}. KHÔNG lưu gì.
func (h *StorefrontHandler) ImportReviewsPreview(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	uid, _ := extractUserID(c)
	if !allowImport(uid) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "Bạn thao tác quá nhanh, vui lòng thử lại sau ít phút."})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxReviewImportBytes+(64<<10))
	var req struct {
		Mode       string `json:"mode"`
		ProductID  uint   `json:"product_id"`
		Source     string `json:"source"`
		URL        string `json:"url"`
		Text       string `json:"text"`
		CSV        string `json:"csv"`
		Count      int    `json:"count"`
		MinRating  int    `json:"min_rating"`
		OnlyPhotos bool   `json:"only_photos"`
		Translate  bool   `json:"translate"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ hoặc quá lớn."})
		return
	}
	if _, valid := h.resolveReviewProduct(sf, req.ProductID); !valid {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Sản phẩm không thuộc website này."})
		return
	}
	src := strings.ToLower(strings.TrimSpace(req.Source))
	if _, ok := reviewSources[src]; !ok || src == "manual" {
		src = "other"
	}
	if req.Count < 1 || req.Count > maxReviewImport {
		req.Count = 30
	}
	if req.MinRating < 1 || req.MinRating > 5 {
		req.MinRating = 1
	}

	var drafts []reviewDraft
	var warns []string
	resp := gin.H{}
	switch req.Mode {
	case "aliexpress":
		pid := aliexpressProductID(req.URL)
		if pid == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Hãy dán link sản phẩm AliExpress (dạng aliexpress.com/item/1005…html)."})
			return
		}
		var total int
		var avg float64
		var warn string
		drafts, total, avg, warn = fetchAliExpressReviews(pid, "https://www.aliexpress.com/item/"+pid+".html", req.Count, req.MinRating, req.OnlyPhotos)
		if warn != "" {
			warns = append(warns, warn)
			if len(drafts) == 0 {
				resp["blocked"] = true
			}
		}
		resp["total_available"], resp["source_avg"] = total, avg
		if len(drafts) == 0 && warn == "" {
			warns = append(warns, "Sản phẩm này chưa có đánh giá phù hợp bộ lọc (hoặc link không đúng).")
		}
		src = "aliexpress"
	case "csv":
		if len(req.CSV) > maxReviewImportBytes {
			c.JSON(http.StatusBadRequest, gin.H{"error": "File quá lớn (tối đa ~600KB)."})
			return
		}
		drafts, warns = parseReviewCSV(req.CSV)
		for i := range drafts {
			drafts[i].Source = src
		}
	case "paste":
		text := strings.TrimSpace(req.Text)
		if len([]rune(text)) < 40 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Hãy dán nội dung phần đánh giá của trang (Ctrl+A rồi Ctrl+C trên trang đánh giá, dán vào ô)."})
			return
		}
		drafts, warns = h.extractPastedReviews(text, src, "Vietnamese", req.Translate)
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "Chọn cách nhập: AliExpress, dán nội dung hoặc file CSV."})
		return
	}
	if len(drafts) > maxReviewImport {
		drafts = drafts[:maxReviewImport]
	}
	for i := range drafts {
		if drafts[i].SourceID == "" {
			drafts[i].SourceID = reviewSourceID(drafts[i].AuthorName, drafts[i].Rating, drafts[i].Body+drafts[i].Title)
		}
		if drafts[i].Source == "" {
			drafts[i].Source = src
		}
	}
	if req.Translate && req.Mode != "paste" && len(drafts) > 0 {
		if w := h.translateDrafts(drafts); w != "" {
			warns = append(warns, w)
		}
	}
	// đánh dấu đã có trong cửa hàng
	if len(drafts) > 0 {
		var ids []string
		for _, d := range drafts {
			ids = append(ids, d.SourceID)
		}
		var have []models.ProductReview
		h.DB.Select("source, source_id").Where("storefront_id = ? AND product_id = ? AND source_id IN ?", sf.ID, req.ProductID, ids).Find(&have)
		set := map[string]bool{}
		for _, r := range have {
			set[r.Source+"|"+r.SourceID] = true
		}
		dup := 0
		for i := range drafts {
			if set[drafts[i].Source+"|"+drafts[i].SourceID] {
				drafts[i].Duplicate = true
				dup++
			}
		}
		if dup > 0 {
			warns = append(warns, fmt.Sprintf("%d đánh giá đã có trong cửa hàng (bỏ chọn sẵn).", dup))
		}
	}
	if drafts == nil {
		drafts = []reviewDraft{}
	}
	if warns == nil {
		warns = []string{}
	}
	resp["reviews"], resp["warnings"] = drafts, warns
	c.JSON(http.StatusOK, resp)
}

// BulkCreateReviews POST /api/v1/storefront/sites/:id/reviews/bulk-create {product_id, reviews:[...]}
func (h *StorefrontHandler) BulkCreateReviews(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<20)
	var req struct {
		ProductID uint          `json:"product_id"`
		Reviews   []reviewDraft `json:"reviews"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.Reviews) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Chưa có đánh giá nào để lưu."})
		return
	}
	if len(req.Reviews) > maxReviewImport {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("Mỗi lần lưu tối đa %d đánh giá.", maxReviewImport)})
		return
	}
	pid, valid := h.resolveReviewProduct(sf, req.ProductID)
	if !valid {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Sản phẩm không thuộc website này."})
		return
	}
	drafts := make([]reviewReq, len(req.Reviews))
	for i, d := range req.Reviews {
		drafts[i] = d.reviewReq
		if drafts[i].SourceID == "" && drafts[i].Source != "" && drafts[i].Source != "manual" {
			drafts[i].SourceID = reviewSourceID(d.AuthorName, d.Rating, d.Body+d.Title)
		}
	}
	created, skipped, errs := h.createReviews(sf, pid, drafts)
	if errs == nil {
		errs = []string{}
	}
	c.JSON(http.StatusOK, gin.H{"created": created, "skipped": skipped, "errors": errs})
}
