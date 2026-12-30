package handlers

// Tạo bài tự động (xem docs/auto-content.md): kế hoạch hằng ngày tạo sẵn ảnh AI, ảnh thường và video kèm chú thích, giờ đăng, Fanpage.
// Khách chỉ duyệt; bài được duyệt mới sinh ScheduledPost cho bộ lập lịch có sẵn. File này: API + lưu ảnh.
// Vòng nền: content_worker.go. Vẽ ảnh: content_draw.go. AI: content_ai.go.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"fb-multipage-crm/internal/config"
	"fb-multipage-crm/internal/models"
	"fb-multipage-crm/internal/storage"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	contentMaxPlans    = 20
	contentMaxPhotos   = 300
	contentMaxPhoto    = 5 << 20
	contentMaxAI       = 50 // mỗi ngày mỗi kế hoạch
	contentMaxImages   = 200
	contentMaxNoStore  = 50 // chưa có R2 / S3: ảnh nằm trong PostgreSQL nên giữ ít
	contentGap         = 20 * time.Minute
	contentMediaPrefix = "/api/v1/content/media/"
)

type ContentHandler struct {
	DB     *gorm.DB
	Cfg    *config.Config
	Store  *storage.Live // nil = ảnh lưu trong PostgreSQL
	Video  *VideoHandler
	Notify func(ws int64, text string) error // báo Telegram; nil = tắt

	ask          func(system, user string) (string, error)
	now          func() time.Time
	aiBase       string
	retryWait    time.Duration
	http         *http.Client
	anyWorkspace bool // test không tạo bảng người dùng
}

func NewContentHandler(db *gorm.DB, cfg *config.Config, ai *AIHandler, video *VideoHandler, store *storage.Live, notify func(int64, string) error) *ContentHandler {
	h := &ContentHandler{DB: db, Cfg: cfg, Store: store, Video: video, Notify: notify}
	if ai != nil {
		h.ask = func(system, user string) (string, error) { return ai.callUniversalChatAI(system, user, true) }
	}
	h.init()
	go h.loop()
	return h
}

func (h *ContentHandler) init() {
	_ = h.DB.AutoMigrate(&models.ContentPlan{}, &models.ContentItem{}, &models.ContentPhoto{}, &models.ContentAIUse{})
	h.now = time.Now
	h.aiBase = strings.TrimRight(firstNonEmpty(os.Getenv("GEMINI_IMAGE_BASE"), "https://generativelanguage.googleapis.com/v1beta"), "/")
	h.retryWait = 8 * time.Second
	h.http = &http.Client{Timeout: 4 * time.Minute}
}

// ---------------------------------------------------------------- Ảnh

func (h *ContentHandler) savePhoto(ctx context.Context, ws uint, kind, name string, b []byte) (models.ContentPhoto, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return models.ContentPhoto{}, errors.New("Không đọc được ảnh.")
	}
	p := models.ContentPhoto{WorkspaceID: ws, Kind: kind, Key: randomKeyPart(), FileName: name, Width: cfg.Width, Height: cfg.Height, Size: len(b)}
	if h.Store.Get() != nil {
		p.StorageKey = "content/" + p.Key + ".jpg"
		if err := h.Store.Get().Put(ctx, p.StorageKey, "image/jpeg", bytes.NewReader(b), int64(len(b))); err != nil {
			log.Printf("[content] tải ảnh lên kho lỗi: %v", err)
			return p, errors.New("Tải ảnh lên kho lưu trữ thất bại, hãy thử lại.")
		}
	} else {
		p.Data = b
	}
	if err := h.DB.Create(&p).Error; err != nil {
		if p.StorageKey != "" {
			_ = h.Store.Get().Delete(context.Background(), p.StorageKey)
		}
		return p, errors.New("Không lưu được ảnh.")
	}
	return p, nil
}

func (h *ContentHandler) photoBytes(ctx context.Context, id, ws uint) ([]byte, error) {
	var p models.ContentPhoto
	if h.DB.Where("id = ? AND workspace_id = ?", id, ws).Limit(1).Find(&p).RowsAffected == 0 {
		return nil, errPhotoGone
	}
	if p.StorageKey == "" || h.Store.Get() == nil {
		if len(p.Data) == 0 {
			return nil, errPhotoGone
		}
		return p.Data, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.Store.Get().PublicURL(p.StorageKey), nil)
	if err != nil {
		return nil, err
	}
	resp, err := h.http.Do(req)
	if err != nil {
		return nil, errors.New("Không tải được ảnh từ kho lưu trữ.")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("Không tải được ảnh từ kho lưu trữ.")
	}
	return io.ReadAll(io.LimitReader(resp.Body, 12<<20))
}

func (h *ContentHandler) dropPhotos(ids ...uint) {
	ids = slices.DeleteFunc(ids, func(id uint) bool { return id == 0 })
	if len(ids) == 0 {
		return
	}
	var rows []models.ContentPhoto
	h.DB.Omit("data").Where("id IN ?", ids).Find(&rows)
	for _, p := range rows {
		if p.StorageKey != "" && h.Store.Get() != nil {
			if err := h.Store.Get().Delete(context.Background(), p.StorageKey); err != nil {
				log.Printf("[content] không xoá được ảnh ở kho: %v", err)
				continue
			}
		}
		h.DB.Delete(&models.ContentPhoto{}, p.ID)
	}
}

// dropFiles xoá tệp của một bài. Video giữ lại dòng VideoProject để các lượt sau không trộn trùng.
func (h *ContentHandler) dropFiles(it models.ContentItem) {
	h.dropPhotos(it.PhotoID, it.BasePhotoID)
	h.DB.Model(&models.ContentItem{}).Where("id = ?", it.ID).UpdateColumns(map[string]any{"photo_id": 0, "base_photo_id": 0})
	if it.VideoProjectID == 0 || h.Video == nil {
		return
	}
	var p models.VideoProject
	// Đang chờ dựng thì khỏi dựng; đang dựng dở thì để dọn sau 7 ngày như các video hàng loạt khác
	h.DB.Model(&models.VideoProject{}).Where("id = ? AND status = ?", it.VideoProjectID, "queued").Updates(map[string]any{"status": "failed", "error": "Bài đã bị bỏ."})
	if h.DB.Omit("overlays_json").Where("id = ? AND workspace_id = ? AND scheduled_post_id = 0 AND status = ?", it.VideoProjectID, it.WorkspaceID, "ready").Limit(1).Find(&p).RowsAffected > 0 {
		h.Video.removeFile(p.Path, p.StorageKey)
		h.DB.Model(&models.VideoProject{}).Where("id = ?", p.ID).Updates(map[string]any{"path": "", "storage_key": ""})
	}
}

func (h *ContentHandler) photoURL(c *gin.Context, p models.ContentPhoto) string {
	if p.StorageKey != "" && h.Store.Get() != nil {
		return h.Store.Get().PublicURL(p.StorageKey)
	}
	return publicBaseURL(c) + contentMediaPrefix + p.Key + ".jpg"
}

var contentKeyRe = regexp.MustCompile(`^([0-9a-f]{20})\.jpg$`)

// Media GET /api/v1/content/media/:file — công khai (Facebook tải ảnh từ đây khi chưa có kho R2 / S3); địa chỉ không đoán được
func (h *ContentHandler) Media(c *gin.Context) {
	m := contentKeyRe.FindStringSubmatch(c.Param("file"))
	var p models.ContentPhoto
	if m == nil || h.DB.Where("key = ?", m[1]).Limit(1).Find(&p).RowsAffected == 0 || len(p.Data) == 0 {
		c.Status(http.StatusNotFound)
		return
	}
	c.Header("Cache-Control", "public, max-age=604800, immutable")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, "image/jpeg", p.Data)
}

// UploadPhoto POST /api/v1/content/photos (multipart, trường "file"; trình duyệt đã thu nhỏ và mã hoá JPEG)
func (h *ContentHandler) UploadPhoto(c *gin.Context) {
	ws := uint(wsID(c))
	var n int64
	h.DB.Model(&models.ContentPhoto{}).Where("workspace_id = ? AND kind = ?", ws, "source").Count(&n)
	if n >= contentMaxPhotos {
		videoErr(c, http.StatusBadRequest, "Kho ảnh đã đầy (tối đa 300 ảnh). Hãy xoá bớt ảnh không dùng.")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, contentMaxPhoto+(1<<16))
	fh, err := c.FormFile("file")
	if err != nil || fh.Size > contentMaxPhoto {
		videoErr(c, http.StatusBadRequest, "Ảnh không hợp lệ hoặc quá lớn (tối đa 5MB).")
		return
	}
	f, err := fh.Open()
	if err != nil {
		videoErr(c, http.StatusBadRequest, "Không đọc được ảnh.")
		return
	}
	defer f.Close()
	raw, err := io.ReadAll(f)
	if err != nil {
		videoErr(c, http.StatusBadRequest, "Không đọc được ảnh.")
		return
	}
	img, kind, err := decodePhoto(raw)
	if err != nil {
		videoErr(c, http.StatusBadRequest, "Không đọc được ảnh (chỉ nhận JPG, PNG).")
		return
	}
	if kind != "jpeg" {
		if raw, err = encodeJPEG(img); err != nil {
			videoErr(c, http.StatusBadRequest, "Không đọc được ảnh.")
			return
		}
	}
	p, err := h.savePhoto(c.Request.Context(), ws, "source", cleanFileName(fh.Filename), raw)
	if err != nil {
		videoErr(c, http.StatusInternalServerError, err.Error())
		return
	}
	p.URL = h.photoURL(c, p)
	c.JSON(http.StatusCreated, gin.H{"photo": p})
}

// DeletePhoto DELETE /api/v1/content/photos/:id
func (h *ContentHandler) DeletePhoto(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	var n int64
	h.DB.Model(&models.ContentPhoto{}).Where("id = ? AND workspace_id = ? AND kind = ?", id, wsID(c), "source").Count(&n)
	if n == 0 {
		videoErr(c, http.StatusNotFound, "Không tìm thấy ảnh.")
		return
	}
	h.dropPhotos(uint(id))
	c.JSON(http.StatusOK, gin.H{"message": "Đã xoá ảnh."})
}

// ---------------------------------------------------------------- Tổng quan + kế hoạch

type contentPlanOut struct {
	models.ContentPlan
	Styles   []string `json:"styles"`
	PhotoIDs []uint   `json:"photo_ids"`
	ClipIDs  []uint   `json:"clip_ids"`
	PageIDs  []string `json:"page_ids"`
	Making   int      `json:"making"`
	Review   int      `json:"review"`
}

func planOut(p models.ContentPlan) contentPlanOut {
	o := contentPlanOut{ContentPlan: p, Styles: []string{}, PhotoIDs: []uint{}, ClipIDs: []uint{}, PageIDs: []string{}}
	_ = json.Unmarshal([]byte(p.StylesJSON), &o.Styles)
	_ = json.Unmarshal([]byte(p.PhotoIDsJSON), &o.PhotoIDs)
	_ = json.Unmarshal([]byte(p.ClipIDsJSON), &o.ClipIDs)
	_ = json.Unmarshal([]byte(p.PageIDsJSON), &o.PageIDs)
	return o
}

// Overview GET /api/v1/content
func (h *ContentHandler) Overview(c *gin.Context) {
	ws := uint(wsID(c))
	var rows []models.ContentPlan
	h.DB.Omit("pool_json").Where("workspace_id = ?", ws).Order("id DESC").Find(&rows)
	var counts []struct {
		PlanID uint
		Status string
		N      int
	}
	h.DB.Raw("SELECT plan_id, status, COUNT(*) AS n FROM content_items WHERE workspace_id = ? GROUP BY 1, 2", ws).Scan(&counts)
	totals := map[string]int{}
	plans := make([]contentPlanOut, len(rows))
	for i, p := range rows {
		plans[i] = planOut(p)
	}
	for _, r := range counts {
		totals[r.Status] += r.N
		for i := range plans {
			if plans[i].ID == r.PlanID {
				switch r.Status {
				case "making":
					plans[i].Making = r.N
				case "review":
					plans[i].Review = r.N
				}
			}
		}
	}
	photos := []models.ContentPhoto{}
	h.DB.Omit("data").Where("workspace_id = ? AND kind = ?", ws, "source").Order("id DESC").Find(&photos)
	for i := range photos {
		photos[i].URL = h.photoURL(c, photos[i])
	}
	clips := []models.VideoClip{}
	h.DB.Where("workspace_id = ? AND status = ?", ws, "ready").Order("id DESC").Find(&clips)
	if h.Video != nil {
		for i := range clips {
			clips[i].URL = h.Video.fileURL(clips[i].Path, clips[i].StorageKey)
		}
	}
	pages := []models.FacebookPage{}
	h.DB.Where("workspace_id = ? AND is_connected = ?", ws, true).Order("name ASC").Find(&pages)
	var bots int64
	h.DB.Model(&models.AdAlert{}).Where("workspace_id = ? AND bot_name <> '' AND chat_id <> ''", ws).Count(&bots)
	c.JSON(http.StatusOK, gin.H{
		"plans": plans, "photos": photos, "clips": clips, "pages": pages, "counts": totals,
		"ai_image_engines": contentImageEngines(""), "ai_image_left": max(0, contentAILimit()-h.aiUsed(ws)), "ai_image_limit": contentAILimit(),
		"storage_ready": h.Store.Get() != nil, "telegram_ready": bots > 0,
	})
}

type contentPlanReq struct {
	models.ContentPlan
	Styles   []string `json:"styles"`
	PhotoIDs []uint   `json:"photo_ids"`
	ClipIDs  []uint   `json:"clip_ids"`
	PageIDs  []string `json:"page_ids"`
}

var contentColorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func uniq[T comparable](in []T) []T {
	seen, out := map[T]bool{}, []T{}
	for _, v := range in {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

// readPlan kiểm tra dữ liệu khách gửi và chép vào p; trả lỗi dễ hiểu hoặc ""
func (h *ContentHandler) readPlan(c *gin.Context, p *models.ContentPlan) string {
	var r contentPlanReq
	if err := c.ShouldBindJSON(&r); err != nil {
		return "Dữ liệu không hợp lệ."
	}
	ws := p.WorkspaceID
	p.Name = oneLine(r.Name, 120)
	p.Brief = cutRunes(strings.TrimSpace(r.Brief), 3000)
	p.Samples = cutRunes(strings.TrimSpace(r.Samples), 20000)
	p.CTA = oneLine(r.CTA, 60)
	p.Color = r.Color
	if !contentColorRe.MatchString(p.Color) {
		p.Color = "#059669"
	}
	if utf8.RuneCountInString(p.Brief) < 10 {
		return "Hãy mô tả sản phẩm hoặc chủ đề (ít nhất 10 ký tự)."
	}
	if p.Name == "" {
		p.Name = oneLine(p.Brief, 60)
	}
	if !intIn(r.AIImages, 0, contentMaxAI) || !intIn(r.Images, 0, contentMaxImages) || !intIn(r.Videos, 0, batchMaxDaily) {
		return "Số bài mỗi ngày không hợp lệ (tối đa 50 ảnh AI, 200 ảnh thường, 200 video)."
	}
	p.AIImages, p.Images, p.Videos = r.AIImages, r.Images, r.Videos
	total := p.AIImages + p.Images + p.Videos
	if total == 0 {
		return "Hãy chọn ít nhất 1 bài mỗi ngày."
	}
	if h.Store.Get() == nil && (p.AIImages+p.Images > contentMaxNoStore || p.Videos > batchMaxNoStore) {
		return "Chưa có kho lưu trữ (Cloudflare R2 / S3) nên mỗi ngày tối đa 50 ảnh và 20 video."
	}
	if _, ok := contentRatios[r.Ratio]; !ok {
		return "Khung hình không hợp lệ."
	}
	p.Ratio, p.UseRef = r.Ratio, r.UseRef
	if p.AIEngine = r.AIEngine; p.AIEngine != engineGemini && p.AIEngine != engineMuse {
		p.AIEngine = "" // tự chọn
	}
	styles := uniq(r.Styles)
	for _, s := range styles {
		if !slices.Contains(contentStyles, s) {
			return "Kiểu ảnh không hợp lệ."
		}
	}
	photos, clips, pages := uniq(r.PhotoIDs), uniq(r.ClipIDs), uniq(r.PageIDs)
	var n int64
	if h.DB.Model(&models.ContentPhoto{}).Where("id IN ? AND workspace_id = ? AND kind = ?", append([]uint{0}, photos...), ws, "source").Count(&n); int(n) != len(photos) {
		return "Có ảnh không còn trong kho."
	}
	if p.Images > 0 {
		if h.DB.Model(&models.ContentPhoto{}).Where("workspace_id = ? AND kind = ?", ws, "source").Count(&n); n == 0 {
			return "Hãy tải ít nhất 1 ảnh vào kho ảnh để làm ảnh thường."
		}
	}
	if len(clips) > batchMaxClips {
		return "Mỗi loạt dùng tối đa 20 video gốc."
	}
	mine := func() *gorm.DB {
		return h.DB.Model(&models.VideoClip{}).Where("workspace_id = ? AND kind <> ? AND status = ?", ws, "music", "ready")
	}
	if mine().Where("id IN ?", append([]uint{0}, clips...)).Count(&n); int(n) != len(clips) {
		return "Có đoạn video không còn trong thư viện."
	}
	if p.Videos > 0 {
		if mine().Count(&n); n == 0 {
			return "Chưa có video gốc. Hãy tải lên ở mục Tạo video."
		}
		if !intIn(r.VideoSeconds, 5, 90) {
			return "Độ dài video không hợp lệ."
		}
	}
	if r.Music > 0 {
		if h.DB.Model(&models.VideoClip{}).Where("id = ? AND workspace_id = ? AND kind = ? AND status = ?", r.Music, ws, "music", "ready").Count(&n); n == 0 {
			return "Không tìm thấy nhạc nền đã chọn."
		}
	}
	p.VideoSeconds, p.VideoMute, p.Music = r.VideoSeconds, r.VideoMute, max(r.Music, -1)
	if len(pages) == 0 {
		return "Vui lòng chọn ít nhất 1 Fanpage để đăng."
	}
	if h.DB.Model(&models.FacebookPage{}).Where("page_id IN ? AND workspace_id = ? AND is_connected = ?", pages, ws, true).Count(&n); int(n) != len(pages) {
		return "Có Fanpage không hợp lệ hoặc đã ngắt kết nối."
	}
	p.Spread = r.Spread
	room := batchPerPage
	if p.Spread {
		room *= len(pages)
	}
	if total > room {
		return "Mỗi Fanpage đăng tối đa 25 bài mỗi ngày. Hãy giảm số bài hoặc chia đều cho nhiều Fanpage hơn."
	}
	if !intIn(r.FromHour, 0, 23) || !intIn(r.ToHour, r.FromHour+1, 24) || !intIn(r.MakeHour, 0, 23) {
		return "Khung giờ đăng không hợp lệ."
	}
	p.FromHour, p.ToHour, p.MakeHour = r.FromHour, r.ToHour, r.MakeHour
	js := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	p.StylesJSON, p.PhotoIDsJSON, p.ClipIDsJSON, p.PageIDsJSON = js(styles), js(photos), js(clips), js(pages)
	p.Active, p.Notify, p.RunNow = r.Active, r.Notify, r.RunNow
	p.NextRunAt = nil
	if p.Active {
		t := nextAlertRun(h.now(), p.MakeHour, autoDefaultTZ)
		p.NextRunAt = &t
	}
	return ""
}

func (h *ContentHandler) loadPlan(c *gin.Context) (models.ContentPlan, bool) {
	var p models.ContentPlan
	id, _ := strconv.Atoi(c.Param("id"))
	if id <= 0 || h.DB.Where("id = ? AND workspace_id = ?", id, wsID(c)).Limit(1).Find(&p).RowsAffected == 0 {
		videoErr(c, http.StatusNotFound, "Không tìm thấy kế hoạch.")
		return p, false
	}
	return p, true
}

func planSaved(p models.ContentPlan) string {
	if p.RunNow {
		return "Đã lưu. Hệ thống đang tạo bài, xong sẽ hiện ở mục Chờ duyệt."
	}
	return "Đã lưu kế hoạch."
}

// CreatePlan POST /api/v1/content/plans
func (h *ContentHandler) CreatePlan(c *gin.Context) {
	p := models.ContentPlan{WorkspaceID: uint(wsID(c))}
	var n int64
	if h.DB.Model(&models.ContentPlan{}).Where("workspace_id = ?", p.WorkspaceID).Count(&n); n >= contentMaxPlans {
		videoErr(c, http.StatusBadRequest, "Đã đạt số kế hoạch tối đa. Hãy xoá bớt kế hoạch cũ.")
		return
	}
	if msg := h.readPlan(c, &p); msg != "" {
		videoErr(c, http.StatusBadRequest, msg)
		return
	}
	if err := h.DB.Create(&p).Error; err != nil {
		videoErr(c, http.StatusInternalServerError, "Không lưu được kế hoạch.")
		return
	}
	contentWake.Wake()
	c.JSON(http.StatusCreated, gin.H{"message": planSaved(p), "plan": planOut(p)})
}

// UpdatePlan PUT /api/v1/content/plans/:id
func (h *ContentHandler) UpdatePlan(c *gin.Context) {
	p, ok := h.loadPlan(c)
	if !ok {
		return
	}
	if msg := h.readPlan(c, &p); msg != "" {
		videoErr(c, http.StatusBadRequest, msg)
		return
	}
	// Không ghi đè các cột của vòng nền (đang chạy dở, kho đoạn...)
	if err := h.DB.Omit("workspace_id", "running", "run_attempts", "notify_pending", "last_run_at", "last_error", "pool_json", "pool_sig", "created_at").Save(&p).Error; err != nil {
		videoErr(c, http.StatusInternalServerError, "Không lưu được kế hoạch.")
		return
	}
	contentWake.Wake()
	c.JSON(http.StatusOK, gin.H{"message": planSaved(p), "plan": planOut(p)})
}

// SwitchPlan POST /api/v1/content/plans/:id/active {active}
func (h *ContentHandler) SwitchPlan(c *gin.Context) {
	p, ok := h.loadPlan(c)
	if !ok {
		return
	}
	var r struct {
		Active bool `json:"active"`
	}
	if err := c.ShouldBindJSON(&r); err != nil {
		videoErr(c, http.StatusBadRequest, "Dữ liệu không hợp lệ.")
		return
	}
	upd := map[string]any{"active": r.Active, "next_run_at": nil}
	msg := "Đã tắt tự chạy. Bài đã duyệt vẫn đăng theo lịch."
	if r.Active {
		upd["next_run_at"] = nextAlertRun(h.now(), p.MakeHour, autoDefaultTZ)
		msg = "Đã bật tự chạy mỗi ngày."
	}
	h.DB.Model(&models.ContentPlan{}).Where("id = ?", p.ID).Updates(upd)
	contentWake.Wake()
	c.JSON(http.StatusOK, gin.H{"message": msg})
}

// RunPlan POST /api/v1/content/plans/:id/run — tạo thêm một lượt ngay
func (h *ContentHandler) RunPlan(c *gin.Context) {
	p, ok := h.loadPlan(c)
	if !ok {
		return
	}
	var making int64
	h.DB.Model(&models.ContentItem{}).Where("plan_id = ? AND status = ?", p.ID, "making").Count(&making)
	if p.Running || p.RunNow || making > 0 {
		videoErr(c, http.StatusBadRequest, "Kế hoạch này đang tạo bài, hãy đợi xong.")
		return
	}
	h.DB.Model(&models.ContentPlan{}).Where("id = ?", p.ID).Update("run_now", true)
	contentWake.Wake()
	c.JSON(http.StatusOK, gin.H{"message": "Đang tạo bài, xong sẽ hiện ở mục Chờ duyệt."})
}

// DeletePlan DELETE /api/v1/content/plans/:id — bỏ các bài chưa duyệt, giữ bài đã duyệt
func (h *ContentHandler) DeletePlan(c *gin.Context) {
	p, ok := h.loadPlan(c)
	if !ok {
		return
	}
	if p.Running {
		videoErr(c, http.StatusBadRequest, "Kế hoạch này đang tạo bài, hãy đợi xong.")
		return
	}
	if err := h.DB.Delete(&models.ContentPlan{}, p.ID).Error; err != nil {
		videoErr(c, http.StatusInternalServerError, "Không xoá được kế hoạch.")
		return
	}
	var items []models.ContentItem
	h.DB.Where("plan_id = ? AND status IN ?", p.ID, []string{"making", "review", "failed"}).Find(&items)
	h.DB.Model(&models.ContentItem{}).Where("plan_id = ? AND status IN ?", p.ID, []string{"making", "review", "failed"}).Update("status", "rejected")
	go func() {
		for _, it := range items {
			h.dropFiles(it)
		}
	}()
	c.JSON(http.StatusOK, gin.H{"message": "Đã xoá kế hoạch và các bài chưa duyệt. Bài đã duyệt vẫn đăng theo lịch."})
}

// ---------------------------------------------------------------- Bài chờ duyệt

type contentItemOut struct {
	models.ContentItem
	PageIDs    []string `json:"page_ids"`
	URL        string   `json:"url"`
	PlanName   string   `json:"plan_name"`
	PostStatus string   `json:"post_status"` // rỗng = không còn trong lịch
	PostError  string   `json:"post_error"`
	Seconds    float64  `json:"seconds"`
	Progress   int      `json:"progress"`
}

func (h *ContentHandler) itemsOut(c *gin.Context, rows []models.ContentItem) []contentItemOut {
	var photoIDs, projIDs, postIDs, planIDs = []uint{0}, []uint{0}, []uint{0}, []uint{0}
	for _, it := range rows {
		photoIDs, projIDs = append(photoIDs, it.PhotoID), append(projIDs, it.VideoProjectID)
		postIDs, planIDs = append(postIDs, it.ScheduledPostID), append(planIDs, it.PlanID)
	}
	var photos []models.ContentPhoto
	h.DB.Omit("data").Where("id IN ?", photoIDs).Find(&photos)
	var projects []models.VideoProject
	h.DB.Omit("overlays_json", "spec_json").Where("id IN ?", projIDs).Find(&projects)
	var posts []models.ScheduledPost
	h.DB.Where("id IN ?", postIDs).Find(&posts)
	var plans []models.ContentPlan
	h.DB.Select("id", "name").Where("id IN ?", planIDs).Find(&plans)
	out := make([]contentItemOut, 0, len(rows))
	for _, it := range rows {
		o := contentItemOut{ContentItem: it, PageIDs: []string{}}
		_ = json.Unmarshal([]byte(it.PageIDsJSON), &o.PageIDs)
		for _, p := range photos {
			if p.ID == it.PhotoID {
				o.URL = h.photoURL(c, p)
			}
		}
		for _, p := range projects {
			if p.ID == it.VideoProjectID {
				o.Seconds, o.Progress = float64(p.DurationMs)/1000, p.Progress
				if p.Status == "ready" && h.Video != nil {
					o.URL = h.Video.fileURL(p.Path, p.StorageKey)
				}
			}
		}
		for _, p := range plans {
			if p.ID == it.PlanID {
				o.PlanName = p.Name
			}
		}
		for _, p := range posts {
			if p.ID == it.ScheduledPostID {
				o.PostStatus = p.Status
				var rs []pagePublishResult
				_ = json.Unmarshal([]byte(p.PublishResults), &rs)
				for _, r := range rs {
					if r.Error != "" {
						o.PostError = r.Error
						break
					}
				}
			}
		}
		out = append(out, o)
	}
	return out
}

// ListItems GET /api/v1/content/items?status=review|making|approved|failed&kind=&plan=&page=
func (h *ContentHandler) ListItems(c *gin.Context) {
	h.syncVideos()
	const size = 24
	status := c.DefaultQuery("status", "review")
	q := h.DB.Model(&models.ContentItem{}).Where("workspace_id = ? AND status = ?", wsID(c), status)
	if k := c.Query("kind"); k != "" {
		q = q.Where("kind = ?", k)
	}
	if id, _ := strconv.Atoi(c.Query("plan")); id > 0 {
		q = q.Where("plan_id = ?", id)
	}
	var total, maxID int64
	q.Session(&gorm.Session{}).Count(&total)
	q.Session(&gorm.Session{}).Select("COALESCE(MAX(id), 0)").Scan(&maxID)
	order := "scheduled_at ASC, id ASC"
	if status == "approved" {
		order = "scheduled_at DESC, id DESC"
	}
	page, _ := strconv.Atoi(c.Query("page"))
	page = min(max(page, 1), 1000)
	var rows []models.ContentItem
	q.Session(&gorm.Session{}).Order(order).Offset((page - 1) * size).Limit(size).Find(&rows)
	c.JSON(http.StatusOK, gin.H{"items": h.itemsOut(c, rows), "total": total, "page_size": size, "max_id": maxID})
}

func (h *ContentHandler) loadItem(c *gin.Context) (models.ContentItem, bool) {
	var it models.ContentItem
	id, _ := strconv.Atoi(c.Param("id"))
	if id <= 0 || h.DB.Where("id = ? AND workspace_id = ?", id, wsID(c)).Limit(1).Find(&it).RowsAffected == 0 {
		videoErr(c, http.StatusNotFound, "Không tìm thấy bài.")
		return it, false
	}
	return it, true
}

func (h *ContentHandler) sendItem(c *gin.Context, id uint, msg string) {
	var it models.ContentItem
	h.DB.First(&it, id)
	c.JSON(http.StatusOK, gin.H{"message": msg, "item": h.itemsOut(c, []models.ContentItem{it})[0]})
}

// UpdateItem PUT /api/v1/content/items/:id {caption, scheduled_at, headline} — sửa trước khi duyệt; đổi chữ trên ảnh thì vẽ lại
func (h *ContentHandler) UpdateItem(c *gin.Context) {
	it, ok := h.loadItem(c)
	if !ok {
		return
	}
	var r struct {
		Caption     *string `json:"caption"`
		Headline    *string `json:"headline"`
		ScheduledAt *string `json:"scheduled_at"`
	}
	if err := c.ShouldBindJSON(&r); err != nil {
		videoErr(c, http.StatusBadRequest, "Dữ liệu không hợp lệ.")
		return
	}
	upd, msg := map[string]any{}, "Đã lưu."
	if r.Caption != nil {
		upd["caption"], upd["note"] = cutRunes(strings.TrimSpace(*r.Caption), autoCaptionMax), ""
	}
	if r.ScheduledAt != nil {
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(*r.ScheduledAt))
		if err != nil || t.After(h.now().AddDate(0, 3, 0)) {
			videoErr(c, http.StatusBadRequest, "Hãy chọn giờ đăng.")
			return
		}
		if t.Before(h.now()) {
			videoErr(c, http.StatusBadRequest, "Giờ đăng đã qua, hãy chọn giờ khác.")
			return
		}
		upd["scheduled_at"] = t
	}
	if r.Headline != nil && it.Kind != "video" {
		if s := oneLine(*r.Headline, 120); s != it.Headline {
			upd["headline"], upd["status"], upd["attempts"] = s, "making", 0
			msg = "Đang vẽ lại ảnh."
		}
	}
	if len(upd) == 0 {
		h.sendItem(c, it.ID, msg)
		return
	}
	if h.DB.Model(&models.ContentItem{}).Where("id = ? AND status = ?", it.ID, "review").Updates(upd).RowsAffected == 0 {
		videoErr(c, http.StatusConflict, "Bài này không còn ở trạng thái chờ duyệt.")
		return
	}
	contentWake.Wake()
	h.sendItem(c, it.ID, msg)
}

// RedoItem POST /api/v1/content/items/:id/redo — làm lại: ảnh AI tạo ảnh mới, ảnh thường đổi kiểu, video dựng lại
func (h *ContentHandler) RedoItem(c *gin.Context) {
	it, ok := h.loadItem(c)
	if !ok {
		return
	}
	if it.Status != "review" && it.Status != "failed" {
		videoErr(c, http.StatusConflict, "Bài này không còn ở trạng thái chờ duyệt.")
		return
	}
	upd := map[string]any{"status": "making", "attempts": 0, "error": ""}
	switch it.Kind {
	case "video":
		if h.DB.Model(&models.VideoProject{}).Where("id = ? AND status IN ?", it.VideoProjectID, []string{"ready", "failed"}).Updates(map[string]any{"status": "queued", "attempts": 0, "progress": 0, "error": ""}).RowsAffected == 0 {
			videoErr(c, http.StatusConflict, "Video đang được dựng.")
			return
		}
	case "ai":
		if h.aiUsed(it.WorkspaceID) >= contentAILimit() {
			videoErr(c, http.StatusTooManyRequests, "Đã hết lượt tạo ảnh AI hôm nay.")
			return
		}
		upd["base_photo_id"] = 0
	default:
		var p models.ContentPlan
		h.DB.First(&p, it.PlanID)
		var r contentRecipe
		_ = json.Unmarshal([]byte(it.RecipeJSON), &r)
		var styles []string
		_ = json.Unmarshal([]byte(p.StylesJSON), &styles)
		if len(styles) == 0 {
			styles = contentStyles
		}
		r.Style = styles[(slices.Index(styles, r.Style)+1)%len(styles)]
		if r.Style == "collage" && len(r.Photos) < 2 {
			for _, id := range h.sourcePhotos(p) {
				if !slices.Contains(r.Photos, id) && len(r.Photos) < 4 {
					r.Photos = append(r.Photos, id)
				}
			}
		}
		b, _ := json.Marshal(r)
		upd["recipe_json"] = string(b)
	}
	if h.DB.Model(&models.ContentItem{}).Where("id = ? AND status = ?", it.ID, it.Status).Updates(upd).RowsAffected > 0 && it.Kind == "ai" {
		h.dropPhotos(it.BasePhotoID)
	}
	contentWake.Wake()
	videoWake.Wake()
	h.sendItem(c, it.ID, "Đang làm lại.")
}

type contentPick struct {
	IDs   []uint `json:"ids"`
	All   bool   `json:"all"`
	MaxID uint   `json:"max_id"` // "Duyệt tất cả" không gồm bài sinh ra sau khi khách mở trang
	Kind  string `json:"kind"`
	Plan  uint   `json:"plan"`
}

func (h *ContentHandler) pickItems(c *gin.Context, statuses ...string) ([]models.ContentItem, bool) {
	var r contentPick
	if err := c.ShouldBindJSON(&r); err != nil || (!r.All && len(r.IDs) == 0) || len(r.IDs) > 500 || (r.All && r.MaxID == 0) {
		videoErr(c, http.StatusBadRequest, "Dữ liệu không hợp lệ.")
		return nil, false
	}
	q := h.DB.Where("workspace_id = ? AND status IN ?", wsID(c), statuses)
	if r.All {
		q = q.Where("id <= ?", r.MaxID)
		if r.Kind != "" {
			q = q.Where("kind = ?", r.Kind)
		}
		if r.Plan > 0 {
			q = q.Where("plan_id = ?", r.Plan)
		}
	} else {
		q = q.Where("id IN ?", r.IDs)
	}
	var rows []models.ContentItem
	q.Order("scheduled_at ASC, id ASC").Limit(500).Find(&rows)
	return rows, true
}

// freeSlot: giờ hẹn đã qua thì tìm chỗ trống gần nhất trong khung giờ, cách mọi bài khác của cùng Fanpage ít nhất contentGap
func freeSlot(at, now time.Time, taken []time.Time, from, to int) time.Time {
	if at.After(now.Add(2 * time.Minute)) {
		return at
	}
	loc := loadTZ(autoDefaultTZ)
	t := now.Add(5 * time.Minute)
	for i := 0; i < 5000; i++ {
		l := t.In(loc)
		if l.Hour() < from {
			t = time.Date(l.Year(), l.Month(), l.Day(), from, 0, 0, 0, loc)
		} else if l.Hour() >= to {
			t = time.Date(l.Year(), l.Month(), l.Day()+1, from, 0, 0, 0, loc)
		}
		hit := false
		for _, x := range taken {
			if d := t.Sub(x); d < contentGap && d > -contentGap {
				t, hit = x.Add(contentGap), true
				break
			}
		}
		if !hit {
			if l := t.In(loc); l.Hour() >= from && l.Hour() < to {
				break
			}
		}
	}
	return t
}

// takenTimes: giờ của mọi bài đang chờ hoặc vừa đăng có chung Fanpage
func (h *ContentHandler) takenTimes(ws uint, pages []string) []time.Time {
	var posts []models.ScheduledPost
	h.DB.Select("page_ids_json", "scheduled_at").Where("workspace_id = ? AND status <> ? AND scheduled_at > ?", ws, "failed", h.now().Add(-contentGap)).Order("scheduled_at").Find(&posts)
	var out []time.Time
	for _, p := range posts {
		var ids []string
		_ = json.Unmarshal([]byte(p.PageIDsJSON), &ids)
		if slices.ContainsFunc(ids, func(id string) bool { return slices.Contains(pages, id) }) {
			out = append(out, p.ScheduledAt)
		}
	}
	return out
}

func (h *ContentHandler) approve(c *gin.Context, it models.ContentItem) error {
	if strings.TrimSpace(it.Caption) == "" {
		return errors.New("Hãy viết chú thích trước khi duyệt.")
	}
	var want []string
	_ = json.Unmarshal([]byte(it.PageIDsJSON), &want)
	var pages []models.FacebookPage
	h.DB.Where("page_id IN ? AND workspace_id = ? AND is_connected = ?", append(want, ""), it.WorkspaceID, true).Find(&pages)
	if len(pages) == 0 {
		return errors.New("Fanpage đã ngắt kết nối.")
	}
	ids, names := []string{}, []string{}
	for _, p := range pages {
		ids, names = append(ids, p.PageID), append(names, p.Name)
	}
	from, to := 0, 24
	var plan models.ContentPlan
	if h.DB.Select("from_hour", "to_hour").Where("id = ?", it.PlanID).Limit(1).Find(&plan).RowsAffected > 0 {
		from, to = plan.FromHour, plan.ToHour
	}
	at := freeSlot(it.ScheduledAt, h.now(), h.takenTimes(it.WorkspaceID, ids), from, to)
	// Nhận bài trước: bấm hai lần hoặc hai người cùng duyệt cũng chỉ sinh một bài đăng
	claim := func(tx *gorm.DB, post uint) error {
		if tx.Model(&models.ContentItem{}).Where("id = ? AND status = ?", it.ID, "review").Updates(map[string]any{"status": "approved", "scheduled_at": at, "scheduled_post_id": post}).RowsAffected == 0 {
			return errors.New("Bài này không còn ở trạng thái chờ duyệt.")
		}
		return nil
	}
	if it.Kind == "video" {
		var p models.VideoProject
		if h.Video == nil || h.DB.Omit("overlays_json").Where("id = ? AND workspace_id = ?", it.VideoProjectID, it.WorkspaceID).Limit(1).Find(&p).RowsAffected == 0 ||
			p.Status != "ready" || h.Video.fileURL(p.Path, p.StorageKey) == "" {
			return errors.New("Tệp video không còn trên máy chủ. Hãy bấm làm lại.")
		}
		if err := claim(h.DB, 0); err != nil {
			return err
		}
		p.Caption, p.PageIDsJSON, p.PostMode, p.ScheduledAt = it.Caption, jsonList(ids), "schedule", &at
		if err := h.Video.schedulePost(&p); err != nil {
			h.DB.Model(&models.ContentItem{}).Where("id = ?", it.ID).Update("status", "review")
			return errors.New("Không tạo được bài đăng: " + err.Error())
		}
		return h.DB.Model(&models.ContentItem{}).Where("id = ?", it.ID).Update("scheduled_post_id", p.ScheduledPostID).Error
	}
	var photo models.ContentPhoto
	if h.DB.Omit("data").Where("id = ? AND workspace_id = ?", it.PhotoID, it.WorkspaceID).Limit(1).Find(&photo).RowsAffected == 0 {
		return errors.New("Ảnh không còn trên máy chủ. Hãy bấm làm lại.")
	}
	return h.DB.Transaction(func(tx *gorm.DB) error {
		post := models.ScheduledPost{WorkspaceID: it.WorkspaceID, Content: it.Caption, MediaType: "image", MediaURL: h.photoURL(c, photo),
			PageIDsJSON: jsonList(ids), PageNamesJSON: jsonList(names), ScheduledAt: at, Status: "pending"}
		if err := tx.Create(&post).Error; err != nil {
			return errors.New("Không tạo được bài đăng.")
		}
		return claim(tx, post.ID)
	})
}

// ApproveItems POST /api/v1/content/items/approve {ids | all, max_id, kind, plan}
func (h *ContentHandler) ApproveItems(c *gin.Context) {
	rows, ok := h.pickItems(c, "review")
	if !ok {
		return
	}
	done, last := 0, ""
	for _, it := range rows {
		if err := h.approve(c, it); err != nil {
			last = err.Error()
			continue
		}
		done++
	}
	if done > 0 {
		schedulerWake.Wake()
	}
	if done == 0 {
		videoErr(c, http.StatusBadRequest, firstNonEmpty(last, "Bài này không còn ở trạng thái chờ duyệt."))
		return
	}
	msg := fmt.Sprintf("Đã duyệt %d bài, hệ thống sẽ tự đăng đúng giờ.", done)
	if n := len(rows) - done; n > 0 {
		msg = fmt.Sprintf("Đã duyệt %d bài. Còn %d bài chưa duyệt được: %s", done, n, last)
	}
	c.JSON(http.StatusOK, gin.H{"message": msg, "approved": done, "skipped": len(rows) - done})
}

// RejectItems POST /api/v1/content/items/reject {ids | all...}
func (h *ContentHandler) RejectItems(c *gin.Context) {
	rows, ok := h.pickItems(c, "review", "failed")
	if !ok {
		return
	}
	var gone []models.ContentItem
	for _, it := range rows {
		if h.DB.Model(&models.ContentItem{}).Where("id = ? AND status = ?", it.ID, it.Status).Update("status", "rejected").RowsAffected > 0 {
			gone = append(gone, it)
		}
	}
	go func() {
		for _, it := range gone {
			h.dropFiles(it)
		}
	}()
	c.JSON(http.StatusOK, gin.H{"message": fmt.Sprintf("Đã bỏ %d bài.", len(gone))})
}

// UndoItem POST /api/v1/content/items/:id/undo — huỷ duyệt khi bài chưa đăng, đưa về chờ duyệt
func (h *ContentHandler) UndoItem(c *gin.Context) {
	it, ok := h.loadItem(c)
	if !ok {
		return
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var left int64
		tx.Where("id = ? AND workspace_id = ? AND status = ?", it.ScheduledPostID, it.WorkspaceID, "pending").Delete(&models.ScheduledPost{})
		if tx.Model(&models.ScheduledPost{}).Where("id = ?", it.ScheduledPostID).Count(&left); left > 0 {
			return errors.New("Bài đang được đăng hoặc đã đăng nên không huỷ duyệt được.")
		}
		if it.VideoProjectID > 0 {
			if err := tx.Model(&models.VideoProject{}).Where("id = ?", it.VideoProjectID).Updates(map[string]any{"scheduled_post_id": 0, "post_mode": "none"}).Error; err != nil {
				return err
			}
		}
		if tx.Model(&models.ContentItem{}).Where("id = ? AND status = ?", it.ID, "approved").Updates(map[string]any{"status": "review", "scheduled_post_id": 0}).RowsAffected == 0 {
			return errors.New("Bài này chưa được duyệt.")
		}
		return nil
	})
	if err != nil {
		videoErr(c, http.StatusBadRequest, err.Error())
		return
	}
	h.sendItem(c, it.ID, "Đã huỷ duyệt, bài sẽ không tự đăng.")
}
