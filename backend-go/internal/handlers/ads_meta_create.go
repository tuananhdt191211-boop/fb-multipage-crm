package handlers

// Tạo / xoá chiến dịch Facebook. Một chiến dịch gồm một nhóm và một quảng cáo; ngân sách đặt ở CHIẾN DỊCH.
// Chỉ chiến dịch ở trạng thái tắt, nhóm và quảng cáo bên trong đều bật: khách chỉ cần gạt một công tắc là chạy.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"time"

	"fb-multipage-crm/internal/models"

	"golang.org/x/net/publicsuffix"
)

func (m *metaAds) pages(ctx context.Context, cred string) ([]adsNamed, error) {
	list, _, err := metaList[adsNamed](ctx, m, "me/accounts", url.Values{"fields": {"id,name"}, "limit": {"100"}}, cred)
	return list, err
}

func (m *metaAds) pixels(ctx context.Context, a models.AdAccount, cred string) ([]adsNamed, error) {
	list, _, err := metaList[adsNamed](ctx, m, "act_"+a.ExternalID+"/adspixels", url.Values{"fields": {"id,name"}, "limit": {"50"}}, cred)
	return list, err
}

func (m *metaAds) places(ctx context.Context, _ models.AdAccount, cred, q string) ([]adsPlace, error) {
	var r struct {
		Data []struct {
			Key     string `json:"key"`
			Name    string `json:"name"`
			Type    string `json:"type"`
			Region  string `json:"region"`
			Country string `json:"country_name"`
		} `json:"data"`
	}
	err := m.call(ctx, http.MethodGet, "search", url.Values{"type": {"adgeolocation"}, "q": {q}, "location_types": {`["country","region","city"]`}, "limit": {"12"}}, cred, &r)
	if err != nil {
		return nil, err
	}
	var out []adsPlace
	for _, x := range r.Data {
		if x.Type != "country" && x.Type != "region" && x.Type != "city" {
			continue
		}
		name := x.Name
		for _, part := range []string{x.Region, x.Country} {
			if part != "" && part != x.Name {
				name += ", " + part
			}
		}
		out = append(out, adsPlace{ID: x.Key, Name: name, Type: x.Type})
	}
	return out, nil
}

// posts: pageToken rỗng thì xin bằng token quảng cáo (cần quyền pages_read_engagement)
func (m *metaAds) posts(ctx context.Context, cred, pageToken, pageID string) ([]adsPost, error) {
	if pageToken == "" {
		var pg struct {
			Token string `json:"access_token"`
		}
		if err := m.call(ctx, http.MethodGet, pageID, url.Values{"fields": {"access_token"}}, cred, &pg); err != nil {
			return nil, err
		}
		if pg.Token == "" {
			return nil, &adsError{Msg: "Chưa đọc được bài viết của Trang này. Hãy kết nối Trang ở mục Kết nối Fanpage.", Code: "permission"}
		}
		pageToken = pg.Token
	}
	var r struct {
		Data []struct {
			ID      string `json:"id"`
			Message string `json:"message"`
			Picture string `json:"full_picture"`
			Created string `json:"created_time"`
		} `json:"data"`
	}
	err := m.call(ctx, http.MethodGet, pageID+"/published_posts", url.Values{"fields": {"id,message,full_picture,created_time"}, "limit": {"30"}}, pageToken, &r)
	if err != nil {
		return nil, err
	}
	out := []adsPost{}
	for _, x := range r.Data {
		if adsPostIDRe.MatchString(x.ID) {
			out = append(out, adsPost{ID: x.ID, Text: cutRunes(x.Message, 200), Image: x.Picture, Created: x.Created})
		}
	}
	return out, nil
}

func adsJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func metaTargeting(d adsDraft) map[string]any {
	geo := map[string]any{}
	var countries []string
	keys := map[string][]map[string]string{}
	for _, p := range d.Places {
		if p.Type == "country" {
			countries = append(countries, p.ID)
		} else {
			keys[p.Type] = append(keys[p.Type], map[string]string{"key": p.ID})
		}
	}
	if countries != nil {
		geo["countries"] = countries
	}
	if v := keys["region"]; v != nil {
		geo["regions"] = v
	}
	if v := keys["city"]; v != nil {
		geo["cities"] = v
	}
	t := map[string]any{"geo_locations": geo, "age_min": d.AgeMin}
	// Để mặc định thì cho Facebook tự mở rộng tệp. Khách đã chọn tuổi / giới tính thì phải giữ đúng lựa chọn đó:
	// bật Advantage+ thì Facebook chỉ coi tuổi, giới tính là gợi ý.
	auto := 1
	if d.AgeMin != 18 || d.AgeMax != 65 || d.Gender != "" {
		auto = 0
		t["age_max"] = d.AgeMax
	}
	switch d.Gender {
	case "male":
		t["genders"] = []int{1}
	case "female":
		t["genders"] = []int{2}
	}
	t["targeting_automation"] = map[string]int{"advantage_audience": auto}
	return t
}

// upload trả về mã ảnh trong thư viện của tài khoản quảng cáo
func (m *metaAds) upload(ctx context.Context, act, cred string, img []byte) (string, error) {
	var r struct {
		Images map[string]struct {
			Hash string `json:"hash"`
		} `json:"images"`
	}
	if err := m.call(ctx, http.MethodPost, act+"/adimages", url.Values{"bytes": {base64.StdEncoding.EncodeToString(img)}}, cred, &r); err != nil {
		return "", err
	}
	for _, v := range r.Images {
		if v.Hash != "" {
			return v.Hash, nil
		}
	}
	return "", &adsError{Msg: "Facebook không nhận ảnh này. Hãy thử ảnh khác."}
}

func (m *metaAds) add(ctx context.Context, path, cred string, q url.Values) (string, error) {
	var r struct {
		ID string `json:"id"`
	}
	if err := m.call(ctx, http.MethodPost, path, q, cred, &r); err != nil {
		return "", err
	}
	if !adsIDRe.MatchString(r.ID) {
		return "", &adsError{Msg: "Facebook không xác nhận đã tạo. Hãy bấm Làm mới để kiểm tra."}
	}
	return r.ID, nil
}

func (m *metaAds) creative(ctx context.Context, act, cred string, d adsDraft) (string, error) {
	q := url.Values{"name": {d.Name}}
	if d.Goal == "post" {
		q.Set("object_story_id", d.PostID)
		return m.add(ctx, act+"/adcreatives", cred, q)
	}
	hash, err := m.upload(ctx, act, cred, d.Image)
	if err != nil {
		return "", err
	}
	link := map[string]any{"message": d.Text, "image_hash": hash}
	if d.Headline != "" {
		link["name"] = d.Headline
	}
	if d.Goal == "messages" {
		link["link"] = "https://fb.com/messenger_doc/" // địa chỉ Meta quy định cho quảng cáo mở Messenger
		link["call_to_action"] = map[string]any{"type": "MESSAGE_PAGE", "value": map[string]string{"app_destination": "MESSENGER"}}
	} else {
		link["link"] = d.URL
		link["call_to_action"] = map[string]any{"type": d.CTA, "value": map[string]string{"link": d.URL}}
	}
	q.Set("object_story_spec", adsJSON(map[string]any{"page_id": d.PageID, "link_data": link}))
	return m.add(ctx, act+"/adcreatives", cred, q)
}

// create: nội dung được tạo TRƯỚC chiến dịch, nên ảnh / Trang / quyền sai thì chưa có chiến dịch nào phải dọn.
func (m *metaAds) create(ctx context.Context, a models.AdAccount, cred string, d adsDraft) (string, error) {
	act := "act_" + a.ExternalID
	creative, err := m.creative(ctx, act, cred, d)
	if err != nil {
		var ae *adsError
		if errors.As(err, &ae) && ae.Code == "network" {
			return "", &adsError{Msg: "Mất kết nối khi đang gửi nội dung quảng cáo. Chưa có chiến dịch nào được tạo, hãy thử lại."}
		}
		return "", err
	}

	set := url.Values{"name": {d.Name}, "billing_event": {"IMPRESSIONS"}, "status": {"ACTIVE"}, "targeting": {adsJSON(metaTargeting(d))}}
	ad := url.Values{"name": {d.Name}, "status": {"ACTIVE"}, "creative": {adsJSON(map[string]string{"creative_id": creative})}}
	objective := ""
	switch d.Goal {
	case "messages":
		objective = "OUTCOME_ENGAGEMENT"
		set.Set("destination_type", "MESSENGER")
		set.Set("optimization_goal", "CONVERSATIONS")
		set.Set("promoted_object", adsJSON(map[string]string{"page_id": d.PageID}))
	case "post":
		objective = "OUTCOME_ENGAGEMENT"
		set.Set("destination_type", "ON_POST")
		set.Set("optimization_goal", "POST_ENGAGEMENT")
	case "traffic":
		objective = "OUTCOME_TRAFFIC"
		set.Set("optimization_goal", "LINK_CLICKS")
	case "sales":
		objective = "OUTCOME_SALES"
		set.Set("optimization_goal", "OFFSITE_CONVERSIONS")
		set.Set("promoted_object", adsJSON(map[string]string{"pixel_id": d.PixelID, "custom_event_type": "PURCHASE"}))
		u, _ := url.Parse(d.URL)
		if dom, err := publicsuffix.EffectiveTLDPlusOne(u.Hostname()); err == nil {
			ad.Set("conversion_domain", dom)
		}
	}
	if d.EndDate != "" {
		end, _ := time.ParseInLocation(adDateLayout, d.EndDate, adsZone(a))
		set.Set("end_time", end.AddDate(0, 0, 1).Add(-time.Second).Format("2006-01-02T15:04:05-0700"))
	}

	id, err := m.add(ctx, act+"/campaigns", cred, url.Values{
		"name": {d.Name}, "objective": {objective}, "status": {"PAUSED"}, "buying_type": {"AUCTION"}, "special_ad_categories": {"[]"},
		"bid_strategy": {"LOWEST_COST_WITHOUT_CAP"}, "daily_budget": {fmt.Sprintf("%.0f", math.Round(d.Budget*float64(metaCurrencyUnit(a.Currency))))},
	})
	if err != nil {
		return "", err
	}
	set.Set("campaign_id", id)
	setID, err := m.add(ctx, act+"/adsets", cred, set)
	if err == nil {
		ad.Set("adset_id", setID)
		_, err = m.add(ctx, act+"/ads", cred, ad)
	}
	if err == nil {
		return id, nil
	}
	// Hỏng giữa chừng: xoá chiến dịch vừa tạo để không để lại bản dở dang
	clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if m.remove(clean, a, cred, "campaign", id) != nil {
		return id, &adsError{Msg: "Chưa tạo xong: " + err.Error() + " Chiến dịch dở dang vẫn còn, đang ở trạng thái tắt. Hãy xoá nó trong danh sách rồi tạo lại."}
	}
	var ae *adsError
	if errors.As(err, &ae) && ae.Code == "network" {
		return "", &adsError{Msg: "Mất kết nối khi đang tạo. Phần dở dang đã được xoá, hãy thử lại."}
	}
	return "", err
}

func (m *metaAds) remove(ctx context.Context, _ models.AdAccount, cred, _, id string) error {
	var r struct {
		Success bool `json:"success"`
	}
	if err := m.call(ctx, http.MethodDelete, id, url.Values{}, cred, &r); err != nil {
		return err
	}
	if !r.Success {
		return &adsError{Msg: "Facebook không xác nhận đã xoá. Hãy bấm Làm mới để kiểm tra."}
	}
	return nil
}
