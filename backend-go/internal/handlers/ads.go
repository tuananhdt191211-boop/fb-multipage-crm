package handlers

// Quản lý quảng cáo Facebook Ads / Google Ads / TikTok Ads (xem docs/ads-manager.md).
//   GET    /ads/accounts                      tài khoản đã kết nối
//   POST   /ads/accounts/preview              dán token / khoá → liệt kê tài khoản quảng cáo truy cập được (chưa lưu); nhận nhiều khoá một lần
//   POST   /ads/accounts                      lưu các tài khoản đã chọn
//   DELETE /ads/accounts/:id                  gỡ kết nối (không đụng tới quảng cáo)
//   GET    /ads/accounts/:id/campaigns        chiến dịch + số liệu trong khoảng ngày
//   POST   /ads/accounts/:id/status           bật / tắt chiến dịch hoặc nhóm quảng cáo
//   POST   /ads/accounts/:id/budget           đổi ngân sách hằng ngày
//   .../create, .../delete, .../locations...  tạo và xoá chiến dịch (ads_create.go)
//   .../limit, .../limit/platform             hạn mức chi tiêu (ads_limit.go)
//   GET / PUT /ads/currency                   loại tiền hiển thị và tỉ giá (ads_currency.go)
//   GET    /ads/changes                       nhật ký thay đổi
//   GET    /ads/analysis                      chiến dịch nào tốt / kém + gợi ý (ads_analysis.go)
//   /ads/alert...                             báo cáo hằng ngày qua Telegram, Zalo (ads_telegram.go, ads_zalo.go)
//
// Mọi route đều OwnerOnly: đây là tiền thật của khách. Ads* gọi nền tảng qua adsPlatform (ads_meta.go, ads_google.go, ads_tiktok.go).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"fb-multipage-crm/internal/config"
	"fb-multipage-crm/internal/models"
	"fb-multipage-crm/internal/security"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	adsCacheTTL       = 5 * time.Minute  // Meta (quyền mặc định) và Google (Explorer) đều giới hạn số lượt gọi
	adsRefreshMinAge  = 20 * time.Second // bấm "Làm mới" liên tục vẫn không gọi dồn dập
	adsCacheMax       = 500
	adsBigChangeTimes = 3 // ngân sách mới gấp hơn ngần này lần → bắt xác nhận lại (hay gặp: gõ thừa số 0)
	adsMaxBudget      = 1e11
	adsMaxCreds       = 20 // số token / khoá dán cùng lúc
)

// AdMetrics: số liệu trong kỳ, tiền tính theo đơn vị chính của tài khoản (đồng, đô la...).
type AdMetrics struct {
	Spend       float64 `json:"spend"`
	Impressions int64   `json:"impressions"`
	Clicks      int64   `json:"clicks"`
	Messages    float64 `json:"messages"`    // Facebook, TikTok: cuộc trò chuyện bắt đầu từ quảng cáo
	Conversions float64 `json:"conversions"` // Facebook, TikTok: lượt mua; Google: chuyển đổi
	Value       float64 `json:"value"`       // giá trị lượt mua / chuyển đổi
	LinkClicks  float64 `json:"link_clicks"` // Facebook: nhấp vào đường dẫn (Clicks gồm cả thích, xem thêm...)
	Leads       float64 `json:"leads"`       // Facebook: khách tiềm năng
	Carts       float64 `json:"carts"`       // Facebook, TikTok: thêm vào giỏ
}

func (m *AdMetrics) add(o AdMetrics) {
	m.Spend += o.Spend
	m.Impressions += o.Impressions
	m.Clicks += o.Clicks
	m.Messages += o.Messages
	m.Conversions += o.Conversions
	m.Value += o.Value
	m.LinkClicks += o.LinkClicks
	m.Leads += o.Leads
	m.Carts += o.Carts
}

// AdEntity: một chiến dịch, hoặc một nhóm quảng cáo (Facebook, TikTok) nằm trong chiến dịch.
type AdEntity struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Active     bool       `json:"active"`      // công tắc của chính nó (có thể vẫn không chạy, xem State)
	State      string     `json:"state"`       // active | paused | review | issues | limited | ended | archived
	Budget     *float64   `json:"budget"`      // ngân sách; nil = đặt ở cấp khác
	BudgetKind string     `json:"budget_kind"` // daily | total | shared | ""
	Metrics    AdMetrics  `json:"metrics"`
	Groups     []AdEntity `json:"groups,omitempty"`

	objective string // Facebook, TikTok: mục tiêu chiến dịch
	budgetRef string // Google: resource name của ngân sách
	group     bool   // TikTok: nhóm quảng cáo dùng đường dẫn khác với chiến dịch
}

type adsReportData struct {
	Campaigns []AdEntity `json:"campaigns"`
	Totals    AdMetrics  `json:"totals"`
	Truncated bool       `json:"truncated"` // quá nhiều chiến dịch, chỉ lấy được một phần
	FetchedAt time.Time  `json:"fetched_at"`
}

// adsFound: tài khoản quảng cáo mà token / khoá truy cập được
type adsFound struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Currency  string `json:"currency"`
	Timezone  string `json:"timezone"`
	Usable    bool   `json:"usable"` // false = bị khoá / đã đóng
	Connected bool   `json:"connected"`

	login   string
	cred    string
	expires *time.Time
}

// adsPlatform: phần khác nhau giữa các nền tảng.
type adsPlatform interface {
	// prepare kiểm tra và chuẩn hoá thứ khách dán vào; trả về chuỗi sẽ mã hoá + hạn dùng (nếu có)
	prepare(ctx context.Context, raw string) (cred string, expires *time.Time, err error)
	accounts(ctx context.Context, cred string) ([]adsFound, error)
	report(ctx context.Context, a models.AdAccount, cred, from, to string) (adsReportData, error)
	// entity đọc trạng thái HIỆN TẠI và phải từ chối id không thuộc đúng tài khoản a
	entity(ctx context.Context, a models.AdAccount, cred, kind, id string) (AdEntity, error)
	setActive(ctx context.Context, a models.AdAccount, cred string, e AdEntity, active bool) error
	setBudget(ctx context.Context, a models.AdAccount, cred string, e AdEntity, amount float64) error
	places(ctx context.Context, a models.AdAccount, cred, q string) ([]adsPlace, error)
	// create tạo chiến dịch ở trạng thái TẮT; hỏng giữa chừng thì không để lại phần dở dang
	create(ctx context.Context, a models.AdAccount, cred string, d adsDraft) (id string, err error)
	remove(ctx context.Context, a models.AdAccount, cred, kind, id string) error
	spend(ctx context.Context, a models.AdAccount, cred, from, to string) (float64, error)
}

// adsError: lỗi đọc được để hiện cho khách
type adsError struct {
	Msg  string
	Code string // reconnect | rate_limited | permission | not_found | setup | ""
}

func (e *adsError) Error() string { return e.Msg }

type AdsHandler struct {
	DB        *gorm.DB
	Cfg       *config.Config
	platforms map[string]adsPlatform
	http      *http.Client
	ask       func(system, user string, jsonMode bool) (string, error)
	now       func() time.Time
	wake      *waker // báo cáo Telegram: cài đặt vừa đổi

	limitWake  *waker // canh hạn mức (ads_limit.go)
	limitDirty atomic.Bool

	mu    sync.Mutex
	cache map[string]adsReportData // "<account id>|<from>|<to>"
}

// NewAdsHandler: ai = nil thì báo cáo chỉ dùng gợi ý theo quy tắc. Vòng gửi Telegram do main gọi RunAlerts.
func NewAdsHandler(db *gorm.DB, cfg *config.Config, ai *AIHandler) *AdsHandler {
	_ = db.AutoMigrate(&models.AdAccount{}, &models.AdChange{}, &models.AdAlert{})
	hc := &http.Client{Timeout: 40 * time.Second}
	h := &AdsHandler{
		DB: db, Cfg: cfg, cache: map[string]adsReportData{}, http: hc, now: time.Now, wake: newWaker(), limitWake: newWaker(),
		platforms: map[string]adsPlatform{
			models.AdPlatformMeta:   &metaAds{http: hc, appID: strings.TrimSpace(cfg.FacebookAppID), appSecret: strings.TrimSpace(cfg.FacebookAppSecret)},
			models.AdPlatformGoogle: &googleAds{http: hc, tokens: map[string]googleToken{}},
			models.AdPlatformTikTok: newTikTokAds(hc),
		},
	}
	if ai != nil {
		h.ask = ai.callUniversalChatAI
	}
	return h
}

// adsDo gửi yêu cầu và đọc JSON. status != 2xx vẫn trả body để từng nền tảng tự đọc lỗi.
// Lỗi mạng không kèm URL / token (http.Client đưa cả URL vào thông báo).
func adsDo(hc *http.Client, req *http.Request) (int, []byte, error) {
	resp, err := hc.Do(req)
	if err != nil {
		return 0, nil, &adsError{Msg: "Không kết nối được tới máy chủ quảng cáo. Hãy thử lại sau ít phút.", Code: "network"}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return 0, nil, &adsError{Msg: "Máy chủ quảng cáo trả lời bị ngắt giữa chừng. Hãy thử lại.", Code: "network"}
	}
	return resp.StatusCode, body, nil
}

func (h *AdsHandler) fail(c *gin.Context, err error) {
	var ae *adsError
	if !errors.As(err, &ae) {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Không đọc được dữ liệu quảng cáo."})
		return
	}
	// Không dùng 401: giao diện hiểu 401 là phiên đăng nhập PagePilot hết hạn
	status := http.StatusBadGateway
	switch ae.Code {
	case "rate_limited":
		status = http.StatusTooManyRequests
	case "not_found":
		status = http.StatusNotFound
	case "reconnect", "permission", "setup", "invalid":
		status = http.StatusBadRequest
	}
	c.JSON(status, gin.H{"error": ae.Msg, "code": ae.Code})
}

func (h *AdsHandler) load(c *gin.Context) (models.AdAccount, adsPlatform, string, bool) {
	var a models.AdAccount
	id, _ := strconv.ParseUint(c.Param("id"), 10, 32)
	if id == 0 || h.DB.Where("id = ? AND workspace_id = ?", id, wsID(c)).Limit(1).Find(&a).RowsAffected == 0 {
		notFound(c, "Không tìm thấy tài khoản quảng cáo.")
		return a, nil, "", false
	}
	cred, err := security.DecryptSecret(a.EncCredential, h.Cfg.JWTSecret)
	if err != nil || cred == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Không đọc được khoá đã lưu. Hãy kết nối lại tài khoản quảng cáo.", "code": "reconnect"})
		return a, nil, "", false
	}
	return a, h.platforms[a.Platform], cred, true
}

// ----------------------------------------------------------------- Kết nối

func (h *AdsHandler) ListAccounts(c *gin.Context) {
	list := []models.AdAccount{}
	if err := h.DB.Where("workspace_id = ?", wsID(c)).Order("CASE platform WHEN 'meta' THEN 0 WHEN 'google' THEN 1 ELSE 2 END, name, id").Find(&list).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Không tải được danh sách tài khoản quảng cáo."})
		return
	}
	for i := range list {
		list[i].LimitLevel = limitLevel(list[i], h.now())
	}
	c.JSON(http.StatusOK, gin.H{"accounts": list})
}

type adsConnectReq struct {
	Platform    string   `json:"platform"`
	Credential  string   `json:"credential"`
	Credentials []string `json:"credentials"` // nhiều token / khoá cùng lúc
	IDs         []string `json:"ids"`
}

// adsCredError: một trong nhiều khoá bị lỗi; các khoá còn lại vẫn dùng được
type adsCredError struct {
	Index int    `json:"index"` // thứ tự khách dán vào, bắt đầu từ 1
	Error string `json:"error"`
}

// discover dùng chung cho bước xem trước và bước lưu: bước lưu tự hỏi lại nền tảng, không tin danh sách trình duyệt gửi lên.
func (h *AdsHandler) discover(c *gin.Context) (req adsConnectReq, found []adsFound, bad []adsCredError, ok bool) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 256<<10)
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	var creds []string
	seen := map[string]bool{"": true}
	for _, s := range append([]string{req.Credential}, req.Credentials...) {
		if s = strings.TrimSpace(s); !seen[s] {
			seen[s] = true
			creds = append(creds, s)
		}
	}
	p, known := h.platforms[req.Platform]
	if !known || len(creds) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Hãy dán token hoặc khoá của tài khoản quảng cáo."})
		return
	}
	if len(creds) > adsMaxCreds {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Mỗi lần chỉ thêm được tối đa 20 mã. Hãy chia thành nhiều lần."})
		return
	}
	if !allowImport(uint(wsID(c))) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "Bạn thao tác quá nhanh, vui lòng thử lại sau ít phút."})
		return
	}
	lists, errs := make([][]adsFound, len(creds)), make([]error, len(creds))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 5)
	for i, raw := range creds {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			cred, exp, err := p.prepare(c.Request.Context(), raw)
			if err == nil {
				lists[i], err = p.accounts(c.Request.Context(), cred)
			}
			for k := range lists[i] {
				lists[i][k].cred, lists[i][k].expires = cred, exp
			}
			errs[i] = err
		}()
	}
	wg.Wait()
	// Hai khoá cùng mở được một tài khoản: giữ khoá dán trước, trừ khi chỉ khoá sau dùng được
	at := map[string]int{}
	for i := range creds {
		if errs[i] != nil {
			var ae *adsError
			msg := "Không đọc được dữ liệu quảng cáo."
			if errors.As(errs[i], &ae) {
				msg = ae.Msg
			}
			bad = append(bad, adsCredError{i + 1, msg})
			continue
		}
		for _, f := range lists[i] {
			if k, dup := at[f.ID]; !dup {
				at[f.ID] = len(found)
				found = append(found, f)
			} else if f.Usable && !found[k].Usable {
				found[k] = f
			}
		}
	}
	if len(bad) == len(creds) {
		h.fail(c, errs[0])
		return
	}
	return req, found, bad, true
}

func (h *AdsHandler) Preview(c *gin.Context) {
	req, found, bad, ok := h.discover(c)
	if !ok {
		return
	}
	var have []string
	h.DB.Model(&models.AdAccount{}).Where("workspace_id = ? AND platform = ?", wsID(c), req.Platform).Pluck("external_id", &have)
	set := map[string]bool{}
	for _, id := range have {
		set[id] = true
	}
	for i := range found {
		found[i].Connected = set[found[i].ID]
	}
	if found == nil {
		found = []adsFound{}
	}
	if bad == nil {
		bad = []adsCredError{}
	}
	c.JSON(http.StatusOK, gin.H{"accounts": found, "errors": bad})
}

func (h *AdsHandler) Connect(c *gin.Context) {
	req, found, _, ok := h.discover(c)
	if !ok {
		return
	}
	want := map[string]bool{}
	for _, id := range req.IDs {
		want[id] = true
	}
	rows := []models.AdAccount{}
	for _, f := range found {
		if want[f.ID] {
			enc, err := security.EncryptSecret(f.cred, h.Cfg.JWTSecret)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "Không mã hoá được khoá."})
				return
			}
			rows = append(rows, models.AdAccount{WorkspaceID: wsID(c), Platform: req.Platform, ExternalID: f.ID, Name: oneLine(f.Name, 200),
				Currency: f.Currency, Timezone: f.Timezone, LoginCustomerID: f.login, EncCredential: enc, TokenExpiresAt: f.expires})
		}
	}
	if len(rows) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Hãy chọn ít nhất một tài khoản quảng cáo."})
		return
	}
	// Kết nối lại tài khoản cũ = thay token mới
	err := h.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "workspace_id"}, {Name: "platform"}, {Name: "external_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"name", "currency", "timezone", "login_customer_id", "enc_credential", "token_expires_at", "updated_at"}),
	}).Create(&rows).Error
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Không lưu được tài khoản quảng cáo."})
		return
	}
	h.limitsChanged() // token mới
	c.JSON(http.StatusCreated, gin.H{"connected": len(rows)})
}

func (h *AdsHandler) Disconnect(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 32)
	if id == 0 || h.DB.Where("id = ? AND workspace_id = ?", id, wsID(c)).Delete(&models.AdAccount{}).RowsAffected == 0 {
		notFound(c, "Không tìm thấy tài khoản quảng cáo.")
		return
	}
	h.forget(uint(id))
	h.limitsChanged()
	c.JSON(http.StatusOK, gin.H{"message": "Đã gỡ tài khoản quảng cáo. Quảng cáo trên nền tảng vẫn giữ nguyên."})
}

// ----------------------------------------------------------------- Số liệu

func (h *AdsHandler) forget(accountID uint) {
	prefix := fmt.Sprintf("%d|", accountID)
	h.mu.Lock()
	defer h.mu.Unlock()
	for k := range h.cache {
		if strings.HasPrefix(k, prefix) {
			delete(h.cache, k)
		}
	}
}

// report trả số liệu trong bộ đệm nếu chưa quá maxAge, không thì hỏi nền tảng.
func (h *AdsHandler) report(ctx context.Context, a models.AdAccount, p adsPlatform, cred, from, to string, maxAge time.Duration) (adsReportData, error) {
	key := fmt.Sprintf("%d|%s|%s", a.ID, from, to)
	h.mu.Lock()
	rep, hit := h.cache[key]
	h.mu.Unlock()
	if hit && time.Since(rep.FetchedAt) <= maxAge {
		return rep, nil
	}
	rep, err := p.report(ctx, a, cred, from, to)
	if err != nil {
		return rep, err
	}
	rep.FetchedAt = time.Now()
	if rep.Campaigns == nil {
		rep.Campaigns = []AdEntity{}
	}
	for _, e := range rep.Campaigns {
		rep.Totals.add(e.Metrics)
	}
	h.mu.Lock()
	if len(h.cache) >= adsCacheMax {
		h.cache = map[string]adsReportData{}
	}
	h.cache[key] = rep
	h.mu.Unlock()
	return rep, nil
}

func (h *AdsHandler) Campaigns(c *gin.Context) {
	a, p, cred, ok := h.load(c)
	if !ok {
		return
	}
	from, ok1 := parseAdDay(c.Query("from"))
	to, ok2 := parseAdDay(c.Query("to"))
	if !ok1 || !ok2 || to.Before(from) || to.Sub(from) > maxAdSpanDays*24*time.Hour {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Khoảng ngày không hợp lệ."})
		return
	}
	f, t := from.Format(adDateLayout), to.Format(adDateLayout)
	maxAge := adsCacheTTL
	if c.Query("refresh") == "1" {
		maxAge = adsRefreshMinAge
	}
	rep, err := h.report(c.Request.Context(), a, p, cred, f, t, maxAge)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, rep)
}

// ----------------------------------------------------------------- Bật / tắt, ngân sách

var adsIDRe = regexp.MustCompile(`^[0-9]{1,25}$`)

type adsChangeReq struct {
	Kind       string  `json:"kind"` // campaign | group
	ID         string  `json:"id"`
	Active     *bool   `json:"active"`
	Amount     float64 `json:"amount"`
	ConfirmBig bool    `json:"confirm_big"`
}

// target đọc yêu cầu rồi hỏi nền tảng trạng thái hiện tại (không dựa vào số trình duyệt gửi lên hay bộ đệm).
func (h *AdsHandler) target(c *gin.Context) (a models.AdAccount, p adsPlatform, cred string, req adsChangeReq, e AdEntity, ok bool) {
	if a, p, cred, ok = h.load(c); !ok {
		return
	}
	ok = false
	if err := c.ShouldBindJSON(&req); err != nil || !adsIDRe.MatchString(req.ID) || (req.Kind != "campaign" && req.Kind != "group") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	var err error
	if e, err = p.entity(c.Request.Context(), a, cred, req.Kind, req.ID); err != nil {
		h.fail(c, err)
		return
	}
	return a, p, cred, req, e, true
}

func (h *AdsHandler) record(c *gin.Context, a models.AdAccount, e AdEntity, action, oldV, newV string, err error) {
	h.logChange(a, e, action, oldV, newV, tenantOf(c).Name, err)
}

func (h *AdsHandler) logChange(a models.AdAccount, e AdEntity, action, oldV, newV, user string, err error) {
	ch := models.AdChange{WorkspaceID: a.WorkspaceID, Platform: a.Platform, AccountName: a.Name, Currency: a.Currency, TargetID: e.ID,
		TargetName: oneLine(e.Name, 300), Action: action, OldValue: oldV, NewValue: newV, UserName: user}
	if err != nil {
		ch.Error = err.Error()
	}
	h.DB.Create(&ch)
	h.forget(a.ID) // cả khi lỗi: mất mạng giữa chừng thì không biết nền tảng đã nhận hay chưa
}

// finish ghi nhật ký và trả kết quả. Lỗi mạng khi đang ghi = không chắc chắn, phải nói rõ thay vì báo "thất bại".
func (h *AdsHandler) finish(c *gin.Context, a models.AdAccount, e AdEntity, action, oldV, newV string, err error) {
	var ae *adsError
	if errors.As(err, &ae) && ae.Code == "network" {
		err = &adsError{Msg: "Mất kết nối khi đang gửi thay đổi nên chưa chắc đã áp dụng. Hãy bấm Làm mới để kiểm tra trước khi thử lại.", Code: "network"}
	}
	h.record(c, a, e, action, oldV, newV, err)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"item": e})
}

func adsOnOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func (h *AdsHandler) SetStatus(c *gin.Context) {
	a, p, cred, req, e, ok := h.target(c)
	if !ok {
		return
	}
	if req.Active == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	if e.State == "archived" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Chiến dịch đã xoá hoặc lưu trữ nên không bật / tắt được."})
		return
	}
	if e.Active == *req.Active {
		h.forget(a.ID)
		c.JSON(http.StatusOK, gin.H{"item": e})
		return
	}
	old := e.Active
	err := p.setActive(c.Request.Context(), a, cred, e, *req.Active)
	if err == nil {
		// Đọc lại: bật công tắc chưa chắc đã chạy (đang duyệt, chiến dịch cha đang tắt...)
		if now, rerr := p.entity(c.Request.Context(), a, cred, req.Kind, req.ID); rerr == nil && now.Active == *req.Active {
			e = now
		} else if e.Active = *req.Active; e.Active {
			e.State = "active"
		} else {
			e.State = "paused"
		}
	}
	h.finish(c, a, e, "status", adsOnOff(old), adsOnOff(*req.Active), err)
}

// adsRound làm tròn tới đơn vị nhỏ nhất của loại tiền: đồng, xu
func adsRound(v float64, cur string) float64 {
	unit := float64(metaCurrencyUnit(cur))
	return math.Round(v*unit) / unit
}

func (h *AdsHandler) SetBudget(c *gin.Context) {
	a, p, cred, req, e, ok := h.target(c)
	if !ok {
		return
	}
	switch {
	case e.State == "archived":
		c.JSON(http.StatusBadRequest, gin.H{"error": "Chiến dịch đã xoá hoặc lưu trữ nên không đổi ngân sách được."})
		return
	case e.BudgetKind == "shared":
		c.JSON(http.StatusBadRequest, gin.H{"error": "Ngân sách này dùng chung cho nhiều chiến dịch. Hãy đổi trong Google Ads để không ảnh hưởng nhầm chiến dịch khác."})
		return
	case e.BudgetKind != "daily" || e.Budget == nil:
		c.JSON(http.StatusBadRequest, gin.H{"error": "Mục này không có ngân sách hằng ngày để đổi."})
		return
	}
	amount := adsRound(req.Amount, a.Currency)
	if !(amount > 0) || amount > adsMaxBudget {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Ngân sách không hợp lệ."})
		return
	}
	old := *e.Budget
	if amount > old*adsBigChangeTimes && !req.ConfirmBig {
		c.JSON(http.StatusConflict, gin.H{"error": "Ngân sách mới cao hơn nhiều so với hiện tại. Hãy kiểm tra lại số 0.", "code": "confirm_big", "current": old, "amount": amount})
		return
	}
	err := p.setBudget(c.Request.Context(), a, cred, e, amount)
	if err == nil {
		e.Budget = &amount
	}
	num := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	h.finish(c, a, e, "budget", num(old), num(amount), err)
}

func (h *AdsHandler) Changes(c *gin.Context) {
	list := []models.AdChange{}
	h.DB.Where("workspace_id = ?", wsID(c)).Order("id DESC").Limit(50).Find(&list)
	c.JSON(http.StatusOK, gin.H{"changes": list})
}

// adsNum đọc số nằm trong chuỗi JSON ("123.45") hoặc số thường; các nền tảng trả lẫn lộn hai kiểu, TikTok ghi "-" khi không có số.
type adsNum float64

func (n *adsNum) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" || s == "-" {
		*n = 0
		return nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return err
	}
	*n = adsNum(f)
	return nil
}

func adsDecode(body []byte, v any) error {
	if err := json.Unmarshal(body, v); err != nil {
		return &adsError{Msg: "Máy chủ quảng cáo trả về dữ liệu không đọc được. Hãy thử lại sau."}
	}
	return nil
}
