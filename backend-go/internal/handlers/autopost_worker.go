package handlers

// Tự động đăng — vòng chạy nền. Mỗi luật đang bật được xử lý theo chu kỳ (hoặc khi bấm "Chạy ngay"):
//   1. đối soát: video đã lên lịch → đã đăng / lỗi (lỗi thì tự thử lại 1 lần sau 30 phút)
//   2. quét kênh nguồn (theo chu kỳ) → video mới vào hàng chờ (chống trùng bằng chỉ mục duy nhất)
//   3. xử lý hàng chờ: chọn giờ đăng theo khung giờ / giới hạn ngày / khoảng cách → tải video → viết chú thích → tạo bài hẹn giờ
//      (từ đây bộ lập lịch có sẵn của PostHandler đăng lên Fanpage đúng giờ)
// Ngủ tới đúng lúc cần dậy (và được đánh thức khi có luật mới) để database Neon được nghỉ khi không có luật nào bật.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"fb-multipage-crm/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm/clause"
)

const (
	autoQueueMax   = 20 // hàng chờ tối đa mỗi luật (video cũ hơn bị bỏ qua) để không đăng ồ ạt sau thời gian dài tắt
	autoMaxPerRun  = 3  // mỗi lượt xử lý tối đa bấy nhiêu video
	autoStuckAfter = 20 * time.Minute
	autoRetryDelay = 30 * time.Minute
	autoMaxTries   = 3 // số lần tải / chuẩn bị video thất bại thì đánh dấu lỗi
	autoFailPause  = 3 // số video lỗi liên tiếp thì luật tự tạm dừng
)

func (h *AutoPostHandler) loop() {
	// Chờ máy chủ ổn định rồi mới chạy (AUTOPOST_START_DELAY_SEC chỉ để thử nghiệm: đặt ngắn hơn)
	delay := 45 * time.Second
	if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv("AUTOPOST_START_DELAY_SEC"))); err == nil && v >= 0 {
		delay = time.Duration(v) * time.Second
	}
	time.Sleep(delay)
	var lastClean time.Time
	for {
		now := h.now()
		h.recoverStuck(now)
		var rules []models.AutoPostRule
		if err := h.DB.Where("is_active = ? AND next_check_at <= ?", true, now).Order("next_check_at ASC").Limit(5).Find(&rules).Error; err != nil {
			autopostWake.Sleep(time.Minute)
			continue
		}
		for _, r := range rules {
			h.safeRun(r.ID)
		}
		if now.Sub(lastClean) > 6*time.Hour {
			h.cleanupOldFiles()
			lastClean = now
		}
		if len(rules) == 5 {
			continue
		}
		wait := idleSleep
		var next models.AutoPostRule
		if h.DB.Where("is_active = ?", true).Order("next_check_at ASC").Limit(1).Find(&next).RowsAffected > 0 {
			if d := time.Until(next.NextCheckAt); d < wait {
				wait = d
			}
		}
		if wait < 10*time.Second {
			wait = 10 * time.Second
		}
		autopostWake.Sleep(wait)
	}
}

// safeRun: lỗi bất ngờ ở một luật không được làm chết vòng chạy của cả hệ thống
func (h *AutoPostHandler) safeRun(ruleID uint) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[autopost] luật %d gặp lỗi bất ngờ: %v", ruleID, r)
			h.DB.Model(&models.AutoPostRule{}).Where("id = ?", ruleID).Updates(map[string]any{
				"next_check_at": h.now().Add(10 * time.Minute), "last_error": "Lỗi hệ thống bất ngờ, sẽ tự thử lại sau ít phút.",
			})
		}
	}()
	h.runRule(ruleID)
}

// recoverStuck: video kẹt ở "đang xử lý" quá lâu (máy chủ khởi động lại giữa chừng) quay về hàng chờ
func (h *AutoPostHandler) recoverStuck(now time.Time) {
	h.DB.Model(&models.AutoPostItem{}).Where("status = ? AND updated_at < ?", "processing", now.Add(-autoStuckAfter)).Update("status", "queued")
}

// cleanupOldFiles xoá file video tạm bị bỏ quên (quá 3 ngày) trong uploads/auto
func (h *AutoPostHandler) cleanupOldFiles() {
	entries, err := os.ReadDir(autoDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && !e.IsDir() && time.Since(info.ModTime()) > 72*time.Hour {
			_ = os.Remove(filepath.Join(autoDir, e.Name()))
		}
	}
}

// ---------------------------------------------------------------- Quét kênh nguồn

// syncSource chạy đúng hàm quét của mục Phân tích đối thủ (YouTube RSS / TikTok / Fanpage) nhưng không qua HTTP; trả "" nếu thành công, hoặc thông báo lỗi
func (h *AutoPostHandler) syncSource(comp *models.CompetitorPage) string {
	if h.Comp == nil {
		return "Chưa cấu hình bộ quét kênh."
	}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	raw := comp.PageID
	if i := strings.Index(raw, ":"); i != -1 {
		raw = raw[i+1:]
	}
	switch comp.Platform {
	case "youtube":
		h.Comp.syncYouTubeFeed(c, comp, raw)
	case "tiktok":
		h.Comp.syncTikTokProfile(c, comp, raw)
	default:
		h.Comp.syncFacebookPage(c, comp, raw)
	}
	if rec.Code >= 400 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &e)
		if e.Error == "" {
			e.Error = fmt.Sprintf("Quét kênh nguồn thất bại (HTTP %d).", rec.Code)
		}
		return e.Error
	}
	// Hàm quét TikTok trả 200 kèm lời cảnh báo khi không lấy được video nào (bị chặn IP / kênh ẩn danh sách). Số đếm của nó tính cả video đã lưu từ trước,
	// nên 0 nghĩa là lần quét này thật sự không có dữ liệu: báo lỗi để khách biết thay vì để luật im lặng không đăng gì.
	if comp.Platform == "tiktok" {
		var ok struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(rec.Body.Bytes(), &ok) == nil && strings.Contains(ok.Message, "giới hạn IP") {
			return autoTikTokBlocked
		}
	}
	return ""
}

const autoTikTokBlocked = "TikTok đang chặn quét kênh này (hoặc kênh ẩn danh sách video). Cần cấu hình RAPIDAPI_KEY hoặc OUTBOUND_PROXY_URL trên máy chủ."

// looksLikeVideo: kênh TikTok / YouTube thì mọi bài đều là video; Fanpage thì chỉ lấy bài có link dạng video / reel
func looksLikeVideo(platform, link string) bool {
	if strings.TrimSpace(link) == "" {
		return false
	}
	switch platform {
	case "tiktok", "youtube":
		return true
	}
	l := strings.ToLower(link)
	return strings.Contains(l, "/videos/") || strings.Contains(l, "/reel") || strings.Contains(l, "fb.watch") || strings.Contains(l, "/watch")
}

// enqueue đưa video mới của kênh nguồn vào hàng chờ của luật. latest > 0: lấy N video mới nhất kể cả video cũ (lượt quét đầu tiên).
func (h *AutoPostHandler) enqueue(rule *models.AutoPostRule, comp *models.CompetitorPage, latest int) {
	q := h.DB.Where("workspace_id = ? AND competitor_page_id = ?", rule.WorkspaceID, comp.PageID).
		Where("views_count >= ?", rule.MinViews).
		Where("NOT EXISTS (SELECT 1 FROM auto_post_items i WHERE i.rule_id = ? AND i.source_post_id = competitor_posts.fb_post_id)", rule.ID)
	limit := autoQueueMax
	if latest > 0 {
		limit = latest
	} else {
		q = q.Where("published_at >= ?", rule.StartFrom)
	}
	var posts []models.CompetitorPost
	q.Order("published_at DESC, id DESC").Limit(limit * 3).Find(&posts) // lấy dư vì còn lọc bỏ bài không phải video
	taken := 0
	for _, p := range posts {
		if taken >= limit {
			break
		}
		if !looksLikeVideo(comp.Platform, p.PermalinkURL) {
			continue
		}
		it := models.AutoPostItem{
			RuleID: rule.ID, WorkspaceID: rule.WorkspaceID, SourcePostID: p.FBPostID, SourceURL: p.PermalinkURL,
			Title: cutRunes(cleanSourceText(p.Content), 300), Cover: p.FullPicture, Views: p.ViewsCount, SourceTime: p.PublishedAt, Status: "queued",
		}
		if res := h.DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&it); res.Error == nil && res.RowsAffected > 0 {
			taken++
		}
	}
	// Hàng chờ quá dài (vd. luật tắt lâu rồi bật lại): giữ video mới nhất, bỏ qua các video cũ hơn
	var queued []models.AutoPostItem
	h.DB.Where("rule_id = ? AND status = ?", rule.ID, "queued").Order("source_time DESC, id DESC").Find(&queued)
	for i := autoQueueMax; i < len(queued); i++ {
		h.DB.Model(&models.AutoPostItem{}).Where("id = ?", queued[i].ID).Updates(map[string]any{"status": "skipped", "error": "Hàng chờ quá dài, bỏ qua video cũ."})
	}
}

// ---------------------------------------------------------------- Chọn giờ đăng

// autoPostSlot chọn giờ đăng sớm nhất thoả: sau (mọi bài đã xếp + khoảng cách tối thiểu), trong khung giờ [startH, endH) theo múi giờ loc,
// và ngày đó chưa đủ dailyLimit bài. taken = giờ của các bài đã xếp / đã đăng của luật. Khi phải dời sang đầu khung giờ thì cộng thêm
// jitterSec giây (tối đa 1/4 khung giờ) để các bài không đăng đúng phóc một giờ mỗi ngày.
func autoPostSlot(now time.Time, loc *time.Location, startH, endH, dailyLimit int, gap time.Duration, taken []time.Time, jitterSec int) time.Time {
	cand := now
	for _, t := range taken {
		if t.Add(gap).After(cand) {
			cand = t.Add(gap)
		}
	}
	dayKey := func(t time.Time) string { return t.In(loc).Format("2006-01-02") }
	count := map[string]int{}
	for _, t := range taken {
		count[dayKey(t)]++
	}
	jit := func(ws, we time.Time) time.Duration {
		j := time.Duration(jitterSec) * time.Second
		if max := we.Sub(ws) / 4; j > max {
			j = max
		}
		return j
	}
	for i := 0; i < 60; i++ {
		l := cand.In(loc)
		ws := time.Date(l.Year(), l.Month(), l.Day(), startH, 0, 0, 0, loc)
		we := time.Date(l.Year(), l.Month(), l.Day(), endH, 0, 0, 0, loc)
		nextWS := time.Date(l.Year(), l.Month(), l.Day()+1, startH, 0, 0, 0, loc)
		if cand.Before(ws) {
			cand = ws.Add(jit(ws, we))
		}
		if !cand.Before(we) {
			cand = nextWS.Add(jit(nextWS, time.Date(l.Year(), l.Month(), l.Day()+1, endH, 0, 0, 0, loc)))
			continue
		}
		if count[dayKey(cand)] >= dailyLimit {
			cand = nextWS.Add(jit(nextWS, time.Date(l.Year(), l.Month(), l.Day()+1, endH, 0, 0, 0, loc)))
			continue
		}
		return cand
	}
	return cand
}

func (h *AutoPostHandler) slotFor(rule *models.AutoPostRule, now time.Time) time.Time {
	var takenRows []models.AutoPostItem
	h.DB.Select("scheduled_for").Where("rule_id = ? AND status IN ? AND scheduled_for >= ?", rule.ID, []string{"scheduled", "published", "processing"}, now.Add(-48*time.Hour)).Find(&takenRows)
	var taken []time.Time
	for _, r := range takenRows {
		if r.ScheduledFor != nil {
			taken = append(taken, *r.ScheduledFor)
		}
	}
	return autoPostSlot(now, loadTZ(rule.Timezone), rule.WindowStart, rule.WindowEnd, rule.DailyLimit, time.Duration(rule.MinGapMin)*time.Minute, taken, h.jitter())
}

// ---------------------------------------------------------------- Một lượt xử lý của một luật

func (h *AutoPostHandler) runRule(ruleID uint) {
	var rule models.AutoPostRule
	if err := h.DB.First(&rule, ruleID).Error; err != nil || !rule.IsActive {
		return
	}
	now := h.now()
	upd := map[string]any{}
	checkEvery := time.Duration(rule.CheckEveryMin) * time.Minute
	nextAt := now.Add(checkEvery)
	defer func() {
		if nextAt.Before(now.Add(time.Minute)) {
			nextAt = now.Add(time.Minute)
		}
		upd["next_check_at"] = nextAt
		h.DB.Model(&models.AutoPostRule{}).Where("id = ?", rule.ID).Updates(upd)
	}()

	var comp models.CompetitorPage
	if h.DB.Where("id = ? AND workspace_id = ?", rule.SourceID, rule.WorkspaceID).First(&comp).Error != nil {
		upd["is_active"] = false
		upd["last_error"] = "Kênh nguồn đã bị xoá nên luật tự tạm dừng."
		h.pullBack([]uint{rule.ID})
		return
	}

	// 1. đối soát kết quả đăng
	h.reconcile(&rule, upd)

	if v, ok := upd["is_active"]; ok && v == false {
		return // luật vừa tự tạm dừng vì lỗi liên tiếp
	}

	// 2. quét kênh nguồn theo chu kỳ
	lastSync := now
	if rule.LastSyncAt == nil || now.Sub(*rule.LastSyncAt) >= checkEvery {
		msg := h.syncFn(&comp)
		upd["last_sync_at"] = now
		upd["last_error"] = msg
		rule.LastError = msg
		if msg == "" && rule.BackfillLeft > 0 {
			h.enqueue(&rule, &comp, rule.BackfillLeft)
			upd["backfill_left"] = 0
			rule.BackfillLeft = 0
		}
		h.enqueue(&rule, &comp, 0)
	} else {
		lastSync = *rule.LastSyncAt
	}
	nextAt = lastSync.Add(checkEvery)

	// 3. xử lý hàng chờ
	pages := rulePageIDs(&rule)
	paused := false
	for n := 0; n < autoMaxPerRun && !paused; n++ {
		var item models.AutoPostItem
		if h.DB.Where("rule_id = ? AND status = ? AND next_try_at <= ?", rule.ID, "queued", now).Order("source_time ASC, id ASC").Limit(1).Find(&item).RowsAffected == 0 {
			break
		}
		slot := h.slotFor(&rule, now)
		if slot.After(now.Add(h.lookahead)) {
			break
		}
		paused = h.processItem(&rule, &comp, &item, slot, pages, upd)
	}
	if paused {
		upd["is_active"] = false
	}

	// 4. lần chạy kế tiếp: sớm nhất trong (chu kỳ quét, lúc cần đối soát, lúc tới giờ xử lý video đang chờ)
	var firstSched struct{ T *time.Time }
	h.DB.Model(&models.AutoPostItem{}).Select("MIN(scheduled_for) AS t").Where("rule_id = ? AND status = ?", rule.ID, "scheduled").Scan(&firstSched)
	if firstSched.T != nil && firstSched.T.Add(2*time.Minute).Before(nextAt) {
		nextAt = firstSched.T.Add(2 * time.Minute)
	}
	var waiting int64
	h.DB.Model(&models.AutoPostItem{}).Where("rule_id = ? AND status = ?", rule.ID, "queued").Count(&waiting)
	if waiting > 0 {
		if t := h.slotFor(&rule, now).Add(-h.lookahead); t.Before(nextAt) {
			nextAt = t
		}
	}
}

// processItem chuẩn bị một video: tải → chú thích → tạo bài hẹn giờ. Trả true nếu luật cần tự tạm dừng (lỗi liên tiếp).
func (h *AutoPostHandler) processItem(rule *models.AutoPostRule, comp *models.CompetitorPage, item *models.AutoPostItem, slot time.Time, pageIDs []string, upd map[string]any) bool {
	if res := h.DB.Model(&models.AutoPostItem{}).Where("id = ? AND status = ?", item.ID, "queued").Update("status", "processing"); res.RowsAffected == 0 {
		return false
	}
	fail := func(msg string) bool { return h.itemFailed(rule, item, msg, upd) }

	var pages []models.FacebookPage
	h.DB.Where("page_id IN ? AND workspace_id = ? AND is_connected = ?", pageIDs, rule.WorkspaceID, true).Find(&pages)
	if len(pages) == 0 {
		return fail("Các Fanpage của luật đã ngắt kết nối hoặc bị xoá.")
	}

	path := item.MediaPath
	if path == "" || !validVideoFile(filepath.FromSlash(strings.TrimPrefix(path, "/"))) {
		if strings.TrimSpace(item.SourceURL) == "" {
			return fail("Video không có link nguồn để tải.")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
		var err error
		path, err = h.downloadFn(ctx, comp.Platform, item.SourceURL, autoDir, fmt.Sprintf("auto_%d_%d", rule.ID, item.ID))
		cancel()
		if err != nil {
			return fail("Không tải được video: " + cutRunes(err.Error(), 400))
		}
	}

	caption, note := item.Caption, item.Note
	if strings.TrimSpace(caption) == "" {
		var src models.CompetitorPost
		h.DB.Where("workspace_id = ? AND fb_post_id = ?", rule.WorkspaceID, item.SourcePostID).First(&src)
		caption, note = h.captionFn(*rule, *item, src)
		if strings.TrimSpace(caption) == "" {
			caption = "🎬"
		}
	}

	var ids, names []string
	for _, p := range pages {
		ids = append(ids, p.PageID)
		names = append(names, p.Name)
	}
	idsB, _ := json.Marshal(ids)
	namesB, _ := json.Marshal(names)
	post := models.ScheduledPost{
		WorkspaceID: rule.WorkspaceID, Content: caption, MediaType: "video", MediaURL: "/" + strings.TrimPrefix(path, "/"),
		PageIDsJSON: string(idsB), PageNamesJSON: string(namesB), ScheduledAt: slot, Status: "pending",
	}
	if err := h.DB.Create(&post).Error; err != nil {
		return fail("Không tạo được bài hẹn giờ.")
	}
	h.DB.Model(&models.AutoPostItem{}).Where("id = ?", item.ID).Updates(map[string]any{
		"status": "scheduled", "error": "", "note": note, "caption": caption, "media_path": path,
		"scheduled_post_id": post.ID, "scheduled_for": slot,
	})
	schedulerWake.Wake()
	return false
}

// itemFailed ghi nhận một lần chuẩn bị video thất bại: thử lại sau, hoặc đánh dấu lỗi hẳn sau autoMaxTries lần. Trả true nếu luật cần tự tạm dừng.
func (h *AutoPostHandler) itemFailed(rule *models.AutoPostRule, item *models.AutoPostItem, msg string, upd map[string]any) bool {
	attempts := item.Attempts + 1
	if attempts < autoMaxTries {
		h.DB.Model(&models.AutoPostItem{}).Where("id = ?", item.ID).Updates(map[string]any{
			"status": "queued", "attempts": attempts, "error": msg + " (sẽ tự thử lại)", "next_try_at": h.now().Add(time.Duration(attempts) * autoRetryDelay),
		})
		return false
	}
	h.DB.Model(&models.AutoPostItem{}).Where("id = ?", item.ID).Updates(map[string]any{"status": "failed", "attempts": attempts, "error": msg})
	removeAutoFile(item.MediaPath)
	return h.countFailure(rule, upd)
}

// countFailure tăng bộ đếm lỗi của luật; đủ autoFailPause video lỗi liên tiếp thì báo cần tạm dừng
func (h *AutoPostHandler) countFailure(rule *models.AutoPostRule, upd map[string]any) bool {
	rule.TotalFailed++
	rule.ConsecFails++
	upd["total_failed"] = rule.TotalFailed
	upd["consec_fails"] = rule.ConsecFails
	if rule.ConsecFails >= autoFailPause {
		upd["last_error"] = fmt.Sprintf("Đã tự tạm dừng vì %d video liên tiếp bị lỗi. Kiểm tra kết nối Fanpage / kênh nguồn rồi bật lại.", autoFailPause)
		h.pullBack([]uint{rule.ID})
		return true
	}
	return false
}

// reconcile đối soát các video đã lên lịch với kết quả của bộ lập lịch
func (h *AutoPostHandler) reconcile(rule *models.AutoPostRule, upd map[string]any) {
	var items []models.AutoPostItem
	h.DB.Where("rule_id = ? AND status = ?", rule.ID, "scheduled").Find(&items)
	for _, it := range items {
		var post models.ScheduledPost
		if h.DB.First(&post, it.ScheduledPostID).Error != nil {
			h.DB.Model(&models.AutoPostItem{}).Where("id = ?", it.ID).Updates(map[string]any{"status": "skipped", "error": "Bài hẹn giờ đã bị xoá."})
			removeAutoFile(it.MediaPath)
			continue
		}
		switch post.Status {
		case "published", "partial":
			note := it.Note
			if post.Status == "partial" {
				note = strings.TrimSpace(note + " Một số Fanpage đăng lỗi: " + failSummary(post.PublishResults))
			}
			h.DB.Model(&models.AutoPostItem{}).Where("id = ?", it.ID).Updates(map[string]any{"status": "published", "error": "", "note": note})
			removeAutoFile(it.MediaPath)
			rule.TotalPosted++
			rule.ConsecFails = 0
			upd["total_posted"], upd["consec_fails"] = rule.TotalPosted, 0
		case "failed":
			errTxt := failSummary(post.PublishResults)
			if it.Attempts < 2 { // thử lại một lần sau 30 phút
				later := h.now().Add(autoRetryDelay)
				h.DB.Model(&models.ScheduledPost{}).Where("id = ?", post.ID).Updates(map[string]any{"status": "pending", "scheduled_at": later, "success_count": 0, "failed_count": 0})
				h.DB.Model(&models.AutoPostItem{}).Where("id = ?", it.ID).Updates(map[string]any{"attempts": it.Attempts + 1, "scheduled_for": later, "error": errTxt + " (sẽ tự thử lại)"})
				schedulerWake.Wake()
				continue
			}
			h.DB.Model(&models.AutoPostItem{}).Where("id = ?", it.ID).Updates(map[string]any{"status": "failed", "error": errTxt})
			removeAutoFile(it.MediaPath)
			if h.countFailure(rule, upd) {
				upd["is_active"] = false
			}
		}
	}
}

// failSummary rút gọn lỗi của bài hẹn giờ (lấy các lỗi khác nhau của từng Fanpage)
func failSummary(publishResults string) string {
	var rs []pagePublishResult
	_ = json.Unmarshal([]byte(publishResults), &rs)
	seen := map[string]bool{}
	var msgs []string
	for _, r := range rs {
		if !r.Success && r.Error != "" && !seen[r.Error] {
			seen[r.Error] = true
			msgs = append(msgs, r.Error)
		}
	}
	sort.Strings(msgs)
	if len(msgs) == 0 {
		return "Facebook từ chối bài đăng."
	}
	return cutRunes(strings.Join(msgs, "; "), 400)
}
