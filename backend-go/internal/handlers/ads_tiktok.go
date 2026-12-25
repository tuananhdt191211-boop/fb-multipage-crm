package handlers

// TikTok Ads (API for Business v1.3) cho trang Quảng cáo.
// Khách tự tạo app ở TikTok API for Business, uỷ quyền rồi dán App ID, Secret và mã uỷ quyền (hoặc access token). Token dài hạn không tự hết hạn.
// Mọi câu trả lời là HTTP 200 kèm {code, message, data}; code khác 0 là lỗi. Tham số dạng mảng trên URL phải viết thành JSON.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"fb-multipage-crm/internal/models"
)

// TIKTOK_ADS_BASE chỉ dùng khi chạy thử với máy chủ giả.
var tiktokAdsBase = adsBase("TIKTOK_ADS_BASE", "https://business-api.tiktok.com/open_api/v1.3")

const (
	tiktokPageSize = 1000
	tiktokMaxPages = 10
	tiktokMaxDays  = 365 // một lần hỏi báo cáo
	tiktokCodeTTL  = time.Hour
)

var adsPlatformNames = map[string]string{models.AdPlatformMeta: "Facebook", models.AdPlatformGoogle: "Google", models.AdPlatformTikTok: "TikTok"}

type tiktokAds struct {
	http   *http.Client
	upload *http.Client // gửi video: lâu hơn nhiều so với các lượt gọi thường

	mu      sync.Mutex
	tokens  map[string]tiktokExchange // mã uỷ quyền đã đổi thành token
	regions map[string]tiktokRegions
}

type tiktokExchange struct {
	token string
	at    time.Time
}

func newTikTokAds(hc *http.Client) *tiktokAds {
	return &tiktokAds{http: hc, upload: &http.Client{Timeout: 10 * time.Minute}, tokens: map[string]tiktokExchange{}, regions: map[string]tiktokRegions{}}
}

// tiktokKey: thứ khách nhập (Code) và thứ được mã hoá lưu lại (Token)
type tiktokKey struct {
	AppID  string `json:"app_id"`
	Secret string `json:"secret"`
	Code   string `json:"code,omitempty"`
	Token  string `json:"token,omitempty"`
}

type tiktokPage struct {
	TotalPage int `json:"total_page"`
}

func tiktokError(status, code int, msg string) error {
	switch code {
	case 0:
		if status >= 200 && status < 300 {
			return nil
		}
	case 40100, 40133:
		return &adsError{Msg: "TikTok đang giới hạn số lượt gọi. Hãy thử lại sau ít phút.", Code: "rate_limited"}
	case 40102, 40103, 40104, 40105:
		return &adsError{Msg: "TikTok không chấp nhận token (đã bị thu hồi hoặc hết hạn). Hãy uỷ quyền lại và kết nối lại.", Code: "reconnect"}
	case 40001:
		return &adsError{Msg: "App TikTok hoặc người uỷ quyền chưa đủ quyền cho việc này. TikTok báo: " + msg, Code: "permission"}
	}
	switch {
	case status == http.StatusTooManyRequests:
		return &adsError{Msg: "TikTok đang giới hạn số lượt gọi. Hãy thử lại sau ít phút.", Code: "rate_limited"}
	case status >= 500 || code >= 50000 && code < 60000:
		return &adsError{Msg: "TikTok đang bận. Hãy thử lại sau ít phút."}
	case msg == "":
		return &adsError{Msg: fmt.Sprintf("TikTok trả lỗi HTTP %d. Hãy thử lại sau.", status)}
	}
	return &adsError{Msg: "TikTok báo lỗi: " + msg}
}

// call: in = nil thì gửi GET với q, ngược lại POST JSON
func (t *tiktokAds) call(ctx context.Context, path, token string, q url.Values, in, out any) error {
	method, addr := http.MethodGet, tiktokAdsBase+path
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		method, body = http.MethodPost, bytes.NewReader(b)
	} else {
		addr += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, addr, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return t.send(t.http, req, token, out)
}

func (t *tiktokAds) send(hc *http.Client, req *http.Request, token string, out any) error {
	if token != "" {
		req.Header.Set("Access-Token", token)
	}
	status, body, err := adsDo(hc, req)
	if err != nil {
		return err
	}
	var r struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if json.Unmarshal(body, &r) != nil {
		if err := tiktokError(status, 0, ""); err != nil {
			return err
		}
		return adsDecode(body, &r)
	}
	if err := tiktokError(status, r.Code, r.Message); err != nil {
		return err
	}
	if out == nil || len(r.Data) == 0 {
		return nil
	}
	return adsDecode(r.Data, out)
}

func tiktokToken(cred string) string {
	var k tiktokKey
	_ = json.Unmarshal([]byte(cred), &k)
	return k.Token
}

func tiktokJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// ----------------------------------------------------------------- Kết nối

// tiktokCode lấy mã uỷ quyền trong địa chỉ mà TikTok chuyển về sau khi khách bấm đồng ý; "" = không phải địa chỉ
func tiktokCode(s string) string {
	if i := strings.Index(s, "auth_code="); i >= 0 {
		code, _, _ := strings.Cut(s[i+len("auth_code="):], "&")
		code, _, _ = strings.Cut(code, "#")
		if v, err := url.QueryUnescape(code); err == nil {
			return v
		}
	}
	return ""
}

// prepare nhận {"app_id","secret","code"}; code là địa chỉ có auth_code, mã uỷ quyền, hoặc access token có sẵn.
// Mã uỷ quyền chỉ đổi được MỘT lần, trong khi bước xem trước và bước lưu đều gọi hàm này: kết quả được giữ trong RAM.
func (t *tiktokAds) prepare(ctx context.Context, raw string) (string, *time.Time, error) {
	var k tiktokKey
	if json.Unmarshal([]byte(raw), &k) != nil || !adsIDRe.MatchString(strings.TrimSpace(k.AppID)) || strings.TrimSpace(k.Secret) == "" {
		return "", nil, adsInvalid("Hãy nhập App ID (chỉ gồm chữ số) và Secret của app TikTok.")
	}
	k.AppID, k.Secret, k.Code = strings.TrimSpace(k.AppID), strings.TrimSpace(k.Secret), strings.TrimSpace(k.Code)
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(k.AppID+"|"+k.Secret+"|"+k.Code)))
	t.mu.Lock()
	old, ok := t.tokens[key]
	t.mu.Unlock()
	if ok && time.Since(old.at) < tiktokCodeTTL {
		return tiktokJSON(tiktokKey{AppID: k.AppID, Secret: k.Secret, Token: old.token}), nil, nil
	}
	code := tiktokCode(k.Code)
	if code == "" {
		if k.Code == "" || strings.ContainsAny(k.Code, " /?&") {
			return "", nil, adsInvalid("Hãy dán địa chỉ có auth_code mà TikTok chuyển về, hoặc access token.")
		}
		// Mã trần: token và mã uỷ quyền trông giống nhau, nên thử như token trước
		cred := tiktokJSON(tiktokKey{AppID: k.AppID, Secret: k.Secret, Token: k.Code})
		_, err := t.advertisers(ctx, cred)
		var ae *adsError
		if err == nil || (errors.As(err, &ae) && (ae.Code == "network" || ae.Code == "rate_limited")) {
			return cred, nil, err
		}
		code = k.Code
	}
	var r struct {
		Token string `json:"access_token"`
	}
	if err := t.call(ctx, "/oauth2/access_token/", "", nil, map[string]string{"app_id": k.AppID, "secret": k.Secret, "auth_code": code}, &r); err != nil {
		var ae *adsError
		if errors.As(err, &ae) && (ae.Code == "network" || ae.Code == "rate_limited") {
			return "", nil, err
		}
		return "", nil, adsInvalid("TikTok không nhận mã này. Mã uỷ quyền chỉ dùng được một lần trong 1 giờ: hãy uỷ quyền lại để lấy mã mới, và kiểm tra App ID, Secret. (" + err.Error() + ")")
	}
	if r.Token == "" {
		return "", nil, &adsError{Msg: "TikTok không trả về token. Hãy uỷ quyền lại."}
	}
	t.mu.Lock()
	for id, v := range t.tokens {
		if time.Since(v.at) > tiktokCodeTTL {
			delete(t.tokens, id)
		}
	}
	t.tokens[key] = tiktokExchange{r.Token, time.Now()}
	t.mu.Unlock()
	return tiktokJSON(tiktokKey{AppID: k.AppID, Secret: k.Secret, Token: r.Token}), nil, nil
}

func (t *tiktokAds) advertisers(ctx context.Context, cred string) ([]string, error) {
	var k tiktokKey
	_ = json.Unmarshal([]byte(cred), &k)
	var r struct {
		List []struct {
			ID string `json:"advertiser_id"`
		} `json:"list"`
	}
	err := t.call(ctx, "/oauth2/advertiser/get/", k.Token, url.Values{"app_id": {k.AppID}, "secret": {k.Secret}}, nil, &r)
	var ids []string
	for _, v := range r.List {
		if adsIDRe.MatchString(v.ID) {
			ids = append(ids, v.ID)
		}
	}
	return ids, err
}

func (t *tiktokAds) accounts(ctx context.Context, cred string) ([]adsFound, error) {
	ids, err := t.advertisers(ctx, cred)
	if err != nil {
		return nil, err
	}
	var out []adsFound
	for len(ids) > 0 {
		n := min(len(ids), 50)
		var r struct {
			List []struct {
				ID       string `json:"advertiser_id"`
				Name     string `json:"name"`
				Currency string `json:"currency"`
				Zone     string `json:"timezone"`
				ZoneName string `json:"display_timezone"` // Asia/Ho_Chi_Minh; "timezone" có thể chỉ là độ lệch
				Status   string `json:"status"`
			} `json:"list"`
		}
		q := url.Values{"advertiser_ids": {tiktokJSON(ids[:n])}, "fields": {`["advertiser_id","name","currency","timezone","display_timezone","status"]`}}
		if err := t.call(ctx, "/advertiser/info/", tiktokToken(cred), q, nil, &r); err != nil {
			return nil, err
		}
		ids = ids[n:]
		for _, v := range r.List {
			f := adsFound{ID: v.ID, Name: v.Name, Currency: v.Currency, Timezone: v.ZoneName, Usable: v.Status == "STATUS_ENABLE"}
			if f.Timezone == "" {
				f.Timezone = v.Zone
			}
			if f.Name == "" {
				f.Name = f.ID
			}
			if adsIDRe.MatchString(f.ID) {
				out = append(out, f)
			}
		}
	}
	return out, nil
}

// ----------------------------------------------------------------- Số liệu

// tiktokItem: chiến dịch hoặc nhóm quảng cáo
type tiktokItem struct {
	CampaignID   string `json:"campaign_id"`
	CampaignName string `json:"campaign_name"`
	GroupID      string `json:"adgroup_id"`
	GroupName    string `json:"adgroup_name"`
	Status       string `json:"operation_status"`
	Detail       string `json:"secondary_status"`
	BudgetMode   string `json:"budget_mode"`
	Budget       adsNum `json:"budget"`
	Objective    string `json:"objective_type"`
}

func (c tiktokItem) toEntity(group bool) AdEntity {
	e := AdEntity{ID: c.CampaignID, Name: c.CampaignName, Active: c.Status == "ENABLE", objective: c.Objective}
	if group {
		e.ID, e.Name = c.GroupID, c.GroupName
	}
	e.State = tiktokState(c.Status, c.Detail)
	if e.State == "archived" {
		e.Active = false
		return e
	}
	if v := float64(c.Budget); v > 0 {
		switch c.BudgetMode {
		case "BUDGET_MODE_DAY", "BUDGET_MODE_DYNAMIC_DAILY_BUDGET":
			e.Budget, e.BudgetKind = &v, "daily"
		case "BUDGET_MODE_TOTAL":
			e.Budget, e.BudgetKind = &v, "total"
		}
	}
	return e
}

// tiktokState gom hơn 60 trạng thái chi tiết của TikTok về các trạng thái chung
func tiktokState(status, detail string) string {
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(detail, w) {
				return true
			}
		}
		return false
	}
	switch {
	case status == "DELETE" || has("_DELETE"):
		return "archived"
	case has("TIME_DONE"):
		return "ended"
	case status != "ENABLE" || has("CAMPAIGN_DISABLE"):
		return "paused"
	case strings.HasSuffix(detail, "DELIVERY_OK") || detail == "CAMPAIGN_STATUS_ENABLE":
		return "active"
	case has("BUDGET_EXCEED", "BALANCE_EXCEED", "CAMPAIGN_EXCEED"):
		return "limited"
	case has("DENY", "DISAPPROVED", "UNAVAILABLE", "PUNISH", "UNBIND", "LOST", "FAIL", "MISSING", "EXPIRED", "NO_DELIVERY", "FROZEN", "CANCEL", "USED_BY", "INVALID", "NOT_AVAILABLE", "QUOTA_LIMIT"):
		return "issues"
	case has("AUDIT", "REVIEW", "PENDING", "STATUS_CREATE", "AWAITING"):
		return "review"
	}
	return "active"
}

func tiktokList[T any](ctx context.Context, t *tiktokAds, path, cred string, q url.Values) (all []T, truncated bool, err error) {
	q.Set("page_size", strconv.Itoa(tiktokPageSize))
	for page := 1; page <= tiktokMaxPages; page++ {
		q.Set("page", strconv.Itoa(page))
		var r struct {
			List []T        `json:"list"`
			Page tiktokPage `json:"page_info"`
		}
		if err := t.call(ctx, path, tiktokToken(cred), q, nil, &r); err != nil {
			return nil, false, err
		}
		all = append(all, r.List...)
		if page >= r.Page.TotalPage {
			return all, false, nil
		}
	}
	return all, true, nil
}

type tiktokStat struct {
	Dimensions struct {
		CampaignID string `json:"campaign_id"`
		GroupID    string `json:"adgroup_id"`
	} `json:"dimensions"`
	Metrics struct {
		CampaignID   string `json:"campaign_id"`
		CampaignName string `json:"campaign_name"`
		GroupName    string `json:"adgroup_name"`
		Spend        adsNum `json:"spend"`
		Impressions  adsNum `json:"impressions"`
		Clicks       adsNum `json:"clicks"`
		Orders       adsNum `json:"complete_payment"`            // mua trên website (pixel)
		OrderValue   adsNum `json:"total_complete_payment_rate"` // tên gây nhầm: đây là TỔNG giá trị đơn trên website
		ShopOrders   adsNum `json:"onsite_shopping"`             // mua trong TikTok Shop
		ShopValue    adsNum `json:"total_onsite_shopping_value"`
		Carts        adsNum `json:"web_event_add_to_cart"`
		Chats        adsNum `json:"messaging_total_conversation_tiktok_direct_message"`
		AppChats     adsNum `json:"messaging_total_conversation_instant_messaging_app"`
	} `json:"metrics"`
}

// metrics: "conversion" của TikTok là sự kiện mà nhóm quảng cáo tối ưu (có thể chỉ là lượt nhấp), nên không dùng; chỉ đếm lượt mua.
func (r tiktokStat) metrics() AdMetrics {
	m := r.Metrics
	return AdMetrics{Spend: float64(m.Spend), Impressions: int64(m.Impressions), Clicks: int64(m.Clicks), Messages: float64(m.Chats + m.AppChats),
		Conversions: float64(m.Orders + m.ShopOrders), Value: float64(m.OrderValue + m.ShopValue), Carts: float64(m.Carts)}
}

var (
	tiktokCoreMetrics = []string{"spend", "impressions", "clicks", "complete_payment", "total_complete_payment_rate"}
	tiktokMoreMetrics = []string{"onsite_shopping", "total_onsite_shopping_value", "web_event_add_to_cart",
		"messaging_total_conversation_tiktok_direct_message", "messaging_total_conversation_instant_messaging_app"}
)

// stats: level = CAMPAIGN | ADGROUP | ADVERTISER. Khoảng dài hơn 365 ngày được chia ra nhiều lượt hỏi.
func (t *tiktokAds) stats(ctx context.Context, a models.AdAccount, cred, level, from, to string, metrics []string) (all []tiktokStat, truncated bool, err error) {
	dim := strings.ToLower(level) + "_id"
	q := url.Values{"advertiser_id": {a.ExternalID}, "service_type": {"AUCTION"}, "report_type": {"BASIC"}, "data_level": {"AUCTION_" + level},
		"dimensions": {tiktokJSON([]string{dim})}, "metrics": {tiktokJSON(metrics)}}
	if level != "ADVERTISER" { // mặc định TikTok bỏ qua mục đã xoá, tổng sẽ thiếu
		q.Set("filtering", tiktokJSON([]map[string]string{{"field_name": strings.ToLower(level) + "_status", "filter_type": "IN", "filter_value": `["STATUS_ALL"]`}}))
	}
	start, _ := parseAdDay(from)
	end, _ := parseAdDay(to)
	for !start.After(end) {
		stop := start.AddDate(0, 0, tiktokMaxDays-1)
		if stop.After(end) {
			stop = end
		}
		q.Set("start_date", start.Format(adDateLayout))
		q.Set("end_date", stop.Format(adDateLayout))
		rows, cut, err := tiktokList[tiktokStat](ctx, t, "/report/integrated/get/", cred, q)
		if err != nil {
			return nil, false, err
		}
		all, truncated = append(all, rows...), truncated || cut
		start = stop.AddDate(0, 0, 1)
	}
	return all, truncated, nil
}

// statsAny: tài khoản hoặc thị trường nào không có số tin nhắn / TikTok Shop thì TikTok từ chối cả yêu cầu; khi đó lấy phần chỉ số cơ bản.
func (t *tiktokAds) statsAny(ctx context.Context, a models.AdAccount, cred, level, from, to string, names ...string) ([]tiktokStat, bool, error) {
	core := append(append([]string{}, names...), tiktokCoreMetrics...)
	rows, cut, err := t.stats(ctx, a, cred, level, from, to, append(append([]string{}, core...), tiktokMoreMetrics...))
	var ae *adsError
	if errors.As(err, &ae) && ae.Code == "" {
		log.Printf("[ads] TikTok không nhận đủ chỉ số của tài khoản %d, thử lại với chỉ số cơ bản: %v", a.ID, err)
		return t.stats(ctx, a, cred, level, from, to, core)
	}
	return rows, cut, err
}

func (t *tiktokAds) report(ctx context.Context, a models.AdAccount, cred, from, to string) (adsReportData, error) {
	var rep adsReportData
	q := func() url.Values { return url.Values{"advertiser_id": {a.ExternalID}} }
	camps, tr1, err := tiktokList[tiktokItem](ctx, t, "/campaign/get/", cred, q())
	if err != nil {
		return rep, err
	}
	groups, tr2, err := tiktokList[tiktokItem](ctx, t, "/adgroup/get/", cred, q())
	if err != nil {
		return rep, err
	}
	stats, tr3, err := t.statsAny(ctx, a, cred, "CAMPAIGN", from, to, "campaign_name")
	if err != nil {
		return rep, err
	}
	gstats, tr4, err := t.statsAny(ctx, a, cred, "ADGROUP", from, to, "adgroup_name", "campaign_id")
	if err != nil {
		return rep, err
	}
	rep.Truncated = tr1 || tr2 || tr3 || tr4

	idx := map[string]int{}
	for _, c := range camps {
		idx[c.CampaignID] = len(rep.Campaigns)
		rep.Campaigns = append(rep.Campaigns, c.toEntity(false))
	}
	for _, r := range stats { // số của chiến dịch lấy ở cấp chiến dịch, không cộng từ nhóm
		id, m := r.Dimensions.CampaignID, r.metrics()
		i, ok := idx[id]
		if !ok && m == (AdMetrics{}) {
			continue
		}
		if !ok { // đã xoá nhưng có số liệu trong kỳ
			i = len(rep.Campaigns)
			idx[id] = i
			rep.Campaigns = append(rep.Campaigns, AdEntity{ID: id, Name: r.Metrics.CampaignName, State: "archived"})
		}
		rep.Campaigns[i].Metrics.add(m)
	}
	type at struct{ c, g int }
	gidx := map[string]at{}
	addGroup := func(camp string, e AdEntity) bool {
		i, ok := idx[camp]
		if ok {
			gidx[e.ID] = at{i, len(rep.Campaigns[i].Groups)}
			rep.Campaigns[i].Groups = append(rep.Campaigns[i].Groups, e)
		}
		return ok
	}
	for _, g := range groups {
		addGroup(g.CampaignID, g.toEntity(true))
	}
	for _, r := range gstats {
		id, m := r.Dimensions.GroupID, r.metrics()
		if _, ok := gidx[id]; !ok && (m == (AdMetrics{}) || !addGroup(r.Metrics.CampaignID, AdEntity{ID: id, Name: r.Metrics.GroupName, State: "archived"})) {
			continue
		}
		p := gidx[id]
		rep.Campaigns[p.c].Groups[p.g].Metrics.add(m)
	}
	return rep, nil
}

func (t *tiktokAds) spend(ctx context.Context, a models.AdAccount, cred, from, to string) (float64, error) {
	rows, _, err := t.stats(ctx, a, cred, "ADVERTISER", from, to, []string{"spend"})
	total := 0.0
	for _, r := range rows {
		total += float64(r.Metrics.Spend)
	}
	return total, err
}

// ----------------------------------------------------------------- Bật / tắt, ngân sách, xoá

func tiktokLevel(kind string) string {
	if kind == "group" {
		return "adgroup"
	}
	return "campaign"
}

// entity hỏi trong đúng tài khoản a nên id của tài khoản khác không ra kết quả
func (t *tiktokAds) entity(ctx context.Context, a models.AdAccount, cred, kind, id string) (AdEntity, error) {
	lv := tiktokLevel(kind)
	list, _, err := tiktokList[tiktokItem](ctx, t, "/"+lv+"/get/", cred, url.Values{"advertiser_id": {a.ExternalID}, "filtering": {tiktokJSON(map[string][]string{lv + "_ids": {id}})}})
	if err != nil {
		return AdEntity{}, err
	}
	for _, v := range list {
		if e := v.toEntity(kind == "group"); e.ID == id {
			e.group = kind == "group"
			return e, nil
		}
	}
	return AdEntity{}, &adsError{Msg: "Không tìm thấy chiến dịch trong tài khoản này.", Code: "not_found"}
}

// change: chiến dịch Smart+ kiểu mới phải dùng đường dẫn riêng. Không có trường nào chắc chắn để phân biệt, nên đường thường bị từ chối thì thử đường kia;
// các lệnh này ghi giá trị tuyệt đối nên gửi hai lần cũng không sai.
func (t *tiktokAds) change(ctx context.Context, path, cred string, in map[string]any) error {
	err := t.call(ctx, path, tiktokToken(cred), nil, in, nil)
	var ae *adsError
	if errors.As(err, &ae) && ae.Code == "" && t.call(ctx, "/smart_plus"+path, tiktokToken(cred), nil, in, nil) == nil {
		return nil
	}
	return err
}

func (t *tiktokAds) setStatus(ctx context.Context, a models.AdAccount, cred string, group bool, id, status string) error {
	lv := "campaign"
	if group {
		lv = "adgroup"
	}
	return t.change(ctx, "/"+lv+"/status/update/", cred, map[string]any{"advertiser_id": a.ExternalID, lv + "_ids": []string{id}, "operation_status": status})
}

func (t *tiktokAds) setActive(ctx context.Context, a models.AdAccount, cred string, e AdEntity, active bool) error {
	return t.setStatus(ctx, a, cred, e.group, e.ID, map[bool]string{true: "ENABLE", false: "DISABLE"}[active])
}

func (t *tiktokAds) setBudget(ctx context.Context, a models.AdAccount, cred string, e AdEntity, amount float64) error {
	lv := "campaign"
	if e.group {
		lv = "adgroup"
	}
	return t.change(ctx, "/"+lv+"/update/", cred, map[string]any{"advertiser_id": a.ExternalID, lv + "_id": e.ID, "budget": amount})
}

func (t *tiktokAds) remove(ctx context.Context, a models.AdAccount, cred, kind, id string) error {
	return t.setStatus(ctx, a, cred, kind == "group", id, "DELETE")
}

// ----------------------------------------------------------------- Danh tính, pixel, khu vực

// tiktokIdentity: tài khoản TikTok đứng tên quảng cáo. ID = "loại|mã|trung tâm kinh doanh".
type tiktokIdentity struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Posts  bool   `json:"posts"`  // dùng được video đã đăng
	Upload bool   `json:"upload"` // dùng được video tải lên
}

var tiktokIdentityRe = regexp.MustCompile(`^(CUSTOMIZED_USER|TT_USER|BC_AUTH_TT|AUTH_CODE)\|([A-Za-z0-9_-]{1,80})\|([0-9]{0,25})$`)

func (t *tiktokAds) identities(ctx context.Context, a models.AdAccount, cred string) ([]tiktokIdentity, error) {
	var out []tiktokIdentity
	for page := 1; page <= 3; page++ {
		var r struct {
			List []struct {
				ID     string `json:"identity_id"`
				Type   string `json:"identity_type"`
				Center string `json:"identity_authorized_bc_id"`
				Name   string `json:"display_name"`
				Push   *bool  `json:"can_push_video"`
				Pull   *bool  `json:"can_pull_video"`
			} `json:"identity_list"`
			Page tiktokPage `json:"page_info"`
		}
		q := url.Values{"advertiser_id": {a.ExternalID}, "page": {strconv.Itoa(page)}, "page_size": {"100"}}
		if err := t.call(ctx, "/identity/get/", tiktokToken(cred), q, nil, &r); err != nil {
			return nil, err
		}
		for _, v := range r.List {
			custom := v.Type == "CUSTOMIZED_USER"
			it := tiktokIdentity{ID: v.Type + "|" + v.ID + "|" + v.Center, Name: v.Name,
				Posts: !custom && (v.Pull == nil || *v.Pull), Upload: custom || v.Type != "AUTH_CODE" && (v.Push == nil || *v.Push)}
			if tiktokIdentityRe.MatchString(it.ID) && (it.Posts || it.Upload) {
				out = append(out, it)
			}
		}
		if page >= r.Page.TotalPage {
			break
		}
	}
	return out, nil
}

func (t *tiktokAds) pixels(ctx context.Context, a models.AdAccount, cred string) ([]adsNamed, error) {
	var out []adsNamed
	for page := 1; page <= 5; page++ {
		var r struct {
			List []struct {
				ID   string `json:"pixel_id"`
				Name string `json:"pixel_name"`
			} `json:"pixels"`
			Page tiktokPage `json:"page_info"`
		}
		if err := t.call(ctx, "/pixel/list/", tiktokToken(cred), url.Values{"advertiser_id": {a.ExternalID}, "page": {strconv.Itoa(page)}, "page_size": {"20"}}, nil, &r); err != nil {
			return nil, err
		}
		for _, v := range r.List {
			if adsIDRe.MatchString(v.ID) {
				out = append(out, adsNamed(v))
			}
		}
		if page >= r.Page.TotalPage {
			break
		}
	}
	return out, nil
}

// posts: video đã đăng của một tài khoản TikTok, để chạy Spark Ads
func (t *tiktokAds) posts(ctx context.Context, a models.AdAccount, cred, identity string) ([]adsPost, error) {
	id := tiktokIdentityRe.FindStringSubmatch(identity)
	q := url.Values{"advertiser_id": {a.ExternalID}, "identity_type": {id[1]}, "identity_id": {id[2]}, "item_type": {"VIDEO"}, "count": {"20"}}
	if id[3] != "" {
		q.Set("identity_authorized_bc_id", id[3])
	}
	var r struct {
		List []struct {
			ID    string `json:"item_id"`
			Text  string `json:"text"`
			Video struct {
				Poster string `json:"poster_url"`
			} `json:"video_info"`
		} `json:"video_list"`
	}
	if err := t.call(ctx, "/identity/video/get/", tiktokToken(cred), q, nil, &r); err != nil {
		return nil, err
	}
	out := []adsPost{}
	for _, v := range r.List {
		if adsIDRe.MatchString(v.ID) {
			out = append(out, adsPost{ID: v.ID, Text: cutRunes(v.Text, 200), Image: v.Video.Poster})
		}
	}
	return out, nil
}

type tiktokRegions struct {
	list []tiktokRegion
	at   time.Time
}

type tiktokRegion struct {
	ID      string `json:"location_id"`
	Name    string `json:"name"`
	Parent  string `json:"parent_id"`
	Country string `json:"region_code"`
	Level   string `json:"level"`
}

func adsPlain(s string) string { return strings.ReplaceAll(slugify(s), "-", "") }

// places: TikTok trả cả danh sách quốc gia và tỉnh một lần, nên giữ lại 6 giờ rồi tự tìm
func (t *tiktokAds) places(ctx context.Context, a models.AdAccount, cred, q string) ([]adsPlace, error) {
	t.mu.Lock()
	saved := t.regions[a.ExternalID]
	t.mu.Unlock()
	if time.Since(saved.at) > 6*time.Hour {
		var r struct {
			List []tiktokRegion `json:"region_info"`
		}
		in := url.Values{"advertiser_id": {a.ExternalID}, "placements": {`["PLACEMENT_TIKTOK"]`}, "objective_type": {"TRAFFIC"}, "level_range": {"TO_PROVINCE"}, "language": {"vi"}}
		if err := t.call(ctx, "/tool/region/", tiktokToken(cred), in, nil, &r); err != nil {
			return nil, err
		}
		saved = tiktokRegions{r.List, time.Now()}
		t.mu.Lock()
		if len(t.regions) > 50 {
			t.regions = map[string]tiktokRegions{}
		}
		t.regions[a.ExternalID] = saved
		t.mu.Unlock()
	}
	names := map[string]string{}
	for _, v := range saved.list {
		names[v.ID] = v.Name
	}
	want := adsPlain(q)
	var first, rest []adsPlace // Việt Nam lên trước
	for _, v := range saved.list {
		if want == "" || !strings.Contains(adsPlain(v.Name), want) || !adsIDRe.MatchString(v.ID) {
			continue
		}
		p := adsPlace{ID: v.ID, Name: v.Name, Type: "region"}
		if v.Level == "COUNTRY" {
			p.Type = "country"
		} else if up := names[v.Parent]; up != "" {
			p.Name += ", " + up
		}
		if v.Country == "VN" {
			first = append(first, p)
		} else {
			rest = append(rest, p)
		}
	}
	all := append(first, rest...)
	return all[:min(len(all), 20)], nil
}
