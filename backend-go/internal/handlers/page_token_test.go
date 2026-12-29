package handlers

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"fb-multipage-crm/internal/middleware"
	"fb-multipage-crm/internal/models"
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
