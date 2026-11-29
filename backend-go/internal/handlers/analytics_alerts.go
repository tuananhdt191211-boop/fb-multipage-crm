package handlers

// Cảnh báo bất thường tự động cho trang Thống kê (không dùng AI, chạy trên đúng số liệu của báo cáo).
// So kỳ đang xem với kỳ liền trước cùng độ dài, thêm vài dấu hiệu "hỏng" không cần so sánh (đặt hàng lỗi, quảng cáo tiêu tiền mà
// không ra đơn...). Máy chủ chỉ trả về MÃ cảnh báo + các con số; giao diện tự viết câu chữ theo ngôn ngữ đang dùng.
//
// Kỳ đang xem chưa kết thúc (vd. "Hôm nay") thì kỳ trước được co lại theo phần thời gian đã qua; nếu mới qua chưa tới một nửa
// thì bỏ qua các cảnh báo "giảm so với kỳ trước" để tránh báo động giả vào buổi sáng.

import (
	"math"
	"sort"
	"time"
)

type analyticsAlert struct {
	Code     string         `json:"code"`
	Severity string         `json:"severity"` // critical | warning
	Params   map[string]any `json:"params"`
}

const (
	alertMinSpend    = int64(200_000)   // chi phí tối thiểu (VND) để một chiến dịch bị coi là "tiêu tiền mà chưa ra đơn"
	alertBigSpend    = int64(1_000_000) // từ mức này thì nghiêm trọng
	alertRoasMin     = int64(500_000)
	alertMaxShown    = 8
	alertMaxPerKind  = 2
	alertDropOrders  = 0.6 // đơn / doanh thu tụt xuống dưới 60% so với kỳ trước (cùng thời điểm)
	alertDropTraffic = 0.5
	alertDropConv    = 0.6
)

func pctInt(f float64) int { return int(math.Round(f * 100)) }

// detectAlerts trả về các cảnh báo (nặng nhất trước, tối đa alertMaxShown) và cho biết có so sánh với kỳ trước được không.
func detectAlerts(ov analyticsOverview, rg analyticsRange, now time.Time) ([]analyticsAlert, bool) {
	out := []analyticsAlert{}
	t, p := ov.Totals, ov.Prev
	add := func(code, sev string, params map[string]any) {
		out = append(out, analyticsAlert{Code: code, Severity: sev, Params: params})
	}

	frac := 1.0
	if span := rg.To.Sub(rg.From).Seconds(); span > 0 && now.Before(rg.To) {
		frac = math.Max(0, now.Sub(rg.From).Seconds()/span)
	}
	partial := frac < 1
	hasPrev := p.Sessions > 0 || p.Orders > 0
	compared := hasPrev && frac >= 0.5
	scaled := func(v int64) float64 { return float64(v) * frac }

	ordersDrop, trafficDrop := false, false
	if compared {
		if exp := scaled(p.Orders); p.Orders >= 5 && float64(t.Orders) < exp*alertDropOrders {
			drop := 1 - float64(t.Orders)/exp
			sev := "warning"
			if t.Orders == 0 || drop >= 0.75 {
				sev = "critical"
			}
			add("orders_drop", sev, map[string]any{"drop_pct": pctInt(drop), "orders": t.Orders, "prev": int64(math.Round(exp)), "partial": partial})
			ordersDrop = true
		}
		if exp := scaled(p.Revenue); !ordersDrop && p.Orders >= 5 && p.Revenue >= 1_000_000 && float64(t.Revenue) < exp*alertDropOrders {
			add("revenue_drop", "warning", map[string]any{"drop_pct": pctInt(1 - float64(t.Revenue)/exp), "revenue": t.Revenue, "prev": int64(math.Round(exp)), "partial": partial})
		}
		if exp := scaled(p.Sessions); p.Sessions >= 100 && float64(t.Sessions) < exp*alertDropTraffic {
			drop := 1 - float64(t.Sessions)/exp
			sev := "warning"
			if drop >= 0.8 {
				sev = "critical"
			}
			add("traffic_drop", sev, map[string]any{"drop_pct": pctInt(drop), "sessions": t.Sessions, "prev": int64(math.Round(exp)), "partial": partial})
			trafficDrop = true
		}
		if !ordersDrop && !trafficDrop && t.Sessions >= 100 && p.Orders >= 5 && p.ConversionRate > 0 && t.ConversionRate < p.ConversionRate*alertDropConv {
			add("conversion_drop", "warning", map[string]any{"rate_pct": pct1(t.ConversionRate), "prev_pct": pct1(p.ConversionRate)})
		}
		if t.Sessions >= 100 && p.Sessions >= 100 && t.BounceRate >= 0.6 && t.BounceRate-p.BounceRate >= 0.15 {
			add("bounce_up", "warning", map[string]any{"rate_pct": pct1(t.BounceRate), "prev_pct": pct1(p.BounceRate)})
		}
	}

	// Hôm nay chưa có khách nào trong khi các ngày trước đều có: thường là website / theo dõi đang hỏng
	if n := len(ov.Series); n >= 3 && !now.Before(rg.To.Add(-24*time.Hour)) && now.Before(rg.To) {
		loc := time.FixedZone("u", rg.Tzo*60)
		if now.In(loc).Hour() >= 12 && ov.Series[n-1].Sessions == 0 {
			lo := n - 8
			if lo < 0 {
				lo = 0
			}
			var sum int64
			for _, s := range ov.Series[lo : n-1] {
				sum += s.Sessions
			}
			if avg := sum / int64(n-1-lo); avg >= 20 {
				add("no_traffic_today", "critical", map[string]any{"avg": avg})
			}
		}
	}

	// Dấu hiệu hỏng không cần so sánh
	if f := ov.Events["checkout_order_failed"]; f >= 3 {
		sev := "warning"
		if f >= 10 {
			sev = "critical"
		}
		add("order_failed", sev, map[string]any{"count": f})
	}
	var submit, ordered int64
	for _, r := range ov.Funnel {
		switch r.Key {
		case "submit":
			submit = r.Count
		case "ordered":
			ordered = r.Count
		}
	}
	if submit >= 5 && float64(ordered) <= float64(submit)*0.7 {
		sev := "warning"
		if ordered == 0 {
			sev = "critical"
		}
		add("submit_no_order", sev, map[string]any{"submit": submit, "ordered": ordered, "lost": submit - ordered})
	}

	// Quảng cáo
	per := map[string]int{}
	push := func(code, sev string, r adRow, extra map[string]any) {
		if per[code] >= alertMaxPerKind {
			return
		}
		per[code]++
		params := map[string]any{"name": adName(r.Source, r.Campaign), "spend": r.Spend, "sessions": r.Sessions, "orders": r.Orders, "revenue": r.Revenue}
		for k, v := range extra {
			params[k] = v
		}
		add(code, sev, params)
	}
	for _, r := range ov.Ads.Rows {
		switch {
		case r.HasSpend && r.Spend >= alertMinSpend && r.Sessions == 0:
			push("ad_no_traffic", "warning", r, nil)
		case r.HasSpend && r.Spend >= alertMinSpend && r.Orders == 0 && r.Sessions >= 20:
			sev := "warning"
			if r.Spend >= alertBigSpend {
				sev = "critical"
			}
			push("ad_no_orders", sev, r, nil)
		case r.HasSpend && r.Spend >= alertRoasMin && r.Orders >= 1 && r.ROAS < 1:
			push("roas_low", "warning", r, map[string]any{"roas": r.ROAS})
		case !r.HasSpend && r.Sessions >= 30 && r.Orders == 0:
			push("ad_traffic_no_orders", "warning", r, nil)
		}
	}

	rank := map[string]int{"critical": 0, "warning": 1}
	sort.SliceStable(out, func(i, j int) bool { return rank[out[i].Severity] < rank[out[j].Severity] })
	if len(out) > alertMaxShown {
		out = out[:alertMaxShown]
	}
	return out, compared
}
