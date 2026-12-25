package handlers

// Tạo / xoá chiến dịch Google (quảng cáo tìm kiếm). Mọi phần được gửi trong MỘT yêu cầu googleAds:mutate:
// hoặc tạo được hết, hoặc không tạo gì.

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strings"

	"fb-multipage-crm/internal/models"
)

func (g *googleAds) places(ctx context.Context, a models.AdAccount, cred, q string) ([]adsPlace, error) {
	var r struct {
		Items []struct {
			Geo struct {
				ID     string `json:"id"`
				Name   string `json:"name"`
				Full   string `json:"canonicalName"`
				Status string `json:"status"`
			} `json:"geoTargetConstant"`
		} `json:"geoTargetConstantSuggestions"`
	}
	in := map[string]any{"locale": "vi", "locationNames": map[string]any{"names": []string{q}}}
	if err := g.call(ctx, http.MethodPost, "geoTargetConstants:suggest", a.LoginCustomerID, cred, in, &r); err != nil {
		return nil, err
	}
	var out []adsPlace
	for _, x := range r.Items {
		if !adsIDRe.MatchString(x.Geo.ID) || (x.Geo.Status != "" && x.Geo.Status != "ENABLED") {
			continue
		}
		name := strings.ReplaceAll(x.Geo.Full, ",", ", ")
		if name == "" {
			name = x.Geo.Name
		}
		out = append(out, adsPlace{ID: x.Geo.ID, Name: name, Type: "place"})
	}
	return out, nil
}

func googleTexts(list []string) []map[string]string {
	out := make([]map[string]string, 0, len(list))
	for _, s := range list {
		out = append(out, map[string]string{"text": s})
	}
	return out
}

func (g *googleAds) create(ctx context.Context, a models.AdAccount, cred string, d adsDraft) (string, error) {
	root := "customers/" + a.ExternalID + "/"
	// Số âm là tên tạm để các phần trong cùng yêu cầu trỏ tới nhau
	budget, campaign, group := root+"campaignBudgets/-1", root+"campaigns/-2", root+"adGroups/-3"
	camp := map[string]any{
		"resourceName": campaign, "name": d.Name, "status": "PAUSED", "advertisingChannelType": "SEARCH", "campaignBudget": budget,
		"networkSettings":                map[string]bool{"targetGoogleSearch": true, "targetSearchNetwork": false, "targetContentNetwork": false},
		"geoTargetTypeSetting":           map[string]string{"positiveGeoTargetType": "PRESENCE"},
		"containsEuPoliticalAdvertising": "DOES_NOT_CONTAIN_EU_POLITICAL_ADVERTISING",
	}
	if d.Goal == "conversions" {
		camp["maximizeConversions"] = map[string]any{}
	} else {
		camp["targetSpend"] = map[string]any{} // Tối đa hoá lượt nhấp
	}
	if d.EndDate != "" {
		camp["endDateTime"] = d.EndDate + " 23:59:59" // theo giờ của tài khoản
	}
	ops := []any{}
	add := func(kind string, v map[string]any) {
		ops = append(ops, map[string]any{kind: map[string]any{"create": v}})
	}
	add("campaignBudgetOperation", map[string]any{"resourceName": budget, "amountMicros": fmt.Sprintf("%.0f", math.Round(d.Budget*1e6)),
		"deliveryMethod": "STANDARD", "explicitlyShared": false})
	add("campaignOperation", camp)
	for _, p := range d.Places {
		add("campaignCriterionOperation", map[string]any{"campaign": campaign, "location": map[string]string{"geoTargetConstant": "geoTargetConstants/" + p.ID}})
	}
	add("adGroupOperation", map[string]any{"resourceName": group, "campaign": campaign, "name": d.Name, "type": "SEARCH_STANDARD", "status": "ENABLED"})
	for _, k := range d.Keywords {
		add("adGroupCriterionOperation", map[string]any{"adGroup": group, "status": "ENABLED", "keyword": map[string]string{"text": k, "matchType": d.Match}})
	}
	add("adGroupAdOperation", map[string]any{"adGroup": group, "status": "ENABLED", "ad": map[string]any{
		"finalUrls":          []string{d.URL},
		"responsiveSearchAd": map[string]any{"headlines": googleTexts(d.Headlines), "descriptions": googleTexts(d.Descriptions)},
	}})
	var r struct {
		Items []struct {
			Campaign struct {
				ResourceName string `json:"resourceName"`
			} `json:"campaignResult"`
		} `json:"mutateOperationResponses"`
	}
	if err := g.call(ctx, http.MethodPost, root+"googleAds:mutate", a.LoginCustomerID, cred, map[string]any{"mutateOperations": ops}, &r); err != nil {
		return "", err
	}
	for _, x := range r.Items {
		if id := strings.TrimPrefix(x.Campaign.ResourceName, root+"campaigns/"); adsIDRe.MatchString(id) {
			return id, nil
		}
	}
	return "", &adsError{Msg: "Google không xác nhận đã tạo. Hãy bấm Làm mới để kiểm tra."}
}

func (g *googleAds) remove(ctx context.Context, a models.AdAccount, cred, _, id string) error {
	root := "customers/" + a.ExternalID + "/"
	in := map[string]any{"operations": []any{map[string]string{"remove": root + "campaigns/" + id}}}
	var out struct{}
	return g.call(ctx, http.MethodPost, root+"campaigns:mutate", a.LoginCustomerID, cred, in, &out)
}
