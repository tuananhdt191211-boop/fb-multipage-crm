package handlers

// Facebook Ads (Meta Marketing API) cho trang Quảng cáo.
// Token gửi qua header Authorization, không nằm trong URL, để không lọt vào nhật ký hay thông báo lỗi.

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"fb-multipage-crm/internal/models"
)

// Marketing API bỏ phiên bản cũ nhanh hơn Graph API thường (khoảng 1 năm): xem docs/ads-manager.md trước khi đổi.
// FB_ADS_BASE chỉ dùng khi chạy thử với máy chủ giả.
var metaAdsBase = adsBase("FB_ADS_BASE", "https://graph.facebook.com/v26.0")

func adsBase(env, def string) string {
	if v := strings.TrimRight(strings.TrimSpace(os.Getenv(env)), "/"); v != "" {
		return v
	}
	return def
}

const (
	metaMaxPages = 15
	metaFields   = "id,name,account_id,status,effective_status,daily_budget,lifetime_budget"
)

type metaAds struct {
	http             *http.Client
	appID, appSecret string
}

// Số đơn vị nhỏ nhất trong 1 đơn vị tiền của Meta: các tiền này không có xu, còn lại là 100.
// https://developers.facebook.com/documentation/ads-commerce/marketing-api/currencies
func metaCurrencyUnit(cur string) int {
	switch strings.ToUpper(cur) {
	case "CLP", "COP", "CRC", "HUF", "ISK", "IDR", "JPY", "KRW", "PYG", "TWD", "VND":
		return 1
	}
	return 100
}

type metaErr struct {
	Error *struct {
		Message     string `json:"message"`
		UserMessage string `json:"error_user_msg"`
		Code        int    `json:"code"`
	} `json:"error"`
}

func metaError(status int, body []byte) error {
	var e metaErr
	_ = adsDecode(body, &e)
	if e.Error == nil {
		if status >= 200 && status < 300 {
			return nil
		}
		return &adsError{Msg: fmt.Sprintf("Facebook trả lỗi HTTP %d. Hãy thử lại sau.", status)}
	}
	msg := e.Error.UserMessage
	if msg == "" {
		msg = e.Error.Message
	}
	switch code := e.Error.Code; {
	case code == 190 || code == 102:
		return &adsError{Msg: "Token Facebook đã hết hạn hoặc không hợp lệ. Hãy kết nối lại bằng token mới.", Code: "reconnect"}
	case code == 4 || code == 17 || code == 32 || code == 613 || (code >= 80000 && code <= 80014):
		return &adsError{Msg: "Facebook đang giới hạn số lượt gọi của tài khoản này. Hãy đợi khoảng một giờ rồi thử lại.", Code: "rate_limited"}
	case code == 10 || (code >= 200 && code <= 299):
		return &adsError{Msg: "Token chưa đủ quyền (cần ads_read để xem, ads_management để thay đổi). Facebook báo: " + msg, Code: "permission"}
	}
	return &adsError{Msg: "Facebook báo lỗi: " + msg}
}

func (m *metaAds) call(ctx context.Context, method, path string, q url.Values, token string, out any) error {
	u, body := metaAdsBase+"/"+path, ""
	if method == http.MethodGet {
		u += "?" + q.Encode()
	} else {
		body = q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, strings.NewReader(body))
	if err != nil {
		return &adsError{Msg: "Dữ liệu không hợp lệ.", Code: "invalid"}
	}
	if method != http.MethodGet {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	status, b, err := adsDo(m.http, req)
	if err != nil {
		return err
	}
	if err := metaError(status, b); err != nil {
		return err
	}
	return adsDecode(b, out)
}

// metaList đi hết các trang theo con trỏ "after"; truncated = còn trang nhưng đã chạm giới hạn.
func metaList[T any](ctx context.Context, m *metaAds, path string, q url.Values, token string) (all []T, truncated bool, err error) {
	for range metaMaxPages {
		var page struct {
			Data   []T `json:"data"`
			Paging struct {
				Next    string `json:"next"`
				Cursors struct {
					After string `json:"after"`
				} `json:"cursors"`
			} `json:"paging"`
		}
		if err := m.call(ctx, http.MethodGet, path, q, token, &page); err != nil {
			return nil, false, err
		}
		all = append(all, page.Data...)
		if page.Paging.Next == "" || page.Paging.Cursors.After == "" {
			return all, false, nil
		}
		q.Set("after", page.Paging.Cursors.After)
	}
	return all, true, nil
}

// prepare: token ngắn hạn (Graph API Explorer) được đổi sang loại ~60 ngày; token System User không hết hạn thì giữ nguyên.
// Chỉ làm được khi token thuộc đúng app của hệ thống; token của app khác vẫn dùng được, chỉ là không biết hạn.
func (m *metaAds) prepare(ctx context.Context, raw string) (string, *time.Time, error) {
	if strings.ContainsAny(raw, " \t\r\n") {
		return "", nil, &adsError{Msg: "Token Facebook không hợp lệ: có khoảng trắng hoặc xuống dòng.", Code: "invalid"}
	}
	if m.appID == "" || m.appSecret == "" {
		return raw, nil, nil
	}
	expiry := func(token string) (int64, bool) {
		var d struct {
			Data struct {
				ExpiresAt int64 `json:"expires_at"`
				IsValid   bool  `json:"is_valid"`
			} `json:"data"`
		}
		err := m.call(ctx, http.MethodGet, "debug_token", url.Values{"input_token": {token}}, m.appID+"|"+m.appSecret, &d)
		return d.Data.ExpiresAt, err == nil && d.Data.IsValid
	}
	exp, known := expiry(raw)
	if !known || exp == 0 {
		return raw, nil, nil
	}
	token := raw
	var ex struct {
		AccessToken string `json:"access_token"`
	}
	q := url.Values{"grant_type": {"fb_exchange_token"}, "client_id": {m.appID}, "client_secret": {m.appSecret}, "fb_exchange_token": {raw}}
	if err := m.call(ctx, http.MethodGet, "oauth/access_token", q, m.appID+"|"+m.appSecret, &ex); err == nil && ex.AccessToken != "" {
		if e2, ok := expiry(ex.AccessToken); ok {
			token, exp = ex.AccessToken, e2
		}
	}
	if exp == 0 {
		return token, nil, nil
	}
	t := time.Unix(exp, 0)
	return token, &t, nil
}

func (m *metaAds) accounts(ctx context.Context, cred string) ([]adsFound, error) {
	type row struct {
		AccountID string `json:"account_id"`
		Name      string `json:"name"`
		Currency  string `json:"currency"`
		Timezone  string `json:"timezone_name"`
		Status    int    `json:"account_status"`
	}
	rows, _, err := metaList[row](ctx, m, "me/adaccounts", url.Values{"fields": {"account_id,name,currency,timezone_name,account_status"}, "limit": {"100"}}, cred)
	if err != nil {
		return nil, err
	}
	var out []adsFound
	for _, r := range rows {
		if !adsIDRe.MatchString(r.AccountID) {
			continue
		}
		// 1 = đang hoạt động, 9 = trong thời gian ân hạn, 3 = còn nợ; vẫn xem được số liệu. 2 / 101 = bị khoá / đã đóng
		out = append(out, adsFound{ID: r.AccountID, Name: r.Name, Currency: r.Currency, Timezone: r.Timezone, Usable: r.Status != 2 && r.Status != 101})
	}
	return out, nil
}

type metaEntity struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	AccountID      string `json:"account_id"`
	CampaignID     string `json:"campaign_id"`
	Objective      string `json:"objective"`
	Status         string `json:"status"`
	Effective      string `json:"effective_status"`
	DailyBudget    adsNum `json:"daily_budget"`
	LifetimeBudget adsNum `json:"lifetime_budget"`
}

func (r metaEntity) toEntity(cur string) AdEntity {
	e := AdEntity{ID: r.ID, Name: r.Name, Active: r.Status == "ACTIVE", objective: r.Objective}
	switch r.Effective {
	case "ACTIVE":
		e.State = "active"
	case "WITH_ISSUES", "DISAPPROVED":
		e.State = "issues"
	case "IN_PROCESS", "PENDING_REVIEW", "PREAPPROVED":
		e.State = "review"
	case "ARCHIVED", "DELETED":
		e.State = "archived"
	default: // PAUSED, CAMPAIGN_PAUSED
		e.State = "paused"
	}
	unit := float64(metaCurrencyUnit(cur))
	if r.DailyBudget > 0 {
		v := float64(r.DailyBudget) / unit
		e.Budget, e.BudgetKind = &v, "daily"
	} else if r.LifetimeBudget > 0 {
		v := float64(r.LifetimeBudget) / unit
		e.Budget, e.BudgetKind = &v, "total"
	}
	return e
}

type metaAction struct {
	Type  string `json:"action_type"`
	Value adsNum `json:"value"`
}

// metaPurchase: Facebook trả cùng một lượt mua dưới nhiều tên.
func metaPurchase(list []metaAction) float64 {
	return metaCount(list, "omni_purchase", "purchase", "offsite_conversion.fb_pixel_purchase")
}

// metaCount lấy tên đầu tiên có mặt (xếp từ bao quát nhất), KHÔNG cộng dồn.
func metaCount(list []metaAction, names ...string) float64 {
	for _, want := range names {
		for _, a := range list {
			if a.Type == want {
				return float64(a.Value)
			}
		}
	}
	return 0
}

type metaInsight struct {
	CampaignID   string       `json:"campaign_id"`
	CampaignName string       `json:"campaign_name"`
	AdsetID      string       `json:"adset_id"`
	AdsetName    string       `json:"adset_name"`
	Spend        adsNum       `json:"spend"`
	Impressions  adsNum       `json:"impressions"`
	Clicks       adsNum       `json:"clicks"`
	LinkClicks   adsNum       `json:"inline_link_clicks"`
	Actions      []metaAction `json:"actions"`
	ActionValues []metaAction `json:"action_values"`
}

func (r metaInsight) metrics() AdMetrics {
	m := AdMetrics{Spend: float64(r.Spend), Impressions: int64(r.Impressions), Clicks: int64(r.Clicks),
		Conversions: metaPurchase(r.Actions), Value: metaPurchase(r.ActionValues), LinkClicks: float64(r.LinkClicks),
		Leads: metaCount(r.Actions, "lead", "onsite_conversion.lead_grouped", "offsite_conversion.fb_pixel_lead"),
		Carts: metaCount(r.Actions, "omni_add_to_cart", "add_to_cart", "offsite_conversion.fb_pixel_add_to_cart")}
	for _, a := range r.Actions {
		if a.Type == "onsite_conversion.messaging_conversation_started_7d" {
			m.Messages = float64(a.Value)
		}
	}
	return m
}

// report: 3 lượt gọi (chiến dịch, nhóm quảng cáo, số liệu theo nhóm) rồi cộng số liệu nhóm lên chiến dịch.
func (m *metaAds) report(ctx context.Context, a models.AdAccount, cred, from, to string) (adsReportData, error) {
	var rep adsReportData
	act := "act_" + a.ExternalID
	camps, tr1, err := metaList[metaEntity](ctx, m, act+"/campaigns", url.Values{"fields": {metaFields + ",objective"}, "limit": {"200"}}, cred)
	if err != nil {
		return rep, err
	}
	sets, tr2, err := metaList[metaEntity](ctx, m, act+"/adsets", url.Values{"fields": {metaFields + ",campaign_id"}, "limit": {"200"}}, cred)
	if err != nil {
		return rep, err
	}
	ins, tr3, err := metaList[metaInsight](ctx, m, act+"/insights", url.Values{
		"level":      {"adset"},
		"fields":     {"campaign_id,campaign_name,adset_id,adset_name,spend,impressions,clicks,inline_link_clicks,actions,action_values"},
		"time_range": {fmt.Sprintf(`{"since":"%s","until":"%s"}`, from, to)},
		"limit":      {"200"},
	}, cred)
	if err != nil {
		return rep, err
	}
	rep.Truncated = tr1 || tr2 || tr3

	idx := map[string]int{}
	for _, r := range camps {
		idx[r.ID] = len(rep.Campaigns)
		rep.Campaigns = append(rep.Campaigns, r.toEntity(a.Currency))
	}
	// Chiến dịch / nhóm đã xoá hoặc lưu trữ không có trong danh sách nhưng tiền đã tiêu vẫn phải hiện để tổng khớp Trình quản lý quảng cáo
	campaign := func(id, name string) *AdEntity {
		i, ok := idx[id]
		if !ok {
			i = len(rep.Campaigns)
			idx[id] = i
			rep.Campaigns = append(rep.Campaigns, AdEntity{ID: id, Name: name, State: "archived"})
		}
		return &rep.Campaigns[i]
	}
	byset := map[string]metaInsight{}
	for _, r := range ins {
		byset[r.AdsetID] = r
		campaign(r.CampaignID, r.CampaignName).Metrics.add(r.metrics())
	}
	for _, s := range sets {
		if _, ok := idx[s.CampaignID]; !ok {
			continue
		}
		g := s.toEntity(a.Currency)
		if r, ok := byset[s.ID]; ok {
			g.Metrics = r.metrics()
			delete(byset, s.ID)
		}
		cp := campaign(s.CampaignID, "")
		cp.Groups = append(cp.Groups, g)
	}
	for _, r := range ins {
		if _, left := byset[r.AdsetID]; left {
			cp := campaign(r.CampaignID, r.CampaignName)
			cp.Groups = append(cp.Groups, AdEntity{ID: r.AdsetID, Name: r.AdsetName, State: "archived", Metrics: r.metrics()})
		}
	}
	return rep, nil
}

func (m *metaAds) entity(ctx context.Context, a models.AdAccount, cred, kind, id string) (AdEntity, error) {
	fields := metaFields
	if kind == "group" {
		fields += ",campaign_id" // chỉ nhóm quảng cáo có trường này; id loại khác sẽ bị Facebook báo lỗi
	} else {
		fields += ",objective"
	}
	var r metaEntity
	if err := m.call(ctx, http.MethodGet, id, url.Values{"fields": {fields}}, cred, &r); err != nil {
		return AdEntity{}, err
	}
	// Một token thường mở được nhiều tài khoản: id phải thuộc đúng tài khoản đang chọn
	if r.ID != id || r.AccountID != a.ExternalID {
		return AdEntity{}, &adsError{Msg: "Không tìm thấy chiến dịch trong tài khoản này.", Code: "not_found"}
	}
	return r.toEntity(a.Currency), nil
}

func (m *metaAds) update(ctx context.Context, cred, id, field, value string) error {
	var r struct {
		Success bool `json:"success"`
	}
	if err := m.call(ctx, http.MethodPost, id, url.Values{field: {value}}, cred, &r); err != nil {
		return err
	}
	if !r.Success {
		return &adsError{Msg: "Facebook không xác nhận thay đổi. Hãy bấm Làm mới để kiểm tra."}
	}
	return nil
}

func (m *metaAds) setActive(ctx context.Context, _ models.AdAccount, cred string, e AdEntity, active bool) error {
	v := "PAUSED"
	if active {
		v = "ACTIVE"
	}
	return m.update(ctx, cred, e.ID, "status", v)
}

func (m *metaAds) setBudget(ctx context.Context, a models.AdAccount, cred string, e AdEntity, amount float64) error {
	return m.update(ctx, cred, e.ID, "daily_budget", fmt.Sprintf("%.0f", math.Round(amount*float64(metaCurrencyUnit(a.Currency)))))
}
