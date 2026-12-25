package handlers

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"fb-multipage-crm/internal/middleware"
	"fb-multipage-crm/internal/models"

	"github.com/xuri/excelize/v2"
)

// Xuất khách trong Hộp thư: chỉ dữ liệu của mình; nhân viên bị giới hạn chỉ xuất được khách được giao
func TestExportConversationsScope(t *testing.T) {
	e := newCRMEnv(t)
	h := &InboxHandler{DB: e.db, Cfg: e.cfg, HTTPClient: &http.Client{}}
	g := e.r.Group("/api/v1/inbox", middleware.JWTAuth(e.cfg.JWTSecret), middleware.Tenancy(e.db, true), middleware.RequireFeature(models.FeatureInbox))
	g.GET("/conversations/export", h.ExportConversations)
	aID, aTok := e.register("Chủ A", "a@xl.vn")
	bID, _ := e.register("Chủ B", "b@xl.vn")
	sID, sTok := e.addStaff(aTok, "Nhân viên 1", "s@xl.vn", []string{"inbox"})
	c1 := e.addConversation(aID, "PA", "u1")
	e.addConversation(aID, "PA", "u2")
	e.addConversation(bID, "PB", "ub")
	e.call(aTok, "PUT", fmt.Sprintf("/api/v1/inbox/conversations/%d/assign", c1), map[string]any{"user_id": sID})
	e.db.Exec("UPDATE conversations SET lead_status = 'closed', customer_phone = '0912345678' WHERE id = ?", c1)
	_, out := e.call(aTok, "POST", "/api/v1/inbox/tags", map[string]any{"name": "VIP"})
	e.db.Exec("INSERT INTO conversation_tags (conversation_id, tag_id) SELECT ?, id FROM inbox_tags LIMIT 1", c1)

	get := func(tok string) [][]string {
		req := httptest.NewRequest("GET", "/api/v1/inbox/conversations/export", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		e.r.ServeHTTP(w, req)
		f, err := excelize.OpenReader(bytes.NewReader(w.Body.Bytes()))
		if err != nil {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		rows, _ := f.GetRows("Khách hàng")
		return rows
	}
	if rows := get(aTok); len(rows) != 3 {
		t.Fatalf("chủ phải thấy đúng 2 khách của mình: %q (%v)", rows, out)
	}
	if code, out := e.call(aTok, "PUT", "/api/v1/inbox/settings", map[string]any{"staff_only_assigned": true}); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	rows := get(sTok)
	if len(rows) != 2 || rows[1][1] != "0912345678" || rows[1][3] != "Chốt đơn" || rows[1][4] != "VIP" || rows[1][7] != "Nhân viên 1" {
		t.Fatalf("nhân viên chỉ được xuất khách được giao: %q", rows)
	}
}
