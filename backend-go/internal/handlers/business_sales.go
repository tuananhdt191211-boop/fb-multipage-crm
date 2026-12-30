package handlers

import (
	"fmt"
	"time"

	"fb-multipage-crm/internal/models"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Only the owner's current, scoped Sales Agent draft can seed an order proposal.
// No reservation, payment or message is sent by creating/approving the proposal.
func businessSalesFact(db *gorm.DB, ws, id uint, qty int) (models.BusinessOrderDraft, models.Storefront, error) {
	var out models.BusinessOrderDraft
	var d models.SalesAgentDraft
	var conv models.Conversation
	if db.Where("id=? AND workspace_id=? AND intent='buy' AND status IN ?", id, ws, []string{"ready", "sent"}).First(&d).Error != nil || d.ProductID == 0 {
		return out, models.Storefront{}, ae(404, "resource_not_found")
	}
	if db.Where("id=? AND workspace_id=? AND page_id=?", d.ConversationID, ws, d.PageID).First(&conv).Error != nil || !salesActorAllowed(db, ws, int64(ws), conv) {
		return out, models.Storefront{}, ae(403, "agent_forbidden")
	}
	if _, e := salesPage(db, ws, d.PageID); e != nil {
		return out, models.Storefront{}, e
	}
	profile, e := salesProfile(db, ws, d.PageID, false)
	if e != nil || !profile.Enabled || profile.SiteID != d.SiteID {
		return out, models.Storefront{}, ae(409, "conflict")
	}
	latest, e := salesLatest(db, d.ConversationID)
	if e != nil || latest.SenderType == "customer" && latest.ID != d.TriggerMessageID {
		return out, models.Storefront{}, ae(409, "conflict")
	}
	var newer int64
	if e := db.Model(&models.SalesAgentDraft{}).Where("workspace_id=? AND conversation_id=? AND id>?", ws, d.ConversationID, d.ID).Count(&newer).Error; e != nil {
		return out, models.Storefront{}, e
	}
	if newer > 0 {
		return out, models.Storefront{}, ae(409, "conflict")
	}
	s, p, e := agentProduct(db, ws, d.SiteID, d.ProductID, true)
	if e != nil || !agentPublic(s, p) {
		return out, s, ae(409, "site_unavailable")
	}
	var variants int64
	if e = db.Model(&models.ProductVariant{}).Where("storefront_id=? AND product_id=?", s.ID, p.ID).Count(&variants).Error; e != nil {
		return out, s, e
	}
	price, stock, name := p.Price, p.Stock, ""
	if variants > 0 || d.VariantID > 0 {
		var v models.ProductVariant
		if d.VariantID == 0 || db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND product_id=? AND storefront_id=?", d.VariantID, p.ID, s.ID).First(&v).Error != nil {
			return out, s, ae(409, "sales_product_changed")
		}
		price, stock, name = v.Price, v.Stock, v.Title
	}
	if price < 0 || qty < 1 || qty > 100 || stock >= 0 && qty > stock || price > 100000000000 {
		return out, s, ae(409, "sales_product_changed")
	}
	out = models.BusinessOrderDraft{WorkspaceID: ws, SalesDraftID: d.ID, ConversationID: conv.ID, SiteID: s.ID, ProductID: p.ID, VariantID: d.VariantID, ProductName: p.Name, VariantName: name, UnitPrice: price, Quantity: qty, Status: "review", Revision: 1}
	return out, s, nil
}
func (h *BusinessHandler) OrderDraft(c *gin.Context) {
	if !h.allowed(c, true) {
		return
	}
	ws := agentWS(c)
	if !salesOwner(h.DB, ws) {
		agentFail(c, ae(403, "agent_forbidden"))
		return
	}
	var req struct {
		SalesDraftID uint `json:"sales_draft_id"`
		Quantity     int  `json:"quantity"`
	}
	if !agentBody(c, &req) {
		return
	}
	if req.SalesDraftID == 0 || req.Quantity < 1 || req.Quantity > 100 {
		agentFail(c, ae(400, "invalid_input"))
		return
	}
	var d models.BusinessOrderDraft
	e := h.DB.Transaction(func(tx *gorm.DB) error {
		if _, e := agentLockedProfile(tx, ws); e != nil {
			return e
		}
		cfg, e := businessSetting(tx, ws)
		if e != nil {
			return e
		}
		if !cfg.Enabled {
			return ae(409, "agent_disabled")
		}
		d, _, e = businessSalesFact(tx, ws, req.SalesDraftID, req.Quantity)
		if e != nil {
			return e
		}
		q := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&d)
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected == 0 {
			return ae(409, "conflict")
		}
		return nil
	})
	if e != nil {
		agentFail(c, e)
		return
	}
	c.JSON(201, gin.H{"draft": d})
}
func (h *BusinessHandler) OrderAction(c *gin.Context) {
	if !h.allowed(c, true) {
		return
	}
	ws := agentWS(c)
	if !salesOwner(h.DB, ws) {
		agentFail(c, ae(403, "agent_forbidden"))
		return
	}
	id, e := agentID(c)
	if e != nil {
		agentFail(c, e)
		return
	}
	var req struct {
		Action   string `json:"action"`
		Revision int    `json:"revision"`
	}
	if !agentBody(c, &req) {
		return
	}
	var d models.BusinessOrderDraft
	link := ""
	e = h.DB.Transaction(func(tx *gorm.DB) error {
		if _, e := agentLockedProfile(tx, ws); e != nil {
			return e
		}
		if tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND workspace_id=?", id, ws).First(&d).Error != nil {
			return ae(404, "resource_not_found")
		}
		if d.Revision != req.Revision || d.Status != "review" {
			return ae(409, "conflict")
		}
		switch req.Action {
		case "approve":
			cfg, e := businessSetting(tx, ws)
			if e != nil {
				return e
			}
			if !cfg.Enabled {
				return ae(409, "agent_disabled")
			}
			current, site, e := businessSalesFact(tx, ws, d.SalesDraftID, d.Quantity)
			if e != nil {
				return e
			}
			if current.UnitPrice != d.UnitPrice || current.ProductID != d.ProductID || current.VariantID != d.VariantID || current.ProductName != d.ProductName || current.VariantName != d.VariantName {
				return ae(409, "sales_product_changed")
			}
			link = salesProductURL(h.Agent.Cfg, site, d.ProductID)
			if link == "" {
				return ae(409, "site_unavailable")
			}
			d.Status = "approved"
			d.ApprovedBy = agentActor(c)
		case "cancel":
			d.Status = "cancelled"
		default:
			return ae(400, "invalid_input")
		}
		d.Revision++
		return tx.Save(&d).Error
	})
	if e != nil {
		agentFail(c, e)
		return
	}
	c.JSON(200, gin.H{"draft": d, "product_url": link, "message": fmt.Sprintf("%s × %d", d.ProductName, d.Quantity)})
}
func (h *BusinessHandler) LeadFollowUp(c *gin.Context) {
	if !h.allowed(c, true) {
		return
	}
	ws := agentWS(c)
	if !salesOwner(h.DB, ws) {
		agentFail(c, ae(403, "agent_forbidden"))
		return
	}
	id, e := agentID(c)
	if e != nil {
		agentFail(c, e)
		return
	}
	var req struct {
		At time.Time `json:"at"`
	}
	if !agentBody(c, &req) {
		return
	}
	if req.At.Before(time.Now()) || req.At.After(time.Now().Add(30*24*time.Hour)) {
		agentFail(c, ae(400, "invalid_input"))
		return
	}
	e = h.DB.Transaction(func(tx *gorm.DB) error {
		var conv models.Conversation
		if tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND workspace_id=?", id, ws).First(&conv).Error != nil || !salesActorAllowed(tx, ws, int64(ws), conv) {
			return ae(404, "resource_not_found")
		}
		if _, e := salesPage(tx, ws, conv.PageID); e != nil {
			return e
		}
		// Reminder for staff, not an outbound message.
		return tx.Model(&conv).Updates(map[string]any{"next_follow_up_at": req.At}).Error
	})
	if e != nil {
		agentFail(c, e)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}
