package handlers

import (
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"fb-multipage-crm/internal/models"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const workflowBatchMax = 1000

func (h *AgentHandler) initWorkflow() {
	h.workflowWake = newWaker()
	if err := h.DB.AutoMigrate(&models.AgentWorkflowSetting{}, &models.AgentWorkflowItem{}); err != nil {
		log.Print("[agent-workflow] migration failed; existing Agent remains available")
		return
	}
	h.workflowReady = true
	go h.runWorkflow()
}

func (h *AgentHandler) wakeWorkflow() {
	if h != nil && h.workflowWake != nil {
		h.workflowWake.Wake()
	}
}

func workflowSetting(db *gorm.DB, ws uint) (models.AgentWorkflowSetting, error) {
	s := models.AgentWorkflowSetting{WorkspaceID: ws, Creative: true}
	err := db.Where("workspace_id = ?", ws).First(&s).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return models.AgentWorkflowSetting{WorkspaceID: ws, Creative: true}, nil
	}
	return s, err
}

func (h *AgentHandler) workflowWrite(c *gin.Context) bool {
	if !h.workflowReady {
		agentFail(c, ae(503, "workflow_unavailable"))
		return false
	}
	if agentActor(c) != int64(agentWS(c)) || !agentOwnerAllowed(h.DB, agentWS(c), false) {
		agentFail(c, ae(403, "agent_forbidden"))
		return false
	}
	return true
}

type workflowRow struct {
	models.AgentWorkflowItem
	CampaignStatus string `json:"campaign_status"`
	CampaignError  string `json:"campaign_error,omitempty"`
	PostCount      int64  `json:"post_count"`
	PublishedCount int64  `json:"published_count"`
	FailedCount    int64  `json:"failed_count"`
}

type workflowCount struct {
	Status string `json:"status"`
	Count  int64  `json:"count"`
}

func (h *AgentHandler) WorkflowStatus(c *gin.Context) {
	if !h.workflowReady {
		agentFail(c, ae(503, "workflow_unavailable"))
		return
	}
	ws := agentWS(c)
	s, err := workflowSetting(h.DB, ws)
	if err != nil {
		agentFail(c, err)
		return
	}
	var p models.AgentProfile
	if err = h.DB.Where("workspace_id = ?", ws).First(&p).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		agentFail(c, err)
		return
	}
	offset, _ := strconv.Atoi(c.Query("offset"))
	if offset < 0 || offset > 100000 {
		agentFail(c, ae(400, "invalid_input"))
		return
	}
	filter := c.Query("status")
	switch filter {
	case "", "waiting", "admitted", "blocked", "cancelled":
	default:
		agentFail(c, ae(400, "invalid_input"))
		return
	}
	counts := []workflowCount{}
	if err = h.DB.Model(&models.AgentWorkflowItem{}).Select("status, count(*) AS count").Where("workspace_id = ?", ws).Group("status").Scan(&counts).Error; err != nil {
		agentFail(c, err)
		return
	}
	stages := []workflowCount{}
	if err = h.DB.Table("agent_workflow_items AS i").Select("COALESCE(c.status, i.status) AS status, count(*) AS count").Joins("LEFT JOIN agent_campaigns AS c ON c.id = i.campaign_id AND c.workspace_id = i.workspace_id").Where("i.workspace_id = ?", ws).Group("COALESCE(c.status, i.status)").Scan(&stages).Error; err != nil {
		agentFail(c, err)
		return
	}
	rows := []workflowRow{}
	q := h.DB.Table("agent_workflow_items AS i").Select("i.*, COALESCE(c.status,'') AS campaign_status, COALESCE(c.error_code,'') AS campaign_error").
		Joins("LEFT JOIN agent_campaigns AS c ON c.id = i.campaign_id AND c.workspace_id = i.workspace_id").Where("i.workspace_id = ?", ws)
	if filter != "" {
		q = q.Where("i.status = ?", filter)
	}
	if err = q.Order("CASE WHEN i.status = 'waiting' THEN 0 WHEN i.status = 'blocked' THEN 1 ELSE 2 END, i.priority DESC, i.id DESC").Offset(offset).Limit(51).Scan(&rows).Error; err != nil {
		agentFail(c, err)
		return
	}
	hasMore := len(rows) > 50
	if hasMore {
		rows = rows[:50]
	}
	// Only summarize posts that belong to this workspace and the visible campaigns.
	ids := []uint{}
	for _, r := range rows {
		if r.CampaignID > 0 {
			ids = append(ids, r.CampaignID)
		}
	}
	if len(ids) > 0 {
		type stats struct {
			CampaignID                             uint
			PostCount, PublishedCount, FailedCount int64
		}
		statsRows := []stats{}
		err = h.DB.Model(&models.ScheduledPost{}).Select("agent_campaign_id AS campaign_id, count(*) AS post_count, count(*) FILTER (WHERE status = 'published') AS published_count, count(*) FILTER (WHERE status IN ('failed','partial')) AS failed_count").Where("workspace_id = ? AND agent_campaign_id IN ?", ws, ids).Group("agent_campaign_id").Scan(&statsRows).Error
		if err != nil {
			agentFail(c, err)
			return
		}
		by := map[uint]stats{}
		for _, st := range statsRows {
			by[st.CampaignID] = st
		}
		for i := range rows {
			st := by[rows[i].CampaignID]
			rows[i].PostCount = st.PostCount
			rows[i].PublishedCount = st.PublishedCount
			rows[i].FailedCount = st.FailedCount
		}
	}
	var quota int64
	if err = h.DB.Model(&models.AgentCampaign{}).Where("workspace_id = ? AND created_at >= ?", ws, time.Now().Add(-24*time.Hour)).Count(&quota).Error; err != nil {
		agentFail(c, err)
		return
	}
	c.JSON(200, gin.H{"settings": s, "items": rows, "counts": counts, "stages": stages, "has_more": hasMore, "used": quota, "limit": agentDailyLimit(h.DB,ws), "profile_enabled": p.Enabled, "available": h.ready && agentFlag(h.DB, "PAGEPILOT_AGENT_ENABLED"), "generative_available": h.generativeAvailable()})
}

func (h *AgentHandler) WorkflowSave(c *gin.Context) {
	if !h.workflowWrite(c) {
		return
	}
	var req struct {
		Enabled    *bool `json:"enabled"`
		AutoEnroll *bool `json:"auto_enroll"`
		Creative   *bool `json:"creative"`
		Revision   int   `json:"revision"`
	}
	if !agentBody(c, &req) {
		return
	}
	if req.Enabled == nil || req.AutoEnroll == nil || req.Creative == nil || req.Revision < 0 {
		agentFail(c, ae(400, "invalid_input"))
		return
	}
	ws := agentWS(c)
	var result models.AgentWorkflowSetting
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		p, err := agentLockedProfile(tx, ws)
		if err != nil {
			return err
		}
		if !agentOwnerAllowed(tx, ws, false) {
			return ae(403, "agent_forbidden")
		}
		if *req.Enabled && (!p.Enabled || !agentFlag(tx, "PAGEPILOT_AGENT_ENABLED")) {
			return ae(409, "agent_disabled")
		}
		result, err = workflowSetting(tx, ws)
		if err != nil {
			return err
		}
		if result.Revision != req.Revision {
			return ae(409, "conflict")
		}
		result.Enabled, result.AutoEnroll, result.Creative = *req.Enabled, *req.AutoEnroll, *req.Creative
		result.Revision++
		return tx.Save(&result).Error
	})
	if err != nil {
		agentFail(c, err)
		return
	}
	h.wakeWorkflow()
	c.JSON(200, gin.H{"settings": result})
}

func workflowAdd(tx *gorm.DB, ws, site uint, p models.Product, actor int64, creative, generative bool) (bool, error) {
	item := models.AgentWorkflowItem{WorkspaceID: ws, SiteID: site, ProductID: p.ID, ProductName: p.Name, Creative: creative, Generative: generative, Status: "waiting", CreatedBy: actor}
	r := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&item)
	return r.RowsAffected == 1, r.Error
}

// Bulk intake is idempotent per workspace/site/product and never creates billable work until quota admission.
func (h *AgentHandler) WorkflowEnqueue(c *gin.Context) {
	if !h.workflowWrite(c) || !h.available(c) {
		return
	}
	var req struct {
		SiteID      uint   `json:"site_id"`
		ProductIDs  []uint `json:"product_ids"`
		All         bool   `json:"all"`
		Creative    bool   `json:"creative"`
		Generative  bool   `json:"generative"`
		ConfirmCost bool   `json:"confirm_cost"`
	}
	if !agentBody(c, &req) {
		return
	}
	if req.SiteID == 0 || req.All == (len(req.ProductIDs) > 0) || len(req.ProductIDs) > workflowBatchMax || req.Generative && (!req.Creative || !req.ConfirmCost || !h.generativeAvailable()) {
		agentFail(c, ae(400, "invalid_input"))
		return
	}
	ws := agentWS(c)
	added, existing := 0, 0
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		p, err := agentLockedProfile(tx, ws)
		if err != nil {
			return err
		}
		s, err := workflowSetting(tx, ws)
		if err != nil {
			return err
		}
		if !p.Enabled || !s.Enabled || !agentOwnerAllowed(tx, ws, false) || !agentFlag(tx, "PAGEPILOT_AGENT_ENABLED") {
			return ae(409, "agent_disabled")
		}
		var site models.Storefront
		if err = tx.Where("id = ? AND user_id = ? AND is_published = TRUE", req.SiteID, ws).First(&site).Error; err != nil {
			return ae(404, "site_unavailable")
		}
		products := []models.Product{}
		q := tx.Where("user_id = ? AND storefront_id = ? AND is_active = TRUE AND stock <> 0", ws, site.ID)
		if !req.All {
			q = q.Where("id IN ?", req.ProductIDs)
		}
		if err = q.Order("id ASC").Limit(workflowBatchMax + 1).Find(&products).Error; err != nil {
			return err
		}
		if len(products) > workflowBatchMax {
			return ae(400, "workflow_too_many")
		}
		if !req.All {
			unique := map[uint]bool{}
			for _, id := range req.ProductIDs {
				unique[id] = true
			}
			if len(products) != len(unique) {
				return ae(400, "site_unavailable")
			}
		}
		for _, p := range products {
			created, err := workflowAdd(tx, ws, site.ID, p, agentActor(c), req.Creative, req.Generative)
			if err != nil {
				return err
			}
			if created {
				added++
			} else {
				existing++
			}
		}
		return nil
	})
	if err != nil {
		agentFail(c, err)
		return
	}
	h.wakeWorkflow()
	c.JSON(202, gin.H{"added": added, "existing": existing})
}

func (h *AgentHandler) WorkflowItemAction(c *gin.Context) {
	if !h.workflowWrite(c) {
		return
	}
	id, err := agentID(c)
	if err != nil {
		agentFail(c, err)
		return
	}
	var req struct {
		Action string `json:"action"`
	}
	if !agentBody(c, &req) {
		return
	}
	ws := agentWS(c)
	err = h.DB.Transaction(func(tx *gorm.DB) error {
		if _, err := agentLockedProfile(tx, ws); err != nil {
			return err
		}
		if !agentOwnerAllowed(tx, ws, false) {
			return ae(403, "agent_forbidden")
		}
		q := tx.Model(&models.AgentWorkflowItem{}).Where("id = ? AND workspace_id = ?", id, ws)
		var res *gorm.DB
		switch req.Action {
		case "cancel":
			res = q.Where("status IN ?", []string{"waiting", "blocked"}).Updates(map[string]any{"status": "cancelled", "error_code": ""})
		case "prioritize":
			res = q.Where("status = ?", "waiting").Update("priority", 1)
		case "normal":
			res = q.Where("status = ?", "waiting").Update("priority", 0)
		case "retry":
			res = q.Where("status IN ?", []string{"blocked", "cancelled"}).Updates(map[string]any{"status": "waiting", "error_code": ""})
		default:
			return ae(400, "invalid_input")
		}
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ae(409, "conflict")
		}
		return nil
	})
	if err != nil {
		agentFail(c, err)
		return
	}
	h.wakeWorkflow()
	c.JSON(200, gin.H{"ok": true})
}

// Call while holding the same workspace profile lock used by manual and legacy AutoDraft campaign creation.
func (h *AgentHandler) promoteWorkflow(ws uint) (bool, error) {
	progress, created := false, false
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		p, err := agentLockedProfile(tx, ws)
		if err != nil {
			return err
		}
		s, err := workflowSetting(tx, ws)
		if err != nil {
			return err
		}
		if !s.Enabled || !p.Enabled || !agentOwnerAllowed(tx, ws, false) || !agentFlag(tx, "PAGEPILOT_AGENT_ENABLED") {
			return nil
		}
		var item models.AgentWorkflowItem
		r := tx.Where("workspace_id = ? AND status = ?", ws, "waiting").Order("priority DESC, id ASC").Limit(1).Find(&item)
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected == 0 {
			return nil
		}
		update := func(status, code string, campaign uint) error {
			res := tx.Model(&item).Where("workspace_id = ? AND status = ?", ws, "waiting").Updates(map[string]any{"status": status, "error_code": code, "campaign_id": campaign})
			if res.Error == nil && res.RowsAffected == 1 {
				progress = true
			}
			return res.Error
		}
		site, product, err := agentProduct(tx, ws, item.SiteID, item.ProductID, true)
		if err != nil {
			var e agentError
			if errors.As(err, &e) && e.status == 404 {
				return update("blocked", "site_unavailable", 0)
			}
			return err
		}
		if !agentPublic(site, product) {
			return update("blocked", "site_unavailable", 0)
		}
		hash := agentFingerprint(product)
		var existing models.AgentCampaign
		existingQ := tx.Where("workspace_id = ? AND site_id = ? AND product_id = ? AND product_hash = ? AND status <> ?", ws, site.ID, product.ID, hash, "cancelled")
		if item.Creative {
			existingQ = existingQ.Where("creative_enabled = TRUE")
		}
		if item.Generative {
			existingQ = existingQ.Where("generative_enabled = TRUE")
		}
		r = existingQ.Order("id DESC").Limit(1).Find(&existing)
		if r.Error != nil {
			return r.Error
		}
		if existing.ID > 0 {
			return update("admitted", "", existing.ID)
		}
		var count int64
		if err = tx.Model(&models.AgentCampaign{}).Where("workspace_id = ? AND created_at >= ?", ws, time.Now().Add(-24*time.Hour)).Count(&count).Error; err != nil {
			return err
		}
		if cfg,e:=businessSetting(tx,ws);e!=nil{return e}else{if ok,e:=businessBudgetAllows(tx,ws,cfg);e!=nil{return e}else if !ok{return nil}}
        if count >= int64(agentDailyLimit(tx,ws)) {
			return nil
		}
		if item.Generative && !h.generativeAvailable() {
			return update("blocked", "generative_unavailable", 0)
		}
		campaign := models.AgentCampaign{WorkspaceID: ws, SiteID: site.ID, ProductID: product.ID, ProductName: product.Name, ProductHash: hash, RequestKey: fmt.Sprintf("workflow-intake-%d", item.ID), Goal: "sales", CreativeEnabled: item.Creative, GenerativeEnabled: item.Generative, BrandVoice: p.BrandVoice, Status: "queued", CreatedBy: item.CreatedBy}
		if err = tx.Create(&campaign).Error; err != nil {
			return err
		}
		if err = agentAudit(tx, ws, campaign.ID, item.CreatedBy, "workflow_created"); err != nil {
			return err
		}
		if err = update("admitted", "", campaign.ID); err != nil {
			return err
		}
		created = true
		return nil
	})
	if err == nil && created && h.wake != nil {
		h.wake.Wake()
	}
	return progress && err == nil, err
}

func (h *AgentHandler) runWorkflow() {
	var after uint
	for {
		if !agentFlag(h.DB, "PAGEPILOT_AGENT_ENABLED") {
			h.workflowWake.Sleep(idleSleep)
			continue
		}
		var ids []uint
		err := h.DB.Table("agent_workflow_items AS i").Joins("JOIN agent_workflow_settings AS s ON s.workspace_id = i.workspace_id AND s.enabled = TRUE").Joins("JOIN agent_profiles AS p ON p.workspace_id = i.workspace_id AND p.enabled = TRUE").Where("i.status = ? AND i.workspace_id > ?", "waiting", after).Group("i.workspace_id").Order("i.workspace_id").Limit(100).Pluck("i.workspace_id", &ids).Error
		if err != nil {
			h.workflowWake.Sleep(time.Minute)
			continue
		}
		progress := false
		for _, ws := range ids {
			for i := 0; i < 10; i++ {
				done, err := h.promoteWorkflow(ws)
				if err != nil || !done {
					break
				}
				progress = true
			}
		}
		if len(ids) == 100 {
			after = ids[len(ids)-1]
		} else {
			after = 0
		}
		if progress || len(ids) == 100 {
			h.workflowWake.Sleep(time.Second)
		} else {
			h.workflowWake.Sleep(idleSleep)
		}
	}
}

// Auto-enrollment is an opt-in replacement for the legacy best-effort hook only when enabled.
func (h *AgentHandler) workflowAutoEnroll(ws, site, product uint, actor int64) bool {
	if !h.workflowReady {
		return false
	}
	s, err := workflowSetting(h.DB, ws)
	if err != nil {
		log.Print("[agent-workflow] settings read failed")
		return false
	}
	if !s.Enabled || !s.AutoEnroll {
		return false
	}
	inserted := false
	err = h.DB.Transaction(func(tx *gorm.DB) error {
		profile, err := agentLockedProfile(tx, ws)
		if err != nil {
			return err
		}
		s, err := workflowSetting(tx, ws)
		if err != nil {
			return err
		}
		if !s.Enabled || !s.AutoEnroll || !profile.Enabled || !agentOwnerAllowed(tx, ws, false) || !agentFlag(tx, "PAGEPILOT_AGENT_ENABLED") {
			return nil
		}
		st, p, err := agentProduct(tx, ws, site, product, true)
		if err != nil {
			return err
		}
		if !agentPublic(st, p) {
			return nil
		}
		inserted, err = workflowAdd(tx, ws, site, p, actor, s.Creative, false)
		return err
	})
	if err != nil {
		log.Printf("[agent-workflow] auto enrollment failed: product %d", product)
	}
	if inserted && err == nil {
		h.wakeWorkflow()
	}
	return true
}

// Enroll existing eligible products when a previously unpublished site is published.
func (h *AgentHandler) workflowAutoSite(ws, siteID uint, actor int64) {
	if h == nil || !h.workflowReady || !agentFlag(h.DB, "PAGEPILOT_AGENT_ENABLED") {
		return
	}
	s, err := workflowSetting(h.DB, ws)
	if err != nil || !s.Enabled || !s.AutoEnroll {
		return
	}
	added := false
	err = h.DB.Transaction(func(tx *gorm.DB) error {
		p, err := agentLockedProfile(tx, ws)
		if err != nil {
			return err
		}
		s, err := workflowSetting(tx, ws)
		if err != nil {
			return err
		}
		if !p.Enabled || !s.Enabled || !s.AutoEnroll || !agentOwnerAllowed(tx, ws, false) || !agentFlag(tx, "PAGEPILOT_AGENT_ENABLED") {
			return nil
		}
		var site models.Storefront
		if err = tx.Where("id = ? AND user_id = ? AND is_published = TRUE", siteID, ws).First(&site).Error; err != nil {
			return err
		}
		var products []models.Product
		if err = tx.Where("storefront_id = ? AND user_id = ? AND is_active = TRUE AND stock <> 0", siteID, ws).Order("id ASC").Limit(workflowBatchMax + 1).Find(&products).Error; err != nil {
			return err
		}
		if len(products) > workflowBatchMax {
			return ae(400, "workflow_too_many")
		}
		for _, product := range products {
			inserted, err := workflowAdd(tx, ws, siteID, product, actor, s.Creative, false)
			if err != nil {
				return err
			}
			added = added || inserted
		}
		return nil
	})
	if err != nil {
		log.Printf("[agent-workflow] site enrollment failed: site %d", siteID)
	}
	if added && err == nil {
		h.wakeWorkflow()
	}
}

// Owner-only, read-only overview; never returns message bodies, credentials or personal customer details.
// The existing conversation-level endpoint revalidates fresh message, product facts and send permissions.
func (h *SalesAgentHandler) WorkflowSales(c *gin.Context) {
	ws := agentWS(c)
	if !h.ready {
		c.JSON(200, gin.H{"available": false, "auto_available": false, "send_available": false, "settings": []any{}, "drafts": []any{}, "counts": []any{}})
		return
	}
	settings := []models.SalesAgentPage{}
	if err := h.DB.Where("workspace_id = ?", ws).Find(&settings).Error; err != nil {
		agentFail(c, err)
		return
	}
	type row struct {
		ID             uint      `json:"id"`
		ConversationID uint      `json:"conversation_id"`
		PageID         string    `json:"page_id"`
		Status         string    `json:"status"`
		UpdatedAt      time.Time `json:"updated_at"`
	}
	rows := []row{}
	counts := []workflowCount{}
	q := h.DB.Model(&models.SalesAgentDraft{}).Where("workspace_id = ? AND created_at >= ?", ws, time.Now().Add(-24*time.Hour))
	if err := q.Session(&gorm.Session{}).Select("status, count(*) AS count").Group("status").Scan(&counts).Error; err != nil {
		agentFail(c, err)
		return
	}
	if err := q.Select("id, conversation_id, page_id, status, updated_at").Where("status IN ?", []string{"ready", "handoff", "failed", "queued", "generating", "uncertain"}).Order("updated_at DESC").Limit(50).Scan(&rows).Error; err != nil {
		agentFail(c, err)
		return
	}
	c.JSON(200, gin.H{"available": h.available(), "auto_available": h.Cfg != nil && strings.TrimSpace(h.Cfg.FacebookAppSecret) != "", "send_available": h.sendAvailable(), "settings": settings, "drafts": rows, "counts": counts})
}
