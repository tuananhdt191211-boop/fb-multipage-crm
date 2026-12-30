package handlers

// Test "Quét bài để đăng" với Facebook giả (RoundTripper).
//   TEST_DATABASE_URL=... go test ./internal/handlers -run Repost -p 1

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"fb-multipage-crm/internal/models"
	"fb-multipage-crm/internal/security"

	"github.com/gin-gonic/gin"
)

func TestRepostSlot(t *testing.T) {
	gap := time.Hour
	at := func(from time.Time, limit int, taken ...[]time.Time) time.Time {
		got, ok := repostSlot(from, vnLoc, 8, 22, limit, gap, taken)
		if !ok {
			t.Fatal("không tìm được chỗ")
		}
		return got
	}
	next := vnTime(8, 0).AddDate(0, 0, 1)
	for name, c := range map[string][2]time.Time{
		"trống":          {at(vnTime(10, 0), 3), vnTime(10, 0)},
		"trước khung":    {at(vnTime(3, 0), 3), vnTime(8, 0)},
		"sau khung":      {at(vnTime(22, 0), 3), next},
		"bài xa về sau":  {at(vnTime(10, 0), 3, []time.Time{vnTime(20, 0)}), vnTime(10, 0)}, // không bị đẩy ra sau bài đã xếp
		"sát bài sau":    {at(vnTime(10, 0), 9, []time.Time{vnTime(10, 30)}), vnTime(11, 30)},
		"hai Fanpage":    {at(vnTime(10, 0), 9, []time.Time{vnTime(10, 0)}, []time.Time{vnTime(11, 0)}), vnTime(12, 0)},
		"đủ bài ngày đó": {at(vnTime(10, 0), 1, nil, []time.Time{vnTime(20, 0)}), next},
	} {
		if !c[0].Equal(c[1]) {
			t.Errorf("%s: %v, muốn %v", name, c[0], c[1])
		}
	}
	var full []time.Time
	for d := range 70 {
		full = append(full, vnTime(9, 0).AddDate(0, 0, d))
	}
	if _, ok := repostSlot(vnTime(10, 0), vnLoc, 8, 22, 1, gap, [][]time.Time{full}); ok {
		t.Error("kín lịch phải báo không còn chỗ")
	}
}

func TestRepostAttachments(t *testing.T) {
	photo := `{"media_type":"photo","media":{"image":{"src":"https://x/%d.jpg"}}}`
	for _, c := range []struct {
		js, kind string
		n        int
	}{
		{`{}`, "text", 0},
		{`{"data":[` + photo + `]}`, "image", 1},
		{`{"data":[{"media_type":"video","target":{"id":"9"},"media":{"source":"https://x/v.mp4"}}]}`, "video", 1},
		{`{"data":[{"media_type":"link","unshimmed_url":"https://shop.vn"}]}`, "link", 0},
		{`{"data":[{"media_type":"album","subattachments":{"data":[` + photo + `,` + photo + `,{"media_type":"video"}]}}]}`, "image", 2},
		{`{"data":[{"media_type":"album","subattachments":{"data":[` + strings.TrimSuffix(strings.Repeat(photo+",", 14), ",") + `]}}]}`, "image", repostMaxPhotos},
	} {
		var a fbAttachments
		if err := json.Unmarshal([]byte(c.js), &a); err != nil {
			t.Fatal(err)
		}
		if kind, media, _ := a.media(); kind != c.kind || len(media) != c.n {
			t.Errorf("%s: %s %d", c.js, kind, len(media))
		}
	}
}

type graphReq struct {
	method, path string
	q            url.Values // query, form hoặc JSON
}

type repostEnv struct {
	*productEnv
	h     *RepostHandler
	post  *PostHandler
	calls []graphReq
	graph func(graphReq) (int, string)
	now   time.Time
}

func (e *repostEnv) RoundTrip(r *http.Request) (*http.Response, error) {
	if !strings.HasSuffix(r.URL.Host, "facebook.com") {
		return nil, errors.New("gọi ra ngoài Graph API: " + r.URL.Host)
	}
	g := graphReq{r.Method, strings.TrimPrefix(r.URL.Path, "/v21.0/"), r.URL.Query()}
	if r.Body != nil {
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(r.Header.Get("Content-Type"), "json") {
			var m map[string]any
			_ = json.Unmarshal(b, &m)
			for k, v := range m {
				g.q.Set(k, fmt.Sprint(v))
			}
		} else if f, err := url.ParseQuery(string(b)); err == nil {
			g.q = f
		}
	}
	e.calls = append(e.calls, g)
	code, body := e.graph(g)
	return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func newRepostEnv(t *testing.T) *repostEnv {
	t.Helper()
	e := &repostEnv{productEnv: newProductEnv(t), now: vnTime(10, 0)}
	_ = e.db.AutoMigrate(&models.FacebookPage{}, &models.ScheduledPost{})
	e.db.Exec("TRUNCATE facebook_pages, scheduled_posts RESTART IDENTITY CASCADE")
	hc := &http.Client{Transport: e}
	comp := &CompetitorHandler{DB: e.db, HTTPClient: hc}
	e.post = &PostHandler{DB: e.db, HTTPClient: hc}
	e.h = NewRepostHandler(e.db, comp, nil)
	e.h.now = func() time.Time { return e.now }
	for id, ws := range map[string]uint{"11": 7, "12": 7, "13": 7, "99": 8} {
		tok, err := security.EncryptSecret("tok"+id, comp.encKey())
		if err != nil {
			t.Fatal(err)
		}
		e.db.Create(&models.FacebookPage{WorkspaceID: ws, PageID: id, Name: "Page " + id, EncryptedPageToken: tok, IsConnected: true})
	}
	g := e.r.Group("/rp", func(c *gin.Context) { c.Set("user_id", int64(7)) })
	g.GET("", e.h.Overview)
	g.POST("/scan", e.h.Scan)
	g.POST("/rewrite", e.h.Rewrite)
	g.POST("/schedule", e.h.Schedule)
	return e
}

func (e *repostEnv) api(path string, body any) (int, map[string]any) {
	b, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/rp"+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	e.r.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestRepostScan(t *testing.T) {
	e := newRepostEnv(t)
	e.db.Create(&models.ScheduledPost{WorkspaceID: 7, SourcePostID: "11_1", Status: "published", PageIDsJSON: "[]"})
	e.db.Create(&models.ScheduledPost{WorkspaceID: 8, SourcePostID: "11_2", Status: "published", PageIDsJSON: "[]"})
	e.graph = func(g graphReq) (int, string) {
		switch g.path {
		case "11/posts":
			if g.q.Get("access_token") != "tok11" || g.q.Get("since") == "" {
				t.Errorf("tham số quét: %v", g.q)
			}
			return 200, `{"data":[{"id":"11_1","message":"Bài một","created_time":"2026-12-01T03:00:00+0000","reactions":{"summary":{"total_count":5}}},{"id":"11_2","message":"Bài hai"},{"id":"11_3","story":"đổi ảnh bìa"}],"paging":{"cursors":{"after":"C2"},"next":"https://..."}}`
		case "shopkhac":
			return 200, `{"id":"555","name":"Shop khác"}`
		case "cuatoi":
			return 200, `{"id":"12","name":"Page 12"}`
		case "12/posts":
			return 400, `{"error":{"message":"expired","code":190}}`
		case "555/posts":
			return 400, `{"error":{"message":"requires Page Public Content Access","code":10}}`
		}
		return 404, `{"error":{"message":"?","code":100}}`
	}
	code, out := e.api("/scan", gin.H{"source": "11", "days": 30})
	items, _ := out["items"].([]any)
	if code != 200 || len(items) != 2 || out["next"] != "C2" || out["own"] != true {
		t.Fatalf("quét: %d %v", code, out)
	}
	if a, b := items[0].(map[string]any), items[1].(map[string]any); a["used"] != "published" || a["likes"] != 5.0 || b["used"] != "" {
		t.Fatalf("đánh dấu đã dùng: %v %v", a, b)
	}
	for src, want := range map[string]string{
		"https://www.facebook.com/shopkhac":      "Page Public Content Access",
		"https://www.facebook.com/cuatoi":        "Token Fanpage đã hết hạn",
		"https://www.facebook.com/groups/123":    "đóng API nhóm",
		"https://www.facebook.com/a/posts/1":     "link trang chủ",
		"https://www.tiktok.com/@a":              "link trang chủ",
		"https://www.facebook.com/khong-ton-tai": "Page Public Content Access",
		"":                                       "Hãy chọn",
	} {
		if code, out := e.api("/scan", gin.H{"source": src}); code != 400 || !strings.Contains(fmt.Sprint(out["error"]), want) {
			t.Errorf("%s: %d %v", src, code, out)
		}
	}
	for _, g := range e.calls {
		if g.q.Get("access_token") == "tok99" {
			t.Fatal("dùng token của khách khác")
		}
	}
}

func TestRepostSchedule(t *testing.T) {
	e := newRepostEnv(t)
	req := func(extra gin.H, items ...gin.H) gin.H {
		b := gin.H{"items": items, "page_ids": []string{"11", "12"}, "from_hour": 8, "to_hour": 22, "gap_min": 60, "daily_limit": 5, "credit": true}
		for k, v := range extra {
			b[k] = v
		}
		return b
	}
	mine := gin.H{"source_id": "13_1", "page_name": "Page 13", "caption": "Bài của tôi", "media": []gin.H{{"type": "image", "url": "https://cdn/a.jpg"}, {"type": "image", "url": "https://cdn/b.jpg"}}}
	other := gin.H{"source_id": "555_1", "page_name": "Shop khác", "caption": "Bài người ta"}
	for name, b := range map[string]gin.H{
		"không có bài":       req(nil),
		"chưa xác nhận":      req(nil, other),
		"Fanpage khách khác": req(gin.H{"page_ids": []string{"99"}}, mine),
		"giờ ngược":          req(gin.H{"to_hour": 8}, mine),
		"quá nhiều mỗi ngày": req(gin.H{"daily_limit": 26}, mine),
		"đọc tệp máy chủ":    req(gin.H{"rights": true}, gin.H{"caption": "x", "media": []gin.H{{"type": "image", "url": "/uploads/posts/../../.env"}}}),
		"link nội bộ":        req(nil, gin.H{"source_id": "13_1", "caption": "x", "media": []gin.H{{"type": "image", "url": "http://127.0.0.1/a"}}}),
		"ảnh lẫn video":      req(nil, gin.H{"source_id": "13_1", "media": []gin.H{{"type": "image", "url": "https://a"}, {"type": "video", "url": "https://b"}}}),
		"bài gốc lạ":         req(gin.H{"rights": true}, gin.H{"source_id": "me/accounts", "caption": "x"}),
		"trống":              req(nil, gin.H{"source_id": "13_1", "caption": " "}),
		"trùng Fanpage gốc":  req(gin.H{"page_ids": []string{"13"}}, mine),
	} {
		if code, out := e.api("/schedule", b); code != 400 {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}
	var posts []models.ScheduledPost
	if e.db.Find(&posts); len(posts) != 0 {
		t.Fatalf("yêu cầu sai vẫn lưu %d bài", len(posts))
	}

	// Mỗi bài lên mọi Fanpage, tránh lịch đã có; bài người khác có ghi nguồn
	e.db.Create(&models.ScheduledPost{WorkspaceID: 7, Status: "pending", PageIDsJSON: `["12"]`, ScheduledAt: vnTime(10, 30)})
	if code, out := e.api("/schedule", req(gin.H{"rights": true, "append_text": "Inbox nhé"}, mine, other)); code != 201 || out["count"] != 2.0 {
		t.Fatalf("lên lịch: %d %v", code, out)
	}
	e.db.Where("source_post_id <> ''").Order("id").Find(&posts)
	if posts[0].PageIDsJSON != `["11","12"]` || !posts[0].ScheduledAt.Equal(vnTime(11, 30)) || !posts[1].ScheduledAt.Equal(vnTime(12, 30)) ||
		posts[0].Content != "Bài của tôi\n\nInbox nhé" || posts[1].Content != "Bài người ta\n\nInbox nhé\n\nNguồn: Shop khác" || posts[0].MediaType != "image" || posts[1].MediaType != "none" {
		t.Fatalf("bài đã lưu: %+v", posts)
	}

	// Chia đều: mỗi bài một Fanpage, không quay lại Fanpage gốc
	e.db.Exec("TRUNCATE scheduled_posts")
	if code, out := e.api("/schedule", req(gin.H{"spread": true, "page_ids": []string{"11", "12", "13"}}, mine, mine, mine)); code != 201 {
		t.Fatalf("chia đều: %d %v", code, out)
	}
	posts = nil
	e.db.Order("id").Find(&posts)
	if posts[0].PageIDsJSON != `["11"]` || posts[1].PageIDsJSON != `["12"]` || posts[2].PageIDsJSON != `["11"]` || !posts[0].ScheduledAt.Equal(posts[1].ScheduledAt) {
		t.Fatalf("chia đều: %+v", posts)
	}
}

func TestRepostPublish(t *testing.T) {
	e := newRepostEnv(t)
	photo := func(s string) string {
		return `{"media_type":"photo","media":{"image":{"src":"https://cdn/` + s + `.jpg"}}}`
	}
	gone := false
	n := 0
	e.graph = func(g graphReq) (int, string) {
		switch {
		case gone && g.method == "GET":
			return 400, `{"error":{"message":"gone","code":100}}`
		case g.path == "13_1":
			return 200, `{"attachments":{"data":[{"media_type":"album","subattachments":{"data":[` + photo("moi1") + `,` + photo("moi2") + `]}}]}}`
		case g.path == "777":
			return 200, `{"source":"https://cdn/moi.mp4"}`
		case g.path == "11/photos":
			n++
			return 200, fmt.Sprintf(`{"id":"ph%d"}`, n)
		case g.path == "11/feed":
			return 200, `{"id":"11_900"}`
		case g.path == "11/videos":
			return 200, `{"id":"901"}`
		}
		return 404, `{"error":{"message":"` + g.path + `"}}`
	}
	run := func(source, media string) (models.ScheduledPost, []graphReq) {
		var ms []repostMedia
		_ = json.Unmarshal([]byte(media), &ms)
		p := models.ScheduledPost{WorkspaceID: 7, Content: "Chào", SourcePostID: source, MediaJSON: media, MediaType: ms[0].Type, MediaURL: ms[0].URL, PageIDsJSON: `["11"]`, Status: "processing"}
		e.db.Create(&p)
		e.calls = nil
		e.post.executePublishPost(p.ID)
		e.db.First(&p, p.ID)
		return p, e.calls
	}
	album := `[{"type":"image","url":"https://cdn/cu1.jpg"},{"type":"image","url":"https://cdn/cu2.jpg"}]`

	// Nhiều ảnh: xin link mới bằng token của Fanpage gốc, tải ảnh ở dạng chưa đăng rồi ghép vào một bài
	p, calls := run("13_1", album)
	if p.Status != "published" || len(calls) != 4 || calls[0].q.Get("access_token") != "tok13" || calls[1].q.Get("url") != "https://cdn/moi1.jpg" || calls[1].q.Get("published") != "false" {
		t.Fatalf("bài nhiều ảnh: %s %v", p.PublishResults, calls)
	}
	if f := calls[3].q; f.Get("message") != "Chào" || f.Get("attached_media[0]") != `{"media_fbid":"ph1"}` || f.Get("attached_media[1]") != `{"media_fbid":"ph2"}` {
		t.Fatalf("ghép ảnh: %v", f)
	}
	// Khách đã bỏ bớt ảnh: giữ đúng ảnh khách chọn
	if p, calls = run("13_1", `[{"type":"image","url":"https://cdn/cu1.jpg"}]`); p.Status != "published" || calls[1].q.Get("url") != "https://cdn/cu1.jpg" || calls[1].q.Has("published") {
		t.Fatalf("một ảnh: %s %v", p.PublishResults, calls)
	}
	if p, calls = run("13_2", `[{"type":"video","url":"","id":"777"}]`); p.Status != "published" || calls[1].q.Get("file_url") != "https://cdn/moi.mp4" {
		t.Fatalf("video: %s %v", p.PublishResults, calls)
	}
	gone = true
	if p, calls = run("13_1", album); p.Status != "published" || calls[1].q.Get("url") != "https://cdn/cu1.jpg" {
		t.Fatalf("bài gốc mất thì dùng link cũ: %s", p.PublishResults)
	}
	if p, _ = run("13_2", `[{"type":"video","url":"","id":"777"}]`); p.Status != "failed" || !strings.Contains(p.PublishResults, "không cho tải video gốc") {
		t.Fatalf("mất video gốc phải báo lỗi: %s", p.PublishResults)
	}
}

func TestRepostRewrite(t *testing.T) {
	e := newRepostEnv(t)
	if code, _ := e.api("/rewrite", gin.H{"text": "Bài gốc"}); code != 503 {
		t.Fatalf("chưa có AI: %d", code)
	}
	reply := "```json\n{\"caption\":\"Nội dung đã viết lại\"}\n```"
	e.h.ask = func(_, user string) (string, error) {
		if !strings.Contains(user, "Bài gốc") || !strings.Contains(user, "vui vẻ") {
			t.Errorf("lời nhắn: %s", user)
		}
		return reply, nil
	}
	if code, out := e.api("/rewrite", gin.H{"text": "Bài gốc", "style": "vui vẻ"}); code != 200 || out["caption"] != "Nội dung đã viết lại" {
		t.Fatalf("viết lại: %d %v", code, out)
	}
	reply = "xin lỗi"
	if code, _ := e.api("/rewrite", gin.H{"text": "Bài gốc", "style": "vui vẻ"}); code != 503 {
		t.Fatalf("AI trả lời hỏng: %d", code)
	}
}
