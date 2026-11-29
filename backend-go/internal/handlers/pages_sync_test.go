package handlers

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"fb-multipage-crm/internal/middleware"
	"fb-multipage-crm/internal/models"
)

// fakeGraph giả lập Facebook Graph API: mọi lời gọi /me/accounts trả về cùng một danh sách Page (không đi ra mạng).
type fakeGraph struct{ body string }

func (f fakeGraph) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: 200,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(f.body)),
		Request:    req,
	}, nil
}

const fakeAccounts = `{"data":[
 {"id":"1001","name":"Page A","category":"Shop","access_token":"tokA","picture":{"data":{"url":"http://x/a.jpg"}}},
 {"id":"1002","name":"Page B","category":"Shop","access_token":"tokB"},
 {"id":"1003","name":"Page C","category":"Shop","access_token":"tokC"},
 {"id":"1004","name":"Page D","category":"Shop"},
 {"id":"1005","name":"Page E","category":"Shop","access_token":"tokE"}
]}`

func pageIDsOf(t *testing.T, e *tenEnv, token string) map[string]bool {
	t.Helper()
	code, out := e.call(token, "GET", "/api/v1/pages", nil)
	if code != 200 {
		t.Fatalf("GET /pages: %d %v", code, out)
	}
	got := map[string]bool{}
	for _, p := range out["pages"].([]any) {
		got[p.(map[string]any)["page_id"].(string)] = true
	}
	return got
}

// Khách phải được tự chọn Page cần gộp: bước 1 chỉ liệt kê, bước 2 chỉ gộp đúng các Page đã chọn.
func TestSyncFromFacebookLetsCustomerPick(t *testing.T) {
	e := newTenEnv(t)
	h := &FacebookPageHandler{DB: e.db, Cfg: e.cfg, HTTPClient: &http.Client{Transport: fakeGraph{fakeAccounts}}}
	g := e.r.Group("/api/v1/pages", middleware.JWTAuth(e.cfg.JWTSecret), middleware.Tenancy(e.db, true))
	g.POST("/sync/preview", middleware.RequireFeature(models.FeaturePages), middleware.OwnerOnly(), h.PreviewFromFacebook)
	g.POST("/sync", middleware.RequireFeature(models.FeaturePages), middleware.OwnerOnly(), h.SyncFromFacebook)

	_, tok1 := e.register("Khách 1", "k1@example.com")
	_, tok2 := e.register("Khách 2", "k2@example.com")
	if code, out := e.connectPage(tok1, "1002", "Page B"); code != http.StatusCreated {
		t.Fatalf("connect B: %d %v", code, out)
	}
	if code, out := e.connectPage(tok2, "1003", "Page C"); code != http.StatusCreated {
		t.Fatalf("connect C: %d %v", code, out)
	}

	// --- Bước 1: xem trước ---
	code, out := e.call(tok1, "POST", "/api/v1/pages/sync/preview", map[string]any{"user_access_token": "usertoken"})
	if code != 200 {
		t.Fatalf("preview: %d %v", code, out)
	}
	status := map[string]string{}
	for _, p := range out["pages"].([]any) {
		m := p.(map[string]any)
		status[m["page_id"].(string)] = m["status"].(string)
		if _, leaked := m["access_token"]; leaked {
			t.Fatalf("preview không được trả Page Token về trình duyệt: %v", m)
		}
	}
	want := map[string]string{"1001": "new", "1002": "connected", "1003": "taken", "1004": "no_token", "1005": "new"}
	for id, st := range want {
		if status[id] != st {
			t.Errorf("page %s: status %q, muốn %q", id, status[id], st)
		}
	}
	if got := pageIDsOf(t, e, tok1); len(got) != 1 || !got["1002"] {
		t.Fatalf("xem trước không được lưu gì: %v", got)
	}

	// --- Bước 2: chưa chọn Page nào thì từ chối (không ngầm gộp hết) ---
	if code, out = e.call(tok1, "POST", "/api/v1/pages/sync", map[string]any{"user_access_token": "usertoken", "page_ids": []string{}}); code != 400 {
		t.Fatalf("chọn rỗng phải 400, được %d %v", code, out)
	}
	if got := pageIDsOf(t, e, tok1); len(got) != 1 {
		t.Fatalf("chọn rỗng không được gộp gì: %v", got)
	}

	// --- Chỉ gộp Page A; chọn kèm Page của khách khác (C) và Page không có quyền (D) thì bị bỏ qua ---
	code, out = e.call(tok1, "POST", "/api/v1/pages/sync", map[string]any{"user_access_token": "usertoken", "page_ids": []string{"1001", "1003", "1004"}})
	if code != 200 || out["synced"].(float64) != 1 {
		t.Fatalf("sync: %d %v", code, out)
	}
	got := pageIDsOf(t, e, tok1)
	if len(got) != 2 || !got["1001"] || !got["1002"] || got["1003"] || got["1004"] || got["1005"] {
		t.Fatalf("khách 1 chỉ được có A và B (không có E vì chưa chọn): %v", got)
	}
	if other := pageIDsOf(t, e, tok2); len(other) != 1 || !other["1003"] {
		t.Fatalf("Page C vẫn phải thuộc khách 2: %v", other)
	}

	// --- Giới hạn Fanpage: đã đủ 2/2 thì Page mới (E) không vào được, nhưng Page đã gộp (A) làm mới được ---
	e.db.Model(&models.User{}).Where("email = ?", "k1@example.com").Update("max_pages", 2)
	middleware.InvalidateAllUsers()
	code, out = e.call(tok1, "POST", "/api/v1/pages/sync/preview", map[string]any{"user_access_token": "usertoken"})
	if code != 200 || out["max_pages"].(float64) != 2 || out["current_pages"].(float64) != 2 {
		t.Fatalf("preview giới hạn: %d %v", code, out)
	}
	code, out = e.call(tok1, "POST", "/api/v1/pages/sync", map[string]any{"user_access_token": "usertoken", "page_ids": []string{"1005", "1001"}})
	if code != 200 || out["synced"].(float64) != 1 {
		t.Fatalf("sync khi đủ giới hạn: %d %v", code, out)
	}
	if got = pageIDsOf(t, e, tok1); got["1005"] || len(got) != 2 {
		t.Fatalf("Page E không được vượt giới hạn: %v", got)
	}

	// --- Không gửi page_ids (client cũ) vẫn gộp tất cả như trước ---
	e.db.Model(&models.User{}).Where("email = ?", "k1@example.com").Update("max_pages", 0)
	middleware.InvalidateAllUsers()
	code, out = e.call(tok1, "POST", "/api/v1/pages/sync", map[string]any{"user_access_token": "usertoken"})
	// A + B làm mới, E mới = 3; C (khách khác) và D (không có token) bị bỏ qua
	if code != 200 || out["synced"].(float64) != 3 {
		t.Fatalf("sync không page_ids: %d %v", code, out)
	}
	if got = pageIDsOf(t, e, tok1); !got["1005"] || got["1003"] || got["1004"] {
		t.Fatalf("sync tương thích cũ: %v", got)
	}
}
