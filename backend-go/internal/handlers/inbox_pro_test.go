package handlers

import (
	"encoding/json"
	"fb-multipage-crm/internal/config"
	"fb-multipage-crm/internal/models"
	"fmt"
	"github.com/gin-gonic/gin"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBroadcastPro(t *testing.T) {
	db := openInboxTestDB(t)
	if e := db.AutoMigrate(&MarketingSubscription{}, &BroadcastCampaign{}, &BroadcastMessage{}); e != nil {
		t.Fatal(e)
	}
	db.Exec("TRUNCATE marketing_subscriptions,broadcast_campaigns,broadcast_messages")
	add := func(v any) {
		if e := db.Create(v).Error; e != nil {
			t.Fatal(e)
		}
	}
	add(&models.FacebookPage{WorkspaceID: 1, PageID: "page", Name: "Shop"})
	now := time.Now()
	for i, age := range []int{1, 30, 30, 4, 2, 30} {
		key := fmt.Sprint(i + 1)
		c := models.Conversation{WorkspaceID: 1, CustomerPSID: "private" + key, ThreadID: key, PageID: "page", CustomerName: "Lan", LeadStatus: "follow_up", LastMessageTime: now}
		if i == 3 {
			c.LeadStatus = "closed"
		}
		add(&c)
		add(&models.Message{ConversationID: c.ID, FBMessageID: key, SenderType: "customer", SentAt: now.Add(-time.Duration(age) * time.Hour)})
		if i == 1 || i == 5 {
			add(&MarketingSubscription{PageID: "page", RecipientPSID: c.CustomerPSID, ConversationID: c.ID, Token: "secret" + key})
		}
	}
	h := BroadcastHandler{DB: db, Cfg: &config.Config{MetaSystemUserToken: "fake", MetaAdAccountID: "123"}}
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Set("user_id", int64(1))
	ctx.Request = httptest.NewRequest("GET", "/pro?page_id=page", nil)
	h.ProAudience(ctx)
	if w.Code != 200 || strings.Contains(w.Body.String(), "secret") || strings.Contains(w.Body.String(), "private") {
		t.Fatal(w.Code, w.Body.String())
	}
	rows, err := proContacts(db, 1, "page", now)
	if err != nil || len(rows) != 6 {
		t.Fatal(err, rows)
	}
	for _, r := range rows {
		if r.PSID == "" || r.Reason != []string{"", "reply", "paid", "expired", "closed", "reply", "paid"}[r.ID] {
			t.Fatal(r)
		}
	}
	submit := func(ws int64, ids []int, mode string, code int) {
		t.Helper()
		b, _ := json.Marshal(gin.H{"mode": mode, "ids": ids, "text": "Chào {{full_name}} · {{page}}", "title": "Shop", "page_id": "page", "name": "Demo", "budget": 100})
		w := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(w)
		ctx.Set("user_id", ws)
		ctx.Request = httptest.NewRequest("POST", "/pro", strings.NewReader(string(b)))
		h.ProCreate(ctx)
		if w.Code != code {
			t.Fatalf("got %d expected %d %s", w.Code, code, w.Body.String())
		}
	}
	submit(2, []int{1}, "reply", 403)
	submit(1, nil, "reply", 400)
	submit(1, []int{1, 2}, "reply", 409)
	submit(1, []int{1, 1}, "reply", 409)
	submit(1, []int{4}, "reply", 409)
	submit(1, []int{3}, "paid", 409)
	submit(1, []int{1}, "reply", 201)
	submit(1, []int{1}, "reply", 409)
	submit(1, []int{2}, "paid", 201)
	var msgs []BroadcastMessage
	db.Order("id").Find(&msgs)
	if len(msgs) != 2 || msgs[0].RecipientPSID != "private1" || msgs[0].RenderedText != "Chào Lan · Shop" || msgs[1].SubscriptionToken != "secret2" {
		t.Fatal("incorrect selection")
	}
	var camp BroadcastCampaign
	db.First(&camp, msgs[0].CampaignID)
	if !proReplyOK(db, camp, msgs[0], now) || proReplyOK(db, camp, msgs[0], now.Add(25*time.Hour)) {
		t.Fatal("window check")
	}
}
