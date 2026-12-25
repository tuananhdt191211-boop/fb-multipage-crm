package handlers

// Quy đổi tiền tệ cho trang Quảng cáo: khách có tài khoản USD và VND muốn xem chung một loại tiền.
// Chỉ đổi số hiển thị (bảng, phân tích, báo cáo Telegram / Zalo). Ngân sách gửi lên nền tảng LUÔN theo tiền gốc của tài khoản.

import (
	"encoding/json"
	"net/http"
	"regexp"
	"time"

	"fb-multipage-crm/internal/models"

	"github.com/gin-gonic/gin"
)

var adsCurrencyRe = regexp.MustCompile(`^[A-Z]{3}$`)

const adsMaxRate = 1e9

// adsConverter đổi số tiền sang loại tiền khách chọn. to = "" thì không đổi gì.
type adsConverter struct {
	to     string
	custom map[string]float64
	auto   map[string]float64
	loaded bool
}

func newAdsConverter(set models.AdAlert) *adsConverter {
	c := &adsConverter{to: set.DisplayCurrency, custom: map[string]float64{}}
	_ = json.Unmarshal([]byte(set.CustomRates), &c.custom)
	return c
}

// rate: 1 đơn vị `from` bằng bao nhiêu tiền hiển thị; 0 = không cần đổi hoặc chưa có tỉ giá
func (c *adsConverter) rate(from string) float64 {
	if c.to == "" || from == c.to {
		return 0
	}
	if v := c.custom[from]; v > 0 {
		return v
	}
	if !c.loaded { // chỉ hỏi tỉ giá khi thật sự có tài khoản khác tiền
		c.auto, _, _ = vndRates()
		c.loaded = true
	}
	return adsCross(c.auto, from, c.to)
}

// adsCross tính tỉ giá chéo từ bảng "1 VND = ? ngoại tệ"
func adsCross(perVND map[string]float64, from, to string) float64 {
	get := func(cur string) float64 {
		if cur == "VND" {
			return 1
		}
		return perVND[cur]
	}
	if get(from) <= 0 {
		return 0
	}
	return get(to) / get(from)
}

// targets đổi mục tiêu chi phí sang tiền hiển thị, vì sau khi quy đổi mọi số liệu đều theo tiền đó
func (c *adsConverter) targets(set models.AdAlert) models.AdAlert {
	if rate := c.rate(set.TargetCurrency); rate > 0 {
		set.TargetMessageCost *= rate
		set.TargetResultCost *= rate
		set.TargetCurrency = c.to
	}
	return set
}

func (m AdMetrics) times(rate float64) AdMetrics {
	m.Spend *= rate
	m.Value *= rate
	return m
}

// adsConvert trả BẢN SAO đã đổi tiền: số liệu gốc nằm trong bộ đệm dùng chung, không được sửa tại chỗ
func adsConvert(rep adsReportData, rate float64) adsReportData {
	rep.Totals = rep.Totals.times(rate)
	rep.Campaigns = adsConvertItems(rep.Campaigns, rate)
	return rep
}

func adsConvertItems(in []AdEntity, rate float64) []AdEntity {
	if in == nil {
		return nil
	}
	out := make([]AdEntity, len(in))
	for i, e := range in {
		e.Metrics = e.Metrics.times(rate)
		if e.Budget != nil {
			b := *e.Budget * rate
			e.Budget = &b
		}
		e.Groups = adsConvertItems(e.Groups, rate)
		out[i] = e
	}
	return out
}

// GetCurrency GET /ads/currency: rates là "1 VND = ? ngoại tệ" (tỉ giá tự động); rỗng khi chưa lấy được
func (h *AdsHandler) GetCurrency(c *gin.Context) {
	h.sendCurrency(c, h.alertOf(wsID(c)))
}

func (h *AdsHandler) sendCurrency(c *gin.Context, a models.AdAlert) {
	rates, updated, err := vndRates()
	if err != nil {
		rates, updated = map[string]float64{}, time.Time{}
	}
	c.JSON(http.StatusOK, gin.H{"currency": a.DisplayCurrency, "custom": newAdsConverter(a).custom, "rates": rates, "updated_at": updated})
}

// SaveCurrency PUT /ads/currency {currency, custom}
func (h *AdsHandler) SaveCurrency(c *gin.Context) {
	var req struct {
		Currency string             `json:"currency"`
		Custom   map[string]float64 `json:"custom"`
	}
	bad := c.ShouldBindJSON(&req) != nil || (req.Currency != "" && !adsCurrencyRe.MatchString(req.Currency)) || len(req.Custom) > 50
	for cur, v := range req.Custom {
		bad = bad || !adsCurrencyRe.MatchString(cur) || !(v > 0 && v <= adsMaxRate)
	}
	if bad {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Tỉ giá không hợp lệ. Hãy nhập số lớn hơn 0."})
		return
	}
	a := h.alertOf(wsID(c))
	a.DisplayCurrency, a.CustomRates = req.Currency, ""
	if req.Currency != "" && len(req.Custom) > 0 {
		b, _ := json.Marshal(req.Custom)
		a.CustomRates = string(b)
	}
	if h.saveAlert(c, &a) {
		h.sendCurrency(c, a)
	}
}
