package handlers

// Quảng cáo & chiến dịch trong trang Thống kê: chủ shop tự nhập chi phí (hệ thống không kéo được từ Facebook / Google),
// hệ thống ghép với lượt truy cập + đơn hàng của đúng nguồn (utm_source) và chiến dịch (utm_campaign) để ra CPA / ROAS.
//   GET    /storefront/sites/:id/ad-spends          các khoản đã nhập + danh sách nguồn / chiến dịch đã thấy trong 90 ngày qua (để chọn)
//   POST   /storefront/sites/:id/ad-spends          thêm một khoản chi phí
//   PUT    /storefront/sites/:id/ad-spends/:sid     sửa
//   DELETE /storefront/sites/:id/ad-spends/:sid     xoá
//
// Một khoản = số tiền (VND) cho một khoảng ngày [date_from, date_to] của một (nguồn, chiến dịch). Khi xem một khoảng ngày bất kỳ,
// phần chi phí được chia ĐỀU theo ngày rồi lấy phần trùng với khoảng đang xem. Nhiều khoản cùng (nguồn, chiến dịch) thì cộng dồn.
// Ghép theo (utm_source, utm_campaign) không phân biệt hoa thường; chiến dịch trống = quảng cáo không gắn utm_campaign.

import (
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	adDateLayout  = "2006-01-02"
	maxAdSpends   = 2000
	maxAdSpendVND = int64(1_000_000_000_000)
	maxAdSpanDays = 366
	adRowsLimit   = 30
)

// AdSpend là một khoản chi phí quảng cáo do chủ shop nhập.
type AdSpend struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	StorefrontID uint      `gorm:"not null;index:idx_ad_spends_site_dates,priority:1" json:"-"`
	Source       string    `gorm:"size:60;not null" json:"source"`                                              // utm_source, chữ thường
	Campaign     string    `gorm:"size:80" json:"campaign"`                                                     // utm_campaign; "" = không gắn chiến dịch
	DateFrom     string    `gorm:"size:10;not null;index:idx_ad_spends_site_dates,priority:3" json:"date_from"` // YYYY-MM-DD (lịch của chủ shop)
	DateTo       string    `gorm:"size:10;not null;index:idx_ad_spends_site_dates,priority:2" json:"date_to"`
	Amount       int64     `gorm:"not null" json:"amount"` // VND, cho cả khoảng ngày
	Note         string    `gorm:"size:200" json:"note"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func adKey(source, campaign string) string {
	return strings.ToLower(strings.TrimSpace(source)) + "\x00" + strings.ToLower(strings.TrimSpace(campaign))
}

func parseAdDay(s string) (time.Time, bool) {
	t, err := time.Parse(adDateLayout, strings.TrimSpace(s))
	return t, err == nil && t.Year() >= 2020 && t.Year() <= 2100
}

// spendInWindow: phần chi phí của khoản e rơi vào khoảng ngày [from, to] (cả hai đầu đều tính), chia đều theo ngày.
func spendInWindow(e AdSpend, from, to string) int64 {
	ef, ok1 := parseAdDay(e.DateFrom)
	et, ok2 := parseAdDay(e.DateTo)
	wf, ok3 := parseAdDay(from)
	wt, ok4 := parseAdDay(to)
	if !ok1 || !ok2 || !ok3 || !ok4 || et.Before(ef) {
		return 0
	}
	lo, hi := ef, et
	if wf.After(lo) {
		lo = wf
	}
	if wt.Before(hi) {
		hi = wt
	}
	if hi.Before(lo) {
		return 0
	}
	total := int64(et.Sub(ef)/(24*time.Hour)) + 1
	overlap := int64(hi.Sub(lo)/(24*time.Hour)) + 1
	return (e.Amount*overlap + total/2) / total
}

// ----------------------------------------------------------------- Bảng quảng cáo trong báo cáo

type adRow struct {
	Source         string  `json:"source"`
	Campaign       string  `json:"campaign"`
	Medium         string  `json:"medium"`
	Sessions       int64   `json:"sessions"`
	Carts          int64   `json:"carts"` // lượt đã thêm vào giỏ
	Orders         int64   `json:"orders"`
	Revenue        int64   `json:"revenue"`
	Spend          int64   `json:"spend"`
	ConversionRate float64 `json:"conversion_rate"`
	CPA            int64   `json:"cpa"`            // chi phí / đơn (0 = chưa có đơn hoặc chưa nhập chi phí)
	CostPerVisit   int64   `json:"cost_per_visit"` // chi phí / lượt truy cập
	ROAS           float64 `json:"roas"`           // doanh thu / chi phí (0 = chưa nhập chi phí)
	HasSpend       bool    `json:"has_spend"`
}

type adsReport struct {
	Rows      []adRow `json:"rows"`
	Spend     int64   `json:"spend"`      // tổng chi phí đã nhập trong kỳ
	PrevSpend int64   `json:"prev_spend"` // ... và ở kỳ liền trước
	Revenue   int64   `json:"revenue"`    // doanh thu / đơn của các dòng ĐÃ nhập chi phí
	Orders    int64   `json:"orders"`
	ROAS      float64 `json:"roas"`
	CPA       int64   `json:"cpa"`
	HasSpend  bool    `json:"has_spend"`
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }

func (r *adRow) finish() {
	r.ConversionRate = ratio(r.Orders, r.Sessions)
	if r.Orders > 0 && r.Spend > 0 {
		r.CPA = r.Spend / r.Orders
	}
	if r.Sessions > 0 && r.Spend > 0 {
		r.CostPerVisit = r.Spend / r.Sessions
	}
	if r.Spend > 0 {
		r.ROAS = round2(float64(r.Revenue) / float64(r.Spend))
	}
}

func adName(source, campaign string) string {
	if campaign == "" {
		return source
	}
	return source + " · " + campaign
}

// adsReport ghép lượt truy cập / đơn hàng với chi phí đã nhập. Chỉ liệt kê nguồn có gắn chiến dịch, kênh trả phí hoặc đã nhập chi phí.
func (h *StorefrontHandler) adsReport(siteID uint, rg analyticsRange, revBySID, ordersBySID map[string]int64) adsReport {
	loc := time.FixedZone("u", rg.Tzo*60)
	day := func(t time.Time) string { return t.In(loc).Format(adDateLayout) }
	from, to := day(rg.From), day(rg.To.Add(-time.Second))
	pFrom, pTo := day(rg.Prev), day(rg.PrevTo.Add(-time.Second))

	var spends []AdSpend
	h.DB.Where("storefront_id = ? AND date_to >= ? AND date_from <= ?", siteID, pFrom, to).Find(&spends)
	spendBy := map[string]int64{}
	label := map[string][2]string{}
	var prevSpend int64
	sources := []string{}
	seenSrc := map[string]bool{}
	for _, e := range spends {
		prevSpend += spendInWindow(e, pFrom, pTo)
		if s := spendInWindow(e, from, to); s > 0 {
			k := adKey(e.Source, e.Campaign)
			spendBy[k] += s
			label[k] = [2]string{e.Source, e.Campaign}
			if src := strings.ToLower(e.Source); !seenSrc[src] {
				seenSrc[src] = true
				sources = append(sources, src)
			}
		}
	}
	if len(sources) == 0 {
		sources = []string{""} // IN () rỗng không hợp lệ ở một số trường hợp: dùng giá trị không khớp nguồn nào
	}

	type grp struct {
		Source      string
		CampaignKey string
		Campaign    string
		Medium      string
		Sessions    int64
		Carts       int64
		Sids        string
	}
	var groups []grp
	h.DB.Raw(`SELECT COALESCE(LOWER(source), '') AS source, COALESCE(LOWER(campaign), '') AS campaign_key, COALESCE(MAX(campaign COLLATE "C"), '') AS campaign,
  COALESCE(MAX(medium), '') AS medium, COUNT(*) AS sessions, COUNT(*) FILTER (WHERE stage >= ?) AS carts,
  COALESCE(string_agg(CASE WHEN orders > 0 THEN sid END, ','), '') AS sids
FROM store_sessions
WHERE storefront_id = ? AND started_at >= ? AND started_at < ?
  AND (COALESCE(campaign, '') <> '' OR medium = 'paid' OR LOWER(source) IN ?)
GROUP BY 1, 2 ORDER BY sessions DESC LIMIT 200`, stageAddToCart, siteID, rg.From, rg.To, sources).Scan(&groups)

	rows := map[string]*adRow{}
	for _, g := range groups {
		k := g.Source + "\x00" + g.CampaignKey
		r := &adRow{Source: oneLine(g.Source, 60), Campaign: oneLine(g.Campaign, 80), Medium: g.Medium, Sessions: g.Sessions, Carts: g.Carts}
		for _, sid := range strings.Split(g.Sids, ",") {
			if n, ok := ordersBySID[sid]; ok && sid != "" {
				r.Orders += n
				r.Revenue += revBySID[sid]
			}
		}
		rows[k] = r
	}
	for k, s := range spendBy { // có chi phí mà chưa có lượt truy cập nào vẫn phải hiện (dấu hiệu gắn utm sai)
		r := rows[k]
		if r == nil {
			lb := label[k]
			r = &adRow{Source: oneLine(strings.ToLower(lb[0]), 60), Campaign: oneLine(lb[1], 80)}
			rows[k] = r
		}
		r.Spend, r.HasSpend = s, true
	}

	rep := adsReport{Rows: make([]adRow, 0, len(rows)), PrevSpend: prevSpend}
	for _, r := range rows {
		r.finish()
		rep.Rows = append(rep.Rows, *r)
		if r.HasSpend {
			rep.Spend += r.Spend
			rep.Revenue += r.Revenue
			rep.Orders += r.Orders
		}
	}
	sort.Slice(rep.Rows, func(i, j int) bool {
		a, b := rep.Rows[i], rep.Rows[j]
		if a.Spend != b.Spend {
			return a.Spend > b.Spend
		}
		if a.Sessions != b.Sessions {
			return a.Sessions > b.Sessions
		}
		return adName(a.Source, a.Campaign) < adName(b.Source, b.Campaign)
	})
	if len(rep.Rows) > adRowsLimit {
		rep.Rows = rep.Rows[:adRowsLimit]
	}
	rep.HasSpend = rep.Spend > 0 || prevSpend > 0
	if rep.Spend > 0 {
		rep.ROAS = round2(float64(rep.Revenue) / float64(rep.Spend))
		if rep.Orders > 0 {
			rep.CPA = rep.Spend / rep.Orders
		}
	}
	return rep
}

// ----------------------------------------------------------------- Nhập / sửa / xoá chi phí

type adSpendReq struct {
	Source   string `json:"source"`
	Campaign string `json:"campaign"`
	DateFrom string `json:"date_from"`
	DateTo   string `json:"date_to"`
	Amount   int64  `json:"amount"`
	Note     string `json:"note"`
}

// cleanAdSpend kiểm tra và làm sạch dữ liệu nhập; trả về mã lỗi ("" = hợp lệ) để adSpendBadRequest viết thông báo.
func cleanAdSpend(req adSpendReq) (AdSpend, string) {
	var e AdSpend
	e.Source = strings.ToLower(oneLine(req.Source, 60))
	e.Campaign = oneLine(req.Campaign, 80)
	e.Note = oneLine(req.Note, 200)
	if e.Source == "" {
		return e, "source"
	}
	f, ok1 := parseAdDay(req.DateFrom)
	t, ok2 := parseAdDay(req.DateTo)
	if !ok1 || !ok2 {
		return e, "date"
	}
	if t.Before(f) {
		return e, "order"
	}
	if int(t.Sub(f)/(24*time.Hour))+1 > maxAdSpanDays {
		return e, "span"
	}
	e.DateFrom, e.DateTo = f.Format(adDateLayout), t.Format(adDateLayout)
	if req.Amount <= 0 {
		return e, "amount"
	}
	if req.Amount > maxAdSpendVND {
		return e, "big"
	}
	e.Amount = req.Amount
	return e, ""
}

// adSpendBadRequest trả lỗi 400 cho mã lỗi của cleanAdSpend (mỗi câu viết nguyên văn để nằm trong danh mục dịch giao diện).
func adSpendBadRequest(c *gin.Context, code string) {
	switch code {
	case "source":
		c.JSON(http.StatusBadRequest, gin.H{"error": "Hãy nhập nguồn quảng cáo (utm_source), ví dụ facebook."})
	case "date":
		c.JSON(http.StatusBadRequest, gin.H{"error": "Ngày không hợp lệ."})
	case "order":
		c.JSON(http.StatusBadRequest, gin.H{"error": "Ngày kết thúc phải sau hoặc trùng ngày bắt đầu."})
	case "span":
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("Một khoản chi phí tối đa %d ngày. Hãy chia thành nhiều khoản.", maxAdSpanDays)})
	case "amount":
		c.JSON(http.StatusBadRequest, gin.H{"error": "Số tiền phải lớn hơn 0."})
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "Số tiền quá lớn."})
	}
}

// ListAdSpends GET /api/v1/storefront/sites/:id/ad-spends
func (h *StorefrontHandler) ListAdSpends(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	spends := []AdSpend{}
	h.DB.Where("storefront_id = ?", sf.ID).Order("date_to DESC, id DESC").Limit(500).Find(&spends)
	type known struct {
		Source   string `json:"source"`
		Campaign string `json:"campaign"`
		Medium   string `json:"medium"`
		Sessions int64  `json:"sessions"`
	}
	ks := []known{}
	h.DB.Raw(`SELECT COALESCE(LOWER(source), '') AS source, COALESCE(MAX(campaign COLLATE "C"), '') AS campaign, COALESCE(MAX(medium), '') AS medium, COUNT(*) AS sessions
FROM store_sessions WHERE storefront_id = ? AND started_at >= ? AND (COALESCE(campaign, '') <> '' OR medium = 'paid')
GROUP BY LOWER(source), LOWER(campaign) ORDER BY sessions DESC LIMIT 40`, sf.ID, time.Now().AddDate(0, 0, -90)).Scan(&ks)
	for i := range ks {
		ks[i].Source, ks[i].Campaign = oneLine(ks[i].Source, 60), oneLine(ks[i].Campaign, 80)
	}
	c.JSON(http.StatusOK, gin.H{"spends": spends, "known": ks})
}

// CreateAdSpend POST /api/v1/storefront/sites/:id/ad-spends
func (h *StorefrontHandler) CreateAdSpend(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	var req adSpendReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	e, msg := cleanAdSpend(req)
	if msg != "" {
		adSpendBadRequest(c, msg)
		return
	}
	var n int64
	h.DB.Model(&AdSpend{}).Where("storefront_id = ?", sf.ID).Count(&n)
	if n >= maxAdSpends {
		c.JSON(http.StatusForbidden, gin.H{"error": fmt.Sprintf("Đã đạt tối đa %d khoản chi phí. Hãy xoá bớt khoản cũ.", maxAdSpends), "code": "limit_reached"})
		return
	}
	e.StorefrontID = sf.ID
	if err := h.DB.Create(&e).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Không lưu được khoản chi phí."})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"spend": e})
}

func (h *StorefrontHandler) loadAdSpend(c *gin.Context, siteID uint) (AdSpend, bool) {
	var e AdSpend
	id, err := strconv.Atoi(c.Param("sid"))
	if err != nil || id <= 0 || h.DB.Where("id = ? AND storefront_id = ?", id, siteID).Limit(1).Find(&e).RowsAffected == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Không tìm thấy khoản chi phí."})
		return e, false
	}
	return e, true
}

// UpdateAdSpend PUT /api/v1/storefront/sites/:id/ad-spends/:sid
func (h *StorefrontHandler) UpdateAdSpend(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	cur, ok := h.loadAdSpend(c, sf.ID)
	if !ok {
		return
	}
	var req adSpendReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	e, msg := cleanAdSpend(req)
	if msg != "" {
		adSpendBadRequest(c, msg)
		return
	}
	cur.Source, cur.Campaign, cur.DateFrom, cur.DateTo, cur.Amount, cur.Note = e.Source, e.Campaign, e.DateFrom, e.DateTo, e.Amount, e.Note
	if err := h.DB.Save(&cur).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Không lưu được khoản chi phí."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"spend": cur})
}

// DeleteAdSpend DELETE /api/v1/storefront/sites/:id/ad-spends/:sid
func (h *StorefrontHandler) DeleteAdSpend(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	cur, ok := h.loadAdSpend(c, sf.ID)
	if !ok {
		return
	}
	h.DB.Delete(&cur)
	c.JSON(http.StatusOK, gin.H{"message": "Đã xoá khoản chi phí."})
}
