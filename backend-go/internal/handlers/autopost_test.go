package handlers

// Test tự động đăng từ kênh nguồn: chọn giờ đăng, luật + API, hàng chờ, tải video, lỗi liên tiếp, tạm dừng, đối soát, tải lên Facebook dạng luồng.
//   TEST_DATABASE_URL=postgres://fbcrm:fbcrm_secret_password@localhost:5432/fbcrm_x_test?sslmode=disable go test ./internal/handlers -run 'AutoPost|TikTokDownload|UploadVideoStream' -p 1 -v

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fb-multipage-crm/internal/models"

	"github.com/gin-gonic/gin"
)

var vnLoc = func() *time.Location { l, _ := time.LoadLocation("Asia/Ho_Chi_Minh"); return l }()

func vnTime(h, m int) time.Time { return time.Date(2026, 12, 2, h, m, 0, 0, vnLoc) }

// ---------------------------------------------------------------- hàm thuần

func TestAutoPostSlot(t *testing.T) {
	gap := 2 * time.Hour
	// trong khung giờ, chưa có bài nào → đăng ngay
	if got := autoPostSlot(vnTime(10, 0), vnLoc, 8, 22, 3, gap, nil, 0); !got.Equal(vnTime(10, 0)) {
		t.Fatalf("trong khung giờ: %v", got)
	}
	// trước giờ mở khung → dời tới đầu khung
	if got := autoPostSlot(vnTime(3, 0), vnLoc, 8, 22, 3, gap, nil, 0); !got.Equal(vnTime(8, 0)) {
		t.Fatalf("trước khung giờ: %v", got)
	}
	// jitter chỉ áp khi phải dời tới đầu khung, và không quá 1/4 khung giờ (14h/4 = 3h30)
	if got := autoPostSlot(vnTime(3, 0), vnLoc, 8, 22, 3, gap, nil, 600); !got.Equal(vnTime(8, 10)) {
		t.Fatalf("jitter: %v", got)
	}
	if got := autoPostSlot(vnTime(3, 0), vnLoc, 8, 22, 3, gap, nil, 10*3600); !got.Equal(vnTime(11, 30)) {
		t.Fatalf("jitter bị chặn ở 1/4 khung giờ: %v", got)
	}
	if got := autoPostSlot(vnTime(10, 0), vnLoc, 8, 22, 3, gap, nil, 600); !got.Equal(vnTime(10, 0)) {
		t.Fatalf("không dời thì không jitter: %v", got)
	}
	// khoảng cách tối thiểu với bài trước
	if got := autoPostSlot(vnTime(10, 0), vnLoc, 8, 22, 3, gap, []time.Time{vnTime(9, 30)}, 0); !got.Equal(vnTime(11, 30)) {
		t.Fatalf("giãn cách: %v", got)
	}
	// đủ số bài trong ngày → sang đầu khung ngày mai
	taken := []time.Time{vnTime(9, 0), vnTime(12, 0), vnTime(15, 0)}
	want := vnTime(8, 0).AddDate(0, 0, 1)
	if got := autoPostSlot(vnTime(17, 0), vnLoc, 8, 22, 3, gap, taken, 0); !got.Equal(want) {
		t.Fatalf("đủ giới hạn ngày: %v, want %v", got, want)
	}
	// hết khung giờ → ngày mai
	if got := autoPostSlot(vnTime(22, 30), vnLoc, 8, 22, 3, gap, nil, 0); !got.Equal(want) {
		t.Fatalf("hết khung giờ: %v", got)
	}
	// khung tới 24h: 23:30 vẫn đăng được
	if got := autoPostSlot(vnTime(23, 30), vnLoc, 0, 24, 3, gap, nil, 0); !got.Equal(vnTime(23, 30)) {
		t.Fatalf("khung 0–24: %v", got)
	}
	// giãn cách vắt qua nửa đêm: bài lúc 21:00, giãn 4h → 01:00 ngoài khung → 8h sáng mai
	if got := autoPostSlot(vnTime(21, 30), vnLoc, 8, 22, 5, 4*time.Hour, []time.Time{vnTime(21, 0)}, 0); !got.Equal(want) {
		t.Fatalf("giãn cách qua đêm: %v", got)
	}
	// ngày đã đăng hôm qua không tính vào giới hạn hôm nay
	yesterday := []time.Time{vnTime(9, 0).AddDate(0, 0, -1), vnTime(12, 0).AddDate(0, 0, -1)}
	if got := autoPostSlot(vnTime(10, 0), vnLoc, 8, 22, 2, gap, yesterday, 0); !got.Equal(vnTime(10, 0)) {
		t.Fatalf("giới hạn tính theo ngày: %v", got)
	}
}

func TestAutoPostHelpers(t *testing.T) {
	for _, c := range []struct {
		plat, link string
		want       bool
	}{
		{"tiktok", "https://www.tiktok.com/@a/video/1", true},
		{"youtube", "https://www.youtube.com/watch?v=x", true},
		{"tiktok", "", false},
		{"facebook", "https://www.facebook.com/page/videos/123", true},
		{"facebook", "https://www.facebook.com/reel/123", true},
		{"facebook", "https://fb.watch/abc", true},
		{"facebook", "https://www.facebook.com/page/posts/123", false},
	} {
		if got := looksLikeVideo(c.plat, c.link); got != c.want {
			t.Errorf("looksLikeVideo(%s, %s) = %v", c.plat, c.link, got)
		}
	}
	rule := models.AutoPostRule{AppendText: "Inbox ngay: 0901 234 567", CreditSource: true}
	got := finalizeCaption(rule, "  Nội dung hay  ", "@shop")
	if got != "Nội dung hay\n\nInbox ngay: 0901 234 567\n\nNguồn: @shop" {
		t.Fatalf("finalizeCaption: %q", got)
	}
	if got := finalizeCaption(models.AutoPostRule{}, "Chỉ nội dung", "@shop"); got != "Chỉ nội dung" {
		t.Fatalf("không ghi nguồn khi tắt: %q", got)
	}
	if n := len([]rune(finalizeCaption(rule, strings.Repeat("à", 9000), "x"))); n > autoCaptionMax {
		t.Fatalf("caption phải cắt: %d", n)
	}
	if got := cleanSourceText("a\r\n\n\n\nb  \n"); got != "a\n\nb" {
		t.Fatalf("cleanSourceText: %q", got)
	}
}

// ---------------------------------------------------------------- môi trường

const autoWS = int64(7)

type autoEnv struct {
	*productEnv
	h        *AutoPostHandler
	rid      uint // luật mặc định (tạo bằng newRule)
	comp     models.CompetitorPage
	now      time.Time
	dlCalls  int
	dlFail   bool
	syncMsg  string
	syncHook func()
}

func fakeMP4() []byte {
	b := make([]byte, 40<<10)
	copy(b[4:], "ftypisom")
	return b
}

func newAutoEnv(t *testing.T) *autoEnv {
	t.Helper()
	e := &autoEnv{productEnv: newProductEnv(t), now: vnTime(10, 0)}
	// Thư mục làm việc riêng: video tạm ghi vào ./uploads/auto, không làm bẩn thư mục mã nguồn
	cwd, _ := os.Getwd()
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(cwd) })

	_ = e.db.AutoMigrate(&models.CompetitorPage{}, &models.CompetitorPost{}, &models.FacebookPage{}, &models.ScheduledPost{})
	e.db.Exec("TRUNCATE auto_post_rules, auto_post_items, competitor_pages, competitor_posts, facebook_pages, scheduled_posts RESTART IDENTITY CASCADE")

	e.h = &AutoPostHandler{DB: e.db}
	e.h.init()
	e.h.now = func() time.Time { return e.now }
	e.h.jitter = func() int { return 0 }
	e.h.syncFn = func(*models.CompetitorPage) string {
		if e.syncHook != nil {
			e.syncHook()
		}
		return e.syncMsg
	}
	e.h.downloadFn = func(ctx context.Context, platform, link, dir, base string) (string, error) {
		e.dlCalls++
		if e.dlFail {
			return "", fmt.Errorf("máy chủ nguồn từ chối")
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		p := filepath.Join(dir, base+".mp4")
		return filepath.ToSlash(p), os.WriteFile(p, fakeMP4(), 0o644)
	}
	e.h.captionFn = func(rule models.AutoPostRule, item models.AutoPostItem, src models.CompetitorPost) (string, string) {
		return finalizeCaption(rule, "AI: "+src.Content, src.CompetitorName), ""
	}

	e.comp = models.CompetitorPage{WorkspaceID: uint(autoWS), Platform: "tiktok", PageID: "tiktok:shop", Name: "@shop"}
	e.db.Create(&e.comp)
	for _, p := range []string{"p1", "p2"} {
		e.db.Create(&models.FacebookPage{WorkspaceID: uint(autoWS), PageID: p, Name: "Page " + p, EncryptedPageToken: "x", IsConnected: true})
	}
	e.db.Create(&models.FacebookPage{WorkspaceID: 8, PageID: "other", Name: "Của khách khác", EncryptedPageToken: "x", IsConnected: true})

	g := e.r.Group("/ap", func(c *gin.Context) {
		uid := autoWS
		if c.GetHeader("X-U") == "8" {
			uid = 8
		}
		c.Set("user_id", uid)
	})
	g.GET("", e.h.List)
	g.GET("/items", e.h.ListItems)
	g.POST("/rules", e.h.CreateRule)
	g.PUT("/rules/:id", e.h.UpdateRule)
	g.DELETE("/rules/:id", e.h.DeleteRule)
	g.POST("/rules/:id/active", e.h.SetActive)
	g.POST("/rules/:id/run", e.h.RunNow)
	g.POST("/pause-all", e.h.PauseAll)
	g.POST("/items/:id/retry", e.h.RetryItem)
	g.POST("/items/:id/skip", e.h.SkipItem)
	return e
}

func (e *autoEnv) api(method, path, user string, body any) (int, map[string]any) {
	var rd io.Reader = bytes.NewReader(nil)
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, "/ap"+path, rd)
	req.Header.Set("Content-Type", "application/json")
	if user != "" {
		req.Header.Set("X-U", user)
	}
	w := httptest.NewRecorder()
	e.r.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

// newRule tạo luật qua API với các tuỳ chọn mặc định; extra ghi đè
func (e *autoEnv) newRule(t *testing.T, extra map[string]any) uint {
	t.Helper()
	body := map[string]any{"source_id": e.comp.ID, "page_ids": []string{"p1"}, "caption_mode": "ai", "daily_limit": 3, "min_gap_min": 120}
	for k, v := range extra {
		body[k] = v
	}
	code, out := e.api("POST", "/rules", "", body)
	if code != http.StatusCreated {
		t.Fatalf("tạo luật: %d %v", code, out)
	}
	id := uint(out["rule"].(map[string]any)["id"].(float64))
	e.rid = id
	// Luật mới chỉ lấy video đăng SAU lúc tạo: dời mốc về quá khứ để test dựng video "mới" dễ hơn
	e.db.Model(&models.AutoPostRule{}).Where("id = ?", id).Update("start_from", e.now.Add(-6*time.Hour))
	return id
}

func (e *autoEnv) post(id, content, link string, views int, pub time.Time) {
	e.db.Create(&models.CompetitorPost{WorkspaceID: uint(autoWS), Platform: "tiktok", CompetitorPageID: e.comp.PageID, CompetitorName: e.comp.Name,
		FBPostID: id, Content: content, PermalinkURL: link, ViewsCount: views, PublishedAt: pub})
}

func (e *autoEnv) rule(id uint) models.AutoPostRule {
	var r models.AutoPostRule
	e.db.First(&r, id)
	return r
}

func (e *autoEnv) items(id uint) []models.AutoPostItem {
	var its []models.AutoPostItem
	e.db.Where("rule_id = ?", id).Order("id ASC").Find(&its)
	return its
}

func itemByPost(its []models.AutoPostItem, src string) *models.AutoPostItem {
	for i := range its {
		if its[i].SourcePostID == src {
			return &its[i]
		}
	}
	return nil
}

func fileExists(p string) bool { _, err := os.Stat(filepath.FromSlash(p)); return err == nil }

// ---------------------------------------------------------------- API luật

func TestAutoPostRuleAPI(t *testing.T) {
	e := newAutoEnv(t)

	bad := map[string]map[string]any{
		"không chọn kênh":        {"page_ids": []string{"p1"}},
		"không chọn Fanpage":     {"source_id": e.comp.ID, "page_ids": []string{}},
		"Fanpage khách khác":     {"source_id": e.comp.ID, "page_ids": []string{"other"}},
		"Fanpage không có":       {"source_id": e.comp.ID, "page_ids": []string{"p1", "nope"}},
		"kênh không có":          {"source_id": 9999, "page_ids": []string{"p1"}},
		"giờ kết thúc ≤ bắt đầu": {"source_id": e.comp.ID, "page_ids": []string{"p1"}, "window_start": 10, "window_end": 10},
		"giờ ngoài khoảng":       {"source_id": e.comp.ID, "page_ids": []string{"p1"}, "window_end": 25},
		"quá nhiều bài/ngày":     {"source_id": e.comp.ID, "page_ids": []string{"p1"}, "daily_limit": 21},
		"0 bài/ngày":             {"source_id": e.comp.ID, "page_ids": []string{"p1"}, "daily_limit": 0},
		"giãn cách quá ngắn":     {"source_id": e.comp.ID, "page_ids": []string{"p1"}, "min_gap_min": 5},
		"quét quá dày":           {"source_id": e.comp.ID, "page_ids": []string{"p1"}, "check_every_min": 5},
		"múi giờ lạ":             {"source_id": e.comp.ID, "page_ids": []string{"p1"}, "timezone": "Mars/Base"},
		"kiểu chú thích lạ":      {"source_id": e.comp.ID, "page_ids": []string{"p1"}, "caption_mode": "magic"},
		"backfill quá nhiều":     {"source_id": e.comp.ID, "page_ids": []string{"p1"}, "backfill_latest": 50},
	}
	for name, body := range bad {
		if code, out := e.api("POST", "/rules", "", body); code != http.StatusBadRequest {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}
	// kênh của khách khác không dùng được
	other := models.CompetitorPage{WorkspaceID: 8, Platform: "tiktok", PageID: "tiktok:khac", Name: "@khac"}
	e.db.Create(&other)
	if code, _ := e.api("POST", "/rules", "", map[string]any{"source_id": other.ID, "page_ids": []string{"p1"}}); code != 400 {
		t.Fatalf("kênh của người khác: %d", code)
	}

	id := e.newRule(t, nil)
	r := e.rule(id)
	if !r.IsActive || r.CaptionMode != "ai" || !r.CreditSource || r.WindowStart != 8 || r.WindowEnd != 22 || r.CheckEveryMin != 30 || r.Timezone != "Asia/Ho_Chi_Minh" || r.Name != "@shop" {
		t.Fatalf("mặc định: %+v", r)
	}
	if ids := rulePageIDs(&r); len(ids) != 1 || ids[0] != "p1" {
		t.Fatalf("Fanpage: %v", ids)
	}

	// sửa từng phần: trường không gửi giữ nguyên
	code, _ := e.api("PUT", fmt.Sprintf("/rules/%d", id), "", map[string]any{"daily_limit": 5, "append_text": "Inbox ngay", "credit_source": false, "page_ids": []string{"p1", "p2"}, "timezone": "America/New_York", "window_start": 0})
	if code != 200 {
		t.Fatalf("sửa: %d", code)
	}
	r = e.rule(id)
	if r.DailyLimit != 5 || r.AppendText != "Inbox ngay" || r.CreditSource || r.WindowStart != 0 || r.WindowEnd != 22 || r.MinGapMin != 120 || len(rulePageIDs(&r)) != 2 || r.Timezone != "America/New_York" {
		t.Fatalf("sau khi sửa: %+v", r)
	}
	if code, _ := e.api("PUT", fmt.Sprintf("/rules/%d", id), "", map[string]any{"window_end": 0}); code != 400 {
		t.Fatalf("giờ kết thúc 0 (≤ bắt đầu): %d", code)
	}

	// khách khác không thấy / sửa / xoá được
	for _, c := range []struct{ m, p string }{{"PUT", fmt.Sprintf("/rules/%d", id)}, {"DELETE", fmt.Sprintf("/rules/%d", id)}, {"POST", fmt.Sprintf("/rules/%d/active", id)}, {"POST", fmt.Sprintf("/rules/%d/run", id)}} {
		if code, _ := e.api(c.m, c.p, "8", map[string]any{"active": false}); code != 404 {
			t.Errorf("%s %s bởi khách khác: %d", c.m, c.p, code)
		}
	}
	_, list := e.api("GET", "", "8", nil)
	if rs, _ := list["rules"].([]any); len(rs) != 0 {
		t.Fatalf("khách khác thấy luật của người ta: %v", rs)
	}
	_, list = e.api("GET", "", "", nil)
	rs, _ := list["rules"].([]any)
	if len(rs) != 1 || rs[0].(map[string]any)["source"].(map[string]any)["name"] != "@shop" {
		t.Fatalf("danh sách luật: %v", list["rules"])
	}
	if pg, _ := list["pages"].([]any); len(pg) != 2 {
		t.Fatalf("chỉ liệt kê Fanpage của khách này: %v", list["pages"])
	}

	// giới hạn số luật
	for i := 1; i < autoMaxRulesPerWS; i++ {
		e.newRule(t, nil)
	}
	if code, _ := e.api("POST", "/rules", "", map[string]any{"source_id": e.comp.ID, "page_ids": []string{"p1"}}); code != 400 {
		t.Fatalf("vượt số luật tối đa: %d", code)
	}
	// xoá luật: xoá cả nhật ký
	e.db.Create(&models.AutoPostItem{RuleID: id, WorkspaceID: uint(autoWS), SourcePostID: "x", Status: "queued"})
	if code, _ := e.api("DELETE", fmt.Sprintf("/rules/%d", id), "", nil); code != 200 {
		t.Fatalf("xoá: %d", code)
	}
	var n int64
	e.db.Model(&models.AutoPostItem{}).Where("rule_id = ?", id).Count(&n)
	if n != 0 {
		t.Fatal("xoá luật phải xoá nhật ký của nó")
	}
}

// ---------------------------------------------------------------- hàng chờ + đăng

func TestAutoPostQueueScheduleAndReconcile(t *testing.T) {
	e := newAutoEnv(t)
	id := e.newRule(t, map[string]any{"append_text": "Inbox ngay", "min_views": 100})
	e.post("tt_old", "Video cũ", "https://www.tiktok.com/@shop/video/0", 5000, e.now.Add(-24*time.Hour))  // trước mốc bắt đầu → không lấy
	e.post("tt_low", "Ít người xem", "https://www.tiktok.com/@shop/video/1", 10, e.now.Add(-3*time.Hour)) // dưới số lượt xem tối thiểu
	e.post("tt_a", "Video A", "https://www.tiktok.com/@shop/video/2", 800, e.now.Add(-2*time.Hour))
	e.post("tt_b", "Video B", "https://www.tiktok.com/@shop/video/3", 900, e.now.Add(-1*time.Hour))
	e.post("tt_nolink", "Không link", "", 900, e.now.Add(-1*time.Hour))

	e.h.runRule(id)
	its := e.items(id)
	if len(its) != 2 || itemByPost(its, "tt_old") != nil || itemByPost(its, "tt_low") != nil || itemByPost(its, "tt_nolink") != nil {
		t.Fatalf("chỉ video mới, đủ lượt xem, có link được vào hàng chờ: %+v", its)
	}
	a, b := itemByPost(its, "tt_a"), itemByPost(its, "tt_b")
	// Giãn cách 2 giờ > khung nhìn trước 1 giờ: lượt này chỉ chuẩn bị video A (cũ nhất); video B chờ tới giờ của nó
	if a.Status != "scheduled" || b.Status != "queued" {
		t.Fatalf("trạng thái: A=%s B=%s", a.Status, b.Status)
	}
	if e.dlCalls != 1 || !fileExists(a.MediaPath) {
		t.Fatalf("tải %d lần, file %q", e.dlCalls, a.MediaPath)
	}
	var post models.ScheduledPost
	e.db.First(&post, a.ScheduledPostID)
	if post.MediaType != "video" || post.MediaURL != "/"+a.MediaPath || post.Status != "pending" || !post.ScheduledAt.Equal(e.now) || post.WorkspaceID != uint(autoWS) {
		t.Fatalf("bài hẹn giờ: %+v", post)
	}
	if !strings.Contains(post.Content, "AI: Video A") || !strings.Contains(post.Content, "Inbox ngay") || !strings.Contains(post.Content, "Nguồn: @shop") {
		t.Fatalf("chú thích: %q", post.Content)
	}
	if post.PageIDsJSON != `["p1"]` {
		t.Fatalf("Fanpage: %s", post.PageIDsJSON)
	}
	r := e.rule(id)
	if r.LastSyncAt == nil || r.LastError != "" || !r.NextCheckAt.After(e.now) {
		t.Fatalf("luật sau lượt chạy: %+v", r)
	}

	// Chạy lại ngay (chưa tới chu kỳ quét, chưa tới giờ video B): không tải thêm, không tạo thêm bài
	e.h.runRule(id)
	if e.dlCalls != 1 {
		t.Fatalf("không được tải lại: %d", e.dlCalls)
	}

	// Bài đã đăng → đối soát: video A "published", xoá file, tăng bộ đếm
	e.db.Model(&models.ScheduledPost{}).Where("id = ?", post.ID).Updates(map[string]any{"status": "published", "success_count": 1,
		"publish_results": `[{"page_id":"p1","page_name":"Page p1","success":true,"post_id":"123_456"}]`})
	e.h.runRule(id)
	a = itemByPost(e.items(id), "tt_a")
	if a.Status != "published" || fileExists(a.MediaPath) {
		t.Fatalf("sau khi đăng: %s, file còn: %v", a.Status, fileExists(a.MediaPath))
	}
	if r = e.rule(id); r.TotalPosted != 1 || r.ConsecFails != 0 {
		t.Fatalf("bộ đếm: %+v", r)
	}
	_, out := e.api("GET", "/items", "", nil)
	var urls []any
	for _, it := range out["items"].([]any) {
		m := it.(map[string]any)
		if m["source_post_id"] == "tt_a" {
			urls, _ = m["post_urls"].([]any)
		}
	}
	if len(urls) != 1 || urls[0] != "https://www.facebook.com/123_456" {
		t.Fatalf("link bài đã đăng: %v", urls)
	}

	// 2 giờ sau tới lượt video B (giãn cách 2 giờ kể từ A)
	e.now = e.now.Add(2*time.Hour + time.Minute)
	e.syncMsg = ""
	e.h.runRule(id)
	if b = itemByPost(e.items(id), "tt_b"); b.Status != "scheduled" {
		t.Fatalf("video B: %s", b.Status)
	}
	var postB models.ScheduledPost // biến mới: First(&post, id) với post đã có khoá chính sẽ thêm điều kiện id cũ
	e.db.First(&postB, b.ScheduledPostID)
	if postB.ID == 0 || postB.ScheduledAt.Before(vnTime(12, 0)) {
		t.Fatalf("B phải cách A ít nhất 2 giờ: %v", postB.ScheduledAt)
	}
}

func TestAutoPostDailyLimitAndWindow(t *testing.T) {
	e := newAutoEnv(t)
	id := e.newRule(t, map[string]any{"daily_limit": 1})
	e.post("tt_1", "Một", "https://www.tiktok.com/@shop/video/1", 1, e.now.Add(-2*time.Hour))
	e.post("tt_2", "Hai", "https://www.tiktok.com/@shop/video/2", 1, e.now.Add(-1*time.Hour))
	e.h.runRule(id)
	its := e.items(id)
	if itemByPost(its, "tt_1").Status != "scheduled" || itemByPost(its, "tt_2").Status != "queued" {
		t.Fatalf("giới hạn 1 bài/ngày: %s / %s", itemByPost(its, "tt_1").Status, itemByPost(its, "tt_2").Status)
	}
	// Tới đầu khung giờ ngày mai (trong vòng 1 giờ nhìn trước) thì video 2 mới được chuẩn bị, hẹn giờ trong khung 8–22
	e.now = vnTime(7, 30).AddDate(0, 0, 1)
	e.db.Model(&models.AutoPostItem{}).Where("source_post_id = ?", "tt_1").Update("status", "published")
	e.h.runRule(id)
	it2 := itemByPost(e.items(id), "tt_2")
	if it2.Status != "scheduled" || it2.ScheduledFor == nil || it2.ScheduledFor.In(vnLoc).Hour() != 8 {
		t.Fatalf("sáng hôm sau: %s %v", it2.Status, it2.ScheduledFor)
	}
}

func TestAutoPostBackfillAndInactive(t *testing.T) {
	e := newAutoEnv(t)
	id := e.newRule(t, map[string]any{"backfill_latest": 2, "daily_limit": 10, "min_gap_min": 10})
	for i := 1; i <= 4; i++ { // video cũ hơn mốc bắt đầu
		e.post(fmt.Sprintf("tt_%d", i), fmt.Sprintf("Cũ %d", i), fmt.Sprintf("https://www.tiktok.com/@shop/video/%d", i), 1, e.now.Add(-time.Duration(48-i)*time.Hour))
	}
	e.h.runRule(id)
	its := e.items(id)
	if len(its) != 2 || itemByPost(its, "tt_4") == nil || itemByPost(its, "tt_3") == nil {
		t.Fatalf("backfill 2 video mới nhất: %+v", its)
	}
	if e.rule(id).BackfillLeft != 0 {
		t.Fatal("backfill chỉ dùng một lần")
	}
	// luật tạm dừng thì không chạy
	e.db.Model(&models.AutoPostRule{}).Where("id = ?", id).Update("is_active", false)
	e.dlCalls = 0
	e.post("tt_9", "Mới", "https://www.tiktok.com/@shop/video/9", 1, e.now.Add(-time.Minute))
	e.h.runRule(id)
	if e.dlCalls != 0 || itemByPost(e.items(id), "tt_9") != nil {
		t.Fatal("luật tạm dừng không được quét / tải")
	}
}

func TestAutoPostSyncErrorIsRecordedButQueueKeepsRunning(t *testing.T) {
	e := newAutoEnv(t)
	id := e.newRule(t, nil)
	e.post("tt_1", "Một", "https://www.tiktok.com/@shop/video/1", 1, e.now.Add(-time.Hour))
	e.syncMsg = "tikwm đang chặn truy cập"
	e.h.runRule(id)
	r := e.rule(id)
	if r.LastError != "tikwm đang chặn truy cập" || r.IsActive == false {
		t.Fatalf("lỗi quét phải ghi lại nhưng luật vẫn chạy: %+v", r)
	}
	if itemByPost(e.items(id), "tt_1").Status != "scheduled" {
		t.Fatal("video đã có sẵn vẫn được xử lý dù lần quét lỗi")
	}
	// kênh nguồn bị xoá → luật tự tạm dừng
	e.db.Delete(&e.comp)
	e.now = e.now.Add(time.Hour)
	e.h.runRule(id)
	if r = e.rule(id); r.IsActive || !strings.Contains(r.LastError, "Kênh nguồn đã bị xoá") {
		t.Fatalf("kênh bị xoá: %+v", r)
	}
}

func TestAutoPostFailuresRetryThenFailThenAutoPause(t *testing.T) {
	e := newAutoEnv(t)
	id := e.newRule(t, map[string]any{"daily_limit": 10, "min_gap_min": 10})
	for i := 1; i <= 3; i++ {
		e.post(fmt.Sprintf("tt_%d", i), "V", fmt.Sprintf("https://www.tiktok.com/@shop/video/%d", i), 1, e.now.Add(-time.Duration(4-i)*time.Hour))
	}
	e.dlFail = true
	e.h.runRule(id)
	for _, it := range e.items(id) {
		if it.Status != "queued" || it.Attempts != 1 || !strings.Contains(it.Error, "sẽ tự thử lại") || !it.NextTryAt.After(e.now) {
			t.Fatalf("lần lỗi đầu phải xếp lại hàng chờ để thử lại: %+v", it)
		}
	}
	if e.dlCalls != 3 {
		t.Fatalf("tải %d lần", e.dlCalls)
	}
	// chưa tới giờ thử lại thì không tải lại
	e.h.runRule(id)
	if e.dlCalls != 3 {
		t.Fatalf("chưa tới giờ thử lại: %d", e.dlCalls)
	}
	// các lần sau: hết 3 lần → "failed"; 3 video lỗi liên tiếp → luật tự tạm dừng
	for round := 0; round < 2; round++ {
		e.now = e.now.Add(3 * time.Hour)
		e.h.runRule(id)
	}
	r := e.rule(id)
	for _, it := range e.items(id) {
		if it.Status != "failed" || it.Attempts != 3 || !strings.Contains(it.Error, "Không tải được video") {
			t.Fatalf("sau 3 lần: %+v", it)
		}
	}
	if r.IsActive || r.ConsecFails < autoFailPause || !strings.Contains(r.LastError, "tự tạm dừng") || r.TotalFailed != 3 {
		t.Fatalf("luật phải tự tạm dừng: %+v", r)
	}
	// khách bấm Thử lại một video + bật lại luật → chạy lại bình thường
	e.dlFail = false
	var failed models.AutoPostItem
	e.db.Where("rule_id = ? AND status = ?", id, "failed").First(&failed)
	if code, _ := e.api("POST", fmt.Sprintf("/items/%d/retry", failed.ID), "", nil); code != 200 {
		t.Fatalf("thử lại: %d", code)
	}
	if code, _ := e.api("POST", fmt.Sprintf("/rules/%d/active", id), "", map[string]any{"active": true}); code != 200 {
		t.Fatalf("bật lại: %d", code)
	}
	if r = e.rule(id); !r.IsActive || r.ConsecFails != 0 || r.LastError != "" {
		t.Fatalf("bật lại phải xoá bộ đếm lỗi: %+v", r)
	}
	e.now = e.now.Add(time.Hour)
	e.h.runRule(id)
	var again models.AutoPostItem
	e.db.First(&again, failed.ID)
	if again.Status != "scheduled" {
		t.Fatalf("sau khi thử lại: %s", again.Status)
	}
}

func TestAutoPostPublishFailureRetriesOnceThenFails(t *testing.T) {
	e := newAutoEnv(t)
	id := e.newRule(t, nil)
	e.post("tt_1", "Một", "https://www.tiktok.com/@shop/video/1", 1, e.now.Add(-time.Hour))
	e.h.runRule(id)
	it := itemByPost(e.items(id), "tt_1")
	fail := func() {
		e.db.Model(&models.ScheduledPost{}).Where("id = ?", it.ScheduledPostID).Updates(map[string]any{"status": "failed", "failed_count": 1,
			"publish_results": `[{"page_id":"p1","page_name":"Page p1","success":false,"error":"Token hết hạn"}]`})
	}
	fail()
	e.h.runRule(id)
	var post models.ScheduledPost
	e.db.First(&post, it.ScheduledPostID)
	cur := itemByPost(e.items(id), "tt_1")
	if post.Status != "pending" || !post.ScheduledAt.After(e.now) || cur.Status != "scheduled" || cur.Attempts != 1 || !strings.Contains(cur.Error, "Token hết hạn") {
		t.Fatalf("lần lỗi đầu: bài %s lúc %v, video %s (%d lần) %q", post.Status, post.ScheduledAt, cur.Status, cur.Attempts, cur.Error)
	}
	fail()
	e.h.runRule(id)
	e.db.First(&post, it.ScheduledPostID)
	fail()
	e.h.runRule(id)
	cur = itemByPost(e.items(id), "tt_1")
	if cur.Status != "failed" || !strings.Contains(cur.Error, "Token hết hạn") || fileExists(cur.MediaPath) {
		t.Fatalf("sau lần lỗi thứ ba: %s %q", cur.Status, cur.Error)
	}
	if r := e.rule(id); r.TotalFailed != 1 || r.ConsecFails != 1 {
		t.Fatalf("bộ đếm: %+v", r)
	}
}

func TestAutoPostPauseAndResume(t *testing.T) {
	e := newAutoEnv(t)
	id := e.newRule(t, nil)
	e.post("tt_1", "Một", "https://www.tiktok.com/@shop/video/1", 1, e.now.Add(-time.Hour))
	e.h.runRule(id)
	it := itemByPost(e.items(id), "tt_1")
	if it.Status != "scheduled" {
		t.Fatalf("chưa lên lịch: %s", it.Status)
	}
	caption := it.Caption
	var n int64

	// Tạm dừng khẩn cấp: bài chưa đăng bị gỡ khỏi bộ lập lịch, video về hàng chờ, file giữ lại
	if code, out := e.api("POST", "/pause-all", "", nil); code != 200 || out["paused"] != float64(1) {
		t.Fatalf("tạm dừng: %d %v", code, out)
	}
	e.db.Model(&models.ScheduledPost{}).Where("id = ?", it.ScheduledPostID).Count(&n)
	cur := itemByPost(e.items(id), "tt_1")
	if n != 0 || cur.Status != "queued" || !fileExists(cur.MediaPath) || e.rule(id).IsActive {
		t.Fatalf("sau tạm dừng: bài còn %d, video %s, file %v, bật %v", n, cur.Status, fileExists(cur.MediaPath), e.rule(id).IsActive)
	}
	// Bài đã đăng thì tạm dừng không đụng tới
	e.db.Create(&models.AutoPostItem{RuleID: id, WorkspaceID: uint(autoWS), SourcePostID: "done", Status: "published"})

	// Bật lại → dùng lại file + chú thích đã có, không tải lại
	e.dlCalls = 0
	if code, _ := e.api("POST", fmt.Sprintf("/rules/%d/active", id), "", map[string]any{"active": true}); code != 200 {
		t.Fatalf("bật lại: %d", code)
	}
	e.now = e.now.Add(time.Minute)
	e.h.runRule(id)
	cur = itemByPost(e.items(id), "tt_1")
	if cur.Status != "scheduled" || e.dlCalls != 0 || cur.Caption != caption {
		t.Fatalf("sau khi bật lại: %s, tải %d lần, chú thích giữ nguyên: %v", cur.Status, e.dlCalls, cur.Caption == caption)
	}

	// Bỏ qua một video đã lên lịch: gỡ bài + xoá file
	if code, _ := e.api("POST", fmt.Sprintf("/items/%d/skip", cur.ID), "", nil); code != 200 {
		t.Fatalf("bỏ qua: %d", code)
	}
	e.db.Model(&models.ScheduledPost{}).Where("id = ?", cur.ScheduledPostID).Count(&n)
	skipped := itemByPost(e.items(id), "tt_1")
	if n != 0 || skipped.Status != "skipped" || fileExists(cur.MediaPath) {
		t.Fatalf("sau khi bỏ qua: bài %d, %s", n, skipped.Status)
	}
	// không thử lại được video đang xếp hàng; khách khác không đụng được
	if code, _ := e.api("POST", fmt.Sprintf("/items/%d/retry", cur.ID), "8", nil); code != 404 {
		t.Fatalf("thử lại bởi khách khác: %d", code)
	}
	done := itemByPost(e.items(id), "done")
	if code, _ := e.api("POST", fmt.Sprintf("/items/%d/retry", done.ID), "", nil); code != 400 {
		t.Fatalf("video đã đăng không thử lại được: %d", code)
	}
	// "Chạy ngay" yêu cầu luật đang bật
	e.db.Model(&models.AutoPostRule{}).Where("id = ?", id).Update("is_active", false)
	if code, _ := e.api("POST", fmt.Sprintf("/rules/%d/run", id), "", nil); code != 400 {
		t.Fatalf("chạy ngay khi đang dừng: %d", code)
	}
	e.db.Model(&models.AutoPostRule{}).Where("id = ?", id).Update("is_active", true)
	if code, _ := e.api("POST", fmt.Sprintf("/rules/%d/run", id), "", nil); code != 202 {
		t.Fatalf("chạy ngay: %d", code)
	}
	if r := e.rule(id); r.LastSyncAt != nil {
		t.Fatal("chạy ngay phải ép quét lại kênh (xoá mốc quét gần nhất)")
	}
}

func TestAutoPostRejectsDisconnectedPage(t *testing.T) {
	e := newAutoEnv(t)
	id := e.newRule(t, nil)
	e.post("tt_1", "Một", "https://www.tiktok.com/@shop/video/1", 1, e.now.Add(-time.Hour))
	e.db.Model(&models.FacebookPage{}).Where("page_id = ?", "p1").Update("is_connected", false)
	e.h.runRule(id)
	it := itemByPost(e.items(id), "tt_1")
	if it.Status != "queued" || !strings.Contains(it.Error, "ngắt kết nối") || e.dlCalls != 0 {
		t.Fatalf("Fanpage ngắt kết nối: %s %q, tải %d lần", it.Status, it.Error, e.dlCalls)
	}
}

// ---------------------------------------------------------------- tải video + tải lên Facebook

func TestTikTokDownloadViaTikwm(t *testing.T) {
	mp4 := fakeMP4()
	html := []byte("<html>Cloudflare</html>")
	mux := http.NewServeMux()
	var base string
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		want := r.URL.Query().Get("url")
		path := "/media/good.mp4"
		if strings.Contains(want, "bad") {
			path = "/media/bad.mp4"
		}
		if strings.Contains(want, "photo") {
			_, _ = fmt.Fprint(w, `{"code":0,"data":{"play":"","images":["a.jpg"]}}`)
			return
		}
		_, _ = fmt.Fprintf(w, `{"code":0,"data":{"play":"%s%s","hdplay":""}}`, base, path)
	})
	mux.HandleFunc("/media/good.mp4", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(mp4) })
	mux.HandleFunc("/media/bad.mp4", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(html) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	base = srv.URL
	t.Setenv("TIKWM_API_BASE", srv.URL)
	t.Setenv("RAPIDAPI_KEY", "")
	allowCustomFetchPorts = true
	defer func() { allowCustomFetchPorts = false }()
	cwd, _ := os.Getwd()
	_ = os.Chdir(t.TempDir())
	defer func() { _ = os.Chdir(cwd) }()

	h := &AutoPostHandler{Comp: &CompetitorHandler{HTTPClient: &http.Client{}}, dl: &http.Client{}}
	ctx := context.Background()
	p, err := h.downloadVideo(ctx, "tiktok", "https://www.tiktok.com/@a/video/1", autoDir, "auto_1_1")
	if err != nil || p != "uploads/auto/auto_1_1.mp4" || !validVideoFile(p) {
		t.Fatalf("tải TikTok: %q %v", p, err)
	}
	if _, err := h.downloadVideo(ctx, "tiktok", "https://www.tiktok.com/@a/video/bad", autoDir, "auto_1_2"); err == nil {
		t.Fatal("tệp không phải video (trang HTML) phải báo lỗi")
	}
	if fileExists("uploads/auto/auto_1_2.mp4") || fileExists("uploads/auto/auto_1_2.mp4.part") {
		t.Fatal("phải xoá file hỏng")
	}
	if _, err := h.downloadVideo(ctx, "tiktok", "https://www.tiktok.com/@a/photo/9", autoDir, "auto_1_3"); err == nil || !strings.Contains(err.Error(), "ảnh") {
		t.Fatalf("bài ảnh: %v", err)
	}
	// địa chỉ nội bộ bị chặn (SSRF)
	if err := downloadToFile(ctx, newSafeHTTPClient(5*time.Second), "http://localhost:1/x.mp4", "uploads/auto/x.mp4", 1<<20); err == nil {
		t.Fatal("localhost phải bị chặn")
	}
	// quá giới hạn kích thước
	if err := downloadToFile(ctx, &http.Client{}, srv.URL+"/media/good.mp4", "uploads/auto/big.mp4", 1000); err == nil {
		t.Fatal("file quá lớn phải báo lỗi")
	}
	if fileExists("uploads/auto/big.mp4.part") || fileExists("uploads/auto/big.mp4") {
		t.Fatal("file quá lớn không được để lại")
	}
}

func TestUploadVideoStreamsFromDisk(t *testing.T) {
	var gotFields = map[string]string{}
	var gotFile []byte
	var gotName string
	var gotLen int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotLen = r.ContentLength
		mt, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mt != "multipart/form-data" {
			http.Error(w, "bad content type", 400)
			return
		}
		mr := multipart.NewReader(r.Body, params["boundary"])
		for {
			part, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			b, _ := io.ReadAll(part)
			if part.FileName() != "" {
				gotName, gotFile = part.FileName(), b
			} else {
				gotFields[part.FormName()] = string(b)
			}
		}
		if !strings.HasSuffix(r.URL.Path, "/123/videos") {
			http.Error(w, "bad path "+r.URL.Path, 404)
			return
		}
		_, _ = w.Write([]byte(`{"id":"vid_1"}`))
	}))
	defer srv.Close()
	old := fbGraphVideoBase
	fbGraphVideoBase = srv.URL
	defer func() { fbGraphVideoBase = old }()
	cwd, _ := os.Getwd()
	_ = os.Chdir(t.TempDir())
	defer func() { _ = os.Chdir(cwd) }()
	_ = os.MkdirAll("uploads/auto", 0o755)
	data := fakeMP4()
	_ = os.WriteFile("uploads/auto/v.mp4", data, 0o644)

	h := &PostHandler{HTTPClient: &http.Client{}}
	id, errMsg := h.uploadVideoToPage("123", "TOKEN", "Chú thích 🎬", "/uploads/auto/v.mp4")
	if errMsg != "" || id != "vid_1" {
		t.Fatalf("upload: %q %q", id, errMsg)
	}
	if gotFields["access_token"] != "TOKEN" || gotFields["description"] != "Chú thích 🎬" || gotName != "v.mp4" || !bytes.Equal(gotFile, data) {
		t.Fatalf("nội dung gửi lên: %v, file %q %d byte", gotFields, gotName, len(gotFile))
	}
	if gotLen <= int64(len(data)) {
		t.Fatalf("phải gửi kèm Content-Length (không dùng chunked): %d", gotLen)
	}
	if _, errMsg := h.uploadVideoToPage("123", "TOKEN", "x", "/uploads/auto/khong-co.mp4"); !strings.Contains(errMsg, "Không tìm thấy file video") {
		t.Fatalf("file không tồn tại: %q", errMsg)
	}
}

// ---------------------------------------------------------------- bộ chuyển đổi quét kênh (dùng lại hàm của mục Phân tích đối thủ, không qua HTTP)

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

const fakeYouTubeFeed = `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns:yt="http://www.youtube.com/xml/schemas/2015" xmlns:media="http://search.yahoo.com/mrss/" xmlns="http://www.w3.org/2005/Atom">
 <title>Kênh Thử</title>
 <entry><yt:videoId>abc123</yt:videoId><title>Video 1</title><published>2026-12-02T01:00:00+00:00</published>
  <link rel="alternate" href="https://www.youtube.com/watch?v=abc123"/>
  <media:group><media:description>Mô tả video</media:description><media:thumbnail url="https://i.ytimg.com/vi/abc123/hq.jpg"/>
   <media:community><media:starRating count="5"/><media:statistics views="1000"/></media:community></media:group></entry>
</feed>`

func TestAutoPostSyncSourceAdapter(t *testing.T) {
	e := newAutoEnv(t)
	status := 200
	rt := rtFunc(func(r *http.Request) (*http.Response, error) {
		body := fakeYouTubeFeed
		if status != 200 {
			body = "lỗi"
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: r}, nil
	})
	h := &AutoPostHandler{DB: e.db, Comp: &CompetitorHandler{DB: e.db, HTTPClient: &http.Client{Transport: rt}}}
	comp := models.CompetitorPage{WorkspaceID: uint(autoWS), Platform: "youtube", PageID: "youtube:UCtest", Name: "UCtest"}
	e.db.Create(&comp)

	if msg := h.syncSource(&comp); msg != "" {
		t.Fatalf("quét YouTube: %q", msg)
	}
	var p models.CompetitorPost
	if e.db.Where("fb_post_id = ?", "yt_abc123").First(&p).Error != nil || p.ViewsCount != 1000 || p.PermalinkURL != "https://www.youtube.com/watch?v=abc123" || p.WorkspaceID != uint(autoWS) {
		t.Fatalf("bài đã lưu: %+v", p)
	}
	status = 500
	if msg := h.syncSource(&comp); msg == "" {
		t.Fatal("lỗi từ YouTube phải trả về thông báo")
	}
	// video của kênh YouTube đi vào hàng chờ của luật đúng (platform youtube → mọi bài là video)
	e.h.syncFn = h.syncSource
	e.h.Comp = h.Comp
	status = 200
	id := e.newRuleFor(t, comp.ID)
	e.now = vnTime(10, 0)
	e.db.Model(&models.AutoPostRule{}).Where("id = ?", id).Update("start_from", time.Date(2026, 12, 1, 0, 0, 0, 0, vnLoc))
	e.h.runRule(id)
	if it := itemByPost(e.items(id), "yt_abc123"); it == nil || it.Status != "scheduled" || it.Views != 1000 {
		t.Fatalf("video YouTube: %+v", it)
	}
}

func (e *autoEnv) newRuleFor(t *testing.T, sourceID uint) uint {
	t.Helper()
	code, out := e.api("POST", "/rules", "", map[string]any{"source_id": sourceID, "page_ids": []string{"p1"}})
	if code != http.StatusCreated {
		t.Fatalf("tạo luật: %d %v", code, out)
	}
	return uint(out["rule"].(map[string]any)["id"].(float64))
}

// TikTok trả 200 kèm cảnh báo khi không lấy được video nào: luật phải thấy đó là LỖI (không im lặng)
func TestAutoPostSyncSourceTikTokBlocked(t *testing.T) {
	e := newAutoEnv(t)
	t.Setenv("RAPIDAPI_KEY", "")
	t.Setenv("TIKTOK_SCRAPER_API_URL", "")
	rt := rtFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 403, Body: io.NopCloser(strings.NewReader("Cloudflare")), Header: http.Header{}, Request: r}, nil
	})
	h := &AutoPostHandler{DB: e.db, Comp: &CompetitorHandler{DB: e.db, HTTPClient: &http.Client{Transport: rt}}}
	comp := e.comp
	if msg := h.syncSource(&comp); msg != autoTikTokBlocked {
		t.Fatalf("TikTok bị chặn phải báo lỗi rõ ràng, được %q", msg)
	}
}
