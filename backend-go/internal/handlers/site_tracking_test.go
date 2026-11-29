package handlers

// Test theo dõi quảng cáo: cài đặt, gửi đơn thật về Meta Conversions API / GA4 (máy chủ giả, không ra mạng), đồng ý cookie.
//   TEST_DATABASE_URL=postgres://fbcrm:fbcrm_secret_password@localhost:5432/fbcrm_test?sslmode=disable go test ./internal/handlers -run Tracking -v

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

	"fb-multipage-crm/internal/models"

	"github.com/gin-gonic/gin"
)

// fakeAds giả lập Meta Graph + GA4: ghi lại mọi yêu cầu đến.
type fakeAds struct {
	mu         sync.Mutex
	meta       []map[string]any // body JSON của từng lần gọi Conversions API
	metaQuery  []string
	ga4        []map[string]any
	ga4Paths   []string
	metaStatus int
	metaBody   string
}

func newFakeAds(t *testing.T) *fakeAds {
	t.Helper()
	f := &fakeAds{metaStatus: 200, metaBody: `{"events_received":1,"fbtrace_id":"TRACE"}`}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case strings.HasPrefix(r.URL.Path, "/v21.0/"):
			f.meta = append(f.meta, body)
			f.metaQuery = append(f.metaQuery, r.URL.RawQuery)
			w.WriteHeader(f.metaStatus)
			_, _ = w.Write([]byte(f.metaBody))
		case r.URL.Path == "/debug/mp/collect":
			f.ga4Paths = append(f.ga4Paths, r.URL.Path)
			f.ga4 = append(f.ga4, body)
			_, _ = w.Write([]byte(`{"validationMessages":[]}`))
		case r.URL.Path == "/mp/collect":
			f.ga4Paths = append(f.ga4Paths, r.URL.Path)
			f.ga4 = append(f.ga4, body)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	oldMeta, oldGA, oldWait := metaGraphBase, ga4Base, adsRetryWait
	metaGraphBase, ga4Base, adsRetryWait = srv.URL+"/v21.0", srv.URL, 0
	t.Cleanup(func() {
		srv.Close()
		metaGraphBase, ga4Base, adsRetryWait = oldMeta, oldGA, oldWait
	})
	return f
}

func (f *fakeAds) counts() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.meta), len(f.ga4)
}

type trackEnv struct {
	*productEnv
	ads *fakeAds
	tt  *testing.T
}

func newTrackEnv(t *testing.T) *trackEnv {
	t.Helper()
	e := newProductEnv(t)
	e.db.Exec("TRUNCATE site_trackings RESTART IDENTITY")
	adm := e.r.Group("/api/v1/storefront", func(c *gin.Context) { c.Set("user_id", uint(7)) })
	adm.GET("/sites/:id/tracking", e.h.GetTracking)
	adm.PUT("/sites/:id/tracking", e.h.SaveTracking)
	adm.POST("/sites/:id/tracking/test", e.h.TestTracking)
	e.r.GET("/api/v1/storefront/public/tracking", e.h.PublicTracking)
	return &trackEnv{productEnv: e, ads: newFakeAds(t), tt: t}
}

func (e *trackEnv) req(method, path string, body any, hdr map[string]string) (*httptest.ResponseRecorder, map[string]any) {
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	r := httptest.NewRequest(method, path, rd)
	r.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	e.r.ServeHTTP(w, r)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w, out
}

func (e *trackEnv) trackingURL() string {
	return "/api/v1/storefront/sites/" + itoa(e.sf.ID) + "/tracking"
}

func itoa(n uint) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// configure lưu cài đặt đầy đủ (Meta + GA4) qua API thật
func (e *trackEnv) configure(consent string) {
	e.t().Helper()
	w, out := e.req("PUT", e.trackingURL(), map[string]any{
		"meta_pixel_id": "123456789012", "meta_capi_token": "EAAGtoken1234567890abcdefghij", "meta_test_code": "TEST12345",
		"ga4_id": "G-ABC123XYZ9", "ga4_secret": "secret_abcdef12", "gads_id": "AW-111222333", "gads_label": "AbCdEf_123",
		"consent_mode": consent,
	}, nil)
	if w.Code != 200 {
		e.t().Fatalf("lưu cài đặt: %d %v", w.Code, out)
	}
}

func (e *trackEnv) t() *testing.T { return e.tt }

func (e *trackEnv) order(attr map[string]any, method string) (string, uint) {
	e.t().Helper()
	p := models.Product{StorefrontID: e.sf.ID, Name: "Áo thử", Price: 150000, Stock: -1, IsActive: true}
	e.db.Create(&p)
	body := map[string]any{
		"slug": "test-shop", "items": []map[string]any{{"product_id": p.ID, "qty": 2}},
		"customer_name": "Nguyễn Văn An", "phone": "0912 345 678", "email": "  An@Example.COM ", "address": "1 Đường A", "payment_method": method,
	}
	if attr != nil {
		body["attr"] = attr
	}
	w, out := e.req("POST", "/api/v1/storefront/public/orders", body, map[string]string{"User-Agent": "Mozilla/5.0 TestBrowser"})
	if w.Code != 201 {
		e.t().Fatalf("đặt hàng: %d %v", w.Code, out)
	}
	var o ShopOrder
	e.db.Where("code = ?", out["code"]).First(&o)
	return o.Code, o.ID
}

func (e *trackEnv) waitState(id uint, want string) ShopOrder {
	e.t().Helper()
	var o ShopOrder
	for i := 0; i < 100; i++ {
		e.db.First(&o, id)
		if o.AdsSent == want {
			return o
		}
		time.Sleep(30 * time.Millisecond)
	}
	e.t().Fatalf("đơn %d: ads_sent = %q (log %q), muốn %q", id, o.AdsSent, o.AdsLog, want)
	return o
}

func TestTrackingHashingHelpers(t *testing.T) {
	if got, want := hashPhone("0912 345 678"), sha256Hex("84912345678"); got != want {
		t.Errorf("SĐT VN: %s != %s", got, want)
	}
	if hashPhone("+84 912.345.678") != sha256Hex("84912345678") {
		t.Error("+84 phải ra cùng kết quả với 0...")
	}
	if hashPhone("+1 (415) 555-2671") != sha256Hex("14155552671") {
		t.Error("số quốc tế phải giữ nguyên mã nước")
	}
	if hashPhone("123") != "" {
		t.Error("số quá ngắn phải bị bỏ")
	}
	if hashEmail("  An@Example.COM ") != sha256Hex("an@example.com") || hashEmail("khong-co-a-cong") != "" {
		t.Error("email")
	}
	if f, l := splitName("Nguyễn Văn An"); f != "An" || l != "Nguyễn" {
		t.Errorf("tách tên: %q %q", f, l)
	}
	a := cleanAttr(&orderAttr{Fbc: "fb.1.1700000000000.AbC<script>", Gclid: "ab c/d?e", URL: "https://shop.vn/checkout?x=secret#frag", Consent: true}, "1.2.3.4", "UA")
	if a.Fbc != "fb.1.1700000000000.AbCscript" || a.Gclid != "abcde" || a.URL != "https://shop.vn/checkout" || a.IP != "1.2.3.4" {
		t.Errorf("làm sạch: %+v", a)
	}
	if bad := cleanAttr(&orderAttr{URL: "javascript:alert(1)"}, "", ""); bad.URL != "" {
		t.Errorf("URL lạ phải bị bỏ: %q", bad.URL)
	}
}

func TestTrackingSettingsValidationAndSecrets(t *testing.T) {
	e := newTrackEnv(t)
	for name, body := range map[string]map[string]any{
		"pixel sai":         {"meta_pixel_id": "abc"},
		"ga4 sai":           {"ga4_id": "UA-123"},
		"gads sai":          {"gads_id": "123"},
		"nhãn thiếu mã":     {"gads_label": "AbCdEf_123"},
		"token thiếu pixel": {"meta_capi_token": "EAAGtoken1234567890abcdefghij"},
		"cookie sai":        {"consent_mode": "maybe"},
		"mã tuỳ chỉnh khi chưa có tên miền riêng": {"head_code": "<script>alert(1)</script>"},
	} {
		if w, out := e.req("PUT", e.trackingURL(), body, nil); w.Code != 400 {
			t.Errorf("%s: phải 400, được %d %v", name, w.Code, out)
		}
	}
	e.configure("auto")
	w, out := e.req("GET", e.trackingURL(), nil, nil)
	if w.Code != 200 || out["meta_token_set"] != true || out["ga4_secret_set"] != true {
		t.Fatalf("GET: %d %v", w.Code, out)
	}
	if strings.Contains(w.Body.String(), "EAAGtoken") || strings.Contains(w.Body.String(), "secret_abcdef12") {
		t.Fatal("khoá bí mật không được trả về trình duyệt")
	}
	// Lưu lại với khoá để trống = giữ khoá cũ
	if w, out = e.req("PUT", e.trackingURL(), map[string]any{"meta_pixel_id": "123456789012", "ga4_id": "G-ABC123XYZ9", "consent_mode": "off"}, nil); w.Code != 200 || out["meta_token_set"] != true {
		t.Fatalf("giữ khoá: %d %v", w.Code, out)
	}
	// Xoá khoá
	if w, out = e.req("PUT", e.trackingURL(), map[string]any{"meta_pixel_id": "123456789012", "clear_meta_token": true, "ga4_id": "G-ABC123XYZ9"}, nil); w.Code != 200 || out["meta_token_set"] != false {
		t.Fatalf("xoá khoá: %d %v", w.Code, out)
	}
}

func TestTrackingPublicConfigAndHeadCodeOnlyOnOwnDomain(t *testing.T) {
	e := newTrackEnv(t)
	e.configure("always")
	w, out := e.req("GET", "/api/v1/storefront/public/tracking?slug=test-shop", nil, nil)
	if w.Code != 200 || out["meta_pixel_id"] != "123456789012" || out["ga4_id"] != "G-ABC123XYZ9" || out["gads_id"] != "AW-111222333" || out["consent_mode"] != "always" {
		t.Fatalf("cấu hình công khai: %d %v", w.Code, out)
	}
	if strings.Contains(w.Body.String(), "EAAG") || strings.Contains(w.Body.String(), "secret_") {
		t.Fatal("cấu hình công khai lộ khoá bí mật")
	}

	// Có tên miền riêng → lưu được mã tuỳ chỉnh, nhưng chỉ trao cho trang chạy đúng trên tên miền đó
	e.db.Model(&models.Storefront{}).Where("id = ?", e.sf.ID).Updates(map[string]any{"domain": "shop.example.com", "domain_status": "active"})
	if w, out = e.req("PUT", e.trackingURL(), map[string]any{"meta_pixel_id": "123456789012", "ga4_id": "G-ABC123XYZ9", "head_code": "<script>window.x=1</script>"}, nil); w.Code != 200 {
		t.Fatalf("lưu mã tuỳ chỉnh: %d %v", w.Code, out)
	}
	for origin, want := range map[string]bool{"https://shop.example.com": true, "https://www.shop.example.com": true, "https://app.platform.com": false, "": false, "https://evil.com": false} {
		hdr := map[string]string{}
		if origin != "" {
			hdr["Origin"] = origin
		}
		rec, got := e.req("GET", "/api/v1/storefront/public/tracking?slug=test-shop", nil, hdr)
		if _, has := got["head_code"]; has != want {
			t.Errorf("origin %q: head_code=%v, muốn %v", origin, has, want)
		}
		if rec.Header().Get("Vary") != "Origin" {
			t.Errorf("phản hồi đổi theo Origin nên phải có Vary: Origin, được %q", rec.Header().Get("Vary"))
		}
	}

	// Tên miền của chính hệ thống (hoặc *.pages.dev) dùng chung origin với trang quản trị: tuyệt đối không cho chạy mã lạ
	for _, sys := range []string{"localhost", "my-shop.pages.dev"} {
		e.db.Model(&models.Storefront{}).Where("id = ?", e.sf.ID).Updates(map[string]any{"domain": sys, "domain_status": "active"})
		if w, out = e.req("PUT", e.trackingURL(), map[string]any{"head_code": "<script>steal()</script>"}, nil); w.Code != 400 {
			t.Errorf("tên miền hệ thống %q không được lưu mã tuỳ chỉnh, được %d %v", sys, w.Code, out)
		}
	}
}

func TestTrackingCODOrderSentToMetaAndGA4(t *testing.T) {
	e := newTrackEnv(t)
	e.configure("auto")
	code, id := e.order(map[string]any{
		"fbc": "fb.1.1700000000000.AbCdEf", "fbp": "fb.1.1700000000000.123456789", "gclid": "Cj0KCQ", "ga_client": "111.222", "ga_session": "1700000000",
		"url": "https://shop.example.com/checkout?x=1", "consent": true,
	}, "cod")
	o := e.waitState(id, "done")
	if !strings.Contains(o.AdsLog, "Meta") || !strings.Contains(o.AdsLog, "GA4") {
		t.Errorf("log: %q", o.AdsLog)
	}
	nm, ng := e.ads.counts()
	if nm != 1 || ng != 1 {
		t.Fatalf("Meta %d lần, GA4 %d lần (muốn 1 và 1)", nm, ng)
	}

	// Meta
	if q := e.ads.metaQuery[0]; !strings.Contains(q, "access_token=EAAGtoken1234567890abcdefghij") {
		t.Errorf("thiếu access_token: %q", q)
	}
	if _, has := e.ads.meta[0]["test_event_code"]; has {
		t.Error("đơn thật không được gửi kèm test_event_code")
	}
	ev := e.ads.meta[0]["data"].([]any)[0].(map[string]any)
	if ev["event_name"] != "Purchase" || ev["event_id"] != "purchase_"+code || ev["action_source"] != "website" || ev["event_source_url"] != "https://shop.example.com/checkout" {
		t.Errorf("sự kiện: %v", ev)
	}
	ud := ev["user_data"].(map[string]any)
	if ud["em"].([]any)[0] != sha256Hex("an@example.com") || ud["ph"].([]any)[0] != sha256Hex("84912345678") ||
		ud["fn"].([]any)[0] != sha256Hex("an") || ud["ln"].([]any)[0] != sha256Hex("nguyễn") {
		t.Errorf("user_data chưa băm đúng: %v", ud)
	}
	if ud["fbc"] != "fb.1.1700000000000.AbCdEf" || ud["fbp"] != "fb.1.1700000000000.123456789" || ud["client_user_agent"] != "Mozilla/5.0 TestBrowser" || ud["client_ip_address"] == "" {
		t.Errorf("mã click / IP / trình duyệt: %v", ud)
	}
	cd := ev["custom_data"].(map[string]any)
	if cd["currency"] != "VND" || cd["value"].(float64) != 300000 || cd["order_id"] != code || cd["num_items"].(float64) != 2 {
		t.Errorf("custom_data: %v", cd)
	}
	if strings.Contains(string(mustJSON(ev)), "An@Example") || strings.Contains(string(mustJSON(ev)), "0912") {
		t.Error("email / SĐT chưa băm bị lộ trong dữ liệu gửi đi")
	}

	// GA4
	g := e.ads.ga4[0]
	ge := g["events"].([]any)[0].(map[string]any)
	gp := ge["params"].(map[string]any)
	if g["client_id"] != "111.222" || ge["name"] != "purchase" || gp["transaction_id"] != code || gp["value"].(float64) != 300000 || gp["currency"] != "VND" || gp["session_id"] != "1700000000" {
		t.Errorf("GA4: %v", g)
	}
	if e.ads.ga4Paths[0] != "/mp/collect" {
		t.Errorf("đơn thật phải gửi /mp/collect, không phải debug: %v", e.ads.ga4Paths)
	}

	// Gọi lại (IPN / xác nhận thanh toán) không gửi thêm lần nữa
	e.h.sendOrderPurchase(id)
	if nm, ng = e.ads.counts(); nm != 1 || ng != 1 {
		t.Fatalf("gửi trùng: Meta %d, GA4 %d", nm, ng)
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

func TestTrackingConsent(t *testing.T) {
	// Chế độ auto / always: khách chưa đồng ý (hoặc không gửi attr) → không gửi gì, ghi rõ lý do
	e := newTrackEnv(t)
	e.configure("always")
	_, id := e.order(map[string]any{"fbc": "fb.1.1700000000000.AbCdEf", "consent": false}, "cod")
	o := e.waitState(id, "skipped")
	if !strings.Contains(o.AdsLog, "đồng ý") {
		t.Errorf("log: %q", o.AdsLog)
	}
	_, id = e.order(nil, "cod")
	e.waitState(id, "skipped")
	if nm, ng := e.ads.counts(); nm != 0 || ng != 0 {
		t.Fatalf("chưa đồng ý mà vẫn gửi: Meta %d, GA4 %d", nm, ng)
	}
	// Chế độ off (bán trong nước): gửi cả khi không có attr
	e.configure("off")
	_, id = e.order(nil, "cod")
	e.waitState(id, "done")
	if nm, _ := e.ads.counts(); nm != 1 {
		t.Fatalf("chế độ off phải gửi: Meta %d", nm)
	}
}

func TestTrackingUnconfiguredSiteSendsNothing(t *testing.T) {
	e := newTrackEnv(t)
	_, id := e.order(map[string]any{"consent": true}, "cod")
	time.Sleep(300 * time.Millisecond)
	var o ShopOrder
	e.db.First(&o, id)
	if o.AdsSent != "" {
		t.Fatalf("chưa cấu hình mà đã đánh dấu: %q", o.AdsSent)
	}
	if nm, ng := e.ads.counts(); nm != 0 || ng != 0 {
		t.Fatalf("chưa cấu hình mà vẫn gửi: Meta %d, GA4 %d", nm, ng)
	}
}

func TestTrackingOnlinePaymentSentOnlyWhenPaid(t *testing.T) {
	e := newTrackEnv(t)
	e.configure("off")
	_, id := e.order(map[string]any{"consent": true}, "cod")
	e.waitState(id, "done")

	// Đơn VNPay: tạo trực tiếp ở trạng thái chờ thanh toán
	o := ShopOrder{StorefrontID: e.sf.ID, UserID: 7, Code: "DHONLINE1", AccessToken: "tok", CustomerName: "Khách", Phone: "0912345678", ItemsJSON: `[{"product_id":9,"name":"X","price":1000,"qty":1,"line_total":1000}]`,
		Total: 1000, PaymentMethod: "vnpay", PaymentStatus: "pending", Status: "new", AttrJSON: `{"consent":true}`}
	if err := e.db.Create(&o).Error; err != nil {
		t.Fatal(err)
	}
	before, _ := e.ads.counts()
	e.h.sendOrderPurchase(o.ID)
	var cur ShopOrder
	e.db.First(&cur, o.ID)
	if cur.AdsSent != "" {
		t.Fatalf("chưa thanh toán mà đã gửi: %q", cur.AdsSent)
	}
	if err := e.h.markOrderPaid(&o, "TXN1"); err != nil {
		t.Fatal(err)
	}
	e.waitState(o.ID, "done")
	if after, _ := e.ads.counts(); after != before+1 {
		t.Fatalf("sau thanh toán phải gửi đúng 1 lần: trước %d, sau %d", before, after)
	}
	_ = e.h.markOrderPaid(&o, "TXN1") // IPN gọi lại
	e.h.sendOrderPurchase(o.ID)
	if again, _ := e.ads.counts(); again != before+1 {
		t.Fatalf("gửi trùng khi IPN gọi lại: %d", again)
	}
}

func TestTrackingMetaErrorIsRecorded(t *testing.T) {
	e := newTrackEnv(t)
	e.configure("off")
	e.ads.metaStatus = 400
	e.ads.metaBody = `{"error":{"message":"Invalid OAuth access token."}}`
	_, id := e.order(nil, "cod")
	o := e.waitState(id, "failed")
	if !strings.Contains(o.AdsLog, "Invalid OAuth") {
		t.Errorf("log phải nêu lỗi của Meta: %q", o.AdsLog)
	}
	if nm, _ := e.ads.counts(); nm != 1 {
		t.Errorf("lỗi cấu hình (400) không được thử lại: %d lần", nm)
	}
	// Hiện trong "gửi gần nhất" cho chủ shop
	_, out := e.req("GET", e.trackingURL(), nil, nil)
	rec := out["recent"].([]any)
	if len(rec) == 0 || rec[0].(map[string]any)["state"] != "failed" {
		t.Errorf("recent: %v", out["recent"])
	}
}

func TestTrackingTestButton(t *testing.T) {
	e := newTrackEnv(t)
	if w, _ := e.req("POST", e.trackingURL()+"/test", nil, nil); w.Code != 400 {
		t.Fatalf("chưa cấu hình phải 400, được %d", w.Code)
	}
	e.configure("auto")
	w, out := e.req("POST", e.trackingURL()+"/test", nil, map[string]string{"User-Agent": "Mozilla/5.0 Admin"})
	if w.Code != 200 || out["meta"].(map[string]any)["ok"] != true || out["ga4"].(map[string]any)["ok"] != true {
		t.Fatalf("gửi thử: %d %v", w.Code, out)
	}
	if e.ads.meta[0]["test_event_code"] != "TEST12345" {
		t.Errorf("gửi thử phải kèm test_event_code: %v", e.ads.meta[0])
	}
	if e.ads.ga4Paths[0] != "/debug/mp/collect" {
		t.Errorf("gửi thử GA4 phải qua endpoint debug: %v", e.ads.ga4Paths)
	}
	// Gửi thử không được đụng tới đơn thật
	var n int64
	e.db.Model(&ShopOrder{}).Count(&n)
	if n != 0 {
		t.Errorf("gửi thử tạo ra %d đơn", n)
	}
}
