package handlers

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"fb-multipage-crm/internal/models"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const proReply = "pro_reply"

type proContact struct {
	ID     uint       `json:"id"`
	Name   string     `json:"name"`
	Lead   string     `json:"lead"`
	Unread int        `json:"unread"`
	Last   *time.Time `json:"last"`
	Reason string     `json:"reason"`
	PSID   string     `gorm:"column:psid" json:"-"`
	Token  string     `json:"-"`
}

// Only incoming messages can start the reply window. Never expose PSIDs or
// subscription tokens to the browser. Collapse duplicate threads per Page.
func proContacts(db *gorm.DB, ws int64, page string, now time.Time) ([]proContact, error) {
	var rows []proContact
	err := db.Raw(`WITH contacts AS (
 SELECT DISTINCT ON(c.customer_ps_id) c.id,c.customer_name AS name,c.lead_status AS lead,c.unread_count AS unread,c.customer_ps_id AS psid,
 (SELECT max(sent_at) FROM messages WHERE conversation_id=c.id AND sender_type='customer' AND sent_at>'2000-01-01') AS last
 FROM conversations c WHERE c.workspace_id=? AND c.page_id=? AND trim(c.customer_ps_id)<>''
 ORDER BY c.customer_ps_id,c.last_message_time DESC,c.id DESC)
 SELECT *,CASE WHEN lead='closed' THEN 'closed'
 WHEN last IS NULL OR last>? THEN 'unknown'
 WHEN EXISTS(SELECT 1 FROM broadcast_messages b WHERE b.page_id=? AND b.recipient_ps_id=contacts.psid AND
 (b.status IN ('pending','processing') OR (b.status='sent' AND b.sent_at>=?))) THEN 'recent'
 WHEN last>? THEN 'reply' ELSE 'expired' END AS reason
 FROM contacts ORDER BY last DESC NULLS LAST,id DESC LIMIT 2000`, ws, page, now, page, now.Add(-24*time.Hour), now.Add(-customerWindow)).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	var subs []MarketingSubscription
	err = followupAudience(db.Model(&MarketingSubscription{}), ws, now).Where("page_id=? AND status='active' AND (token_expires_at IS NULL OR token_expires_at>?)", page, now).Order("updated_at DESC,id DESC").Find(&subs).Error
	if err != nil {
		return nil, err
	}
	tokens := map[uint]string{}
	for _, sub := range subs {
		if _, ok := tokens[sub.ConversationID]; !ok {
			tokens[sub.ConversationID] = sub.Token
		}
	}
	for i := range rows {
		r := &rows[i]
		if r.Reason == "expired" && tokens[r.ID] != "" {
			r.Reason = "paid"
			r.Token = tokens[r.ID]
		}
	}
	return rows, nil
}

func (h *BroadcastHandler) ProAudience(c *gin.Context) {
	p, ok := ownedPage(h.DB, wsID(c), c.Query("page_id"))
	if !ok || !p.IsConnected || tenantOf(c).Viewing {
		c.AbortWithStatus(403)
		return
	}
	rows, err := proContacts(h.DB, wsID(c), p.PageID, time.Now())
	if err != nil {
		c.AbortWithStatus(500)
		return
	}
	c.JSON(200, gin.H{"contacts": rows, "marketing_ready": h.marketingConfigError() == ""})
}

func (h *BroadcastHandler) ProCreate(c *gin.Context) {
	var req struct {
		Page   string                `json:"page_id"`
		IDs    []uint                `json:"ids"`
		Text   string                `json:"text"`
		Name   string                `json:"name"`
		Mode   string                `json:"mode"`
		Budget int64                 `json:"budget"`
		Title  string                `json:"title"`
		Files  []BroadcastAttachment `json:"files"`
	}
	ws := wsID(c)
	if c.ShouldBindJSON(&req) != nil || ws <= 0 || tenantOf(c).Viewing || len(req.IDs) == 0 || len(req.IDs) > 2000 ||
		strings.TrimSpace(req.Name) == "" || len(req.Name) > 400 || strings.TrimSpace(req.Text) == "" ||
		(req.Mode != "reply" && req.Mode != "paid") {
		c.AbortWithStatus(400)
		return
	}
	paid := req.Mode == "paid"
	if paid && (req.Budget <= 0 || h.marketingConfigError() != "" || strings.TrimSpace(req.Title) == "" || utf8.RuneCountInString(req.Title) > 80 || len(req.Files) > 0) {
		c.AbortWithStatus(400)
		return
	}
	files, err := validateBroadcastAttachments(req.Files)
	if err != nil {
		c.AbortWithStatus(400)
		return
	}
	tpl, _ := json.Marshal([]string{req.Text})
	attachments, _ := json.Marshal(files)
	camp := BroadcastCampaign{PageID: req.Page, FollowupWorkspace: ws, Name: strings.TrimSpace(req.Name), TargetMode: proReply, DeliveryMode: "standard", OutOfWindowTag: "NONE", TemplatesJSON: string(tpl), AttachmentsJSON: string(attachments), MinDelaySec: 5, MaxDelaySec: 10, BatchSize: 20, BatchPauseSec: 60, TotalRecipients: len(req.IDs), Status: "running"}
	if paid {
		camp.TargetMode = followupMode
		camp.DeliveryMode = "marketing"
		camp.MarketingDailyBudget = req.Budget
		camp.MarketingTitle = req.Title
	}
	// Serialize approvals on this Page. Recompute the full set before inserting
	// anything; never broaden an empty or changed selection to all contacts.
	err = h.DB.Transaction(func(tx *gorm.DB) error {
		var p models.FacebookPage
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("workspace_id=? AND page_id=? AND is_connected=true", ws, req.Page).Take(&p).Error; err != nil {
			return err
		}
		rows, err := proContacts(tx, ws, p.PageID, time.Now())
		if err != nil {
			return err
		}
		byID := map[uint]proContact{}
		for _, r := range rows {
			if r.Reason == req.Mode {
				byID[r.ID] = r
			}
		}
		var messages []BroadcastMessage
		for _, id := range req.IDs {
			r, ok := byID[id]
			if !ok {
				return errProSelection
			}
			delete(byID, id)
			name := strings.TrimSpace(r.Name)
			if name == "" {
				name = "anh/chị"
			}
			rendered := strings.NewReplacer("{{full_name}}", name, "{{page}}", p.Name).Replace(strings.TrimSpace(req.Text))
			if utf8.RuneCountInString(rendered) > 2000 || paid && utf8.RuneCountInString(rendered) > 80 {
				return errProSelection
			}
			messages = append(messages, BroadcastMessage{PageID: p.PageID, ConversationID: id, RecipientName: name, RecipientPSID: r.PSID, RenderedText: rendered, SubscriptionToken: r.Token, Status: "pending"})
		}
		if err = tx.Create(&camp).Error; err != nil {
			return err
		}
		for i := range messages {
			messages[i].CampaignID = camp.ID
		}
		return tx.CreateInBatches(&messages, 100).Error
	})
	if errors.Is(err, errProSelection) {
		c.AbortWithStatus(409)
		return
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.AbortWithStatus(403)
		return
	}
	if err != nil {
		c.AbortWithStatus(500)
		return
	}
	broadcastWake.Wake()
	c.JSON(201, gin.H{"id": camp.ID, "count": camp.TotalRecipients})
}

var errProSelection = errors.New("selection changed")

func proReplyOK(db *gorm.DB, camp BroadcastCampaign, msg BroadcastMessage, now time.Time) bool {
	var count int64
	err := db.Model(&models.Conversation{}).Where("id=? AND workspace_id=? AND page_id=? AND customer_ps_id=? AND lead_status <> 'closed'", msg.ConversationID, camp.FollowupWorkspace, camp.PageID, msg.RecipientPSID).
		Where("EXISTS (SELECT 1 FROM facebook_pages p WHERE p.page_id=conversations.page_id AND p.workspace_id=conversations.workspace_id AND p.is_connected=true)").
		Where("(SELECT MAX(sent_at) FROM messages m WHERE m.conversation_id=conversations.id AND m.sender_type='customer') BETWEEN ? AND ?", now.Add(-customerWindow), now).Count(&count).Error
	return err == nil && count == 1 && msg.PageID == camp.PageID
}
