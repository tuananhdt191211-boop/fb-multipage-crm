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
	return raw, h.tokenNeverExpires(raw, strings.TrimSpace(h.Cfg.FacebookAppID)+"|"+strings.TrimSpace(h.Cfg.FacebookAppSecret))
}

// tokenNeverExpires: access là khoá của app đã cấp token, hoặc token của người có vai trò trong app đó. Không biết thì trả false.
func (h *FacebookPageHandler) tokenNeverExpires(token, access string) bool {
	var d struct {
		Data struct {
			IsValid   bool   `json:"is_valid"`
			ExpiresAt *int64 `json:"expires_at"`
		} `json:"data"`
	}
	code, ok := h.graphGet("debug_token", url.Values{"input_token": {token}, "access_token": {access}}, &d)
	return ok && code == 0 && d.Data.IsValid && d.Data.ExpiresAt != nil && *d.Data.ExpiresAt == 0
}

const maxUserTokens = 20

// fbTokenAccount: kết quả đọc một User Token (một tài khoản Facebook cá nhân)
type fbTokenAccount struct {
	Index      int    `json:"index"` // thứ tự khách dán vào, bắt đầu từ 1
	Name       string `json:"name"`
	Pages      int    `json:"pages"`
	ShortLived bool   `json:"short_lived"`
	Error      string `json:"error"`
}

func bindSyncReq(c *gin.Context) (req syncGraphPagesReq, ok bool) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 256<<10)
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return req, false
	}
	return req, true
}

// pagesOfTokens đọc Fanpage của mọi token khách dán. Token hỏng được báo riêng trong accounts, không chặn token tốt.
// Hai token cùng quản lý một Page: ưu tiên token có quyền, rồi tới token dùng lâu dài, rồi tới token dán trước.
func (h *FacebookPageHandler) pagesOfTokens(c *gin.Context, req syncGraphPagesReq) (pages []fbUserPage, accounts []fbTokenAccount, ok bool) {
	var tokens []string
	seen := map[string]bool{"": true}
	for i, raw := range append([]string{req.UserAccessToken}, req.UserAccessTokens...) {
		if raw = strings.TrimSpace(raw); !seen[raw] {
			seen[raw] = true
			tokens = append(tokens, raw)
			accounts = append(accounts, fbTokenAccount{Index: max(i, 1)})
		}
	}
	if len(tokens) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Vui lòng nhập User Access Token"})
		return nil, nil, false
	}
	if len(tokens) > maxUserTokens {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Mỗi lần chỉ thêm được tối đa 20 token. Hãy chia thành nhiều lần."})
		return nil, nil, false
	}

	lists, errs := make([][]fbUserPage, len(tokens)), make([]*fbFetchError, len(tokens))
	slot := make(chan struct{}, 5)
	var wg sync.WaitGroup
	for i, raw := range tokens {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slot <- struct{}{}
			defer func() { <-slot }()
			token, lasting := h.longLivedUserToken(raw)
			if lists[i], errs[i] = h.fetchUserPages(token); errs[i] != nil {
				accounts[i].Error = errs[i].Message
				return
			}
			accounts[i].Pages = len(lists[i])
			// Token lấy từ app riêng của khách: hỏi thẳng Facebook xem Page Token có hạn không
			for _, p := range lists[i] {
				if !lasting && p.AccessToken != "" {
					lasting = h.tokenNeverExpires(p.AccessToken, token)
					break
				}
			}
			accounts[i].ShortLived = !lasting
			var me struct {
				Name string `json:"name"`
			}
			h.graphGet("me", url.Values{"fields": {"name"}, "access_token": {token}}, &me)
			accounts[i].Name = me.Name
		}()
	}
	wg.Wait()

	at, from := map[string]int{}, map[string]int{} // page_id → vị trí trong pages, token đang dùng
	failed := 0
	for i := range tokens {
		if errs[i] != nil {
			failed++
		}
		for _, p := range lists[i] {
			p.Account = accounts[i].Index
			k, dup := at[p.ID]
			if !dup {
				at[p.ID], from[p.ID] = len(pages), i
				pages = append(pages, p)
				continue
			}
			had, has := pages[k].AccessToken != "", p.AccessToken != ""
			if has && (!had || accounts[from[p.ID]].ShortLived && !accounts[i].ShortLived) {
				pages[k], from[p.ID] = p, i
			}
		}
	}
	if failed == len(tokens) {
		c.JSON(errs[0].Status, gin.H{"error": errs[0].Message, "accounts": accounts})
		return nil, nil, false
	}
	return pages, accounts, true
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
