package handlers

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"time"
)

const followupMode = "subscribers_followup"

// Separate route so a stale server can never interpret this mode as "all".
func (h *BroadcastHandler) CreateFollowup(c *gin.Context) {
	h.createCampaign(c, true)
}

// Match both the CRM conversation and its current Page owner. Only incoming
// messages count, even if a staff member replied more recently.
func followupAudience(db *gorm.DB, ws int64, now time.Time) *gorm.DB {
	return db.Where(`marketing_subscriptions.recipient_ps_id <> '' AND trim(marketing_subscriptions.token) <> ''
 AND EXISTS (SELECT 1 FROM conversations c JOIN facebook_pages p ON p.page_id=c.page_id AND p.workspace_id=c.workspace_id
 WHERE c.id=marketing_subscriptions.conversation_id AND c.workspace_id=? AND p.is_connected=true
 AND c.page_id=marketing_subscriptions.page_id AND c.customer_ps_id=marketing_subscriptions.recipient_ps_id
 AND c.lead_status IN ('hesitant','follow_up')
 AND (c.next_follow_up_at IS NULL OR c.next_follow_up_at <= ?)
 AND (SELECT MAX(m.sent_at) FROM messages m WHERE m.conversation_id=c.id AND m.sender_type='customer' AND m.sent_at > '2000-01-01') <= ?)
 AND NOT EXISTS (SELECT 1 FROM marketing_subscriptions recent WHERE recent.page_id=marketing_subscriptions.page_id
 AND recent.recipient_ps_id=marketing_subscriptions.recipient_ps_id AND recent.last_sent_at >= ?)`, ws, now, now.Add(-24*time.Hour), now.Add(-marketingCooldown))
}

func (h *BroadcastHandler) eligibleFollowup(camp *BroadcastCampaign, msg BroadcastMessage, now time.Time) bool {
	if camp.PageID != msg.PageID || camp.FollowupWorkspace <= 0 || camp.Status != "running" {
		return false
	}
	var sub MarketingSubscription
	r := followupAudience(h.DB.Model(&MarketingSubscription{}), camp.FollowupWorkspace, now).
		Where("page_id=? AND conversation_id=? AND recipient_ps_id=? AND token=? AND status='active' AND (token_expires_at IS NULL OR token_expires_at>?)", msg.PageID, msg.ConversationID, msg.RecipientPSID, msg.SubscriptionToken, now).
		Where("NOT EXISTS (SELECT 1 FROM broadcast_messages b WHERE b.id < ? AND b.page_id=? AND b.recipient_ps_id=? AND b.status IN ('pending','processing') AND b.subscription_token <> '')", msg.ID, msg.PageID, msg.RecipientPSID).
		Take(&sub)
	return r.Error == nil
}
