package handlers

// Tự động đăng từ kênh nguồn (xem docs/auto-post.md).
// Khách gắn một KÊNH NGUỒN (TikTok / YouTube / Fanpage đã thêm ở mục Phân tích đối thủ) vào một hoặc nhiều Fanpage của mình bằng một "luật":
// hệ thống tự quét video mới → tự tải → AI viết lại chú thích → tự lên lịch & đăng (bộ lập lịch có sẵn của PostHandler), có giới hạn số bài mỗi ngày,
// khung giờ, khoảng cách giữa hai bài, không đăng trùng, tự tạm dừng khi lỗi liên tiếp và nút tạm dừng khẩn cấp.
// File này: bộ xử lý + API quản lý luật. Vòng chạy nền ở autopost_worker.go, tải video + chú thích ở autopost_media.go.

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // múi giờ có sẵn trong chương trình (ảnh Docker alpine tối giản không có tzdata đầy đủ trên mọi môi trường)

	"fb-multipage-crm/internal/config"
	"fb-multipage-crm/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	autoMaxRulesPerWS = 10
	autoDefaultTZ     = "Asia/Ho_Chi_Minh"
)

var autoTimezones = []string{
	"Asia/Ho_Chi_Minh", "Asia/Bangkok", "Asia/Singapore", "Asia/Tokyo", "Europe/London",
	"America/New_York", "America/Chicago", "America/Denver", "America/Los_Angeles", "UTC",
}

var autopostWake = newWaker() // có luật mới / vừa bật / bấm "Chạy ngay"

type AutoPostHandler struct {
	DB   *gorm.DB
	Cfg  *config.Config
	Post *PostHandler
	AI   *AIHandler
	Comp *CompetitorHandler

	// Các điểm thay thế được trong test (mặc định dùng bản thật)
	syncFn     func(comp *models.CompetitorPage) string
	downloadFn func(ctx context.Context, platform, sourceURL, dir, base string) (string, error)
	captionFn  func(rule models.AutoPostRule, item models.AutoPostItem, src models.CompetitorPost) (string, string)
	now        func() time.Time
	jitter     func() int
	lookahead  time.Duration
	dl         *http.Client // client tải video (test thay bằng client thường để gọi máy chủ thử ở 127.0.0.1)
}

func NewAutoPostHandler(db *gorm.DB, cfg *config.Config, post *PostHandler, ai *AIHandler, comp *CompetitorHandler) *AutoPostHandler {
	h := &AutoPostHandler{DB: db, Cfg: cfg, Post: post, AI: ai, Comp: comp}
	h.init()
	go h.loop()
	return h
}

// init: tạo bảng + gán các hàm mặc định (test gọi hàm này rồi tự thay hàm cần giả)
func (h *AutoPostHandler) init() {
	_ = h.DB.AutoMigrate(&models.AutoPostRule{}, &models.AutoPostItem{})
	h.syncFn = h.syncSource
	h.downloadFn = h.downloadVideo
	h.captionFn = h.makeCaption
	h.now = time.Now
	h.lookahead = time.Hour
	h.jitter = func() int { return int(time.Now().UnixNano() % 600) }
}

// ---------------------------------------------------------------- Yêu cầu / trả về

type autoRuleReq struct {
	Name           string   `json:"name"`
	SourceID       uint     `json:"source_id"`
	PageIDs        []string `json:"page_ids"`
	IsActive       *bool    `json:"is_active"`
	CaptionMode    string   `json:"caption_mode"`
	CaptionStyle   *string  `json:"caption_style"`
	AppendText     *string  `json:"append_text"`
	CreditSource   *bool    `json:"credit_source"`
	DailyLimit     *int     `json:"daily_limit"`
	WindowStart    *int     `json:"window_start"`
	WindowEnd      *int     `json:"window_end"`
	MinGapMin      *int     `json:"min_gap_min"`
	CheckEveryMin  *int     `json:"check_every_min"`
	Timezone       string   `json:"timezone"`
	MinViews       *int     `json:"min_views"`
	BackfillLatest *int     `json:"backfill_latest"`
}

type autoRuleOut struct {
	models.AutoPostRule
	Source    *models.CompetitorPage `json:"source"`
	PageNames []string               `json:"page_names"`
	Today     int64                  `json:"today"` // số bài đã lên lịch / đăng trong hôm nay (theo múi giờ của luật)
	Queued    int64                  `json:"queued"`
	Scheduled int64                  `json:"scheduled"`
	Published int64                  `json:"published"`
	Failed    int64                  `json:"failed"`
}

func rulePageIDs(r *models.AutoPostRule) []string {
	var ids []string
	_ = json.Unmarshal([]byte(r.PageIDsJSON), &ids)
	if ids == nil {
		ids = []string{}
	}
	return ids
}

func loadTZ(name string) *time.Location {
	if loc, err := time.LoadLocation(name); err == nil && name != "" {
		return loc
	}
	if loc, err := time.LoadLocation(autoDefaultTZ); err == nil {
		return loc
	}
	return time.UTC
}

func validTimezone(name string) bool {
	for _, z := range autoTimezones {
		if z == name {
			return true
		}
	}
	return false
}

func intIn(v, min, max int) bool { return v >= min && v <= max }

// applyRuleReq áp yêu cầu lên luật (tạo mới: có giá trị mặc định; sửa: chỉ đổi trường được gửi). Trả lỗi dễ hiểu hoặc "".
func (h *AutoPostHandler) applyRuleReq(rule *models.AutoPostRule, req autoRuleReq, ws uint, isCreate bool) string {
	if isCreate {
		rule.WorkspaceID = ws
		rule.IsActive = true
		rule.CaptionMode = "ai"
		rule.CreditSource = true
		rule.DailyLimit = 3
		rule.WindowStart = 8
		rule.WindowEnd = 22
		rule.MinGapMin = 120
		rule.CheckEveryMin = 30
		rule.Timezone = autoDefaultTZ
	}
	// Kênh nguồn
	if isCreate || req.SourceID != 0 {
		if req.SourceID == 0 {
			return "Vui lòng chọn kênh nguồn."
		}
		var comp models.CompetitorPage
		if h.DB.Where("id = ? AND workspace_id = ?", req.SourceID, ws).First(&comp).Error != nil {
			return "Không tìm thấy kênh nguồn."
		}
		rule.SourceID = comp.ID
		if isCreate && strings.TrimSpace(req.Name) == "" {
			rule.Name = cutRunes(comp.Name, 120)
		}
	}
	if n := oneLine(req.Name, 120); n != "" {
		rule.Name = n
	}
	// Fanpage đăng: phải là Fanpage đang kết nối của chính khách này
	if isCreate || req.PageIDs != nil {
		seen := map[string]bool{}
		var want []string
		for _, id := range req.PageIDs {
			id = strings.TrimSpace(id)
			if id != "" && !seen[id] {
				seen[id] = true
				want = append(want, id)
			}
		}
		if len(want) == 0 {
			return "Vui lòng chọn ít nhất 1 Fanpage để đăng."
		}
		if len(want) > 10 {
			return "Mỗi luật đăng tối đa 10 Fanpage."
		}
		var pages []models.FacebookPage
		h.DB.Where("page_id IN ? AND workspace_id = ? AND is_connected = ?", want, ws, true).Find(&pages)
		if len(pages) != len(want) {
			return "Có Fanpage không hợp lệ hoặc đã ngắt kết nối."
		}
		b, _ := json.Marshal(want) // giữ đúng thứ tự khách chọn
		rule.PageIDsJSON = string(b)
	}
	if req.IsActive != nil {
		rule.IsActive = *req.IsActive
	}
	if m := strings.TrimSpace(req.CaptionMode); m != "" {
		if m != "ai" && m != "original" {
			return "Kiểu chú thích không hợp lệ."
		}
		rule.CaptionMode = m
	}
	if req.CaptionStyle != nil {
		rule.CaptionStyle = cutRunes(strings.TrimSpace(*req.CaptionStyle), 1000)
	}
	if req.AppendText != nil {
		rule.AppendText = cutRunes(strings.TrimSpace(*req.AppendText), 1000)
	}
	if req.CreditSource != nil {
		rule.CreditSource = *req.CreditSource
	}
	if req.DailyLimit != nil {
		if !intIn(*req.DailyLimit, 1, 20) {
			return "Số bài mỗi ngày phải từ 1 đến 20."
		}
		rule.DailyLimit = *req.DailyLimit
	}
	if req.WindowStart != nil {
		rule.WindowStart = *req.WindowStart
	}
	if req.WindowEnd != nil {
		rule.WindowEnd = *req.WindowEnd
	}
	if !intIn(rule.WindowStart, 0, 23) || !intIn(rule.WindowEnd, 1, 24) || rule.WindowEnd <= rule.WindowStart {
		return "Khung giờ đăng không hợp lệ (giờ kết thúc phải sau giờ bắt đầu)."
	}
	if req.MinGapMin != nil {
		if !intIn(*req.MinGapMin, 10, 1440) {
			return "Khoảng cách giữa hai bài phải từ 10 phút đến 24 giờ."
		}
		rule.MinGapMin = *req.MinGapMin
	}
	if req.CheckEveryMin != nil {
		if !intIn(*req.CheckEveryMin, 15, 1440) {
			return "Chu kỳ quét kênh phải từ 15 phút đến 24 giờ."
		}
		rule.CheckEveryMin = *req.CheckEveryMin
	}
	if tz := strings.TrimSpace(req.Timezone); tz != "" {
		if !validTimezone(tz) {
			return "Múi giờ không hợp lệ."
		}
		rule.Timezone = tz
	}
	if req.MinViews != nil {
		if !intIn(*req.MinViews, 0, 1_000_000_000) {
			return "Số lượt xem tối thiểu không hợp lệ."
		}
		rule.MinViews = *req.MinViews
	}
	if isCreate {
		now := h.now()
		rule.StartFrom = now
		rule.NextCheckAt = now
		if req.BackfillLatest != nil {
			if !intIn(*req.BackfillLatest, 0, 10) {
				return "Số video có sẵn muốn đăng ngay phải từ 0 đến 10."
			}
			rule.BackfillLeft = *req.BackfillLatest
		}
	}
	return ""
}

// ---------------------------------------------------------------- API

func (h *AutoPostHandler) ruleOut(r models.AutoPostRule, sources map[uint]*models.CompetitorPage, pageNames map[string]string) autoRuleOut {
	r.PageIDs = rulePageIDs(&r)
	out := autoRuleOut{AutoPostRule: r, Source: sources[r.SourceID], PageNames: []string{}}
	for _, id := range r.PageIDs {
		if n := pageNames[id]; n != "" {
			out.PageNames = append(out.PageNames, n)
		}
	}
	type cnt struct {
		Status string
		N      int64
	}
	var cs []cnt
	h.DB.Model(&models.AutoPostItem{}).Select("status, COUNT(*) AS n").Where("rule_id = ?", r.ID).Group("status").Scan(&cs)
	for _, c := range cs {
		switch c.Status {
		case "queued", "processing":
			out.Queued += c.N
		case "scheduled":
			out.Scheduled = c.N
		case "published":
			out.Published = c.N
		case "failed":
			out.Failed = c.N
		}
	}
	loc := loadTZ(r.Timezone)
	n := h.now().In(loc)
	dayStart := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, loc)
	h.DB.Model(&models.AutoPostItem{}).
		Where("rule_id = ? AND status IN ? AND scheduled_for >= ? AND scheduled_for < ?", r.ID, []string{"scheduled", "published", "processing"}, dayStart, dayStart.Add(24*time.Hour)).
		Count(&out.Today)
	return out
}

// List GET /api/v1/autopost — luật + kênh nguồn + Fanpage chọn được + tình trạng hệ thống
func (h *AutoPostHandler) List(c *gin.Context) {
	ws := uint(wsID(c))
	var rules []models.AutoPostRule
	h.DB.Where("workspace_id = ?", ws).Order("id ASC").Find(&rules)
	var sources []models.CompetitorPage
	h.DB.Where("workspace_id = ?", ws).Order("name ASC").Find(&sources)
	srcMap := map[uint]*models.CompetitorPage{}
	for i := range sources {
		srcMap[sources[i].ID] = &sources[i]
	}
	var pages []models.FacebookPage
	h.DB.Where("workspace_id = ? AND is_connected = ?", ws, true).Order("name ASC").Find(&pages)
	names := map[string]string{}
	for _, p := range pages {
		names[p.PageID] = p.Name
	}
	out := make([]autoRuleOut, 0, len(rules))
	for _, r := range rules {
		out = append(out, h.ruleOut(r, srcMap, names))
	}
	aiReady := false
	if h.AI != nil {
		_, keys, _ := h.AI.resolveAIConfig()
		aiReady = len(keys) > 0
	}
	_, ytErr := exec.LookPath("yt-dlp")
	c.JSON(http.StatusOK, gin.H{
		"rules":       out,
		"sources":     sources,
		"pages":       pages,
		"timezones":   autoTimezones,
		"ai_ready":    aiReady,
		"ytdlp_ready": ytErr == nil,
		"max_rules":   autoMaxRulesPerWS,
	})
}

func (h *AutoPostHandler) loadRule(c *gin.Context) (models.AutoPostRule, bool) {
	var r models.AutoPostRule
	id, _ := strconv.Atoi(c.Param("id"))
	if id <= 0 || h.DB.Where("id = ? AND workspace_id = ?", id, wsID(c)).First(&r).Error != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Không tìm thấy luật tự động đăng."})
		return r, false
	}
	return r, true
}

// CreateRule POST /api/v1/autopost/rules
func (h *AutoPostHandler) CreateRule(c *gin.Context) {
	var req autoRuleReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	ws := uint(wsID(c))
	var n int64
	h.DB.Model(&models.AutoPostRule{}).Where("workspace_id = ?", ws).Count(&n)
	if n >= autoMaxRulesPerWS {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Đã đạt số luật tối đa. Hãy xoá bớt luật cũ."})
		return
	}
	var rule models.AutoPostRule
	if msg := h.applyRuleReq(&rule, req, ws, true); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}
	if err := h.DB.Create(&rule).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Không lưu được luật tự động đăng."})
		return
	}
	autopostWake.Wake()
	c.JSON(http.StatusCreated, gin.H{"message": "Đã tạo luật tự động đăng.", "rule": rule})
}

// UpdateRule PUT /api/v1/autopost/rules/:id
func (h *AutoPostHandler) UpdateRule(c *gin.Context) {
	rule, ok := h.loadRule(c)
	if !ok {
		return
	}
	var req autoRuleReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	wasActive := rule.IsActive
	if msg := h.applyRuleReq(&rule, req, rule.WorkspaceID, false); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}
	if !wasActive && rule.IsActive {
		rule.ConsecFails, rule.LastError, rule.NextCheckAt = 0, "", h.now()
	}
	if err := h.DB.Save(&rule).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Không lưu được luật tự động đăng."})
		return
	}
	if wasActive && !rule.IsActive {
		h.pullBack([]uint{rule.ID})
	}
	autopostWake.Wake()
	c.JSON(http.StatusOK, gin.H{"message": "Đã lưu luật.", "rule": rule})
}

// DeleteRule DELETE /api/v1/autopost/rules/:id — xoá luật, lịch chưa đăng và file video tạm
func (h *AutoPostHandler) DeleteRule(c *gin.Context) {
	rule, ok := h.loadRule(c)
	if !ok {
		return
	}
	h.pullBack([]uint{rule.ID})
	var items []models.AutoPostItem
	h.DB.Where("rule_id = ?", rule.ID).Find(&items)
	for _, it := range items {
		removeAutoFile(it.MediaPath)
	}
	h.DB.Where("rule_id = ?", rule.ID).Delete(&models.AutoPostItem{})
	h.DB.Delete(&rule)
	c.JSON(http.StatusOK, gin.H{"message": "Đã xoá luật. Các bài đã đăng lên Fanpage vẫn giữ nguyên."})
}

// SetActive POST /api/v1/autopost/rules/:id/active {active}
func (h *AutoPostHandler) SetActive(c *gin.Context) {
	rule, ok := h.loadRule(c)
	if !ok {
		return
	}
	var req struct {
		Active bool `json:"active"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	upd := map[string]any{"is_active": req.Active}
	if req.Active {
		upd["consec_fails"], upd["last_error"], upd["next_check_at"] = 0, "", h.now()
	}
	h.DB.Model(&models.AutoPostRule{}).Where("id = ?", rule.ID).Updates(upd)
	if !req.Active {
		h.pullBack([]uint{rule.ID})
	}
	autopostWake.Wake()
	if !req.Active {
		c.JSON(http.StatusOK, gin.H{"message": "Đã tạm dừng luật. Các bài chưa đăng được gỡ khỏi lịch và sẽ đăng tiếp khi bật lại."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Đã bật luật tự động đăng."})
}

// RunNow POST /api/v1/autopost/rules/:id/run — quét kênh nguồn và xử lý ngay (không đợi chu kỳ)
func (h *AutoPostHandler) RunNow(c *gin.Context) {
	rule, ok := h.loadRule(c)
	if !ok {
		return
	}
	if !rule.IsActive {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Luật đang tạm dừng. Hãy bật luật trước."})
		return
	}
	h.DB.Model(&models.AutoPostRule{}).Where("id = ?", rule.ID).Updates(map[string]any{"next_check_at": h.now(), "last_sync_at": nil})
	autopostWake.Wake()
	c.JSON(http.StatusAccepted, gin.H{"message": "Đang quét kênh nguồn. Video mới sẽ tự được xử lý và đăng, bạn không cần làm gì thêm."})
}

// PauseAll POST /api/v1/autopost/pause-all — tạm dừng khẩn cấp mọi luật của khách và gỡ các bài chưa đăng khỏi lịch
func (h *AutoPostHandler) PauseAll(c *gin.Context) {
	ws := wsID(c)
	var ids []uint
	h.DB.Model(&models.AutoPostRule{}).Where("workspace_id = ?", ws).Pluck("id", &ids)
	h.DB.Model(&models.AutoPostRule{}).Where("workspace_id = ?", ws).Update("is_active", false)
	h.pullBack(ids)
	c.JSON(http.StatusOK, gin.H{"message": "Đã tạm dừng tất cả luật tự động đăng.", "paused": len(ids)})
}

type autoItemOut struct {
	models.AutoPostItem
	RuleName string   `json:"rule_name"`
	PostURLs []string `json:"post_urls"`
}

// ListItems GET /api/v1/autopost/items?rule_id=&status=&limit= — nhật ký video đi qua các luật
func (h *AutoPostHandler) ListItems(c *gin.Context) {
	ws := wsID(c)
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "60"))
	if limit <= 0 || limit > 200 {
		limit = 60
	}
	q := h.DB.Where("workspace_id = ?", ws)
	if id, _ := strconv.Atoi(c.Query("rule_id")); id > 0 {
		q = q.Where("rule_id = ?", id)
	}
	if s := c.Query("status"); s != "" {
		q = q.Where("status = ?", s)
	}
	var items []models.AutoPostItem
	q.Order("id DESC").Limit(limit).Find(&items)
	names := map[uint]string{}
	var rules []models.AutoPostRule
	h.DB.Select("id, name").Where("workspace_id = ?", ws).Find(&rules)
	for _, r := range rules {
		names[r.ID] = r.Name
	}
	out := make([]autoItemOut, 0, len(items))
	for _, it := range items {
		o := autoItemOut{AutoPostItem: it, RuleName: names[it.RuleID], PostURLs: []string{}}
		if it.ScheduledPostID > 0 && (it.Status == "published" || it.Status == "failed") {
			var post models.ScheduledPost
			if h.DB.Select("id, publish_results").First(&post, it.ScheduledPostID).Error == nil {
				var rs []pagePublishResult
				_ = json.Unmarshal([]byte(post.PublishResults), &rs)
				for _, r := range rs {
					if r.Success && r.PostID != "" {
						o.PostURLs = append(o.PostURLs, "https://www.facebook.com/"+r.PostID)
					}
				}
			}
		}
		out = append(out, o)
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *AutoPostHandler) loadItem(c *gin.Context) (models.AutoPostItem, bool) {
	var it models.AutoPostItem
	id, _ := strconv.Atoi(c.Param("id"))
	if id <= 0 || h.DB.Where("id = ? AND workspace_id = ?", id, wsID(c)).First(&it).Error != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Không tìm thấy video trong nhật ký."})
		return it, false
	}
	return it, true
}

// RetryItem POST /api/v1/autopost/items/:id/retry — đưa video lỗi / đã bỏ qua trở lại hàng chờ
func (h *AutoPostHandler) RetryItem(c *gin.Context) {
	it, ok := h.loadItem(c)
	if !ok {
		return
	}
	if it.Status != "failed" && it.Status != "skipped" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Chỉ thử lại được video đang lỗi hoặc đã bỏ qua."})
		return
	}
	h.DB.Model(&models.AutoPostItem{}).Where("id = ?", it.ID).Updates(map[string]any{"status": "queued", "attempts": 0, "error": "", "next_try_at": time.Time{}})
	h.DB.Model(&models.AutoPostRule{}).Where("id = ?", it.RuleID).Update("next_check_at", h.now())
	autopostWake.Wake()
	c.JSON(http.StatusOK, gin.H{"message": "Đã đưa video vào hàng chờ, hệ thống sẽ tự xử lý."})
}

// SkipItem POST /api/v1/autopost/items/:id/skip — bỏ qua video (không đăng)
func (h *AutoPostHandler) SkipItem(c *gin.Context) {
	it, ok := h.loadItem(c)
	if !ok {
		return
	}
	if it.Status != "queued" && it.Status != "failed" && it.Status != "scheduled" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Video này không bỏ qua được nữa."})
		return
	}
	if it.Status == "scheduled" && it.ScheduledPostID > 0 {
		h.DB.Where("id = ? AND status = ?", it.ScheduledPostID, "pending").Delete(&models.ScheduledPost{})
	}
	removeAutoFile(it.MediaPath)
	h.DB.Model(&models.AutoPostItem{}).Where("id = ?", it.ID).Updates(map[string]any{"status": "skipped", "media_path": "", "scheduled_for": nil})
	c.JSON(http.StatusOK, gin.H{"message": "Đã bỏ qua video này."})
}

// pullBack gỡ các bài đã lên lịch nhưng CHƯA đăng của các luật khỏi bộ lập lịch và đưa video về hàng chờ (giữ file đã tải).
// Dùng khi tạm dừng / xoá luật để không có bài nào tự đăng sau khi khách đã dừng.
func (h *AutoPostHandler) pullBack(ruleIDs []uint) {
	if len(ruleIDs) == 0 {
		return
	}
	var items []models.AutoPostItem
	h.DB.Where("rule_id IN ? AND status = ?", ruleIDs, "scheduled").Find(&items)
	for _, it := range items {
		res := h.DB.Where("id = ? AND status = ?", it.ScheduledPostID, "pending").Delete(&models.ScheduledPost{})
		if res.RowsAffected == 0 {
			continue // đã đăng / đang đăng: để vòng đối soát xử lý
		}
		h.DB.Model(&models.AutoPostItem{}).Where("id = ?", it.ID).Updates(map[string]any{"status": "queued", "scheduled_post_id": 0, "scheduled_for": nil})
	}
	schedulerWake.Wake()
}

func removeAutoFile(path string) {
	p := strings.TrimPrefix(strings.TrimSpace(path), "/")
	if strings.HasPrefix(p, autoDir+"/") && !strings.Contains(p, "..") {
		_ = os.Remove(p)
	}
}
