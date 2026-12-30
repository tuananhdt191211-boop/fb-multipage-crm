package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"fb-multipage-crm/internal/middleware"
	"fb-multipage-crm/internal/models"
	"github.com/gin-gonic/gin"
)

func TestBusinessOS(t *testing.T) {
	e := newTenEnv(t)
	db := e.db
	if err := db.AutoMigrate(&models.BusinessSetting{}, &models.BusinessPlan{}, &models.BusinessTask{}, &models.BusinessOrderDraft{}, &models.AgentProfile{}, &models.AgentCampaign{}, &models.AgentAudit{}, &models.AgentWorkflowSetting{}, &models.SalesAgentPage{}, &models.SalesAgentDraft{}, &models.AgentRuntimeSetting{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("TRUNCATE business_settings,business_plans,business_tasks,business_order_drafts,agent_profiles,agent_campaigns,agent_audits,agent_runtime_settings,sales_agent_pages,sales_agent_drafts,shop_orders,store_sessions RESTART IDENTITY").Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Exec("TRUNCATE business_settings,business_plans,business_tasks,business_order_drafts") })
	t.Setenv("PAGEPILOT_AGENT_ENABLED", "true")
	t.Setenv("PAGEPILOT_AGENT_PUBLISH_ENABLED", "false")
	t.Setenv("PAGEPILOT_AGENTS_EMERGENCY_STOP", "false")
	t.Setenv("PAGEPILOT_BUSINESS_TTS_MODEL", "")
	t.Setenv("PAGEPILOT_BUSINESS_TTS_VOICE", "")
	_, admin := e.register("Admin", "biz-admin@example.test")
	owner, tok := e.register("Owner", "biz-owner@example.test")
	other, foreignTok := e.register("Other", "biz-other@example.test")
	ws := uint(owner)
	e.cfg.FrontendURL = "https://example.test"
	var speech []byte
	var speechRequests int
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/audio/speech" {
			speechRequests++
			w.Header().Set("Content-Type", "audio/mpeg")
			w.Write(speech)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(gin.H{"choices": []any{gin.H{"message": gin.H{"content": `{"strategy":"Kế hoạch 7 ngày dựa trên dữ liệu: giới thiệu sản phẩm bán chạy, kiểm tra kết quả và thử lại."}`}}}})
	}))
	defer mock.Close()
	t.Setenv("AI_BASE_URL", mock.URL+"/v1")
	t.Setenv("AI_API_KEY", "mock")
	t.Setenv("AI_MODEL", "mock")
	a := &AgentHandler{DB: db, Cfg: e.cfg, AI: &AIHandler{DB: db, Cfg: e.cfg, HTTPClient: mock.Client()}, ready: true, wake: newWaker(), workflowWake: newWaker(), workflowReady: true}
	h := &BusinessHandler{Agent: a, DB: db, ready: true, wake: newWaker()}
	g := e.r.Group("/biz", middleware.JWTAuth(e.cfg.JWTSecret), middleware.Tenancy(db, true), middleware.OwnerOnly(), middleware.RequireFeature(models.FeatureAgents), middleware.RequireFeature(models.FeatureSites), middleware.RequireFeature(models.FeatureAI))
	g.GET("", h.Dashboard)
	g.PUT("", h.Save)
	g.GET("/site/:id", h.Snapshot)
	g.POST("/plans", h.CreatePlan)
	g.GET("/plans/:id", h.Detail)
	g.POST("/plans/:id/action", h.Action)
	g.POST("/plans/:id/publish", h.Publish)
	g.POST("/order-drafts", h.OrderDraft)
	g.POST("/order-drafts/:id/action", h.OrderAction)
	g.POST("/leads/:id/follow-up", h.LeadFollowUp)
	g.PUT("/profile", a.SaveProfile)
	g.POST("/legacy", a.Create)
	call := func(token, method, path string, body any, want int, headers ...string) map[string]any {
		t.Helper()
		status, out := e.call(token, method, "/biz"+path, body, headers...)
		if status != want {
			t.Fatalf("%s %s: %d want %d, %v", method, path, status, want, out)
		}
		return out
	}
	call("", "GET", "", nil, 401)
	call(tok, "GET", "", nil, 200)
	if agentDailyLimit(db, ws) != 3 {
		t.Fatal("legacy limit changed")
	}
	cfg := gin.H{"enabled": true, "knowledge": "Public shop policy", "audience": "Customers", "daily_limit": 4, "estimate_per_campaign": 100, "daily_budget": 300, "monthly_budget": 500, "revision": 0, "confirm_cost": true}
	call(tok, "PUT", "", cfg, 200)
	call(tok, "PUT", "", cfg, 409)
	call(admin, "PUT", "", cfg, 403, "X-Workspace", fmt.Sprint(owner))
	call(tok, "PUT", "/profile", gin.H{"enabled": true, "brand_voice": "friendly"}, 200)
	if agentDailyLimit(db, ws) != 4 || agentDailyLimit(db, uint(other)) != 3 {
		t.Fatal("cap isolation")
	}
	s := models.Storefront{UserID: ws, Slug: "biz-shop", SiteTitle: "Business", IsPublished: true}
	foreign := models.Storefront{UserID: uint(other), Slug: "other-biz", SiteTitle: "Other", IsPublished: true}
	for _, v := range []*models.Storefront{&s, &foreign} {
		if err := db.Create(v).Error; err != nil {
			t.Fatal(err)
		}
	}
	var products []models.Product
	for i := 0; i < 5; i++ {
		p := models.Product{UserID: ws, StorefrontID: s.ID, Name: fmt.Sprintf("Item %d", i), Price: 10000, Stock: i + 3, IsActive: true}
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
		products = append(products, p)
	}
	itemJSON, _ := json.Marshal([]ShopOrderItem{{ProductID: products[0].ID, Qty: 2, Price: 10000}})
	if err := db.Create(&ShopOrder{StorefrontID: s.ID, UserID: ws, Code: "TEST-BIZ-ORDER", AccessToken: "test", ItemsJSON: string(itemJSON), Total: 20000, PaymentStatus: "paid", Status: "completed"}).Error; err != nil {
		t.Fatal(err)
	}
	summary := call(tok, "GET", fmt.Sprintf("/site/%d", s.ID), nil, 200)
	if got := summary["products"].([]any)[0].(map[string]any)["id"]; got != float64(products[0].ID) {
		t.Fatalf("sales ranking %v", summary)
	}
	if summary["metrics"].(map[string]any)["paid_value"] != float64(20000) {
		t.Fatal(summary)
	}
	call(foreignTok, "GET", fmt.Sprintf("/site/%d", s.ID), nil, 404)
	body := gin.H{"site_id": s.ID, "goal": "sales", "brief": "Improve orders", "count": 5, "format": "9:16", "request_key": "biz-plan-first", "ai": true, "confirm_cost": true}
	out := call(tok, "POST", "/plans", body, 202)
	p := out["plan"].(map[string]any)
	id := uint(p["id"].(float64))
	path := fmt.Sprintf("/plans/%d", id)
	call(tok, "POST", "/plans", body, 202)
	body["brief"] = "changed"
	call(tok, "POST", "/plans", body, 409)
	body["brief"] = "Improve orders"
	call(foreignTok, "GET", path, nil, 404)
	call(tok, "POST", path+"/action", gin.H{"action": "approve", "revision": 1, "confirm_cost": true}, 409)
	if !h.planAI() {
		t.Fatal("AI not claimed")
	}
	out = call(tok, "GET", path, nil, 200)
	p = out["plan"].(map[string]any)
	if p["ai_status"] != "ready" || p["status"] != "review" {
		t.Fatal(p)
	}
	call(tok, "POST", path+"/action", gin.H{"action": "approve", "revision": p["revision"], "confirm_cost": true}, 200)
	var wg sync.WaitGroup
	errs := make(chan error, 7)
	for i := 0; i < 7; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := h.promote(ws); errs <- err }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var n int64
	db.Model(&models.AgentCampaign{}).Where("workspace_id=?", ws).Count(&n)
	if n != 3 {
		t.Fatalf("budget quota got %d", n)
	}
	var waiting int64
	db.Model(&models.BusinessTask{}).Where("plan_id=? AND status='waiting'", id).Count(&waiting)
	if waiting != 2 {
		t.Fatalf("waiting %d", waiting)
	}
	// Both old manual and new plan obey the shared cost estimate cap.
	call(tok, "POST", "/legacy", gin.H{"site_id": s.ID, "product_id": products[4].ID, "goal": "sales", "request_key": "legacy-business"}, 429)
	// Release rolling 24h but not monthly estimate, and change one product: stale product is blocked.
	db.Model(&models.AgentCampaign{}).Where("workspace_id=?", ws).Update("created_at", time.Now().Add(-25*time.Hour))
	var task models.BusinessTask
	if err := db.Where("plan_id=? AND status='waiting'", id).Order("id").First(&task).Error; err != nil {
		t.Fatal(err)
	}
	db.Model(&models.Product{}).Where("id=?", task.ProductID).Update("name", "Changed product")
	if ok, err := h.promote(ws); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if ok, err := h.promote(ws); !ok || err != nil {
		t.Fatal(ok, err)
	}
	out = call(tok, "GET", path, nil, 200)
	if out["plan"].(map[string]any)["status"] != "complete" {
		t.Fatal(out)
	}
	body["request_key"] = "repeat-product-plan"
	body["ai"] = false
	body["count"] = 1
	body["product_ids"] = []uint{products[0].ID}
	out = call(tok, "POST", "/plans", body, 202)
	p = out["plan"].(map[string]any)
	path = fmt.Sprintf("/plans/%v", p["id"])
	call(tok, "POST", path+"/action", gin.H{"action": "approve", "revision": p["revision"], "confirm_cost": true}, 200)
	if ok, err := h.promote(ws); !ok || err != nil {
		t.Fatal(ok, err)
	}
	db.Model(&models.AgentCampaign{}).Where("workspace_id=? AND product_id=?", ws, products[0].ID).Count(&n)
	if n != 2 {
		t.Fatalf("repeat campaign count %d", n)
	}
	// Safe sales opportunity: draft, stale price protection, current product URL, no real order.
	page := models.FacebookPage{WorkspaceID: ws, PageID: "biz-fb", Name: "Demo page", IsConnected: true}
	conv := models.Conversation{WorkspaceID: ws, PageID: page.PageID, ThreadID: "biz-thread", CustomerPSID: "demo", CustomerName: "Demo"}
	if err := db.Create(&page).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&conv).Error; err != nil {
		t.Fatal(err)
	}
	msg := models.Message{ConversationID: conv.ID, FBMessageID: "biz-msg", SenderType: "customer", Content: "Buy", SentAt: time.Now()}
	db.Create(&msg)
	sp := models.SalesAgentPage{WorkspaceID: ws, PageID: page.PageID, SiteID: s.ID, Enabled: true}
	if err := db.Create(&sp).Error; err != nil {
		t.Fatal(err)
	}
	sd := models.SalesAgentDraft{WorkspaceID: ws, ConversationID: conv.ID, TriggerMessageID: msg.ID, PageID: page.PageID, SiteID: s.ID, ProductID: products[0].ID, Intent: "buy", Status: "ready"}
	if err := db.Create(&sd).Error; err != nil {
		t.Fatal(err)
	}
	call(foreignTok, "POST", "/order-drafts", gin.H{"sales_draft_id": sd.ID, "quantity": 1}, 409)
	call(foreignTok, "PUT", "", cfg, 200)
	call(foreignTok, "POST", "/order-drafts", gin.H{"sales_draft_id": sd.ID, "quantity": 1}, 404)
	call(tok, "POST", "/order-drafts", gin.H{"sales_draft_id": sd.ID, "quantity": 100}, 409)
	out = call(tok, "POST", "/order-drafts", gin.H{"sales_draft_id": sd.ID, "quantity": 1}, 201)
	d := out["draft"].(map[string]any)
	dp := fmt.Sprintf("/order-drafts/%v/action", d["id"])
	call(tok, "POST", "/order-drafts", gin.H{"sales_draft_id": sd.ID, "quantity": 1}, 409)
	db.Model(&models.Product{}).Where("id=?", products[0].ID).Update("price", 11000)
	call(tok, "POST", dp, gin.H{"action": "approve", "revision": 1}, 409)
	db.Model(&models.Product{}).Where("id=?", products[0].ID).Update("price", 10000)
	out = call(tok, "POST", dp, gin.H{"action": "approve", "revision": 1}, 200)
	if out["product_url"] == "" {
		t.Fatal(out)
	}
	call(tok, "POST", dp, gin.H{"action": "approve", "revision": 1}, 409)
	call(tok, "POST", fmt.Sprintf("/leads/%d/follow-up", conv.ID), gin.H{"at": time.Now().Add(time.Hour)}, 200)
	db.Model(&ShopOrder{}).Where("user_id=?", ws).Count(&n)
	if n != 1 {
		t.Fatal("unexpected real order")
	}
	db.Model(&models.ScheduledPost{}).Where("workspace_id=?", ws).Count(&n)
	if n != 0 {
		t.Fatal("unexpected scheduled post")
	}

	// Exercise the optional speech transport against the local mock, not a paid provider.
	if _, err := exec.LookPath("ffmpeg"); err == nil {
		dir := t.TempDir()
		silent := filepath.Join(dir, "fixture.mp3")
		if b, e := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "anullsrc=r=24000:cl=mono", "-t", "2", "-y", silent).CombinedOutput(); e != nil {
			t.Fatalf("audio fixture %s %v", b, e)
		}
		speech, err = os.ReadFile(silent)
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("PAGEPILOT_BUSINESS_TTS_MODEL", "mock-speech")
		t.Setenv("PAGEPILOT_BUSINESS_TTS_VOICE", "mock-voice")
		var voiceTask models.BusinessTask
		if err = db.Where("plan_id=? AND status='admitted'", id).Order("id").First(&voiceTask).Error; err != nil {
			t.Fatal(err)
		}
		var job models.AgentCampaign
		if err = db.First(&job, voiceTask.CampaignID).Error; err != nil {
			t.Fatal(err)
		}
		if err = db.Model(&job).Update("status", "generating").Error; err != nil {
			t.Fatal(err)
		}
		job.Status = "generating"
		img := image.NewRGBA(image.Rect(0, 0, 210, 170))
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		video, script, err := renderBusinessVideo(ctx, []image.Image{img}, dir, "9:16", "Áo khoác")
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		voiced, err := a.businessVoice(ctx, job, voiceTask, script, video, dir)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		if voiced == "" {
			t.Fatal("no voiced output")
		}
		if _, err = a.businessVoice(ctx, job, voiceTask, script, video, dir); err == nil {
			t.Fatal("repeated paid request not fenced")
		}
		cancel()
		if speechRequests != 1 {
			t.Fatalf("speech requests %d", speechRequests)
		}
	}
	// Batch approval tests use future schedule only and no running scheduler.
	var tasks []models.BusinessTask
	if err := db.Where("plan_id=? AND status='admitted'", id).Order("id").Limit(2).Find(&tasks).Error; err != nil || len(tasks) != 2 {
		t.Fatal(err, tasks)
	}
	for _, task := range tasks {
		if err := db.Model(&models.AgentCampaign{}).Where("id=?", task.CampaignID).Updates(map[string]any{"status": "ready", "revision": 1, "draft_json": `{"description":"Item","seo_title":"Title","seo_description":"Description","posts":["A post"],"faq":[{"question":"Where","answer":"Website"}],"video_script":"Script"}`}).Error; err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PAGEPILOT_AGENT_PUBLISH_ENABLED", "true")
	publishPath := fmt.Sprintf("/plans/%d/publish", id)
	req := gin.H{"confirm": true, "page_ids": []string{page.PageID}, "start_at": time.Now().Add(3 * time.Hour).Format(time.RFC3339), "gap_minutes": 60, "campaigns": []gin.H{{"id": tasks[0].CampaignID, "revision": 1}, {"id": tasks[1].CampaignID, "revision": 2}}}
	call(tok, "POST", publishPath, req, 409)
	db.Model(&models.ScheduledPost{}).Where("workspace_id=?", ws).Count(&n)
	if n != 0 {
		t.Fatal("batch not atomic")
	}
	req["campaigns"] = []gin.H{{"id": tasks[0].CampaignID, "revision": 1}, {"id": tasks[1].CampaignID, "revision": 1}}
	call(tok, "POST", publishPath, req, 200)
	call(tok, "POST", publishPath, req, 409)
	db.Model(&models.ScheduledPost{}).Where("workspace_id=?", ws).Count(&n)
	if n != 2 {
		t.Fatalf("scheduled %d", n)
	}

}
func TestBusinessVideoFormats(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not installed")
	}
	img := image.NewRGBA(image.Rect(0, 0, 220, 170))
	img.Set(20, 20, color.White)
	for _, format := range []string{"9:16", "1:1", "16:9"} {
		t.Run(format, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			defer cancel()
			file, script, err := renderBusinessVideo(ctx, []image.Image{img}, t.TempDir(), format, "Áo khoác mùa đông")
			if err != nil || script == "" {
				t.Fatal(err)
			}
			w, h := businessDimensions(format)
			out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=width,height", "-of", "csv=p=0", file).Output()
			if err != nil || string(out) != fmt.Sprintf("%d,%d\n", w, h) {
				t.Fatalf("%s %v", out, err)
			}
		})
	}
}
