package handlers

// Theo dõi quảng cáo của website (Facebook / Google): cài đặt + gửi đơn hàng thật về nền tảng từ MÁY CHỦ.
//
//	GET  /storefront/sites/:id/tracking        cài đặt (khoá bí mật chỉ trả "đã nhập chưa") + vài lần gửi gần nhất
//	PUT  /storefront/sites/:id/tracking        lưu cài đặt (chỉ chủ tài khoản)
//	POST /storefront/sites/:id/tracking/test   gửi sự kiện thử tới Meta (test_event_code) / GA4 (debug) và báo kết quả
//	GET  /storefront/public/tracking?slug=     phần công khai (ID pixel, chế độ cookie...) để web bán hàng nạp pixel
//
// Vì sao gửi từ máy chủ: pixel trên trình duyệt hay mất sự kiện (iOS, trình chặn quảng cáo, khách đóng tab trước khi tải xong).
// Đơn nào được tạo thì máy chủ gửi "Purchase" về Meta Conversions API (và GA4 Measurement Protocol), kèm mã `event_id` / `transaction_id`
// trùng với pixel trên trình duyệt để nền tảng tự loại trùng. Đơn COD gửi ngay khi đặt; đơn trả tiền trước (VNPay / PayPal / Stripe)
// chỉ gửi khi đã thanh toán. Mỗi đơn chỉ gửi đúng một lần.
//
// Riêng tư: chỉ gửi email / SĐT / họ tên đã BĂM (SHA-256, chuẩn hoá theo yêu cầu của Meta), IP + trình duyệt của khách lúc đặt,
// mã click quảng cáo (fbc, fbp, gclid...). Chế độ cookie "auto" / "always": khách chưa bấm đồng ý thì KHÔNG gửi gì.
//
// An toàn: ID pixel / GA4 / Google Ads được kiểm tra chặt rồi do mã của hệ thống nạp. Mã tuỳ chỉnh (GTM, TikTok...) là JavaScript tuỳ ý
// nên chỉ được chạy trên TÊN MIỀN RIÊNG của website — các website dạng /s/<slug> dùng chung origin với trang quản trị
// (token đăng nhập nằm trong localStorage), chạy mã lạ ở đó là lộ token.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"fb-multipage-crm/internal/models"
	"fb-multipage-crm/internal/security"
)

const (
	consentAuto   = "auto"   // hiện banner cho khách ở nơi luật yêu cầu (EU / Anh / Thuỵ Sĩ / một số nước khác), nơi khác chạy luôn
	consentAlways = "always" // luôn hỏi
	consentOff    = "off"    // không hỏi (bán trong nước)
	maxHeadCode   = 8000
)

// SiteTracking: cài đặt theo dõi quảng cáo của một website (không có bản nháp / xuất bản: có hiệu lực ngay khi lưu).
type SiteTracking struct {
	ID               uint      `gorm:"primaryKey" json:"-"`
	StorefrontID     uint      `gorm:"uniqueIndex;not null" json:"-"`
	MetaPixelID      string    `gorm:"size:32" json:"meta_pixel_id"`
	MetaCapiTokenEnc string    `gorm:"type:text" json:"-"`
	MetaTestCode     string    `gorm:"size:40" json:"meta_test_code"` // "TEST12345" lấy ở Events Manager → Test events
	GA4ID            string    `gorm:"size:32" json:"ga4_id"`         // G-XXXXXXXXXX
	GA4SecretEnc     string    `gorm:"type:text" json:"-"`            // API secret của Measurement Protocol
	GadsID           string    `gorm:"size:32" json:"gads_id"`        // AW-123456789
	GadsLabel        string    `gorm:"size:64" json:"gads_label"`     // nhãn chuyển đổi "Purchase"
	ConsentMode      string    `gorm:"size:8" json:"consent_mode"`
	HeadCode         string    `gorm:"type:text" json:"head_code"` // chỉ chạy trên tên miền riêng
	UpdatedAt        time.Time `json:"updated_at"`
}

func migrateSiteTracking(db *gorm.DB) {
	_ = db.AutoMigrate(&SiteTracking{})
}

var (
	metaPixelRe = regexp.MustCompile(`^\d{6,20}$`)
	ga4IDRe     = regexp.MustCompile(`^G-[A-Za-z0-9]{6,14}$`)
	gadsIDRe    = regexp.MustCompile(`^AW-\d{6,14}$`)
	gadsLabelRe = regexp.MustCompile(`^[A-Za-z0-9_-]{6,40}$`)
	testCodeRe  = regexp.MustCompile(`^[A-Za-z0-9_-]{3,30}$`)
	ga4SecretRe = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)
	metaTokenRe = regexp.MustCompile(`^[A-Za-z0-9_|.\-]{20,600}$`)
)

// Địa chỉ các dịch vụ bên ngoài (biến để test thay bằng máy chủ giả)
var (
	metaGraphBase = "https://graph.facebook.com/v21.0"
	ga4Base       = "https://www.google-analytics.com"
	adsClient     = &http.Client{Timeout: 10 * time.Second}
)

func (h *StorefrontHandler) siteTracking(siteID uint) SiteTracking {
	var t SiteTracking
	if h.DB.Where("storefront_id = ?", siteID).Limit(1).Find(&t).RowsAffected == 0 {
		t = SiteTracking{StorefrontID: siteID, ConsentMode: consentAuto}
	}
	if t.ConsentMode == "" {
		t.ConsentMode = consentAuto
	}
	return t
}

func (t SiteTracking) metaOn() bool { return t.MetaPixelID != "" && t.MetaCapiTokenEnc != "" }
func (t SiteTracking) ga4On() bool  { return t.GA4ID != "" && t.GA4SecretEnc != "" }

// ----------------------------------------------------------------- Dữ liệu đính kèm đơn hàng

// orderAttr: mã nhận diện quảng cáo trình duyệt gửi kèm khi đặt hàng (đã làm sạch).
type orderAttr struct {
	Fbc       string `json:"fbc,omitempty"`        // fb.1.<ms>.<fbclid>
	Fbp       string `json:"fbp,omitempty"`        // fb.1.<ms>.<số ngẫu nhiên>
	Gclid     string `json:"gclid,omitempty"`      // Google Ads
	Gbraid    string `json:"gbraid,omitempty"`     // Google Ads (iOS, app → web)
	Wbraid    string `json:"wbraid,omitempty"`     // Google Ads (iOS, web → app)
	Ttclid    string `json:"ttclid,omitempty"`     // TikTok (để dành)
	GAClient  string `json:"ga_client,omitempty"`  // client_id của GA4 (cookie _ga)
	GASession string `json:"ga_session,omitempty"` // session_id của GA4
	URL       string `json:"url,omitempty"`        // trang thanh toán (event_source_url)
	Consent   bool   `json:"consent"`              // khách đã đồng ý (hoặc nơi khách ở không cần hỏi)
	IP        string `json:"ip,omitempty"`         // máy chủ tự điền
	UA        string `json:"ua,omitempty"`         // máy chủ tự điền
}

// cleanTok chỉ giữ ký tự an toàn của một mã click / client id.
func cleanTok(s string, n int) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range s {
		if b.Len() >= n {
			break
		}
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '_' || r == '-') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// cleanAttr làm sạch dữ liệu từ trình duyệt rồi gắn IP / trình duyệt do máy chủ thấy.
func cleanAttr(in *orderAttr, ip, ua string) orderAttr {
	var a orderAttr
	if in != nil {
		a.Fbc = cleanTok(in.Fbc, 200)
		a.Fbp = cleanTok(in.Fbp, 80)
		a.Gclid = cleanTok(in.Gclid, 200)
		a.Gbraid = cleanTok(in.Gbraid, 200)
		a.Wbraid = cleanTok(in.Wbraid, 200)
		a.Ttclid = cleanTok(in.Ttclid, 200)
		a.GAClient = cleanTok(in.GAClient, 60)
		a.GASession = cleanTok(in.GASession, 30)
		a.Consent = in.Consent
		if u, err := url.Parse(strings.TrimSpace(in.URL)); err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" {
			u.RawQuery, u.Fragment = "", ""
			a.URL = trimTo(u.String(), 300)
		}
	}
	a.IP = trimTo(ip, 60)
	a.UA = trimTo(ua, 300)
	return a
}

// ----------------------------------------------------------------- Băm dữ liệu khách theo chuẩn Meta / Google

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func hashEmail(e string) string {
	e = strings.ToLower(strings.TrimSpace(e))
	if !strings.Contains(e, "@") {
		return ""
	}
	return sha256Hex(e)
}

// hashPhone: chỉ giữ chữ số, số Việt Nam bắt đầu bằng 0 đổi thành 84 (Meta yêu cầu kèm mã nước).
func hashPhone(p string) string {
	var d strings.Builder
	for _, r := range p {
		if r >= '0' && r <= '9' {
			d.WriteRune(r)
		}
	}
	s := d.String()
	s = strings.TrimPrefix(s, "00")
	if strings.HasPrefix(s, "0") && len(s) >= 9 && len(s) <= 11 {
		s = "84" + s[1:]
	}
	if len(s) < 8 {
		return ""
	}
	return sha256Hex(s)
}

func hashName(n string) string {
	n = strings.ToLower(strings.TrimSpace(n))
	if n == "" {
		return ""
	}
	return sha256Hex(n)
}

// splitName: tên gọi = từ cuối, họ = từ đầu (người Việt: "Nguyễn Văn A" → họ Nguyễn, tên A).
func splitName(full string) (first, last string) {
	f := strings.Fields(full)
	switch len(f) {
	case 0:
		return "", ""
	case 1:
		return f[0], ""
	}
	return f[len(f)-1], f[0]
}

// orderMoney: giá trị + tiền tệ của đơn (ngoại tệ nếu khách đã trả bằng ngoại tệ, còn lại VND).
func orderMoney(o ShopOrder) (float64, string) {
	if o.Currency != "" && o.ForeignMinor > 0 {
		return float64(o.ForeignMinor) / math.Pow10(currencyDecimals(o.Currency, o.PaymentMethod)), o.Currency
	}
	return float64(o.Total), "VND"
}

// ----------------------------------------------------------------- Gửi về Meta / Google

func adsPostJSON(u string, body any) (int, []byte, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return 0, nil, err
	}
	req, err := http.NewRequest(http.MethodPost, u, bytes.NewReader(raw))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := adsClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, b, nil
}

// metaPurchaseEvent dựng một sự kiện Purchase cho Conversions API.
func metaPurchaseEvent(o ShopOrder, a orderAttr, eventTime time.Time) map[string]any {
	value, cur := orderMoney(o)
	ud := map[string]any{}
	if h := hashEmail(o.Email); h != "" {
		ud["em"] = []string{h}
	}
	if h := hashPhone(o.Phone); h != "" {
		ud["ph"] = []string{h}
	}
	first, last := splitName(o.CustomerName)
	if h := hashName(first); h != "" {
		ud["fn"] = []string{h}
	}
	if h := hashName(last); h != "" {
		ud["ln"] = []string{h}
	}
	if a.Fbc != "" {
		ud["fbc"] = a.Fbc
	}
	if a.Fbp != "" {
		ud["fbp"] = a.Fbp
	}
	if a.IP != "" {
		ud["client_ip_address"] = a.IP
	}
	if a.UA != "" {
		ud["client_user_agent"] = a.UA
	}
	ids := make([]string, 0, len(o.Items))
	contents := make([]map[string]any, 0, len(o.Items))
	num := 0
	for _, it := range o.Items {
		id := fmt.Sprint(it.ProductID)
		ids = append(ids, id)
		contents = append(contents, map[string]any{"id": id, "quantity": it.Qty, "item_price": it.Price})
		num += it.Qty
	}
	ev := map[string]any{
		"event_name":    "Purchase",
		"event_time":    eventTime.Unix(),
		"event_id":      "purchase_" + o.Code, // trùng eventID của pixel trên trình duyệt → Meta loại trùng
		"action_source": "website",
		"user_data":     ud,
		"custom_data": map[string]any{
			"currency": cur, "value": value, "order_id": o.Code,
			"content_type": "product", "content_ids": ids, "contents": contents, "num_items": num,
		},
	}
	if a.URL != "" {
		ev["event_source_url"] = a.URL
	}
	return ev
}

// sendMeta gửi một lô sự kiện tới Conversions API. Trả (ok, mô tả ngắn).
func (h *StorefrontHandler) sendMeta(t SiteTracking, events []map[string]any, testCode string) (bool, string) {
	token, err := security.DecryptSecret(t.MetaCapiTokenEnc, h.encKey())
	if err != nil || token == "" {
		return false, "không đọc được token Meta"
	}
	body := map[string]any{"data": events}
	if testCode != "" {
		body["test_event_code"] = testCode
	}
	u := fmt.Sprintf("%s/%s/events?access_token=%s", metaGraphBase, t.MetaPixelID, url.QueryEscape(token))
	status, resp, err := adsPostJSON(u, body)
	if err != nil {
		return false, "không kết nối được Meta"
	}
	var out struct {
		EventsReceived int    `json:"events_received"`
		FbtraceID      string `json:"fbtrace_id"`
		Error          *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(resp, &out)
	if status != http.StatusOK || out.Error != nil {
		msg := fmt.Sprintf("HTTP %d", status)
		if out.Error != nil {
			msg = trimTo(out.Error.Message, 160)
		}
		return false, msg
	}
	return true, fmt.Sprintf("Meta nhận %d sự kiện", out.EventsReceived)
}

// ga4PurchaseBody dựng sự kiện purchase cho Measurement Protocol.
func ga4PurchaseBody(o ShopOrder, a orderAttr) map[string]any {
	value, cur := orderMoney(o)
	items := make([]map[string]any, 0, len(o.Items))
	for _, it := range o.Items {
		items = append(items, map[string]any{"item_id": fmt.Sprint(it.ProductID), "item_name": it.Name, "price": it.Price, "quantity": it.Qty})
	}
	cid := a.GAClient
	if cid == "" {
		cid = "srv." + o.Code // không có cookie _ga: vẫn ghi được đơn (không gắn được với phiên quảng cáo)
	}
	params := map[string]any{"transaction_id": o.Code, "value": value, "currency": cur, "items": items, "engagement_time_msec": 100}
	if a.GASession != "" {
		params["session_id"] = a.GASession
	}
	return map[string]any{"client_id": cid, "events": []map[string]any{{"name": "purchase", "params": params}}}
}

func (h *StorefrontHandler) sendGA4(t SiteTracking, body map[string]any, debug bool) (bool, string) {
	secret, err := security.DecryptSecret(t.GA4SecretEnc, h.encKey())
	if err != nil || secret == "" {
		return false, "không đọc được API secret GA4"
	}
	path := "/mp/collect"
	if debug {
		path = "/debug/mp/collect"
	}
	u := fmt.Sprintf("%s%s?measurement_id=%s&api_secret=%s", ga4Base, path, url.QueryEscape(t.GA4ID), url.QueryEscape(secret))
	status, resp, err := adsPostJSON(u, body)
	if err != nil {
		return false, "không kết nối được Google"
	}
	if debug {
		var out struct {
			Validation []struct {
				Description string `json:"description"`
			} `json:"validationMessages"`
		}
		_ = json.Unmarshal(resp, &out)
		if status == http.StatusOK && len(out.Validation) == 0 {
			return true, "GA4 chấp nhận sự kiện"
		}
		if len(out.Validation) > 0 {
			return false, trimTo(out.Validation[0].Description, 160)
		}
		return false, fmt.Sprintf("HTTP %d", status)
	}
	if status/100 != 2 {
		return false, fmt.Sprintf("HTTP %d", status)
	}
	return true, "đã gửi"
}

// sendOrderPurchase gửi Purchase của một đơn về Meta / GA4 (gọi trong goroutine). Chỉ gửi đúng một lần cho mỗi đơn.
func (h *StorefrontHandler) sendOrderPurchase(orderID uint) {
	defer func() { _ = recover() }()
	var o ShopOrder
	if h.DB.First(&o, orderID).Error != nil {
		return
	}
	// COD: tính là đơn thật ngay khi đặt; thanh toán online: chờ tiền về
	if o.PaymentMethod != "cod" && o.PaymentStatus != "paid" {
		return
	}
	t := h.siteTracking(o.StorefrontID)
	if !t.metaOn() && !t.ga4On() {
		return // chưa cấu hình: không đánh dấu, để đơn cũ không bị gửi bù khi cấu hình sau
	}
	// Chốt gửi một lần (nhiều nơi cùng gọi: lúc đặt, IPN VNPay, xác nhận PayPal / Stripe)
	if h.DB.Model(&ShopOrder{}).Where("id = ? AND (ads_sent = '' OR ads_sent IS NULL)", o.ID).Update("ads_sent", "sending").RowsAffected == 0 {
		return
	}
	var a orderAttr
	_ = json.Unmarshal([]byte(o.AttrJSON), &a)
	finish := func(state, log string) {
		h.DB.Model(&ShopOrder{}).Where("id = ?", o.ID).Updates(map[string]any{"ads_sent": state, "ads_log": trimTo(log, 300)})
	}
	if !a.Consent && t.ConsentMode != consentOff {
		finish("skipped", "Khách chưa đồng ý cookie nên không gửi.")
		return
	}
	var parts []string
	allOK := true
	if t.metaOn() {
		ok, msg := h.sendMetaRetry(t, []map[string]any{metaPurchaseEvent(o, a, time.Now())}, "")
		allOK = allOK && ok
		parts = append(parts, "Meta: "+msg)
	}
	if t.ga4On() {
		ok, msg := h.sendGA4Retry(t, ga4PurchaseBody(o, a))
		allOK = allOK && ok
		parts = append(parts, "GA4: "+msg)
	}
	state := "done"
	if !allOK {
		state = "failed"
	}
	finish(state, strings.Join(parts, " · "))
}

var adsRetryWait = 2 * time.Second

// Thử lại một lần khi lỗi mạng / 5xx (lỗi cấu hình như sai token thì không thử lại).
func (h *StorefrontHandler) sendMetaRetry(t SiteTracking, ev []map[string]any, test string) (bool, string) {
	ok, msg := h.sendMeta(t, ev, test)
	if !ok && (strings.Contains(msg, "kết nối") || strings.Contains(msg, "HTTP 5")) {
		time.Sleep(adsRetryWait)
		return h.sendMeta(t, ev, test)
	}
	return ok, msg
}

func (h *StorefrontHandler) sendGA4Retry(t SiteTracking, body map[string]any) (bool, string) {
	ok, msg := h.sendGA4(t, body, false)
	if !ok && (strings.Contains(msg, "kết nối") || strings.Contains(msg, "HTTP 5")) {
		time.Sleep(adsRetryWait)
		return h.sendGA4(t, body, false)
	}
	return ok, msg
}

// ----------------------------------------------------------------- API cho chủ shop

type trackingRecent struct {
	Code      string    `json:"code"`
	State     string    `json:"state"`
	Log       string    `json:"log"`
	CreatedAt time.Time `json:"created_at"`
}

func (h *StorefrontHandler) trackingView(sf *models.Storefront) gin.H {
	t := h.siteTracking(sf.ID)
	recent := []trackingRecent{}
	h.DB.Model(&ShopOrder{}).
		Select("code, ads_sent AS state, ads_log AS log, created_at").
		Where("storefront_id = ? AND ads_sent <> ''", sf.ID).Order("id DESC").Limit(8).Scan(&recent)
	return gin.H{
		"settings": t, "meta_token_set": t.MetaCapiTokenEnc != "", "ga4_secret_set": t.GA4SecretEnc != "",
		"recent": recent, "custom_domain": h.ownDomainReady(sf), "domain": sf.Domain,
	}
}

// ownDomainReady: website có TÊN MIỀN RIÊNG thật (không phải tên miền của hệ thống / *.pages.dev) đã gắn xong hoặc chờ kích hoạt.
// Chỉ khi đó mới cho chạy mã tuỳ chỉnh (xem ghi chú đầu file).
func (h *StorefrontHandler) ownDomainReady(sf *models.Storefront) bool {
	return h.hasCustomDomain(sf) && (sf.DomainStatus == "active" || sf.DomainStatus == "manual")
}

// GetTracking GET /api/v1/storefront/sites/:id/tracking
func (h *StorefrontHandler) GetTracking(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, h.trackingView(sf))
}

// SaveTracking PUT /api/v1/storefront/sites/:id/tracking
func (h *StorefrontHandler) SaveTracking(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	var req struct {
		MetaPixelID    string `json:"meta_pixel_id"`
		MetaCapiToken  string `json:"meta_capi_token"` // để trống = giữ token cũ
		ClearMetaToken bool   `json:"clear_meta_token"`
		MetaTestCode   string `json:"meta_test_code"`
		GA4ID          string `json:"ga4_id"`
		GA4Secret      string `json:"ga4_secret"` // để trống = giữ secret cũ
		ClearGA4Secret bool   `json:"clear_ga4_secret"`
		GadsID         string `json:"gads_id"`
		GadsLabel      string `json:"gads_label"`
		ConsentMode    string `json:"consent_mode"`
		HeadCode       string `json:"head_code"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	t := h.siteTracking(sf.ID)
	t.StorefrontID = sf.ID
	bad := func(msg string) { c.JSON(http.StatusBadRequest, gin.H{"error": msg}) }

	t.MetaPixelID = strings.TrimSpace(req.MetaPixelID)
	if t.MetaPixelID != "" && !metaPixelRe.MatchString(t.MetaPixelID) {
		bad("Pixel ID của Meta chỉ gồm chữ số (6–20 số).")
		return
	}
	t.MetaTestCode = strings.TrimSpace(req.MetaTestCode)
	if t.MetaTestCode != "" && !testCodeRe.MatchString(t.MetaTestCode) {
		bad("Mã sự kiện thử (Test Event Code) không hợp lệ, ví dụ TEST12345.")
		return
	}
	if req.ClearMetaToken {
		t.MetaCapiTokenEnc = ""
	}
	if s := strings.TrimSpace(req.MetaCapiToken); s != "" {
		if !metaTokenRe.MatchString(s) {
			bad("Access Token của Conversions API không hợp lệ.")
			return
		}
		enc, err := security.EncryptSecret(s, h.encKey())
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Không mã hoá được token."})
			return
		}
		t.MetaCapiTokenEnc = enc
	}
	if t.MetaCapiTokenEnc != "" && t.MetaPixelID == "" {
		bad("Cần nhập Pixel ID để dùng Conversions API.")
		return
	}

	t.GA4ID = strings.TrimSpace(req.GA4ID)
	if t.GA4ID != "" && !ga4IDRe.MatchString(t.GA4ID) {
		bad("Measurement ID của GA4 có dạng G-XXXXXXXXXX.")
		return
	}
	if req.ClearGA4Secret {
		t.GA4SecretEnc = ""
	}
	if s := strings.TrimSpace(req.GA4Secret); s != "" {
		if !ga4SecretRe.MatchString(s) {
			bad("API secret của GA4 không hợp lệ.")
			return
		}
		enc, err := security.EncryptSecret(s, h.encKey())
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Không mã hoá được API secret."})
			return
		}
		t.GA4SecretEnc = enc
	}
	if t.GA4SecretEnc != "" && t.GA4ID == "" {
		bad("Cần nhập Measurement ID để gửi sự kiện từ máy chủ lên GA4.")
		return
	}

	t.GadsID = strings.TrimSpace(req.GadsID)
	t.GadsLabel = strings.TrimSpace(req.GadsLabel)
	if t.GadsID != "" && !gadsIDRe.MatchString(t.GadsID) {
		bad("Mã chuyển đổi Google Ads có dạng AW-123456789.")
		return
	}
	if t.GadsLabel != "" && !gadsLabelRe.MatchString(t.GadsLabel) {
		bad("Nhãn chuyển đổi Google Ads không hợp lệ.")
		return
	}
	if t.GadsLabel != "" && t.GadsID == "" {
		bad("Cần nhập mã AW-... cùng với nhãn chuyển đổi.")
		return
	}

	switch req.ConsentMode {
	case consentAuto, consentAlways, consentOff:
		t.ConsentMode = req.ConsentMode
	case "":
	default:
		bad("Chế độ cookie không hợp lệ.")
		return
	}

	code := strings.TrimSpace(req.HeadCode)
	if len(code) > maxHeadCode {
		bad(fmt.Sprintf("Mã tuỳ chỉnh tối đa %d ký tự.", maxHeadCode))
		return
	}
	if code != "" && !h.ownDomainReady(sf) {
		bad("Mã tuỳ chỉnh (GTM, TikTok...) chỉ dùng được khi website đã có tên miền riêng, vì lý do an toàn.")
		return
	}
	t.HeadCode = code

	if err := h.DB.Save(&t).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Không lưu được cài đặt theo dõi."})
		return
	}
	c.JSON(http.StatusOK, h.trackingView(sf))
}

// TestTracking POST /api/v1/storefront/sites/:id/tracking/test — gửi một đơn "thử" để chủ shop thấy nó có tới nơi không.
func (h *StorefrontHandler) TestTracking(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	t := h.siteTracking(sf.ID)
	now := time.Now()
	o := ShopOrder{
		Code: fmt.Sprintf("TEST%d", now.Unix()), Total: 100000, PaymentMethod: "cod", CustomerName: "Khach Thu", Email: "test@example.com", Phone: "0900000000",
		Items: []ShopOrderItem{{ProductID: 1, Name: "Sản phẩm thử", Price: 100000, Qty: 1, LineTotal: 100000}},
	}
	a := orderAttr{IP: c.ClientIP(), UA: c.Request.UserAgent(), Consent: true}
	res := gin.H{}
	if t.metaOn() {
		if t.MetaTestCode == "" {
			res["meta"] = gin.H{"ok": false, "message": "Hãy nhập Test Event Code (Events Manager → Test events) để gửi thử mà không tính vào số liệu thật."}
		} else {
			ok, msg := h.sendMeta(t, []map[string]any{metaPurchaseEvent(o, a, now)}, t.MetaTestCode)
			res["meta"] = gin.H{"ok": ok, "message": msg}
		}
	}
	if t.ga4On() {
		ok, msg := h.sendGA4(t, ga4PurchaseBody(o, a), true)
		res["ga4"] = gin.H{"ok": ok, "message": msg}
	}
	if len(res) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Chưa nhập Pixel ID + token Meta hoặc Measurement ID + API secret GA4 để gửi thử."})
		return
	}
	c.JSON(http.StatusOK, res)
}

// PublicTracking GET /api/v1/storefront/public/tracking?slug= — cấu hình công khai để web bán hàng nạp pixel.
func (h *StorefrontHandler) PublicTracking(c *gin.Context) {
	sf, ok := h.publishedSiteBySlug(c.Query("slug"))
	if !ok {
		c.JSON(http.StatusOK, gin.H{"consent_mode": consentAuto})
		return
	}
	t := h.siteTracking(sf.ID)
	out := gin.H{
		"meta_pixel_id": t.MetaPixelID, "ga4_id": t.GA4ID, "gads_id": t.GadsID, "gads_label": t.GadsLabel,
		"consent_mode": t.ConsentMode,
	}
	// Mã tuỳ chỉnh chỉ trao cho trang chạy trên đúng tên miền riêng của website (xem ghi chú đầu file)
	if t.HeadCode != "" && h.ownDomainReady(sf) {
		if o, err := url.Parse(c.GetHeader("Origin")); err == nil && sameSiteHost(o.Hostname(), sf.Domain) {
			out["head_code"] = t.HeadCode
			out["head_code_host"] = sf.Domain
		}
	}
	c.Header("Vary", "Origin") // phản hồi đổi theo origin (có / không có mã tuỳ chỉnh): cache không được trộn lẫn
	c.Header("Cache-Control", "public, max-age=60")
	c.JSON(http.StatusOK, out)
}

// sameSiteHost: so tên miền, bỏ "www." và không phân biệt hoa thường.
func sameSiteHost(a, b string) bool {
	norm := func(s string) string { return strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s)), "www.") }
	return norm(a) != "" && norm(a) == norm(b)
}
