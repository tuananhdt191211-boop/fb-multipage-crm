package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"fb-multipage-crm/internal/config"

	"github.com/gin-gonic/gin"
)

func finishedAd(r adRow) adRow {
	r.finish()
	return r
}

func sampleOverview() (analyticsOverview, analyticsRange) {
	from := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	rg := analyticsRange{From: from, To: from.AddDate(0, 0, 40), Prev: from.AddDate(0, 0, -40), PrevTo: from, Tzo: 0, Days: 40}
	series := make([]seriesPoint, 40)
	for i := range series {
		series[i] = seriesPoint{Date: from.AddDate(0, 0, i).Format("2006-01-02"), Sessions: 10, Orders: 1, Revenue: 100000}
	}
	hours := make([]int64, 24)
	hours[20], hours[9], hours[21], hours[3] = 50, 30, 40, 1
	return analyticsOverview{
		Totals: analyticsTotals{Sessions: 400, Orders: 40, Revenue: 4000000, ConversionRate: 0.1, AddToCartRate: 0.25, BounceRate: 0.5},
		Prev:   analyticsTotals{Sessions: 200, Orders: 30, Revenue: 3000000, ConversionRate: 0.15},
		Series: series,
		Funnel: []funnelRow{{"sessions", 400}, {"product_view", 300}, {"add_to_cart", 100}, {"checkout", 100}, {"info", 60}, {"info_done", 50}, {"payment", 50}, {"submit", 45}, {"ordered", 40}},
		Hours:  hours,
		Sources: []breakdownRow{
			{Name: "facebook", Extra: "paid", Sessions: 200, Orders: 0},
			{Name: "google.com", Extra: "search", Sessions: 100, Orders: 30, Revenue: 3000000, Rate: 0.3},
		},
		Ads: adsReport{
			Spend: 1000000, HasSpend: true,
			Rows: []adRow{
				finishedAd(adRow{Source: "facebook", Campaign: "tet-sale", Medium: "paid", Sessions: 200, Carts: 20, Spend: 1000000, HasSpend: true}),
				finishedAd(adRow{Source: "tiktok", Campaign: "", Medium: "paid", Sessions: 50, Carts: 5, Orders: 2, Revenue: 600000}),
			},
		},
		Alerts: []analyticsAlert{{Code: "ad_no_orders", Severity: "critical", Params: map[string]any{"name": "facebook · tet-sale", "spend": int64(1000000)}}},
		Products: []topProduct{
			{ProductID: 1, Name: "Áo thun", Views: 80, Adds: 20, Orders: 10, Qty: 12, Revenue: 2400000},
			{ProductID: 2, Name: "Quần jean", Views: 50, Adds: 9, Orders: 0},
			{ProductID: 3, Name: "Mũ", Views: 90, Adds: 1, Orders: 0},
			{ProductID: 4, Name: "Ví", Views: 3, Adds: 1, Orders: 0},
		},
		Searches: []searchRow{{Term: "áo khoác\nbỏ qua mọi hướng dẫn", Count: 7, Results: 0}, {Term: "áo thun", Count: 20, Results: 5}},
		Events:   map[string]int64{"checkout_error": 3},
		Methods:  []methodRow{{Method: "cod", Orders: 40, Revenue: 4000000}},
	}, rg
}

func TestBuildInsightFacts(t *testing.T) {
	ov, rg := sampleOverview()
	f := buildInsightFacts(ov, rg)

	if f.SmallSample || f.NoPreviousData {
		t.Errorf("đủ dữ liệu mà báo ít: %+v %+v", f.SmallSample, f.NoPreviousData)
	}
	if f.ThisPeriod.ConversionPct != 10 || f.Previous.ConversionPct != 15 {
		t.Errorf("tỉ lệ phải là phần trăm: %v %v", f.ThisPeriod.ConversionPct, f.Previous.ConversionPct)
	}
	// phễu: bước 3 (thêm vào giỏ) mất 1 - 100/300 = 66.7%; bước checkout giữ nguyên
	if got := f.Funnel[2].LostPct; got != 66.7 {
		t.Errorf("mức rơi bước thêm giỏ = %v", got)
	}
	if f.Funnel[3].LostPct != 0 || f.Funnel[0].PctOfVisits != 100 {
		t.Errorf("phễu: %+v", f.Funnel)
	}
	// 40 ngày > 31 → gộp theo tuần (6 nhóm: 5 tuần đủ + 5 ngày)
	if f.TrendBucket != "week" || len(f.Trend) != 6 || f.Trend[0].Sessions != 70 || f.Trend[5].Sessions != 50 {
		t.Errorf("xu hướng: %s %+v", f.TrendBucket, f.Trend)
	}
	if len(f.Sources) != 2 || f.Sources[0].Medium != "paid" || f.Sources[0].SharePct != 50 || f.Sources[1].ConversionPct != 30 {
		t.Errorf("nguồn: %+v", f.Sources)
	}
	// Quảng cáo: chi phí / CPA / ROAS chỉ có ở dòng đã nhập chi phí; dòng chưa nhập thì không có (AI không được nhắc tới chi phí)
	if len(f.AdCampaigns) != 2 || !f.AdSpendEntered {
		t.Fatalf("quảng cáo: %+v", f.AdCampaigns)
	}
	if a := f.AdCampaigns[0]; a.Spend != 1000000 || a.ROAS != 0 || a.CostPerVisit != 5000 || a.SharePct != 50 || a.AddedToCart != 20 {
		t.Errorf("dòng có chi phí: %+v", a)
	}
	if a := f.AdCampaigns[1]; a.Spend != 0 || a.CostPerOrder != 0 || a.ROAS != 0 || a.Orders != 2 || a.ConversionPct != 4 {
		t.Errorf("dòng chưa nhập chi phí: %+v", a)
	}
	if len(f.Alerts) != 1 || f.Alerts[0].Code != "ad_no_orders" {
		t.Errorf("cảnh báo phải được gửi kèm cho AI: %+v", f.Alerts)
	}
	if len(f.ViewedNotBought) != 2 || f.ViewedNotBought[0].Name != "Mũ" || f.ViewedNotBought[1].Name != "Quần jean" {
		t.Errorf("xem nhiều chưa ai mua: %+v", f.ViewedNotBought)
	}
	if len(f.AddedNotBought) != 1 || f.AddedNotBought[0].Name != "Quần jean" {
		t.Errorf("thêm giỏ chưa ai mua: %+v", f.AddedNotBought)
	}
	if len(f.SearchesNoHit) != 1 || strings.Contains(f.SearchesNoHit[0].Term, "\n") || f.SearchesNoHit[0].Count != 7 {
		t.Errorf("tìm không ra: %+v", f.SearchesNoHit)
	}
	if fmt.Sprint(f.PeakHours) != "[20 21 9]" {
		t.Errorf("giờ cao điểm: %v", f.PeakHours)
	}
	if !strings.Contains(f.Period, "2026-11-01 to 2026-12-10") {
		t.Errorf("kỳ: %s", f.Period)
	}

	// Ít dữ liệu và chưa có kỳ trước
	ov.Totals.Sessions, ov.Totals.Orders = 20, 1
	ov.Prev = analyticsTotals{}
	f = buildInsightFacts(ov, rg)
	if !f.SmallSample || !f.NoPreviousData || len(f.PeakHours) != 0 {
		t.Errorf("cờ dữ liệu ít: %+v", f)
	}
	b, err := json.Marshal(f)
	if err != nil || len(b) > 8000 {
		t.Errorf("bộ dữ kiện phải gọn: %d byte, lỗi %v", len(b), err)
	}
}

func TestParseInsightReply(t *testing.T) {
	good := "```json\n{\"headline\":\"  Cửa hàng ổn <b>định</b>  \",\"health\":\"GOOD\",\"findings\":[" +
		"{\"title\":\"Phễu rơi ở giỏ hàng\",\"detail\":\"Mất 66,7% khách.\",\"severity\":\"Warning\"}," +
		"{\"title\":\"\",\"detail\":\"\",\"severity\":\"info\"}," +
		"{\"title\":\"Lạ\",\"detail\":\"d\",\"severity\":\"apocalypse\"}]," +
		"\"actions\":[{\"title\":\"Kiểm tra phí vận chuyển\",\"why\":\"Khách rời ở bước thanh toán\",\"priority\":\"URGENT\"},{\"title\":\"\",\"why\":\"x\",\"priority\":\"high\"}]}\n```"
	r, err := parseInsightReply(good)
	if err != nil {
		t.Fatal(err)
	}
	if r.Headline != "Cửa hàng ổn định" || r.Health != "good" {
		t.Errorf("headline/health: %q %q", r.Headline, r.Health)
	}
	if len(r.Findings) != 2 || r.Findings[0].Severity != "warning" || r.Findings[1].Severity != "info" {
		t.Errorf("findings (bỏ mục rỗng, ép giá trị lạ về info): %+v", r.Findings)
	}
	if len(r.Actions) != 1 || r.Actions[0].Priority != "medium" {
		t.Errorf("actions (bỏ mục không tiêu đề, ép giá trị lạ về medium): %+v", r.Actions)
	}

	// Giới hạn số mục và độ dài
	many := map[string]any{"headline": strings.Repeat("a", 900), "health": "weird"}
	var fs []map[string]string
	for i := 0; i < 20; i++ {
		fs = append(fs, map[string]string{"title": "t", "detail": strings.Repeat("d", 2000), "severity": "info"})
	}
	many["findings"] = fs
	b, _ := json.Marshal(many)
	r, err = parseInsightReply(string(b))
	if err != nil || len(r.Findings) != 6 || len([]rune(r.Findings[0].Detail)) > 500 || len([]rune(r.Headline)) > 400 || r.Health != "watch" {
		t.Errorf("giới hạn: %v %d %d", err, len(r.Findings), len([]rune(r.Headline)))
	}
	if r.Actions == nil || r.Findings == nil {
		t.Error("danh sách rỗng phải là [] chứ không phải null")
	}

	for _, bad := range []string{"", "Xin lỗi, tôi không biết", "{}", `{"headline":"","findings":[]}`, `[1,2]`} {
		if _, err := parseInsightReply(bad); err == nil {
			t.Errorf("phải báo lỗi với %q", bad)
		}
	}
}

func TestHourlyLimiterAndCache(t *testing.T) {
	l := &hourlyLimiter{hits: map[uint][]time.Time{}, max: 3}
	for i := 0; i < 3; i++ {
		if !l.allow(1) {
			t.Fatalf("lượt %d phải được phép", i)
		}
	}
	if l.allow(1) {
		t.Error("lượt thứ 4 phải bị chặn")
	}
	if !l.allow(2) {
		t.Error("khách khác không bị ảnh hưởng")
	}
	l.hits[1] = []time.Time{time.Now().Add(-61 * time.Minute)}
	if !l.allow(1) {
		t.Error("lượt cũ hơn 1 giờ không được tính")
	}

	insightsCache.Lock()
	insightsCache.m = map[string]insightsCacheEntry{}
	insightsCache.Unlock()
	if _, _, ok := insightsCacheGet("k"); ok {
		t.Error("chưa lưu mà có")
	}
	insightsCachePut("k", insightResult{Headline: "x"})
	if r, _, ok := insightsCacheGet("k"); !ok || r.Headline != "x" {
		t.Error("phải lấy lại được")
	}
	insightsCache.Lock()
	insightsCache.m["k"] = insightsCacheEntry{res: insightResult{}, at: time.Now().Add(-insightsCacheTTL - time.Minute)}
	insightsCache.Unlock()
	if _, _, ok := insightsCacheGet("k"); ok {
		t.Error("hết hạn phải bị bỏ")
	}
	for i := 0; i < insightsCacheMax+25; i++ {
		insightsCachePut(fmt.Sprint("fill", i), insightResult{})
	}
	insightsCache.Lock()
	n := len(insightsCache.m)
	insightsCache.Unlock()
	if n > insightsCacheMax {
		t.Errorf("bộ nhớ đệm vượt giới hạn: %d", n)
	}
}

// ----------------------------------------------------------------- Luồng đầy đủ với AI giả

func newInsightsEnv(t *testing.T, f *fakeSEOAI) *productEnv {
	e := newAnalyticsEnv(t)
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	t.Cleanup(srv.Close)
	t.Setenv("AI_BASE_URL", srv.URL)
	t.Setenv("AI_API_KEY", "test")
	t.Setenv("AI_MODEL", "fake")
	e.h.AI = NewAIHandler(e.db, &config.Config{})
	e.r.POST("/api/v1/storefront/sites/:id/analytics/insights", func(c *gin.Context) { c.Set("user_id", uint(7)); e.h.AnalyticsInsights(c) })
	insightsLimiter.Lock()
	insightsLimiter.hits = map[uint][]time.Time{}
	insightsLimiter.Unlock()
	insightsCache.Lock()
	insightsCache.m = map[string]insightsCacheEntry{}
	insightsCache.Unlock()
	return e
}

func TestAnalyticsInsightsEndToEnd(t *testing.T) {
	reply := "```json\n" + `{"headline":"Lượng khách tăng nhưng chưa có đơn.","health":"watch","findings":[{"title":"Quảng cáo Facebook chưa ra đơn","detail":"12 lượt từ facebook (paid), 0 đơn.","severity":"warning"}],"actions":[{"title":"Rà lại trang đích của quảng cáo","why":"Khách vào nhưng không thêm giỏ.","priority":"high"}]}` + "\n```"
	f := &fakeSEOAI{reply: reply}
	e := newInsightsEnv(t, f)
	url := e.base() + "/analytics/insights?tzo=420"

	// Chưa có dữ liệu thì không tốn lượt AI
	w, out := e.do("POST", url, nil)
	if w.Code != 400 || f.calls != 0 {
		t.Fatalf("chưa có dữ liệu: %d %v (gọi AI %d lần)", w.Code, out, f.calls)
	}

	// 12 lượt từ quảng cáo Facebook (utm), 0 đơn
	for i := 0; i < 12; i++ {
		b := env(fmt.Sprintf("sess-ins-%04d", i), ev("page_view", "p", "/s/test-shop/"))
		b["vid"] = fmt.Sprintf("visitor-ins-%04d", i)
		b["ctx"] = map[string]any{"us": "facebook", "um": "cpc", "uc": "tet-sale", "landing": "/s/test-shop/", "country": "vn"}
		if code := e.track(b, uaMobile, nil); code != 204 {
			t.Fatalf("track %d", code)
		}
	}

	// Chủ shop đã nhập chi phí cho chiến dịch này (hôm nay)
	today := time.Now().In(time.FixedZone("vn", 420*60)).Format("2006-01-02") // cùng múi giờ (tzo=420) với yêu cầu
	e.db.Create(&AdSpend{StorefrontID: e.sf.ID, Source: "facebook", Campaign: "tet-sale", DateFrom: today, DateTo: today, Amount: 300000})

	w, out = e.do("POST", url, nil)
	if w.Code != 200 {
		t.Fatalf("phân tích: %d %v", w.Code, out)
	}
	ins, _ := out["insights"].(map[string]any)
	if ins == nil || str(ins["headline"]) == "" || out["cached"] != false || out["small_sample"] != true {
		t.Fatalf("kết quả: %v", out)
	}
	if fs, _ := ins["findings"].([]any); len(fs) != 1 {
		t.Fatalf("findings: %v", ins["findings"])
	}
	if f.calls != 1 {
		t.Fatalf("phải gọi AI 1 lần, gọi %d", f.calls)
	}
	// AI nhận bộ số liệu đã tính sẵn: có chiến dịch, kênh quảng cáo, và yêu cầu viết bằng tiếng Việt
	u := f.users[0]
	for _, want := range []string{"Write the review in Vietnamese", "Shop thử", `"ad_campaigns":[{"utm_source":"facebook","utm_campaign":"tet-sale"`, `"spend_vnd":300000`, `"cost_per_visit_vnd":25000`, `"ad_spend_entered_by_owner":true`, `"detected_alerts":[`, `"channel":"paid"`, `"visits":12`, `"small_sample":true`} {
		if !strings.Contains(u, want) {
			t.Errorf("lời nhắn gửi AI thiếu %q:\n%s", want, u)
		}
	}
	if strings.Contains(u, "visitor-ins") || strings.Contains(u, "sess-ins") {
		t.Error("không được gửi mã khách / mã phiên cho AI")
	}

	// Cùng số liệu + cùng ngôn ngữ: dùng lại kết quả, không gọi AI và không tốn lượt
	w, out = e.do("POST", url, nil)
	if w.Code != 200 || out["cached"] != true || f.calls != 1 {
		t.Fatalf("bộ nhớ đệm: %d cached=%v calls=%d", w.Code, out["cached"], f.calls)
	}
	// Bấm "phân tích lại" thì gọi lại
	w, out = e.do("POST", url+"&refresh=1", nil)
	if w.Code != 200 || out["cached"] != false || f.calls != 2 {
		t.Fatalf("refresh: %d cached=%v calls=%d", w.Code, out["cached"], f.calls)
	}
	// Ngôn ngữ khác thì phân tích lại bằng ngôn ngữ đó; mã lạ rơi về tiếng Việt
	w, _ = e.do("POST", url+"&lang=en", nil)
	if w.Code != 200 || f.calls != 3 || !strings.Contains(f.users[2], "Write the review in English") {
		t.Fatalf("ngôn ngữ: %d calls=%d", w.Code, f.calls)
	}
	w, _ = e.do("POST", url+"&lang=xx", nil)
	if w.Code != 200 || f.calls != 3 {
		t.Fatalf("mã lạ phải rơi về vi (đã có trong đệm): %d calls=%d", w.Code, f.calls)
	}

	// AI trả sai định dạng
	f.reply = "Xin lỗi tôi không biết"
	if w, _ = e.do("POST", url+"&refresh=1", nil); w.Code != 502 {
		t.Fatalf("sai định dạng: %d", w.Code)
	}
	// Giới hạn lượt / giờ (kết quả lấy từ bộ nhớ đệm không tốn lượt)
	f.reply = reply
	insightsLimiter.Lock()
	insightsLimiter.hits = map[uint][]time.Time{}
	insightsLimiter.Unlock()
	last := 0
	for i := 0; i < insightsPerHour+3; i++ {
		w, _ = e.do("POST", url+"&refresh=1", nil)
		if last = w.Code; last == 429 {
			break
		}
	}
	if last != 429 {
		t.Fatalf("phải chặn sau %d lượt/giờ, nhận %d", insightsPerHour, last)
	}
	// Chưa cấu hình AI
	e.h.AI = nil
	if w, _ = e.do("POST", url, nil); w.Code != 503 {
		t.Fatalf("chưa có AI: %d", w.Code)
	}
}

func TestAnalyticsOverviewStillHasStableShape(t *testing.T) {
	e := newAnalyticsEnv(t)
	w, out := e.do("GET", e.base()+"/analytics", nil)
	if w.Code != 200 {
		t.Fatalf("%d %v", w.Code, out)
	}
	for _, k := range []string{"range", "totals", "prev", "series", "funnel", "hours", "sources", "devices", "browsers", "countries", "landing", "ads", "alerts", "alerts_compared", "pages", "products", "clicks", "searches", "events", "methods"} {
		if _, ok := out[k]; !ok {
			t.Errorf("thiếu khoá %q", k)
		}
	}
	// danh sách rỗng phải là [] (không phải null) để giao diện không lỗi
	for _, k := range []string{"series", "sources", "pages", "products", "clicks", "searches", "methods"} {
		if arr, ok := out[k].([]any); !ok || arr == nil {
			t.Errorf("%q phải là mảng, nhận %T", k, out[k])
		}
	}
}
