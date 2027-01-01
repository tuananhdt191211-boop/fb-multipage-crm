package handlers

// Tạo video (xem docs/video-studio.md): khách tải video lên, cắt ghép (và / hoặc tạo cảnh bằng AI), máy chủ dựng thành một MP4
// rồi — nếu khách chọn — tự tạo bài hẹn giờ cho bộ lập lịch đăng Fanpage có sẵn (PostHandler).
// File này: API + vòng dựng nền. Phần ffmpeg ở video_render.go, phần AI ở video_ai.go.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"fb-multipage-crm/internal/config"
	"fb-multipage-crm/internal/models"
	"fb-multipage-crm/internal/storage"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	videoDir          = "uploads/videos"
	videoMaxClipBytes = 150 << 20
	videoMaxMusic     = 20 << 20
	videoMaxSource    = 15 * 60 // giây, mỗi tệp tải lên
	videoMaxTotal     = 180     // giây, video thành phẩm
	videoMaxParts     = 12
	videoMaxClips     = 40 // số tệp nguồn lưu cùng lúc mỗi khách
	videoMaxProjects  = 30
	videoRenderLimit  = 20 * time.Minute
)

var videoRatios = map[string][2]int{"9:16": {720, 1280}, "1:1": {720, 720}, "4:5": {720, 900}, "16:9": {1280, 720}}

var videoWake = newWaker()

type VideoHandler struct {
	DB    *gorm.DB
	Cfg   *config.Config
	AI    *AIHandler
	Store *storage.S3 // nil = chỉ lưu trên ổ đĩa máy chủ (mất khi deploy lại)

	aiBase    string // địa chỉ Gemini API (test trỏ sang máy chủ giả)
	aiWait    time.Duration
	aiSlots   chan struct{}
	voiceSlot chan struct{}
	dlClient  *http.Client

	heavy sync.Mutex // mỗi lúc chỉ một việc ffmpeg nặng (dựng hoặc xem video cho AI) để không hết bộ nhớ
	plans videoPlans
	batch batchState
}

func NewVideoHandler(db *gorm.DB, cfg *config.Config, ai *AIHandler, store *storage.S3) *VideoHandler {
	h := &VideoHandler{DB: db, Cfg: cfg, AI: ai, Store: store}
	h.init()
	go h.loop()
	return h
}

func (h *VideoHandler) init() {
	_ = h.DB.AutoMigrate(&models.VideoClip{}, &models.VideoProject{}, &models.VideoBatch{}, &models.ScheduledPost{})
	h.aiBase = "https://generativelanguage.googleapis.com/v1beta"
	h.aiWait = 5 * time.Second
	h.aiSlots = make(chan struct{}, 2)
	h.voiceSlot = make(chan struct{}, 1)
	h.dlClient = newSafeHTTPClient(5 * time.Minute)
}

// ---------------------------------------------------------------- Dữ liệu dựng

type videoPart struct {
	ClipID  uint    `json:"clip_id"`
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
	Speed   float64 `json:"speed"`
	Mute    bool    `json:"mute"`
	Text    string  `json:"text"`     // giữ lại để mở sửa tiếp; hình chữ thật nằm ở OverlaysJSON
	TextPos string  `json:"text_pos"` // top | middle | bottom
	Style   string  `json:"style,omitempty"`
	Role    string  `json:"role,omitempty"` // tạo hàng loạt: open | end | rỗng
}

type videoSpec struct {
	Ratio       string      `json:"ratio"`
	Fit         string      `json:"fit"` // blur | cover
	Clips       []videoPart `json:"clips"`
	Fade        bool        `json:"fade"`
	CutSilence  bool        `json:"cut_silence"`
	Enhance     bool        `json:"enhance"`
	Loudness    bool        `json:"loudness"`
	VoiceID     uint        `json:"voice_id,omitempty"`
	VoiceVolume int         `json:"voice_volume,omitempty"`
	Script      string      `json:"script,omitempty"`
	MusicID     uint        `json:"music_id"`
	MusicVolume int         `json:"music_volume"`       // 0–100
	HookKey     string      `json:"hook_key,omitempty"` // tạo hàng loạt: chữ mở đầu nằm ở VideoBatch.OverlaysJSON
}

type videoProjectReq struct {
	Title       string            `json:"title"`
	Spec        videoSpec         `json:"spec"`
	Overlays    map[string]string `json:"overlays"` // chỉ số đoạn → PNG base64
	Caption     string            `json:"caption"`
	PostMode    string            `json:"post_mode"`
	PageIDs     []string          `json:"page_ids"`
	ScheduledAt string            `json:"scheduled_at"`
}

type videoProjectOut struct {
	models.VideoProject
	Spec       videoSpec `json:"spec"`
	PageIDs    []string  `json:"page_ids"`
	URL        string    `json:"url"`         // rỗng khi chưa dựng xong hoặc tệp không còn trên máy chủ
	PostStatus string    `json:"post_status"` // trạng thái ScheduledPost, rỗng = chưa có bài đăng
	PostError  string    `json:"post_error"`
}

func (h *VideoHandler) fileURL(path, key string) string {
	if key != "" && h.Store != nil {
		return h.Store.PublicURL(key)
	}
	if path != "" {
		if _, err := os.Stat(path); err == nil {
			return "/" + path
		}
	}
	return ""
}

func videoErr(c *gin.Context, code int, msg string) { c.JSON(code, gin.H{"error": msg}) }

// ---------------------------------------------------------------- API: danh sách

// List GET /api/v1/videos — thư viện tệp nguồn, các video đã dựng, Fanpage chọn được, tình trạng hệ thống
func (h *VideoHandler) List(c *gin.Context) {
	ws := wsID(c)
	clips := []models.VideoClip{}
	h.DB.Where("workspace_id = ? AND status <> ?", ws, "deleted").Order("id DESC").Find(&clips)
	for i := range clips {
		clips[i].URL = h.fileURL(clips[i].Path, clips[i].StorageKey)
	}
	var projects []models.VideoProject
	h.DB.Omit("overlays_json").Where("workspace_id = ? AND batch_id = 0", ws).Order("id DESC").Find(&projects)
	out := make([]videoProjectOut, 0, len(projects))
	for _, p := range projects {
		out = append(out, h.projectOut(p))
	}
	pages := []models.FacebookPage{}
	h.DB.Where("workspace_id = ? AND is_connected = ?", ws, true).Order("name ASC").Find(&pages)
	aiReady := false
	if h.AI != nil {
		_, keys, _ := h.AI.resolveAIConfig()
		aiReady = len(keys) > 0
	}
	_, ffErr := exec.LookPath("ffmpeg")
	c.JSON(http.StatusOK, gin.H{
		"clips": clips, "projects": out, "batches": h.listBatches(ws), "pages": pages,
		"mac_online": macOnline(uint(ws)), "omnivoice_ready": omniReady(), "tts_ready": businessTTSAvailable(&AgentHandler{AI: h.AI}), "ai_ready": aiReady, "ai_video_ready": videoAIKey() != "", "ai_video_left": h.aiLeft(ws), "ai_video_limit": videoAIDailyLimit(),
		"ffmpeg_ready": ffErr == nil, "storage_ready": h.Store != nil, "max_seconds": videoMaxTotal,
	})
}

func (h *VideoHandler) projectOut(p models.VideoProject) videoProjectOut {
	o := videoProjectOut{VideoProject: p, PageIDs: []string{}}
	_ = json.Unmarshal([]byte(p.SpecJSON), &o.Spec)
	_ = json.Unmarshal([]byte(p.PageIDsJSON), &o.PageIDs)
	if p.Status == "ready" {
		o.URL = h.fileURL(p.Path, p.StorageKey)
	}
	if p.ScheduledPostID > 0 {
		var post models.ScheduledPost
		if h.DB.Where("id = ? AND workspace_id = ?", p.ScheduledPostID, p.WorkspaceID).Limit(1).Find(&post).RowsAffected > 0 {
			o.PostStatus = post.Status
			var rs []pagePublishResult
			_ = json.Unmarshal([]byte(post.PublishResults), &rs)
			for _, r := range rs {
				if r.Error != "" {
					o.PostError = r.Error
					break
				}
			}
		}
	}
	return o
}

// ---------------------------------------------------------------- API: tệp nguồn

func (h *VideoHandler) clipRoom(ws int64) bool {
	var n int64
	h.DB.Model(&models.VideoClip{}).Where("workspace_id = ? AND status <> ?", ws, "deleted").Count(&n)
	return n < videoMaxClips
}

func newVideoPath(ext string) string { return videoDir + "/" + randomKeyPart() + "." + ext }

// store đẩy tệp lên kho ngoài (nếu có cấu hình) và trả khoá
func (h *VideoHandler) store(ctx context.Context, path, ctype string) (string, error) {
	if h.Store == nil {
		return "", nil
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	key := "videos/" + filepath.Base(path)
	return key, h.Store.Put(ctx, key, ctype, f, st.Size())
}

func (h *VideoHandler) removeFile(path, key string) {
	if strings.HasPrefix(path, videoDir+"/") && !strings.Contains(path, "..") {
		_ = os.Remove(path)
	}
	if key != "" && h.Store != nil {
		if err := h.Store.Delete(context.Background(), key); err != nil {
			log.Printf("[video] không xoá được tệp ở kho: %v", err)
		}
	}
}

// Upload POST /api/v1/videos/clips?kind=upload|music (multipart, trường "file") — ghi thẳng ra đĩa, không nạp cả video vào RAM
func (h *VideoHandler) Upload(c *gin.Context) {
	ws := wsID(c)
	kind, limit := "upload", int64(videoMaxClipBytes)
	if c.Query("kind") == "music" || c.Query("kind") == "voice" {
		kind, limit = "music", videoMaxMusic
	}
	if !h.clipRoom(ws) {
		videoErr(c, http.StatusBadRequest, "Thư viện đã đầy. Hãy xoá bớt tệp không dùng.")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit+(1<<20))
	mr, err := c.Request.MultipartReader()
	if err != nil {
		videoErr(c, http.StatusBadRequest, "Dữ liệu tải lên không hợp lệ.")
		return
	}
	for {
		part, err := mr.NextPart()
		if err != nil {
			videoErr(c, http.StatusBadRequest, "Vui lòng chọn tệp để tải lên.")
			return
		}
		if part.FormName() != "file" {
			continue
		}
		clip, code, msg := h.saveUpload(c.Request.Context(), part, kind, limit)
		if msg != "" {
			videoErr(c, code, msg)
			return
		}
		clip.WorkspaceID, clip.FileName = uint(ws), cleanFileName(part.FileName())
		if c.Query("kind") == "voice" {
			clip.Prompt = "studio-narration-upload"
		}
		if err := h.DB.Create(&clip).Error; err != nil {
			h.removeFile(clip.Path, clip.StorageKey)
			videoErr(c, http.StatusInternalServerError, "Không lưu được tệp.")
			return
		}
		clip.URL = h.fileURL(clip.Path, clip.StorageKey)
		c.JSON(http.StatusCreated, gin.H{"clip": clip})
		return
	}
}

func (h *VideoHandler) saveUpload(ctx context.Context, r io.Reader, kind string, limit int64) (models.VideoClip, int, string) {
	clip := models.VideoClip{Kind: kind, Status: "ready"}
	tooBig := "Video quá lớn (tối đa 150MB)."
	if kind == "music" {
		tooBig = "Tệp nhạc quá lớn (tối đa 20MB)."
	}
	if err := os.MkdirAll(videoDir, 0o755); err != nil {
		return clip, http.StatusInternalServerError, "Không tạo được thư mục lưu video."
	}
	head := make([]byte, 16)
	n, _ := io.ReadFull(r, head)
	head = head[:n]
	ctype, ext, ok := sniffVideo(head)
	if kind == "music" {
		ctype, ext, ok = sniffMusic(head)
	}
	if !ok {
		if kind == "music" {
			return clip, http.StatusBadRequest, "Định dạng nhạc không hỗ trợ (chỉ nhận MP3, M4A, WAV)."
		}
		return clip, http.StatusBadRequest, "Định dạng video không hỗ trợ (chỉ nhận MP4, MOV, WEBM, M4V)."
	}
	path := newVideoPath(ext)
	f, err := os.Create(path)
	if err != nil {
		return clip, http.StatusInternalServerError, "Không ghi được tệp lên máy chủ."
	}
	size, err := io.Copy(f, io.LimitReader(io.MultiReader(bytes.NewReader(head), r), limit+1))
	_ = f.Close()
	var maxErr *http.MaxBytesError
	if size > limit || errors.As(err, &maxErr) {
		_ = os.Remove(path)
		return clip, http.StatusBadRequest, tooBig
	}
	if err != nil {
		_ = os.Remove(path)
		return clip, http.StatusBadRequest, "Tải lên bị gián đoạn, hãy thử lại."
	}
	clip.Path, clip.Size = path, size
	if msg := h.fillClip(ctx, &clip, ctype); msg != "" {
		_ = os.Remove(path)
		return clip, http.StatusBadRequest, msg
	}
	return clip, 0, ""
}

func sniffMusic(b []byte) (ctype, ext string, ok bool) {
	switch {
	case len(b) >= 12 && string(b[4:8]) == "ftyp":
		return "audio/mp4", "m4a", true
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WAVE":
		return "audio/wav", "wav", true
	case len(b) >= 3 && string(b[:3]) == "ID3", len(b) >= 2 && b[0] == 0xFF && b[1]&0xE6 == 0xE2:
		return "audio/mpeg", "mp3", true
	}
	return "", "", false
}

// fillClip đọc thời lượng / kích thước, kiểm tra giới hạn rồi đưa tệp lên kho ngoài (nếu có)
func (h *VideoHandler) fillClip(ctx context.Context, clip *models.VideoClip, ctype string) string {
	pctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	info, err := probeMedia(pctx, clip.Path)
	if err != nil || info.Duration < 0.3 || (clip.Kind == "music" && !info.HasAudio) || (clip.Kind != "music" && !info.HasVideo) {
		return "Không đọc được tệp này. Hãy thử tệp khác."
	}
	if info.Duration > videoMaxSource {
		return "Tệp quá dài (tối đa 15 phút)."
	}
	clip.DurationMs, clip.HasAudio = int(info.Duration*1000), info.HasAudio
	clip.Width, clip.Height = info.Width, info.Height
	key, err := h.store(ctx, clip.Path, ctype)
	if err != nil {
		log.Printf("[video] tải tệp lên kho lỗi: %v", err)
		return "Tải tệp lên kho lưu trữ thất bại, hãy thử lại."
	}
	clip.StorageKey = key
	return ""
}

// DeleteClip DELETE /api/v1/videos/clips/:id
func (h *VideoHandler) DeleteClip(c *gin.Context) {
	var clip models.VideoClip
	id, _ := strconv.Atoi(c.Param("id"))
	if id <= 0 || h.DB.Where("id = ? AND workspace_id = ? AND status <> ?", id, wsID(c), "deleted").First(&clip).Error != nil {
		videoErr(c, http.StatusNotFound, "Không tìm thấy tệp.")
		return
	}
	if clip.Status == "generating" {
		videoErr(c, http.StatusBadRequest, "AI đang tạo cảnh này, hãy đợi xong rồi xoá.")
		return
	}
	var busy []models.VideoProject
	h.DB.Select("id, spec_json").Where("workspace_id = ? AND status IN ?", clip.WorkspaceID, []string{"queued", "rendering"}).Find(&busy)
	for _, p := range busy {
		var s videoSpec
		_ = json.Unmarshal([]byte(p.SpecJSON), &s)
		used := s.MusicID == clip.ID || s.VoiceID == clip.ID
		for _, part := range s.Clips {
			used = used || part.ClipID == clip.ID
		}
		if used {
			videoErr(c, http.StatusBadRequest, "Tệp đang được dùng để dựng video, hãy đợi dựng xong.")
			return
		}
	}
	h.removeFile(clip.Path, clip.StorageKey)
	if clip.Kind == "ai" || clip.Prompt == studioTag {
		h.DB.Model(&clip).Updates(map[string]any{"status": "deleted", "path": "", "storage_key": ""})
	} else {
		h.DB.Delete(&clip)
	}
	c.JSON(http.StatusOK, gin.H{"message": "Đã xoá tệp."})
}

// ---------------------------------------------------------------- API: dựng video

// checkSpec kiểm tra và chuẩn hoá yêu cầu dựng; trả thông báo lỗi dễ hiểu hoặc ""
func (h *VideoHandler) checkSpec(s *videoSpec, ws int64) string {
	if _, ok := videoRatios[s.Ratio]; !ok {
		return "Khung hình không hợp lệ."
	}
	if s.Fit != "cover" {
		s.Fit = "blur"
	}
	if len(s.Clips) == 0 {
		return "Hãy thêm ít nhất 1 đoạn video."
	}
	if len(s.Clips) > videoMaxParts {
		return "Mỗi video ghép tối đa 12 đoạn."
	}
	total := 0.0
	for i := range s.Clips {
		p := &s.Clips[i]
		var clip models.VideoClip
		if h.DB.Where("id = ? AND workspace_id = ? AND kind <> ? AND status = ?", p.ClipID, ws, "music", "ready").First(&clip).Error != nil {
			return "Có đoạn video không còn trong thư viện."
		}
		if p.Speed == 0 {
			p.Speed = 1
		}
		if !(p.Speed >= 0.5 && p.Speed <= 2) {
			return "Tốc độ phải từ 0,5x đến 2x."
		}
		dur := float64(clip.DurationMs) / 1000
		if p.End <= 0 || p.End > dur {
			p.End = dur
		}
		if p.Start < 0 || p.End-p.Start < 0.3-1e-8 {
			return "Mỗi đoạn phải dài ít nhất 0,3 giây."
		}
		p.Text = cutRunes(strings.TrimSpace(p.Text), 200)
		if p.TextPos != "top" && p.TextPos != "middle" {
			p.TextPos = "bottom"
		}
		total += (p.End - p.Start) / p.Speed
	}
	if total > videoMaxTotal+0.5 {
		return "Video thành phẩm tối đa 3 phút. Hãy cắt ngắn bớt."
	}
	if s.MusicID > 0 {
		var n int64
		h.DB.Model(&models.VideoClip{}).Where("id = ? AND workspace_id = ? AND kind = ? AND status = ?", s.MusicID, ws, "music", "ready").Count(&n)
		if n == 0 {
			return "Không tìm thấy nhạc nền đã chọn."
		}
	}
	s.Script = cutRunes(strings.TrimSpace(s.Script), 600)
	if s.VoiceID > 0 {
		var n int64
		if s.VoiceID == s.MusicID || !intIn(s.VoiceVolume, 0, 100) {
			return "Kiểm tra tệp giọng đọc và âm lượng."
		}
		h.DB.Model(&models.VideoClip{}).Where("id = ? AND workspace_id = ? AND kind = ? AND status = ?", s.VoiceID, ws, "music", "ready").Count(&n)
		if n != 1 {
			return "Không tìm thấy giọng đọc đã chọn."
		}
	}
	if !intIn(s.MusicVolume, 0, 100) {
		return "Âm lượng nhạc không hợp lệ."
	}
	return ""
}

func checkOverlays(in map[string]string, s *videoSpec) (string, string) {
	size := videoRatios[s.Ratio]
	out := map[string]string{}
	for k, v := range in {
		i, err := strconv.Atoi(k)
		if err != nil || i < 0 || i >= len(s.Clips) {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(v)
		if err != nil || len(raw) > 2<<20 {
			return "", "Chữ trên video không hợp lệ."
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(raw))
		if err != nil || cfg.Width != size[0] || cfg.Height != size[1] {
			return "", "Chữ trên video không hợp lệ."
		}
		out[strconv.Itoa(i)] = v
	}
	b, _ := json.Marshal(out)
	return string(b), ""
}

// postPlan kiểm tra Fanpage + giờ đăng và ghi vào project
func (h *VideoHandler) postPlan(p *models.VideoProject, mode string, pageIDs []string, at, caption string, ws int64) string {
	p.Caption = cutRunes(strings.TrimSpace(caption), autoCaptionMax)
	p.PostMode, p.PageIDsJSON, p.ScheduledAt = "none", "[]", nil
	if mode != "now" && mode != "schedule" {
		return ""
	}
	seen := map[string]bool{}
	var want []string
	for _, id := range pageIDs {
		if id = strings.TrimSpace(id); id != "" && !seen[id] {
			seen[id] = true
			want = append(want, id)
		}
	}
	if len(want) == 0 {
		return "Vui lòng chọn ít nhất 1 Fanpage để đăng."
	}
	if len(want) > 50 {
		return "Mỗi video đăng tối đa 50 Fanpage."
	}
	var n int64
	h.DB.Model(&models.FacebookPage{}).Where("page_id IN ? AND workspace_id = ? AND is_connected = ?", want, ws, true).Count(&n)
	if int(n) != len(want) {
		return "Có Fanpage không hợp lệ hoặc đã ngắt kết nối."
	}
	if mode == "schedule" {
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(at))
		if err != nil {
			return "Hãy chọn giờ đăng."
		}
		if t.Before(time.Now().Add(-time.Minute)) {
			return "Giờ đăng đã qua, hãy chọn giờ khác."
		}
		p.ScheduledAt = &t
	}
	b, _ := json.Marshal(want)
	p.PostMode, p.PageIDsJSON = mode, string(b)
	return ""
}

// CreateProject POST /api/v1/videos/projects — xếp hàng dựng; dựng xong tự đăng nếu post_mode = now | schedule
func (h *VideoHandler) CreateProject(c *gin.Context) {
	ws := wsID(c)
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<20)
	var req videoProjectReq
	if err := c.ShouldBindJSON(&req); err != nil {
		videoErr(c, http.StatusBadRequest, "Dữ liệu không hợp lệ.")
		return
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		videoErr(c, http.StatusServiceUnavailable, "Máy chủ chưa cài ffmpeg nên chưa dựng được video.")
		return
	}
	var n, active int64
	h.DB.Model(&models.VideoProject{}).Where("workspace_id = ? AND batch_id = 0", ws).Count(&n)
	h.DB.Model(&models.VideoProject{}).Where("workspace_id = ? AND batch_id = 0 AND status IN ?", ws, []string{"queued", "rendering"}).Count(&active)
	if n >= videoMaxProjects {
		videoErr(c, http.StatusBadRequest, "Đã đạt số video tối đa. Hãy xoá bớt video cũ.")
		return
	}
	if active >= 5 {
		videoErr(c, http.StatusBadRequest, "Đang có 5 video chờ dựng, hãy đợi dựng xong rồi tạo thêm.")
		return
	}
	if msg := h.checkSpec(&req.Spec, ws); msg != "" {
		videoErr(c, http.StatusBadRequest, msg)
		return
	}
	p := models.VideoProject{WorkspaceID: uint(ws), Title: oneLine(req.Title, 160), Status: "queued"}
	if p.Title == "" {
		p.Title = "Video " + time.Now().In(loadTZ(autoDefaultTZ)).Format("02/01 15:04")
	}
	var msg string
	if p.OverlaysJSON, msg = checkOverlays(req.Overlays, &req.Spec); msg != "" {
		videoErr(c, http.StatusBadRequest, msg)
		return
	}
	if msg := h.postPlan(&p, req.PostMode, req.PageIDs, req.ScheduledAt, req.Caption, ws); msg != "" {
		videoErr(c, http.StatusBadRequest, msg)
		return
	}
	b, _ := json.Marshal(req.Spec)
	p.SpecJSON = string(b)
	if err := h.DB.Create(&p).Error; err != nil {
		videoErr(c, http.StatusInternalServerError, "Không lưu được video.")
		return
	}
	videoWake.Wake()
	text := "Đang dựng video. Xong sẽ hiện ở danh sách bên dưới."
	if p.PostMode != "none" {
		text = "Đang dựng video. Dựng xong hệ thống sẽ tự đăng, bạn không cần chờ."
	}
	c.JSON(http.StatusCreated, gin.H{"message": text, "project": h.projectOut(p)})
}

func (h *VideoHandler) loadProject(c *gin.Context) (models.VideoProject, bool) {
	var p models.VideoProject
	id, _ := strconv.Atoi(c.Param("id"))
	if id <= 0 || h.DB.Omit("overlays_json").Where("id = ? AND workspace_id = ?", id, wsID(c)).First(&p).Error != nil {
		videoErr(c, http.StatusNotFound, "Không tìm thấy video.")
		return p, false
	}
	return p, true
}

// RetryProject POST /api/v1/videos/projects/:id/retry — dựng lại (lỗi, hoặc tệp đã mất sau khi máy chủ deploy lại)
func (h *VideoHandler) RetryProject(c *gin.Context) {
	p, ok := h.loadProject(c)
	if !ok {
		return
	}
	if p.Status == "queued" || p.Status == "rendering" {
		videoErr(c, http.StatusBadRequest, "Video đang được dựng.")
		return
	}
	upd := map[string]any{"status": "queued", "attempts": 0, "progress": 0, "error": ""}
	if p.ScheduledPostID > 0 {
		upd["post_mode"] = "none" // đã có bài đăng: chỉ dựng lại tệp, không tự đăng lần hai
	}
	h.DB.Model(&models.VideoProject{}).Where("id = ?", p.ID).Updates(upd)
	videoWake.Wake()
	c.JSON(http.StatusOK, gin.H{"message": "Đang dựng lại video."})
}

// PublishProject POST /api/v1/videos/projects/:id/publish {post_mode, page_ids, scheduled_at, caption} — đăng / hẹn giờ video đã dựng
func (h *VideoHandler) PublishProject(c *gin.Context) {
	p, ok := h.loadProject(c)
	if !ok {
		return
	}
	var req videoProjectReq
	if err := c.ShouldBindJSON(&req); err != nil || (req.PostMode != "now" && req.PostMode != "schedule") {
		videoErr(c, http.StatusBadRequest, "Dữ liệu không hợp lệ.")
		return
	}
	if p.Status != "ready" || h.fileURL(p.Path, p.StorageKey) == "" {
		videoErr(c, http.StatusBadRequest, "Video chưa sẵn sàng. Hãy dựng lại trước khi đăng.")
		return
	}
	if s := h.projectOut(p).PostStatus; s == "pending" || s == "processing" {
		videoErr(c, http.StatusBadRequest, "Video này đã có trong lịch đăng.")
		return
	}
	if msg := h.postPlan(&p, req.PostMode, req.PageIDs, req.ScheduledAt, req.Caption, wsID(c)); msg != "" {
		videoErr(c, http.StatusBadRequest, msg)
		return
	}
	if err := h.schedulePost(&p); err != nil {
		videoErr(c, http.StatusInternalServerError, "Không tạo được bài đăng.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Đã đưa video vào lịch đăng.", "project": h.projectOut(p)})
}

// DeleteProject DELETE /api/v1/videos/projects/:id — xoá video và gỡ bài chưa đăng khỏi lịch
func (h *VideoHandler) DeleteProject(c *gin.Context) {
	p, ok := h.loadProject(c)
	if !ok {
		return
	}
	if p.Status == "rendering" {
		videoErr(c, http.StatusBadRequest, "Video đang được dựng, hãy đợi xong rồi xoá.")
		return
	}
	if p.ScheduledPostID > 0 {
		h.DB.Where("id = ? AND workspace_id = ? AND status = ?", p.ScheduledPostID, p.WorkspaceID, "pending").Delete(&models.ScheduledPost{})
		if h.projectOut(p).PostStatus == "processing" {
			videoErr(c, http.StatusBadRequest, "Video đang được đăng, hãy đợi xong rồi xoá.")
			return
		}
	}
	// Chỉ xoá khi vòng dựng nền chưa kịp nhận việc này
	if h.DB.Where("id = ? AND status <> ?", p.ID, "rendering").Delete(&models.VideoProject{}).RowsAffected == 0 {
		videoErr(c, http.StatusBadRequest, "Video đang được dựng, hãy đợi xong rồi xoá.")
		return
	}
	h.removeFile(p.Path, p.StorageKey)
	c.JSON(http.StatusOK, gin.H{"message": "Đã xoá video. Bài đã đăng lên Fanpage vẫn giữ nguyên."})
}

// schedulePost tạo ScheduledPost cho video đã dựng; bộ lập lịch có sẵn sẽ đăng đúng giờ
func (h *VideoHandler) schedulePost(p *models.VideoProject) error {
	url := h.fileURL(p.Path, p.StorageKey)
	if url == "" {
		return errors.New("không còn tệp video")
	}
	var ids, names []string
	_ = json.Unmarshal([]byte(p.PageIDsJSON), &ids)
	var pages []models.FacebookPage
	h.DB.Where("page_id IN ? AND workspace_id = ? AND is_connected = ?", ids, p.WorkspaceID, true).Find(&pages)
	if len(pages) == 0 {
		return errors.New("Fanpage đã ngắt kết nối")
	}
	ids = ids[:0]
	for _, pg := range pages {
		ids = append(ids, pg.PageID)
		names = append(names, pg.Name)
	}
	at := time.Now()
	if p.ScheduledAt != nil && p.ScheduledAt.After(at) {
		at = *p.ScheduledAt
	} else if p.BatchID > 0 && p.PostMode == "schedule" {
		at = h.lateSlot(p)
	}
	idsB, _ := json.Marshal(ids)
	namesB, _ := json.Marshal(names)
	post := models.ScheduledPost{WorkspaceID: p.WorkspaceID, Content: p.Caption, MediaType: "video", MediaURL: url,
		PageIDsJSON: string(idsB), PageNamesJSON: string(namesB), ScheduledAt: at, Status: "pending"}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&post).Error; err != nil {
			return err
		}
		p.ScheduledPostID = post.ID
		res := tx.Model(&models.VideoProject{}).Where("id = ?", p.ID).Updates(map[string]any{
			"scheduled_post_id": post.ID, "post_mode": p.PostMode, "page_ids_json": p.PageIDsJSON, "scheduled_at": p.ScheduledAt, "caption": p.Caption,
		})
		if res.Error == nil && res.RowsAffected == 0 {
			return errProjectGone // khách vừa xoá video: không để lại bài mồ côi
		}
		return res.Error
	})
	if err == nil {
		schedulerWake.Wake()
	}
	return err
}

// ---------------------------------------------------------------- Vòng dựng nền (mỗi lúc một video)

func (h *VideoHandler) loop() {
	time.Sleep(3 * time.Second)
	// Máy chủ vừa khởi động: việc đang dở của lần chạy trước không còn ai làm
	h.DB.Model(&models.VideoProject{}).Where("status = ?", "rendering").Update("status", "queued")
	h.DB.Model(&models.VideoClip{}).Where("status = ?", "generating").Updates(map[string]any{"status": "failed", "error": "Máy chủ khởi động lại giữa chừng, hãy tạo lại."})
	var lastClean time.Time
	for {
		if h.renderNext() {
			continue
		}
		h.closeBatch()
		if time.Since(lastClean) > 6*time.Hour {
			h.cleanup()
			lastClean = time.Now()
		}
		videoWake.Sleep(idleSleep)
	}
}

// cleanup: khi có kho ngoài, bản trên đĩa chỉ là bản tạm → xoá sau 1 ngày. Không có kho thì đó là bản duy nhất, giữ nguyên.
func (h *VideoHandler) cleanup() {
	h.cleanBatches()
	if h.Store == nil {
		return
	}
	entries, _ := os.ReadDir(videoDir)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && !e.IsDir() && time.Since(info.ModTime()) > 24*time.Hour {
			_ = os.Remove(filepath.Join(videoDir, e.Name()))
		}
	}
}

// renderNext dựng một video đang chờ (video lẻ được ưu tiên trước video hàng loạt); trả false khi hết việc
func (h *VideoHandler) renderNext() bool {
	var p models.VideoProject
	if h.DB.Where("status = ?", "queued").Order("(batch_id > 0) ASC, id ASC").Limit(1).Find(&p).RowsAffected == 0 {
		return false
	}
	if h.DB.Model(&models.VideoProject{}).Where("id = ? AND status = ?", p.ID, "queued").
		Updates(map[string]any{"status": "rendering", "progress": 0, "attempts": p.Attempts + 1}).RowsAffected == 0 {
		return true
	}
	fail := func(msg string) {
		h.DB.Model(&models.VideoProject{}).Where("id = ?", p.ID).Updates(map[string]any{"status": "failed", "error": cutRunes(msg, 400)})
	}
	// Hai lần trước đều làm máy chủ khởi động lại (thường do hết bộ nhớ): dừng để không lặp mãi
	if p.Attempts >= 2 {
		fail("Máy chủ không đủ bộ nhớ để dựng video này. Hãy dùng ít đoạn hơn hoặc video nhẹ hơn (1080p).")
		return true
	}
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[video] dựng video %d gặp lỗi bất ngờ: %v", p.ID, r)
			fail("Lỗi hệ thống bất ngờ khi dựng video.")
		}
	}()
	h.heavy.Lock()
	err := h.renderProject(&p)
	h.heavy.Unlock()
	if errors.Is(err, errProjectGone) {
		return true
	}
	if err != nil {
		log.Printf("[video] dựng video %d lỗi: %v", p.ID, err)
		fail("Không dựng được video: " + err.Error())
		return true
	}
	if p.PostMode != "none" && p.ScheduledPostID == 0 {
		if err := h.schedulePost(&p); err != nil {
			h.DB.Model(&models.VideoProject{}).Where("id = ?", p.ID).Update("error", "Đã dựng xong nhưng chưa đăng được: "+cutRunes(err.Error(), 300))
		}
	}
	return true
}

// localFile bảo đảm tệp có trên đĩa (tải lại từ kho ngoài khi ổ đĩa máy chủ đã bị xoá)
func (h *VideoHandler) localFile(ctx context.Context, path, key string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	if key == "" || h.Store == nil {
		return errors.New("tệp nguồn không còn trên máy chủ, hãy tải lên lại")
	}
	return downloadToFile(ctx, h.dlClient, h.Store.PublicURL(key), path, videoMaxClipBytes)
}

func (h *VideoHandler) renderProject(p *models.VideoProject) error {
	var s videoSpec
	if err := json.Unmarshal([]byte(p.SpecJSON), &s); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), videoRenderLimit)
	defer cancel()
	if err := os.MkdirAll(videoDir, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "pp-video-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	size := videoRatios[s.Ratio]
	out := newVideoPath("mp4")
	job := renderJob{W: size[0], H: size[1], Blur: s.Fit != "cover", Fade: s.Fade, CutSilence: s.CutSilence, Enhance: s.Enhance, Loudness: s.Loudness,
		MusicVolume: float64(s.MusicVolume) / 100, Dir: tmp, Out: out,
		Progress: func(n int) { h.DB.Model(&models.VideoProject{}).Where("id = ?", p.ID).Update("progress", n) }}
	overlays := map[string]string{}
	_ = json.Unmarshal([]byte(p.OverlaysJSON), &overlays)
	if p.BatchID > 0 {
		b, err := h.openBatch(p.BatchID)
		if err != nil {
			return err
		}
		job.Cache = b.dir
		overlays = map[string]string{"0": b.overlays[s.HookKey]}
	}
	load := func(id uint) (models.VideoClip, error) {
		var clip models.VideoClip
		if h.DB.Where("id = ? AND workspace_id = ? AND status = ?", id, p.WorkspaceID, "ready").First(&clip).Error != nil {
			return clip, errors.New("tệp nguồn đã bị xoá khỏi thư viện")
		}
		return clip, h.localFile(ctx, clip.Path, clip.StorageKey)
	}
	for i, part := range s.Clips {
		clip, err := load(part.ClipID)
		if err != nil {
			return err
		}
		rc := renderClip{Path: clip.Path, Start: part.Start, End: part.End, Speed: part.Speed, Mute: part.Mute, HasAudio: clip.HasAudio}
		if b64 := overlays[strconv.Itoa(i)]; b64 != "" {
			raw, err := base64.StdEncoding.DecodeString(b64)
			if err != nil {
				return err
			}
			rc.Overlay = filepath.Join(tmp, fmt.Sprintf("text_%d.png", i))
			if err := os.WriteFile(rc.Overlay, raw, 0o644); err != nil {
				return err
			}
		}
		job.Clips = append(job.Clips, rc)
	}
	if s.MusicID > 0 && s.MusicVolume > 0 {
		m, err := load(s.MusicID)
		if err != nil {
			return err
		}
		job.Music = m.Path
	}
	if s.VoiceID > 0 && s.VoiceVolume > 0 {
		m, err := load(s.VoiceID)
		if err != nil {
			return err
		}
		job.Narration = m.Path
		job.NarrationVolume = float64(s.VoiceVolume) / 100
	}
	dur, err := job.render(ctx)
	if err != nil {
		_ = os.Remove(out)
		return err
	}
	st, err := os.Stat(out)
	if err != nil {
		return err
	}
	key, err := h.store(ctx, out, "video/mp4")
	if err != nil {
		_ = os.Remove(out)
		return err
	}
	// Dựng lại: bài đang chờ đăng phải trỏ sang tệp mới trước khi xoá tệp cũ
	oldPath, oldKey := p.Path, p.StorageKey
	p.Path, p.StorageKey, p.Status = out, key, "ready"
	if p.ScheduledPostID > 0 {
		h.DB.Model(&models.ScheduledPost{}).Where("id = ? AND workspace_id = ? AND status = ?", p.ScheduledPostID, p.WorkspaceID, "pending").Update("media_url", h.fileURL(out, key))
	}
	res := h.DB.Model(&models.VideoProject{}).Where("id = ?", p.ID).Updates(map[string]any{
		"status": "ready", "progress": 100, "error": "", "path": out, "storage_key": key, "size": st.Size(), "duration_ms": int(dur * 1000),
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		h.removeFile(out, key)
		return errProjectGone
	}
	if p.BatchID > 0 && key != "" {
		_ = os.Remove(out) // hàng trăm video sẽ làm đầy ổ đĩa; bản ở kho ngoài là đủ
	}
	if oldPath != "" {
		h.removeFile(oldPath, oldKey)
	}
	return nil
}
