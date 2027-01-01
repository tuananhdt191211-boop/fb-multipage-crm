package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"fb-multipage-crm/internal/models"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func hasScope(scopes, want string) bool {
	for _, s := range strings.Split(scopes, ",") {
		if strings.TrimSpace(s) == want {
			return true
		}
	}
	return false
}

type creatorInfo struct {
	Nickname    string   `json:"creator_nickname"`
	Privacy     []string `json:"privacy_level_options"`
	CommentsOff bool     `json:"comment_disabled"`
	DuetOff     bool     `json:"duet_disabled"`
	StitchOff   bool     `json:"stitch_disabled"`
	MaxSeconds  int      `json:"max_video_post_duration_sec"`
}
type directInput struct {
	Caption string `json:"caption"`
	Privacy string `json:"privacy"`
	Comment bool   `json:"comment"`
	Duet    bool   `json:"duet"`
	Stitch  bool   `json:"stitch"`
	Own     bool   `json:"own"`
	Paid    bool   `json:"paid"`
	Consent bool   `json:"consent"`
}

func (v directInput) valid(info creatorInfo) bool {
	if !v.Consent || (!v.Own && !v.Paid) || v.Privacy == "" || !slices.Contains(info.Privacy, v.Privacy) || len(utf16.Encode([]rune(v.Caption))) > 2200 {
		return false
	}
	if v.Paid && v.Privacy != "PUBLIC_TO_EVERYONE" && v.Privacy != "MUTUAL_FOLLOW_FRIENDS" {
		return false
	}
	return !(v.Comment && info.CommentsOff || v.Duet && info.DuetOff || v.Stitch && info.StitchOff)
}

type directReview struct {
	d     models.SocialVideoDelivery
	r     models.SocialVideoRun
	info  creatorInfo
	ai    bool
	token string
}

func (h *SocialVideoHandler) directReview(c *gin.Context) (directReview, error) {
	var x directReview
	id, e := agentID(c)
	if e != nil {
		return x, e
	}
	ws := agentWS(c)
	if h.DB.Where("id=? AND workspace_id=? AND channel='tiktok' AND direct=TRUE AND status='review'", id, ws).First(&x.d).Error != nil || h.DB.Where("id=? AND workspace_id=?", x.d.RunID, ws).First(&x.r).Error != nil {
		return x, ae(409, "conflict")
	}
	cfg := h.tiktokConfig()
	_, j, _, _, ok := h.eligible(h.DB, x.d, x.r)
	if !ok || cfg == nil || !strings.HasPrefix(x.d.ReviewURL, cfg.Prefix) {
		return x, ae(409, "social_paused_or_stale")
	}
	creative := readAgentCreative(j.CreativeJSON)
	x.ai = creative.AIVideo || creative.Narrated
	ctx, cancel := context.WithTimeout(c.Request.Context(), 45*time.Second)
	defer cancel()
	x.token, e = h.tiktokAccess(ctx, cfg, x.d)
	if e != nil {
		return x, ae(409, "social_tiktok_unavailable")
	}
	var result struct {
		Data  creatorInfo `json:"data"`
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if e = h.provider(ctx, "POST", "https://open.tiktokapis.com/v2/post/publish/creator_info/query/", x.token, strings.NewReader("{}"), "application/json", &result); e != nil || result.Error.Code != "ok" || result.Data.Nickname == "" || len(result.Data.Privacy) == 0 {
		return x, ae(409, "creator_unavailable")
	}
	x.info = result.Data
	// Measure the exact stored MP4. The upload and preview use this same immutable object key.
	media := x.r
	media.VideoURL = x.d.ReviewURL
	b, e := h.videoBytes(ctx, media)
	if e != nil {
		return x, ae(409, "social_video_missing")
	}
	cmd := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "pipe", "-show_entries", "format=duration", "-of", "csv=p=0", "pipe:0")
	cmd.Stdin = bytes.NewReader(b)
	out, e := cmd.Output()
	seconds, parseErr := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if e != nil || parseErr != nil || math.IsNaN(seconds) || seconds <= 0 || seconds > float64(x.info.MaxSeconds) {
		return x, ae(409, "duration_invalid")
	}
	return x, nil
}
func (h *SocialVideoHandler) Creator(c *gin.Context) {
	if !h.allowed(c) {
		return
	}
	x, e := h.directReview(c)
	if e != nil {
		agentFail(c, e)
		return
	}
	c.JSON(200, gin.H{"creator": x.info, "ai": x.ai})
}
func (h *SocialVideoHandler) DirectPublish(c *gin.Context) {
	if !h.allowed(c) {
		return
	}
	var v directInput
	if !agentBody(c, &v) {
		return
	}
	if !v.Consent {
		agentFail(c, ae(400, "creator_consent"))
		return
	}
	x, e := h.directReview(c)
	if e != nil {
		agentFail(c, e)
		return
	}
	if !v.valid(x.info) {
		agentFail(c, ae(400, "creator_consent"))
		return
	}
	d := x.d
	lease := time.Now().Add(4 * time.Minute)
	e = h.DB.Transaction(func(tx *gorm.DB) error {
		if _, e := agentLockedProfile(tx, d.WorkspaceID); e != nil {
			return e
		}
		if _, _, _, _, ok := h.eligible(tx, d, x.r); !ok {
			return ae(409, "social_paused_or_stale")
		}
		q := tx.Model(&models.SocialVideoDelivery{}).Where("id=? AND workspace_id=? AND status='review' AND direct=TRUE AND container_id=''", d.ID, d.WorkspaceID).Updates(map[string]any{"status": "sending", "lease_until": lease, "visibility": v.Privacy, "final_caption": v.Caption})
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected != 1 {
			return ae(409, "conflict")
		}
		return agentAudit(tx, d.WorkspaceID, x.r.CampaignID, agentActor(c), "tiktok_direct_approved")
	})
	if e != nil {
		agentFail(c, e)
		return
	}
	body, _ := json.Marshal(gin.H{"source_info": gin.H{"source": "PULL_FROM_URL", "video_url": d.ReviewURL}, "post_info": gin.H{"title": v.Caption, "privacy_level": v.Privacy, "disable_comment": !v.Comment, "disable_duet": !v.Duet, "disable_stitch": !v.Stitch, "brand_content_toggle": v.Paid, "brand_organic_toggle": v.Own, "is_aigc": x.ai}})
	status, code, id := "cancelled", "social_paused_or_stale", ""
	if h.stillEligible(d, x.r) {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		var res socialTikTokPostResult
		e = h.provider(ctx, "POST", "https://open.tiktokapis.com/v2/post/publish/video/init/", x.token, bytes.NewReader(body), "application/json", &res)
		status, code = submissionFailure(e)
		if e == nil && res.Error.Code != "" && res.Error.Code != "ok" {
			status, code = "failed", "social_provider_failed"
		}
		if e == nil && res.Error.Code == "ok" && res.Data.PublishID != "" && len(res.Data.PublishID) <= 128 {
			status, code, id = "polling", "", res.Data.PublishID
		}
	}
	q := h.DB.Model(&models.SocialVideoDelivery{}).Where("id=? AND workspace_id=? AND status='sending' AND lease_until=?", d.ID, d.WorkspaceID, lease).Updates(map[string]any{"status": status, "error_code": code, "container_id": id, "lease_until": nil, "next_at": time.Now().Add(time.Minute)})
	if q.Error != nil || q.RowsAffected != 1 {
		agentFail(c, ae(409, "social_uncertain"))
		return
	}
	if code != "" {
		agentFail(c, ae(409, code))
		return
	}
	c.JSON(202, gin.H{"status": status})
}
