package handlers

import (
	"context"
	"net/url"
	"time"

	"fb-multipage-crm/internal/models"
	"gorm.io/gorm"
)

// Receipt checks are read-only. A platform accepting an upload does not establish visibility.
func (h *SocialVideoHandler) receipt(ctx context.Context, d models.SocialVideoDelivery) (state, visibility string) {
	switch d.Channel {
	case "facebook":
		if !socialNumeric(d.ExternalID) {
			return
		}
		_, token, e := h.pageToken(h.DB, d.WorkspaceID, d.PageID)
		if e != nil {
			return
		}
		var resp struct {
			ID        string
			Published *bool
			Status    struct {
				Video string `json:"video_status"`
			}
		}
		if h.provider(ctx, "GET", socialGraph+"/"+d.ExternalID+"?fields=id,published,status", token, nil, "", &resp) != nil || resp.ID != d.ExternalID {
			return
		}
		if resp.Status.Video == "error" {
			return "failed", ""
		}
		if resp.Status.Video == "ready" && resp.Published != nil && *resp.Published {
			return "published", ""
		}
	case "youtube":
		token, e := h.youtubeAccess(ctx, d.WorkspaceID, d.AccountID, d.ConnectionVersion)
		if e != nil {
			return
		}
		var resp struct {
			Items []struct {
				ID     string
				Status struct {
					Upload  string `json:"uploadStatus"`
					Privacy string `json:"privacyStatus"`
				}
			}
		}
		if h.provider(ctx, "GET", "https://www.googleapis.com/youtube/v3/videos?part=status&id="+url.QueryEscape(d.ExternalID), token, nil, "", &resp) != nil || len(resp.Items) != 1 || resp.Items[0].ID != d.ExternalID {
			return
		}
		s := resp.Items[0].Status
		switch s.Upload {
		case "failed", "rejected", "deleted":
			return "failed", ""
		case "processed":
			switch s.Privacy {
			case "private", "unlisted":
				return "processed", s.Privacy
			case "public":
				return "published", s.Privacy
			}
		}
	}
	return
}
func (h *SocialVideoHandler) checkSubmissions() {
	var list []models.SocialVideoDelivery
	if h.DB.Where("status='submitted' AND next_at<=? AND COALESCE(checks,0)<12", time.Now()).Order("next_at").Limit(5).Find(&list).Error != nil {
		return
	}
	for _, d := range list {
		if !agentFlag(h.DB, "PAGEPILOT_AGENT_PUBLISH_ENABLED") {
			return
		}
		q := h.DB.Model(&models.SocialVideoDelivery{}).Where("id=? AND status='submitted' AND next_at<=? AND COALESCE(checks,0)=?", d.ID, time.Now(), d.Checks).Updates(map[string]any{"checks": gorm.Expr("COALESCE(checks,0)+1"), "next_at": time.Now().Add(2 * time.Minute)})
		if q.Error != nil || q.RowsAffected != 1 {
			continue
		}
		if !agentOwnerAllowed(h.DB, d.WorkspaceID, true) {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		state, visibility := h.receipt(ctx, d)
		cancel()
		if state == "" && d.Checks >= 11 {
			state = "uncertain"
		}
		if state == "" {
			continue
		}
		fields := map[string]any{"status": state, "visibility": visibility}
		if state == "failed" {
			fields["error_code"] = "social_provider_failed"
		} else if state == "uncertain" {
			fields["error_code"] = "social_uncertain"
		}
		h.DB.Model(&models.SocialVideoDelivery{}).Where("id=? AND workspace_id=? AND status='submitted'", d.ID, d.WorkspaceID).Updates(fields)
	}
}
