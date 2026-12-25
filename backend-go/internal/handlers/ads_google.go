package handlers

// Google Ads API (REST) cho trang Quảng cáo.
// Đăng nhập bằng tài khoản dịch vụ (service account) mà khách thêm vào Google Ads. Từ 9/2026 Google bỏ developer token:
// quyền API đi theo dự án Google Cloud của tài khoản dịch vụ.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"fb-multipage-crm/internal/models"

	"github.com/golang-jwt/jwt/v5"
)

// Biến môi trường chỉ dùng khi chạy thử với máy chủ giả. Địa chỉ lấy token KHÔNG đọc từ tệp khoá khách dán (tránh bị trỏ đi nơi khác).
var (
	googleAdsBase  = adsBase("GOOGLE_ADS_BASE", "https://googleads.googleapis.com/v26")
	googleTokenURL = adsBase("GOOGLE_ADS_TOKEN_URL", "https://oauth2.googleapis.com/token")
)

const (
	googleAdsScope = "https://www.googleapis.com/auth/adwords"
	googleMaxPages = 5 // mỗi trang 10.000 dòng
	googleMaxRoots = 20
)

type googleToken struct {
	value string
	exp   time.Time
}

type googleAds struct {
	http   *http.Client
	mu     sync.Mutex
	tokens map[string]googleToken
}

// googleKey: phần cần dùng của tệp JSON khoá tài khoản dịch vụ
type googleKey struct {
	Type       string `json:"type"`
	Email      string `json:"client_email"`
	PrivateKey string `json:"private_key"`
	KeyID      string `json:"private_key_id"`
}

func (g *googleAds) prepare(ctx context.Context, raw string) (string, *time.Time, error) {
	var k googleKey
	if json.Unmarshal([]byte(raw), &k) != nil || k.Type != "service_account" || k.Email == "" {
		return "", nil, &adsError{Msg: "Đây không phải tệp khoá JSON của tài khoản dịch vụ Google. Hãy dán toàn bộ nội dung tệp .json.", Code: "invalid"}
	}
	if _, err := jwt.ParseRSAPrivateKeyFromPEM([]byte(k.PrivateKey)); err != nil {
		return "", nil, &adsError{Msg: "Khoá riêng trong tệp JSON không đọc được. Hãy tạo khoá mới và dán lại toàn bộ tệp.", Code: "invalid"}
	}
	b, _ := json.Marshal(k)
	_, err := g.token(ctx, string(b))
	return string(b), nil, err
}

func (g *googleAds) token(ctx context.Context, cred string) (string, error) {
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(cred)))
	g.mu.Lock()
	t, ok := g.tokens[key]
	g.mu.Unlock()
	if ok && time.Until(t.exp) > time.Minute {
		return t.value, nil
	}
	reconnect := &adsError{Msg: "Google không chấp nhận khoá của tài khoản dịch vụ (có thể đã bị xoá). Hãy tạo khoá mới và kết nối lại.", Code: "reconnect"}
	var k googleKey
	if err := json.Unmarshal([]byte(cred), &k); err != nil {
		return "", reconnect
	}
	pk, err := jwt.ParseRSAPrivateKeyFromPEM([]byte(k.PrivateKey))
	if err != nil {
		return "", reconnect
	}
	now := time.Now()
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss": k.Email, "scope": googleAdsScope, "aud": "https://oauth2.googleapis.com/token", "iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
	})
	tok.Header["kid"] = k.KeyID
	signed, err := tok.SignedString(pk)
	if err != nil {
		return "", reconnect
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {signed}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, googleTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	status, body, err := adsDo(g.http, req)
	if err != nil {
		return "", err
	}
	if status >= 500 {
		return "", &adsError{Msg: "Google đang bận. Hãy thử lại sau ít phút."}
	}
	var r struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if status != http.StatusOK || adsDecode(body, &r) != nil || r.AccessToken == "" {
		return "", reconnect
	}
	g.mu.Lock()
	if len(g.tokens) > 500 {
		g.tokens = map[string]googleToken{}
	}
	g.tokens[key] = googleToken{r.AccessToken, now.Add(time.Duration(r.ExpiresIn) * time.Second)}
	g.mu.Unlock()
	return r.AccessToken, nil
}

func googleError(status int, body []byte) error {
	if status >= 200 && status < 300 {
		return nil
	}
	var e struct {
		Error struct {
			Message string `json:"message"`
			Status  string `json:"status"`
			Details []struct {
				Errors []struct {
					Code    map[string]string `json:"errorCode"`
					Message string            `json:"message"`
				} `json:"errors"`
			} `json:"details"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &e)
	msg, all := e.Error.Message, string(body)
	for _, d := range e.Error.Details {
		if len(d.Errors) > 0 && d.Errors[0].Message != "" {
			msg = d.Errors[0].Message
			break
		}
	}
	switch {
	case strings.Contains(all, "CLOUD_PROJECT_NOT_APPROVED_FOR_PRODUCTION"):
		return &adsError{Msg: "Dự án Google Cloud mới có quyền thử nghiệm. Hãy vào trang Google Ads API trong Google Cloud Console và xin quyền Explorer, sau đó kết nối lại.", Code: "setup"}
	case strings.Contains(all, "SERVICE_DISABLED"):
		return &adsError{Msg: "Dự án Google Cloud chưa bật Google Ads API. Hãy bật API này rồi thử lại sau vài phút.", Code: "setup"}
	case status == http.StatusTooManyRequests || e.Error.Status == "RESOURCE_EXHAUSTED":
		return &adsError{Msg: "Đã dùng hết lượt gọi Google Ads API. Hãy thử lại sau.", Code: "rate_limited"}
	case status == http.StatusUnauthorized:
		return &adsError{Msg: "Google từ chối đăng nhập. Hãy kiểm tra tài khoản dịch vụ đã được thêm vào Google Ads, rồi kết nối lại.", Code: "reconnect"}
	case status == http.StatusForbidden:
		return &adsError{Msg: "Tài khoản dịch vụ chưa đủ quyền trong Google Ads (cần quyền Standard để thay đổi). Google báo: " + msg, Code: "permission"}
	case msg == "":
		return &adsError{Msg: fmt.Sprintf("Google trả lỗi HTTP %d. Hãy thử lại sau.", status)}
	}
	return &adsError{Msg: "Google báo lỗi: " + msg}
}

func (g *googleAds) call(ctx context.Context, method, path, login, cred string, in, out any) error {
	tok, err := g.token(ctx, cred)
	if err != nil {
		return err
	}
	var rd bytes.Buffer
	if in != nil {
		if err := json.NewEncoder(&rd).Encode(in); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, googleAdsBase+"/"+path, &rd)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tok)
	if login != "" {
		req.Header.Set("login-customer-id", login)
	}
	status, body, err := adsDo(g.http, req)
	if err != nil {
		return err
	}
	if err := googleError(status, body); err != nil {
		return err
	}
	return adsDecode(body, out)
}

type googleCustomer struct {
	ID       string `json:"id"`
	Name     string `json:"descriptiveName"`
	Currency string `json:"currencyCode"`
	Timezone string `json:"timeZone"`
	Manager  bool   `json:"manager"`
	Status   string `json:"status"`
}

func (r googleCustomer) found(login string) adsFound {
	name := r.Name
	if name == "" {
		name = r.ID
	}
	return adsFound{ID: r.ID, Name: name, Currency: r.Currency, Timezone: r.Timezone, Usable: r.Status == "ENABLED", login: login}
}

type googleRow struct {
	Customer       googleCustomer `json:"customer"`
	CustomerClient googleCustomer `json:"customerClient"`
	Campaign       struct {
		ID            string `json:"id"`
		Name          string `json:"name"`
		Status        string `json:"status"`
		PrimaryStatus string `json:"primaryStatus"`
	} `json:"campaign"`
	Budget struct {
		ResourceName string `json:"resourceName"`
		AmountMicros adsNum `json:"amountMicros"`
		TotalMicros  adsNum `json:"totalAmountMicros"`
		Period       string `json:"period"`
		Shared       bool   `json:"explicitlyShared"`
	} `json:"campaignBudget"`
	Metrics struct {
		CostMicros  adsNum `json:"costMicros"`
		Impressions adsNum `json:"impressions"`
		Clicks      adsNum `json:"clicks"`
		Conversions adsNum `json:"conversions"`
		Value       adsNum `json:"conversionsValue"`
	} `json:"metrics"`
}

func (g *googleAds) search(ctx context.Context, customer, login, cred, query string) (all []googleRow, truncated bool, err error) {
	pageToken := ""
	for range googleMaxPages {
		var r struct {
			Results []googleRow `json:"results"`
			Next    string      `json:"nextPageToken"`
		}
		in := map[string]string{"query": query}
		if pageToken != "" {
			in["pageToken"] = pageToken
		}
		if err := g.call(ctx, http.MethodPost, "customers/"+customer+"/googleAds:search", login, cred, in, &r); err != nil {
			return nil, false, err
		}
		all = append(all, r.Results...)
		if r.Next == "" {
			return all, false, nil
		}
		pageToken = r.Next
	}
	return all, true, nil
}

// accounts: các tài khoản mở được trực tiếp; gặp tài khoản quản lý (MCC) thì lấy mọi tài khoản con bên trong.
func (g *googleAds) accounts(ctx context.Context, cred string) ([]adsFound, error) {
	var l struct {
		ResourceNames []string `json:"resourceNames"`
	}
	if err := g.call(ctx, http.MethodGet, "customers:listAccessibleCustomers", "", cred, nil, &l); err != nil {
		return nil, err
	}
	if len(l.ResourceNames) > googleMaxRoots { // Google cho một email tối đa 20 tài khoản
		l.ResourceNames = l.ResourceNames[:googleMaxRoots]
	}
	var out []adsFound
	seen := map[string]bool{}
	add := func(f adsFound) {
		if adsIDRe.MatchString(f.ID) && !seen[f.ID] {
			seen[f.ID] = true
			out = append(out, f)
		}
	}
	var firstErr error
	var managers []string
	for _, rn := range l.ResourceNames {
		id := strings.TrimPrefix(rn, "customers/")
		if !adsIDRe.MatchString(id) {
			continue
		}
		rows, _, err := g.search(ctx, id, "", cred, "SELECT customer.id, customer.descriptive_name, customer.currency_code, customer.time_zone, customer.manager, customer.status FROM customer LIMIT 1")
		if err != nil { // tài khoản đã đóng báo lỗi riêng: bỏ qua, chỉ báo khi không lấy được tài khoản nào
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for _, r := range rows {
			if r.Customer.Manager {
				managers = append(managers, id)
			} else {
				add(r.Customer.found("")) // truy cập thẳng được ưu tiên hơn qua MCC
			}
		}
	}
	for _, id := range managers {
		rows, _, err := g.search(ctx, id, id, cred, "SELECT customer_client.id, customer_client.descriptive_name, customer_client.currency_code, customer_client.time_zone, customer_client.status FROM customer_client WHERE customer_client.manager = FALSE")
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for _, r := range rows {
			add(r.CustomerClient.found(id))
		}
	}
	if len(out) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

const googleCampaignFields = "campaign.id, campaign.name, campaign.status, campaign.primary_status, campaign_budget.resource_name, campaign_budget.amount_micros, campaign_budget.total_amount_micros, campaign_budget.period, campaign_budget.explicitly_shared"

func (r googleRow) toEntity() AdEntity {
	e := AdEntity{ID: r.Campaign.ID, Name: r.Campaign.Name, Active: r.Campaign.Status == "ENABLED", budgetRef: r.Budget.ResourceName}
	switch {
	case r.Campaign.Status == "REMOVED":
		e.State = "archived"
	case r.Campaign.PrimaryStatus == "ENDED":
		e.State = "ended"
	case !e.Active:
		e.State = "paused"
	case r.Campaign.PrimaryStatus == "NOT_ELIGIBLE" || r.Campaign.PrimaryStatus == "MISCONFIGURED":
		e.State = "issues"
	case r.Campaign.PrimaryStatus == "PENDING":
		e.State = "review"
	case r.Campaign.PrimaryStatus == "LIMITED":
		e.State = "limited"
	default:
		e.State = "active"
	}
	if e.State == "archived" {
		return e
	}
	if r.Budget.Period == "CUSTOM_PERIOD" {
		v := float64(r.Budget.TotalMicros) / 1e6
		e.Budget, e.BudgetKind = &v, "total"
	} else if r.Budget.AmountMicros > 0 {
		v := float64(r.Budget.AmountMicros) / 1e6
		e.Budget, e.BudgetKind = &v, "daily"
		if r.Budget.Shared {
			e.BudgetKind = "shared"
		}
	}
	return e
}

// report: hai câu truy vấn riêng, vì lọc theo ngày sẽ làm mất các chiến dịch không có số liệu trong kỳ.
func (g *googleAds) report(ctx context.Context, a models.AdAccount, cred, from, to string) (adsReportData, error) {
	var rep adsReportData
	camps, tr1, err := g.search(ctx, a.ExternalID, a.LoginCustomerID, cred, "SELECT "+googleCampaignFields+" FROM campaign WHERE campaign.status != 'REMOVED' ORDER BY campaign.id DESC")
	if err != nil {
		return rep, err
	}
	stats, tr2, err := g.search(ctx, a.ExternalID, a.LoginCustomerID, cred, fmt.Sprintf("SELECT campaign.id, campaign.name, campaign.status, metrics.cost_micros, metrics.impressions, metrics.clicks, metrics.conversions, metrics.conversions_value FROM campaign WHERE segments.date BETWEEN '%s' AND '%s'", from, to))
	if err != nil {
		return rep, err
	}
	rep.Truncated = tr1 || tr2
	idx := map[string]int{}
	for _, r := range camps {
		idx[r.Campaign.ID] = len(rep.Campaigns)
		rep.Campaigns = append(rep.Campaigns, r.toEntity())
	}
	for _, r := range stats {
		i, ok := idx[r.Campaign.ID]
		if !ok && r.Metrics.CostMicros == 0 && r.Metrics.Impressions == 0 && r.Metrics.Conversions == 0 {
			continue
		}
		if !ok { // chiến dịch đã xoá nhưng có số liệu trong kỳ
			i = len(rep.Campaigns)
			idx[r.Campaign.ID] = i
			rep.Campaigns = append(rep.Campaigns, AdEntity{ID: r.Campaign.ID, Name: r.Campaign.Name, State: "archived"})
		}
		rep.Campaigns[i].Metrics.add(AdMetrics{Spend: float64(r.Metrics.CostMicros) / 1e6, Impressions: int64(r.Metrics.Impressions), Clicks: int64(r.Metrics.Clicks),
			Conversions: float64(r.Metrics.Conversions), Value: float64(r.Metrics.Value)})
	}
	return rep, nil
}

func (g *googleAds) entity(ctx context.Context, a models.AdAccount, cred, kind, id string) (AdEntity, error) {
	if kind == "campaign" { // truy vấn nằm trong đúng tài khoản a nên id của tài khoản khác không ra kết quả
		rows, _, err := g.search(ctx, a.ExternalID, a.LoginCustomerID, cred, "SELECT "+googleCampaignFields+" FROM campaign WHERE campaign.id = "+id)
		if err != nil {
			return AdEntity{}, err
		}
		if len(rows) > 0 {
			return rows[0].toEntity(), nil
		}
	}
	return AdEntity{}, &adsError{Msg: "Không tìm thấy chiến dịch trong tài khoản này.", Code: "not_found"}
}

func (g *googleAds) mutate(ctx context.Context, a models.AdAccount, cred, service string, update map[string]any, mask string) error {
	in := map[string]any{"operations": []any{map[string]any{"update": update, "updateMask": mask}}}
	var out struct{}
	return g.call(ctx, http.MethodPost, "customers/"+a.ExternalID+"/"+service+":mutate", a.LoginCustomerID, cred, in, &out)
}

func (g *googleAds) setActive(ctx context.Context, a models.AdAccount, cred string, e AdEntity, active bool) error {
	v := "PAUSED"
	if active {
		v = "ENABLED"
	}
	return g.mutate(ctx, a, cred, "campaigns", map[string]any{"resourceName": "customers/" + a.ExternalID + "/campaigns/" + e.ID, "status": v}, "status")
}

func (g *googleAds) setBudget(ctx context.Context, a models.AdAccount, cred string, e AdEntity, amount float64) error {
	return g.mutate(ctx, a, cred, "campaignBudgets", map[string]any{"resourceName": e.budgetRef, "amountMicros": fmt.Sprintf("%.0f", math.Round(amount*1e6))}, "amount_micros")
}
