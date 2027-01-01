package handlers

// Test "Tạo video": tải tệp lên, dựng bằng ffmpeg thật, tự đưa vào lịch đăng, cảnh AI (Gemini giả), quyền theo khách.
//   TEST_DATABASE_URL=... go test ./internal/handlers -run 'Video(Studio|Render|Speech|AI)' -p 1 -v   (cần ffmpeg + ffprobe)

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fb-multipage-crm/internal/models"

	"github.com/gin-gonic/gin"
)

func needFFmpeg(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("cần ffmpeg")
	}
}

// makeClip tạo video mẫu; audio là biểu thức lavfi, rỗng = không có tiếng
func makeClip(t *testing.T, path, size string, sec float64, audio string) {
	t.Helper()
	args := []string{"-f", "lavfi", "-i", fmt.Sprintf("testsrc2=s=%s:r=25:d=%.2f", size, sec)}
	if audio != "" {
		args = append(args, "-f", "lavfi", "-i", audio, "-shortest")
	}
	args = append(args, "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", path)
	if _, err := runFFmpeg(context.Background(), args...); err != nil {
		t.Fatal(err)
	}
}

func textPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h/4; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.NRGBA{255, 0, 0, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestVideoSpeechSpans(t *testing.T) {
	log := "silence_start: 2\n silence_end: 4 | silence_duration: 2\n silence_start: 8.5\n"
	got := speechSpans(log, 10, 1)
	want := []span{{0, 65}, {116, 260}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("khoảng giữ lại: %v, muốn %v", got, want)
	}
	// im lặng cả đoạn: giữ nguyên thay vì xoá sạch
	if got := speechSpans("silence_start: 0\n", 10, 1); fmt.Sprint(got) != fmt.Sprint([]span{{0, 300}}) {
		t.Fatalf("im lặng hết: %v", got)
	}
	if got := speechSpans("", 10, 2); fmt.Sprint(got) != fmt.Sprint([]span{{0, 150}}) {
		t.Fatalf("tốc độ 2x: %v", got)
	}
}

func TestVideoRenderPipeline(t *testing.T) {
	needFFmpeg(t)
	dir := t.TempDir()
	a, b, m := filepath.Join(dir, "a.mp4"), filepath.Join(dir, "b.mp4"), filepath.Join(dir, "m.mp3")
	// a: ngang, tiếng kêu 0–1,5s và 3–4,5s, giữa im lặng; b: dọc, không có tiếng
	makeClip(t, a, "640x360", 4.5, "aevalsrc='if(between(t,1.5,3),0,0.5*sin(880*PI*t))':d=4.5:s=48000")
	makeClip(t, b, "360x640", 3, "")
	if _, err := runFFmpeg(context.Background(), "-f", "lavfi", "-i", "sine=f=220:d=2", m); err != nil {
		t.Fatal(err)
	}
	overlay := filepath.Join(dir, "o.png")
	_ = os.WriteFile(overlay, textPNG(t, 720, 1280), 0o644)
	run := func(j renderJob) mediaInfo {
		t.Helper()
		j.W, j.H, j.Dir, j.Out = 720, 1280, t.TempDir(), filepath.Join(t.TempDir(), "out.mp4")
		dur, err := j.render(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		info, err := probeMedia(context.Background(), j.Out)
		if err != nil || info.Width != 720 || info.Height != 1280 || !info.HasAudio || !validVideoFile(j.Out) {
			t.Fatalf("thành phẩm: %+v %v", info, err)
		}
		if math.Abs(info.Duration-dur) > 0.08 {
			t.Fatalf("thời lượng tệp %.3f khác thời lượng tính %.3f", info.Duration, dur)
		}
		// hình và tiếng phải dài bằng nhau
		out, _ := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=duration", "-of", "csv=p=0", j.Out).Output()
		var v, au float64
		fmt.Sscanf(strings.TrimSpace(string(out)), "%f\n%f", &v, &au)
		if math.Abs(v-au) > 0.06 {
			t.Fatalf("hình %.3fs, tiếng %.3fs", v, au)
		}
		return info
	}
	clips := []renderClip{{Path: a, End: 4.5, Speed: 1, HasAudio: true, Overlay: overlay}, {Path: b, Start: 0.5, End: 2.5, Speed: 2}}
	run(renderJob{Clips: clips, Music: m, MusicVolume: 0.2, Narration: m, NarrationVolume: 0.6})
	full := run(renderJob{Clips: clips, Blur: true, Fade: true, Enhance: true, Loudness: true, Music: m, MusicVolume: 0.3})
	if math.Abs(full.Duration-5.5) > 0.1 {
		t.Fatalf("4,5s + 2s ở 2x = 5,5s, được %.2f", full.Duration)
	}
	cut := run(renderJob{Clips: clips, CutSilence: true})
	if math.Abs(cut.Duration-4.3) > 0.12 { // bỏ 1,5s im lặng, chừa 0,15s mỗi bên
		t.Fatalf("bỏ khoảng lặng: %.2f", cut.Duration)
	}
	if got := run(renderJob{Clips: clips[1:], Loudness: true}); math.Abs(got.Duration-1) > 0.08 {
		t.Fatalf("đoạn không tiếng: %.2f", got.Duration)
	}
	// Cân âm lượng, không nhạc nền: từng hỏng hoàn toàn trên ffmpeg 5.1 của Render
	run(renderJob{Clips: clips, Loudness: true})
	// Video rất ngắn mà phần tiếng im lặng: loudnorm từng trả ra số hỏng làm bộ nén âm thanh dừng
	quiet := filepath.Join(dir, "q.mp4")
	makeClip(t, quiet, "360x640", 2, "anullsrc=d=2")
	run(renderJob{Clips: []renderClip{{Path: quiet, End: 1.5, Speed: 1, HasAudio: true}}, Loudness: true})
}

func TestVideoRenderRejectsPlaylists(t *testing.T) {
	needFFmpeg(t)
	dir := t.TempDir()
	makeClip(t, filepath.Join(dir, "secret.mp4"), "320x240", 1, "")
	p := filepath.Join(dir, "x.mp4")
	_ = os.WriteFile(p, []byte("ffconcat version 1.0\nfile 'secret.mp4'\n"), 0o644)
	if _, err := probeMedia(context.Background(), p); err == nil {
		t.Fatal("danh sách phát phải bị từ chối")
	}
}

// ---------------------------------------------------------------- API

type videoEnv struct {
	*productEnv
	v *VideoHandler
	t *testing.T
}

func newVideoEnv(t *testing.T) *videoEnv {
	t.Helper()
	needFFmpeg(t)
	e := &videoEnv{productEnv: newProductEnv(t), t: t}
	cwd, _ := os.Getwd()
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(cwd) })
	_ = e.db.AutoMigrate(&models.FacebookPage{})
	e.v = &VideoHandler{DB: e.db}
	e.v.init()
	e.db.Exec("TRUNCATE video_clips, video_projects, video_batches, facebook_pages, scheduled_posts RESTART IDENTITY CASCADE")
	for _, p := range []string{"p1", "p2"} {
		e.db.Create(&models.FacebookPage{WorkspaceID: 7, PageID: p, Name: "Page " + p, EncryptedPageToken: "x", IsConnected: true})
	}
	e.db.Create(&models.FacebookPage{WorkspaceID: 8, PageID: "other", Name: "Của khách khác", EncryptedPageToken: "x", IsConnected: true})
	g := e.r.Group("/v", func(c *gin.Context) {
		id := int64(7)
		if c.GetHeader("X-U") == "8" {
			id = 8
		}
		c.Set("user_id", id)
	})
	g.GET("", e.v.List)
	g.POST("/clips", e.v.Upload)
	g.DELETE("/clips/:id", e.v.DeleteClip)
	g.POST("/ai-clip", e.v.GenerateClip)
	g.POST("/voice", e.v.StudioVoice)
	g.POST("/ai-edit", e.v.StartPlan)
	g.GET("/ai-edit/:pid", e.v.GetPlan)
	g.POST("/batches", e.v.CreateBatch)
	g.GET("/batches/:id", e.v.GetBatch)
	g.DELETE("/batches/:id", e.v.DeleteBatch)
	g.POST("/projects", e.v.CreateProject)
	g.POST("/projects/:id/retry", e.v.RetryProject)
	g.POST("/projects/:id/publish", e.v.PublishProject)
	g.DELETE("/projects/:id", e.v.DeleteProject)
	return e
}

func (e *videoEnv) call(method, path, user string, body any) (int, map[string]any) {
	e.t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(method, "/v"+path, bytes.NewReader(b))
	req.Header.Set("X-U", user)
	rec := httptest.NewRecorder()
	e.r.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (e *videoEnv) upload(kind, name string, data []byte) (int, map[string]any) {
	e.t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	f, _ := w.CreateFormFile("file", name)
	_, _ = f.Write(data)
	_ = w.Close()
	req := httptest.NewRequest(http.MethodPost, "/v/clips?kind="+kind, &b)
	req.Header.Set("Content-Type", w.FormDataContentType())
	rec := httptest.NewRecorder()
	e.r.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (e *videoEnv) clip() uint {
	e.t.Helper()
	p := filepath.Join(e.t.TempDir(), "c.mp4")
	makeClip(e.t, p, "320x240", 2, "sine=f=440:d=2")
	data, _ := os.ReadFile(p)
	code, out := e.upload("upload", "c.mp4", data)
	if code != http.StatusCreated {
		e.t.Fatalf("tải lên: %d %v", code, out)
	}
	return uint(out["clip"].(map[string]any)["id"].(float64))
}

func specFor(id uint) map[string]any {
	return map[string]any{"ratio": "9:16", "music_volume": 20, "clips": []any{map[string]any{"clip_id": id, "start": 0.5, "end": 1.5, "text": "Xin chào"}}}
}

func (e *videoEnv) project(id uint) models.VideoProject {
	var p models.VideoProject
	e.db.First(&p, id)
	return p
}

func TestVideoStudioRenderThenAutoPost(t *testing.T) {
	e := newVideoEnv(t)
	id := e.clip()
	at := time.Now().Add(2 * time.Hour).UTC().Truncate(time.Second)
	body := map[string]any{"title": "Video thử", "spec": specFor(id), "caption": "Chú thích", "post_mode": "schedule", "page_ids": []string{"p2", "p1"},
		"scheduled_at": at.Format(time.RFC3339), "overlays": map[string]string{"0": base64.StdEncoding.EncodeToString(textPNG(t, 720, 1280))}}
	if code, out := e.call("POST", "/projects", "7", body); code != http.StatusCreated {
		t.Fatalf("tạo: %d %v", code, out)
	}
	if code, _ := e.call("DELETE", fmt.Sprintf("/clips/%d", id), "7", nil); code != http.StatusBadRequest {
		t.Fatalf("không được xoá tệp đang chờ dựng: %d", code)
	}
	if !e.v.renderNext() || e.v.renderNext() {
		t.Fatal("phải dựng đúng một video")
	}
	p := e.project(1)
	if p.Status != "ready" || p.DurationMs != 1000 || p.ScheduledPostID == 0 {
		t.Fatalf("sau khi dựng: %+v", p)
	}
	var post models.ScheduledPost
	e.db.First(&post, p.ScheduledPostID)
	if post.MediaType != "video" || post.MediaURL != "/"+p.Path || post.Content != "Chú thích" || post.Status != "pending" || !post.ScheduledAt.Equal(at) || post.WorkspaceID != 7 {
		t.Fatalf("bài đăng: %+v", post)
	}

	// Dựng lại: bài đang chờ trỏ sang tệp mới, không sinh bài thứ hai, tệp cũ bị xoá
	if code, out := e.call("POST", "/projects/1/retry", "7", nil); code != http.StatusOK {
		t.Fatalf("dựng lại: %v", out)
	}
	e.v.renderNext()
	p2 := e.project(1)
	e.db.First(&post, p.ScheduledPostID)
	var n int64
	e.db.Model(&models.ScheduledPost{}).Count(&n)
	if n != 1 || p2.Path == p.Path || post.MediaURL != "/"+p2.Path {
		t.Fatalf("dựng lại: %d bài, %s → %s, bài trỏ %s", n, p.Path, p2.Path, post.MediaURL)
	}
	if _, err := os.Stat(p.Path); err == nil {
		t.Fatal("tệp cũ phải bị xoá")
	}
	if code, _ := e.call("POST", "/projects/1/publish", "7", map[string]any{"post_mode": "now", "page_ids": []string{"p1"}}); code != http.StatusBadRequest {
		t.Fatalf("đang có trong lịch thì không đăng trùng: %d", code)
	}
	// Xoá video gỡ luôn bài chưa đăng
	if code, _ := e.call("DELETE", "/projects/1", "7", nil); code != http.StatusOK {
		t.Fatal("xoá video")
	}
	e.db.Model(&models.ScheduledPost{}).Count(&n)
	if n != 0 {
		t.Fatal("bài chưa đăng phải bị gỡ")
	}
}

func TestVideoStudioValidationAndTenancy(t *testing.T) {
	e := newVideoEnv(t)
	id := e.clip()
	if code, _ := e.upload("upload", "x.mp4", []byte("<html>không phải video</html>")); code != http.StatusBadRequest {
		t.Fatalf("tệp giả: %d", code)
	}
	if code, _ := e.upload("upload", "x.mp4", fakeMP4()); code != http.StatusBadRequest {
		t.Fatalf("mp4 hỏng: %d", code)
	}
	bad := func(user string, change func(b, s map[string]any)) {
		t.Helper()
		s := specFor(id)
		b := map[string]any{"spec": s}
		change(b, s)
		if code, out := e.call("POST", "/projects", user, b); code != http.StatusBadRequest {
			t.Fatalf("phải bị từ chối: %d %v", code, out)
		}
	}
	bad("8", func(b, s map[string]any) {}) // tệp của khách khác
	bad("7", func(b, s map[string]any) { s["ratio"] = "3:2" })
	bad("7", func(b, s map[string]any) { s["clips"] = []any{} })
	bad("7", func(b, s map[string]any) { s["music_id"] = id })
	bad("7", func(b, s map[string]any) { s["clips"].([]any)[0].(map[string]any)["speed"] = 9 })
	bad("7", func(b, s map[string]any) { b["post_mode"], b["page_ids"] = "now", []string{"other"} })
	bad("7", func(b, s map[string]any) { b["post_mode"], b["page_ids"] = "now", []string{} })
	bad("7", func(b, s map[string]any) {
		b["post_mode"], b["page_ids"], b["scheduled_at"] = "schedule", []string{"p1"}, "2020-01-01T00:00:00Z"
	})
	bad("7", func(b, s map[string]any) {
		b["overlays"] = map[string]string{"0": base64.StdEncoding.EncodeToString(textPNG(t, 10, 10))}
	})

	if code, _ := e.call("POST", "/projects", "7", map[string]any{"spec": specFor(id)}); code != http.StatusCreated {
		t.Fatal("tạo hợp lệ")
	}
	for _, c := range [][2]string{{"POST", "/projects/1/retry"}, {"POST", "/projects/1/publish"}, {"DELETE", "/projects/1"}, {"DELETE", fmt.Sprintf("/clips/%d", id)}} {
		if code, _ := e.call(c[0], c[1], "8", map[string]any{"post_mode": "now"}); code != http.StatusNotFound {
			t.Fatalf("khách khác gọi %v: %d", c, code)
		}
	}
	if _, out := e.call("GET", "", "8", nil); len(out["clips"].([]any)) != 0 || len(out["projects"].([]any)) != 0 {
		t.Fatal("khách khác không được thấy dữ liệu")
	}
	// Không chọn đăng: dựng xong không có bài nào; sau đó đăng ngay bằng nút Đăng
	e.v.renderNext()
	var n int64
	if e.db.Model(&models.ScheduledPost{}).Count(&n); n != 0 {
		t.Fatal("không được tự đăng khi khách không chọn")
	}
	if code, out := e.call("POST", "/projects/1/publish", "7", map[string]any{"post_mode": "now", "page_ids": []string{"p1"}, "caption": "Hay"}); code != http.StatusOK {
		t.Fatalf("đăng: %v", out)
	}
	// Tệp nguồn mất (máy chủ deploy lại): báo lỗi rõ ràng; dựng làm sập máy chủ 2 lần thì dừng
	e.db.Exec("UPDATE scheduled_posts SET status = 'published'")
	_ = os.RemoveAll(videoDir)
	e.call("POST", "/projects/1/retry", "7", nil)
	e.v.renderNext()
	if p := e.project(1); p.Status != "failed" || !strings.Contains(p.Error, "không còn trên máy chủ") {
		t.Fatalf("tệp mất: %+v", p)
	}
	e.db.Exec("UPDATE video_projects SET status = 'queued', attempts = 2")
	e.v.renderNext()
	if p := e.project(1); p.Status != "failed" || !strings.Contains(p.Error, "bộ nhớ") {
		t.Fatalf("lặp sập: %+v", p)
	}
}

func TestVideoAIClip(t *testing.T) {
	e := newVideoEnv(t)
	if code, _ := e.call("POST", "/ai-clip", "7", map[string]any{"prompt": "Ly cà phê bốc khói"}); code != http.StatusServiceUnavailable {
		t.Fatalf("chưa có khoá: %d", code)
	}
	p := filepath.Join(t.TempDir(), "ai.mp4")
	makeClip(t, p, "360x640", 2, "sine=d=2")
	data, _ := os.ReadFile(p)
	var bodies []string
	mode, tries := "uri", 0
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "K" {
			http.Error(w, "no key", http.StatusForbidden)
			return
		}
		switch {
		case r.Method == http.MethodPost:
			b, _ := io.ReadAll(r.Body)
			bodies = append(bodies, string(b))
			switch {
			case strings.Contains(string(b), "omni-1.2"):
				http.Error(w, `{"error":{"message":"model not found"}}`, http.StatusNotFound)
			case mode == "blocked":
				_, _ = w.Write([]byte(`{"id":"i1","status":"completed","steps":[]}`))
			case mode == "evil":
				_, _ = w.Write([]byte(`{"status":"completed","output_video":{"uri":"http://evil.example/files/a:download"}}`))
			default:
				_, _ = w.Write([]byte(`{"id":"i1","status":"in_progress"}`))
			}
		case strings.HasSuffix(r.URL.Path, "/interactions/i1"):
			fmt.Fprintf(w, `{"id":"i1","status":"completed","steps":[{"type":"thought","content":"x"},{"type":"model_output","content":[{"type":"video","uri":"%s/files/a:download?alt=media"}]}]}`, srv.URL)
		case strings.HasSuffix(r.URL.Path, "/files/a:download"):
			if tries++; tries < 3 {
				http.Error(w, "processing", http.StatusBadRequest)
				return
			}
			_, _ = w.Write(data)
		}
	}))
	defer srv.Close()
	t.Setenv("GEMINI_VIDEO_API_KEY", "K")
	t.Setenv("AI_VIDEO_DAILY_LIMIT", "1")
	e.v.aiBase, e.v.aiWait = srv.URL, 5*time.Millisecond
	wait := func(id int) models.VideoClip {
		t.Helper()
		for i := 0; i < 200; i++ {
			var c models.VideoClip
			if e.db.First(&c, id); c.Status != "generating" && c.ID != 0 {
				return c
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("AI không xong")
		return models.VideoClip{}
	}
	// Lỗi không tính vào giới hạn; khoá không bao giờ gửi tới máy chủ lạ
	for i, m := range []string{"blocked", "evil"} {
		mode = m
		if code, out := e.call("POST", "/ai-clip", "7", map[string]any{"prompt": "Ly cà phê bốc khói"}); code != http.StatusAccepted {
			t.Fatalf("%s: %d %v", m, code, out)
		}
		if c := wait(i + 1); c.Status != "failed" || c.Error == "" {
			t.Fatalf("%s: %+v", m, c)
		}
	}
	mode = "uri"
	if code, _ := e.call("POST", "/ai-clip", "7", map[string]any{"prompt": "Ly cà phê bốc khói", "seconds": 5, "image": base64.StdEncoding.EncodeToString(textPNG(t, 8, 8))}); code != http.StatusAccepted {
		t.Fatal("tạo cảnh")
	}
	c := wait(3)
	if c.Status != "ready" || c.Width != 360 || c.Height != 640 || c.DurationMs < 1900 || !c.HasAudio {
		t.Fatalf("cảnh AI: %+v", c)
	}
	last := bodies[len(bodies)-1]
	for _, s := range []string{`"gemini-omni-1.1-flash"`, `"aspect_ratio":"9:16"`, `"image/png"`, "about 5 seconds"} {
		if !strings.Contains(last, s) {
			t.Fatalf("yêu cầu thiếu %s: %s", s, last)
		}
	}
	// Xoá cảnh không trả lại lượt
	if code, _ := e.call("DELETE", "/clips/3", "7", nil); code != http.StatusOK {
		t.Fatal("xoá cảnh")
	}
	if code, _ := e.call("POST", "/ai-clip", "7", map[string]any{"prompt": "Ly cà phê bốc khói"}); code != http.StatusTooManyRequests {
		t.Fatalf("hết lượt: %d", code)
	}
}

func TestVideoPlanClean(t *testing.T) {
	src := []planSource{
		{clip: models.VideoClip{ID: 11, HasAudio: true}, dur: 20, quiet: [][2]float64{{4, 5}, {9, 10}}},
		{clip: models.VideoClip{ID: 12}, dur: 5},
	}
	seg := func(v, a, b float64) any { return map[string]any{"video": v, "start": a, "end": b, "text": "Chữ"} }
	got := cleanPlan([]any{
		seg(1, 5.3, 8.6),                    // dời về ngay trước / sau câu nói
		seg(9, 0, 3),                        // video không tồn tại
		seg(2, 3, 99),                       // quá cuối video
		seg(1, 6, 9),                        // trùng khúc đã lấy
		seg(2, 4, 1),                        // ngược
		"rác", map[string]any{"video": 1.0}, // thiếu dữ liệu
	}, src, 39, videoMaxParts)
	if len(got) != 2 || got[0].ClipID != 11 || got[0].Start != 4.85 || got[0].End != 9.2 || got[1].ClipID != 12 || got[1].Start != 3 || got[1].End != 5 {
		t.Fatalf("kịch bản: %+v", got)
	}
	// tổng không vượt 1,3 lần độ dài yêu cầu
	total := 0.0
	for _, p := range cleanPlan([]any{seg(1, 10, 20), seg(1, 0, 4), seg(2, 0, 5)}, src, 13, videoMaxParts) {
		total += p.End - p.Start
	}
	if total > 13.01 || total < 10 {
		t.Fatalf("tổng %.2f", total)
	}
}

func TestVideoAIAutoEdit(t *testing.T) {
	e := newVideoEnv(t)
	id := e.clip()
	id2 := e.clip()
	var bodies []string
	transcript := false
	mode := "noaudio"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		if mode == "down" || (mode == "noaudio" && strings.Contains(string(b), "input_audio")) {
			http.Error(w, `{"error":{"message":"unsupported"}}`, http.StatusBadRequest)
			return
		}
		reply, _ := json.Marshal(`{"title":"Tên","caption":"Chú thích","summary":"Mở bằng cảnh đẹp","cut_silence":true,"clips":[{"video":2,"start":0.5,"end":1.9,"text":"Xem ngay"},{"video":1,"start":0,"end":1.5}]}`)
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%s}}]}`, reply)
	}))
	defer srv.Close()
	t.Setenv("AI_BASE_URL", srv.URL)
	t.Setenv("AI_API_KEY", "k")
	t.Setenv("AI_MODEL", "m")
	e.v.AI = &AIHandler{HTTPClient: &http.Client{}}
	run := func(ids ...uint) map[string]any {
		t.Helper()
		code, out := e.call("POST", "/ai-edit", "7", map[string]any{"clip_ids": ids, "seconds": 15, "brief": "Áo khoác", "transcript": transcript})
		if code != http.StatusAccepted {
			t.Fatalf("bắt đầu: %d %v", code, out)
		}
		pid := out["plan"].(map[string]any)["id"].(string)
		if code, _ := e.call("GET", "/ai-edit/"+pid, "8", nil); code != http.StatusNotFound {
			t.Fatal("khách khác không được xem")
		}
		for i := 0; i < 300; i++ {
			_, out = e.call("GET", "/ai-edit/"+pid, "7", nil)
			if p := out["plan"].(map[string]any); p["status"] != "working" {
				return p
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("không xong")
		return nil
	}
	p := run(id, id2)
	clips := p["clips"].([]any)
	if p["status"] != "ready" || p["note"] != "" || p["summary"] != "Mở bằng cảnh đẹp" || p["cut_silence"] != true || len(clips) != 2 || uint(clips[0].(map[string]any)["clip_id"].(float64)) != id2 {
		t.Fatalf("kết quả: %v", p)
	}
	if len(bodies) != 2 || !strings.Contains(bodies[0], "input_audio") || strings.Contains(bodies[1], "input_audio") || !strings.Contains(bodies[1], "data:image/jpeg;base64,") || !strings.Contains(bodies[1], "Áo khoác") {
		t.Fatalf("phải gửi hình + tiếng, model không nghe được thì gửi lại chỉ hình (%d lần gọi)", len(bodies))
	}
	// Bản nháp phải dựng được ngay
	if code, out := e.call("POST", "/projects", "7", map[string]any{"spec": map[string]any{"ratio": "9:16", "clips": clips, "cut_silence": true}}); code != http.StatusCreated {
		t.Fatalf("dựng từ bản nháp: %v", out)
	}
	e.v.renderNext()
	if pr := e.project(1); pr.Status != "ready" {
		t.Fatalf("dựng: %+v", pr)
	}
	transcript = true
	if p := run(id, id2); p["clips"].([]any)[0].(map[string]any)["text"] != "" || p["note"] == "" {
		t.Fatal("cannot invent speech without audio", p)
	}
	mode = "audio"
	if p := run(id, id2); p["clips"].([]any)[0].(map[string]any)["text"] != "Xem ngay" || p["cut_silence"] != false {
		t.Fatal("expected subtitles", p)
	}
	mode = "down"
	if p := run(id); p["status"] != "ready" || p["note"] == "" || len(p["clips"].([]any)) != 1 {
		t.Fatalf("AI hỏng vẫn phải có bản cắt đơn giản: %v", p)
	}
	if code, _ := e.call("POST", "/ai-edit", "8", map[string]any{"clip_ids": []uint{id}}); code != http.StatusBadRequest {
		t.Fatal("không dùng được video của khách khác")
	}
}

func TestVideoStudioNarration(t *testing.T) {
	e := newVideoEnv(t)
	id := e.clip()
	m := filepath.Join(t.TempDir(), "test.mp3")
	if _, err := runFFmpeg(context.Background(), "-f", "lavfi", "-i", "sine=f=400:d=0.5", m); err != nil {
		t.Fatal(err)
	}
	audio, err := os.ReadFile(m)
	if err != nil {
		t.Fatal(err)
	}
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/audio/speech") {
			w.WriteHeader(404)
			return
		}
		calls++
		w.Write(audio)
	}))
	defer srv.Close()
	t.Setenv("AI_BASE_URL", srv.URL)
	t.Setenv("AI_API_KEY", "mock")
	t.Setenv("AI_MODEL", "mock")
	t.Setenv("PAGEPILOT_BUSINESS_TTS_MODEL", "mock")
	t.Setenv("PAGEPILOT_BUSINESS_TTS_VOICE", "mock")
	e.v.AI = &AIHandler{HTTPClient: &http.Client{}}
	if code, _ := e.call("POST", "/voice", "7", map[string]string{"script": strings.Repeat("a", 601)}); code != 400 {
		t.Fatal(code)
	}
	code, res := e.call("POST", "/voice", "7", map[string]string{"script": "Kiểm tra giọng đọc"})
	if code != 201 {
		t.Fatal(code, res)
	}
	voice := uint(res["clip"].(map[string]any)["id"].(float64))
	spec := videoSpec{Ratio: "9:16", Clips: []videoPart{{ClipID: id, End: 1, Speed: 1, Style: "box"}}, VoiceID: voice, VoiceVolume: 70}
	if err := e.v.checkSpec(&spec, 7); err != "" {
		t.Fatal(err)
	}
	if code, out := e.call("POST", "/projects", "7", map[string]any{"spec": spec, "post_mode": "none"}); code != 201 {
		t.Fatal(code, out)
	}
	if code, _ := e.call("DELETE", fmt.Sprintf("/clips/%d", voice), "7", nil); code != 400 {
		t.Fatal(code)
	}
	if !e.v.renderNext() || e.project(1).Status != "ready" {
		t.Fatal("render", e.project(1).Error)
	}
	t.Setenv("PAGEPILOT_OMNIVOICE_URL", srv.URL)
	t.Setenv("PAGEPILOT_OMNIVOICE_TOKEN", strings.Repeat("x", 40))
	if code, _ := e.call("POST", "/voice", "7", map[string]string{"script": "Xin chào", "voice": "omni-male", "language": "vi"}); code != 201 {
		t.Fatal("omni studio", code)
	}
	if code, _ := e.call("POST", "/voice", "7", map[string]string{"script": "Xin chào", "voice": "omni-male", "language": "bad"}); code != 400 {
		t.Fatal(code)
	}
	if calls != 2 {
		t.Fatal("unexpected speech request count", calls)
	}
	if err := e.db.Model(&models.VideoClip{}).Where("id=?", voice).Update("workspace_id", 8).Error; err != nil {
		t.Fatal(err)
	}
	if e.v.checkSpec(&spec, 7) == "" {
		t.Fatal("cross-workspace voice accepted")
	}
}

func TestVideoStudioVariants(t *testing.T) {
	e := newVideoEnv(t)
	id := e.clip()
	for i, ratio := range []string{"9:16", "4:5", "1:1", "16:9"} {
		size := videoRatios[ratio]
		spec := videoSpec{Ratio: ratio, Clips: []videoPart{
			{ClipID: id, Start: 0, End: 1, Speed: 2, Style: "gold", Text: "Demo"},
			{ClipID: id, Start: 1, End: 1.5, Speed: 1, Mute: true},
		}}
		overlay := base64.StdEncoding.EncodeToString(textPNG(t, size[0], size[1]))
		code, out := e.call("POST", "/projects", "7", map[string]any{"post_mode": "none", "spec": spec, "overlays": map[string]string{"0": overlay}})
		if code != 201 || !e.v.renderNext() {
			t.Fatal(ratio, code, out)
		}
		p := e.project(uint(i + 1))
		info, err := probeMedia(context.Background(), p.Path)
		if err != nil || p.Status != "ready" || p.ScheduledPostID != 0 || info.Width != size[0] || info.Height != size[1] || math.Abs(info.Duration-1) > .08 {
			t.Fatal(ratio, err, p.Error, info)
		}
		if e.v.projectOut(p).Spec.Clips[0].Style != "gold" {
			t.Fatal("style lost")
		}
	}
}
