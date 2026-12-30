package handlers

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"fb-multipage-crm/internal/agents"
	"fb-multipage-crm/internal/middleware"
	"fb-multipage-crm/internal/models"
	"github.com/gin-gonic/gin"
)

// Real database, JWT and tenant policies. Workers are called deterministically: no live AI or Meta calls.
func TestAgentWorkflowQueue(t *testing.T) {
	e := newTenEnv(t)
	db := e.db
	if err := db.AutoMigrate(&models.AgentRuntimeSetting{}, &models.AgentProfile{}, &models.AgentCampaign{}, &models.AgentAudit{}, &models.AgentWorkflowSetting{}, &models.AgentWorkflowItem{}, &models.SalesAgentPage{}, &models.SalesAgentDraft{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("TRUNCATE agent_runtime_settings, agent_workflow_settings, agent_workflow_items, agent_campaigns, agent_profiles, agent_audits, sales_agent_pages, sales_agent_drafts RESTART IDENTITY").Error; err != nil {
		t.Fatal(err)
	}
	t.Setenv("PAGEPILOT_AGENT_ENABLED", "true")
	t.Setenv("PAGEPILOT_AGENT_PUBLISH_ENABLED", "false")
	t.Setenv("PAGEPILOT_AGENTS_EMERGENCY_STOP", "false")
	t.Setenv("PAGEPILOT_AGENT_AI_MEDIA_ENABLED", "false")
	_, admin := e.register("Admin", "workflow-admin@example.test")
	owner, tok := e.register("Owner", "workflow-owner@example.test")
	other, otherTok := e.register("Other", "workflow-other@example.test")
	ws := uint(owner)
	h := &AgentHandler{DB: db, Cfg: e.cfg, ready: true, wake: newWaker(), workflowReady: true, workflowWake: newWaker()}
	sales := &SalesAgentHandler{DB: db, Cfg: e.cfg, ready: true, wake: newWaker()}
	g := e.r.Group("/workflow-test", middleware.JWTAuth(e.cfg.JWTSecret), middleware.Tenancy(db, true), middleware.OwnerOnly(), middleware.RequireFeature(models.FeatureAgents), middleware.RequireFeature(models.FeatureSites), middleware.RequireFeature(models.FeatureAI))
	g.GET("", h.WorkflowStatus)
	g.PUT("", h.WorkflowSave)
	g.POST("/enqueue", h.WorkflowEnqueue)
	g.POST("/items/:id", h.WorkflowItemAction)
	g.PUT("/profile", h.SaveProfile)
	g.GET("/sales", middleware.RequireFeature(models.FeatureInbox), sales.WorkflowSales)
	call := func(token, method, suffix string, body any, want int, headers ...string) map[string]any {
		t.Helper()
		code, out := e.call(token, method, "/workflow-test"+suffix, body, headers...)
		if code != want {
			t.Fatalf("%s %s got %d, want %d: %v", method, suffix, code, want, out)
		}
		return out
	}
	call("", "GET", "", nil, 401)
	out := call(tok, "GET", "", nil, 200)
	if out["settings"].(map[string]any)["enabled"] != false {
		t.Fatal("workflow not opt-in")
	}
	cfg := gin.H{"enabled": true, "auto_enroll": true, "creative": true, "revision": 0}
	call(tok, "PUT", "", cfg, 409)
	call(tok, "PUT", "/profile", gin.H{"enabled": true, "brand_voice": "Friendly"}, 200)
	call(tok, "PUT", "", cfg, 200)
	call(tok, "PUT", "", cfg, 409)
	call(admin, "PUT", "", cfg, 403, "X-Workspace", fmt.Sprint(owner))
	site := models.Storefront{UserID: ws, SiteTitle: "Queue shop", Slug: "queue-shop", IsPublished: true}
	if err := db.Create(&site).Error; err != nil {
		t.Fatal(err)
	}
	foreign := models.Storefront{UserID: uint(other), SiteTitle: "Foreign", Slug: "foreign-shop", IsPublished: true}
	if err := db.Create(&foreign).Error; err != nil {
		t.Fatal(err)
	}
	makeProduct := func(name string) models.Product {
		p := models.Product{UserID: ws, StorefrontID: site.ID, Name: name, IsActive: true, Stock: 2}
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
		return p
	}
	for i := 0; i < 6; i++ {
		makeProduct(fmt.Sprintf("Product %d", i))
	}
	body := gin.H{"site_id": site.ID, "all": true, "creative": true}
	call(tok, "POST", "/enqueue", gin.H{"site_id": foreign.ID, "all": true}, 404)
	call(tok, "POST", "/enqueue", gin.H{"site_id": site.ID, "all": true, "generative": true, "creative": true}, 400)
	out = call(tok, "POST", "/enqueue", body, 202)
	if out["added"] != float64(6) {
		t.Fatal(out)
	}
	out = call(tok, "POST", "/enqueue", body, 202)
	if out["added"] != float64(0) || out["existing"] != float64(6) {
		t.Fatal("bulk duplicated", out)
	}
	var rows []models.AgentWorkflowItem
	if err := db.Where("workspace_id = ?", ws).Order("id").Find(&rows).Error; err != nil || len(rows) != 6 {
		t.Fatalf("intake rows %v %v", rows, err)
	}
	last := rows[5]
	call(otherTok, "POST", fmt.Sprintf("/items/%d", last.ID), gin.H{"action": "prioritize"}, 409)
	call(tok, "POST", fmt.Sprintf("/items/%d", last.ID), gin.H{"action": "prioritize"}, 200)
	if progress, err := h.promoteWorkflow(ws); err != nil || !progress {
		t.Fatalf("priority promotion %v %v", progress, err)
	}
	if err := db.First(&last, last.ID).Error; err != nil || last.CampaignID == 0 {
		t.Fatalf("priority not respected: %+v %v", last, err)
	}
	// Concurrent replicas must share the workspace quota and not duplicate admission.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := h.promoteWorkflow(ws); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	var campaigns int64
	db.Model(&models.AgentCampaign{}).Where("workspace_id = ?", ws).Count(&campaigns)
	if campaigns != int64(agents.DailyLimit) {
		t.Fatalf("quota: %d", campaigns)
	}
	var waiting int64
	db.Model(&models.AgentWorkflowItem{}).Where("workspace_id = ? AND status = ?", ws, "waiting").Count(&waiting)
	if waiting != 3 {
		t.Fatalf("missing backlog: %d", waiting)
	}
	// Hook queues even when quota has been exhausted.
	newp := makeProduct("Auto backlog")
	h.AutoDraft(ws, site.ID, newp.ID, owner)
	h.AutoDraft(ws, site.ID, newp.ID, owner)
	db.Model(&models.AgentWorkflowItem{}).Where("workspace_id = ? AND status = ?", ws, "waiting").Count(&waiting)
	if waiting != 4 {
		t.Fatalf("auto backlog %d", waiting)
	}
	if yes, err := h.promoteWorkflow(ws); err != nil || yes {
		t.Fatalf("quota bypass %v %v", yes, err)
	}
	// A restarted handler retains backlog and promotes when rolling 24h quota frees.
	fresh := &AgentHandler{DB: db, Cfg: e.cfg, ready: true, wake: newWaker(), workflowReady: true, workflowWake: newWaker()}
	db.Model(&models.AgentCampaign{}).Where("workspace_id = ?", ws).Update("created_at", time.Now().Add(-25*time.Hour))
	for i := 0; i < 3; i++ {
		if ok, err := fresh.promoteWorkflow(ws); err != nil || !ok {
			t.Fatalf("recovery %v %v", ok, err)
		}
	}
	db.Model(&models.AgentWorkflowItem{}).Where("workspace_id = ? AND status = ?", ws, "waiting").Count(&waiting)
	if waiting != 1 {
		t.Fatalf("recovered backlog %d", waiting)
	}
	var pending models.AgentWorkflowItem
	db.Where("workspace_id = ? AND status = ?", ws, "waiting").First(&pending)
	db.Model(&models.Product{}).Where("id = ?", pending.ProductID).Update("stock", 0)
	if ok, err := fresh.promoteWorkflow(ws); err != nil || !ok {
		t.Fatalf("block unavailable %v %v", ok, err)
	}
	db.First(&pending, pending.ID)
	if pending.Status != "blocked" {
		t.Fatal(pending.Status)
	}
	call(tok, "POST", fmt.Sprintf("/items/%d", pending.ID), gin.H{"action": "retry"}, 200)
	cfg["revision"] = 1
	cfg["enabled"] = false
	call(tok, "PUT", "", cfg, 200)
	if ok, err := fresh.promoteWorkflow(ws); err != nil || ok {
		t.Fatalf("pause failed %v %v", ok, err)
	}
	// Scope of aggregated status and sales drafts.
	out = call(tok, "GET", "", nil, 200)
	if len(out["items"].([]any)) != 7 {
		t.Fatal(out)
	}
	out = call(otherTok, "GET", "", nil, 200)
	if len(out["items"].([]any)) != 0 {
		t.Fatal("foreign queue", out)
	}
	sd := models.SalesAgentDraft{WorkspaceID: ws, ConversationID: 1, PageID: "test", TriggerMessageID: 1, Status: "ready", Reply: "private reply", NotBefore: time.Now()}
	if err := db.Create(&sd).Error; err != nil {
		t.Fatal(err)
	}
	out = call(tok, "GET", "/sales", nil, 200)
	drafts := out["drafts"].([]any)
	if len(drafts) != 1 {
		t.Fatal(out)
	}
	if _, ok := drafts[0].(map[string]any)["reply"]; ok {
		t.Fatal("private reply exposed by overview")
	}
	out = call(otherTok, "GET", "/sales", nil, 200)
	if len(out["drafts"].([]any)) != 0 {
		t.Fatal("foreign sales data")
	}
	// Publishing an eligible site with products entered before publication enrolls them once.
	cfg["revision"], cfg["enabled"] = 2, true
	call(tok, "PUT", "", cfg, 200)
	newSite := models.Storefront{UserID: ws, SiteTitle: "Newly published", Slug: "new-published", IsPublished: true}
	if err := db.Create(&newSite).Error; err != nil {
		t.Fatal(err)
	}
	storeProduct := models.Product{UserID: ws, StorefrontID: newSite.ID, Name: "Before publish", IsActive: true, Stock: 2}
	if err := db.Create(&storeProduct).Error; err != nil {
		t.Fatal(err)
	}
	h.workflowAutoSite(ws, newSite.ID, owner)
	h.workflowAutoSite(ws, newSite.ID, owner)
	var countSite int64
	db.Model(&models.AgentWorkflowItem{}).Where("workspace_id = ? AND site_id = ?", ws, newSite.ID).Count(&countSite)
	if countSite != 1 {
		t.Fatalf("publish replay count %d", countSite)
	}
	call(tok, "PUT", "/profile", gin.H{"enabled": false}, 200)
	db.First(&pending, pending.ID)
	if pending.Status != "cancelled" {
		t.Fatal("workspace stop kept waiting job")
	}
	if agentFlag(db, "PAGEPILOT_AGENT_PUBLISH_ENABLED") || !agentPostAllowed(db, models.ScheduledPost{}) {
		t.Fatal("live publishing or old scheduler changed")
	}
}
