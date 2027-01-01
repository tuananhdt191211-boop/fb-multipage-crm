package handlers

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"fb-multipage-crm/internal/models"
	"github.com/gin-gonic/gin"
)

// Speech is generated explicitly once and becomes a reusable library asset.
// Project retries and multi-format exports never contact the provider.
func (h *VideoHandler) StudioVoice(c *gin.Context) {
	var req struct {
		Voice    string `json:"voice"`
		Language string `json:"language"`
		Script   string `json:"script"`
	}
	ws := wsID(c)
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8192)
	if ws <= 0 || c.ShouldBindJSON(&req) != nil || strings.TrimSpace(req.Script) == "" || utf8.RuneCountInString(req.Script) > 600 {
		videoErr(c, 400, "Lời đọc cần từ 1 đến 600 ký tự.")
		return
	}
	if !validVoice(req.Voice, true) || (req.Voice != "" && studioNames[req.Language] == "") {
		videoErr(c, 400, "studio_invalid_voice")
		return
	}
	if !voiceReady(&AgentHandler{AI: h.AI}, uint(ws), req.Voice) {
		videoErr(c, 503, "Máy chủ chưa cấu hình giọng đọc AI.")
		return
	}
	select {
	case h.voiceSlot <- struct{}{}:
		defer func() { <-h.voiceSlot }()
	default:
		videoErr(c, 429, "Đang tạo giọng đọc, hãy thử lại sau.")
		return
	}
	var count int64
	if err := h.DB.Model(&models.VideoClip{}).Where("workspace_id=? AND prompt=? AND created_at>?", ws, studioTag, time.Now().Add(-24*time.Hour)).Count(&count).Error; err != nil || count >= 10 || !h.clipRoom(ws) {
		videoErr(c, 429, "Thư viện đầy hoặc đã đạt giới hạn 10 lượt tạo giọng trong 24 giờ.")
		return
	}
	// Reserve before making the billable request, even if it fails or the client disconnects.
	entry := models.VideoClip{WorkspaceID: uint(ws), Kind: "music", FileName: "Voice · " + time.Now().UTC().Format("20060102-150405") + ".mp3", Prompt: studioTag, Status: "deleted"}
	if h.DB.Create(&entry).Error != nil {
		videoErr(c, 500, "Không lưu được yêu cầu giọng đọc.")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 90*time.Second)
	defer cancel()
	audio, err := selectedSpeech(ctx, h.AI, uint(ws), req.Script, req.Language, req.Voice)
	if err != nil {
		videoErr(c, 502, "Không tạo được giọng đọc. Kiểm tra dịch vụ giọng nói.")
		return
	}
	clip, code, msg := h.saveUpload(ctx, bytes.NewReader(audio), "music", videoMaxMusic)
	if msg != "" {
		videoErr(c, code, msg)
		return
	}
	entry.Status, entry.Path, entry.StorageKey, entry.Size, entry.DurationMs, entry.HasAudio = "ready", clip.Path, clip.StorageKey, clip.Size, clip.DurationMs, clip.HasAudio
	if h.DB.Save(&entry).Error != nil {
		h.removeFile(clip.Path, clip.StorageKey)
		videoErr(c, 500, "Không lưu được tệp.")
		return
	}
	entry.URL = h.fileURL(entry.Path, entry.StorageKey)
	c.JSON(201, gin.H{"clip": entry})
}

const studioTag = "studio-narration-v1"
