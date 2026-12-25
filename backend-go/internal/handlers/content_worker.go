package handlers

// Tạo bài tự động — vòng nền: tới giờ thì chạy kế hoạch (viết chữ, chọn ảnh, trộn video), làm từng ảnh, chờ video dựng xong,
// báo Telegram, dọn bài cũ. Mọi trạng thái nằm trong database nên máy chủ khởi động lại vẫn làm tiếp.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/png" // ảnh AI có thể là PNG
	"log"
	"math/rand"
	"os/exec"
	"slices"
	"strconv"
	"time"

	"fb-multipage-crm/internal/models"

	"gorm.io/gorm"
)

const (
	contentReviewKeep = 7 * 24 * time.Hour  // bài không ai duyệt
	contentPostedKeep = 3 * 24 * time.Hour  // tệp của bài đã đăng
	contentRowKeep    = 60 * 24 * time.Hour // nhật ký
	contentLead       = 30 * time.Minute    // "Tạo ngay": bài đầu tiên cách hiện tại
)

var contentWake = newWaker()

type contentRecipe struct {
	Style  string `json:"style"`
	Photos []uint `json:"photos"` // ảnh nguồn; với ảnh AI là ảnh mẫu
	Scene  string `json:"scene"`
}

func (h *ContentHandler) loop() {
	contentWake.Sleep(8 * time.Second)
	h.recover()
	var lastClean time.Time
	for {
		if h.step() {
			continue
		}
		if h.now().Sub(lastClean) > 6*time.Hour {
			h.clean()
			lastClean = h.now()
		}
		wait := idleSleep
		var next models.ContentPlan
		if h.DB.Select("next_run_at").Where("active = ? AND next_run_at IS NOT NULL", true).Order("next_run_at").Limit(1).Find(&next).RowsAffected > 0 {
			wait = min(wait, next.NextRunAt.Sub(h.now()))
		}
		contentWake.Sleep(max(wait, 5*time.Second))
	}
}

// recover: máy chủ vừa khởi động lại. Kế hoạch đang chạy dở được chạy lại (chưa có bài nào được lưu vì lưu một lần ở cuối).
func (h *ContentHandler) recover() {
	h.DB.Model(&models.ContentPlan{}).Where("running = ?", true).Updates(map[string]any{"running": false, "run_now": true})
	h.DB.Model(&models.ContentItem{}).Where("status = ? AND scheduled_post_id = 0", "approved").Update("status", "review")
}

// step làm một việc; false = hết việc
func (h *ContentHandler) step() bool {
	h.syncVideos()
	var p models.ContentPlan
	now := h.now()
	if h.DB.Where("run_now = ? OR (active = ? AND next_run_at <= ?)", true, true, now).Order("id").Limit(1).Find(&p).RowsAffected > 0 {
		h.runPlan(p)
		return true
	}
	var it models.ContentItem
	// Ảnh thường làm trước vì nhanh, ảnh AI sau
	if h.DB.Where("status = ? AND kind <> ?", "making", "video").Order("(kind = 'ai') ASC, id ASC").Limit(1).Find(&it).RowsAffected > 0 {
		h.makeItem(it)
		return true
	}
	h.notifyReady()
	return false
}

// ---------------------------------------------------------------- Chạy kế hoạch

// contentTargetDay: kế hoạch hằng ngày làm bài cho ngày nào. Giờ tạo sớm hơn giờ đăng → hôm nay, ngược lại → hôm sau.
func contentTargetDay(now time.Time, makeHour, fromHour int) time.Time {
	n := now.In(loadTZ(autoDefaultTZ))
	day := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, n.Location())
	if makeHour >= fromHour && n.Hour() >= makeHour {
		day = day.AddDate(0, 0, 1)
	}
	return day
}

// contentSlots chia giờ đăng cho n bài. day khác zero = chỉ trong ngày đó (chạy hằng ngày, trễ thì làm ít hơn); zero = từ `from` trở đi.
func contentSlots(p models.ContentPlan, pages []string, n int, day, from time.Time) []batchSlot {
	if n < 1 || len(pages) == 0 {
		return nil
	}
	targets := pages
	if !p.Spread {
		targets = []string{""}
	}
	perDay := (n + len(targets) - 1) / len(targets)
	loc := loadTZ(autoDefaultTZ)
	if day.IsZero() {
		return batchSlots(targets, n, perDay, from, p.FromHour, p.ToHour, loc)
	}
	var out []batchSlot
	for _, s := range batchSlots(targets, n, perDay, day, p.FromHour, p.ToHour, loc) {
		if !s.At.Before(from) {
			out = append(out, s)
		}
	}
	return out
}

func (h *ContentHandler) runPlan(p models.ContentPlan) {
	manual := p.RunNow
	now := h.now()
	next := nextAlertRun(now, p.MakeHour, autoDefaultTZ)
	upd := map[string]any{"run_now": false, "running": true, "last_run_at": now, "next_run_at": next, "run_attempts": p.RunAttempts + 1}
	// Nhận lượt trước khi làm: hai máy chủ cùng chạy lúc deploy cũng chỉ một bên làm
	if h.DB.Model(&models.ContentPlan{}).Where("id = ? AND running = ? AND run_now = ? AND (run_now = ? OR next_run_at <= ?)", p.ID, false, p.RunNow, true, now).Updates(upd).RowsAffected == 0 {
		return
	}
	done := func(msg string) {
		h.DB.Model(&models.ContentPlan{}).Where("id = ?", p.ID).Updates(map[string]any{"running": false, "run_attempts": 0, "last_error": cutRunes(msg, 500)})
	}
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[content] kế hoạch %d gặp lỗi bất ngờ: %v", p.ID, r)
			done("Lỗi hệ thống bất ngờ khi tạo bài.")
		}
	}()
	if p.RunAttempts >= 2 {
		done("Máy chủ khởi động lại giữa chừng nhiều lần (thường do hết bộ nhớ) nên đã dừng lượt này.")
		return
	}
	var active int64
	h.DB.Model(&models.User{}).Where("id = ? AND is_active = ?", p.WorkspaceID, true).Count(&active)
	if active == 0 && !h.anyWorkspace {
		done("")
		return
	}
	msg, err := h.fillPlan(p, manual)
	if err != nil {
		msg = err.Error()
	}
	done(msg)
}

// fillPlan tạo các bài của một lượt; trả lời nhắn cho khách (rỗng = đủ bài)
func (h *ContentHandler) fillPlan(p models.ContentPlan, manual bool) (string, error) {
	now := h.now()
	total := p.AIImages + p.Images + p.Videos
	if !manual {
		var waiting int64
		h.DB.Model(&models.ContentItem{}).Where("plan_id = ? AND status IN ?", p.ID, []string{"review", "making"}).Count(&waiting)
		if int(waiting) >= 2*total {
			return "", fmt.Errorf("Tạm nghỉ vì còn %d bài chưa duyệt.", waiting)
		}
	}
	var picked []string
	_ = json.Unmarshal([]byte(p.PageIDsJSON), &picked)
	var pages []string
	h.DB.Model(&models.FacebookPage{}).Where("page_id IN ? AND workspace_id = ? AND is_connected = ?", append(picked, ""), p.WorkspaceID, true).Order("page_id").Pluck("page_id", &pages)
	if len(pages) == 0 {
		return "", errors.New("Fanpage của kế hoạch đã ngắt kết nối.")
	}
	day := time.Time{}
	if !manual {
		day = contentTargetDay(now, p.MakeHour, p.FromHour)
	}
	slots := contentSlots(p, pages, total, day, now.Add(contentLead))
	if len(slots) == 0 {
		return "", errors.New("Hôm nay đã qua khung giờ đăng nên không tạo bài.")
	}
	note := ""
	if len(slots) < total {
		note = "Máy chủ chạy trễ nên hôm nay tạo ít bài hơn."
	}
	// Khách đã bấm "Tạo ngay" cho ngày này thì chỉ bù cho đủ số bài, không nhân đôi
	have := map[string]int{}
	if !manual {
		var made []models.ContentItem
		h.DB.Where("plan_id = ? AND status IN ? AND scheduled_at >= ? AND scheduled_at < ?", p.ID, []string{"making", "review", "approved"}, day, day.AddDate(0, 0, 1)).Find(&made)
		for _, it := range made {
			have[it.Kind]++
		}
		if len(made) > 0 {
			slots = slices.DeleteFunc(slots, func(s batchSlot) bool {
				return slices.ContainsFunc(made, func(it models.ContentItem) bool {
					return (s.Page == "" || it.PageIDsJSON == jsonList([]string{s.Page})) && s.At.Sub(it.ScheduledAt).Abs() < contentGap
				})
			})
		}
	}
	rng := rand.New(rand.NewSource(now.UnixNano()))

	var kinds []string
	add := func(k string, n int) {
		for ; n > 0; n-- {
			kinds = append(kinds, k)
		}
	}
	add("ai", p.AIImages-have["ai"])
	add("image", p.Images-have["image"])
	add("video", p.Videos-have["video"])
	if len(kinds) == 0 || len(slots) == 0 {
		return "", nil // ngày này đã đủ bài
	}
	rng.Shuffle(len(kinds), func(i, j int) { kinds[i], kinds[j] = kinds[j], kinds[i] })
	kinds = kinds[:min(len(kinds), len(slots))]
	count := func(k string) (n int) {
		for _, x := range kinds {
			if x == k {
				n++
			}
		}
		return
	}
	drop := func(k string, keep int, why string) {
		n := 0
		kinds = slices.DeleteFunc(kinds, func(x string) bool {
			if x != k {
				return false
			}
			n++
			return n > keep
		})
		if n > keep {
			note = why
		}
	}
	if n := count("ai"); n > 0 {
		switch left := contentAILimit() - h.aiUsed(p.WorkspaceID); {
		case contentImageKey() == "":
			drop("ai", 0, "Chưa bật tạo ảnh AI: máy chủ cần khoá GEMINI_IMAGE_API_KEY.")
		case left < n:
			drop("ai", max(left, 0), "Đã hết lượt tạo ảnh AI hôm nay nên tạo ít ảnh AI hơn.")
		}
	}
	photos := h.sourcePhotos(p)
	if len(photos) == 0 {
		drop("image", 0, "Kho ảnh trống nên chưa làm được ảnh thường.")
	}
	var pool []videoPart
	var mixes [][]int
	if n := count("video"); n > 0 {
		var err error
		if pool, mixes, err = h.mixVideos(&p, n, rng); err != nil {
			drop("video", 0, err.Error())
		} else {
			drop("video", len(mixes), "Video gốc chỉ đủ để trộn ít bản mới hơn. Hãy tải thêm video gốc.")
		}
	}
	if len(kinds) == 0 {
		return "", errors.New(firstNonEmpty(note, "Không tạo được bài nào."))
	}

	var old []string
	h.DB.Model(&models.ContentItem{}).Where("plan_id = ? AND headline <> ''", p.ID).Order("id DESC").Limit(40).Pluck("headline", &old)
	texts, textNote := h.writeTexts(p, len(kinds), old)

	pick := h.newPicker(p, photos, rng)
	items := make([]models.ContentItem, len(kinds))
	for i, k := range kinds {
		target := pages
		if slots[i].Page != "" {
			target = []string{slots[i].Page}
		}
		it := models.ContentItem{WorkspaceID: p.WorkspaceID, PlanID: p.ID, Kind: k, Status: "making", Headline: texts[i].Headline, Caption: texts[i].Caption,
			PageIDsJSON: jsonList(target), ScheduledAt: slots[i].At}
		if textNote != "" {
			it.Note = textNote
		}
		if k != "video" {
			r := pick(k)
			r.Scene = texts[i].Scene
			b, _ := json.Marshal(r)
			it.RecipeJSON = string(b)
		}
		items[i] = it
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if len(mixes) > 0 {
			if err := h.addVideos(tx, p, pool, mixes, items); err != nil {
				return err
			}
		}
		if err := tx.CreateInBatches(&items, 50).Error; err != nil {
			return err
		}
		return tx.Model(&models.ContentPlan{}).Where("id = ?", p.ID).Update("notify_pending", p.Notify).Error
	})
	if err != nil {
		log.Printf("[content] không lưu được bài của kế hoạch %d: %v", p.ID, err)
		return "", errors.New("Không lưu được bài.")
	}
	if len(mixes) > 0 {
		videoWake.Wake()
	}
	return firstNonEmpty(note, textNote), nil
}

func (h *ContentHandler) sourcePhotos(p models.ContentPlan) []uint {
	var want, ids []uint
	_ = json.Unmarshal([]byte(p.PhotoIDsJSON), &want)
	q := h.DB.Model(&models.ContentPhoto{}).Where("workspace_id = ? AND kind = ?", p.WorkspaceID, "source")
	if len(want) > 0 {
		q = q.Where("id IN ?", want)
	}
	q.Order("id").Pluck("id", &ids)
	return ids
}

// newPicker chọn ảnh + kiểu bố cục: ưu tiên cặp ít dùng nhất trong các bài gần đây của kế hoạch
func (h *ContentHandler) newPicker(p models.ContentPlan, photos []uint, rng *rand.Rand) func(kind string) contentRecipe {
	var styles []string
	_ = json.Unmarshal([]byte(p.StylesJSON), &styles)
	if len(styles) == 0 {
		styles = contentStyles
	}
	photoUse, pairUse := map[uint]int{}, map[string]int{}
	pair := func(style string, id uint) string { return style + "|" + strconv.Itoa(int(id)) }
	note := func(r contentRecipe) {
		for _, id := range r.Photos {
			photoUse[id]++
		}
		if len(r.Photos) > 0 {
			pairUse[pair(r.Style, r.Photos[0])]++
		}
	}
	var past []string
	h.DB.Model(&models.ContentItem{}).Where("plan_id = ? AND kind <> ?", p.ID, "video").Order("id DESC").Limit(400).Pluck("recipe_json", &past)
	for _, s := range past {
		var r contentRecipe
		_ = json.Unmarshal([]byte(s), &r)
		note(r)
	}
	least := func(skip []uint, style string) uint {
		best, score := uint(0), 0.0
		for _, id := range photos {
			if slices.Contains(skip, id) {
				continue
			}
			if s := float64(photoUse[id]) + 10*float64(pairUse[pair(style, id)]) + rng.Float64()*0.9; best == 0 || s < score {
				best, score = id, s
			}
		}
		return best
	}
	turn := rng.Intn(len(styles))
	return func(kind string) contentRecipe {
		r := contentRecipe{Style: styles[turn%len(styles)]}
		turn++
		if r.Style == "collage" && (kind == "ai" || len(photos) < 2) {
			r.Style = "panel"
		}
		if kind == "ai" && !p.UseRef {
			note(r)
			return r
		}
		n := 1
		if r.Style == "collage" {
			n = min(len(photos), 2+rng.Intn(3))
		}
		for len(r.Photos) < n {
			id := least(r.Photos, r.Style)
			if id == 0 {
				break
			}
			r.Photos = append(r.Photos, id)
		}
		note(r)
		return r
	}
}

// ---------------------------------------------------------------- Video

func (h *ContentHandler) planClips(p models.ContentPlan) []models.VideoClip {
	var want []uint
	_ = json.Unmarshal([]byte(p.ClipIDsJSON), &want)
	q := h.DB.Where("workspace_id = ? AND kind <> ? AND status = ?", p.WorkspaceID, "music", "ready")
	if len(want) > 0 {
		q = q.Where("id IN ?", want)
	}
	var clips []models.VideoClip
	q.Order("id DESC").Limit(batchMaxClips).Find(&clips)
	return clips
}

// mixVideos lấy kho đoạn hay (AI chỉ xem lại khi video gốc thay đổi) rồi trộn n bản không trùng nhau và không trùng các bản đã làm
func (h *ContentHandler) mixVideos(p *models.ContentPlan, n int, rng *rand.Rand) ([]videoPart, [][]int, error) {
	if h.Video == nil {
		return nil, nil, errors.New("Máy chủ chưa bật phần tạo video.")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return nil, nil, errors.New("Máy chủ chưa cài ffmpeg nên chưa dựng được video.")
	}
	var today int64
	h.DB.Model(&models.VideoProject{}).Where("workspace_id = ? AND batch_id > 0 AND created_at > ?", p.WorkspaceID, h.now().Add(-24*time.Hour)).Count(&today)
	if n = min(n, batchMaxDaily-int(today)); n <= 0 {
		return nil, nil, errors.New("Đã đủ 200 video trong 24 giờ nên chưa tạo thêm video.")
	}
	clips := h.planClips(*p)
	if len(clips) == 0 {
		return nil, nil, errors.New("Chưa có video gốc. Hãy tải lên ở mục Tạo video.")
	}
	key := p.Brief
	for _, c := range clips {
		key += fmt.Sprintf("|%d", c.ID)
	}
	sig := fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
	var pool []videoPart
	if sig == p.PoolSig {
		_ = json.Unmarshal([]byte(p.PoolJSON), &pool)
	}
	if len(pool) < 2 {
		plan, err := h.Video.makePlan(videoPlan{Clips: []videoPart{}}, clips, 30, p.Brief, true)
		if err != nil {
			return nil, nil, err
		}
		pool = plan.Clips
		if plan.Note != "" {
			sig = "" // AI chưa xem được: lần sau thử lại
		}
		b, _ := json.Marshal(pool)
		h.DB.Model(&models.ContentPlan{}).Where("id = ?", p.ID).Updates(map[string]any{"pool_json": string(b), "pool_sig": sig})
	}
	if msg := h.Video.checkPool(pool, p.VideoMute, int64(p.WorkspaceID)); msg != "" {
		return nil, nil, errors.New(msg)
	}
	at := map[string]int{}
	name := func(v videoPart) string { return fmt.Sprintf("%d|%.2f", v.ClipID, v.Start) }
	for i, v := range pool {
		at[name(v)] = i
	}
	var past []string
	made := h.DB.Model(&models.ContentItem{}).Select("video_project_id").Where("plan_id = ? AND video_project_id > 0", p.ID)
	h.DB.Model(&models.VideoProject{}).Where("id IN (?)", made).Order("id DESC").Limit(100).Pluck("spec_json", &past)
	var prior [][]int
	for _, s := range past {
		var spec videoSpec
		_ = json.Unmarshal([]byte(s), &spec)
		var seq []int
		for _, c := range spec.Clips {
			if i, ok := at[name(c)]; ok {
				seq = append(seq, i)
			}
		}
		if len(seq) == len(spec.Clips) {
			prior = append(prior, seq)
		}
	}
	mixes := mixPool(pool, n, float64(p.VideoSeconds), rng, prior...)
	if len(mixes) == 0 {
		return nil, nil, errors.New("Video gốc đã dùng hết cách trộn mới. Hãy tải thêm video gốc.")
	}
	return pool, mixes, nil
}

// addVideos tạo loạt VideoProject cho các bài video; bộ dựng có sẵn sẽ làm lần lượt
func (h *ContentHandler) addVideos(tx *gorm.DB, p models.ContentPlan, pool []videoPart, mixes [][]int, items []models.ContentItem) error {
	size := videoRatios["9:16"]
	var songs []uint
	switch {
	case p.Music > 0:
		tx.Model(&models.VideoClip{}).Where("id = ? AND workspace_id = ? AND kind = ? AND status = ?", p.Music, p.WorkspaceID, "music", "ready").Pluck("id", &songs)
	case p.Music < 0:
		tx.Model(&models.VideoClip{}).Where("workspace_id = ? AND kind = ? AND status = ?", p.WorkspaceID, "music", "ready").Order("id").Pluck("id", &songs)
	}
	overlays := map[string]string{}
	var rows []models.VideoProject
	var owner []int
	title := cutRunes(p.Name, 120) + " " + h.now().In(loadTZ(autoDefaultTZ)).Format("02/01 15:04")
	for i := range items {
		if items[i].Kind != "video" || len(rows) >= len(mixes) {
			continue
		}
		n := len(rows)
		s := videoSpec{Ratio: "9:16", Fit: "blur", Enhance: true, Loudness: true, MusicVolume: 25}
		for _, k := range mixes[n] {
			s.Clips = append(s.Clips, pool[k])
		}
		if text := drawable(fontBold(), items[i].Headline); text != "" {
			b, err := hookPNG(text, size[0], size[1])
			if err != nil {
				return err
			}
			s.HookKey = strconv.Itoa(n)
			s.Clips[0].Text = text
			overlays[s.HookKey] = base64.StdEncoding.EncodeToString(b)
		}
		if len(songs) > 0 {
			s.MusicID = songs[n%len(songs)]
		}
		b, _ := json.Marshal(s)
		rows = append(rows, models.VideoProject{WorkspaceID: p.WorkspaceID, Title: fmt.Sprintf("%s #%d", title, n+1), SpecJSON: string(b),
			Status: "queued", PostMode: "none", PageIDsJSON: "[]", Caption: items[i].Caption})
		owner = append(owner, i)
	}
	text, _ := json.Marshal(overlays)
	batch := models.VideoBatch{WorkspaceID: p.WorkspaceID, Title: title, OverlaysJSON: string(text), Count: len(rows), PostMode: "none"}
	if err := tx.Create(&batch).Error; err != nil {
		return err
	}
	for i := range rows {
		rows[i].BatchID = batch.ID
	}
	if err := tx.CreateInBatches(&rows, 50).Error; err != nil {
		return err
	}
	for n, i := range owner {
		items[i].VideoProjectID = rows[n].ID
	}
	return nil
}

// syncVideos cập nhật bài video theo tình trạng dựng, và theo việc khách đã đăng / xoá video đó ở mục Tạo video
func (h *ContentHandler) syncVideos() {
	h.DB.Exec(`UPDATE content_items i SET status = CASE WHEN p.status = 'ready' THEN 'review' ELSE 'failed' END, error = p.error, updated_at = now()
		FROM video_projects p WHERE i.kind = 'video' AND i.status = 'making' AND p.id = i.video_project_id AND p.status IN ('ready', 'failed')`)
	h.DB.Exec(`UPDATE content_items i SET status = 'approved', scheduled_post_id = p.scheduled_post_id, updated_at = now()
		FROM video_projects p WHERE i.kind = 'video' AND i.status = 'review' AND p.id = i.video_project_id AND p.scheduled_post_id > 0`)
	h.DB.Exec(`UPDATE content_items i SET status = 'rejected', updated_at = now()
		WHERE i.kind = 'video' AND i.status IN ('making', 'review', 'failed') AND NOT EXISTS (SELECT 1 FROM video_projects p WHERE p.id = i.video_project_id)`)
}

// ---------------------------------------------------------------- Làm ảnh

func (h *ContentHandler) makeItem(it models.ContentItem) {
	set := func(v map[string]any) bool {
		return h.DB.Model(&models.ContentItem{}).Where("id = ? AND status = ?", it.ID, "making").Updates(v).RowsAffected > 0
	}
	fail := func(msg string) { set(map[string]any{"status": "failed", "error": cutRunes(msg, 400)}) }
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[content] làm ảnh cho bài %d gặp lỗi bất ngờ: %v", it.ID, r)
			fail("Lỗi hệ thống bất ngờ khi làm ảnh.")
		}
	}()
	if it.Attempts >= 3 {
		fail("Máy chủ khởi động lại giữa chừng nhiều lần nên đã dừng.")
		return
	}
	if !set(map[string]any{"attempts": it.Attempts + 1}) {
		return
	}
	photo, base, err := h.drawItem(it)
	if err != nil {
		if base > 0 {
			set(map[string]any{"base_photo_id": base})
		}
		fail(err.Error())
		return
	}
	if !set(map[string]any{"status": "review", "error": "", "photo_id": photo, "base_photo_id": base, "attempts": 0}) {
		// Khách bỏ bài trong lúc đang làm
		h.dropPhotos(photo)
		if base != it.BasePhotoID {
			h.dropPhotos(base)
		}
		return
	}
	h.dropPhotos(it.PhotoID)
}

func (h *ContentHandler) drawItem(it models.ContentItem) (photo, base uint, err error) {
	var p models.ContentPlan
	if err := h.DB.First(&p, it.PlanID).Error; err != nil {
		return 0, 0, errors.New("Kế hoạch đã bị xoá.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	var r contentRecipe
	_ = json.Unmarshal([]byte(it.RecipeJSON), &r)
	size := contentRatios[p.Ratio]
	art := postArt{Style: r.Style, Headline: it.Headline, CTA: p.CTA, Color: p.Color, W: size[0], H: size[1]}
	base = it.BasePhotoID
	if it.Kind == "ai" {
		var raw []byte
		if base > 0 {
			if raw, err = h.photoBytes(ctx, base, it.WorkspaceID); err != nil {
				return 0, base, err
			}
		} else {
			if raw, err = h.aiPhoto(ctx, p, it, r); err != nil {
				return 0, 0, err
			}
		}
		img, _, err := decodePhoto(raw)
		if err != nil {
			return 0, base, errors.New("AI trả về tệp không phải ảnh.")
		}
		if base == 0 {
			if b, err := encodeJPEG(img); err == nil {
				raw = b
			}
			saved, err := h.savePhoto(ctx, it.WorkspaceID, "ai", "", raw)
			if err != nil {
				return 0, 0, err
			}
			base = saved.ID
		}
		art.Photos = []image.Image{img}
	} else {
		for _, id := range r.Photos {
			raw, err := h.photoBytes(ctx, id, it.WorkspaceID)
			if err != nil {
				if len(art.Photos) > 0 {
					continue
				}
				return 0, 0, err
			}
			img, _, err := decodePhoto(raw)
			if err != nil {
				return 0, 0, errors.New("Không đọc được ảnh nguồn.")
			}
			art.Photos = append(art.Photos, img)
		}
	}
	img, err := art.render()
	if err != nil {
		return 0, base, err
	}
	b, err := encodeJPEG(img)
	if err != nil {
		return 0, base, err
	}
	out, err := h.savePhoto(ctx, it.WorkspaceID, "out", "", b)
	return out.ID, base, err
}

func (h *ContentHandler) aiPhoto(ctx context.Context, p models.ContentPlan, it models.ContentItem, r contentRecipe) ([]byte, error) {
	if contentImageKey() == "" {
		return nil, errors.New("Chưa bật tạo ảnh AI: máy chủ cần khoá GEMINI_IMAGE_API_KEY.")
	}
	if h.aiUsed(it.WorkspaceID) >= contentAILimit() {
		return nil, errors.New("Đã hết lượt tạo ảnh AI hôm nay.")
	}
	var ref []byte
	if len(r.Photos) > 0 {
		ref, _ = h.photoBytes(ctx, r.Photos[0], it.WorkspaceID)
	}
	h.countAI(it.WorkspaceID, 1) // tính trước: máy chủ có tắt giữa chừng thì phí vẫn nằm trong giới hạn
	raw, err := h.makeImage(ctx, contentImagePrompt(r.Scene, p.Brief, ref != nil), p.Ratio, ref)
	if err != nil {
		h.countAI(it.WorkspaceID, -1)
	}
	return raw, err
}

var errPhotoGone = errors.New("Ảnh nguồn không còn trong kho.")

func decodePhoto(b []byte) (image.Image, string, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, "", err
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width*cfg.Height > 24_000_000 { // giải nén tốn 4 byte mỗi điểm ảnh
		return nil, "", errors.New("ảnh quá lớn")
	}
	return image.Decode(bytes.NewReader(b))
}

// ---------------------------------------------------------------- Báo và dọn

func (h *ContentHandler) notifyReady() {
	var plans []models.ContentPlan
	h.DB.Where("notify_pending = ? AND NOT EXISTS (SELECT 1 FROM content_items i WHERE i.plan_id = content_plans.id AND i.status = 'making')", true).Find(&plans)
	for _, p := range plans {
		if h.DB.Model(&models.ContentPlan{}).Where("id = ? AND notify_pending = ?", p.ID, true).Update("notify_pending", false).RowsAffected == 0 {
			continue
		}
		var n int64
		h.DB.Model(&models.ContentItem{}).Where("plan_id = ? AND status = ?", p.ID, "review").Count(&n)
		if n == 0 || h.Notify == nil {
			continue
		}
		msg := fmt.Sprintf("Có %d bài chờ duyệt trong kế hoạch \"%s\".", n, p.Name)
		if h.Cfg != nil && h.Cfg.FrontendURL != "" {
			msg += "\n" + h.Cfg.FrontendURL + "/auto-content"
		}
		if err := h.Notify(int64(p.WorkspaceID), msg); err != nil {
			log.Printf("[content] không báo được Telegram cho kế hoạch %d: %v", p.ID, err)
		}
	}
}

func (h *ContentHandler) clean() {
	now := h.now()
	// Bài không ai duyệt trong 7 ngày
	var stale []models.ContentItem
	h.DB.Where("status IN ? AND updated_at < ?", []string{"review", "failed"}, now.Add(-contentReviewKeep)).Find(&stale)
	for _, it := range stale {
		if h.DB.Model(&models.ContentItem{}).Where("id = ? AND status = ?", it.ID, it.Status).Update("status", "expired").RowsAffected > 0 {
			h.dropFiles(it)
		}
	}
	// Tệp ảnh của bài đã đăng, hoặc đã bị gỡ khỏi lịch
	var posted []models.ContentItem
	h.DB.Raw(`SELECT i.* FROM content_items i LEFT JOIN scheduled_posts s ON s.id = i.scheduled_post_id
		WHERE i.status = 'approved' AND i.photo_id > 0 AND i.updated_at < ? AND (s.id IS NULL OR (s.status = 'published' AND s.updated_at < ?) OR (s.status IN ('failed', 'partial') AND s.updated_at < ?))`,
		now.Add(-contentPostedKeep), now.Add(-contentPostedKeep), now.Add(-contentReviewKeep)).Scan(&posted)
	for _, it := range posted {
		h.dropFiles(it)
	}
	h.DB.Where("status IN ? AND updated_at < ?", []string{"approved", "rejected", "expired"}, now.Add(-contentRowKeep)).Delete(&models.ContentItem{})
	h.DB.Where("day < ?", contentDay(now.Add(-contentRowKeep))).Delete(&models.ContentAIUse{})
}
