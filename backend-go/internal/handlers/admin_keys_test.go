package handlers

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"fb-multipage-crm/internal/config"
	"fb-multipage-crm/internal/models"
	"fb-multipage-crm/internal/storage"

	"github.com/gin-gonic/gin"
)

type tripFunc func(*http.Request) (*http.Response, error)

func (f tripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAdminKeys(t *testing.T) {
	e := newVideoEnv(t)
	_ = e.db.AutoMigrate(&models.SystemSecret{})
	e.db.Exec("TRUNCATE system_secrets")
	t.Cleanup(func() { savedKeys.Store(nil) })
	for _, k := range []string{"MUSE_API_KEY", "GEMINI_VIDEO_API_KEY", "GEMINI_IMAGE_API_KEY", "R2_ACCOUNT_ID", "R2_ACCESS_KEY_ID", "R2_SECRET_ACCESS_KEY"} {
		t.Setenv(k, "")
	}

	var mu sync.Mutex
	files := map[string][]byte{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { // R2 giả + Muse giả
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.URL.Path == "/models":
			if r.Header.Get("Authorization") != "Bearer muse-key-good-1234" {
				w.WriteHeader(http.StatusUnauthorized)
			}
		case !strings.HasPrefix(r.URL.Path, "/shop-media/"):
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("<Code>NoSuchBucket</Code>"))
		case !strings.Contains(r.Header.Get("Authorization"), "Credential=access-key-1234/"):
			w.WriteHeader(http.StatusForbidden)
		case r.Method == http.MethodPut:
			files[strings.TrimPrefix(r.URL.Path, "/shop-media")], _ = io.ReadAll(r.Body)
		case r.Method == http.MethodDelete:
			delete(files, strings.TrimPrefix(r.URL.Path, "/shop-media"))
		}
	}))
	defer srv.Close()
	t.Setenv("MUSE_API_BASE", srv.URL)

	live := storage.NewLive(nil)
	setup := func() *KeysHandler {
		h := NewKeysHandler(e.db, &config.Config{JWTSecret: "s"}, live)
		h.r2Endpoint, h.wait = func(string) string { return srv.URL }, time.Millisecond
		h.public = &http.Client{Transport: tripFunc(func(r *http.Request) (*http.Response, error) {
			mu.Lock()
			defer mu.Unlock()
			b, ok := files[r.URL.Path]
			code := http.StatusOK
			if !ok || r.URL.Host != "pub-1.r2.dev" {
				code = http.StatusNotFound
			}
			return &http.Response{StatusCode: code, Body: io.NopCloser(bytes.NewReader(b)), Header: http.Header{}}, nil
		})}
		return h
	}
	h := setup()
	r := gin.New()
	r.GET("/keys", func(c *gin.Context) { h.List(c) })
	r.PUT("/keys/:group", func(c *gin.Context) { h.Save(c) })
	r.DELETE("/keys/:group", func(c *gin.Context) { h.Remove(c) })
	call := func(m, p string, v map[string]string) (int, string) {
		b, _ := json.Marshal(map[string]any{"values": v})
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(m, "/keys"+p, bytes.NewReader(b)))
		return w.Code, w.Body.String()
	}

	// Khoá sai không được lưu; khoá đúng dùng được ngay, chỉ hiện 4 ký tự cuối và nằm mã hoá trong database
	if code, _ := call("PUT", "/muse", map[string]string{"MUSE_API_KEY": "muse-key-wrong"}); code != 400 || museKey() != "" {
		t.Fatal("khoá sai vẫn lưu")
	}
	t.Setenv("MUSE_API_KEY", "from-env")
	if code, out := call("PUT", "/muse", map[string]string{"MUSE_API_KEY": " muse-key-good-1234 "}); code != 200 || museKey() != "muse-key-good-1234" {
		t.Fatal(code, out)
	}
	_, list := call("GET", "", nil)
	var row models.SystemSecret
	e.db.First(&row, "name = ?", "MUSE_API_KEY")
	if strings.Contains(list, "good") || !strings.Contains(list, "••••1234") || row.Enc == "" || strings.Contains(row.Enc, "good") {
		t.Fatalf("lộ khoá: %s / %s", list, row.Enc)
	}

	r2 := map[string]string{"R2_ACCOUNT_ID": strings.Repeat("a1", 16), "R2_BUCKET": "shop-media", "R2_PUBLIC_URL": "https://pub-1.r2.dev/", "R2_ACCESS_KEY_ID": "access-key-1234", "R2_SECRET_ACCESS_KEY": "secret-key-1234"}
	with := func(k, v string) map[string]string {
		m := map[string]string{}
		for a, b := range r2 {
			m[a] = b
		}
		m[k] = v
		return m
	}
	for want, v := range map[string]map[string]string{
		"32 ký tự":          with("R2_ACCOUNT_ID", "abc"),
		"Không tìm thấy":    with("R2_BUCKET", "khac-media"),
		"từ chối khoá":      with("R2_ACCESS_KEY_ID", "access-key-9999"),
		"không mở được":     with("R2_PUBLIC_URL", "https://pub-2.r2.dev"),
		"địa chỉ API":       with("R2_PUBLIC_URL", "https://x.r2.cloudflarestorage.com"),
		"Địa chỉ công khai": with("R2_PUBLIC_URL", "https://localhost"),
		"điền đủ":           with("R2_SECRET_ACCESS_KEY", ""),
	} {
		if code, out := call("PUT", "/r2", v); code != 400 || !strings.Contains(out, want) || live.Get() != nil {
			t.Fatalf("%s: %d %s", want, code, out)
		}
	}
	if code, out := call("PUT", "/r2", r2); code != 200 || live.Get() == nil || live.Get().PublicBase != "https://pub-1.r2.dev" || len(files) != 0 {
		t.Fatalf("%d %s, còn %d tệp thử", code, out, len(files))
	}
	// Sửa mà để trống khoá bí mật thì giữ khoá cũ
	if code, out := call("PUT", "/r2", with("R2_SECRET_ACCESS_KEY", "")); code != 200 || storedKey("R2_SECRET_ACCESS_KEY") != "secret-key-1234" {
		t.Fatal(code, out)
	}
	// Khởi động lại: đọc lại từ database
	savedKeys.Store(nil)
	live = storage.NewLive(nil)
	h = setup()
	if live.Get() == nil || museKey() != "muse-key-good-1234" {
		t.Fatal("mất khoá sau khi khởi động lại")
	}
	// Gỡ: quay về biến môi trường
	for _, g := range []string{"/muse", "/r2"} {
		if code, _ := call("DELETE", g, nil); code != 200 {
			t.Fatal(g)
		}
	}
	if museKey() != "from-env" || live.Get() != nil {
		t.Fatal("gỡ khoá")
	}
}
