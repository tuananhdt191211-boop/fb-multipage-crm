package handlers

// Test "Tạo bài tự động": vẽ ảnh, kế hoạch tạo bài, ảnh AI (Gemini giả), duyệt / bỏ / huỷ duyệt, giờ đăng, giới hạn phí, quyền theo khách.
//   TEST_DATABASE_URL=... go test ./internal/handlers -run 'Content' -p 1 -v

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"fb-multipage-crm/internal/models"

	"github.com/gin-gonic/gin"
)

func testPhoto(w, h int, c color.Color) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	return img
}

func TestContentDraw(t *testing.T) {
	blue := testPhoto(400, 300, color.RGBA{0, 0, 255, 255})
	photos := []image.Image{blue, testPhoto(300, 400, color.RGBA{0, 0, 200, 255}), blue}
	for name, size := range contentRatios {
		for _, style := range contentStyles {
			img, err := postArt{Style: style, Photos: photos, Headline: "Áo khoác gió chống nước, nhẹ, dễ gấp gọn 🎉", CTA: "Nhắn tin để được tư vấn", Color: "#e11d48", W: size[0], H: size[1]}.render()
			if err != nil {
				t.Fatal(err)
			}
			b := img.Bounds()
			if style == "plain" {
				if b.Dx() != 400 || b.Dy() != 300 {
					t.Fatalf("giữ nguyên ảnh mà ra %v", b)
				}
				continue
			}
			if b.Dx() != size[0] || b.Dy() != size[1] {
				t.Fatalf("%s %s: %v", name, style, b)
			}
		}
	}
	if got := drawable(fontBold(), "Giá tốt 🎉 nhé\nbạn"); got != "Giá tốt nhé bạn" {
		t.Fatalf("lọc ký tự: %q", got)
	}
	// Mọi chữ tiếng Việt, kể cả dạng tổ hợp (NFD), phải có trong phông
	all := "ĂẮẰẲẴẶÂẤẦẨẪẬĐÊẾỀỂỄỆÔỐỒỔỖỘƠỚỜỞỠỢƯỨỪỬỮỰỲÝỶỸỴ"
	if got := drawable(fontBold(), all); got != all {
		t.Fatalf("phông thiếu chữ: %q", got)
	}
	if got := drawable(fontBold(), "a\u0302\u0301"); got != "ấ" {
		t.Fatalf("chưa gộp dấu: %q", got)
	}
	f := fitText(fontBold(), strings.Repeat("từ dài ", 40), 900, 300, 90, 20)
	for _, l := range f.lines {
		if textWidth(f.face, l) > 900 {
			t.Fatalf("chữ tràn khung: %q", l)
		}
	}
	png, err := hookPNG("Đi mưa không lo ướt", 720, 1280)
	if err != nil {
		t.Fatal(err)
	}
	if _, msg := checkOverlays(map[string]string{"0": base64.StdEncoding.EncodeToString(png)}, &videoSpec{Ratio: "9:16", Clips: make([]videoPart, 1)}); msg != "" {
		t.Fatal(msg)
	}
}

func TestContentSlotsAndFreeSlot(t *testing.T) {
	loc := loadTZ(autoDefaultTZ)
	day := time.Date(2030, 1, 5, 0, 0, 0, 0, loc)
	p := models.ContentPlan{FromHour: 8, ToHour: 22, MakeHour: 20, Spread: true}
	if got := contentTargetDay(day.Add(20*time.Hour), 20, 8); !got.Equal(day.AddDate(0, 0, 1)) {
		t.Fatalf("tạo 20h thì đăng hôm sau: %v", got)
	}
	if got := contentTargetDay(day.Add(6*time.Hour), 6, 8); !got.Equal(day) {
		t.Fatalf("tạo 6h thì đăng hôm nay: %v", got)
	}
	if got := contentTargetDay(day.Add(2*time.Hour), 20, 8); !got.Equal(day) { // máy chủ thức dậy lúc 2h sáng, trễ lượt 20h hôm trước
		t.Fatalf("chạy bù sau nửa đêm: %v", got)
	}
	slots := contentSlots(p, []string{"a", "b"}, 10, day, day)
	if len(slots) != 10 {
		t.Fatalf("10 bài, được %d", len(slots))
	}
	for _, s := range slots {
		if l := s.At.In(loc); l.Day() != 5 || l.Hour() < 8 || l.Hour() >= 22 {
			t.Fatalf("ngoài khung giờ: %v", l)
		}
	}
	// Chạy trễ lúc 15h: chỉ còn các giờ sau 15h, không tràn sang hôm sau
	late := contentSlots(p, []string{"a", "b"}, 10, day, day.Add(15*time.Hour))
	if len(late) == 0 || len(late) >= 10 || late[len(late)-1].At.In(loc).Day() != 5 {
		t.Fatalf("chạy trễ: %v", late)
	}
	// Mọi bài lên mọi Page
	p.Spread = false
	if got := contentSlots(p, []string{"a", "b"}, 3, day, day); len(got) != 3 || got[0].Page != "" {
		t.Fatalf("không chia: %v", got)
	}

	now := day.Add(21*time.Hour + 30*time.Minute)
	var taken []time.Time
	for i := 0; i < 6; i++ { // duyệt dồn 6 bài đã quá giờ
		at := freeSlot(day.Add(9*time.Hour), now, taken, 8, 22)
		for _, x := range taken {
			if d := at.Sub(x); d < contentGap && d > -contentGap {
				t.Fatalf("hai bài quá gần: %v %v", at, x)
			}
		}
		if l := at.In(loc); l.Hour() < 8 || l.Hour() >= 22 {
			t.Fatalf("đăng ngoài khung giờ: %v", l)
		}
		taken = append(taken, at)
	}
	if want := now.Add(time.Hour); !freeSlot(want, now, taken, 8, 22).Equal(want) {
		t.Fatal("giờ hẹn chưa tới thì giữ nguyên")
	}
}

type contentEnv struct {
	*videoEnv
	c     *ContentHandler
	clock time.Time
	calls atomic.Int32 // số lần gọi AI vẽ ảnh
	fail  atomic.Bool
	last  atomic.Value // yêu cầu gần nhất gửi AI vẽ
	sent  []string     // tin Telegram
}

func newContentEnv(t *testing.T) *contentEnv {
	t.Helper()
	e := &contentEnv{videoEnv: newVideoEnv(t)}
	loc := loadTZ(autoDefaultTZ)
	n := time.Now().In(loc)
	e.clock = time.Date(n.Year(), n.Month(), n.Day()+1, 6, 0, 0, 0, loc) // 6h sáng mai
	e.c = &ContentHandler{DB: e.db, Video: e.v, anyWorkspace: true}
	e.c.init()
	_ = e.db.AutoMigrate(&models.AdAlert{}, &models.User{})
	e.db.Exec("TRUNCATE content_plans, content_items, content_photos, content_ai_uses RESTART IDENTITY")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		e.last.Store(string(b))
		if r.Header.Get("x-goog-api-key") != "k" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if strings.Contains(r.URL.Path, "2.1") {
			w.WriteHeader(http.StatusNotFound) // buộc thử model kế tiếp
			return
		}
		e.calls.Add(1)
		if e.fail.Load() {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"bị chặn"}}`))
			return
		}
		var img bytes.Buffer
		_ = jpeg.Encode(&img, testPhoto(256, 320, color.RGBA{0, 128, 0, 255}), nil)
		_ = json.NewEncoder(w).Encode(map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{
			map[string]any{"text": "ok"}, map[string]any{"inlineData": map[string]any{"mimeType": "image/jpeg", "data": base64.StdEncoding.EncodeToString(img.Bytes())}}}}}}})
	}))
	t.Cleanup(srv.Close)
	t.Setenv("GEMINI_IMAGE_API_KEY", "k")
	e.c.aiBase, e.c.retryWait = srv.URL, time.Millisecond
	e.c.now = func() time.Time { return e.clock }
	n0 := 0
	e.c.ask = func(system, user string) (string, error) {
		var want int
		_, _ = fmt.Sscanf(user, "Số bài: %d", &want)
		posts := []any{}
		for i := 0; i < want; i++ {
			n0++
			posts = append(posts, map[string]any{"headline": fmt.Sprint("Tiêu đề ", n0), "caption": fmt.Sprint("Chú thích ", n0), "scene": "A rainy street"})
		}
		b, _ := json.Marshal(map[string]any{"posts": posts})
		return string(b), nil
	}
	e.c.Notify = func(ws int64, text string) error { e.sent = append(e.sent, text); return nil }
	g := e.r.Group("/v/content", func(c *gin.Context) {
		id := int64(7)
		if c.GetHeader("X-U") == "8" {
			id = 8
		}
		c.Set("user_id", id)
	})
	g.GET("", e.c.Overview)
	g.POST("/photos", e.c.UploadPhoto)
	g.DELETE("/photos/:id", e.c.DeletePhoto)
	g.POST("/plans", e.c.CreatePlan)
	g.PUT("/plans/:id", e.c.UpdatePlan)
	g.DELETE("/plans/:id", e.c.DeletePlan)
	g.POST("/plans/:id/active", e.c.SwitchPlan)
	g.POST("/plans/:id/run", e.c.RunPlan)
	g.GET("/items", e.c.ListItems)
	g.POST("/items/approve", e.c.ApproveItems)
	g.POST("/items/reject", e.c.RejectItems)
	g.PUT("/items/:id", e.c.UpdateItem)
	g.POST("/items/:id/redo", e.c.RedoItem)
	g.POST("/items/:id/undo", e.c.UndoItem)
	e.r.GET("/api/v1/content/media/:file", e.c.Media)
	return e
}

func (e *contentEnv) photo(c color.Color) uint {
	e.t.Helper()
	var img, b bytes.Buffer
	_ = jpeg.Encode(&img, testPhoto(300, 300, c), nil)
	w := multipart.NewWriter(&b)
	f, _ := w.CreateFormFile("file", "sp.jpg")
	_, _ = f.Write(img.Bytes())
	_ = w.Close()
	req := httptest.NewRequest("POST", "/v/content/photos", &b)
	req.Header.Set("Content-Type", w.FormDataContentType())
	rec := httptest.NewRecorder()
	e.r.ServeHTTP(rec, req)
	var out struct{ Photo models.ContentPhoto }
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != http.StatusCreated {
		e.t.Fatalf("tải ảnh: %d %s", rec.Code, rec.Body)
	}
	return out.Photo.ID
}

func contentBody(ai, img, vid int, more map[string]any) map[string]any {
	b := map[string]any{"name": "Áo khoác", "brief": "Áo khoác gió chống nước, 5 màu", "ai_images": ai, "images": img, "videos": vid, "ratio": "4:5", "cta": "Nhắn tin ngay",
		"video_seconds": 5, "page_ids": []string{"p1", "p2"}, "spread": true, "from_hour": 8, "to_hour": 22, "make_hour": 6, "run_now": true, "use_ref": true, "notify": true}
	for k, v := range more {
		b[k] = v
	}
	return b
}

func (e *contentEnv) drain() {
	for i := 0; e.c.step(); i++ {
		if i > 200 {
			e.t.Fatal("vòng nền không dừng")
		}
	}
}

func (e *contentEnv) must(method, path string, body any) map[string]any {
	e.t.Helper()
	code, out := e.call(method, "/content"+path, "7", body)
	if code >= 300 {
		e.t.Fatalf("%s %s: %d %v", method, path, code, out)
	}
	return out
}

func (e *contentEnv) items(status string) []models.ContentItem {
	var rows []models.ContentItem
	e.db.Where("status = ?", status).Order("id").Find(&rows)
	return rows
}

func (e *contentEnv) posts() []models.ScheduledPost {
	var rows []models.ScheduledPost
	e.db.Order("id").Find(&rows)
	return rows
}

func TestContentImagesReviewFlow(t *testing.T) {
	e := newContentEnv(t)
	ref := e.photo(color.RGBA{200, 0, 0, 255})
	e.photo(color.RGBA{0, 0, 200, 255})
	e.must("POST", "/plans", contentBody(2, 4, 0, nil))
	e.drain()
	items := e.items("review")
	if len(items) != 6 || len(e.posts()) != 0 {
		t.Fatalf("6 bài chờ duyệt, chưa có bài đăng: %d, %d; %+v", len(items), len(e.posts()), e.items("failed"))
	}
	if e.calls.Load() != 2 || !strings.Contains(e.last.Load().(string), `"inline_data"`) || !strings.Contains(e.last.Load().(string), `"aspectRatio":"4:5"`) {
		t.Fatalf("gọi AI %d lần: %.200s", e.calls.Load(), e.last.Load())
	}
	if len(e.sent) != 1 || !strings.Contains(e.sent[0], "6 bài") {
		t.Fatalf("tin Telegram: %v", e.sent)
	}
	perPage := map[string]int{}
	for _, it := range items {
		perPage[it.PageIDsJSON]++
		if it.PhotoID == 0 || !strings.HasPrefix(it.Caption, "Chú thích") || it.ScheduledAt.Before(e.clock) {
			t.Fatalf("bài: %+v", it)
		}
	}
	if perPage[`["p1"]`] != 3 || perPage[`["p2"]`] != 3 {
		t.Fatalf("chia Page: %v", perPage)
	}

	// Khách khác không thấy, không duyệt được
	if _, out := e.call("GET", "/content/items", "8", nil); out["total"].(float64) != 0 {
		t.Fatal("lộ bài của khách khác")
	}
	if code, _ := e.call("POST", "/content/items/approve", "8", map[string]any{"ids": []uint{items[0].ID}}); code != http.StatusBadRequest {
		t.Fatalf("khách khác duyệt được: %d", code)
	}
	e.must("POST", "/items/approve", map[string]any{"ids": []uint{items[0].ID}})
	if code, _ := e.call("POST", "/content/items/approve", "7", map[string]any{"ids": []uint{items[0].ID}}); code != http.StatusBadRequest {
		t.Fatal("duyệt hai lần")
	}
	posts := e.posts()
	if len(posts) != 1 || posts[0].MediaType != "image" || posts[0].Status != "pending" || posts[0].Content != items[0].Caption || !posts[0].ScheduledAt.Equal(items[0].ScheduledAt) {
		t.Fatalf("bài đăng: %+v", posts)
	}
	rec := httptest.NewRecorder()
	e.r.ServeHTTP(rec, httptest.NewRequest("GET", posts[0].MediaURL, nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("Facebook không tải được ảnh: %d %s", rec.Code, posts[0].MediaURL)
	}

	// Huỷ duyệt gỡ bài khỏi lịch
	e.must("POST", fmt.Sprintf("/items/%d/undo", items[0].ID), nil)
	if len(e.posts()) != 0 || len(e.items("review")) != 6 {
		t.Fatal("huỷ duyệt")
	}
	// Sửa chữ trên ảnh AI không tốn lượt AI
	var ai models.ContentItem
	e.db.Where("kind = ?", "ai").First(&ai)
	e.must("PUT", fmt.Sprintf("/items/%d", ai.ID), map[string]any{"headline": "Chữ mới", "caption": "Mới"})
	e.drain()
	var after models.ContentItem
	e.db.First(&after, ai.ID)
	if after.Status != "review" || after.PhotoID == ai.PhotoID || after.BasePhotoID != ai.BasePhotoID || e.calls.Load() != 2 {
		t.Fatalf("sửa chữ: %+v, gọi AI %d", after, e.calls.Load())
	}
	// Tạo lại thì gọi AI
	e.must("POST", fmt.Sprintf("/items/%d/redo", ai.ID), nil)
	e.drain()
	if e.calls.Load() != 3 {
		t.Fatal("tạo lại phải gọi AI")
	}
	// Bỏ một bài, duyệt hết phần còn lại; bài thiếu chú thích phải ở lại
	e.must("POST", "/items/reject", map[string]any{"ids": []uint{items[1].ID}})
	e.db.Model(&models.ContentItem{}).Where("id = ?", items[2].ID).Update("caption", "")
	out := e.must("POST", "/items/approve", map[string]any{"all": true, "max_id": items[5].ID})
	if out["approved"].(float64) != 4 || len(e.posts()) != 4 || len(e.items("review")) != 1 {
		t.Fatalf("duyệt tất cả: %v", out)
	}
	// Đã đăng thì không huỷ duyệt được
	e.db.Model(&models.ScheduledPost{}).Where("1 = 1").Update("status", "published")
	if code, _ := e.call("POST", fmt.Sprintf("/content/items/%d/undo", items[3].ID), "7", nil); code != http.StatusBadRequest {
		t.Fatal("huỷ bài đã đăng")
	}
	// Dọn: tệp của bài đã đăng và bài quá 7 ngày bị xoá, ảnh nguồn còn nguyên
	e.db.Exec("UPDATE scheduled_posts SET updated_at = now() - interval '10 days'")
	e.db.Exec("UPDATE content_items SET updated_at = now() - interval '10 days'")
	time.Sleep(100 * time.Millisecond) // bỏ bài xoá tệp ở nền
	e.c.clean()
	var left []models.ContentPhoto
	e.db.Find(&left)
	if len(left) != 2 || left[0].ID != ref || len(e.items("expired")) != 1 {
		t.Fatalf("sau khi dọn còn %d ảnh", len(left))
	}
}

func TestContentLimitsAndFailures(t *testing.T) {
	e := newContentEnv(t)
	e.photo(color.RGBA{200, 0, 0, 255})
	t.Setenv("AI_IMAGE_DAILY_LIMIT", "2")
	e.must("POST", "/plans", contentBody(5, 1, 0, map[string]any{"use_ref": false}))
	e.drain()
	var p models.ContentPlan
	e.db.First(&p)
	if len(e.items("review")) != 3 || e.calls.Load() != 2 || !strings.Contains(p.LastError, "hết lượt") {
		t.Fatalf("giới hạn phí: %d bài, %d lần gọi, %q", len(e.items("review")), e.calls.Load(), p.LastError)
	}
	// AI vẽ lỗi: báo lý do, không tính vào giới hạn
	t.Setenv("AI_IMAGE_DAILY_LIMIT", "10")
	e.fail.Store(true)
	e.must("POST", "/plans/1/run", nil)
	e.drain()
	bad := e.items("failed")
	if len(bad) != 5 || !strings.Contains(bad[0].Error, "bị chặn") || e.c.aiUsed(7) != 2 {
		t.Fatalf("lỗi AI: %d %+v, đã dùng %d", len(bad), bad, e.c.aiUsed(7))
	}
	// AI chữ hỏng: dùng bài mẫu, không có bài mẫu thì phải tự viết mới duyệt được
	e.c.ask = func(string, string) (string, error) { return "", errors.New("hết lượt") }
	e.must("POST", "/plans", contentBody(0, 2, 0, map[string]any{"samples": "Mẫu một\nđủ ý\n---\nMẫu hai"}))
	e.must("POST", "/plans", contentBody(0, 1, 0, nil))
	e.drain()
	var got []models.ContentItem
	e.db.Where("plan_id IN ?", []uint{2, 3}).Order("id").Find(&got)
	if len(got) != 3 || got[0].Caption != "Mẫu một\nđủ ý" || got[1].Headline != "Mẫu hai" || got[2].Caption != "" || got[2].Note == "" {
		t.Fatalf("bài mẫu: %+v", got)
	}
	if code, _ := e.call("POST", "/content/items/approve", "7", map[string]any{"ids": []uint{got[2].ID}}); code != http.StatusBadRequest {
		t.Fatal("bài chưa có chú thích không được duyệt")
	}
	for name, more := range map[string]map[string]any{
		"Page của khách khác": {"page_ids": []string{"other"}}, "quá 25 bài mỗi Page": {"images": 40, "spread": false}, "khung giờ": {"from_hour": 22, "to_hour": 8},
		"không có bài": {"images": 0}, "ảnh lạ": {"photo_ids": []uint{99}}, "chưa có video": {"videos": 1}, "mô tả ngắn": {"brief": "áo"}, "không kho mà quá 50 ảnh": {"images": 50, "ai_images": 1},
	} {
		if code, out := e.call("POST", "/content/plans", "7", contentBody(0, 2, 0, more)); code != http.StatusBadRequest {
			t.Fatalf("%s: %d %v", name, code, out)
		}
	}
	if code, _ := e.call("DELETE", "/content/plans/1", "8", nil); code != http.StatusNotFound {
		t.Fatal("khách khác xoá được kế hoạch")
	}
	e.must("DELETE", "/plans/1", nil)
	var n int64
	e.db.Model(&models.ContentItem{}).Where("plan_id = 1 AND status <> 'rejected'").Count(&n)
	if n != 0 {
		t.Fatal("xoá kế hoạch phải bỏ bài chưa duyệt")
	}
}

func TestContentDailyRun(t *testing.T) {
	e := newContentEnv(t)
	e.photo(color.RGBA{200, 0, 0, 255})
	e.clock = e.clock.Add(-time.Hour) // 5h, giờ tạo là 6h
	e.must("POST", "/plans", contentBody(0, 3, 0, map[string]any{"run_now": false, "active": true}))
	e.drain()
	if len(e.items("review")) != 0 {
		t.Fatal("chưa tới giờ tạo")
	}
	for day := 1; day <= 3; day++ {
		e.clock = e.clock.Add(time.Hour + time.Minute)
		e.drain()
		e.drain()
		want := min(day, 2) * 3 // tồn từ 2 ngày chưa duyệt thì nghỉ
		if got := len(e.items("review")); got != want {
			t.Fatalf("ngày %d: %d bài, muốn %d", day, got, want)
		}
		e.clock = e.clock.Add(23*time.Hour - time.Minute)
	}
	var p models.ContentPlan
	e.db.First(&p)
	if !strings.Contains(p.LastError, "Tạm nghỉ") || p.Running || !p.NextRunAt.After(e.clock) {
		t.Fatalf("kế hoạch: %+v", p)
	}
	loc := loadTZ(autoDefaultTZ)
	for i, it := range e.items("review") {
		if l := it.ScheduledAt.In(loc); l.Hour() < 8 || l.Hour() >= 22 || (i > 0 && it.ScheduledAt.Equal(e.items("review")[i-1].ScheduledAt)) {
			t.Fatalf("giờ đăng: %v", l)
		}
	}
	e.must("POST", "/plans/1/active", map[string]any{"active": false})
	e.db.Exec("DELETE FROM content_items")
	e.clock = e.clock.Add(48 * time.Hour)
	e.drain()
	if len(e.items("review")) != 0 {
		t.Fatal("đã tắt mà vẫn chạy")
	}
	// "Tạo ngay" lúc 22h ra bài cho ngày mai; lượt tự chạy 6h sáng mai chỉ bù cho đủ, không nhân đôi
	n := e.clock.In(loc)
	e.clock = time.Date(n.Year(), n.Month(), n.Day(), 22, 0, 0, 0, loc)
	e.must("POST", "/plans/1/run", nil)
	e.must("POST", "/plans/1/active", map[string]any{"active": true})
	e.drain()
	e.db.Exec("UPDATE content_items SET status = 'approved' WHERE id > (SELECT MIN(id) FROM content_items)")
	e.db.Exec("UPDATE content_items SET status = 'rejected' WHERE id = (SELECT MIN(id) FROM content_items)")
	e.clock = e.clock.Add(8*time.Hour + time.Minute)
	e.drain()
	if len(e.items("review")) != 1 {
		t.Fatalf("chỉ bù 1 bài, được %d", len(e.items("review")))
	}
	e.db.Exec("DELETE FROM content_items")
	e.must("POST", "/plans/1/active", map[string]any{"active": false})

	// Máy chủ tắt giữa lúc chạy: khởi động lại thì chạy lại, quá nhiều lần thì dừng
	e.db.Exec("UPDATE content_plans SET running = true, run_attempts = 1")
	e.c.recover()
	e.drain()
	if len(e.items("review")) != 3 {
		t.Fatal("phải chạy lại lượt dở dang")
	}
	e.db.Exec("UPDATE content_plans SET running = true, run_attempts = 2")
	e.c.recover()
	e.drain()
	if len(e.items("review")) != 3 {
		t.Fatal("phải dừng sau nhiều lần dở dang")
	}
}

func TestContentVideos(t *testing.T) {
	e := newContentEnv(t)
	for i := 0; i < 3; i++ {
		id := e.clip()
		e.db.Model(&models.VideoClip{}).Where("id = ?", id).Update("file_name", fmt.Sprint(i))
	}
	// Kho đoạn có sẵn để không phải gọi AI xem video
	e.must("POST", "/plans", contentBody(0, 0, 2, nil))
	e.drain()
	if n := len(e.items("making")); n != 2 {
		var p models.ContentPlan
		e.db.First(&p)
		t.Fatalf("2 video đang dựng, được %d: %q", n, p.LastError)
	}
	if len(e.sent) != 0 {
		t.Fatal("chưa dựng xong thì chưa báo")
	}
	for e.v.renderNext() {
	}
	e.drain()
	items := e.items("review")
	if len(items) != 2 || len(e.posts()) != 0 || len(e.sent) != 1 {
		t.Fatalf("video chờ duyệt: %d, bài %d, tin %d, lỗi %+v", len(items), len(e.posts()), len(e.sent), e.items("failed"))
	}
	e.must("PUT", fmt.Sprintf("/items/%d", items[0].ID), map[string]any{"caption": "Đã sửa"})
	e.must("POST", "/items/approve", map[string]any{"ids": []uint{items[0].ID}})
	posts := e.posts()
	if len(posts) != 1 || posts[0].MediaType != "video" || posts[0].Content != "Đã sửa" || posts[0].PageIDsJSON != items[0].PageIDsJSON {
		t.Fatalf("bài video: %+v", posts)
	}
	p := e.project(items[1].VideoProjectID)
	e.must("POST", "/items/reject", map[string]any{"ids": []uint{items[1].ID}})
	time.Sleep(200 * time.Millisecond)
	if e.v.fileURL(p.Path, "") != "" || e.v.fileURL(e.project(items[0].VideoProjectID).Path, "") == "" {
		t.Fatal("bỏ bài phải xoá tệp của đúng bài đó")
	}
	// Huỷ duyệt rồi duyệt lại
	e.must("POST", fmt.Sprintf("/items/%d/undo", items[0].ID), nil)
	e.must("POST", "/items/approve", map[string]any{"ids": []uint{items[0].ID}})
	if len(e.posts()) != 1 {
		t.Fatal("duyệt lại phải có đúng 1 bài")
	}
}
