package handlers

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"fb-multipage-crm/internal/models"
	"fb-multipage-crm/internal/security"
)

func TestAdsLimit(t *testing.T) {
	e := newAdsMgrEnv(t)
	e.anyRange, e.cap, e.spent = true, "0", "100000"
	now := time.Date(2026, 12, 25, 20, 0, 0, 0, time.UTC)
	e.h.now = func() time.Time { return now }
	ws, tok := e.register("Chủ shop", "a@ads.vn")
	_, other := e.register("Khách B", "b@ads.vn")
	meta := e.connect(tok, "meta", "EAAtoken", "900")
	url := "/api/v1/ads/accounts/" + itoa(meta) + "/limit"

	// ---- hạn mức trên Facebook: ghi theo đơn vị chính, gỡ bằng delete
	if code, out := e.call(tok, "PUT", url+"/platform", map[string]any{"action": "set", "amount": 5000000}); code != 200 || out["platform"].(map[string]any)["cap"].(float64) != 5000000 {
		t.Fatalf("đặt: %d %v", code, out)
	}
	if w := e.writes[len(e.writes)-1]; w != "/act_900 spend_cap=5000000" {
		t.Errorf("lệnh ghi: %s", w)
	}
	if code, _ := e.call(tok, "PUT", url+"/platform", map[string]any{"action": "set", "amount": 0}); code != 400 {
		t.Errorf("hạn mức 0 phải bị từ chối: %d", code)
	}
	if code, out := e.call(tok, "PUT", url+"/platform", map[string]any{"action": "remove"}); code != 200 || e.writes[len(e.writes)-1] != "/act_900 spend_cap_action=delete" {
		t.Errorf("gỡ: %d %v %v", code, out, e.writes)
	}
	if code, _ := e.call(tok, "PUT", url+"/platform", map[string]any{"action": "reset"}); code != 400 {
		t.Errorf("chưa có hạn mức thì không đặt lại được: %d", code)
	}
	// Tài khoản đô la: Facebook trả về xu. Máy chủ giả giữ nguyên số đã ghi = sai đơn vị → phải báo lỗi
	e.db.Model(&models.AdAccount{}).Where("id = ?", meta).Update("currency", "USD")
	if code, out := e.call(tok, "PUT", url+"/platform", map[string]any{"action": "set", "amount": 23.5}); code == 200 || !strings.HasSuffix(e.writes[len(e.writes)-1], "spend_cap=23.5") {
		t.Errorf("số đọc lại khác số đã nhập phải báo lỗi: %d %v", code, out)
	}
	e.db.Model(&models.AdAccount{}).Where("id = ?", meta).Update("currency", "VND")

	// ---- phân tách khách hàng
	for _, m := range []string{"GET", "PUT"} {
		if code, _ := e.call(other, m, url, map[string]any{"amount": 1, "period": "day"}); code != 404 {
			t.Errorf("%s của khách khác: %d", m, code)
		}
	}
	if code, _ := e.call(tok, "PUT", url, map[string]any{"amount": -1, "period": "day"}); code != 400 {
		t.Errorf("số âm: %d", code)
	}

	// ---- PagePilot canh
	var sent []string
	tg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		sent = append(sent, string(b))
		_, _ = io.WriteString(w, `{"ok":true,"result":{}}`)
	}))
	defer tg.Close()
	old := telegramBase
	telegramBase = tg.URL
	defer func() { telegramBase = old }()
	enc, _ := security.EncryptSecret("123456789:"+strings.Repeat("a", 35), e.cfg.JWTSecret)
	e.db.Create(&models.AdAlert{WorkspaceID: ws, EncBotToken: enc, BotName: "b", ChatID: "77", Timezone: "Asia/Ho_Chi_Minh"})

	save := func(amount float64, pause bool) {
		t.Helper()
		if code, out := e.call(tok, "PUT", url, map[string]any{"amount": amount, "period": "day", "pause": pause}); code != 200 {
			t.Fatalf("lưu: %d %v", code, out)
		}
	}
	check := func(wantLevel, wantSent, wantWrites int) {
		t.Helper()
		sent, e.writes = nil, nil
		for _, a := range e.h.limitedAccounts() {
			e.h.checkLimit(&a)
		}
		var a models.AdAccount
		e.db.First(&a, meta)
		if lv := limitLevel(a, now); lv != wantLevel || len(sent) != wantSent || len(e.writes) != wantWrites {
			t.Errorf("mức %d (muốn %d), %d tin (muốn %d) %v, lệnh ghi %v (muốn %d)", lv, wantLevel, len(sent), wantSent, sent, e.writes, wantWrites)
		}
	}
	save(200000, true)
	check(0, 0, 0) // 50%
	e.spent = "170000"
	check(80, 1, 0)
	check(80, 0, 0) // không báo lặp
	e.spent = "210000"
	e.hangUp = true
	check(99, 1, 2) // tắt lỗi: báo một lần, lượt sau thử lại
	check(99, 0, 1) // 111 đã tắt được ở lượt trước, chỉ còn 112
	e.hangUp, e.status = false, "ACTIVE"
	check(100, 1, 2)
	e.status = "ACTIVE" // khách tự bật lại trong ngày: không tắt nữa
	check(100, 0, 0)
	if _, out := e.call(tok, "GET", "/api/v1/ads/accounts", nil); out["accounts"].([]any)[0].(map[string]any)["limit_level"].(float64) != 100 {
		t.Errorf("danh sách phải có mức: %v", out)
	}
	now = now.Add(24 * time.Hour) // ngày mới tính lại
	e.spent = "0"
	check(0, 0, 0)
	save(100000, false) // chỉ báo
	e.spent = "150000"
	check(100, 1, 0)
	save(0, false)
	check(0, 0, 0)

	// token hỏng: ghi lỗi và báo một lần, hết lỗi thì xoá
	save(100000, true)
	e.spent, e.fail = "0", `{"error":{"message":"x","code":190}}`
	check(0, 1, 0)
	check(0, 0, 0)
	e.fail = ""
	check(0, 0, 0)
	var a models.AdAccount
	if e.db.First(&a, meta); a.LimitError != "" {
		t.Errorf("lỗi cũ chưa xoá: %s", a.LimitError)
	}
	// múi giờ: 20:00 UTC đã là ngày hôm sau ở Việt Nam
	if from, to := limitSpan(models.AdAccount{Timezone: "Asia/Ho_Chi_Minh"}, "month", time.Date(2026, 12, 31, 20, 0, 0, 0, time.UTC)); from != "2027-01-01" || to != "2027-01-01" {
		t.Errorf("kỳ: %s %s", from, to)
	}

	google := e.connect(tok, "google", e.key, "600")
	gurl := "/api/v1/ads/accounts/" + itoa(google) + "/limit"
	if code, out := e.call(tok, "GET", gurl, nil); code != 200 || out["platform"] != nil || out["spent_day"].(float64) != 120000 {
		t.Errorf("google: %d %v", code, out)
	}
	if code, _ := e.call(tok, "PUT", gurl+"/platform", map[string]any{"action": "set", "amount": 1}); code != 400 {
		t.Errorf("google không có hạn mức nền tảng: %d", code)
	}
}
