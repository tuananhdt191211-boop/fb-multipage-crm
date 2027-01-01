package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestAIProviderOf(t *testing.T) {
	cases := map[string]string{
		"https://generativelanguage.googleapis.com/v1beta/openai": "gemini",
		"https://api.groq.com/openai/v1":                          "groq",
		"https://API.OpenAI.com/v1":                               "openai",
		"https://openrouter.ai/api/v1":                            "custom",
		"http://localhost:11434/v1":                               "custom",
		"":                                                        "custom",
	}
	for in, want := range cases {
		if got := aiProviderOf(in); got != want {
			t.Errorf("aiProviderOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSplitAIKeys(t *testing.T) {
	got := splitAIKeys(" k1 ,k2\r\nk3\n\n, ,k4 ")
	if strings.Join(got, "|") != "k1|k2|k3|k4" {
		t.Errorf("splitAIKeys = %v", got)
	}
	if len(splitAIKeys("  \n ,")) != 0 {
		t.Error("chuỗi trống phải ra danh sách rỗng")
	}
}

// Cấu hình cũ (một bộ chung, chưa có Profiles) phải được xếp đúng ô nhà cung cấp, không mất key.
func TestProfileMapMigratesLegacyRow(t *testing.T) {
	c := &SystemAIConfig{BaseURL: "https://api.groq.com/openai/v1", APIKeys: "gsk_1,gsk_2", Model: "llama-3.3-70b-versatile"}
	m := c.profileMap()
	if len(m) != 1 || m["groq"].APIKeys != "gsk_1,gsk_2" {
		t.Fatalf("profileMap = %+v", m)
	}
	// Đã có Profiles thì không ghi đè ô đó bằng bản sao cũ
	c = &SystemAIConfig{Provider: "openai", BaseURL: "https://api.openai.com/v1", APIKeys: "sk-new", Model: "m",
		Profiles: `{"openai":{"base_url":"u","api_keys":"sk-saved","model":"m"},"gemini":{"base_url":"g","api_keys":"AIza","model":"x"}}`}
	m = c.profileMap()
	if m["openai"].APIKeys != "sk-saved" || m["gemini"].APIKeys != "AIza" {
		t.Fatalf("profileMap = %+v", m)
	}
}

// Test tích hợp: mỗi nhà cung cấp giữ key riêng, bấm đổi không làm lẫn key.
func TestAIConfigKeepsKeysPerProvider(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("đặt TEST_DATABASE_URL (database tên kết thúc bằng _test) để chạy test tích hợp")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	var name string
	db.Raw("SELECT current_database()").Scan(&name)
	if !strings.HasSuffix(name, "_test") {
		t.Fatalf("TỪ CHỐI chạy trên database %q: tên phải kết thúc bằng _test", name)
	}
	if err := db.AutoMigrate(&SystemAIConfig{}); err != nil {
		t.Fatal(err)
	}
	db.Exec("DELETE FROM system_ai_configs")

	h := &AIHandler{DB: db, HTTPClient: &http.Client{}}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/config", h.GetGlobalAIConfig)
	r.POST("/config", h.SaveGlobalAIConfig)

	call := func(method string, body any) (int, map[string]any) {
		var rd *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		} else {
			rd = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, "/config", rd)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	profile := func(out map[string]any, id string) map[string]any {
		p, _ := out["profiles"].(map[string]any)
		m, _ := p[id].(map[string]any)
		return m
	}

	if code, _ := call("POST", map[string]any{"provider": "openai", "api_keys": "sk-A", "tts_model": "test"}); code != 400 {
		t.Fatal("partial voice profile")
	}
	if code, _ := call("POST", map[string]any{"provider": "openai", "api_keys": "sk-A", "tts_model": "test", "tts_voice": "voice"}); code != 200 {
		t.Fatal("voice profile")
	}
	// 1. Lưu OpenAI chỉ với key: URL và model mặc định của OpenAI được điền
	if code, out := call("POST", map[string]any{"provider": "openai", "api_keys": "sk-A"}); code != 200 {
		t.Fatalf("lưu openai: %d %v", code, out)
	}
	if model, voice := speechConfig(h); model != "test" || voice != "voice" {
		t.Fatal("old clients erased voice")
	}
	// 2. Lưu Gemini với key khác
	if code, out := call("POST", map[string]any{"provider": "gemini", "api_keys": "AIza-B1\nAIza-B2", "model": "gemini-x"}); code != 200 {
		t.Fatalf("lưu gemini: %d %v", code, out)
	}
	_, out := call("GET", nil)
	if out["provider"] != "gemini" || out["api_keys"] != "AIza-B1, AIza-B2" || out["model"] != "gemini-x" {
		t.Fatalf("cấu hình đang dùng sai: %v", out)
	}
	if p := profile(out, "openai"); p["api_keys"] != "sk-A" || p["base_url"] != "https://api.openai.com/v1" || p["model"] != "gpt-4o-mini" {
		t.Fatalf("ô openai bị lẫn/sai: %v", p)
	}
	if p := profile(out, "gemini"); p["api_keys"] != "AIza-B1, AIza-B2" {
		t.Fatalf("ô gemini sai: %v", p)
	}
	// Chỗ gọi AI thật chỉ thấy cấu hình của nhà đang dùng
	if base, keys, model := h.resolveAIConfig(); !strings.Contains(base, "generativelanguage") || strings.Join(keys, ",") != "AIza-B1,AIza-B2" || model != "gemini-x" {
		t.Fatalf("resolveAIConfig = %s %v %s", base, keys, model)
	}

	// 3. Đổi key OpenAI: Gemini không bị ảnh hưởng, OpenAI thành nhà đang dùng
	if code, out := call("POST", map[string]any{"provider": "openai", "api_keys": "sk-C"}); code != 200 {
		t.Fatalf("lưu lại openai: %d %v", code, out)
	}
	_, out = call("GET", nil)
	if out["provider"] != "openai" || out["api_keys"] != "sk-C" {
		t.Fatalf("sau khi lưu openai: %v", out)
	}
	if p := profile(out, "gemini"); p["api_keys"] != "AIza-B1, AIza-B2" {
		t.Fatalf("key gemini bị đổi theo: %v", p)
	}

	// 4. "Khác" (custom) bắt buộc có URL và model
	if code, _ := call("POST", map[string]any{"provider": "custom", "api_keys": "k", "model": "m"}); code != 400 {
		t.Fatalf("custom thiếu URL phải 400, được %d", code)
	}
	if code, _ := call("POST", map[string]any{"provider": "custom", "api_keys": "k", "base_url": "https://openrouter.ai/api/v1"}); code != 400 {
		t.Fatalf("custom thiếu model phải 400, được %d", code)
	}
	if code, out := call("POST", map[string]any{"provider": "custom", "api_keys": "k", "base_url": "https://openrouter.ai/api/v1", "model": "m"}); code != 200 {
		t.Fatalf("lưu custom: %d %v", code, out)
	}

	// 5. Bản cũ (chỉ một bộ chung, chưa có provider/profiles) vẫn hiện đúng ô và không mất key
	db.Exec("DELETE FROM system_ai_configs")
	db.Create(&SystemAIConfig{ID: 1, BaseURL: "https://api.groq.com/openai/v1", APIKeys: "gsk_1,gsk_2", Model: "llama-3.3-70b-versatile"})
	_, out = call("GET", nil)
	if out["provider"] != "groq" {
		t.Fatalf("bản cũ phải nhận ra groq: %v", out)
	}
	if p := profile(out, "groq"); p["api_keys"] != "gsk_1, gsk_2" {
		t.Fatalf("bản cũ mất key: %v", p)
	}
	// Lưu thêm Gemini không làm mất key Groq cũ
	call("POST", map[string]any{"provider": "gemini", "api_keys": "AIza-Z"})
	_, out = call("GET", nil)
	if p := profile(out, "groq"); p["api_keys"] != "gsk_1, gsk_2" {
		t.Fatalf("key groq cũ bị mất sau khi lưu gemini: %v", out)
	}
	db.Exec("DELETE FROM system_ai_configs")
}
