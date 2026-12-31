package handlers

import (
	"fb-multipage-crm/internal/config"
	"fb-multipage-crm/internal/models"
	"github.com/gin-gonic/gin"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type followupTransport func(*http.Request) (*http.Response, error)

func (f followupTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestFollowup(t *testing.T) {
	db := openInboxTestDB(t)
	if err := db.AutoMigrate(&MarketingSubscription{}, &BroadcastCampaign{}, &BroadcastMessage{}); err != nil {
		t.Fatal(err)
	}
	db.Exec("TRUNCATE marketing_subscriptions,broadcast_campaigns,broadcast_messages")
	add := func(v any) {
		if e := db.Create(v).Error; e != nil {
			t.Fatal(e)
		}
	}
	add(&models.FacebookPage{PageID: "p", WorkspaceID: 1})
	now := time.Now()
	conv := models.Conversation{WorkspaceID: 1, PageID: "p", CustomerPSID: "ps", LeadStatus: "hesitant"}
	add(&conv)
	add(&models.Message{ConversationID: conv.ID, SenderType: "customer", FBMessageID: "first", SentAt: now.Add(-25 * time.Hour)})
	add(&models.Message{ConversationID: conv.ID, SenderType: "page", FBMessageID: "reply", SentAt: now})
	calls := 0
	h := BroadcastHandler{DB: db, Cfg: &config.Config{MetaAdAccountID: "123", MetaSystemUserToken: "fake"}, HTTPClient: &http.Client{Transport: followupTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		payload := `{"id":"123"}`
		if strings.HasSuffix(r.URL.Path, "/messages") {
			raw, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(raw), "subscription_token") || strings.Contains(string(raw), "HUMAN_AGENT") {
				t.Fatal(string(raw))
			}
			payload = `{"success":true,"marketing_message_tracking_id":"receipt"}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})}}
	create := func(ws int64, code int) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set("user_id", ws)
		c.Request = httptest.NewRequest("POST", "/followup", strings.NewReader(`{"page_id":"p","name":"Test","templates":["hello"],"max_recipients":10,"marketing_daily_budget":1000,"target_mode":"subscribers_followup"}`))
		h.CreateFollowup(c)
		if w.Code != code {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	create(2, 404)
	create(1, 400)
	for _, token := range []string{"a", "b"} {
		add(&MarketingSubscription{PageID: "p", RecipientPSID: "ps", Token: token, ConversationID: conv.ID})
	}
	create(1, 201)
	var msgs []BroadcastMessage
	db.Find(&msgs)
	if len(msgs) != 1 {
		t.Fatal(msgs)
	}
	m := msgs[0]
	var camp BroadcastCampaign
	db.First(&camp, m.CampaignID)
	check := func(want bool) {
		t.Helper()
		if h.eligibleFollowup(&camp, m, time.Now()) != want {
			t.Fatal("unexpected eligibility", want)
		}
	}
	check(true)
	db.Model(&conv).Update("lead_status", "closed")
	check(false)
	db.Model(&conv).Update("lead_status", "follow_up")
	db.Model(&MarketingSubscription{}).Where("token=?", m.SubscriptionToken).Update("status", "stopped")
	check(false)
	db.Model(&MarketingSubscription{}).Where("token=?", m.SubscriptionToken).Updates(map[string]any{"status": "active", "token_expires_at": now})
	check(false)
	db.Model(&MarketingSubscription{}).Where("token=?", m.SubscriptionToken).Update("token_expires_at", nil)
	fresh := models.Message{ConversationID: conv.ID, SenderType: "customer", SentAt: now, FBMessageID: "new"}
	add(&fresh)
	check(false)
	db.Delete(&fresh)
	check(true)
	h.processMarketingMessage(&camp, m)
	check(false)
	create(1, 400)
	if calls != 2 || db.Where("status='sent' AND fb_message_id='receipt'").First(&m).Error != nil {
		t.Fatal("unexpected deliveries", calls)
	}
}
