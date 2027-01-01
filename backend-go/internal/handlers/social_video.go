package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os/exec"
	"strings"
	"time"

	"fb-multipage-crm/internal/agents"
	"fb-multipage-crm/internal/models"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const socialPrefix = "social-video-"

type socialTarget struct {
	Direct      bool   `json:"direct,omitempty"`
	Channel     string `json:"channel"`
	AccountID   string `json:"account_id"`
	AccountName string `json:"account_name"`
	PageID      string `json:"page_id,omitempty"`
	Version     string `json:"version,omitempty"`
}
type socialPlanInput struct {
	Revision         int            `json:"revision"`
	SiteID           uint           `json:"site_id"`
	ProductIDs       []uint         `json:"product_ids"`
	Targets          []socialTarget `json:"targets"`
	IntervalHours    int            `json:"interval_hours"`
	StartAt          time.Time      `json:"start_at"`
	StudioLanguages  []string       `json:"studio_languages"`
	StudioVoice      string         `json:"studio_voice"`
	StudioNarration  bool           `json:"studio_narration"`
	Generative       bool           `json:"generative"`
	YouTubePrivacy   string         `json:"youtube_privacy"`
	Confirm          bool           `json:"confirm"`
	YouTubeCertified bool           `json:"youtube_certified"`
}
type SocialVideoHandler struct {
	Agent *AgentHandler
	DB    *gorm.DB
	HTTP  *http.Client
	ready bool
	wake  *waker
}

func NewSocialVideoHandler(a *AgentHandler) *SocialVideoHandler {
	h := &SocialVideoHandler{Agent: a, DB: a.DB, HTTP: &http.Client{Timeout: 90 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, wake: newWaker()}
	if err := h.DB.AutoMigrate(&models.SocialVideoPlan{}, &models.SocialVideoRun{}, &models.SocialVideoDelivery{}, &models.SocialVideoYouTube{}, &models.SocialVideoTikTok{}, &models.SocialVideoOAuthState{}); err != nil {
		log.Print("[social-video] migration failed; existing CRM unaffected")
		return h
	}
	if err := h.DB.AutoMigrate(&macVoiceDevice{}); err != nil {
		log.Print("[social-video] Mac pairing unavailable")
	}
	h.ready = true
	go h.runWorker()
	return h
}
func (h *SocialVideoHandler) allowed(c *gin.Context) bool {
	if !h.ready {
		agentFail(c, ae(503, "social_unavailable"))
		return false
	}
	if agentActor(c) != int64(agentWS(c)) || !agentOwnerAllowed(h.DB, agentWS(c), true) {
		agentFail(c, ae(403, "agent_forbidden"))
		return false
	}
	return true
}
func socialReadPlan(db *gorm.DB, ws uint) (models.SocialVideoPlan, error) {
	p := models.SocialVideoPlan{WorkspaceID: ws, IntervalHours: 24}
	r := db.Where("workspace_id=?", ws).Limit(1).Find(&p)
	return p, r.Error
}
func socialTargets(p models.SocialVideoPlan) []socialTarget {
	a := []socialTarget{}
	_ = json.Unmarshal([]byte(p.TargetsJSON), &a)
	return a
}
func socialProducts(p models.SocialVideoPlan) []uint {
	a := []uint{}
	_ = json.Unmarshal([]byte(p.ProductIDsJSON), &a)
	return a
}
func (h *SocialVideoHandler) mediaReady() bool {
	store := agentCreativeStore(h.Agent.Cfg)
	_, err := exec.LookPath("ffmpeg")
	return store != nil && agentMediaURL(store.PublicBase) != "" && err == nil
}
func (h *SocialVideoHandler) Dashboard(c *gin.Context) {
	if !h.allowed(c) {
		return
	}
	ws := agentWS(c)
	p, err := socialReadPlan(h.DB, ws)
	if err != nil {
		agentFail(c, err)
		return
	}
	runs := []models.SocialVideoRun{}
	deliveries := []models.SocialVideoDelivery{}
	pages := []models.FacebookPage{}
	var account models.SocialVideoYouTube
	var tt models.SocialVideoTikTok
	if err = h.DB.Where("workspace_id=?", ws).Limit(1).Find(&tt).Error; err != nil {
		agentFail(c, err)
		return
	}
	if err = h.DB.Where("workspace_id=?", ws).Order("id DESC").Limit(40).Find(&runs).Error; err != nil {
		agentFail(c, err)
		return
	}
	ids := []uint{}
	for _, r := range runs {
		ids = append(ids, r.ID)
	}
	if len(ids) > 0 {
		if err = h.DB.Where("workspace_id=? AND run_id IN ?", ws, ids).Order("id").Find(&deliveries).Error; err != nil {
			agentFail(c, err)
			return
		}
	}
	if err = h.DB.Where("workspace_id=? AND is_connected=TRUE", ws).Order("name").Find(&pages).Error; err != nil {
		agentFail(c, err)
		return
	}
	if err = h.DB.Where("workspace_id=?", ws).Limit(1).Find(&account).Error; err != nil {
		agentFail(c, err)
		return
	}
	var profile models.AgentProfile
	h.DB.Where("workspace_id=?", ws).Limit(1).Find(&profile)
	c.JSON(200, gin.H{"plan": p, "studio_languages": studioList(p.StudioLanguages), "mac_online": macOnline(ws), "omnivoice_available": omniReady(), "tts_available": businessTTSAvailable(h.Agent), "targets": socialTargets(p), "product_ids": socialProducts(p), "runs": runs, "deliveries": deliveries, "pages": pages, "youtube": account, "tiktok": tt, "tiktok_available": h.tiktokConfig() != nil, "youtube_available": h.youtubeConfig() != nil, "media_available": h.mediaReady(), "generative_available": h.Agent.generativeAvailable(), "agent_enabled": profile.Enabled && agentFlag(h.DB, "PAGEPILOT_AGENT_ENABLED"), "publish_available": agentFlag(h.DB, "PAGEPILOT_AGENT_PUBLISH_ENABLED"), "daily_limit": agentDailyLimit(h.DB, ws)})
}
func socialCheckInput(req socialPlanInput, now time.Time) error {
	if !validVoice(req.StudioVoice, req.StudioNarration) || !studioValid(req.StudioLanguages, req.StudioNarration, req.Generative) {
		return ae(400, "social_invalid_plan")
	}
	if !req.Confirm || req.SiteID == 0 || len(req.ProductIDs) > 100 || len(req.Targets) == 0 || len(req.Targets) > 8 || (req.IntervalHours != 8 && req.IntervalHours != 12 && req.IntervalHours != 24 && req.IntervalHours != 48) || req.StartAt.Before(now.Add(time.Minute)) || req.StartAt.After(now.Add(30*24*time.Hour)) {
		return ae(400, "social_invalid_plan")
	}
	seen := map[uint]bool{}
	for _, id := range req.ProductIDs {
		if id == 0 || seen[id] {
			return ae(400, "social_invalid_plan")
		}
		seen[id] = true
	}
	keys := map[string]bool{}
	for _, t := range req.Targets {
		if t.Direct && (t.Channel != "tiktok" || t.AccountID == "export") {
			return ae(400, "social_invalid_target")
		}
		k := t.Channel + ":" + t.AccountID
		if t.Channel == "tiktok" {
			k = t.Channel
		}
		if keys[k] {
			return ae(400, "social_invalid_plan")
		}
		keys[k] = true
		switch t.Channel {
		case "facebook", "instagram":
			if !socialNumeric(t.PageID) || !socialNumeric(t.AccountID) || (t.Channel == "facebook" && t.PageID != t.AccountID) {
				return ae(400, "social_invalid_target")
			}
		case "youtube":
			if t.AccountID == "" || t.Version == "" || !req.YouTubeCertified || (req.YouTubePrivacy != "public" && req.YouTubePrivacy != "unlisted" && req.YouTubePrivacy != "private") {
				return ae(400, "social_youtube_consent")
			}
		case "tiktok":
			if t.AccountID != "export" && (t.AccountID == "" || t.Version == "") {
				return ae(400, "social_invalid_target")
			}
		default:
			return ae(400, "social_invalid_target")
		}
	}
	return nil
}
func (h *SocialVideoHandler) Save(c *gin.Context) {
	if !h.allowed(c) {
		return
	}
	var req socialPlanInput
	if !agentBody(c, &req) {
		return
	}
	if err := socialCheckInput(req, time.Now()); err != nil {
		agentFail(c, err)
		return
	}
	ws := agentWS(c)
	if req.StudioNarration && !voiceReady(h.Agent, ws, req.StudioVoice) {
		agentFail(c, ae(409, "studio_voice_failed"))
		return
	}
	if !h.mediaReady() || (req.Generative && !h.Agent.generativeAvailable()) {
		agentFail(c, ae(409, "social_media_unavailable"))
		return
	}
	if !agentFlag(h.DB, "PAGEPILOT_AGENT_ENABLED") || !agentFlag(h.DB, "PAGEPILOT_AGENT_PUBLISH_ENABLED") {
		agentFail(c, ae(409, "publishing_disabled"))
		return
	}
	// Resolve names and account IDs on the server. Instagram links are checked against Meta, not trusted from UI.
	for i, t := range req.Targets {
		resolved, err := h.resolveTarget(c.Request.Context(), ws, t)
		if err != nil {
			agentFail(c, err)
			return
		}
		req.Targets[i] = resolved
	}
	var p models.SocialVideoPlan
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		profile, err := agentLockedProfile(tx, ws)
		if err != nil {
			return err
		}
		if !profile.Enabled || !agentOwnerAllowed(tx, ws, true) {
			return ae(403, "agent_forbidden")
		}
		p, err = socialReadPlan(tx, ws)
		if err != nil {
			return err
		}
		if p.Revision != req.Revision {
			return ae(409, "conflict")
		}
		// Do not permit edits while an external submission is already in progress.
		var sending int64
		if err = tx.Model(&models.SocialVideoDelivery{}).Where("workspace_id=? AND status=?", ws, "sending").Count(&sending).Error; err != nil {
			return err
		}
		if sending > 0 {
			return ae(409, "social_sending")
		}
		var site models.Storefront
		if tx.Where("id=? AND user_id=? AND is_published=TRUE", req.SiteID, ws).First(&site).Error != nil {
			return ae(404, "resource_not_found")
		}
		if len(req.ProductIDs) > 0 {
			var count int64
			if err = tx.Model(&models.Product{}).Where("id IN ? AND user_id=? AND storefront_id=?", req.ProductIDs, ws, req.SiteID).Count(&count).Error; err != nil {
				return err
			}
			if count != int64(len(req.ProductIDs)) {
				return ae(404, "resource_not_found")
			}
		}
		for _, t := range req.Targets {
			if !socialTargetStillConnected(tx, ws, t) {
				return ae(409, "social_target_unavailable")
			}
		}
		if err = socialCancelPending(tx, ws); err != nil {
			return err
		}
		products, _ := json.Marshal(req.ProductIDs)
		targets, _ := json.Marshal(req.Targets)
		now := time.Now()
		p = models.SocialVideoPlan{WorkspaceID: ws, Revision: p.Revision + 1, Enabled: true, SiteID: req.SiteID, ProductIDsJSON: string(products), TargetsJSON: string(targets), IntervalHours: req.IntervalHours, NextRunAt: req.StartAt.UTC(), Generative: req.Generative, StudioLanguages: strings.Join(req.StudioLanguages, ","), StudioVoice: req.StudioVoice, StudioNarration: req.StudioNarration, YouTubePrivacy: req.YouTubePrivacy, ApprovedBy: agentActor(c), ApprovedAt: &now}
		if err = tx.Save(&p).Error; err != nil {
			return err
		}
		return agentAudit(tx, ws, 0, agentActor(c), "social_plan_approved")
	})
	if err != nil {
		agentFail(c, err)
		return
	}
	h.wake.Wake()
	c.JSON(200, gin.H{"plan": p, "targets": socialTargets(p)})
}
func socialCancelPending(tx *gorm.DB, ws uint) error {
	// A started provider request cannot be recalled. Its result remains independently visible.
	if err := tx.Model(&models.SocialVideoRun{}).Where("workspace_id=? AND status=? ", ws, "generating").Update("status", "cancelled").Error; err != nil {
		return err
	}
	if err := tx.Model(&models.SocialVideoDelivery{}).Where("workspace_id=? AND status IN ?", ws, []string{"pending", "polling", "waiting", "review"}).Update("status", "cancelled").Error; err != nil {
		return err
	}
	return tx.Model(&models.AgentCampaign{}).Where("workspace_id=? AND request_key LIKE ? AND status IN ?", ws, socialPrefix+"%", []string{"queued", "generating"}).Updates(map[string]any{"status": "cancelled", "lease_until": nil}).Error
}
func (h *SocialVideoHandler) Pause(c *gin.Context) {
	if !h.allowed(c) {
		return
	}
	ws := agentWS(c)
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if _, err := agentLockedProfile(tx, ws); err != nil {
			return err
		}
		if err := tx.Model(&models.SocialVideoPlan{}).Where("workspace_id=?", ws).Updates(map[string]any{"enabled": false, "revision": gorm.Expr("revision+1")}).Error; err != nil {
			return err
		}
		if err := socialCancelPending(tx, ws); err != nil {
			return err
		}
		return agentAudit(tx, ws, 0, agentActor(c), "social_plan_paused")
	})
	if err != nil {
		agentFail(c, err)
		return
	}
	c.JSON(200, gin.H{"status": "paused"})
}
func socialPlanActive(db *gorm.DB, ws uint, rev int) bool {
	if !agentFlag(db, "PAGEPILOT_AGENT_PUBLISH_ENABLED") || !agentOwnerAllowed(db, ws, true) {
		return false
	}
	var p models.SocialVideoPlan
	var profile models.AgentProfile
	return db.Where("workspace_id=? AND revision=? AND enabled=TRUE AND approved_by=? AND approved_at IS NOT NULL", ws, rev, ws).First(&p).Error == nil && db.Where("workspace_id=? AND enabled=TRUE", ws).First(&profile).Error == nil
}
func socialCampaignActive(db *gorm.DB, j models.AgentCampaign) bool {
	if !strings.HasPrefix(j.RequestKey, socialPrefix) {
		return true
	}
	var r models.SocialVideoRun
	return db.Where("campaign_id=? AND workspace_id=? AND status=?", j.ID, j.WorkspaceID, "generating").First(&r).Error == nil && time.Since(r.Slot) <= time.Hour && socialPlanActive(db, j.WorkspaceID, r.PlanRevision)
}
func socialHasPhoto(p models.Product) bool {
	for _, m := range p.Media {
		if m.Type == "image" && m.URL != "" || m.Poster != "" {
			return true
		}
	}
	return false
}

// Select the next eligible product in stable ID order, then wrap. A missed slot is not backfilled.
func (h *SocialVideoHandler) enqueue(ws uint, now time.Time) error {
	created := false
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		profile, err := agentLockedProfile(tx, ws)
		if err != nil {
			return err
		}
		p, err := socialReadPlan(tx, ws)
		if err != nil {
			return err
		}
		if !p.Enabled || !profile.Enabled || p.NextRunAt.After(now) || !socialPlanActive(tx, ws, p.Revision) {
			return nil
		}
		if p.IntervalHours != 8 && p.IntervalHours != 12 && p.IntervalHours != 24 && p.IntervalHours != 48 {
			return errors.New("invalid interval")
		}
		slot := p.NextRunAt
		p.NextRunAt = p.NextRunAt.Add(time.Duration(p.IntervalHours) * time.Hour)
		if !p.NextRunAt.After(now) {
			p.NextRunAt = now.Add(time.Duration(p.IntervalHours) * time.Hour)
		}
		skip := func(code string) error { p.LastError = code; return tx.Save(&p).Error }
		if now.Sub(slot) > time.Hour {
			return skip("social_missed_slot")
		}
		available := false
		for _, t := range socialTargets(p) {
			if socialTargetStillConnected(tx, ws, t) {
				available = true
				break
			}
		}
		if !available {
			return skip("social_target_unavailable")
		}
		langs := studioList(p.StudioLanguages)
		if !validVoice(p.StudioVoice, p.StudioNarration) || !studioValid(langs, p.StudioNarration, p.Generative) {
			return skip("social_invalid_plan")
		}
		if p.StudioNarration && !voiceReady(h.Agent, ws, p.StudioVoice) {
			return skip("studio_voice_failed")
		}
		if !h.mediaReady() || (p.Generative && !h.Agent.generativeAvailable()) {
			return skip("social_media_unavailable")
		}
		// At most one unfinished run for this workspace. No queue bursts on recovery.
		var count int64
		if err = tx.Model(&models.SocialVideoRun{}).Where("workspace_id=? AND status=?", ws, "generating").Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return skip("social_previous_pending")
		}
		if err = tx.Model(&models.SocialVideoDelivery{}).Where("workspace_id=? AND status IN ?", ws, []string{"pending", "sending", "polling"}).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return skip("social_previous_pending")
		}
		if err = tx.Model(&models.AgentCampaign{}).Where("workspace_id=? AND created_at>=?", ws, now.Add(-24*time.Hour)).Count(&count).Error; err != nil {
			return err
		}
		if count >= int64(agentDailyLimit(tx, ws)) {
			return skip("daily_limit")
		}
		if b, e := businessSetting(tx, ws); e != nil {
			return e
		} else if ok, e := businessBudgetAllows(tx, ws, b); e != nil {
			return e
		} else if !ok {
			return skip("daily_limit")
		}
		var site models.Storefront
		if tx.Where("id=? AND user_id=? AND is_published=TRUE", p.SiteID, ws).First(&site).Error != nil {
			return skip("site_unavailable")
		}
		var product models.Product
		// Scan in small batches, starting after the last product; no arbitrary URLs or other tenant rows.
		for _, after := range []bool{true, false} {
			cursor := uint(0)
			if after {
				cursor = p.LastProductID
			}
			for {
				q := tx.Where("user_id=? AND storefront_id=? AND is_active=TRUE AND stock<>0 AND id>?", ws, p.SiteID, cursor)
				if !after {
					q = q.Where("id<=?", p.LastProductID)
				}
				if ids := socialProducts(p); len(ids) > 0 {
					q = q.Where("id IN ?", ids)
				}
				rows := []models.Product{}
				if err = q.Order("id").Limit(100).Find(&rows).Error; err != nil {
					return err
				}
				for _, row := range rows {
					cursor = row.ID
					if socialHasPhoto(row) {
						product = row
						break
					}
				}
				if product.ID != 0 || len(rows) < 100 {
					break
				}
			}
			if product.ID != 0 {
				break
			}
		}
		if product.ID == 0 {
			return skip("social_no_products")
		}
		j := models.AgentCampaign{WorkspaceID: ws, SiteID: p.SiteID, ProductID: product.ID, ProductName: product.Name, ProductHash: agentFingerprint(product), RequestKey: fmt.Sprintf("%s%d-%d", socialPrefix, p.Revision, slot.UnixNano()), Goal: "sales", CreativeEnabled: true, GenerativeEnabled: p.Generative, BrandVoice: profile.BrandVoice, Status: "queued", CreatedBy: p.ApprovedBy}
		if err = tx.Create(&j).Error; err != nil {
			return err
		}
		r := models.SocialVideoRun{WorkspaceID: ws, PlanRevision: p.Revision, Slot: slot, CampaignID: j.ID, ProductName: product.Name, Status: "generating"}
		// Independent per-product rotation, even when the catalogue changes.
		if len(langs) > 0 {
			var previous int64
			if err = tx.Table("social_video_runs AS r").Joins("JOIN agent_campaigns AS c ON c.id=r.campaign_id AND c.workspace_id=r.workspace_id").Where("r.workspace_id=? AND r.plan_revision=? AND c.product_id=?", ws, p.Revision, product.ID).Count(&previous).Error; err != nil {
				return err
			}
			r.StudioLanguage = langs[previous%int64(len(langs))]
			r.StudioNarration = p.StudioNarration
			r.StudioVoice = p.StudioVoice
		}
		if err = tx.Create(&r).Error; err != nil {
			return err
		}
		for _, t := range socialTargets(p) {
			d := models.SocialVideoDelivery{WorkspaceID: ws, RunID: r.ID, Channel: t.Channel, AccountID: t.AccountID, AccountName: t.AccountName, PageID: t.PageID, ConnectionVersion: t.Version, Direct: t.Direct, Status: "waiting"}
			if err = tx.Create(&d).Error; err != nil {
				return err
			}
		}
		p.LastProductID = product.ID
		p.LastError = ""
		if err = tx.Save(&p).Error; err != nil {
			return err
		}
		created = true
		return agentAudit(tx, ws, j.ID, 0, "social_video_queued")
	})
	if created && err == nil {
		h.Agent.wake.Wake()
	}
	return err
}
func (h *SocialVideoHandler) syncRun(id uint) error {
	return h.DB.Transaction(func(tx *gorm.DB) error {
		var r models.SocialVideoRun
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND status=?", id, "generating").First(&r).Error; err != nil {
			return err
		}
		complete := func(status, code string) error {
			if err := tx.Model(&models.SocialVideoDelivery{}).Where("run_id=? AND workspace_id=? AND status=?", r.ID, r.WorkspaceID, "waiting").Updates(map[string]any{"status": status, "error_code": code}).Error; err != nil {
				return err
			}
			r.Status = status
			r.ErrorCode = code
			return tx.Save(&r).Error
		}
		if !socialPlanActive(tx, r.WorkspaceID, r.PlanRevision) {
			return complete("cancelled", "social_paused")
		}
		var j models.AgentCampaign
		if err := tx.Where("id=? AND workspace_id=?", r.CampaignID, r.WorkspaceID).First(&j).Error; err != nil {
			return err
		}
		if j.Status == "queued" || j.Status == "generating" {
			return nil
		}
		if j.Status != "ready" {
			switch j.ErrorCode {
			case "studio_voice_failed", "studio_script_failed", "studio_render_failed":
				return complete("failed", j.ErrorCode)
			}
			return complete("failed", "social_generation_failed")
		}
		v := readAgentCreative(j.CreativeJSON)
		d, err := agents.DecodeDraft(j.DraftJSON)
		if r.StudioLanguage != "" && (v.StudioLanguage != r.StudioLanguage || v.Narrated != r.StudioNarration) {
			return complete("failed", "studio_render_failed")
		}
		if err != nil || !v.VideoGenerated || (!v.BusinessVideo && !v.AIVideo) || agentMediaURL(v.VideoURL) == "" {
			return complete("failed", "social_video_missing")
		}
		site, p, err := agentProduct(tx, r.WorkspaceID, j.SiteID, j.ProductID, false)
		if err != nil || !agentPublic(site, p) || agentFingerprint(p) != j.ProductHash {
			return complete("failed", "stale_product")
		}
		// No text-only fallback. Deliver only the actual generated video.
		r.Caption = d.Posts[0]
		r.VideoURL = v.VideoURL
		r.Status = "ready"
		if err = tx.Save(&r).Error; err != nil {
			return err
		}
		if err = tx.Model(&models.SocialVideoDelivery{}).Where("run_id=? AND workspace_id=? AND status=? AND channel=? AND account_id=?", r.ID, r.WorkspaceID, "waiting", "tiktok", "export").Update("status", "export_ready").Error; err != nil {
			return err
		}
		tt := tx.Model(&models.SocialVideoDelivery{}).Where("run_id=? AND workspace_id=? AND status=? AND channel=?", r.ID, r.WorkspaceID, "waiting", "tiktok")
		media := v.TikTokURL
		if v.AIVideo {
			media = v.VideoURL
		}
		if agentMediaURL(media) == "" {
			if err = tt.Updates(map[string]any{"status": "failed", "error_code": "social_video_missing"}).Error; err != nil {
				return err
			}
		} else {
			if err = tt.Updates(map[string]any{"review_url": media, "status": gorm.Expr("CASE WHEN direct THEN 'review' ELSE 'pending' END"), "next_at": time.Now()}).Error; err != nil {
				return err
			}
		}
		return tx.Model(&models.SocialVideoDelivery{}).Where("run_id=? AND workspace_id=? AND status=?", r.ID, r.WorkspaceID, "waiting").Updates(map[string]any{"status": "pending", "next_at": time.Now()}).Error
	})
}
func (h *SocialVideoHandler) runWorker() {
	for {
		if agentFlag(h.DB, "PAGEPILOT_AGENT_PUBLISH_ENABLED") {
			now := time.Now()
			// No retry after a process dies during a provider-side action: platform may have accepted it.
			h.DB.Model(&models.SocialVideoDelivery{}).Where("status=? AND lease_until<?", "sending", now).Updates(map[string]any{"status": "uncertain", "error_code": "social_uncertain", "lease_until": nil})
			var plans []models.SocialVideoPlan
			if h.DB.Where("enabled=TRUE AND next_run_at<=?", now).Order("next_run_at").Limit(20).Find(&plans).Error == nil {
				for _, p := range plans {
					if e := h.enqueue(p.WorkspaceID, now); e != nil {
						log.Printf("[social-video] enqueue failed workspace %d", p.WorkspaceID)
					}
				}
			}
			var runs []models.SocialVideoRun
			if h.DB.Where("status=?", "generating").Order("id").Limit(30).Find(&runs).Error == nil {
				for _, r := range runs {
					_ = h.syncRun(r.ID)
				}
			}
			h.DB.Model(&models.SocialVideoDelivery{}).Where("status='review' AND run_id IN (?)", h.DB.Model(&models.SocialVideoRun{}).Select("id").Where("slot<?", now.Add(-7*24*time.Hour))).Updates(map[string]any{"status": "cancelled", "error_code": "social_paused_or_stale"})
			h.checkSubmissions()
			for i := 0; i < 5; i++ {
				if !h.deliverOne() {
					break
				}
			}
		}
		h.wake.Sleep(30 * time.Second)
	}
}
