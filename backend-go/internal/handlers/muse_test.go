package handlers

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"fb-multipage-crm/internal/models"
)

func TestMuseContentImage(t *testing.T) {
	var body, path atomic.Value
	var blocked atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.Header.Get("Authorization") != "Bearer m" {
			t.Errorf("khoá: %q", r.Header.Get("Authorization"))
		}
		if strings.Contains(string(b), "muse-image-2.0") {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"no such model","code":"model_not_found"}}`))
			return
		}
		body.Store(string(b))
		path.Store(r.URL.Path)
		if blocked.Load() {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"bị chặn","code":"content_policy_violation"}}`))
			return
		}
		var img bytes.Buffer
		_ = jpeg.Encode(&img, testPhoto(256, 320, color.RGBA{0, 0, 128, 255}), nil)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{"b64_json": base64.StdEncoding.EncodeToString(img.Bytes())}}})
	}))
	defer srv.Close()
	e := newContentEnv(t) // Gemini giả, khoá "k"
	t.Setenv("MUSE_API_KEY", "m")
	t.Setenv("MUSE_API_BASE", srv.URL)
	ctx := t.Context()

	// Tự chọn: Muse trước, không đụng tới Gemini
	if b, err := e.c.makeImage(ctx, "", "a cup", "4:5", nil); err != nil || len(b) == 0 || e.calls.Load() != 0 {
		t.Fatalf("muse: %d %v, gemini %d", len(b), err, e.calls.Load())
	}
	if path.Load() != "/images/generations" || !strings.Contains(body.Load().(string), `"size":"1080x1350"`) || !strings.Contains(body.Load().(string), "muse-image-1.0") {
		t.Fatalf("%v %v", path.Load(), body.Load())
	}
	// Có ảnh sản phẩm: gọi đường sửa ảnh
	if _, err := e.c.makeImage(ctx, engineMuse, "a cup", "1:1", []byte("jpg")); err != nil || path.Load() != "/images/edits" || !strings.Contains(body.Load().(string), `"image_url":"data:image/jpeg;base64,anBn"`) {
		t.Fatalf("%v %v %v", err, path.Load(), body.Load())
	}
	// Muse lỗi: tự chọn thì sang Gemini, chọn đích danh Muse thì báo lỗi
	blocked.Store(true)
	if _, err := e.c.makeImage(ctx, "", "a cup", "1:1", nil); err != nil || e.calls.Load() != 1 {
		t.Fatalf("dự phòng: %v, gemini %d", err, e.calls.Load())
	}
	if _, err := e.c.makeImage(ctx, engineMuse, "a cup", "1:1", nil); err == nil || !strings.Contains(err.Error(), "bị chặn") || e.calls.Load() != 1 {
		t.Fatalf("chọn Muse: %v, gemini %d", err, e.calls.Load())
	}
	// Chọn Gemini nhưng khoá Gemini đã bị gỡ: dùng dịch vụ còn lại
	t.Setenv("GEMINI_IMAGE_API_KEY", "")
	t.Setenv("GEMINI_VIDEO_API_KEY", "")
	if got := contentImageEngines(engineGemini); len(got) != 1 || got[0] != engineMuse {
		t.Fatal(got)
	}
}

func TestMuseVideoAIClip(t *testing.T) {
	e := newVideoEnv(t)
	file := filepath.Join(t.TempDir(), "m.mp4")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc=s=360x640:d=2:r=24", "-f", "lavfi", "-i", "sine=d=2", "-pix_fmt", "yuv420p", "-shortest", file).CombinedOutput(); err != nil {
		t.Skip("cần ffmpeg: ", string(out))
	}
	data, _ := os.ReadFile(file)
	var body atomic.Value
	var creates, polls, downloads atomic.Int32
	var failed atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer m" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/videos":
			b, _ := io.ReadAll(r.Body)
			body.Store(string(b))
			creates.Add(1)
			_, _ = w.Write([]byte(`{"id":"v1","status":"queued"}`))
		case r.URL.Path == "/videos/v1" && failed.Load():
			_, _ = w.Write([]byte(`{"id":"v1","status":"failed","error":{"code":"content_policy_violation","message":"x"}}`))
		case r.URL.Path == "/videos/v1":
			switch polls.Add(1) {
			case 1:
				w.WriteHeader(http.StatusServiceUnavailable) // lỗi tạm thời khi hỏi trạng thái không làm hỏng video
			case 2:
				_, _ = w.Write([]byte(`{"id":"v1","status":"in_progress"}`))
			default:
				_, _ = w.Write([]byte(`{"id":"v1","status":"completed"}`))
			}
		case r.URL.Path == "/videos/v1/content":
			if downloads.Add(1) == 1 {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(data)
		}
	}))
	defer srv.Close()
	t.Setenv("GEMINI_VIDEO_API_KEY", "")
	t.Setenv("MUSE_API_KEY", "m")
	t.Setenv("MUSE_API_BASE", srv.URL)
	e.v.museWait = 5 * time.Millisecond
	wait := func(id int) (c models.VideoClip) {
		t.Helper()
		for i := 0; i < 200; i++ {
			if e.db.First(&c, id); c.ID != 0 && c.Status != "generating" {
				return c
			}
			c = models.VideoClip{}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("AI không xong")
		return
	}
	if code, out := e.call("POST", "/ai-clip", "7", map[string]any{"prompt": "Ly cà phê bốc khói", "seconds": 5, "image": base64.StdEncoding.EncodeToString(textPNG(t, 8, 8))}); code != http.StatusAccepted {
		t.Fatalf("%d %v", code, out)
	}
	if c := wait(1); c.Status != "ready" || c.Width != 360 || !c.HasAudio || creates.Load() != 1 {
		t.Fatalf("%+v, tạo %d lần", c, creates.Load())
	}
	for _, s := range []string{`"muse-video-2.0"`, `"duration":5`, `"ratio":"9:16"`, "@Image1", `"image_url":"data:image/png;base64,`} {
		if !strings.Contains(body.Load().(string), s) {
			t.Fatalf("thiếu %s: %s", s, body.Load())
		}
	}
	failed.Store(true)
	if code, _ := e.call("POST", "/ai-clip", "7", map[string]any{"engine": "muse", "prompt": "Ly cà phê bốc khói"}); code != http.StatusAccepted {
		t.Fatal(code)
	}
	if c := wait(2); c.Status != "failed" || c.Error != errAIVideoPolicy.Error() {
		t.Fatalf("%+v", c)
	}
}
