package handlers

// Test trang Quảng cáo với máy chủ Facebook / Google giả: kết nối, gộp số liệu, bật / tắt, ngân sách, phân tách khách hàng.
//   TEST_DATABASE_URL=... go test ./internal/handlers -run '^TestAds' -p 1 -v

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"fb-multipage-crm/internal/middleware"
	"fb-multipage-crm/internal/models"
)

type adsMgrEnv struct {
	*tenEnv
	h        *AdsHandler
	writes   []string // mọi lệnh ghi mà nền tảng giả nhận được
	reads    int
	status   string // trạng thái chiến dịch Meta 111
	budget   string
	fail     string // khác rỗng: Meta trả lỗi này cho mọi yêu cầu
	cap      string // hạn mức tài khoản Meta, theo đơn vị nhỏ nhất
	spent    string // số tiền tài khoản Meta đã tiêu
	anyRange bool   // số liệu trả cho mọi khoảng ngày
	failAt   string // Meta trả lỗi khi ghi vào đường dẫn kết thúc bằng chuỗi này
	tt       ttFake
	hangUp   bool   // cắt kết nối khi có lệnh ghi
	key      string // tệp JSON tài khoản dịch vụ Google
}

func newAdsMgrEnv(t *testing.T) *adsMgrEnv {
	e := &adsMgrEnv{tenEnv: newTenEnv(t), status: "ACTIVE", budget: "200000"}
	e.h = NewAdsHandler(e.db, e.cfg, nil)
	e.db.Exec("TRUNCATE ad_accounts, ad_changes, ad_alerts RESTART IDENTITY")
	g := e.r.Group("/api/v1/ads", middleware.JWTAuth(e.cfg.JWTSecret), middleware.Tenancy(e.db, true), middleware.OwnerOnly())
	g.GET("/accounts", e.h.ListAccounts)
	g.POST("/accounts/preview", e.h.Preview)
	g.POST("/accounts", e.h.Connect)
	g.DELETE("/accounts/:id", e.h.Disconnect)
	g.GET("/accounts/:id/campaigns", e.h.Campaigns)
	g.POST("/accounts/:id/status", e.h.SetStatus)
	g.POST("/accounts/:id/budget", e.h.SetBudget)
	g.GET("/accounts/:id/create-options", e.h.CreateOptions)
	g.GET("/accounts/:id/locations", e.h.Locations)
	g.GET("/accounts/:id/posts", e.h.Posts)
	g.POST("/accounts/:id/video", e.h.UploadVideo)
	g.POST("/accounts/:id/create", e.h.Create)
	g.POST("/accounts/:id/delete", e.h.Delete)
	g.GET("/accounts/:id/limit", e.h.GetLimit)
	g.PUT("/accounts/:id/limit", e.h.SaveLimit)
	g.PUT("/accounts/:id/limit/platform", e.h.SavePlatformLimit)
	g.GET("/currency", e.h.GetCurrency)
	g.PUT("/currency", e.h.SaveCurrency)
	g.GET("/changes", e.h.Changes)
	g.GET("/analysis", e.h.Analysis)
	g.PUT("/alert", e.h.SaveAlert)
	g.POST("/alert/bot", e.h.ConnectBot)
	g.DELETE("/alert/bot", e.h.RemoveBot)
	g.POST("/alert/chats", e.h.FindChats)

	pk, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(pk)
	b, _ := json.Marshal(map[string]string{"type": "service_account", "client_email": "ads@x.iam.gserviceaccount.com", "private_key_id": "k1",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})), "token_uri": "http://169.254.169.254/evil"})
	e.key = string(b)

	meta := httptest.NewServer(http.HandlerFunc(e.meta))
	google := httptest.NewServer(http.HandlerFunc(e.google))
	tiktok := httptest.NewServer(http.HandlerFunc(e.tiktok))
	oldM, oldG, oldT, oldTT := metaAdsBase, googleAdsBase, googleTokenURL, tiktokAdsBase
	metaAdsBase, googleAdsBase, googleTokenURL, tiktokAdsBase = meta.URL, google.URL, google.URL+"/token", tiktok.URL
	t.Cleanup(func() {
		meta.Close()
		google.Close()
		tiktok.Close()
		metaAdsBase, googleAdsBase, googleTokenURL, tiktokAdsBase = oldM, oldG, oldT, oldTT
	})
	importLimiter.Lock()
	importLimiter.hits = map[uint][]time.Time{}
	importLimiter.Unlock()
	return e
}

func (e *adsMgrEnv) meta(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") == "Bearer EAAsecond" && r.URL.Path == "/me/adaccounts" { // người khác, có một tài khoản chung với EAAtoken
		fmt.Fprint(w, `{"data":[{"account_id":"900","name":"Shop VN","currency":"VND","account_status":1},{"account_id":"901","name":"Mở lại","currency":"USD","account_status":1},{"account_id":"902","name":"Shop US","currency":"USD","account_status":1}]}`)
		return
	}
	if r.Header.Get("Authorization") != "Bearer EAAtoken" || strings.Contains(r.URL.RawQuery, "EAAtoken") {
		w.WriteHeader(400)
		fmt.Fprint(w, `{"error":{"message":"Invalid OAuth access token","code":190}}`)
		return
	}
	if e.fail != "" {
		w.WriteHeader(400)
		fmt.Fprint(w, e.fail)
		return
	}
	if r.Method == http.MethodDelete {
		e.writes = append(e.writes, "DELETE "+r.URL.Path)
		fmt.Fprint(w, `{"success":true}`)
		return
	}
	if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/act_900/") {
		_ = r.ParseForm()
		e.writes = append(e.writes, r.URL.Path+" "+r.PostForm.Encode())
		if e.failAt != "" && strings.HasSuffix(r.URL.Path, e.failAt) {
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":{"message":"Invalid parameter","error_user_msg":"Ngân sách quá thấp","code":100}}`)
			return
		}
		switch r.URL.Path {
		case "/act_900/adimages":
			fmt.Fprint(w, `{"images":{"bytes":{"hash":"h4sh"}}}`)
		case "/act_900/campaigns":
			fmt.Fprint(w, `{"id":"3001"}`)
		default:
			fmt.Fprint(w, `{"id":"3002"}`)
		}
		return
	}
	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		e.writes = append(e.writes, r.URL.Path+" "+r.PostForm.Encode())
		if v := r.PostForm.Get("status"); v != "" {
			e.status = v
		}
		if v := r.PostForm.Get("spend_cap"); v != "" {
			e.cap = v
		}
		if r.PostForm.Get("spend_cap_action") == "delete" {
			e.cap = "0"
		}
		if v := r.PostForm.Get("daily_budget"); v != "" {
			e.budget = v
		}
		if e.hangUp {
			panic(http.ErrAbortHandler)
		}
		fmt.Fprint(w, `{"success":true}`)
		return
	}
	e.reads++
	switch r.URL.Path {
	case "/me/adaccounts":
		fmt.Fprint(w, `{"data":[{"account_id":"900","name":"Shop VN","currency":"VND","account_status":1},{"account_id":"901","name":"Đã khoá","currency":"USD","account_status":2}]}`)
	case "/me/accounts":
		fmt.Fprint(w, `{"data":[{"id":"55","name":"Shop"}]}`)
	case "/act_900/adspixels":
		fmt.Fprint(w, `{"data":[{"id":"66","name":"Pixel"}]}`)
	case "/search":
		fmt.Fprint(w, `{"data":[{"key":"2712","name":"Hà Nội","type":"region","country_name":"Vietnam"},{"key":"x","name":"Khu phố","type":"subcity"}]}`)
	case "/55":
		fmt.Fprint(w, `{"id":"55","access_token":"EAAtoken"}`)
	case "/55/published_posts":
		fmt.Fprint(w, `{"data":[{"id":"55_7","message":"Áo mới về","created_time":"2026-12-01T00:00:00+0000"}]}`)
	case "/act_900/campaigns": // hai trang
		if r.URL.Query().Get("after") == "" {
			fmt.Fprintf(w, `{"data":[{"id":"111","name":"Tin nhắn","status":"%s","effective_status":"%s","daily_budget":"%s"}],"paging":{"next":"http://x/","cursors":{"after":"c1"}}}`, e.status, e.status, e.budget)
			return
		}
		fmt.Fprint(w, `{"data":[{"id":"112","name":"Bán hàng","status":"ACTIVE","effective_status":"ACTIVE"}]}`)
	case "/act_900/adsets":
		fmt.Fprint(w, `{"data":[{"id":"211","campaign_id":"111","name":"A","status":"ACTIVE","effective_status":"CAMPAIGN_PAUSED"},
			{"id":"212","campaign_id":"112","name":"B","status":"ACTIVE","effective_status":"PENDING_REVIEW","daily_budget":"150000"}]}`)
	case "/act_900":
		fmt.Fprintf(w, `{"id":"act_900","spend_cap":"%s","amount_spent":"70000"}`, e.cap)
	case "/act_900/insights":
		if r.URL.Query().Get("level") == "account" {
			fmt.Fprintf(w, `{"data":[{"spend":"%s"}]}`, e.spent)
			return
		}
		if !e.anyRange && r.URL.Query().Get("time_range") != `{"since":"2026-12-01","until":"2026-12-07"}` {
			w.WriteHeader(400)
			return
		}
		fmt.Fprint(w, `{"data":[
			{"campaign_id":"111","campaign_name":"Tin nhắn","adset_id":"211","adset_name":"A","spend":"100000","impressions":"5000","clicks":"50","actions":[{"action_type":"onsite_conversion.messaging_conversation_started_7d","value":"8"}]},
			{"campaign_id":"112","campaign_name":"Bán hàng","adset_id":"212","adset_name":"B","spend":"200000","impressions":"9000","clicks":"90","inline_link_clicks":"60",
			 "actions":[{"action_type":"add_to_cart","value":"9"},{"action_type":"omni_add_to_cart","value":"9"},{"action_type":"lead","value":"3"},{"action_type":"purchase","value":"4"},{"action_type":"omni_purchase","value":"4"},{"action_type":"offsite_conversion.fb_pixel_purchase","value":"4"}],
			 "action_values":[{"action_type":"omni_purchase","value":"800000"}]},
			{"campaign_id":"112","campaign_name":"Bán hàng","adset_id":"213","adset_name":"Nhóm đã xoá","spend":"50000","impressions":"100","clicks":"1"},
			{"campaign_id":"113","campaign_name":"Cũ","adset_id":"219","adset_name":"Z","spend":"30000","impressions":"10","clicks":"0"}]}`)
	case "/111":
		fmt.Fprintf(w, `{"id":"111","name":"Tin nhắn","account_id":"900","status":"%s","effective_status":"%s","daily_budget":"%s"}`, e.status, e.status, e.budget)
	case "/112":
		fmt.Fprint(w, `{"id":"112","name":"Bán hàng","account_id":"900","status":"ACTIVE","effective_status":"ACTIVE"}`)
	case "/999": // cùng token nhưng thuộc tài khoản quảng cáo khác
		fmt.Fprint(w, `{"id":"999","name":"Khác","account_id":"555","status":"ACTIVE","effective_status":"ACTIVE","daily_budget":"1"}`)
	default:
		w.WriteHeader(404)
		fmt.Fprint(w, `{"error":{"message":"Unknown path","code":100}}`)
	}
}

func (e *adsMgrEnv) google(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	body, login := string(b), r.Header.Get("login-customer-id")
	if r.URL.Path == "/token" {
		fmt.Fprint(w, `{"access_token":"ya29.x","expires_in":3600}`)
		return
	}
	if r.Header.Get("Authorization") != "Bearer ya29.x" {
		w.WriteHeader(401)
		return
	}
	switch p := r.URL.Path; {
	case p == "/customers:listAccessibleCustomers":
		fmt.Fprint(w, `{"resourceNames":["customers/500"]}`)
	case p == "/customers/500/googleAds:search" && strings.Contains(body, "FROM customer "):
		fmt.Fprint(w, `{"results":[{"customer":{"id":"500","manager":true,"status":"ENABLED"}}]}`)
	case p == "/customers/500/googleAds:search" && login == "500":
		fmt.Fprint(w, `{"results":[{"customerClient":{"id":"600","descriptiveName":"Google VN","currencyCode":"VND","status":"ENABLED"}}]}`)
	case login != "500":
		w.WriteHeader(403)
		fmt.Fprint(w, `{"error":{"code":403,"message":"The caller does not have permission","status":"PERMISSION_DENIED"}}`)
	case p == "/geoTargetConstants:suggest":
		fmt.Fprint(w, `{"geoTargetConstantSuggestions":[{"geoTargetConstant":{"id":"1028580","name":"Hanoi","canonicalName":"Hanoi,Vietnam","status":"ENABLED"}}]}`)
	case strings.HasSuffix(p, "googleAds:mutate"):
		e.writes = append(e.writes, p+" "+strings.TrimSpace(body))
		fmt.Fprint(w, `{"mutateOperationResponses":[{"campaignBudgetResult":{"resourceName":"customers/600/campaignBudgets/5"}},{"campaignResult":{"resourceName":"customers/600/campaigns/77"}}]}`)
	case strings.HasSuffix(p, ":mutate"):
		e.writes = append(e.writes, p+" "+strings.TrimSpace(body))
		fmt.Fprint(w, `{"results":[{}]}`)
	case strings.Contains(body, "metrics."):
		fmt.Fprint(w, `{"results":[{"campaign":{"id":"71","name":"Search"},"metrics":{"costMicros":"120000000000","impressions":"300","clicks":"30","conversions":2.5,"conversionsValue":240000}},
			{"campaign":{"id":"79","name":"Đã xoá, không có số liệu"},"metrics":{"costMicros":"0"}}]}`)
	default:
		all := []string{
			`{"campaign":{"id":"71","name":"Search","status":"ENABLED","primaryStatus":"ELIGIBLE"},"campaignBudget":{"resourceName":"customers/600/campaignBudgets/8","amountMicros":"100000000000","period":"DAILY"}}`,
			`{"campaign":{"id":"72","name":"Shared","status":"PAUSED"},"campaignBudget":{"resourceName":"customers/600/campaignBudgets/9","amountMicros":"50000000000","period":"DAILY","explicitlyShared":true}}`,
		}
		if strings.Contains(body, "campaign.id = 71") {
			all = all[:1]
		} else if strings.Contains(body, "campaign.id = 72") {
			all = all[1:]
		}
		fmt.Fprintf(w, `{"results":[%s]}`, strings.Join(all, ","))
	}
}

func (e *adsMgrEnv) connect(tok, platform, cred string, ids ...string) uint {
	e.t.Helper()
	if code, out := e.call(tok, "POST", "/api/v1/ads/accounts", map[string]any{"platform": platform, "credential": cred, "ids": ids}); code != 201 {
		e.t.Fatalf("kết nối: %d %v", code, out)
	}
	var a models.AdAccount
	e.db.Where("platform = ? AND external_id = ?", platform, ids[0]).Order("id DESC").First(&a)
	return a.ID
}

const adsRange = "/campaigns?from=2026-12-01&to=2026-12-07"

func TestAdsMeta(t *testing.T) {
	e := newAdsMgrEnv(t)
	_, tok := e.register("Chủ shop", "a@ads.vn")

	code, out := e.call(tok, "POST", "/api/v1/ads/accounts/preview", map[string]any{"platform": "meta", "credential": "EAAtoken"})
	if code != 200 || listLen(out, "accounts") != 2 {
		t.Fatalf("xem trước: %d %v", code, out)
	}
	if code, out := e.call(tok, "POST", "/api/v1/ads/accounts", map[string]any{"platform": "meta", "credential": "EAAtoken", "ids": []string{"12345"}}); code != 400 {
		t.Fatalf("tài khoản ngoài token phải bị từ chối: %d %v", code, out)
	}
	id := e.connect(tok, "meta", "EAAtoken", "900")
	e.connect(tok, "meta", "EAAtoken", "900") // nối lại không tạo bản thứ hai
	var a models.AdAccount
	var n int64
	e.db.Model(&models.AdAccount{}).Count(&n)
	if e.db.First(&a, id); n != 1 || strings.Contains(a.EncCredential, "EAAtoken") {
		t.Fatalf("số tài khoản %d, token phải được mã hoá", n)
	}
	base := fmt.Sprintf("/api/v1/ads/accounts/%d", id)

	code, out = e.call(tok, "GET", base+adsRange, nil)
	if code != 200 {
		t.Fatalf("chiến dịch: %d %v", code, out)
	}
	b, _ := json.Marshal(out)
	var rep adsReportData
	_ = json.Unmarshal(b, &rep)
	if len(rep.Campaigns) != 3 || rep.Totals.Spend != 380000 || rep.Totals.Messages != 8 || rep.Totals.Conversions != 4 || rep.Totals.Value != 800000 {
		t.Fatalf("tổng: %+v", rep)
	}
	if rep.Totals.LinkClicks != 60 || rep.Totals.Leads != 3 || rep.Totals.Carts != 9 {
		t.Fatalf("nhấp đường dẫn, khách tiềm năng, giỏ hàng: %+v", rep.Totals)
	}
	c1, c2, c3 := rep.Campaigns[0], rep.Campaigns[1], rep.Campaigns[2]
	if c1.Budget == nil || *c1.Budget != 200000 || c1.Groups[0].State != "paused" {
		t.Fatalf("VND không chia 100: %+v", c1)
	}
	if c2.Budget != nil || len(c2.Groups) != 2 || *c2.Groups[0].Budget != 150000 || c2.Groups[0].State != "review" || c2.Groups[1].State != "archived" || c2.Metrics.Spend != 250000 {
		t.Fatalf("ngân sách ở nhóm: %+v", c2)
	}
	if c3.State != "archived" || c3.Metrics.Spend != 30000 {
		t.Fatalf("chiến dịch đã xoá vẫn phải hiện chi phí: %+v", c3)
	}
	reads := e.reads
	e.call(tok, "GET", base+adsRange+"&refresh=1", nil)
	if e.reads != reads {
		t.Fatal("làm mới dồn dập phải dùng bộ đệm")
	}

	// tắt
	code, out = e.call(tok, "POST", base+"/status", map[string]any{"kind": "campaign", "id": "111", "active": false})
	if it, _ := out["item"].(map[string]any); code != 200 || it["state"] != "paused" || len(e.writes) != 1 || e.writes[0] != "/111 status=PAUSED" {
		t.Fatalf("tắt: %d %v %v", code, out, e.writes)
	}
	if _, out = e.call(tok, "GET", base+adsRange, nil); out["campaigns"].([]any)[0].(map[string]any)["active"] != false {
		t.Fatal("bộ đệm phải bị xoá sau khi đổi")
	}
	// ngân sách: gõ thừa số 0 bị chặn tới khi xác nhận
	code, out = e.call(tok, "POST", base+"/budget", map[string]any{"kind": "campaign", "id": "111", "amount": 2500000})
	if code != 409 || out["code"] != "confirm_big" || len(e.writes) != 1 {
		t.Fatalf("tăng quá nhiều: %d %v", code, out)
	}
	code, _ = e.call(tok, "POST", base+"/budget", map[string]any{"kind": "campaign", "id": "111", "amount": 300000})
	if code != 200 || e.writes[1] != "/111 daily_budget=300000" {
		t.Fatalf("đổi ngân sách: %d %v", code, e.writes)
	}
	for _, bad := range []map[string]any{
		{"kind": "campaign", "id": "112", "amount": 100000}, // ngân sách đặt ở nhóm
		{"kind": "campaign", "id": "999", "amount": 1},      // tài khoản quảng cáo khác
		{"kind": "campaign", "id": "111/../999", "amount": 1},
		{"kind": "campaign", "id": "111", "amount": 0},
		{"kind": "campaign", "id": "111", "amount": -5},
	} {
		if code, out := e.call(tok, "POST", base+"/budget", bad); code == 200 || len(e.writes) != 2 {
			t.Fatalf("%v phải bị từ chối: %d %v", bad, code, out)
		}
	}
	// mất mạng khi đang ghi: báo "chưa chắc" và vẫn có trong nhật ký
	e.hangUp = true
	code, out = e.call(tok, "POST", base+"/budget", map[string]any{"kind": "campaign", "id": "111", "amount": 310000})
	if code != 502 || !strings.Contains(fmt.Sprint(out["error"]), "chưa chắc") {
		t.Fatalf("mất mạng: %d %v", code, out)
	}
	if _, out = e.call(tok, "GET", "/api/v1/ads/changes", nil); listLen(out, "changes") != 3 {
		t.Fatalf("nhật ký: %v", out)
	}
	// lỗi token / giới hạn: không được trả 401 (giao diện sẽ đăng xuất khách)
	e.hangUp = false
	for body, want := range map[string]int{`{"error":{"message":"expired","code":190}}`: 400, `{"error":{"message":"limit","code":80004}}`: 429, `{"error":{"message":"perm","code":200}}`: 400} {
		e.fail = body
		if code, out := e.call(tok, "GET", base+"/campaigns?from=2026-11-01&to=2026-11-02", nil); code != want {
			t.Fatalf("%s → %d %v", body, code, out)
		}
	}
}

func TestAdsGoogle(t *testing.T) {
	e := newAdsMgrEnv(t)
	_, tok := e.register("Chủ shop", "a@ads.vn")
	if code, _ := e.call(tok, "POST", "/api/v1/ads/accounts/preview", map[string]any{"platform": "google", "credential": "{}"}); code != 400 {
		t.Fatalf("khoá sai: %d", code)
	}
	id := e.connect(tok, "google", e.key, "600") // nằm trong tài khoản quản lý 500
	base := fmt.Sprintf("/api/v1/ads/accounts/%d", id)
	code, out := e.call(tok, "GET", base+adsRange, nil)
	if code != 200 || listLen(out, "campaigns") != 2 {
		t.Fatalf("chiến dịch: %d %v", code, out)
	}
	tot := out["totals"].(map[string]any)
	if tot["spend"] != 120000.0 || tot["conversions"] != 2.5 || tot["value"] != 240000.0 {
		t.Fatalf("tổng: %v", tot)
	}
	if code, out = e.call(tok, "POST", base+"/budget", map[string]any{"kind": "campaign", "id": "71", "amount": 150000}); code != 200 {
		t.Fatalf("ngân sách: %d %v", code, out)
	}
	if code, out = e.call(tok, "POST", base+"/status", map[string]any{"kind": "campaign", "id": "72", "active": true}); code != 200 {
		t.Fatalf("bật: %d %v", code, out)
	}
	if len(e.writes) != 2 || !strings.Contains(e.writes[0], `/campaignBudgets:mutate`) || !strings.Contains(e.writes[0], `"amountMicros":"150000000000"`) ||
		!strings.Contains(e.writes[0], `campaignBudgets/8`) || !strings.Contains(e.writes[1], `"status":"ENABLED"`) {
		t.Fatalf("lệnh ghi: %v", e.writes)
	}
	if code, _ = e.call(tok, "POST", base+"/budget", map[string]any{"kind": "campaign", "id": "72", "amount": 60000}); code != 400 || len(e.writes) != 2 {
		t.Fatalf("ngân sách dùng chung phải bị chặn: %d", code)
	}
}

func TestAdsTenancy(t *testing.T) {
	e := newAdsMgrEnv(t)
	aID, aTok := e.register("Admin", "admin@ads.vn") // tài khoản đầu tiên là admin
	bID, bTok := e.register("Khách B", "b@ads.vn")
	_ = aID
	id := e.connect(bTok, "meta", "EAAtoken", "900")
	base := fmt.Sprintf("/api/v1/ads/accounts/%d", id)
	if code, _ := e.call(aTok, "GET", base+adsRange, nil); code != 404 {
		t.Fatalf("tài khoản khác không được xem: %d", code)
	}
	if code, _ := e.call(aTok, "DELETE", base, nil); code != 404 {
		t.Fatalf("tài khoản khác không được gỡ: %d", code)
	}
	view := []string{"X-Workspace", fmt.Sprint(bID)}
	if code, _ := e.call(aTok, "GET", base+adsRange, nil, view...); code != 200 {
		t.Fatalf("admin xem như khách: %d", code)
	}
	if code, _ := e.call(aTok, "POST", base+"/status", map[string]any{"kind": "campaign", "id": "111", "active": false}, view...); code != 403 || len(e.writes) != 0 {
		t.Fatalf("xem như khách chỉ được đọc: %d", code)
	}
	if code, out := e.call(bTok, "POST", "/api/v1/team", map[string]any{"full_name": "NV", "email": "nv@ads.vn", "password": "matkhau1", "features": models.AllFeatures}); code != 201 {
		t.Fatalf("tạo nhân viên: %d %v", code, out)
	}
	_, sTok := e.login("nv@ads.vn", "matkhau1")
	if code, _ := e.call(sTok, "GET", "/api/v1/ads/accounts", nil); code != 403 {
		t.Fatalf("nhân viên không được vào: %d", code)
	}
}
