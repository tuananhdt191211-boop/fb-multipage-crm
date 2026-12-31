package handlers

import (
	"fb-multipage-crm/internal/models"
	"github.com/gin-gonic/gin"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBroadcastDeliveryReceipt(t *testing.T) {
	for _, tc := range []struct {
		body, tag           string
		status, code, calls int
	}{
		{`{"message_id":"ok"}`, "", 200, 0, 1},
		{`{}`, "", 200, -1, 1},
		{"bad", "", 503, 503, 1},
		{`{"error":{"code":190}}`, "", 400, 190, 1},
		{`{"error":{"code":10,"message":"outside allowed window"}}`, "HUMAN_AGENT", 400, 10, 1},
		{`{"error":{"code":10,"message":"Permission denied"}}`, "POST_PURCHASE_UPDATE", 400, 10, 1},
		{`{"error":{"code":10,"message":"outside allowed window"}}`, "POST_PURCHASE_UPDATE", 400, 0, 2},
	} {
		calls := 0
		h := BroadcastHandler{HTTPClient: &http.Client{Transport: followupTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer secret" {
				t.Fatal("token transport")
			}
			body, status := tc.body, tc.status
			if calls == 2 {
				raw, _ := io.ReadAll(r.Body)
				if !strings.Contains(string(raw), "POST_PURCHASE_UPDATE") {
					t.Fatal("unexpected tag")
				}
				body, status = `{"message_id":"ok"}`, 200
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}}
		id, code, msg := h.sendDirectMessage("page", "secret", "customer", "hello", tc.tag)
		if code != tc.code || calls != tc.calls || (code == 0) != (id == "ok" && msg == "") || code != 0 && msg == "" {
			t.Fatalf("%+v got %d %d %q", tc, code, calls, msg)
		}
	}
}

func TestBroadcastFailureSummary(t *testing.T) {
	db := openInboxTestDB(t)
	if err := db.AutoMigrate(&BroadcastCampaign{}, &BroadcastMessage{}); err != nil {
		t.Fatal(err)
	}
	db.Exec("TRUNCATE broadcast_campaigns,broadcast_messages")
	add := func(v any) {
		if e := db.Create(v).Error; e != nil {
			t.Fatal(e)
		}
	}
	for i, page := range []string{"mine", "other"} {
		add(&models.FacebookPage{PageID: page, WorkspaceID: uint(i + 1)})
		camp := BroadcastCampaign{PageID: page, FailedCount: 4, TotalRecipients: 15}
		add(&camp)
		for _, reason := range []string{"outside allowed window", "outside allowed window secret", "outside allowed window 3", "outside allowed window 4"} {
			add(&BroadcastMessage{CampaignID: camp.ID, PageID: page, Status: "failed", ErrorCode: 10, ErrorMessage: reason})
		}
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Set("user_id", int64(1))
	h := BroadcastHandler{DB: db}
	h.ListCampaigns(c)
	result := w.Body.String()
	if w.Code != 200 || strings.Contains(result, "other") || strings.Contains(result, "secret") || !strings.Contains(result, `"reason":"window","count":4`) {
		t.Fatal(result)
	}
}
