package handlers

import (
	"encoding/json"
	"os"
	"regexp"
	"testing"
)

func TestSanitizeThemeJSON(t *testing.T) {
	in := `{"heading_font":"Playfair Display","body_font":"Comic Sans<script>","evil":1,
	 "tags":{"h1":{"size":500,"size_m":30,"weight":"800","color":"#112233","upper":true,"font":"Lora","x":"y"},
	         "p":{"lh":1.6,"color":"red;}body{","weight":"bold"},"h9":{"size":10}}}`
	out := sanitizeThemeJSON(in)
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatal(err, out)
	}
	if m["heading_font"] != "Playfair Display" || m["body_font"] != nil || m["evil"] != nil {
		t.Fatalf("fonts wrong: %s", out)
	}
	tags := m["tags"].(map[string]any)
	h1 := tags["h1"].(map[string]any)
	if h1["size"] != 160.0 || h1["weight"] != "800" || h1["color"] != "#112233" || h1["x"] != nil || h1["font"] != "Lora" {
		t.Fatalf("h1 wrong: %v", h1)
	}
	p := tags["p"].(map[string]any)
	if p["color"] != nil || p["weight"] != nil || p["lh"] != 1.6 {
		t.Fatalf("p wrong: %v", p)
	}
	if tags["h9"] != nil {
		t.Fatal("unknown tag kept")
	}
	if sanitizeThemeJSON("not json") != "" || sanitizeThemeJSON("{}") != "" {
		t.Fatal("invalid input should give empty")
	}
}

// Tông xám, bo góc, màu nền, mã theme mẫu: chỉ nhận tên / màu hợp lệ, không có chuỗi CSS tự do nào lọt qua
func TestSanitizeThemeTokens(t *testing.T) {
	out := sanitizeThemeJSON(`{"neutral":"sand","radius":"round","bg":"#FAF8F4","preset":"luxe","heading_font":"Lora"}`)
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatal(err, out)
	}
	if m["neutral"] != "sand" || m["radius"] != "round" || m["bg"] != "#FAF8F4" || m["preset"] != "luxe" || m["heading_font"] != "Lora" {
		t.Fatalf("giữ giá trị hợp lệ: %s", out)
	}
	bad := sanitizeThemeJSON(`{"neutral":"red;}body{display:none","radius":"huge","bg":"url(javascript:1)","preset":"Bad Preset!","heading_font":"Lora"}`)
	m = nil
	_ = json.Unmarshal([]byte(bad), &m)
	if m["neutral"] != nil || m["radius"] != nil || m["bg"] != nil || m["preset"] != nil || m["heading_font"] != "Lora" {
		t.Fatalf("giá trị lạ phải bị bỏ: %s", bad)
	}
	for _, in := range []string{`{"bg":"#fff"}`, `{"bg":"red"}`, `{"preset":""}`, `{"radius":"SHARP"}`} {
		if got := sanitizeThemeJSON(in); got != "" {
			t.Errorf("%s phải ra rỗng, được %s", in, got)
		}
	}
}

// Thư viện theme ở frontend (themeLibrary.ts + theme.ts) phải khớp danh sách cho phép của backend, nếu không theme sẽ bị bộ lọc cắt mất khi lưu
func TestThemeLibraryMatchesBackend(t *testing.T) {
	libRaw, err := os.ReadFile("../../../web-vue/src/lib/themeLibrary.ts")
	if err != nil {
		t.Skip("không thấy web-vue (chạy ngoài repo)")
	}
	themeRaw, err := os.ReadFile("../../../web-vue/src/lib/theme.ts")
	if err != nil {
		t.Skip("không thấy theme.ts")
	}
	lib, th := string(libRaw), string(themeRaw)

	// mọi tên tông xám / bo góc khai báo trong theme.ts đều được backend cho phép, và ngược lại
	neutrals := regexp.MustCompile(`(?m)^  (\w+): \{ label: '[^']+', shades:`).FindAllStringSubmatch(th, -1)
	radii := regexp.MustCompile(`(?m)^  (\w+): \{ label: '[^']+', vars:`).FindAllStringSubmatch(th, -1)
	if len(neutrals) != len(allowedThemeNeutral) || len(radii) != len(allowedThemeRadius) {
		t.Fatalf("số tông xám / bo góc lệch: frontend %d/%d, backend %d/%d", len(neutrals), len(radii), len(allowedThemeNeutral), len(allowedThemeRadius))
	}
	for _, m := range neutrals {
		if !allowedThemeNeutral[m[1]] {
			t.Errorf("tông xám %q chưa có trong allowedThemeNeutral", m[1])
		}
	}
	for _, m := range radii {
		if !allowedThemeRadius[m[1]] {
			t.Errorf("bo góc %q chưa có trong allowedThemeRadius", m[1])
		}
	}

	ids := regexp.MustCompile(`(?m)^    id: '([^']+)'`).FindAllStringSubmatch(lib, -1)
	if len(ids) < 8 {
		t.Fatalf("thư viện theme quá ít: %d", len(ids))
	}
	seen := map[string]bool{}
	for _, m := range ids {
		if seen[m[1]] || !themePresetRe.MatchString(m[1]) {
			t.Errorf("mã theme %q trùng hoặc không hợp lệ", m[1])
		}
		seen[m[1]] = true
	}
	for _, m := range regexp.MustCompile(`(?m)^      neutral: '([^']+)'`).FindAllStringSubmatch(lib, -1) {
		if !allowedThemeNeutral[m[1]] {
			t.Errorf("theme dùng tông xám lạ %q", m[1])
		}
	}
	for _, m := range regexp.MustCompile(`(?m)^      radius: '([^']+)'`).FindAllStringSubmatch(lib, -1) {
		if !allowedThemeRadius[m[1]] {
			t.Errorf("theme dùng bo góc lạ %q", m[1])
		}
	}
	for _, m := range regexp.MustCompile(`(?m)^      (?:heading|body)_font: '([^']+)'`).FindAllStringSubmatch(lib, -1) {
		if !allowedThemeFonts[m[1]] {
			t.Errorf("theme dùng font %q không có trong allowedThemeFonts", m[1])
		}
	}
	for _, m := range regexp.MustCompile(`(?m)^      bg: '([^']+)'|^    primary: '([^']+)'`).FindAllStringSubmatch(lib, -1) {
		c := m[1] + m[2]
		if !colorRe.MatchString(c) {
			t.Errorf("màu %q không hợp lệ", c)
		}
	}
	if n := len(regexp.MustCompile(`(?m)^    primary: '`).FindAllString(lib, -1)); n != len(ids) {
		t.Errorf("mỗi theme phải có màu chủ đạo: %d màu / %d theme", n, len(ids))
	}
}
