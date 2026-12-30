package handlers

import (
	"testing"

	"fb-multipage-crm/internal/middleware"
	"fb-multipage-crm/internal/models"

	"github.com/gin-gonic/gin"
)

// Real PostgreSQL + real JWT/tenancy. No model/Meta requests.
func TestAgentRuntimeSwitchboard(t *testing.T) {
	e := newTenEnv(t)
	db := e.db
	for _, key := range []string{"PAGEPILOT_AGENT_ENABLED", "PAGEPILOT_AGENT_PUBLISH_ENABLED", "PAGEPILOT_SALES_AGENT_ENABLED", "PAGEPILOT_SALES_AGENT_SEND_ENABLED", "PAGEPILOT_AGENTS_EMERGENCY_STOP"} {
		t.Setenv(key, "false")
	}
	h := NewAgentRuntimeHandler(db)
	if !h.ready {
		t.Fatal("runtime migration failed")
	}
	if err := db.Where("id = ?", agentRuntimeID).Delete(&models.AgentRuntimeSetting{}).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Where("id = ?", agentRuntimeID).Delete(&models.AgentRuntimeSetting{}) })
	h.Product = &AgentHandler{DB: db, ready: true, wake: newWaker()}
	h.Sales = &SalesAgentHandler{DB: db, ready: true, wake: newWaker()}
	_, admin := e.register("Admin", "runtime-admin@example.test")
	_, owner := e.register("Owner", "runtime-owner@example.test")
	g := e.r.Group("/runtime-test", middleware.JWTAuth(e.cfg.JWTSecret), middleware.Tenancy(db, false), middleware.AdminOnly())
	g.GET("", h.Get)
	g.PUT("", h.Save)
	call := func(tok, method string, body any, want int, headers ...string) map[string]any {
		t.Helper()
		code, out := e.call(tok, method, "/runtime-test", body, headers...)
		if code != want {
			t.Fatalf("%s got %d want %d: %v", method, code, want, out)
		}
		return out
	}
	call("", "GET", nil, 401)
	call(owner, "GET", nil, 403)
	call(owner, "PUT", gin.H{"product_enabled": true}, 403)
	call(admin, "GET", nil, 403, "X-Workspace", "2")
	out := call(admin, "GET", nil, 200)
	if s := out["settings"].(map[string]any); s["product_enabled"] != false || s["revision"] != float64(0) {
		t.Fatal("default settings not disabled", s)
	}
	// Existing Render settings are still initial defaults.
	t.Setenv("PAGEPILOT_AGENT_ENABLED", "true")
	if !agentFlag(db, "PAGEPILOT_AGENT_ENABLED") {
		t.Fatal("legacy environment flag lost")
	}
	t.Setenv("PAGEPILOT_AGENT_ENABLED", "false")
	base := gin.H{"revision": 0, "product_enabled": true, "publish_enabled": false, "sales_enabled": true, "send_enabled": false}
	call(admin, "PUT", base, 200)
	if !agentFlag(db, "PAGEPILOT_AGENT_ENABLED") || !h.Sales.available() || h.Sales.sendAvailable() || agentFlag(db, "PAGEPILOT_AGENT_PUBLISH_ENABLED") {
		t.Fatal("draft toggle did not take effect or enabled real send")
	}
	if len(h.Product.wake.ch) != 1 || len(h.Sales.wake.ch) != 1 {
		t.Fatal("workers were not immediately woken")
	}
	call(admin, "PUT", base, 409) // stale tab
	base["revision"] = 1
	base["product_enabled"] = false
	base["publish_enabled"] = true
	call(admin, "PUT", base, 400) // parent off
	base["product_enabled"] = true
	base["send_enabled"] = true
	call(admin, "PUT", base, 400) // real posting/sending requires explicit confirmation
	base["confirm_live"] = true
	call(admin, "PUT", base, 200)
	if !agentFlag(db, "PAGEPILOT_AGENT_PUBLISH_ENABLED") || !h.Sales.sendAvailable() {
		t.Fatal("confirmed live switch ignored")
	}
	// A fresh handler sees persisted settings without a restart or env change.
	fresh := &SalesAgentHandler{DB: db, ready: true}
	if !fresh.sendAvailable() {
		t.Fatal("saved settings not visible in a fresh handler")
	}
	t.Setenv("PAGEPILOT_AGENTS_EMERGENCY_STOP", "true")
	if agentFlag(db, "PAGEPILOT_AGENT_ENABLED") || fresh.sendAvailable() {
		t.Fatal("emergency stop must override database")
	}
	base["revision"] = 2
	call(admin, "PUT", base, 409)
	t.Setenv("PAGEPILOT_AGENTS_EMERGENCY_STOP", "false")
	base["product_enabled"], base["publish_enabled"], base["sales_enabled"], base["send_enabled"] = false, false, false, false
	call(admin, "PUT", base, 200)
	t.Setenv("PAGEPILOT_AGENT_ENABLED", "true")
	t.Setenv("PAGEPILOT_SALES_AGENT_ENABLED", "true")
	if agentFlag(db, "PAGEPILOT_AGENT_ENABLED") || h.Sales.available() {
		t.Fatal("explicit UI disable must override old env defaults")
	}
	if !agentPostAllowed(db, models.ScheduledPost{}) {
		t.Fatal("old scheduler was affected by Agent switch")
	}
	if agentFlag(nil, "PAGEPILOT_AGENT_ENABLED") {
		t.Fatal("database unavailable must fail closed")
	}
}
