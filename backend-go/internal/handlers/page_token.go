package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"fb-multipage-crm/internal/models"
	"fb-multipage-crm/internal/security"

	"github.com/gin-gonic/gin"
)

// graphGet gọi Graph API và trả mã lỗi của Facebook (0 = không lỗi). ok=false: không nói chuyện được với Facebook.
func (h *FacebookPageHandler) graphGet(path string, q url.Values, out any) (code int, ok bool) {
	resp, err := h.HTTPClient.Get(fbGraphBase + "/" + path + "?" + q.Encode())
	if err != nil {
		return 0, false
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return 0, false
	}
	var e struct {
		Error *struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &e) != nil {
		return 0, false
	}
	if e.Error != nil {
		return e.Error.Code, true
	}
	return 0, out == nil || json.Unmarshal(body, out) == nil
}

// longLivedUserToken đổi User Token ngắn hạn (1–2 giờ) sang loại ~60 ngày: Page Token lấy từ token đó không có ngày hết hạn.
// Facebook chỉ cho đổi token của đúng app này. Không đổi được thì trả token cũ và lasting=false để giao diện cảnh báo:
// Page Token lấy từ token ngắn hạn sẽ chết theo sau vài giờ.
func (h *FacebookPageHandler) longLivedUserToken(raw string) (token string, lasting bool) {
	if h.Cfg == nil {
		return raw, false
	}
	id, secret := strings.TrimSpace(h.Cfg.FacebookAppID), strings.TrimSpace(h.Cfg.FacebookAppSecret)
	if id == "" || secret == "" {
		return raw, false
	}
	var ex struct {
		AccessToken string `json:"access_token"`
	}
	q := url.Values{"grant_type": {"fb_exchange_token"}, "client_id": {id}, "client_secret": {secret}, "fb_exchange_token": {raw}}
	if code, ok := h.graphGet("oauth/access_token", q, &ex); ok && code == 0 && ex.AccessToken != "" {
		return ex.AccessToken, true
	}
	// Token người dùng hệ thống không đổi được nhưng vốn không hết hạn
	return raw, h.tokenNeverExpires(raw)
}

// tokenNeverExpires: chỉ hỏi được với token của đúng app này; không biết thì trả false.
func (h *FacebookPageHandler) tokenNeverExpires(token string) bool {
	if h.Cfg == nil || strings.TrimSpace(h.Cfg.FacebookAppID) == "" || strings.TrimSpace(h.Cfg.FacebookAppSecret) == "" {
		return false
	}
	var d struct {
		Data struct {
			IsValid   bool   `json:"is_valid"`
			ExpiresAt *int64 `json:"expires_at"`
		} `json:"data"`
	}
	app := strings.TrimSpace(h.Cfg.FacebookAppID) + "|" + strings.TrimSpace(h.Cfg.FacebookAppSecret)
	code, ok := h.graphGet("debug_token", url.Values{"input_token": {token}, "access_token": {app}}, &d)
	return ok && code == 0 && d.Data.IsValid && d.Data.ExpiresAt != nil && *d.Data.ExpiresAt == 0
}

// CheckPageTokens thử token của từng Fanpage và trả về id các Page mà Facebook báo token đã hết hạn / bị thu hồi.
// Lỗi mạng hoặc lỗi khác của Facebook không tính là hết hạn.
func (h *FacebookPageHandler) CheckPageTokens(c *gin.Context) {
	var pages []models.FacebookPage
	if err := h.DB.Where("workspace_id = ? AND is_connected = TRUE", wsID(c)).Order("id").Limit(200).Find(&pages).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Không thể tải danh sách Fanpage"})
		return
	}
	dead := make([]bool, len(pages))
	slot := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i, p := range pages {
		wg.Add(1)
		slot <- struct{}{}
		go func() {
			defer func() { <-slot; wg.Done() }()
			token, err := security.DecryptSecret(p.EncryptedPageToken, h.encKey())
			if err != nil {
				return
			}
			code, ok := h.graphGet(url.PathEscape(p.PageID), url.Values{"fields": {"id"}, "access_token": {token}}, nil)
			dead[i] = ok && (code == 190 || code == 102)
		}()
	}
	wg.Wait()
	expired := []uint{}
	for i, p := range pages {
		if dead[i] {
			expired = append(expired, p.ID)
		}
	}
	c.JSON(http.StatusOK, gin.H{"expired": expired})
}
