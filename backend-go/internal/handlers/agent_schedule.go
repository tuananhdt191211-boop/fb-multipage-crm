package handlers

import (
	"encoding/json"
	"strings"
	"time"

	"fb-multipage-crm/internal/agents"
	"fb-multipage-crm/internal/models"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type agentApproval struct {
	Revision   int      `json:"revision"`
	PageIDs    []string `json:"page_ids"`
	StartAt    string   `json:"start_at"`
	GapMinutes int      `json:"gap_minutes"`
	ApplySEO   bool     `json:"apply_seo"`
	Media      []string `json:"media"`
}

func (h *AgentHandler) Approve(c *gin.Context) {
	if !h.available(c) {
		return
	}
	if !agentFlag(h.DB, "PAGEPILOT_AGENT_PUBLISH_ENABLED") {
		agentFail(c, ae(503, "publishing_disabled"))
		return
	}
	id, err := agentID(c)
	if err != nil {
		agentFail(c, err)
		return
	}
	var req agentApproval
	if !agentBody(c, &req) {
		return
	}
	start, err := validateAgentApproval(req)
	if err != nil {
		agentFail(c, err)
		return
	}
	ws := agentWS(c)
	actor := agentActor(c)
	var postIDs []uint
	err = h.DB.Transaction(func(tx *gorm.DB) error {
		profile, err := agentLockedProfile(tx, ws)
		if err != nil {
			return err
		}
		if !profile.Enabled || !agentOwnerAllowed(tx, ws, true) {
			return ae(403, "agent_forbidden")
		}
		return h.approveCampaignTx(tx, ws, actor, id, req, start, &postIDs)
	})
	if err != nil {
		agentFail(c, err)
		return
	}
	schedulerWake.Wake()
	c.JSON(200, gin.H{"post_ids": postIDs, "status": "scheduled"})
}

func validateAgentApproval(req agentApproval) (time.Time, error) {
	start, err := time.Parse(time.RFC3339, req.StartAt)
	if err != nil || req.Revision < 1 || len(req.PageIDs) < 1 || len(req.PageIDs) > 5 {
		return time.Time{}, ae(400, "invalid_input")
	}
	seen := map[string]bool{}
	for _, pageID := range req.PageIDs {
		if strings.TrimSpace(pageID) != pageID || pageID == "" || len(pageID) > 100 || seen[pageID] {
			return time.Time{}, ae(400, "invalid_input")
		}
		seen[pageID] = true
	}
	return start, nil
}

func (h *AgentHandler) approveCampaignTx(tx *gorm.DB, ws uint, actor int64, id uint, req agentApproval, start time.Time, postIDs *[]uint) error {
	var err error
	var campaign models.AgentCampaign
	if err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND workspace_id = ?", id, ws).First(&campaign).Error; err != nil {
		return ae(404, "resource_not_found")
	}
	if strings.HasPrefix(campaign.RequestKey,socialPrefix) { return ae(409,"conflict") }
	if campaign.Status != "ready" || campaign.Revision != req.Revision {
		return ae(409, "conflict")
	}
	draft, err := agents.DecodeDraft(campaign.DraftJSON)
	if err != nil {
		return ae(400, "invalid_draft")
	}
	if len(req.Media) > 0 && len(req.Media) != len(draft.Posts) {
		return ae(400, "invalid_media")
	}
	creative := readAgentCreative(campaign.CreativeJSON)
	times, err := agents.Schedule(time.Now(), start, req.GapMinutes, len(draft.Posts))
	if err != nil {
		return ae(400, "invalid_schedule")
	}
	s, p, err := agentProduct(tx, ws, campaign.SiteID, campaign.ProductID, true)
	if err != nil {
		return err
	}
	if agentFingerprint(p) != campaign.ProductHash {
		return ae(409, "stale_product")
	}
	if !agentPublic(s, p) {
		return ae(409, "site_unavailable")
	}
	var pages []models.FacebookPage
	if err = tx.Where("workspace_id = ? AND is_connected = TRUE AND page_id IN ?", ws, req.PageIDs).Order("page_id").Find(&pages).Error; err != nil {
		return err
	}
	if len(pages) != len(req.PageIDs) {
		return ae(400, "invalid_pages")
	}
	ids, names := []string{}, []string{}
	for _, page := range pages {
		ids = append(ids, page.PageID)
		names = append(names, page.Name)
	}
	pageJSON, _ := json.Marshal(ids)
	nameJSON, _ := json.Marshal(names)
	// Lưu post + trạng thái duyệt cùng transaction: không tạo trùng nếu request lặp lại.
	for i, caption := range draft.Posts {
		link, err := agentProductURL(h.Cfg, s, p, campaign.ID, i)
		if err != nil {
			return err
		}
		kind := "none"
		if len(req.Media) > 0 {
			kind = req.Media[i]
		}
		mediaURL, ok := creative.media(kind)
		if !ok {
			return ae(400, "invalid_media")
		}
		post := models.ScheduledPost{WorkspaceID: ws, AgentCampaignID: id, Content: caption + "\n\n" + link, MediaType: kind, MediaURL: mediaURL,
			PageIDsJSON: string(pageJSON), PageNamesJSON: string(nameJSON), ScheduledAt: times[i], Status: "pending"}
		if err = tx.Create(&post).Error; err != nil {
			return err
		}
		*postIDs = append(*postIDs, post.ID)
	}
	if req.ApplySEO {
		// Sản phẩm là dữ liệu live; chỉ sửa đúng 2 trường SEO đã duyệt.
		err = tx.Model(&models.Product{}).Where("id = ? AND user_id = ? AND storefront_id = ?", p.ID, ws, s.ID).
			Updates(map[string]any{"seo_title": oneLine(draft.SEOTitle, 160), "seo_description": oneLine(draft.SEODescription, 320)}).Error
		if err != nil {
			return err
		}
	}
	now := time.Now()
	approvalJSON, _ := json.Marshal(req)
	campaign.Status = "scheduled"
	campaign.ApprovedAt = &now
	campaign.ApprovedBy = &actor
	campaign.ApprovalJSON = string(approvalJSON)
	if err = tx.Save(&campaign).Error; err != nil {
		return err
	}
	return agentAudit(tx, ws, id, actor, "approved_scheduled")
}

// Được gọi lại ngay trước mỗi request Meta; không tin approval cũ hoặc quyền đã bị thu hồi.
func agentPostAllowed(db *gorm.DB, post models.ScheduledPost) bool {
	if post.AgentCampaignID == 0 {
		return true
	}
	if !agentFlag(db, "PAGEPILOT_AGENT_ENABLED") || !agentFlag(db, "PAGEPILOT_AGENT_PUBLISH_ENABLED") || !agentOwnerAllowed(db, post.WorkspaceID, true) {
		return false
	}
	var profile models.AgentProfile
	if db.Where("workspace_id = ? AND enabled = TRUE", post.WorkspaceID).First(&profile).Error != nil {
		return false
	}
	var campaign models.AgentCampaign
	if db.Where("id = ? AND workspace_id = ? AND status = ? AND approved_at IS NOT NULL", post.AgentCampaignID, post.WorkspaceID, "scheduled").First(&campaign).Error != nil {
		return false
	}
	if post.MediaType != "" && post.MediaType != "none" {
		media, ok := readAgentCreative(campaign.CreativeJSON).media(post.MediaType)
		if !ok || media != post.MediaURL {
			return false
		}
	}
	s, p, err := agentProduct(db, post.WorkspaceID, campaign.SiteID, campaign.ProductID, false)
	return err == nil && agentPublic(s, p) && agentFingerprint(p) == campaign.ProductHash
}

func agentBlockedPostMessage() string {
	return "Agent: campaign paused, product changed, or permission revoked"
}
