package handlers

// Tạo và xoá chiến dịch ngay trong PagePilot (xem docs/ads-manager.md).
//   GET  /ads/accounts/:id/create-options   Trang + pixel (Facebook), danh tính + pixel (TikTok)
//   GET  /ads/accounts/:id/locations?q=     tìm khu vực hiển thị
//   GET  /ads/accounts/:id/posts?page_id=   bài đã đăng, để quảng cáo bài có sẵn (Facebook, TikTok)
//   POST /ads/accounts/:id/video            tải video lên thư viện quảng cáo (TikTok)
//   POST /ads/accounts/:id/create           tạo chiến dịch, LUÔN ở trạng thái tắt
//   POST /ads/accounts/:id/delete           xoá chiến dịch / nhóm quảng cáo, không khôi phục được

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"fb-multipage-crm/internal/models"
	"fb-multipage-crm/internal/security"

	"github.com/gin-gonic/gin"
)

const (
	adsCreateBody    = 8 << 20
	adsCreateTimeout = 3 * time.Minute
	adsMaxPlaces     = 25
)

type adsNamed struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type adsPlace struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"` // country | region | city | place (Google chỉ cần id)
}

type adsPost struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Image   string `json:"image"`
	Created string `json:"created"`
}

// adsDraft: mọi thứ khách chọn khi tạo một chiến dịch gồm một nhóm và một quảng cáo.
type adsDraft struct {
	Goal    string     `json:"goal"` // Facebook: messages | traffic | sales | post; Google: clicks | conversions; TikTok: traffic | sales
	Name    string     `json:"name"`
	Budget  float64    `json:"budget"`   // mỗi ngày, đơn vị chính của tài khoản
	EndDate string     `json:"end_date"` // YYYY-MM-DD theo giờ tài khoản; "" = chạy tới khi tắt
	Places  []adsPlace `json:"places"`
	URL     string     `json:"url"`

	// Facebook
	PageID   string `json:"page_id"`
	PostID   string `json:"post_id"`
	PixelID  string `json:"pixel_id"`
	Text     string `json:"text"`
	Headline string `json:"headline"`
	CTA      string `json:"cta"`
	Image    []byte `json:"image"` // JPEG / PNG, base64 trong JSON
	AgeMin   int    `json:"age_min"`
	AgeMax   int    `json:"age_max"`
	Gender   string `json:"gender"` // "" | male | female

	// TikTok: dùng chung PixelID, Text, CTA, tuổi, giới tính với Facebook; Image là ảnh bìa của video; PostID là video đã đăng
	Identity string `json:"identity"` // "TT_USER|<id>|<business center id>", lấy từ create-options
	VideoID  string `json:"video_id"` // video vừa tải lên thư viện quảng cáo

	// Google (quảng cáo tìm kiếm)
	Headlines    []string `json:"headlines"`
	Descriptions []string `json:"descriptions"`
	Keywords     []string `json:"keywords"`
	Match        string   `json:"match"` // BROAD | PHRASE | EXACT
}

var (
	adsPostIDRe  = regexp.MustCompile(`^([0-9]{1,25})_[0-9]{1,25}$`)
	adsCountryRe = regexp.MustCompile(`^[A-Z]{2}$`)
	adsCTAs      = map[string]bool{"LEARN_MORE": true, "SHOP_NOW": true, "ORDER_NOW": true, "SIGN_UP": true, "CONTACT_US": true}
)

func adsInvalid(msg string) error { return &adsError{Msg: msg, Code: "invalid"} }

func adsCleanLines(in []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, s := range in {
		s = strings.Join(strings.Fields(s), " ")
		if k := strings.ToLower(s); s != "" && !seen[k] {
			seen[k] = true
			out = append(out, s)
		}
	}
	return out
}

func adsTooLong(list []string, n int) bool {
	for _, s := range list {
		if utf8.RuneCountInString(s) > n {
			return true
		}
	}
	return false
}

// clean chuẩn hoá và kiểm tra trước khi gọi nền tảng, để lỗi thường gặp có thông báo tiếng Việt rõ ràng.
func (d *adsDraft) clean(a models.AdAccount, now time.Time) error {
	d.Name = cutRunes(strings.Join(strings.Fields(d.Name), " "), 200)
	d.Text, d.URL = strings.TrimSpace(d.Text), strings.TrimSpace(d.URL)
	d.Headline = strings.Join(strings.Fields(d.Headline), " ")
	if d.Name == "" {
		return adsInvalid("Hãy đặt tên chiến dịch.")
	}
	d.Budget = adsRound(d.Budget, a.Currency)
	if !(d.Budget > 0) || d.Budget > adsMaxBudget {
		return adsInvalid("Ngân sách không hợp lệ.")
	}
	if d.EndDate != "" {
		end, ok := parseAdDay(d.EndDate)
		if !ok || end.Format(adDateLayout) < now.In(adsZone(a)).Format(adDateLayout) {
			return adsInvalid("Ngày kết thúc phải từ hôm nay trở đi.")
		}
	}
	if len(d.Places) == 0 || len(d.Places) > adsMaxPlaces {
		return adsInvalid("Hãy chọn từ 1 đến 25 khu vực hiển thị.")
	}
	for _, p := range d.Places {
		country := a.Platform == models.AdPlatformMeta && p.Type == "country"
		if (country && !adsCountryRe.MatchString(p.ID)) || (!country && !adsIDRe.MatchString(p.ID)) ||
			(a.Platform == models.AdPlatformMeta && !country && p.Type != "region" && p.Type != "city") {
			return adsInvalid("Khu vực hiển thị không hợp lệ. Hãy chọn lại từ danh sách.")
		}
	}
	needURL := a.Platform == models.AdPlatformGoogle || d.Goal == "traffic" || d.Goal == "sales"
	if needURL {
		u, err := url.Parse(d.URL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || !strings.Contains(u.Hostname(), ".") || len(d.URL) > 2000 {
			return adsInvalid("Đường dẫn trang đích phải bắt đầu bằng https://")
		}
	}
	if a.Platform == models.AdPlatformGoogle {
		return d.cleanGoogle()
	}
	if a.Platform == models.AdPlatformTikTok {
		return d.cleanTikTok()
	}
	return d.cleanMeta()
}

func (d *adsDraft) cleanMeta() error {
	if !adsIDRe.MatchString(d.PageID) {
		return adsInvalid("Hãy chọn Trang Facebook để chạy quảng cáo.")
	}
	if d.AgeMin < 18 || d.AgeMax > 65 || d.AgeMin > d.AgeMax || (d.Gender != "" && d.Gender != "male" && d.Gender != "female") {
		return adsInvalid("Độ tuổi phải trong khoảng 18 đến 65.")
	}
	switch d.Goal {
	case "post":
		if m := adsPostIDRe.FindStringSubmatch(d.PostID); m == nil || m[1] != d.PageID {
			return adsInvalid("Hãy chọn bài viết của Trang để quảng cáo.")
		}
		return nil
	case "sales":
		if !adsIDRe.MatchString(d.PixelID) {
			return adsInvalid("Quảng cáo bán hàng cần pixel. Hãy chọn pixel đã gắn trên website.")
		}
	case "messages", "traffic":
	default:
		return adsInvalid("Hãy chọn mục tiêu quảng cáo.")
	}
	if d.Goal != "messages" && !adsCTAs[d.CTA] {
		return adsInvalid("Nút kêu gọi không hợp lệ.")
	}
	if d.Text == "" || utf8.RuneCountInString(d.Text) > 5000 {
		return adsInvalid("Hãy viết nội dung quảng cáo, tối đa 5.000 ký tự.")
	}
	if utf8.RuneCountInString(d.Headline) > 255 {
		return adsInvalid("Tiêu đề quá dài.")
	}
	if ct := http.DetectContentType(d.Image); ct != "image/jpeg" && ct != "image/png" {
		return adsInvalid("Hãy chọn ảnh quảng cáo dạng JPG hoặc PNG.")
	}
	return nil
}

func (d *adsDraft) cleanGoogle() error {
	if d.Goal != "clicks" && d.Goal != "conversions" {
		return adsInvalid("Hãy chọn mục tiêu quảng cáo.")
	}
	d.Headlines, d.Descriptions, d.Keywords = adsCleanLines(d.Headlines), adsCleanLines(d.Descriptions), adsCleanLines(d.Keywords)
	switch {
	case len(d.Headlines) < 3 || len(d.Headlines) > 15 || adsTooLong(d.Headlines, 30):
		return adsInvalid("Cần 3 đến 15 tiêu đề khác nhau, mỗi tiêu đề tối đa 30 ký tự.")
	case len(d.Descriptions) < 2 || len(d.Descriptions) > 4 || adsTooLong(d.Descriptions, 90):
		return adsInvalid("Cần 2 đến 4 dòng mô tả khác nhau, mỗi dòng tối đa 90 ký tự.")
	case len(d.Keywords) < 1 || len(d.Keywords) > 100 || adsTooLong(d.Keywords, 80):
		return adsInvalid("Cần 1 đến 100 từ khoá, mỗi từ khoá tối đa 80 ký tự.")
	case d.Match != "BROAD" && d.Match != "PHRASE" && d.Match != "EXACT":
		return adsInvalid("Kiểu khớp từ khoá không hợp lệ.")
	}
	return nil
}

// adsZone: múi giờ của tài khoản quảng cáo; không rõ thì giờ Việt Nam
func adsZone(a models.AdAccount) *time.Location {
	if a.Timezone != "" {
		if loc, err := time.LoadLocation(a.Timezone); err == nil {
			return loc
		}
	}
	return time.FixedZone("ICT", 7*3600)
}

func (h *AdsHandler) CreateOptions(c *gin.Context) {
	a, p, cred, ok := h.load(c)
	if !ok {
		return
	}
	pages, pixels, identities := []adsNamed{}, []adsNamed{}, []tiktokIdentity{}
	if t, isTikTok := p.(*tiktokAds); isTikTok {
		list, err := t.identities(c.Request.Context(), a, cred)
		if err != nil {
			h.fail(c, err)
			return
		}
		identities = append(identities, list...)
		if list, err := t.pixels(c.Request.Context(), a, cred); err == nil && list != nil {
			pixels = list
		}
	}
	if m, isMeta := p.(*metaAds); isMeta {
		found, err := m.pages(c.Request.Context(), cred)
		seen := map[string]bool{}
		for _, v := range found {
			seen[v.ID] = true
			pages = append(pages, v)
		}
		// Token quảng cáo có thể thiếu quyền liệt kê Trang: thêm các Trang đã nối ở phần Kết nối Fanpage
		var mine []models.FacebookPage
		h.DB.Where("workspace_id = ?", a.WorkspaceID).Order("name").Find(&mine)
		for _, v := range mine {
			if !seen[v.PageID] && adsIDRe.MatchString(v.PageID) {
				pages = append(pages, adsNamed{v.PageID, v.Name})
			}
		}
		if err != nil && len(pages) == 0 {
			h.fail(c, err)
			return
		}
		if list, err := m.pixels(c.Request.Context(), a, cred); err == nil && list != nil {
			pixels = list
		}
	}
	c.JSON(http.StatusOK, gin.H{"pages": pages, "pixels": pixels, "identities": identities})
}

func (h *AdsHandler) Locations(c *gin.Context) {
	a, p, cred, ok := h.load(c)
	if !ok {
		return
	}
	q := cutRunes(strings.TrimSpace(c.Query("q")), 80)
	if q == "" {
		c.JSON(http.StatusOK, gin.H{"places": []adsPlace{}})
		return
	}
	list, err := p.places(c.Request.Context(), a, cred, q)
	if err != nil {
		h.fail(c, err)
		return
	}
	if list == nil {
		list = []adsPlace{}
	}
	c.JSON(http.StatusOK, gin.H{"places": list})
}

func (h *AdsHandler) Posts(c *gin.Context) {
	a, p, cred, ok := h.load(c)
	if !ok {
		return
	}
	pageID := c.Query("page_id")
	if t, isTikTok := p.(*tiktokAds); isTikTok && tiktokIdentityRe.MatchString(pageID) {
		list, err := t.posts(c.Request.Context(), a, cred, pageID)
		if err != nil {
			h.fail(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"posts": list})
		return
	}
	m, isMeta := p.(*metaAds)
	if !isMeta || !adsIDRe.MatchString(pageID) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	// Ưu tiên token của Trang đã nối trong PagePilot; không có thì xin token Trang bằng token quảng cáo
	token := ""
	var pg models.FacebookPage
	if h.DB.Where("workspace_id = ? AND page_id = ?", a.WorkspaceID, pageID).Limit(1).Find(&pg).RowsAffected > 0 {
		token, _ = security.DecryptSecret(pg.EncryptedPageToken, h.Cfg.JWTSecret)
	}
	list, err := m.posts(c.Request.Context(), cred, token, pageID)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"posts": list})
}

func (h *AdsHandler) Create(c *gin.Context) {
	a, p, cred, ok := h.load(c)
	if !ok {
		return
	}
	var d adsDraft
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, adsCreateBody)
	if err := c.ShouldBindJSON(&d); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ hoặc ảnh quá lớn."})
		return
	}
	if err := d.clean(a, h.now()); err != nil {
		h.fail(c, err)
		return
	}
	if !allowImport(uint(wsID(c))) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "Bạn thao tác quá nhanh, vui lòng thử lại sau ít phút."})
		return
	}
	// Khách đóng trang giữa chừng thì vẫn làm cho xong, tránh để lại chiến dịch dở dang
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), adsCreateTimeout)
	defer cancel()
	id, err := p.create(ctx, a, cred, d)
	e := AdEntity{ID: id, Name: d.Name, State: "paused", Budget: &d.Budget, BudgetKind: "daily"}
	h.finish(c, a, e, "create", "", strconv.FormatFloat(d.Budget, 'f', -1, 64), err)
}

func (h *AdsHandler) Delete(c *gin.Context) {
	a, p, cred, req, e, ok := h.target(c)
	if !ok {
		return
	}
	if e.State == "archived" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Chiến dịch này đã được xoá hoặc lưu trữ rồi."})
		return
	}
	err := p.remove(c.Request.Context(), a, cred, req.Kind, e.ID)
	if err == nil {
		e.Active, e.State = false, "archived"
	}
	h.finish(c, a, e, "delete", "", "", err)
}
