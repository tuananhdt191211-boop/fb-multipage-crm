package handlers

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"fb-multipage-crm/internal/models"
)

func with(m map[string]any, kv ...any) map[string]any {
	out := maps.Clone(m)
	for i := 0; i < len(kv); i += 2 {
		out[kv[i].(string)] = kv[i+1]
	}
	return out
}

func TestAdsCreateMeta(t *testing.T) {
	e := newAdsMgrEnv(t)
	_, tok := e.register("Chủ shop", "a@ads.vn")
	id := e.connect(tok, "meta", "EAAtoken", "900")
	base := fmt.Sprintf("/api/v1/ads/accounts/%d", id)
	e.h.now = func() time.Time { return time.Date(2026, 12, 25, 3, 0, 0, 0, time.UTC) }

	if code, out := e.call(tok, "GET", base+"/create-options", nil); code != 200 || listLen(out, "pages") != 1 || listLen(out, "pixels") != 1 {
		t.Fatalf("Trang, pixel: %d %v", code, out)
	}
	if code, out := e.call(tok, "GET", base+"/locations?q=ha+noi", nil); code != 200 || listLen(out, "places") != 1 {
		t.Fatalf("khu vực: %d %v", code, out)
	}
	if code, out := e.call(tok, "GET", base+"/posts?page_id=55", nil); code != 200 || listLen(out, "posts") != 1 {
		t.Fatalf("bài viết: %d %v", code, out)
	}

	img := base64.StdEncoding.EncodeToString([]byte("\xff\xd8\xff\xe0 ảnh"))
	msg := map[string]any{"goal": "messages", "name": "Tin nhắn Tết", "budget": 200000, "page_id": "55", "text": "Áo mới <3", "image": img, "end_date": "2026-12-31",
		"places": []any{map[string]string{"id": "VN", "type": "country"}}, "age_min": 25, "age_max": 45, "gender": "female"}
	for _, bad := range []map[string]any{
		with(msg, "name", " "), with(msg, "budget", 0), with(msg, "end_date", "2026-12-24"), with(msg, "places", []any{}), with(msg, "age_min", 13),
		with(msg, "places", []any{map[string]string{"id": "../x", "type": "city"}}), with(msg, "image", ""), with(msg, "text", ""), with(msg, "goal", "khác"),
		with(msg, "goal", "traffic", "url", "javascript:alert(1)", "cta", "SHOP_NOW"), with(msg, "goal", "sales", "url", "https://a.vn", "cta", "SHOP_NOW"),
		with(msg, "goal", "post", "post_id", "99_7"), // bài của Trang khác
	} {
		if code, out := e.call(tok, "POST", base+"/create", bad); code != 400 || len(e.writes) != 0 {
			t.Fatalf("%v phải bị từ chối: %d %v", bad, code, out)
		}
	}

	form := func(i int, path string) url.Values {
		t.Helper()
		p, q, _ := strings.Cut(e.writes[i], " ")
		if p != "/act_900/"+path {
			t.Fatalf("lệnh %d: %s", i, e.writes[i])
		}
		v, _ := url.ParseQuery(q)
		return v
	}
	code, out := e.call(tok, "POST", base+"/create", msg)
	if it, _ := out["item"].(map[string]any); code != 200 || it["id"] != "3001" || it["active"] != false || len(e.writes) != 5 {
		t.Fatalf("tạo: %d %v %v", code, out, e.writes)
	}
	form(0, "adimages")
	if cr := form(1, "adcreatives").Get("object_story_spec"); !strings.Contains(cr, `"page_id":"55"`) || !strings.Contains(cr, "MESSAGE_PAGE") || !strings.Contains(cr, "h4sh") {
		t.Fatalf("nội dung: %s", cr)
	}
	if c := form(2, "campaigns"); c.Get("status") != "PAUSED" || c.Get("daily_budget") != "200000" || c.Get("objective") != "OUTCOME_ENGAGEMENT" {
		t.Fatalf("chiến dịch phải ở trạng thái tắt: %v", c)
	}
	s := form(3, "adsets")
	if s.Get("campaign_id") != "3001" || s.Get("status") != "ACTIVE" || s.Get("end_time") != "2026-12-31T23:59:59+0700" || s.Has("daily_budget") ||
		s.Get("targeting") != `{"age_max":45,"age_min":25,"genders":[2],"geo_locations":{"countries":["VN"]},"targeting_automation":{"advantage_audience":0}}` {
		t.Fatalf("nhóm: %v", s)
	}
	if ad := form(4, "ads"); ad.Get("adset_id") != "3002" || ad.Get("creative") != `{"creative_id":"3002"}` {
		t.Fatalf("quảng cáo: %v", ad)
	}

	e.writes = nil
	code, out = e.call(tok, "POST", base+"/create", with(msg, "goal", "sales", "url", "https://www.shop.com.vn/ao", "cta", "SHOP_NOW", "pixel_id", "66", "age_min", 18, "age_max", 65, "gender", ""))
	if code != 200 || !strings.Contains(form(3, "adsets").Get("targeting"), `"advantage_audience":1`) || strings.Contains(e.writes[3], "age_max") || form(4, "ads").Get("conversion_domain") != "shop.com.vn" {
		t.Fatalf("bán hàng: %d %v %v", code, out, e.writes)
	}
	e.writes = nil
	if code, out = e.call(tok, "POST", base+"/create", with(msg, "goal", "post", "post_id", "55_7", "image", "")); code != 200 || len(e.writes) != 4 || form(0, "adcreatives").Get("object_story_id") != "55_7" {
		t.Fatalf("bài có sẵn: %d %v %v", code, out, e.writes)
	}

	// hỏng giữa chừng: xoá phần dở dang và nói đúng lý do
	e.writes, e.failAt = nil, "/adsets"
	code, out = e.call(tok, "POST", base+"/create", msg)
	if code == 200 || !strings.Contains(fmt.Sprint(out["error"]), "Ngân sách quá thấp") || e.writes[len(e.writes)-1] != "DELETE /3001" {
		t.Fatalf("phải dọn: %d %v %v", code, out, e.writes)
	}

	// xoá: chỉ trong đúng tài khoản
	e.writes, e.failAt = nil, ""
	if code, _ = e.call(tok, "POST", base+"/delete", map[string]any{"kind": "campaign", "id": "999"}); code != 404 || len(e.writes) != 0 {
		t.Fatalf("xoá chiến dịch tài khoản khác: %d", code)
	}
	if code, out = e.call(tok, "POST", base+"/delete", map[string]any{"kind": "campaign", "id": "111"}); code != 200 || len(e.writes) != 1 || e.writes[0] != "DELETE /111" {
		t.Fatalf("xoá: %d %v %v", code, out, e.writes)
	}
	var last models.AdChange
	if e.db.Order("id DESC").First(&last); last.Action != "delete" || last.TargetName != "Tin nhắn" {
		t.Fatalf("nhật ký: %+v", last)
	}
}

func TestAdsCreateGoogle(t *testing.T) {
	e := newAdsMgrEnv(t)
	_, tok := e.register("Chủ shop", "a@ads.vn")
	base := fmt.Sprintf("/api/v1/ads/accounts/%d", e.connect(tok, "google", e.key, "600"))
	if code, out := e.call(tok, "GET", base+"/locations?q=ha+noi", nil); code != 200 || listLen(out, "places") != 1 {
		t.Fatalf("khu vực: %d %v", code, out)
	}
	d := map[string]any{"goal": "clicks", "name": "Tìm kiếm", "budget": 100000, "url": "https://shop.vn", "match": "PHRASE", "places": []any{map[string]string{"id": "2704", "type": "country"}},
		"headlines": []string{"Áo khoác nữ", "Giao nhanh 2 giờ", "Đổi trả 7 ngày"}, "descriptions": []string{"Hàng có sẵn", "Miễn phí giao hàng"}, "keywords": []string{"áo khoác", " Áo  khoác ", "áo phao"}}
	for _, bad := range []map[string]any{with(d, "headlines", []string{"a", "A", "b"}), with(d, "headlines", []string{"a", "b", strings.Repeat("ă", 31)}), with(d, "keywords", []string{}), with(d, "url", "shop.vn"), with(d, "match", "x")} {
		if code, _ := e.call(tok, "POST", base+"/create", bad); code != 400 || len(e.writes) != 0 {
			t.Fatalf("%v phải bị từ chối: %d", bad, code)
		}
	}
	code, out := e.call(tok, "POST", base+"/create", d)
	if code != 200 || out["item"].(map[string]any)["id"] != "77" || len(e.writes) != 1 {
		t.Fatalf("tạo: %d %v %v", code, out, e.writes)
	}
	for _, want := range []string{`"status":"PAUSED"`, `"amountMicros":"100000000000"`, `geoTargetConstants/2704`, `"targetSpend":{}`, `containsEuPoliticalAdvertising`} {
		if !strings.Contains(e.writes[0], want) {
			t.Errorf("thiếu %s trong %s", want, e.writes[0])
		}
	}
	if strings.Count(e.writes[0], "adGroupCriterionOperation") != 2 {
		t.Error("từ khoá trùng phải được gộp")
	}
	if code, _ = e.call(tok, "POST", base+"/delete", map[string]any{"kind": "campaign", "id": "71"}); code != 200 || !strings.Contains(e.writes[1], `"remove":"customers/600/campaigns/71"`) {
		t.Fatalf("xoá: %d %v", code, e.writes)
	}
}

func TestAdsZalo(t *testing.T) {
	e := newAdsMgrEnv(t)
	_, tok := e.register("Chủ shop", "a@ads.vn")
	const bot = "4600123456789:abcDEFghiJKLmno_pqr-stu"
	var zalo, tele []string
	zaloDown, queue, polls, hook := false, 2, 0, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var in map[string]any
		_ = json.Unmarshal(b, &in)
		isZalo := strings.Contains(r.URL.Path, bot)
		switch r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:] {
		case "getMe":
			fmt.Fprint(w, `{"ok":true,"result":{"id":"46","username":"tele_bot","account_name":"bot.Shop"}}`)
		case "getChat":
			fmt.Fprint(w, `{"ok":true,"result":{"id":77,"first_name":"Tuấn"}}`)
		case "getWebhookInfo":
			fmt.Fprintf(w, `{"ok":true,"result":{"url":%q}}`, hook)
		case "getUpdates": // Zalo trả từng tin, hết thì 408
			polls++
			if polls == 1 || queue == 0 { // lần hỏi đầu: khách chưa kịp nhắn
				fmt.Fprint(w, `{"ok":false,"error_code":408,"description":"Request timeout"}`)
				return
			}
			queue--
			fmt.Fprintf(w, `{"ok":true,"result":{"event_name":"message.text.received","message":{"from":{"id":"u","display_name":"Tuấn"},"chat":{"id":%s,"chat_type":"PRIVATE"}}}}`, []string{"987654321", `"zchat1"`}[queue])
		case "sendMessage":
			if isZalo && zaloDown {
				fmt.Fprint(w, `{"ok":false,"error_code":429,"description":"quota"}`)
				return
			}
			if isZalo {
				zalo = append(zalo, in["text"].(string))
			} else {
				tele = append(tele, in["text"].(string))
			}
			fmt.Fprint(w, `{"ok":true,"result":{}}`)
		}
	}))
	defer srv.Close()
	oldT, oldZ := telegramBase, zaloBase
	telegramBase, zaloBase = srv.URL, srv.URL
	defer func() { telegramBase, zaloBase = oldT, oldZ }()
	now := time.Date(2026, 12, 8, 0, 30, 0, 0, time.UTC)
	e.h.now, e.anyRange = func() time.Time { return now }, true
	e.connect(tok, "meta", "EAAtoken", "900")

	alert := "/api/v1/ads/alert"
	if code, out := e.call(tok, "POST", alert+"/bot", map[string]any{"channel": "zalo", "token": bot}); code != 200 || out["alert"].(map[string]any)["zalo_bot_name"] != "bot.Shop" || strings.Contains(fmt.Sprint(out), bot) {
		t.Fatalf("nối bot Zalo: %d %v", code, out)
	}
	if code, out := e.call(tok, "POST", alert+"/chats?channel=zalo", nil); code != 200 || listLen(out, "chats") != 2 {
		t.Fatalf("tìm nơi nhận: %d %v", code, out)
	}
	// không ai nhắn: hết giờ chờ thì trả danh sách trống; bot đang đặt webhook thì báo rõ
	oldWait := zaloWait
	zaloWait = 1500 * time.Millisecond
	defer func() { zaloWait = oldWait }()
	if code, out := e.call(tok, "POST", alert+"/chats?channel=zalo", nil); code != 200 || listLen(out, "chats") != 0 {
		t.Fatalf("không có tin: %d %v", code, out)
	}
	hook = "https://khac.vn/hook"
	if code, out := e.call(tok, "POST", alert+"/chats?channel=zalo", nil); code != 400 || !strings.Contains(fmt.Sprint(out["error"]), "phần mềm khác") {
		t.Fatalf("webhook: %d %v", code, out)
	}
	set := map[string]any{"enabled": true, "send_hour": 8, "timezone": "Asia/Ho_Chi_Minh", "days": 7, "target_currency": "VND", "zalo_chat_id": "zchat1", "zalo_chat_title": "Tuấn"}
	if code, out := e.call(tok, "PUT", alert, set); code != 200 { // chỉ Zalo cũng bật được
		t.Fatalf("lưu: %d %v", code, out)
	}
	e.call(tok, "POST", alert+"/bot", map[string]any{"token": "123456789:AAabcdefghijklmnopqrstuvwxyz0123456"})
	if code, out := e.call(tok, "PUT", alert, with(set, "chat_id", "77")); code != 200 {
		t.Fatalf("thêm Telegram: %d %v", code, out)
	}
	// Zalo lỗi: Telegram vẫn nhận, lần thử lại chỉ gửi Zalo
	zaloDown = true
	now = now.Add(31 * time.Minute)
	e.h.runDueAlerts()
	if len(tele) != 1 || len(zalo) != 0 {
		t.Fatalf("telegram %d, zalo %d", len(tele), len(zalo))
	}
	zaloDown = false
	now = now.Add(31 * time.Minute)
	e.h.runDueAlerts()
	if len(tele) != 1 || len(zalo) != 1 || strings.Contains(zalo[0], "<b>") || !strings.Contains(zalo[0], "380.000đ") {
		t.Fatalf("thử lại: telegram %d, zalo %v", len(tele), zalo)
	}
	now = now.Add(24 * time.Hour)
	if e.h.runDueAlerts(); len(tele) != 2 || len(zalo) != 2 {
		t.Fatalf("hôm sau gửi cả hai: %d %d", len(tele), len(zalo))
	}
	// gỡ một kênh thì kênh còn lại vẫn bật
	if _, out := e.call(tok, "DELETE", alert+"/bot?channel=telegram", nil); out["alert"].(map[string]any)["enabled"] != true {
		t.Fatalf("gỡ Telegram: %v", out)
	}
	if _, out := e.call(tok, "DELETE", alert+"/bot?channel=zalo", nil); out["alert"].(map[string]any)["enabled"] != false {
		t.Fatalf("gỡ nốt Zalo: %v", out)
	}

	parts := zaloParts([]string{"<b>A &amp; B</b>", strings.Repeat("x", 1500), strings.Repeat("y", 3000), strings.Repeat("z", 1500), "cuối"})
	if len(parts) != 3 || !strings.HasPrefix(parts[0], "A & B\n\nx") {
		t.Fatalf("chia tin: %d", len(parts))
	}
	for _, p := range parts {
		if len([]rune(p)) > 2000 {
			t.Fatal("quá 2.000 ký tự")
		}
	}
}
