package handlers

// Đánh giá sản phẩm + video khách review + nhập từ AliExpress / CSV / dán nội dung (giai đoạn 5).
//   TEST_DATABASE_URL=postgres://fbcrm:fbcrm_secret_password@localhost:5432/fbcrm_test?sslmode=disable go test ./internal/handlers -run Review -v

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"fb-multipage-crm/internal/config"
	"fb-multipage-crm/internal/models"

	"github.com/gin-gonic/gin"
)

func TestReviewVideoLinks(t *testing.T) {
	cases := map[string][2]string{ // link → {loại, địa chỉ nhúng}
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ":                                 {"embed", "https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ"},
		"https://youtu.be/dQw4w9WgXcQ":                                                {"embed", "https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ"},
		"https://www.youtube.com/shorts/dQw4w9WgXcQ":                                  {"embed", "https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ"},
		"https://www.tiktok.com/@shop.abc/video/7234567890123456789?is_from_webapp=1": {"embed", "https://www.tiktok.com/embed/v2/7234567890123456789"},
		"https://www.instagram.com/reel/Cx1_aB-9zQ/?igsh=abc":                         {"embed", "https://www.instagram.com/reel/Cx1_aB-9zQ/embed"},
		"https://www.facebook.com/watch/?v=1234567890123":                             {"embed", "https://www.facebook.com/plugins/video.php?show_text=false&href=https%3A%2F%2Fwww.facebook.com%2Fwatch%2F%3Fv%3D1234567890123"},
		"https://www.facebook.com/reel/1234567890123":                                 {"embed", "https://www.facebook.com/plugins/video.php?show_text=false&href=https%3A%2F%2Fwww.facebook.com%2Freel%2F1234567890123"},
		"https://cdn.example.com/clip.mp4":                                            {"video", "https://cdn.example.com/clip.mp4"},
	}
	for in, want := range cases {
		typ, link, _, ok := parseReviewVideoLink(in)
		if !ok || typ != want[0] || link != want[1] {
			t.Errorf("%s → %v %q %q", in, ok, typ, link)
		}
	}
	for _, bad := range []string{"", "javascript:alert(1)", "https://fb.watch/abc123/", "https://vm.tiktok.com/ZMabc/", "https://evil.com/page", "https://www.tiktok.com/@x", "/uploads/a.mp4", "https://www.facebook.com/someone/posts/123", "https://www.instagram.com/someone/"} {
		if _, _, _, ok := parseReviewVideoLink(bad); ok {
			t.Errorf("%q phải bị từ chối", bad)
		}
	}
}

func TestReviewCleaning(t *testing.T) {
	var p models.ProductReview
	r := reviewReq{AuthorName: "  <b>Lan</b>  Nguyễn ", Rating: 5, Title: " Rất  tốt ", Body: "<p>Hàng đẹp</p><script>alert(1)</script>\n\n\n\n<p>Giao nhanh &amp; đóng gói kỹ</p>", Variant: "Màu: Đen",
		Media:  []models.ReviewMedia{{Type: "image", URL: "https://cdn.example.com/a.jpg"}, {Type: "image", URL: "javascript:alert(1)"}, {Type: "video", URL: "https://youtu.be/dQw4w9WgXcQ"}, {Type: "video", URL: "https://evil.com/x"}},
		Source: "ALIEXPRESS", SourceURL: "javascript:x", ReviewedAt: "2099-01-01"}
	if msg := r.apply(&p, true); msg != "" {
		t.Fatal(msg)
	}
	if p.AuthorName != "Lan Nguyễn" || p.Title != "Rất tốt" || p.Source != "aliexpress" || p.SourceURL != "" || !p.IsVisible {
		t.Fatalf("%+v", p)
	}
	if strings.Contains(p.Body, "alert") || strings.Contains(p.Body, "<") || !strings.Contains(p.Body, "Giao nhanh & đóng gói kỹ") || strings.Contains(p.Body, "\n\n\n") {
		t.Fatalf("nội dung: %q", p.Body)
	}
	if len(p.Media) != 2 || p.Media[0].Type != "image" || p.Media[1].Type != "embed" || !strings.Contains(p.MediaJSON, "youtube-nocookie") {
		t.Fatalf("media: %+v", p.Media)
	}
	if p.ReviewedAt.After(time.Now().Add(time.Minute)) {
		t.Fatalf("ngày đánh giá không được ở tương lai: %v", p.ReviewedAt)
	}
	for name, bad := range map[string]reviewReq{
		"rating 0":       {Rating: 0, Body: "x"},
		"rating 6":       {Rating: 6, Body: "x"},
		"không nội dung": {Rating: 5},
	} {
		var q models.ProductReview
		if msg := bad.apply(&q, true); msg == "" {
			t.Errorf("%s phải bị từ chối", name)
		}
	}
	// chỉ có ảnh / tên mặc định / nguồn lạ → manual / cắt độ dài
	var q models.ProductReview
	long := reviewReq{Rating: 4, Body: strings.Repeat("a", 5000), Source: "lạ", Media: []models.ReviewMedia{{Type: "image", URL: "https://c.vn/1.jpg"}}}
	if msg := long.apply(&q, true); msg != "" || q.AuthorName != "Khách hàng" || q.Source != "manual" || len([]rune(q.Body)) != maxReviewBodyRunes {
		t.Fatalf("%q %+v", msg, q)
	}
	if _, ok := parseReviewDate("11 Feb 2026"); !ok {
		t.Fatal("định dạng ngày AliExpress")
	}
}

type reviewEnv struct {
	*productEnv
	ai    *fakeReviewAI
	other *gin.RouterGroup
}

type fakeReviewAI struct {
	mu       sync.Mutex
	calls    int
	extracts []string
}

func (f *fakeReviewAI) handler(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	var req struct {
		Messages []struct{ Content string } `json:"messages"`
	}
	_ = json.Unmarshal(body, &req)
	sys, user := req.Messages[0].Content, req.Messages[len(req.Messages)-1].Content
	reply := func(s string) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": s}}}})
	}
	switch {
	case strings.Contains(sys, "extract customer product reviews"):
		f.extracts = append(f.extracts, user)
		reply(`{"reviews":[
		 {"author":"m***a","rating":5,"text":"质量很好，物流很快","date":"2026-03-01","variant":"颜色:黑色","country":"CN","image_urls":["https://img.example.com/r1.jpg","javascript:x"]},
		 {"author":"Lan","rating":80,"text":"Dùng tốt, đáng tiền","date":null,"variant":null,"country":null,"image_urls":[]},
		 {"author":"ẩn danh","rating":null,"text":"Không rõ bao nhiêu sao","date":null,"variant":null,"country":null,"image_urls":[]},
		 {"author":"x","rating":4,"text":"   ","date":null,"variant":null,"country":null,"image_urls":[]}]}`)
	case strings.Contains(sys, "professional e-commerce translator"):
		var batch map[string]string
		_ = json.Unmarshal([]byte(user), &batch)
		out := map[string]string{}
		for k, v := range batch {
			out[k] = "VI: " + v
		}
		b, _ := json.Marshal(out)
		reply(string(b))
	default:
		w.WriteHeader(500)
	}
}

func newReviewEnv(t *testing.T) *reviewEnv {
	e := newProductEnv(t)
	f := &fakeReviewAI{}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	t.Cleanup(srv.Close)
	t.Setenv("AI_BASE_URL", srv.URL)
	t.Setenv("AI_API_KEY", "test")
	t.Setenv("AI_MODEL", "fake")
	e.h.AI = NewAIHandler(e.db, &config.Config{})
	oldPorts, oldClient, oldURL := allowCustomFetchPorts, reviewFetchClient, aliexpressFeedbackURL
	allowCustomFetchPorts = true
	reviewFetchClient = func() *http.Client { return &http.Client{Timeout: 5 * time.Second} }
	t.Cleanup(func() { allowCustomFetchPorts, reviewFetchClient, aliexpressFeedbackURL = oldPorts, oldClient, oldURL })
	importLimiter.Lock()
	importLimiter.hits = map[uint][]time.Time{}
	importLimiter.Unlock()

	adm := e.r.Group("/api/v1/storefront", func(c *gin.Context) { c.Set("user_id", uint(7)) })
	adm.GET("/sites/:id/reviews", e.h.ListReviews)
	adm.POST("/sites/:id/reviews", e.h.CreateReview)
	adm.POST("/sites/:id/reviews/bulk", e.h.BulkReviews)
	adm.POST("/sites/:id/reviews/bulk-create", e.h.BulkCreateReviews)
	adm.POST("/sites/:id/reviews/import/preview", e.h.ImportReviewsPreview)
	adm.PUT("/sites/:id/reviews/:rid", e.h.UpdateReview)
	adm.DELETE("/sites/:id/reviews/:rid", e.h.DeleteReview)
	e.r.GET("/api/v1/storefront/public/reviews", e.h.GetPublicReviews)
	o := e.r.Group("/rv8", func(c *gin.Context) { c.Set("user_id", uint(8)) })
	o.GET("/sites/:id/reviews", e.h.ListReviews)
	o.POST("/sites/:id/reviews", e.h.CreateReview)
	o.PUT("/sites/:id/reviews/:rid", e.h.UpdateReview)
	o.DELETE("/sites/:id/reviews/:rid", e.h.DeleteReview)
	o.POST("/sites/:id/reviews/bulk", e.h.BulkReviews)
	return &reviewEnv{productEnv: e, ai: f}
}

func (e *reviewEnv) pubReviews(q string) map[string]any {
	_, out := e.do("GET", "/api/v1/storefront/public/reviews?slug=test-shop"+q, nil)
	return out
}

func (e *reviewEnv) addReview(pid uint, body map[string]any) (int, map[string]any) {
	body["product_id"] = pid
	w, out := e.do("POST", e.base()+"/reviews", body)
	return w.Code, out
}

func (e *reviewEnv) newProd(name string) uint {
	w, out := e.do("POST", e.base()+"/products", map[string]any{"name": name, "price": 100000, "stock": -1, "is_active": true})
	if w.Code != 201 {
		panic(w.Body.String())
	}
	return uint(out["product"].(map[string]any)["id"].(float64))
}

func TestReviewCRUDPublicAndStats(t *testing.T) {
	e := newReviewEnv(t)
	p1, p2 := e.newProd("Áo thun"), e.newProd("Quần jean")
	mk := func(pid uint, name string, rating int, extra map[string]any) uint {
		b := map[string]any{"author_name": name, "rating": rating, "body": "Nội dung của " + name, "reviewed_at": "2026-03-01"}
		for k, v := range extra {
			b[k] = v
		}
		code, out := e.addReview(pid, b)
		if code != 201 {
			t.Fatalf("tạo %s: %d %v", name, code, out)
		}
		return uint(out["review"].(map[string]any)["id"].(float64))
	}
	a := mk(p1, "An", 5, map[string]any{"media": []any{map[string]any{"type": "image", "url": "https://cdn.example.com/a.jpg"}}, "reviewed_at": "2026-01-01"})
	b := mk(p1, "Bình", 4, map[string]any{"reviewed_at": "2026-02-01"})
	c := mk(p1, "Chi", 1, map[string]any{"reviewed_at": "2026-03-01", "is_featured": true})
	mk(p2, "Dũng", 5, nil)
	mk(0, "Chung", 3, nil) // đánh giá chung của cửa hàng

	// thống kê + danh sách công khai của p1
	out := e.pubReviews(fmt.Sprintf("&pid=%d", p1))
	sum := out["summary"].(map[string]any)
	if sum["count"] != float64(3) || sum["avg"] != float64(3.3) || sum["with_media"] != float64(1) {
		t.Fatalf("summary: %v", sum)
	}
	dist := sum["dist"].([]any)
	if dist[0] != float64(1) || dist[3] != float64(1) || dist[4] != float64(1) {
		t.Fatalf("dist: %v", dist)
	}
	rv := out["reviews"].([]any)
	if rv[0].(map[string]any)["name"] != "Chi" { // sắp xếp mặc định: ghim lên đầu
		t.Fatalf("featured trước: %v", rv[0])
	}
	if _, has := rv[0].(map[string]any)["product_name"]; has {
		t.Fatal("có pid thì không cần product_name")
	}
	names := func(o map[string]any) string {
		var s []string
		for _, x := range o["reviews"].([]any) {
			s = append(s, x.(map[string]any)["name"].(string))
		}
		return strings.Join(s, ",")
	}
	if got := names(e.pubReviews(fmt.Sprintf("&pid=%d&sort=newest", p1))); got != "Chi,Bình,An" {
		t.Fatalf("newest: %s", got)
	}
	if got := names(e.pubReviews(fmt.Sprintf("&pid=%d&sort=top", p1))); got != "An,Bình,Chi" {
		t.Fatalf("top: %s", got)
	}
	if got := names(e.pubReviews(fmt.Sprintf("&pid=%d&filter=photo", p1))); got != "An" {
		t.Fatalf("photo: %s", got)
	}
	if got := names(e.pubReviews(fmt.Sprintf("&pid=%d&filter=4", p1))); got != "Bình" {
		t.Fatalf("4 sao: %s", got)
	}
	pg := e.pubReviews(fmt.Sprintf("&pid=%d&limit=2&page=2&sort=newest", p1))
	if names(pg) != "An" || pg["total"] != float64(3) {
		t.Fatalf("phân trang: %v", pg)
	}
	// cả cửa hàng: kèm tên sản phẩm
	all := e.pubReviews("")
	if all["total"] != float64(5) {
		t.Fatalf("cả cửa hàng: %v", all["total"])
	}
	for _, x := range all["reviews"].([]any) {
		m := x.(map[string]any)
		if m["name"] == "Dũng" && m["product_name"] != "Quần jean" {
			t.Fatalf("product_name: %v", m)
		}
	}
	// ẩn → khách không thấy, thống kê đổi; hiện lại
	w, _ := e.do("POST", e.base()+"/reviews/bulk", map[string]any{"ids": []uint{c}, "action": "hide"})
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if s := e.pubReviews(fmt.Sprintf("&pid=%d", p1))["summary"].(map[string]any); s["count"] != float64(2) || s["avg"] != float64(4.5) {
		t.Fatalf("sau khi ẩn: %v", s)
	}
	// sửa
	w, upd := e.do("PUT", fmt.Sprintf("%s/reviews/%d", e.base(), b), map[string]any{"author_name": "Bình Sửa", "rating": 5, "body": "Đã sửa", "is_visible": true})
	if w.Code != 200 || upd["review"].(map[string]any)["rating"] != float64(5) || upd["review"].(map[string]any)["source"] != "manual" {
		t.Fatalf("sửa: %d %s", w.Code, w.Body.String())
	}
	// danh sách quản trị: lọc + tóm tắt theo sản phẩm
	_, adm := e.do("GET", e.base()+"/reviews?status=hidden", nil)
	if adm["total"] != float64(1) {
		t.Fatalf("hidden: %v", adm["total"])
	}
	_, adm = e.do("GET", e.base()+"/reviews?q=sửa", nil)
	if adm["total"] != float64(1) {
		t.Fatalf("tìm kiếm: %v", adm["total"])
	}
	_, adm = e.do("GET", fmt.Sprintf("%s/reviews?product_id=%d", e.base(), p1), nil)
	if adm["total"] != float64(3) || len(adm["products"].([]any)) != 3 {
		t.Fatalf("lọc sản phẩm: %v / %v", adm["total"], adm["products"])
	}
	// sản phẩm công khai trả điểm
	_, prod := e.do("GET", fmt.Sprintf("/api/v1/storefront/public/products/%d?slug=test-shop", p1), nil)
	if r := prod["product"].(map[string]any)["rating"].(map[string]any); r["count"] != float64(2) {
		t.Fatalf("rating trong sản phẩm: %v", r)
	}
	// gắn / bỏ nổi bật, xoá hàng loạt
	e.do("POST", e.base()+"/reviews/bulk", map[string]any{"ids": []uint{a}, "action": "feature"})
	if got := names(e.pubReviews(fmt.Sprintf("&pid=%d", p1))); !strings.HasPrefix(got, "An") {
		t.Fatalf("ghim: %s", got)
	}
	if w, _ := e.do("POST", e.base()+"/reviews/bulk", map[string]any{"ids": []uint{a}, "action": "nope"}); w.Code != 400 {
		t.Fatalf("thao tác lạ: %d", w.Code)
	}
	// xoá sản phẩm → xoá đánh giá của nó
	e.do("DELETE", fmt.Sprintf("%s/products/%d", e.base(), p2), nil)
	var n int64
	e.db.Model(&models.ProductReview{}).Where("product_id = ?", p2).Count(&n)
	if n != 0 {
		t.Fatalf("còn %d đánh giá của sản phẩm đã xoá", n)
	}
	if w, _ = e.do("DELETE", fmt.Sprintf("%s/reviews/%d", e.base(), a), nil); w.Code != 200 {
		t.Fatalf("xoá: %d", w.Code)
	}
}

func TestReviewValidationAndOwnership(t *testing.T) {
	e := newReviewEnv(t)
	p := e.newProd("Áo")
	if code, _ := e.addReview(p, map[string]any{"author_name": "x", "rating": 9, "body": "x"}); code != 400 {
		t.Fatalf("rating sai: %d", code)
	}
	if code, _ := e.addReview(99999, map[string]any{"author_name": "x", "rating": 5, "body": "x"}); code != 400 {
		t.Fatalf("sản phẩm không thuộc website: %d", code)
	}
	// sản phẩm của website khác
	other := models.Storefront{UserID: 7, Slug: "rv-other", SiteTitle: "Khác"}
	e.db.Create(&other)
	op := models.Product{StorefrontID: other.ID, UserID: 7, Name: "Của người khác", Price: 1, Stock: -1, IsActive: true}
	e.db.Create(&op)
	if code, _ := e.addReview(op.ID, map[string]any{"author_name": "x", "rating": 5, "body": "x"}); code != 400 {
		t.Fatalf("sản phẩm của website khác: %d", code)
	}
	_, out := e.addReview(p, map[string]any{"author_name": "An", "rating": 5, "body": "tốt"})
	rid := uint(out["review"].(map[string]any)["id"].(float64))
	// tài khoản khác không thấy / sửa / xoá được
	for _, tc := range [][2]string{{"GET", "/rv8/sites/%d/reviews"}, {"POST", "/rv8/sites/%d/reviews"}, {"POST", "/rv8/sites/%d/reviews/bulk"}} {
		w, _ := e.do(tc[0], fmt.Sprintf(tc[1], e.sf.ID), map[string]any{"rating": 5, "body": "x", "ids": []uint{rid}, "action": "delete"})
		if w.Code != 404 {
			t.Errorf("%s %s bởi tài khoản khác: %d", tc[0], tc[1], w.Code)
		}
	}
	if w, _ := e.do("PUT", fmt.Sprintf("/rv8/sites/%d/reviews/%d", e.sf.ID, rid), map[string]any{"rating": 1, "body": "phá"}); w.Code != 404 {
		t.Fatalf("sửa bởi tài khoản khác: %d", w.Code)
	}
	var n int64
	e.db.Model(&models.ProductReview{}).Where("id = ?", rid).Count(&n)
	if n != 1 {
		t.Fatal("đánh giá bị xoá bởi tài khoản khác")
	}
	// công khai: site chưa xuất bản / site lạ
	if w, _ := e.do("GET", "/api/v1/storefront/public/reviews?slug=khong-co", nil); w.Code != 404 {
		t.Fatalf("site lạ: %d", w.Code)
	}
}

func TestReviewImportCSV(t *testing.T) {
	csvText := string(rune(0xFEFF)) + "Reviewer Name;Rating;Title;Review;Date;Variant;Picture URLs;Video\n" +
		"An;5;Tuyệt;\"Hàng đẹp, \"\"đáng tiền\"\"\";2026-02-01;Đen / M;https://i.example.com/1.jpg, https://i.example.com/2.jpg;https://youtu.be/dQw4w9WgXcQ\n" +
		"Bình;★★★★☆;;Dùng ổn;2026-02-02;;;\n" +
		"Chi;chưa rõ;;Không có sao;;;;\n" +
		"Trống;5;;;;;;\n"
	ds, warns := parseReviewCSV(csvText)
	if len(ds) != 3 {
		t.Fatalf("số dòng: %d %+v", len(ds), warns)
	}
	if ds[0].AuthorName != "An" || ds[0].Rating != 5 || ds[0].Body != `Hàng đẹp, "đáng tiền"` || ds[0].Title != "Tuyệt" || ds[0].Variant != "Đen / M" || len(ds[0].Media) != 3 || ds[0].ReviewedAt != "2026-02-01" {
		t.Fatalf("dòng 1: %+v", ds[0])
	}
	if ds[1].Rating != 4 || ds[1].RatingGuess {
		t.Fatalf("sao ★: %+v", ds[1])
	}
	if ds[2].Rating != 5 || !ds[2].RatingGuess || len(warns) != 1 || !strings.Contains(warns[0], "1 đánh giá") {
		t.Fatalf("không rõ sao: %+v %v", ds[2], warns)
	}
	// dấu phẩy + tiêu đề tiếng Việt + thang 100
	ds, _ = parseReviewCSV("tên,sao,nội dung\nLan,100,Rất tốt\nMai,60,Tạm")
	if len(ds) != 2 || ds[0].Rating != 5 || ds[1].Rating != 3 || ds[0].AuthorName != "Lan" {
		t.Fatalf("tiêu đề tiếng Việt: %+v", ds)
	}
	if _, w := parseReviewCSV("a,b\n1,2"); len(w) != 1 || !strings.Contains(w[0], "cột nội dung") {
		t.Fatalf("thiếu cột nội dung: %v", w)
	}
	if _, w := parseReviewCSV("x"); len(w) != 1 {
		t.Fatalf("chỉ một dòng: %v", w)
	}
}

const aeFixture1 = `{"data":{"totalNum":3,"totalPage":1,"productEvaluationStatistic":{"evarageStar":4.7,"totalNum":3},"evaViewList":[
 {"buyerName":"AliExpress Shopper","buyerCountry":"US","buyerEval":100,"buyerFeedback":"אוזניות מצוינות","buyerTranslationFeedback":"Great headphones, love them","evalDate":"01 Feb 2026","skuInfo":"Color:Black Ships From:China Mainland","images":["http://ae-pic-a1.aliexpress-media.com/kf/a.jpg","javascript:x"],"evaluationIdStr":"50205763020469836","evaluationId":50205763020469840},
 {"buyerName":"E***a","buyerCountry":"BR","buyerEval":40,"buyerFeedback":"Chegou rápido","evalDate":"11 Feb 2026","skuInfo":"màu:WHITE Ships From:China Mainland","images":[],"evaluationIdStr":"111"},
 {"buyerName":"X","buyerCountry":"VN","buyerEval":100,"buyerFeedback":"","evalDate":"12 Feb 2026","skuInfo":"","images":[],"evaluationIdStr":"112"}]}}`

func TestReviewImportAliExpress(t *testing.T) {
	e := newReviewEnv(t)
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		if r.URL.Query().Get("productId") == "1005000000000099" {
			w.WriteHeader(403)
			_, _ = w.Write([]byte("<html>captcha punish</html>"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(aeFixture1))
	}))
	t.Cleanup(srv.Close)
	aliexpressFeedbackURL = srv.URL + "/pc/searchEvaluation.do"
	p := e.newProd("Tai nghe")
	prev := func(body map[string]any) map[string]any {
		body["product_id"] = p
		body["mode"] = "aliexpress"
		_, out := e.do("POST", e.base()+"/reviews/import/preview", body)
		return out
	}
	out := prev(map[string]any{"url": "https://www.aliexpress.com/item/1005006685436528.html?spm=x", "count": 10})
	rs, _ := out["reviews"].([]any)
	if len(rs) != 2 || out["total_available"] != float64(3) || out["source_avg"] != 4.7 {
		t.Fatalf("preview: %v", out)
	}
	if !strings.Contains(gotQuery, "productId=1005006685436528") || !strings.Contains(gotQuery, "filter=all") {
		t.Fatalf("tham số gọi AliExpress: %s", gotQuery)
	}
	r0 := rs[0].(map[string]any)
	if r0["author_name"] != "Khách hàng" || r0["rating"] != float64(5) || r0["body"] != "Great headphones, love them" || r0["variant"] != "Màu: Black" || r0["reviewed_at"] != "2026-02-01" ||
		r0["source"] != "aliexpress" || r0["source_id"] != "50205763020469836" || r0["country"] != "US" {
		t.Fatalf("map đánh giá 1: %v", r0)
	}
	if m := r0["media"].([]any); len(m) != 1 || m[0].(map[string]any)["url"] != "https://ae-pic-a1.aliexpress-media.com/kf/a.jpg" {
		t.Fatalf("ảnh: %v", r0["media"])
	}
	if r1 := rs[1].(map[string]any); r1["rating"] != float64(2) || r1["author_name"] != "E***a" || r1["variant"] != "Màu: WHITE" {
		t.Fatalf("map đánh giá 2: %v", r1)
	}
	// lọc theo số sao tối thiểu + chỉ ảnh
	if rs2 := prev(map[string]any{"url": "https://www.aliexpress.com/item/1005006685436528.html", "min_rating": 4})["reviews"].([]any); len(rs2) != 1 {
		t.Fatalf("min_rating: %d", len(rs2))
	}
	prev(map[string]any{"url": "https://www.aliexpress.com/item/1005006685436528.html", "only_photos": true})
	if !strings.Contains(gotQuery, "filter=image") {
		t.Fatalf("only_photos: %s", gotQuery)
	}
	// dịch bằng AI
	tr := prev(map[string]any{"url": "https://www.aliexpress.com/item/1005006685436528.html", "translate": true})["reviews"].([]any)
	if tr[0].(map[string]any)["body"] != "VI: Great headphones, love them" || tr[0].(map[string]any)["translated"] != true {
		t.Fatalf("dịch: %v", tr[0])
	}
	// lưu hàng loạt rồi xem trước lại → đánh dấu trùng
	w, saved := e.do("POST", e.base()+"/reviews/bulk-create", map[string]any{"product_id": p, "reviews": rs})
	if w.Code != 200 || saved["created"] != float64(2) {
		t.Fatalf("lưu: %d %s", w.Code, w.Body.String())
	}
	again := prev(map[string]any{"url": "https://www.aliexpress.com/item/1005006685436528.html"})
	for _, x := range again["reviews"].([]any) {
		if x.(map[string]any)["duplicate"] != true {
			t.Fatalf("phải đánh dấu trùng: %v", x)
		}
	}
	if w, saved = e.do("POST", e.base()+"/reviews/bulk-create", map[string]any{"product_id": p, "reviews": rs}); saved["created"] != float64(0) || saved["skipped"] != float64(2) {
		t.Fatalf("lưu lại phải bỏ qua trùng: %d %v", w.Code, saved)
	}
	// bị chặn → báo + blocked, không lỗi 500
	bl := prev(map[string]any{"url": "https://www.aliexpress.com/item/1005000000000099.html"})
	if bl["blocked"] != true || len(bl["warnings"].([]any)) == 0 || len(bl["reviews"].([]any)) != 0 {
		t.Fatalf("bị chặn: %v", bl)
	}
	// link sai
	if w, _ := e.do("POST", e.base()+"/reviews/import/preview", map[string]any{"mode": "aliexpress", "url": "https://example.com/abc", "product_id": p}); w.Code != 400 {
		t.Fatalf("link sai: %d", w.Code)
	}
	if aliexpressProductID("https://vi.aliexpress.com/item/1005006685436528.html") != "1005006685436528" || aliexpressProductID("https://www.aliexpress.com/i/4000353165540.html") != "4000353165540" {
		t.Fatal("tách id sản phẩm")
	}
}

func TestReviewImportPasteAndCSVPreview(t *testing.T) {
	e := newReviewEnv(t)
	p := e.newProd("Micro")
	pasteText := strings.Repeat("质量很好 物流很快 好评 5星 颜色:黑色\n", 6)
	_, out := e.do("POST", e.base()+"/reviews/import/preview", map[string]any{"mode": "paste", "source": "1688", "product_id": p, "text": pasteText, "translate": true})
	rs := out["reviews"].([]any)
	if len(rs) != 3 {
		t.Fatalf("số đánh giá tách được (bỏ dòng trống nội dung): %d %v", len(rs), out)
	}
	if !strings.Contains(e.ai.extracts[0], "质量很好") {
		t.Fatal("nội dung dán phải được gửi cho AI")
	}
	r0, r1, r2 := rs[0].(map[string]any), rs[1].(map[string]any), rs[2].(map[string]any)
	if r0["source"] != "1688" || r0["rating"] != float64(5) || r0["variant"] != "颜色:黑色" || r0["reviewed_at"] != "2026-03-01" {
		t.Fatalf("đánh giá 1: %v", r0)
	}
	if m := r0["media"].([]any); len(m) != 1 { // image_urls có 'javascript:x' bị loại
		t.Fatalf("ảnh: %v", m)
	}
	if r1["rating"] != float64(4) { // thang 100 → 4 (80/20)
		t.Fatalf("thang 100: %v", r1["rating"])
	}
	if r2["rating"] != float64(5) || r2["rating_guess"] != true {
		t.Fatalf("không rõ sao: %v", r2)
	}
	warns := fmt.Sprint(out["warnings"])
	if !strings.Contains(warns, "1 đánh giá không thấy số sao") {
		t.Fatalf("cảnh báo sao: %v", warns)
	}
	// dán quá ngắn
	if w, _ := e.do("POST", e.base()+"/reviews/import/preview", map[string]any{"mode": "paste", "product_id": p, "text": "ngắn"}); w.Code != 400 {
		t.Fatalf("quá ngắn: %d", w.Code)
	}
	// CSV qua xem trước: nguồn do chủ shop chọn, không gọi AI
	calls := e.ai.calls
	_, csvOut := e.do("POST", e.base()+"/reviews/import/preview", map[string]any{"mode": "csv", "source": "shopee", "product_id": p, "csv": "name,rating,review\nAn,5,Tốt lắm\nBình,4,Ổn"})
	rs = csvOut["reviews"].([]any)
	if len(rs) != 2 || rs[0].(map[string]any)["source"] != "shopee" || e.ai.calls != calls {
		t.Fatalf("csv: %v (gọi AI thêm %d)", csvOut, e.ai.calls-calls)
	}
	// lưu: id gốc tự sinh từ nội dung nên lưu hai lần không nhân đôi
	for i := 0; i < 2; i++ {
		_, saved := e.do("POST", e.base()+"/reviews/bulk-create", map[string]any{"product_id": p, "reviews": rs})
		want := float64(2 * (1 - i))
		if saved["created"] != want {
			t.Fatalf("lần %d: %v", i+1, saved)
		}
	}
	// chưa cấu hình AI: dán nội dung báo rõ, không treo
	e.h.AI = nil
	_, noAI := e.do("POST", e.base()+"/reviews/import/preview", map[string]any{"mode": "paste", "product_id": p, "text": pasteText})
	if len(noAI["reviews"].([]any)) != 0 || !strings.Contains(fmt.Sprint(noAI["warnings"]), "Chưa cấu hình AI") {
		t.Fatalf("không AI: %v", noAI)
	}
}

func TestVideoReviewsBlockSanitize(t *testing.T) {
	items := []any{
		map[string]any{"name": "  An  ", "caption": "Dùng thử 1 tuần", "url": "https://www.tiktok.com/@shop/video/7234567890123456789", "link": "page:san-pham", "link_label": "Mua ngay"},
		map[string]any{"url": "https://cdn.example.com/r.mp4", "poster_url": "javascript:alert(1)", "name": "Bình"},
		map[string]any{"url": "https://youtu.be/dQw4w9WgXcQ"},
		map[string]any{"url": "https://evil.com/video", "name": "Link lạ"},
		"không phải object",
	}
	b, _ := json.Marshal([]map[string]any{{"id": "v1", "type": "video_reviews", "enabled": true, "data": map[string]any{"heading": "Khách review", "items": items}}})
	clean, err := sanitizeBlocksJSON(string(b))
	if err != nil {
		t.Fatal(err)
	}
	var bs []StorefrontBlock
	_ = json.Unmarshal([]byte(clean), &bs)
	got := bs[0].Data["items"].([]interface{})
	if len(got) != 4 {
		t.Fatalf("số mục: %d", len(got))
	}
	m := func(i int) map[string]interface{} { return got[i].(map[string]interface{}) }
	if m(0)["kind"] != "embed" || m(0)["src"] != "https://www.tiktok.com/embed/v2/7234567890123456789" || m(0)["name"] != "An" || m(0)["link"] != "page:san-pham" {
		t.Fatalf("tiktok: %v", m(0))
	}
	if m(1)["kind"] != "file" || m(1)["src"] != "https://cdn.example.com/r.mp4" || m(1)["poster_url"] != nil && m(1)["poster_url"] != "" {
		t.Fatalf("file + poster độc hại: %v", m(1))
	}
	if m(2)["kind"] != "embed" || m(2)["poster_url"] != "https://i.ytimg.com/vi/dQw4w9WgXcQ/hqdefault.jpg" {
		t.Fatalf("youtube tự có ảnh bìa: %v", m(2))
	}
	if m(3)["kind"] != "" || m(3)["src"] != "" {
		t.Fatalf("link không hỗ trợ: %v", m(3))
	}
	// giới hạn số mục + loại section được chấp nhận
	many := make([]any, 40)
	for i := range many {
		many[i] = map[string]any{"url": "https://youtu.be/dQw4w9WgXcQ"}
	}
	b, _ = json.Marshal([]map[string]any{{"id": "v2", "type": "video_reviews", "enabled": true, "data": map[string]any{"items": many}}, {"id": "r1", "type": "reviews", "enabled": true, "data": map[string]any{}}})
	clean, err = sanitizeBlocksJSON(string(b))
	if err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal([]byte(clean), &bs)
	if len(bs[0].Data["items"].([]interface{})) != maxVideoReviewItems || bs[1].Type != "reviews" {
		t.Fatalf("giới hạn: %d", len(bs[0].Data["items"].([]interface{})))
	}
}
