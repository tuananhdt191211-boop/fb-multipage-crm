package handlers

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"fb-multipage-crm/internal/middleware"
	"fb-multipage-crm/internal/models"
	"fb-multipage-crm/internal/security"
	"fb-multipage-crm/internal/utils"

	"github.com/golang-jwt/jwt/v5"
)

// tokenGraph giả lập Facebook với các loại token khác nhau: "app" đổi được, "sys" không hết hạn, còn lại là của app khác.
type tokenGraph struct{}

func (tokenGraph) RoundTrip(req *http.Request) (*http.Response, error) {
	q := req.URL.Query()
	const denied = `{"error":{"message":"x","code":190}}`
	body := denied
	switch p := req.URL.Path; {
	case strings.HasSuffix(p, "/oauth/access_token"):
		if q.Get("fb_exchange_token") == "app" {
			body = `{"access_token":"app+long"}`
		}
	case strings.HasSuffix(p, "/debug_token"):
		if q.Get("input_token") == "sys" {
			body = `{"data":{"is_valid":true,"expires_at":0}}`
		} else {
			body = `{"data":{"is_valid":false}}`
		}
	case strings.HasSuffix(p, "/me/accounts"):
		body = `{"data":[{"id":"1001","name":"A","access_token":"page-` + strings.ReplaceAll(q.Get("access_token"), "+", "P") + `"}]}`
	case strings.HasSuffix(p, "/2001"):
		body = `{"id":"2001"}`
	case strings.HasSuffix(p, "/2003"):
		body = `{"error":{"message":"limit","code":4}}`
	}
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
}

func TestPageTokenLifetime(t *testing.T) {
	e := newTenEnv(t)
	cfg := *e.cfg
	cfg.FacebookAppID, cfg.FacebookAppSecret = "1", "s"
	h := &FacebookPageHandler{DB: e.db, Cfg: &cfg, HTTPClient: &http.Client{Transport: tokenGraph{}}}
	g := e.r.Group("/api/v1/pages", middleware.JWTAuth(e.cfg.JWTSecret), middleware.Tenancy(e.db, true))
	g.POST("/sync/preview", h.PreviewFromFacebook)
	g.GET("/token-check", h.CheckPageTokens)
	_, tok := e.register("Khách", "k@example.com")

	for raw, short := range map[string]bool{"app": false, "sys": false, "other": true} {
		code, out := e.call(tok, "POST", "/api/v1/pages/sync/preview", map[string]any{"user_access_token": raw})
		if code != 200 || out["short_lived"] != short {
			t.Errorf("token %s: %d %v, muốn short_lived=%v", raw, code, out, short)
		}
	}
	// Token đã đổi có ký tự đặc biệt vẫn phải tới Facebook nguyên vẹn
	if token, _ := h.longLivedUserToken("app"); token != "app+long" {
		t.Fatalf("token sau khi đổi: %q", token)
	}
	if pages, _ := h.fetchUserPages("app+long"); len(pages) != 1 || pages[0].AccessToken != "page-appPlong" {
		t.Fatalf("token gửi đi bị hỏng: %v", pages)
	}

	// 2001 còn sống, 2002 hết hạn, 2003 lỗi khác (không được báo hết hạn), của khách khác thì không thấy
	for _, id := range []string{"2001", "2002", "2003"} {
		e.connectPage(tok, id, "P"+id)
	}
	_, other := e.register("Khách 2", "k2@example.com")
	e.connectPage(other, "2004", "P2004")
	var dead models.FacebookPage
	e.db.Where("page_id = ?", "2002").First(&dead)
	code, out := e.call(tok, "GET", "/api/v1/pages/token-check", nil)
	ids, _ := out["expired"].([]any)
	if code != 200 || len(ids) != 1 || uint(ids[0].(float64)) != dead.ID {
		t.Fatalf("token-check: %d %v, muốn [%d]", code, out, dead.ID)
	}
}

// Phiên đăng nhập: token mới thì giữ nguyên, token cũ hơn một ngày thì /auth/me cấp token mới dùng được.
func TestSessionRenews(t *testing.T) {
	e := newTenEnv(t)
	uid, tok := e.register("Khách", "k@example.com")
	if _, out := e.call(tok, "GET", "/api/v1/auth/me", nil); out["token"] != "" {
		t.Fatalf("token mới không cần gia hạn: %v", out["token"])
	}
	old := func(age, left time.Duration) string {
		s, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, utils.Claims{UserID: uid, SystemRole: "customer", RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt: jwt.NewNumericDate(time.Now().Add(-age)), ExpiresAt: jwt.NewNumericDate(time.Now().Add(left)),
		}}).SignedString([]byte(e.cfg.JWTSecret))
		return s
	}
	code, out := e.call(old(6*24*time.Hour, time.Hour), "GET", "/api/v1/auth/me", nil)
	renewed, _ := out["token"].(string)
	if code != 200 || renewed == "" {
		t.Fatalf("token cũ phải được gia hạn: %d %v", code, out)
	}
	c, err := utils.ParseJWT(renewed, e.cfg.JWTSecret)
	if err != nil || c.UserID != uid || time.Until(c.ExpiresAt.Time) < 29*24*time.Hour {
		t.Fatalf("token gia hạn sai: %+v %v", c, err)
	}
	if code, _ = e.call(old(40*24*time.Hour, -time.Hour), "GET", "/api/v1/auth/me", nil); code != 401 {
		t.Fatalf("token đã hết hạn phải bị từ chối, được %d", code)
	}
}

// multiGraph: mỗi token là một tài khoản cá nhân. "app1" đổi được sang loại dài hạn; "own" của app riêng nhưng Page Token không hết hạn; "bad" hỏng.
type multiGraph struct{}

func (multiGraph) RoundTrip(req *http.Request) (*http.Response, error) {
	q := req.URL.Query()
	tok := q.Get("access_token")
	body := `{"error":{"message":"bad token","code":190}}`
	switch p := req.URL.Path; {
	case strings.HasSuffix(p, "/oauth/access_token"):
		if q.Get("fb_exchange_token") == "app1" {
			body = `{"access_token":"app1long"}`
		}
	case strings.HasSuffix(p, "/debug_token"):
		if q.Get("input_token") == "own-3" && tok == "own" {
			body = `{"data":{"is_valid":true,"expires_at":0}}`
		}
	case strings.HasSuffix(p, "/me/accounts"):
		body = map[string]string{
			"short":    `{"data":[{"id":"1","name":"P1","access_token":"short-1"},{"id":"2","name":"P2","access_token":"short-2"}]}`,
			"app1long": `{"data":[{"id":"1","name":"P1","access_token":"app1-1"},{"id":"3","name":"P3"}]}`,
			"own":      `{"data":[{"id":"3","name":"P3","access_token":"own-3"},{"id":"1","name":"P1","access_token":"own-1"}]}`,
		}[tok]
		if body == "" {
			body = `{"error":{"message":"bad token","code":190}}`
		}
	case strings.HasSuffix(p, "/me"):
		body = `{"name":"Nick ` + tok + `"}`
	}
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
}

// Dán nhiều token cá nhân một lần: gộp danh sách, token hỏng không chặn token tốt, Page trùng dùng token lâu dài.
func TestSyncManyPersonalTokens(t *testing.T) {
	e := newTenEnv(t)
	cfg := *e.cfg
	cfg.FacebookAppID, cfg.FacebookAppSecret = "1", "s"
	h := &FacebookPageHandler{DB: e.db, Cfg: &cfg, HTTPClient: &http.Client{Transport: multiGraph{}}}
	g := e.r.Group("/api/v1/pages", middleware.JWTAuth(e.cfg.JWTSecret), middleware.Tenancy(e.db, true))
	g.POST("/sync/preview", h.PreviewFromFacebook)
	g.POST("/sync", h.SyncFromFacebook)
	_, tok := e.register("Khách", "k@example.com")

	// Dòng 3 lặp lại dòng 1: bỏ qua nhưng không làm lệch số thứ tự
	tokens := []string{"short", "bad", "short", "app1", "own"}
	code, out := e.call(tok, "POST", "/api/v1/pages/sync/preview", map[string]any{"user_access_tokens": tokens})
	if code != 200 {
		t.Fatalf("preview: %d %v", code, out)
	}
	from := map[string]float64{}
	for _, p := range out["pages"].([]any) {
		m := p.(map[string]any)
		if m["status"] != "new" {
			t.Errorf("page %v: %v", m["page_id"], m["status"])
		}
		from[m["page_id"].(string)] = m["account"].(float64)
	}
	if len(from) != 3 || from["1"] != 4 || from["2"] != 1 || from["3"] != 5 {
		t.Fatalf("Page lấy từ sai token: %v", from)
	}
	acc := map[float64]map[string]any{}
	for _, a := range out["accounts"].([]any) {
		m := a.(map[string]any)
		acc[m["index"].(float64)] = m
	}
	if len(acc) != 4 || acc[1]["short_lived"] != true || acc[4]["short_lived"] != false || acc[5]["short_lived"] != false ||
		acc[2]["error"] == "" || acc[1]["error"] != "" || acc[1]["name"] != "Nick short" || acc[4]["pages"].(float64) != 2 {
		t.Fatalf("kết quả từng token: %v", acc)
	}

	code, out = e.call(tok, "POST", "/api/v1/pages/sync", map[string]any{"user_access_tokens": tokens, "page_ids": []string{"1", "3", "999"}})
	if code != 200 || out["synced"].(float64) != 2 || !strings.Contains(out["message"].(string), "Không lấy được 1 Page") {
		t.Fatalf("sync: %d %v", code, out)
	}
	for id, want := range map[string]string{"1": "app1-1", "3": "own-3"} {
		var p models.FacebookPage
		e.db.Where("page_id = ?", id).First(&p)
		if got, _ := security.DecryptSecret(p.EncryptedPageToken, h.encKey()); got != want {
			t.Errorf("page %s lưu token %q, muốn %q", id, got, want)
		}
	}

	if code, _ = e.call(tok, "POST", "/api/v1/pages/sync/preview", map[string]any{"user_access_tokens": []string{"bad", "bad2"}}); code != 400 {
		t.Fatalf("mọi token hỏng phải 400, được %d", code)
	}
	many := make([]string, 21)
	for i := range many {
		many[i] = strings.Repeat("x", i+1)
	}
	for _, bad := range [][]string{nil, {" "}, many} {
		if code, _ = e.call(tok, "POST", "/api/v1/pages/sync/preview", map[string]any{"user_access_tokens": bad}); code != 400 {
			t.Errorf("%d token phải 400, được %d", len(bad), code)
		}
	}
}
