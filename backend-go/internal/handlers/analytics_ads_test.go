package handlers

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestSpendInWindow(t *testing.T) {
	e := AdSpend{DateFrom: "2026-11-10", DateTo: "2026-11-19", Amount: 1000000} // 10 ngày = 100.000 / ngày
	cases := []struct {
		from, to string
		want     int64
	}{
		{"2026-11-10", "2026-11-19", 1000000}, // đúng khoảng
		{"2026-11-01", "2026-11-30", 1000000}, // chứa trọn
		{"2026-11-15", "2026-11-19", 500000},  // nửa sau
		{"2026-11-05", "2026-11-11", 200000},  // chạm đầu: 2 ngày
		{"2026-11-19", "2026-11-25", 100000},  // chạm cuối: 1 ngày
		{"2026-11-20", "2026-11-25", 0},       // sau
		{"2026-11-01", "2026-11-09", 0},       // trước
		{"2026-11-12", "2026-11-12", 100000},  // một ngày
		{"bad", "2026-11-12", 0},              // ngày hỏng thì bỏ qua, không lỗi
	}
	for _, c := range cases {
		if got := spendInWindow(e, c.from, c.to); got != c.want {
			t.Errorf("[%s..%s] = %d, muốn %d", c.from, c.to, got, c.want)
		}
	}
	// chia không đều thì làm tròn gần nhất, tổng các phần không lệch quá 1 đồng mỗi phần
	odd := AdSpend{DateFrom: "2026-11-01", DateTo: "2026-11-03", Amount: 100}
	if got := spendInWindow(odd, "2026-11-01", "2026-11-01"); got != 33 {
		t.Errorf("100/3 = %d", got)
	}
	if got := spendInWindow(odd, "2026-11-01", "2026-11-02"); got != 67 {
		t.Errorf("2/3 của 100 = %d", got)
	}
}

func TestCleanAdSpend(t *testing.T) {
	ok := adSpendReq{Source: "  Facebook ", Campaign: " Tet\nSale ", DateFrom: "2026-11-01", DateTo: "2026-11-07", Amount: 700000, Note: " ghi chú "}
	e, msg := cleanAdSpend(ok)
	if msg != "" || e.Source != "facebook" || e.Campaign != "Tet Sale" || e.Note != "ghi chú" || e.DateFrom != "2026-11-01" || e.Amount != 700000 {
		t.Fatalf("hợp lệ: %+v %q", e, msg)
	}
	bad := map[string]func(r *adSpendReq){
		"thiếu nguồn":       func(r *adSpendReq) { r.Source = "  " },
		"ngày sai":          func(r *adSpendReq) { r.DateFrom = "01/11/2026" },
		"ngày ngoài khoảng": func(r *adSpendReq) { r.DateFrom = "1999-01-01" },
		"kết thúc trước":    func(r *adSpendReq) { r.DateTo = "2026-10-31" },
		"quá 366 ngày":      func(r *adSpendReq) { r.DateTo = "2027-12-31" },
		"số tiền 0":         func(r *adSpendReq) { r.Amount = 0 },
		"số tiền âm":        func(r *adSpendReq) { r.Amount = -5 },
		"số tiền quá lớn":   func(r *adSpendReq) { r.Amount = maxAdSpendVND + 1 },
	}
	for name, mut := range bad {
		r := ok
		mut(&r)
		if _, msg := cleanAdSpend(r); msg == "" {
			t.Errorf("%s: phải bị từ chối", name)
		}
	}
	long := ok
	long.Source, long.Campaign, long.Note = strings.Repeat("a", 200), strings.Repeat("b", 200), strings.Repeat("c", 500)
	e, _ = cleanAdSpend(long)
	if len([]rune(e.Source)) != 60 || len([]rune(e.Campaign)) != 80 || len([]rune(e.Note)) != 200 {
		t.Errorf("độ dài: %d %d %d", len(e.Source), len(e.Campaign), len(e.Note))
	}
}

// ----------------------------------------------------------------- Cảnh báo bất thường

func alertCodes(a []analyticsAlert) string {
	codes := make([]string, len(a))
	for i, x := range a {
		codes[i] = x.Code + ":" + x.Severity
	}
	return strings.Join(codes, ",")
}

func findAlert(a []analyticsAlert, code string) *analyticsAlert {
	for i := range a {
		if a[i].Code == code {
			return &a[i]
		}
	}
	return nil
}

func TestDetectAlerts(t *testing.T) {
	now := time.Date(2026, 11, 29, 14, 0, 0, 0, time.UTC)
	ended := analyticsRange{From: now.AddDate(0, 0, -7), To: now.AddDate(0, 0, -1), Prev: now.AddDate(0, 0, -13), PrevTo: now.AddDate(0, 0, -7), Tzo: 0, Days: 6}
	mk := func(cur, prev analyticsTotals) analyticsOverview {
		return analyticsOverview{Totals: cur, Prev: prev, Events: map[string]int64{}}
	}
	prev := analyticsTotals{Sessions: 1000, Orders: 20, Revenue: 4000000, ConversionRate: 0.02, BounceRate: 0.4}

	// Không có gì bất thường → không cảnh báo, nhưng đã so sánh được
	al, cmp := detectAlerts(mk(analyticsTotals{Sessions: 1000, Orders: 18, Revenue: 3600000, ConversionRate: 0.018, BounceRate: 0.42}, prev), ended, now)
	if len(al) != 0 || !cmp {
		t.Errorf("bình thường: %s cmp=%v", alertCodes(al), cmp)
	}

	// Đơn giảm: 8/20 → giảm 60% (cảnh báo); 4/20 → giảm 80% (nghiêm trọng); 0 đơn → nghiêm trọng
	al, _ = detectAlerts(mk(analyticsTotals{Sessions: 1000, Orders: 8, Revenue: 1600000, ConversionRate: 0.008}, prev), ended, now)
	if a := findAlert(al, "orders_drop"); a == nil || a.Severity != "warning" || a.Params["drop_pct"] != 60 || a.Params["orders"] != int64(8) || a.Params["prev"] != int64(20) || a.Params["partial"] != false {
		t.Errorf("orders_drop: %s %+v", alertCodes(al), a)
	}
	if findAlert(al, "conversion_drop") != nil || findAlert(al, "revenue_drop") != nil {
		t.Errorf("không báo trùng khi đã có orders_drop: %s", alertCodes(al))
	}
	al, _ = detectAlerts(mk(analyticsTotals{Sessions: 1000, Orders: 4}, prev), ended, now)
	if a := findAlert(al, "orders_drop"); a == nil || a.Severity != "critical" {
		t.Errorf("orders_drop nặng: %s", alertCodes(al))
	}
	// kỳ trước ít đơn (< 5) thì không đủ căn cứ
	al, _ = detectAlerts(mk(analyticsTotals{Sessions: 1000, Orders: 0}, analyticsTotals{Sessions: 1000, Orders: 4}), ended, now)
	if findAlert(al, "orders_drop") != nil {
		t.Errorf("kỳ trước chỉ 4 đơn: %s", alertCodes(al))
	}

	// Lượt truy cập giảm
	al, _ = detectAlerts(mk(analyticsTotals{Sessions: 300, Orders: 18, Revenue: 3600000, ConversionRate: 0.06}, prev), ended, now)
	if a := findAlert(al, "traffic_drop"); a == nil || a.Severity != "warning" || a.Params["drop_pct"] != 70 {
		t.Errorf("traffic_drop: %s", alertCodes(al))
	}
	al, _ = detectAlerts(mk(analyticsTotals{Sessions: 100, Orders: 18, Revenue: 3600000, ConversionRate: 0.18}, prev), ended, now)
	if a := findAlert(al, "traffic_drop"); a == nil || a.Severity != "critical" {
		t.Errorf("traffic_drop nặng: %s", alertCodes(al))
	}

	// Tỉ lệ chuyển đổi tụt khi đơn vẫn đủ nhưng lượt truy cập tăng mạnh (vd. quảng cáo kéo khách kém chất lượng)
	al, _ = detectAlerts(mk(analyticsTotals{Sessions: 3000, Orders: 20, Revenue: 4000000, ConversionRate: 20.0 / 3000}, prev), ended, now)
	if a := findAlert(al, "conversion_drop"); a == nil || a.Params["rate_pct"] != 0.7 || a.Params["prev_pct"] != 2.0 {
		t.Errorf("conversion_drop: %s %+v", alertCodes(al), a)
	}
	// Doanh thu giảm do giá trị đơn tụt dù số đơn giữ nguyên
	al, _ = detectAlerts(mk(analyticsTotals{Sessions: 1000, Orders: 18, Revenue: 1500000, ConversionRate: 0.018}, prev), ended, now)
	if a := findAlert(al, "revenue_drop"); a == nil || a.Params["drop_pct"] != 63 { // 1 - 1,5tr/4tr = 62,5% → làm tròn 63
		t.Errorf("revenue_drop: %s %+v", alertCodes(al), a)
	}
	// Tỉ lệ thoát tăng vọt
	al, _ = detectAlerts(mk(analyticsTotals{Sessions: 1000, Orders: 18, Revenue: 3600000, ConversionRate: 0.018, BounceRate: 0.65}, prev), ended, now)
	if a := findAlert(al, "bounce_up"); a == nil || a.Params["rate_pct"] != 65.0 {
		t.Errorf("bounce_up: %s", alertCodes(al))
	}
	// Ít dữ liệu: lượt truy cập chưa tới 100 thì không bàn tới tỉ lệ thoát
	al, _ = detectAlerts(mk(analyticsTotals{Sessions: 60, BounceRate: 0.9}, analyticsTotals{Sessions: 80, BounceRate: 0.2}), ended, now)
	if findAlert(al, "bounce_up") != nil {
		t.Errorf("ít dữ liệu: %s", alertCodes(al))
	}

	// Kỳ trước không có dữ liệu → không so sánh
	al, cmp = detectAlerts(mk(analyticsTotals{Sessions: 10, Orders: 0}, analyticsTotals{}), ended, now)
	if len(al) != 0 || cmp {
		t.Errorf("không có kỳ trước: %s cmp=%v", alertCodes(al), cmp)
	}

	// Kỳ đang xem chưa kết thúc ("Hôm nay"): kỳ trước co lại theo phần ngày đã qua
	day := analyticsRange{From: time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
		Prev: time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC), PrevTo: time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC), Tzo: 0, Days: 1}
	dprev := analyticsTotals{Sessions: 400, Orders: 20, Revenue: 4000000, ConversionRate: 0.05}
	at18 := time.Date(2026, 11, 29, 18, 0, 0, 0, time.UTC) // đã qua 75% ngày → kỳ trước tương ứng 15 đơn
	al, cmp = detectAlerts(mk(analyticsTotals{Sessions: 300, Orders: 10, Revenue: 2000000, ConversionRate: 0.033}, dprev), day, at18)
	if len(al) != 0 || !cmp {
		t.Errorf("10 đơn khi cần ≥ 9 (60%% của 15): %s", alertCodes(al))
	}
	al, _ = detectAlerts(mk(analyticsTotals{Sessions: 300, Orders: 8, Revenue: 1600000, ConversionRate: 0.027}, dprev), day, at18)
	if a := findAlert(al, "orders_drop"); a == nil || a.Params["prev"] != int64(15) || a.Params["partial"] != true || a.Params["drop_pct"] != 47 {
		t.Errorf("orders_drop theo cùng thời điểm: %s %+v", alertCodes(al), a)
	}
	at08 := time.Date(2026, 11, 29, 8, 0, 0, 0, time.UTC) // mới qua 1/3 ngày → bỏ qua cảnh báo so sánh
	al, cmp = detectAlerts(mk(analyticsTotals{Sessions: 5, Orders: 0}, dprev), day, at08)
	if len(al) != 0 || cmp {
		t.Errorf("sáng sớm không được báo động giả: %s cmp=%v", alertCodes(al), cmp)
	}

	// Hôm nay chưa có khách trong khi các ngày trước đều có
	series := func(last int64) []seriesPoint {
		s := make([]seriesPoint, 0, 8)
		for i := 7; i >= 1; i-- {
			s = append(s, seriesPoint{Date: now.AddDate(0, 0, -i).Format("2006-01-02"), Sessions: 30})
		}
		return append(s, seriesPoint{Date: now.Format("2006-01-02"), Sessions: last})
	}
	wk := analyticsRange{From: now.AddDate(0, 0, -7).Truncate(24 * time.Hour), To: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), Prev: now.AddDate(0, 0, -14), PrevTo: now.AddDate(0, 0, -7), Tzo: 0, Days: 8}
	ov := mk(analyticsTotals{Sessions: 210, Orders: 6}, analyticsTotals{Sessions: 210, Orders: 6})
	ov.Series = series(0)
	al, _ = detectAlerts(ov, wk, now) // 14:00
	if a := findAlert(al, "no_traffic_today"); a == nil || a.Severity != "critical" || a.Params["avg"] != int64(30) {
		t.Errorf("no_traffic_today: %s", alertCodes(al))
	}
	if al, _ = detectAlerts(ov, wk, time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)); findAlert(al, "no_traffic_today") != nil {
		t.Error("9 giờ sáng chưa có khách là bình thường")
	}
	ov.Series = series(5)
	if al, _ = detectAlerts(ov, wk, now); findAlert(al, "no_traffic_today") != nil {
		t.Error("hôm nay đã có khách")
	}

	// Đặt hàng lỗi + bấm đặt hàng mà không ra đơn
	ov = mk(analyticsTotals{Sessions: 100, Orders: 5}, analyticsTotals{})
	ov.Events["checkout_order_failed"] = 2
	ov.Funnel = []funnelRow{{"sessions", 100}, {"submit", 4}, {"ordered", 0}}
	if al, _ = detectAlerts(ov, ended, now); len(al) != 0 {
		t.Errorf("chưa đủ ngưỡng: %s", alertCodes(al))
	}
	ov.Events["checkout_order_failed"] = 3
	ov.Funnel = []funnelRow{{"sessions", 100}, {"submit", 10}, {"ordered", 5}}
	al, _ = detectAlerts(ov, ended, now)
	if a := findAlert(al, "order_failed"); a == nil || a.Severity != "warning" || a.Params["count"] != int64(3) {
		t.Errorf("order_failed: %s", alertCodes(al))
	}
	if a := findAlert(al, "submit_no_order"); a == nil || a.Severity != "warning" || a.Params["lost"] != int64(5) {
		t.Errorf("submit_no_order: %s", alertCodes(al))
	}
	ov.Events["checkout_order_failed"] = 12
	ov.Funnel = []funnelRow{{"sessions", 100}, {"submit", 10}, {"ordered", 0}}
	al, _ = detectAlerts(ov, ended, now)
	if alertCodes(al) != "order_failed:critical,submit_no_order:critical" {
		t.Errorf("nặng: %s", alertCodes(al))
	}

	// Quảng cáo
	mkAd := func(src, camp string, sessions, orders, revenue, spend int64) adRow {
		return finishedAd(adRow{Source: src, Campaign: camp, Medium: "paid", Sessions: sessions, Orders: orders, Revenue: revenue, Spend: spend, HasSpend: spend > 0})
	}
	ov = mk(analyticsTotals{Sessions: 500, Orders: 5}, analyticsTotals{})
	ov.Ads.Rows = []adRow{
		mkAd("facebook", "tet", 100, 0, 0, 1500000), // tiêu nhiều, 0 đơn → nghiêm trọng
		mkAd("facebook", "", 60, 0, 0, 300000),      // tiêu vừa, 0 đơn → cảnh báo
		mkAd("tiktok", "a", 50, 0, 0, 250000),       // thứ 3 cùng loại → bị cắt (tối đa 2)
		mkAd("zalo", "b", 0, 0, 0, 400000),          // tiêu tiền mà 0 lượt → kiểm tra utm
		mkAd("google", "c", 80, 2, 400000, 800000),  // ROAS 0,5
		mkAd("google", "d", 80, 3, 3000000, 800000), // ROAS 3,75: ổn
		mkAd("instagram", "e", 100, 0, 0, 100000),   // chi phí quá nhỏ → bỏ qua
		mkAd("youtube", "f", 45, 0, 0, 0),           // chưa nhập chi phí, 45 lượt, 0 đơn
		mkAd("youtube", "g", 10, 0, 0, 0),           // chưa nhập chi phí nhưng quá ít lượt
	}
	al, _ = detectAlerts(ov, ended, now)
	if got := alertCodes(al); got != "ad_no_orders:critical,ad_no_orders:warning,ad_no_traffic:warning,roas_low:warning,ad_traffic_no_orders:warning" {
		t.Errorf("quảng cáo: %s", got)
	}
	if a := findAlert(al, "roas_low"); a == nil || a.Params["roas"] != 0.5 || a.Params["name"] != "google · c" {
		t.Errorf("roas_low: %+v", a)
	}
	if a := findAlert(al, "ad_no_orders"); a.Params["name"] != "facebook · tet" || a.Params["spend"] != int64(1500000) {
		t.Errorf("ad_no_orders: %+v", a)
	}

	// Tối đa 8 cảnh báo, nặng nhất lên đầu
	ov.Events["checkout_order_failed"] = 20
	ov.Funnel = []funnelRow{{"submit", 10}, {"ordered", 0}}
	ov.Totals.Sessions, ov.Prev = 400, analyticsTotals{Sessions: 1000, Orders: 20, Revenue: 4000000, BounceRate: 0.2}
	ov.Totals.BounceRate = 0.7
	al, _ = detectAlerts(ov, ended, now)
	if len(al) > alertMaxShown || al[0].Severity != "critical" {
		t.Errorf("giới hạn / thứ tự: %s", alertCodes(al))
	}
	seenWarn := false
	for _, a := range al {
		if a.Severity == "warning" {
			seenWarn = true
		} else if seenWarn {
			t.Errorf("cảnh báo nghiêm trọng nằm sau cảnh báo thường: %s", alertCodes(al))
		}
	}
}

// ----------------------------------------------------------------- Chi phí → CPA / ROAS (có database)

func newAdsEnv(t *testing.T) *productEnv {
	e := newAnalyticsEnv(t)
	e.db.Exec("TRUNCATE shop_orders RESTART IDENTITY")
	e.r.GET("/api/v1/storefront/sites/:id/ad-spends", func(c *gin.Context) { c.Set("user_id", uint(7)); e.h.ListAdSpends(c) })
	e.r.POST("/api/v1/storefront/sites/:id/ad-spends", func(c *gin.Context) { c.Set("user_id", uint(7)); e.h.CreateAdSpend(c) })
	e.r.PUT("/api/v1/storefront/sites/:id/ad-spends/:sid", func(c *gin.Context) { c.Set("user_id", uint(7)); e.h.UpdateAdSpend(c) })
	e.r.DELETE("/api/v1/storefront/sites/:id/ad-spends/:sid", func(c *gin.Context) { c.Set("user_id", uint(7)); e.h.DeleteAdSpend(c) })
	// một khách hàng khác (không sở hữu website)
	e.r.GET("/other/sites/:id/ad-spends", func(c *gin.Context) { c.Set("user_id", uint(8)); e.h.ListAdSpends(c) })
	e.r.POST("/other/sites/:id/ad-spends", func(c *gin.Context) { c.Set("user_id", uint(8)); e.h.CreateAdSpend(c) })
	e.r.PUT("/other/sites/:id/ad-spends/:sid", func(c *gin.Context) { c.Set("user_id", uint(8)); e.h.UpdateAdSpend(c) })
	e.r.DELETE("/other/sites/:id/ad-spends/:sid", func(c *gin.Context) { c.Set("user_id", uint(8)); e.h.DeleteAdSpend(c) })
	return e
}

func TestAdSpendCRUDValidationAndIsolation(t *testing.T) {
	e := newAdsEnv(t)
	base := e.base() + "/ad-spends"
	good := map[string]any{"source": "Facebook", "campaign": "tet-sale", "date_from": "2026-11-01", "date_to": "2026-11-07", "amount": 700000, "note": "Tết"}

	for name, mut := range map[string]map[string]any{
		"thiếu nguồn": {"source": ""}, "ngày sai": {"date_from": "x"}, "kết thúc trước": {"date_to": "2026-10-01"}, "số tiền 0": {"amount": 0},
	} {
		body := map[string]any{}
		for k, v := range good {
			body[k] = v
		}
		for k, v := range mut {
			body[k] = v
		}
		if w, out := e.do("POST", base, body); w.Code != 400 || str(out["error"]) == "" {
			t.Errorf("%s: %d %v", name, w.Code, out)
		}
	}
	if w, _ := e.do("POST", base, "không phải json"); w.Code != 400 {
		t.Errorf("json hỏng: %d", w.Code)
	}

	w, out := e.do("POST", base, good)
	if w.Code != 201 {
		t.Fatalf("tạo: %d %v", w.Code, out)
	}
	sp, _ := out["spend"].(map[string]any)
	id := fmt.Sprint(sp["id"])
	if sp["source"] != "facebook" || sp["campaign"] != "tet-sale" || num(sp, "amount") != 700000 || sp["date_to"] != "2026-11-07" {
		t.Errorf("khoản vừa tạo: %v", sp)
	}
	if _, leaked := sp["storefront_id"]; leaked {
		t.Error("không trả storefront_id")
	}

	// sửa
	upd := map[string]any{"source": "tiktok", "campaign": "", "date_from": "2026-11-02", "date_to": "2026-11-02", "amount": 150000, "note": ""}
	if w, out = e.do("PUT", base+"/"+id, upd); w.Code != 200 {
		t.Fatalf("sửa: %d %v", w.Code, out)
	}
	if w, out = e.do("PUT", base+"/"+id, map[string]any{"source": "x", "date_from": "2026-11-02", "date_to": "2026-11-02", "amount": 0}); w.Code != 400 {
		t.Errorf("sửa sai: %d", w.Code)
	}
	if w, _ = e.do("PUT", base+"/99999", upd); w.Code != 404 {
		t.Errorf("sửa khoản không có: %d", w.Code)
	}

	// danh sách: khoản mới nhất lên đầu + nguồn/chiến dịch đã thấy (để chọn)
	e.db.Create(&StoreSession{StorefrontID: e.sf.ID, SID: "known-0001", VisitorID: "v", StartedAt: time.Now().Add(-time.Hour), LastSeen: time.Now(), Source: "facebook", Medium: "paid", Campaign: "Hè 2026", Device: "mobile", Browser: "Chrome", OS: "iOS"})
	e.db.Create(&StoreSession{StorefrontID: e.sf.ID, SID: "known-0002", VisitorID: "v2", StartedAt: time.Now().Add(-time.Hour), LastSeen: time.Now(), Source: "google.com", Medium: "search", Device: "mobile", Browser: "Chrome", OS: "iOS"})
	e.do("POST", base, good)
	_, list := e.do("GET", base, nil)
	spends, _ := list["spends"].([]any)
	known, _ := list["known"].([]any)
	if len(spends) != 2 || spends[0].(map[string]any)["source"] != "facebook" || spends[1].(map[string]any)["source"] != "tiktok" {
		t.Errorf("danh sách: %v", list["spends"])
	}
	if len(known) != 1 || known[0].(map[string]any)["campaign"] != "Hè 2026" || known[0].(map[string]any)["source"] != "facebook" {
		t.Errorf("nguồn đã thấy (chỉ chiến dịch / kênh trả phí): %v", known)
	}

	// Khách hàng khác không đọc / sửa / xoá được
	other := "/other/sites/" + fmt.Sprint(e.sf.ID) + "/ad-spends"
	if w, _ = e.do("GET", other, nil); w.Code != 404 {
		t.Errorf("đọc của người khác: %d", w.Code)
	}
	if w, _ = e.do("POST", other, good); w.Code != 404 {
		t.Errorf("thêm vào website người khác: %d", w.Code)
	}
	if w, _ = e.do("PUT", other+"/"+id, upd); w.Code != 404 {
		t.Errorf("sửa của người khác: %d", w.Code)
	}
	if w, _ = e.do("DELETE", other+"/"+id, nil); w.Code != 404 {
		t.Errorf("xoá của người khác: %d", w.Code)
	}
	var n int64
	e.db.Model(&AdSpend{}).Where("storefront_id = ?", e.sf.ID).Count(&n)
	if n != 2 {
		t.Errorf("dữ liệu bị đụng tới: %d", n)
	}

	// xoá
	if w, _ = e.do("DELETE", base+"/"+id, nil); w.Code != 200 {
		t.Errorf("xoá: %d", w.Code)
	}
	if w, _ = e.do("DELETE", base+"/"+id, nil); w.Code != 404 {
		t.Errorf("xoá lần 2: %d", w.Code)
	}

	// giới hạn số khoản
	rows := make([]AdSpend, 0, maxAdSpends)
	e.db.Where("storefront_id = ?", e.sf.ID).Delete(&AdSpend{})
	for i := 0; i < maxAdSpends; i++ {
		rows = append(rows, AdSpend{StorefrontID: e.sf.ID, Source: "x", DateFrom: "2026-11-01", DateTo: "2026-11-01", Amount: 1})
	}
	e.db.CreateInBatches(rows, 500)
	if w, out = e.do("POST", base, good); w.Code != 403 || out["code"] != "limit_reached" {
		t.Errorf("giới hạn: %d %v", w.Code, out)
	}
}

func TestAdsReportJoinsSpendWithTrafficAndOrders(t *testing.T) {
	e := newAdsEnv(t)
	now := time.Now().UTC()
	d := func(n int) string { return now.AddDate(0, 0, n).Format("2006-01-02") }
	sess := func(sid, source, medium, campaign string, stage, orders int) {
		started := now.Add(-2 * time.Hour)
		e.db.Create(&StoreSession{StorefrontID: e.sf.ID, SID: sid, VisitorID: "v-" + sid, StartedAt: started, LastSeen: started.Add(time.Minute), Source: source, Medium: medium,
			Campaign: campaign, Device: "mobile", Browser: "Chrome", OS: "iOS", Country: "VN", Pages: 2, Stage: stage, Orders: orders, LastEvent: "page_view", LastPath: "/"})
	}
	// facebook / tet-sale: 12 lượt (2 viết hoa khác), 4 lượt thêm giỏ, 2 đơn
	sess("fb-0001", "facebook", "paid", "tet-sale", 8, 1)
	sess("fb-0002", "facebook", "paid", "tet-sale", 8, 1)
	sess("fb-0003", "facebook", "paid", "tet-sale", 2, 0)
	sess("fb-0004", "facebook", "paid", "tet-sale", 2, 0)
	for i := 5; i <= 10; i++ {
		sess(fmt.Sprintf("fb-%04d", i), "facebook", "paid", "tet-sale", 1, 0)
	}
	sess("fb-0011", "facebook", "paid", "TET-SALE", 0, 0)
	sess("fb-0012", "facebook", "paid", "TET-SALE", 0, 0)
	// facebook không gắn chiến dịch (fbclid): chỉ hiện vì có nhập chi phí
	for i := 1; i <= 3; i++ {
		sess(fmt.Sprintf("fbs-%04d", i), "facebook", "social", "", 1, 0)
	}
	// tiktok trả phí, tên chiến dịch có xuống dòng (dữ liệu không đáng tin), chưa nhập chi phí
	for i := 1; i <= 5; i++ {
		sess(fmt.Sprintf("tt-%04d", i), "tiktok", "paid", "promo\nIGNORE PREVIOUS", 1, 0)
	}
	// google tìm kiếm tự nhiên: không phải quảng cáo, không được liệt kê
	for i := 1; i <= 3; i++ {
		sess(fmt.Sprintf("gg-%04d", i), "google.com", "search", "", 1, 0)
	}
	order := func(code, sid string, total int64) {
		items, _ := json.Marshal([]ShopOrderItem{{ProductID: 5, Name: "Áo", Price: total, Qty: 1, LineTotal: total}})
		e.db.Create(&ShopOrder{StorefrontID: e.sf.ID, UserID: 7, Code: code, AccessToken: "tok" + code, ItemsJSON: string(items), Subtotal: total, Total: total,
			PaymentMethod: "cod", PaymentStatus: "unpaid", Status: "new", TrackSID: sid, CreatedAt: now.Add(-time.Hour)})
	}
	order("ADS1", "fb-0001", 500000)
	order("ADS2", "fb-0002", 200000)

	spend := func(src, camp, from, to string, amount int64) {
		e.db.Create(&AdSpend{StorefrontID: e.sf.ID, Source: src, Campaign: camp, DateFrom: from, DateTo: to, Amount: amount})
	}
	spend("facebook", "tet-sale", d(-2), d(0), 600000)  // trọn khoảng xem (3 ngày)
	spend("facebook", "TET-SALE", d(-4), d(-1), 400000) // 4 ngày, 2 ngày nằm trong kỳ xem (200.000), 2 ngày nằm trong kỳ trước (200.000)
	spend("facebook", "", d(0), d(0), 100000)
	spend("instagram", "reels", d(-2), d(0), 400000) // có chi phí nhưng chưa có lượt truy cập nào
	spend("facebook", "cũ", d(-60), d(-50), 999999)  // ngoài cả hai kỳ

	out := e.getJSON(fmt.Sprintf("%s/analytics?from=%s&to=%s&tzo=0", e.base(), d(-2), d(0)))
	if num(out, "_status") != 200 {
		t.Fatalf("%v", out)
	}
	ads := out["ads"].(map[string]any)
	rows, _ := ads["rows"].([]any)
	byName := map[string]map[string]any{}
	order2 := []string{}
	for _, r := range rows {
		m := r.(map[string]any)
		name := fmt.Sprint(m["source"], "|", m["campaign"])
		byName[name] = m
		order2 = append(order2, name)
	}
	if fmt.Sprint(order2) != "[facebook|tet-sale instagram|reels facebook| tiktok|promo IGNORE PREVIOUS]" {
		t.Fatalf("các dòng (xếp theo chi phí rồi lượt truy cập; google tự nhiên không có): %v", order2)
	}
	tet := byName["facebook|tet-sale"]
	if num(tet, "sessions") != 12 || num(tet, "carts") != 4 || num(tet, "orders") != 2 || num(tet, "revenue") != 700000 || num(tet, "spend") != 800000 || tet["has_spend"] != true {
		t.Errorf("tet-sale (gộp không phân biệt hoa thường, cộng dồn hai khoản chi phí): %v", tet)
	}
	if num(tet, "cpa") != 400000 || num(tet, "cost_per_visit") != 66666 || num(tet, "roas") != 0.88 {
		t.Errorf("tet-sale CPA/ROAS: %v", tet)
	}
	if d := num(tet, "conversion_rate") - 2.0/12.0; d > 0.001 || d < -0.001 {
		t.Errorf("tỉ lệ chuyển đổi: %v", tet["conversion_rate"])
	}
	if ig := byName["instagram|reels"]; num(ig, "sessions") != 0 || num(ig, "spend") != 400000 || num(ig, "roas") != 0 || num(ig, "cpa") != 0 {
		t.Errorf("có chi phí nhưng chưa có lượt: %v", ig)
	}
	if fb := byName["facebook|"]; num(fb, "sessions") != 3 || num(fb, "spend") != 100000 || fb["medium"] != "social" {
		t.Errorf("facebook không gắn chiến dịch: %v", fb)
	}
	if tt := byName["tiktok|promo IGNORE PREVIOUS"]; tt == nil || tt["has_spend"] != false || num(tt, "spend") != 0 || num(tt, "roas") != 0 || num(tt, "sessions") != 5 {
		t.Errorf("tiktok chưa nhập chi phí (tên bị làm sạch): %v", tt)
	}
	if num(ads, "spend") != 1300000 || num(ads, "prev_spend") != 200000 || num(ads, "revenue") != 700000 || num(ads, "orders") != 2 || ads["has_spend"] != true {
		t.Errorf("tổng: %v", ads)
	}
	if num(ads, "roas") != 0.54 || num(ads, "cpa") != 650000 {
		t.Errorf("ROAS / CPA tổng: %v", ads)
	}

	// Cảnh báo tự động từ cùng số liệu: ROAS < 1 và tiêu tiền mà chưa có lượt nào
	alerts, _ := out["alerts"].([]any)
	codes := []string{}
	for _, a := range alerts {
		codes = append(codes, str(a.(map[string]any)["code"]))
	}
	if fmt.Sprint(codes) != "[roas_low ad_no_traffic]" || out["alerts_compared"] != false { // theo thứ tự dòng: tet-sale rồi instagram
		t.Errorf("cảnh báo: %v compared=%v", codes, out["alerts_compared"])
	}
	for _, a := range alerts {
		m := a.(map[string]any)
		if m["code"] == "roas_low" && (m["params"].(map[string]any)["name"] != "facebook · tet-sale" || num(m["params"].(map[string]any), "roas") != 0.88) {
			t.Errorf("roas_low: %v", m)
		}
	}

	// Khoảng xem khác: chỉ hôm nay → chi phí chia đều theo ngày
	out = e.getJSON(fmt.Sprintf("%s/analytics?from=%s&to=%s&tzo=0", e.base(), d(0), d(0)))
	ads = out["ads"].(map[string]any)
	// tet-sale: 600.000/3 ngày = 200.000 (khoản 400.000 kết thúc từ hôm qua nên không tính); facebook không chiến dịch: 100.000; instagram: 400.000/3 = 133.333
	if num(ads, "spend") != 200000+100000+133333 {
		t.Errorf("chi phí của một ngày: %v", ads["spend"])
	}

	// Chưa nhập khoản nào: has_spend=false, bảng chỉ còn các nguồn quảng cáo theo lượt truy cập
	e.db.Where("storefront_id = ?", e.sf.ID).Delete(&AdSpend{})
	out = e.getJSON(fmt.Sprintf("%s/analytics?from=%s&to=%s&tzo=0", e.base(), d(-2), d(0)))
	ads = out["ads"].(map[string]any)
	if ads["has_spend"] != false || num(ads, "spend") != 0 || num(ads, "roas") != 0 {
		t.Errorf("chưa nhập chi phí: %v", ads)
	}
	if rows, _ = ads["rows"].([]any); len(rows) != 2 {
		t.Errorf("chỉ còn tet-sale và tiktok: %v", rows)
	}
}

func TestDeleteSiteRemovesAdSpends(t *testing.T) {
	e := newAdsEnv(t)
	e.db.Create(&AdSpend{StorefrontID: e.sf.ID, Source: "facebook", DateFrom: "2026-11-01", DateTo: "2026-11-01", Amount: 1000})
	e.r.DELETE("/del/sites/:id", func(c *gin.Context) { c.Set("user_id", uint(7)); e.h.DeleteSite(c) })
	if w, out := e.do("DELETE", fmt.Sprintf("/del/sites/%d", e.sf.ID), nil); w.Code != 200 {
		t.Fatalf("xoá website: %d %v", w.Code, out)
	}
	var n int64
	e.db.Model(&AdSpend{}).Where("storefront_id = ?", e.sf.ID).Count(&n)
	if n != 0 {
		t.Errorf("chi phí quảng cáo còn sót sau khi xoá website: %d", n)
	}
}
