package handlers

import (
	"bytes"
	"crypto/md5"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"fb-multipage-crm/internal/models"
	"fb-multipage-crm/internal/security"
)

// ttFake: TikTok giả. Lỗi luôn là HTTP 200 + code khác 0, giống thật.
type ttFake struct {
	exchanged int      // số lần đổi mã uỷ quyền
	noExtra   bool     // từ chối các chỉ số tin nhắn / TikTok Shop
	smart     bool     // chiến dịch Smart+ kiểu mới: đường dẫn thường bị từ chối
	failAt    string   // đường dẫn trả lỗi
	status    string   // trạng thái chiến dịch 811, rỗng = ENABLE
	ranges    []string // các khoảng ngày của báo cáo cấp chiến dịch
}

func (e *adsMgrEnv) tiktok(w http.ResponseWriter, r *http.Request) {
	q, p := r.URL.Query(), r.URL.Path
	bad := func(code int, msg string) { fmt.Fprintf(w, `{"code":%d,"message":"%s","data":{}}`, code, msg) }
	ok := func(data string) { fmt.Fprintf(w, `{"code":0,"message":"OK","request_id":"x","data":%s}`, data) }
	var in map[string]any
	upload := strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/")
	if r.Method == http.MethodPost && !upload {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &in)
		if p != "/oauth2/access_token/" {
			e.writes = append(e.writes, p+" "+string(b))
		}
	}
	if p == "/oauth2/access_token/" {
		if in["auth_code"] != "CODE1" || in["secret"] != "s3cret" || e.tt.exchanged > 0 {
			bad(40110, "Auth code is expired or used")
			return
		}
		e.tt.exchanged++
		ok(`{"access_token":"TTtoken","advertiser_ids":["7000000000000000001"]}`)
		return
	}
	if r.Header.Get("Access-Token") != "TTtoken" {
		bad(40105, "Access token is incorrect or has been revoked")
		return
	}
	adv := q.Get("advertiser_id")
	if adv == "" {
		adv, _ = in["advertiser_id"].(string)
	}
	if upload {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			bad(40002, "bad form")
			return
		}
		adv = r.FormValue("advertiser_id")
		field := map[string]string{"/file/video/ad/upload/": "video", "/file/image/ad/upload/": "image"}[p]
		f, _, err := r.FormFile(field + "_file")
		if err != nil {
			bad(40002, "missing file")
			return
		}
		b, _ := io.ReadAll(f)
		if r.FormValue(field+"_signature") != fmt.Sprintf("%x", md5.Sum(b)) || r.FormValue("file_name") == "" || r.FormValue("upload_type") != "UPLOAD_BY_FILE" {
			bad(40002, "signature mismatch")
			return
		}
		e.writes = append(e.writes, p)
	}
	if !strings.HasPrefix(p, "/oauth2/") && p != "/advertiser/info/" && adv != "7000000000000000001" {
		bad(40001, "No permission to operate advertiser")
		return
	}
	if e.tt.failAt == p {
		bad(40002, "Budget is too low")
		return
	}
	status := e.tt.status
	if status == "" {
		status = "ENABLE"
	}
	switch p {
	case "/oauth2/advertiser/get/":
		ok(`{"list":[{"advertiser_id":"7000000000000000001","advertiser_name":"Shop TT"},{"advertiser_id":"7000000000000000002","advertiser_name":"Khoá"}]}`)
	case "/advertiser/info/":
		if q.Get("advertiser_ids") != `["7000000000000000001","7000000000000000002"]` {
			bad(40002, "advertiser_ids")
			return
		}
		ok(`{"list":[{"advertiser_id":"7000000000000000001","name":"Shop TT","currency":"VND","timezone":"Etc/GMT-7","display_timezone":"Asia/Ho_Chi_Minh","status":"STATUS_ENABLE"},
			{"advertiser_id":"7000000000000000002","name":"Khoá","currency":"USD","status":"STATUS_LIMIT"}]}`)
	case "/campaign/get/":
		c1 := fmt.Sprintf(`{"campaign_id":"811","campaign_name":"Video áo khoác","operation_status":"%s","secondary_status":"CAMPAIGN_STATUS_%s","budget_mode":"BUDGET_MODE_DYNAMIC_DAILY_BUDGET","budget":300000,"objective_type":"WEB_CONVERSIONS"}`, status, status)
		c2 := `{"campaign_id":"812","campaign_name":"Lượt nhấp","operation_status":"ENABLE","secondary_status":"CAMPAIGN_STATUS_ENABLE","budget_mode":"BUDGET_MODE_INFINITE","budget":0,"objective_type":"TRAFFIC"}`
		if f := q.Get("filtering"); f != "" {
			switch f {
			case `{"campaign_ids":["811"]}`:
			case `{"campaign_ids":["812"]}`:
				c1 = c2
			default:
				c1 = ""
			}
			ok(`{"list":[` + c1 + `],"page_info":{"total_page":1}}`)
			return
		}
		if q.Get("page") == "1" {
			ok(`{"list":[` + c1 + `],"page_info":{"total_page":2}}`)
			return
		}
		ok(`{"list":[` + c2 + `],"page_info":{"total_page":2}}`)
	case "/adgroup/get/":
		if f := q.Get("filtering"); f != "" && f != `{"adgroup_ids":["911"]}` {
			ok(`{"list":[],"page_info":{"total_page":1}}`)
			return
		}
		ok(`{"list":[{"campaign_id":"812","adgroup_id":"911","adgroup_name":"Nữ","operation_status":"ENABLE","secondary_status":"ADGROUP_STATUS_AUDIT","budget_mode":"BUDGET_MODE_DAY","budget":150000}],"page_info":{"total_page":1}}`)
	case "/report/integrated/get/":
		if e.tt.noExtra && strings.Contains(q.Get("metrics"), "messaging_") {
			bad(40002, "Invalid metric fields: messaging_total_conversation_tiktok_direct_message")
			return
		}
		if q.Get("data_level") != "AUCTION_ADVERTISER" && !strings.Contains(q.Get("filtering"), "STATUS_ALL") {
			bad(40002, "phải hỏi cả mục đã xoá")
			return
		}
		extra := ""
		if strings.Contains(q.Get("metrics"), "messaging_") {
			extra = `,"onsite_shopping":"1","total_onsite_shopping_value":"200000","web_event_add_to_cart":"9","messaging_total_conversation_tiktok_direct_message":"3","messaging_total_conversation_instant_messaging_app":"-"`
		}
		switch q.Get("dimensions") {
		case `["advertiser_id"]`:
			ok(`{"list":[{"dimensions":{"advertiser_id":"7000000000000000001"},"metrics":{"spend":"90000.00"}}],"page_info":{"total_page":1}}`)
		case `["campaign_id"]`:
			e.tt.ranges = append(e.tt.ranges, q.Get("start_date")+".."+q.Get("end_date"))
			ok(`{"list":[{"dimensions":{"campaign_id":"811"},"metrics":{"campaign_name":"Video áo khoác","spend":"200000.00","impressions":"9000","clicks":"90","complete_payment":"4","total_complete_payment_rate":"800000"` + extra + `}},
				{"dimensions":{"campaign_id":"812"},"metrics":{"spend":"50000","impressions":"100","clicks":"40"}},
				{"dimensions":{"campaign_id":"813"},"metrics":{"campaign_name":"Đã xoá","spend":"30000","impressions":"10","clicks":"0"}}],"page_info":{"total_page":1}}`)
		default:
			ok(`{"list":[{"dimensions":{"adgroup_id":"911"},"metrics":{"campaign_id":"812","adgroup_name":"Nữ","spend":"40000","impressions":"80","clicks":"30"}},
				{"dimensions":{"adgroup_id":"912"},"metrics":{"campaign_id":"812","adgroup_name":"Nhóm đã xoá","spend":"10000","impressions":"20","clicks":"10"}}],"page_info":{"total_page":1}}`)
		}
	case "/identity/get/":
		ok(`{"identity_list":[{"identity_id":"u-1","identity_type":"BC_AUTH_TT","identity_authorized_bc_id":"77","display_name":"Shop","can_push_video":true,"can_pull_video":true},
			{"identity_id":"c1","identity_type":"CUSTOMIZED_USER","display_name":"Tên riêng"}],"page_info":{"total_page":1}}`)
	case "/pixel/list/":
		ok(`{"pixels":[{"pixel_id":"66","pixel_name":"Pixel"}],"page_info":{"total_page":1}}`)
	case "/identity/video/get/":
		if q.Get("identity_authorized_bc_id") != "77" || q.Get("identity_id") != "u-1" {
			bad(40002, "identity")
			return
		}
		ok(`{"video_list":[{"item_id":"7300","text":"Áo mới","video_info":{"poster_url":"https://p/x.jpg"}}],"has_more":false}`)
	case "/tool/region/":
		ok(`{"region_info":[{"location_id":"1562822","name":"Vietnam","parent_id":"0","region_code":"VN","level":"COUNTRY"},{"location_id":"1581129","name":"Hanoi","parent_id":"1562822","region_code":"VN","level":"PROVINCE"},{"location_id":"9","name":"Hanover","parent_id":"8","region_code":"DE","level":"PROVINCE"}]}`)
	case "/file/video/ad/upload/":
		ok(`[{"video_id":"v0abc_1"}]`)
	case "/file/image/ad/upload/":
		ok(`{"image_id":"img/1"}`)
	case "/campaign/create/":
		ok(`{"campaign_id":"820"}`)
	case "/adgroup/create/":
		ok(`{"adgroup_id":"920"}`)
	case "/ad/create/":
		ok(`{"ad_ids":["1020"]}`)
	case "/campaign/status/update/", "/adgroup/status/update/", "/campaign/update/", "/adgroup/update/", "/smart_plus/campaign/status/update/":
		if e.tt.smart != strings.HasPrefix(p, "/smart_plus") {
			bad(40002, "Unsupported campaign type")
			return
		}
		if v, _ := in["operation_status"].(string); v != "" && strings.Contains(p, "campaign") {
			e.tt.status = v
		}
		ok(`{}`)
	default:
		bad(40002, "Unknown path "+p)
	}
}

const ttAcc = "7000000000000000001"

func ttCred(code string) string {
	b, _ := json.Marshal(map[string]string{"app_id": "123", "secret": "s3cret", "code": code})
	return string(b)
}

func TestAdsTikTok(t *testing.T) {
	e := newAdsMgrEnv(t)
	_, tok := e.register("Chủ shop", "a@ads.vn")
	preview := func(cred string) (int, map[string]any) {
		return e.call(tok, "POST", "/api/v1/ads/accounts/preview", map[string]any{"platform": "tiktok", "credentials": []string{cred}})
	}
	for _, bad := range []string{"{}", ttCred(""), `{"app_id":"x","secret":"a","code":"CODE1"}`, ttCred("CODE9")} {
		if code, out := preview(bad); code != 400 {
			t.Fatalf("%s phải bị từ chối: %d %v", bad, code, out)
		}
	}
	// Mã uỷ quyền chỉ đổi được một lần, nhưng xem trước rồi lưu đều phải chạy
	link := ttCred("https://app.vn/ads?auth_code=CODE1&code=CODE1&state=x")
	if code, out := preview(link); code != 200 || listLen(out, "accounts") != 2 {
		t.Fatalf("xem trước: %d %v", code, out)
	}
	id := e.connect(tok, "tiktok", link, ttAcc)
	var a models.AdAccount
	e.db.First(&a, id)
	plain, _ := security.DecryptSecret(a.EncCredential, e.cfg.JWTSecret)
	if e.tt.exchanged != 1 || a.Timezone != "Asia/Ho_Chi_Minh" || strings.Contains(a.EncCredential, "TTtoken") || !strings.Contains(plain, "TTtoken") || strings.Contains(plain, "CODE1") {
		t.Fatalf("đổi mã %d lần, %+v", e.tt.exchanged, a)
	}
	if code, out := preview(ttCred("TTtoken")); code != 200 { // dán thẳng access token
		t.Fatalf("access token: %d %v", code, out)
	}
	base := fmt.Sprintf("/api/v1/ads/accounts/%d", id)

	read := func(path string) (rep adsReportData) {
		t.Helper()
		code, out := e.call(tok, "GET", base+path, nil)
		if code != 200 {
			t.Fatalf("chiến dịch: %d %v", code, out)
		}
		b, _ := json.Marshal(out)
		_ = json.Unmarshal(b, &rep)
		return
	}
	rep := read(adsRange)
	want := AdMetrics{Spend: 280000, Impressions: 9110, Clicks: 130, Messages: 3, Conversions: 5, Value: 1000000, Carts: 9}
	if len(rep.Campaigns) != 3 || rep.Totals != want {
		t.Fatalf("tổng: %+v", rep.Totals)
	}
	c1, c2, c3 := rep.Campaigns[0], rep.Campaigns[1], rep.Campaigns[2]
	if *c1.Budget != 300000 || c1.BudgetKind != "daily" || c1.State != "active" || c3.State != "archived" || c3.Name != "Đã xoá" {
		t.Fatalf("chiến dịch: %+v %+v", c1, c3)
	}
	if c2.Budget != nil || len(c2.Groups) != 2 || c2.Groups[0].State != "review" || *c2.Groups[0].Budget != 150000 || c2.Groups[0].Metrics.Spend != 40000 || c2.Groups[1].State != "archived" {
		t.Fatalf("nhóm: %+v", c2)
	}
	// Tài khoản không có số tin nhắn: vẫn phải ra chi phí
	e.tt.noExtra = true
	if rep = read("/campaigns?from=2026-11-01&to=2026-11-07"); rep.Totals.Spend != 280000 || rep.Totals.Conversions != 4 {
		t.Fatalf("chỉ số cơ bản: %+v", rep.Totals)
	}
	// Quá 365 ngày: chia hai lượt, không trùng ngày
	e.tt.noExtra, e.tt.ranges = false, nil
	if read("/campaigns?from=2025-12-01&to=2026-12-01"); !reflect.DeepEqual(e.tt.ranges, []string{"2025-12-01..2026-11-30", "2026-12-01..2026-12-01"}) {
		t.Fatalf("khoảng ngày: %v", e.tt.ranges)
	}

	post := func(path string, body map[string]any) (int, map[string]any) {
		return e.call(tok, "POST", base+path, body)
	}
	e.writes = nil
	code, out := post("/status", map[string]any{"kind": "campaign", "id": "811", "active": false})
	if it, _ := out["item"].(map[string]any); code != 200 || it["state"] != "paused" || e.writes[0] != `/campaign/status/update/ {"advertiser_id":"`+ttAcc+`","campaign_ids":["811"],"operation_status":"DISABLE"}` {
		t.Fatalf("tắt: %d %v %v", code, out, e.writes)
	}
	e.writes = nil
	if code, _ = post("/budget", map[string]any{"kind": "group", "id": "911", "amount": 200000}); code != 200 || e.writes[0] != `/adgroup/update/ {"adgroup_id":"911","advertiser_id":"`+ttAcc+`","budget":200000}` {
		t.Fatalf("ngân sách nhóm: %d %v", code, e.writes)
	}
	if code, _ = post("/budget", map[string]any{"kind": "campaign", "id": "812", "amount": 200000}); code != 400 {
		t.Fatalf("ngân sách ở nhóm: %d", code)
	}
	if code, _ = post("/delete", map[string]any{"kind": "campaign", "id": "999"}); code != 404 {
		t.Fatalf("chiến dịch của tài khoản khác: %d", code)
	}
	// Smart+ kiểu mới: tự chuyển sang đường dẫn riêng
	e.tt.smart, e.writes = true, nil
	if code, out = post("/status", map[string]any{"kind": "campaign", "id": "811", "active": true}); code != 200 || len(e.writes) != 2 || !strings.HasPrefix(e.writes[1], "/smart_plus/campaign/status/update/") {
		t.Fatalf("Smart+: %d %v %v", code, out, e.writes)
	}
	e.tt.smart = false
	if code, _ = post("/delete", map[string]any{"kind": "campaign", "id": "811"}); code != 200 || !strings.Contains(e.writes[len(e.writes)-1], `"operation_status":"DELETE"`) {
		t.Fatalf("xoá: %d %v", code, e.writes)
	}

	// Hạn mức: PagePilot canh được, nền tảng thì không
	e.h.now = func() time.Time { return time.Date(2026, 12, 25, 3, 0, 0, 0, time.UTC) }
	if code, out = e.call(tok, "GET", base+"/limit", nil); code != 200 || out["spent_day"] != 90000.0 || out["platform"] != nil {
		t.Fatalf("hạn mức: %d %v", code, out)
	}
	if code, _ = e.call(tok, "PUT", base+"/limit/platform", map[string]any{"action": "set", "amount": 1}); code != 400 {
		t.Fatalf("hạn mức nền tảng: %d", code)
	}
}

func TestAdsCreateTikTok(t *testing.T) {
	e := newAdsMgrEnv(t)
	_, tok := e.register("Chủ shop", "a@ads.vn")
	base := fmt.Sprintf("/api/v1/ads/accounts/%d", e.connect(tok, "tiktok", ttCred("TTtoken"), ttAcc))
	e.h.now = func() time.Time { return time.Date(2026, 12, 25, 3, 0, 0, 0, time.UTC) }

	code, out := e.call(tok, "GET", base+"/create-options", nil)
	if code != 200 || listLen(out, "identities") != 2 || listLen(out, "pixels") != 1 {
		t.Fatalf("danh tính: %d %v", code, out)
	}
	ident := out["identities"].([]any)[0].(map[string]any)["id"].(string)
	if code, out = e.call(tok, "GET", base+"/posts?page_id="+strings.ReplaceAll(ident, "|", "%7C"), nil); code != 200 || listLen(out, "posts") != 1 {
		t.Fatalf("video đã đăng: %d %v", code, out)
	}
	if _, out = e.call(tok, "GET", base+"/locations?q=H%C3%A0+N%E1%BB%99i", nil); listLen(out, "places") != 1 || out["places"].([]any)[0].(map[string]any)["name"] != "Hanoi, Vietnam" {
		t.Fatalf("khu vực: %v", out)
	}

	send := func(name string) (int, map[string]any) {
		var b bytes.Buffer
		w := multipart.NewWriter(&b)
		f, _ := w.CreateFormFile("video", name)
		_, _ = f.Write(bytes.Repeat([]byte("video"), 2_000_000)) // vượt 4 MB để đi qua tệp tạm
		_ = w.Close()
		req := httptest.NewRequest("POST", base+"/video", &b)
		req.Header.Set("Content-Type", w.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		e.r.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	if code, out = send("a.exe"); code != 400 {
		t.Fatalf("tệp lạ: %d %v", code, out)
	}
	if code, out = send("Áo khoác.MP4"); code != 200 || out["video_id"] != "v0abc_1" {
		t.Fatalf("tải video: %d %v", code, out)
	}

	d := map[string]any{"goal": "traffic", "name": "Video Tết", "budget": 300000, "url": "https://shop.vn", "identity": ident, "video_id": "v0abc_1", "text": "Áo mới về", "cta": "SHOP_NOW",
		"image": base64.StdEncoding.EncodeToString([]byte("\xff\xd8\xff\xe0 bìa")), "places": []any{map[string]string{"id": "1562822", "type": "country"}}, "age_min": 25, "age_max": 44, "gender": "female", "end_date": "2026-12-31"}
	e.writes = nil
	for _, bad := range []map[string]any{with(d, "text", "Sale 🔥"), with(d, "text", strings.Repeat("ă", 101)), with(d, "name", "Tết ❤️"), with(d, "age_min", 20), with(d, "age_max", 30), with(d, "age_min", 45, "age_max", 34),
		with(d, "identity", "X|1|"), with(d, "video_id", "../a"), with(d, "image", ""), with(d, "goal", "messages"), with(d, "goal", "sales"), with(d, "url", "shop.vn"), with(d, "post_id", "7300", "identity", "CUSTOMIZED_USER|c1|")} {
		if code, out = e.call(tok, "POST", base+"/create", bad); code != 400 || len(e.writes) != 0 {
			t.Fatalf("%v phải bị từ chối: %d %v", bad, code, out)
		}
	}
	code, out = e.call(tok, "POST", base+"/create", d)
	if it, _ := out["item"].(map[string]any); code != 200 || it["id"] != "820" || it["active"] != false || len(e.writes) != 4 {
		t.Fatalf("tạo: %d %v %v", code, out, e.writes)
	}
	need := func(i int, parts ...string) {
		t.Helper()
		for _, p := range parts {
			if !strings.Contains(e.writes[i], p) {
				t.Errorf("thiếu %s trong %s", p, e.writes[i])
			}
		}
	}
	need(0, "/file/image/ad/upload/")
	need(1, "/campaign/create/", `"operation_status":"DISABLE"`, `"budget":300000`, `"budget_optimize_on":true`, `"objective_type":"TRAFFIC"`)
	need(2, "/adgroup/create/", `"campaign_id":"820"`, `"age_groups":["AGE_25_34","AGE_35_44"]`, `"schedule_end_time":"2026-12-31 16:59:59"`, `"location_ids":["1562822"]`, "GENDER_FEMALE", `"operation_status":"ENABLE"`)
	need(3, "/ad/create/", `"adgroup_id":"920"`, `"video_id":"v0abc_1"`, `"image_ids":["img/1"]`, `"dark_post_status":"ON"`, `"identity_authorized_bc_id":"77"`)

	// Bán hàng bằng video đã đăng
	e.writes = nil
	if code, out = e.call(tok, "POST", base+"/create", with(d, "goal", "sales", "pixel_id", "66", "post_id", "7300", "video_id", "", "image", "", "text", "", "age_min", 18, "age_max", 65)); code != 200 || len(e.writes) != 3 {
		t.Fatalf("video đã đăng: %d %v %v", code, out, e.writes)
	}
	need(1, `"optimization_event":"SHOPPING"`, `"pixel_id":"66"`, `"billing_event":"OCPM"`, "AGE_18_24", "AGE_55_100")
	need(2, `"tiktok_item_id":"7300"`)

	// Danh tính tự đặt phải kèm tên hiển thị
	e.writes = nil
	if code, out = e.call(tok, "POST", base+"/create", with(d, "identity", "CUSTOMIZED_USER|c1|")); code != 200 {
		t.Fatalf("danh tính tự đặt: %d %v", code, out)
	}
	need(3, `"display_name":"Tên riêng"`)

	// Hỏng giữa chừng: xoá chiến dịch dở dang và nói đúng lý do
	e.writes, e.tt.failAt = nil, "/adgroup/create/"
	code, out = e.call(tok, "POST", base+"/create", d)
	if last := e.writes[len(e.writes)-1]; code == 200 || !strings.Contains(fmt.Sprint(out["error"]), "Budget is too low") || !strings.Contains(last, `"campaign_ids":["820"]`) || !strings.Contains(last, "DELETE") {
		t.Fatalf("phải dọn: %d %v %v", code, out, e.writes)
	}
}

// Nhiều mã một lần: gộp tài khoản, mã hỏng không chặn mã tốt, mỗi tài khoản giữ đúng mã của nó.
func TestAdsManyTokens(t *testing.T) {
	e := newAdsMgrEnv(t)
	_, tok := e.register("Chủ shop", "a@ads.vn")
	creds := []string{"EAAtoken", "hỏng", "EAAsecond", " EAAtoken "}
	body := map[string]any{"platform": "meta", "credentials": creds}
	code, out := e.call(tok, "POST", "/api/v1/ads/accounts/preview", body)
	if code != 200 || listLen(out, "accounts") != 3 || listLen(out, "errors") != 1 || out["errors"].([]any)[0].(map[string]any)["index"] != 2.0 {
		t.Fatalf("xem trước: %d %v", code, out)
	}
	for _, v := range out["accounts"].([]any) {
		if v.(map[string]any)["usable"] != true {
			t.Fatalf("901 mở được bằng mã thứ hai: %v", v)
		}
	}
	if code, out = e.call(tok, "POST", "/api/v1/ads/accounts", map[string]any{"platform": "meta", "credentials": creds, "ids": []string{"900", "901", "902"}}); code != 201 || out["connected"] != 3.0 {
		t.Fatalf("lưu: %d %v", code, out)
	}
	var list []models.AdAccount
	e.db.Order("external_id").Find(&list)
	for i, want := range []string{"EAAtoken", "EAAsecond", "EAAsecond"} {
		if got, _ := security.DecryptSecret(list[i].EncCredential, e.cfg.JWTSecret); got != want {
			t.Errorf("%s giữ mã %s, phải là %s", list[i].ExternalID, got, want)
		}
	}
	if code, _ = e.call(tok, "POST", "/api/v1/ads/accounts/preview", map[string]any{"platform": "meta", "credentials": []string{"x", "y"}}); code != 400 {
		t.Fatalf("mọi mã đều hỏng: %d", code)
	}
	many := make([]string, 21)
	for i := range many {
		many[i] = fmt.Sprint("m", i)
	}
	if code, _ = e.call(tok, "POST", "/api/v1/ads/accounts/preview", map[string]any{"platform": "meta", "credentials": many}); code != 400 {
		t.Fatalf("quá nhiều mã: %d", code)
	}
}
