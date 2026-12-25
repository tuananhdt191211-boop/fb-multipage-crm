package handlers

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"fb-multipage-crm/internal/models"
)

func adsTestEntity(id string, spend, msgs, conv, value float64) AdEntity {
	return AdEntity{ID: id, Name: "Camp " + id, Active: true, State: "active", Metrics: AdMetrics{Spend: spend, Impressions: 10000, Clicks: 200, Messages: msgs, Conversions: conv, Value: value}}
}

func TestAdsScore(t *testing.T) {
	a := models.AdAccount{Platform: "meta", Name: "Shop", Currency: "VND"}
	verdicts := func(set models.AdAlert, cur, prev []AdEntity) map[string]adScore {
		out := map[string]adScore{}
		for _, s := range scoreAccount(a, cur, prev, set) {
			out[s.ID] = s
		}
		return out
	}
	off := adsTestEntity("off", 900000, 1, 0, 0)
	off.Active = false
	reach := adsTestEntity("reach", 900000, 0, 0, 0)
	reach.objective = "OUTCOME_AWARENESS"
	got := verdicts(models.AdAlert{}, []AdEntity{
		adsTestEntity("re", 500000, 50, 0, 0),   // 10k / tin
		adsTestEntity("dat", 500000, 10, 0, 0),  // 50k / tin
		adsTestEntity("lang", 400000, 0, 0, 0),  // không ra gì, gấp nhiều lần chi phí thường thấy
		adsTestEntity("moi", 20000, 0, 0, 0),    // mới chạy
		adsTestEntity("lo", 1000000, 0, 8, 7e5), // ROAS 0,7: cao hơn chiến dịch ROAS còn lại nhưng vẫn lỗ
		adsTestEntity("lo2", 1000000, 0, 8, 3e5),
		off, reach,
	}, nil)
	for id, want := range map[string]string{"re": "good", "dat": "bad", "lang": "bad", "moi": "watch", "lo": "watch", "lo2": "bad", "reach": "watch"} {
		if got[id].Verdict != want {
			t.Errorf("%s: %+v, muốn %s", id, got[id], want)
		}
	}
	if _, ok := got["off"]; ok {
		t.Error("chiến dịch đang tắt không cần xếp loại")
	}
	// một chiến dịch duy nhất: so với kỳ trước; ít kết quả thì chưa kết luận
	one := []AdEntity{adsTestEntity("x", 100000, 10, 0, 0)}
	if s := verdicts(models.AdAlert{}, one, []AdEntity{adsTestEntity("x", 200000, 10, 0, 0)})["x"]; s.Verdict != "good" || !strings.Contains(s.Reason, "kỳ trước") {
		t.Errorf("so kỳ trước: %+v", s)
	}
	if s := verdicts(models.AdAlert{}, []AdEntity{adsTestEntity("x", 10000, 2, 0, 0)}, []AdEntity{adsTestEntity("x", 200000, 10, 0, 0)})["x"]; s.Verdict != "watch" {
		t.Errorf("2 kết quả là quá ít: %+v", s)
	}
	// mục tiêu tự đặt; mục tiêu tiền Việt không áp cho tài khoản đô la
	set := models.AdAlert{TargetCurrency: "VND", TargetMessageCost: 10000}
	if s := verdicts(set, one, nil)["x"]; s.Verdict != "good" || !strings.Contains(s.Reason, "mục tiêu") {
		t.Errorf("đạt đúng mục tiêu: %+v", s)
	}
	a.Currency = "USD"
	if s := verdicts(set, one, nil)["x"]; s.Verdict != "watch" {
		t.Errorf("khác loại tiền: %+v", s)
	}
	if adsMoney(1250000, "VND") != "1.250.000đ" || adsMoney(1234.5, "USD") != "1.234,50 USD" {
		t.Error("định dạng tiền")
	}
}

func TestAdsAlertText(t *testing.T) {
	r := adsAnalysis{From: "2026-12-18", To: "2026-12-24", Accounts: 1, Totals: map[string]AdMetrics{"VND": {Spend: 1e6, Messages: 5}}, Prev: map[string]AdMetrics{"VND": {Spend: 5e5}}}
	for i := range 30 {
		r.Items = append(r.Items, adScore{Verdict: []string{"good", "bad"}[i%2], Platform: "meta", Name: "<b>Sale & hời " + strings.Repeat("x", 200), Reason: strings.Repeat("<lý do> ", 60), Tip: "Tip"})
	}
	r.AI = strings.Repeat("nhận xét ", 50)
	out := alertText(r)
	if n := len([]rune(out)); n > 4096 {
		t.Fatalf("quá dài: %d", n)
	}
	if strings.Contains(out, "<b>Sale") || strings.Contains(out, "<lý do>") || strings.Count(out, "<b>") != strings.Count(out, "</b>") {
		t.Fatal("phải thoát HTML và không cắt giữa thẻ")
	}
	if !strings.Contains(out, "18/12 – 24/12") || !strings.Contains(out, "(+100%)") {
		t.Fatal(out[:300])
	}
}

func TestAdsNextAlertRun(t *testing.T) {
	at := func(s string) time.Time { v, _ := time.Parse(time.RFC3339, s); return v }
	for now, want := range map[string]string{
		"2026-12-25T00:59:00Z": "2026-12-25T01:00:00Z", // 7:59 giờ Việt Nam → 8:00 hôm nay
		"2026-12-25T01:00:00Z": "2026-12-26T01:00:00Z",
	} {
		if got := nextAlertRun(at(now), 8, "Asia/Ho_Chi_Minh"); !got.Equal(at(want)) {
			t.Errorf("%s → %s", now, got.UTC())
		}
	}
}

func TestAdsTelegram(t *testing.T) {
	e := newAdsMgrEnv(t)
	_, tok := e.register("Chủ shop", "a@ads.vn")
	const bot = "123456789:AAabcdefghijklmnopqrstuvwxyz0123456"
	var sent []map[string]any
	reply := "" // khác rỗng: sendMessage trả nội dung này
	tg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var in map[string]any
		_ = json.Unmarshal(b, &in)
		switch strings.TrimPrefix(r.URL.Path, "/bot"+bot+"/") {
		case "getMe":
			fmt.Fprint(w, `{"ok":true,"result":{"username":"shop_ads_bot"}}`)
		case "getUpdates":
			fmt.Fprint(w, `{"ok":true,"result":[{"message":{"chat":{"id":77,"first_name":"Tuấn"}}},{"my_chat_member":{"chat":{"id":-1005,"title":"Nhóm Ads"}}},{"message":{"chat":{"id":77,"first_name":"Tuấn"}}}]}`)
		case "getChat":
			fmt.Fprint(w, `{"ok":true,"result":{"id":-1005,"title":"Nhóm Ads"}}`)
		case "sendMessage":
			if reply != "" && in["chat_id"] != "-2005" {
				w.WriteHeader(400)
				fmt.Fprint(w, reply)
				return
			}
			sent = append(sent, in)
			fmt.Fprint(w, `{"ok":true,"result":{}}`)
		default:
			w.WriteHeader(401)
			fmt.Fprint(w, `{"ok":false,"description":"Unauthorized"}`)
		}
	}))
	defer tg.Close()
	old := telegramBase
	telegramBase = tg.URL
	defer func() { telegramBase = old }()
	now := time.Date(2026, 12, 8, 0, 30, 0, 0, time.UTC) // 7:30 giờ VN; 7 ngày gần nhất = 01–07/12
	e.h.now = func() time.Time { return now }
	e.anyRange = true
	e.h.ask = func(_, user string, _ bool) (string, error) {
		if strings.Contains(user, "EAAtoken") || strings.Contains(user, bot) {
			t.Error("khoá không được gửi cho AI")
		}
		return "```json\n{\"summary\":\"Bán hàng đang ổn\",\"tips\":[\"Giữ Bán hàng\"]}\n```", nil
	}

	if code, _ := e.call(tok, "POST", "/api/v1/ads/alert/bot", map[string]any{"token": "../../x"}); code != 400 {
		t.Fatalf("mã sai dạng: %d", code)
	}
	set := map[string]any{"enabled": true, "send_hour": 8, "timezone": "Asia/Ho_Chi_Minh", "days": 7, "use_ai": true, "target_currency": "VND", "chat_id": ""}
	if code, out := e.call(tok, "POST", "/api/v1/ads/alert/bot", map[string]any{"token": bot}); code != 200 || strings.Contains(fmt.Sprint(out), bot) {
		t.Fatalf("nối bot: %d %v", code, out)
	}
	if code, _ := e.call(tok, "PUT", "/api/v1/ads/alert", set); code != 400 {
		t.Fatalf("chưa chọn nơi nhận mà bật: %d", code)
	}
	if code, out := e.call(tok, "POST", "/api/v1/ads/alert/chats", nil); code != 200 || listLen(out, "chats") != 2 {
		t.Fatalf("tìm nơi nhận: %d %v", code, out)
	}
	set["chat_id"] = "-1005"
	if code, out := e.call(tok, "PUT", "/api/v1/ads/alert", set); code != 200 || out["alert"].(map[string]any)["chat_title"] != "Nhóm Ads" {
		t.Fatalf("lưu: %d %v", code, out)
	}
	e.connect(tok, "meta", "EAAtoken", "900")

	e.h.runDueAlerts()
	if len(sent) != 0 {
		t.Fatal("chưa tới giờ mà đã gửi")
	}
	now = now.Add(31 * time.Minute)
	e.h.runDueAlerts()
	e.h.runDueAlerts()
	if len(sent) != 1 {
		t.Fatalf("mỗi ngày đúng một tin: %d", len(sent))
	}
	text := sent[0]["text"].(string)
	for _, want := range []string{"01/12 – 07/12", "380.000đ", "Bán hàng", "Bán hàng đang ổn"} {
		if !strings.Contains(text, want) {
			t.Errorf("thiếu %q trong:\n%s", want, text)
		}
	}
	if len(e.writes) != 0 {
		t.Fatalf("báo cáo không được đổi gì trên nền tảng: %v", e.writes)
	}
	// nhóm nâng cấp đổi mã: tự gửi sang mã mới và nhớ lại
	now = now.Add(24 * time.Hour)
	reply = `{"ok":false,"description":"upgraded","parameters":{"migrate_to_chat_id":-2005}}`
	e.h.runDueAlerts()
	var al models.AdAlert
	if e.db.First(&al); len(sent) != 2 || al.ChatID != "-2005" {
		t.Fatalf("đổi mã nhóm: %d tin, %s", len(sent), al.ChatID)
	}
	// lỗi: thử lại sau 30 phút, tối đa 3 lần mỗi ngày
	e.db.Model(&al).Update("chat_id", "-1005")
	reply = `{"ok":false,"description":"chat not found"}`
	now = now.Add(24 * time.Hour)
	for range 3 {
		e.h.runDueAlerts()
		now = now.Add(31 * time.Minute)
	}
	e.db.First(&al)
	if !strings.Contains(al.LastError, "chat not found") || al.NextRunAt.Before(now.Add(20*time.Hour)) {
		t.Fatalf("sau 3 lần lỗi phải chờ hôm sau: %+v", al)
	}
	// tài khoản bị khoá: không gửi nữa
	reply = ""
	e.db.Exec("UPDATE users SET is_active = FALSE")
	now = now.Add(48 * time.Hour)
	if e.h.runDueAlerts(); len(sent) != 2 {
		t.Fatal("tài khoản khoá vẫn gửi")
	}
}
