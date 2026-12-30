package handlers

import (
	"crypto/sha256"
 "encoding/hex"
 "encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"fb-multipage-crm/internal/agents"
	"fb-multipage-crm/internal/config"
	"fb-multipage-crm/internal/inboxrev"
	"fb-multipage-crm/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type SalesAgentHandler struct {
	DB *gorm.DB
	Cfg *config.Config
	Model *AgentHandler // tái sử dụng adapter AI có giới hạn, độc lập cờ Product Launch
	Inbox *InboxHandler
	HTTPClient *http.Client
	ready bool
	wake *waker
}

func NewSalesAgentHandler(db *gorm.DB,cfg *config.Config,model *AgentHandler,inbox *InboxHandler) *SalesAgentHandler {
	h:=&SalesAgentHandler{DB:db,Cfg:cfg,Model:model,Inbox:inbox,HTTPClient:&http.Client{Timeout:20*time.Second},wake:newWaker()}
	if err:=db.AutoMigrate(&models.SalesAgentPage{},&models.SalesAgentDraft{},&models.SalesInbound{},&models.SalesAgentAudit{});err!=nil {
		log.Print("[sales-agent] migration failed; disabled")
		return h
	}
	h.ready=true
	if h.available() { go h.runSalesWorker() }
	return h
}

func (h *SalesAgentHandler) available() bool {return h!=nil && h.ready && agentFlag("PAGEPILOT_SALES_AGENT_ENABLED")}
func (h *SalesAgentHandler) sendAvailable() bool {return h.available() && agentFlag("PAGEPILOT_SALES_AGENT_SEND_ENABLED")}
func (h *SalesAgentHandler) acceptsWebhook(header string,body []byte) bool {
	return h.available() && h.Cfg!=nil && len(body)<=4*1024*1024 && agents.VerifySalesWebhook(h.Cfg.FacebookAppSecret,header,body)
}
func salesAudit(tx *gorm.DB,ws,conv,draft uint,actor int64,action string) error {
	return tx.Create(&models.SalesAgentAudit{WorkspaceID:ws,ConversationID:conv,DraftID:draft,ActorID:actor,Action:action}).Error
}
func salesHasFeatures(u models.User) bool {
	if u.Features==nil || u.SystemRole==models.RoleAdmin {return true}
	for _,f:=range []string{models.FeatureAgents,models.FeatureInbox,models.FeatureAI,models.FeatureSites} {
		found:=false
		for _,got:=range u.Features {if got==f {found=true;break}}
		if !found {return false}
	}
	return true
}

func salesOwner(db *gorm.DB,ws uint) bool {
	var u models.User
	return ws!=0 && db.Where("id = ? AND is_active = TRUE",ws).First(&u).Error==nil &&
		(u.SystemRole==models.RoleAdmin || u.SystemRole==models.RoleCustomer) && salesHasFeatures(u)
}

// Kiểm tra live thay vì tin cache tenancy, kể cả staff bị đổi giao khách / quyền sau khi tạo nháp.
func salesActorAllowed(db *gorm.DB,ws uint,actor int64,conv models.Conversation) bool {
	if !salesOwner(db,ws) {return false}
	if actor==0 {return true} // chỉ worker webhook, không truyền từ HTTP
	var u models.User
	if db.Where("id = ? AND is_active = TRUE",actor).First(&u).Error!=nil || !salesHasFeatures(u) {return false}
	if u.ID==int64(ws) {return u.SystemRole==models.RoleCustomer || u.SystemRole==models.RoleAdmin}
	if u.SystemRole!=models.RoleStaff || u.OwnerID==nil || *u.OwnerID!=int64(ws) {return false}
	var settings InboxSettings
	err:=db.Where("workspace_id = ?",ws).First(&settings).Error
	if err!=nil && !errors.Is(err,gorm.ErrRecordNotFound) {return false}
	return !settings.StaffOnlyAssigned || (conv.AssignedUserID!=nil && int64(*conv.AssignedUserID)==actor)
}

func salesPage(db *gorm.DB,ws uint,pageID string) (models.FacebookPage,error) {
	var p models.FacebookPage
	if db.Where("workspace_id = ? AND page_id = ? AND is_connected = TRUE",ws,pageID).First(&p).Error!=nil {
		return p,ae(404,"sales_page_unavailable")
	}
	return p,nil
}
// Chỉ khóa nút gửi mới nếu luồng tự trả lời cũ đang bật. Không sửa/xóa bất kỳ cài đặt AI cũ nào.
func salesLegacyActive(db *gorm.DB,pageID string) bool {
 var old models.PageAISetting
 err:=db.Where("page_id = ?",pageID).First(&old).Error
 if errors.Is(err,gorm.ErrRecordNotFound) {return false}
 if err!=nil || old.AutoReply {return true}
 if strings.TrimSpace(old.QuickReplies)=="" {return false}
 var templates []quickReplyTemplate
 if json.Unmarshal([]byte(old.QuickReplies),&templates)!=nil {return true}
 for _,t:=range templates {if t.AutoTrigger && strings.TrimSpace(t.Content)!="" && strings.TrimSpace(t.Keywords)!="" {return true}}
 return false
}
func salesSite(db *gorm.DB,ws,id uint) (models.Storefront,error) {
	var s models.Storefront
	if id==0 || db.Where("id = ? AND user_id = ? AND is_published = TRUE",id,ws).First(&s).Error!=nil {
		return s,ae(409,"sales_site_unavailable")
	}
	return s,nil
}

func salesProfile(db *gorm.DB,ws uint,pageID string,lock bool) (models.SalesAgentPage,error) {
	p:=models.SalesAgentPage{WorkspaceID:ws,PageID:pageID}
	q:=db.Where("workspace_id = ? AND page_id = ?",ws,pageID)
	if lock {q=q.Clauses(clause.Locking{Strength:"UPDATE"})}
	err:=q.First(&p).Error
	return p,err
}

func salesLatest(db *gorm.DB,conv uint) (models.Message,error) {
	var m models.Message
	err:=db.Where("conversation_id = ?",conv).Order("sent_at DESC, id DESC").First(&m).Error
	return m,err
}
func salesTriggerEligible(m models.Message,now time.Time) bool {
	// Không sinh nháp trên echo, ảnh chỉ có placeholder, tin quá cũ hoặc thiếu nội dung.
	return m.ID!=0 && m.SenderType=="customer" && m.AttachmentType=="" &&
		strings.TrimSpace(m.Content)!="" && agents.SalesWindow(now,m.SentAt)
}
func salesMessageHash(m models.Message) string {
 sum:=sha256.Sum256([]byte(m.Content+"\x00"+m.AttachmentType));return hex.EncodeToString(sum[:])
}
func salesVerifiedAt(db *gorm.DB,ws,conv uint,msg models.Message,pageID string) time.Time {
	var received models.SalesInbound
	if db.Where("message_id = ? AND workspace_id = ? AND conversation_id = ? AND page_id = ?",msg.ID,ws,conv,pageID).First(&received).Error!=nil {
		return time.Time{}
	}
	if received.ContentHash!=salesMessageHash(msg) {return time.Time{}}
 return received.ReceivedAt
}

func (h *SalesAgentHandler) SaveSetting(c *gin.Context) {
	if !h.available() {agentFail(c,ae(503,"sales_disabled"));return}
	ws,pageID:=uint(wsID(c)),strings.TrimSpace(c.Param("page_id"))
	var req struct { Enabled *bool `json:"enabled"`; AutoDraft bool `json:"auto_draft"`; SiteID uint `json:"site_id"` }
	if !agentBody(c,&req) {return}
	if req.AutoDraft && (h.Cfg==nil || strings.TrimSpace(h.Cfg.FacebookAppSecret)=="") {agentFail(c,ae(400,"sales_webhook_unconfigured"));return}
 if req.Enabled==nil || pageID=="" || len(pageID)>100 || (req.AutoDraft && !*req.Enabled) {agentFail(c,ae(400,"invalid_input"));return}
	// Chủ workspace mới được cấu hình; kiểm tra lại live, không tin route/cache đơn thuần.
	if agentActor(c)!=int64(ws) || !salesOwner(h.DB,ws) {agentFail(c,ae(403,"agent_forbidden"));return}
	var p models.SalesAgentPage
	err:=h.DB.Transaction(func(tx *gorm.DB) error {
		if _,err:=salesPage(tx,ws,pageID);err!=nil{return err}
		if *req.Enabled {if _,err:=salesSite(tx,ws,req.SiteID);err!=nil{return err}}
		initial:=models.SalesAgentPage{WorkspaceID:ws,PageID:pageID}
		if err:=tx.Clauses(clause.OnConflict{DoNothing:true}).Create(&initial).Error;err!=nil{return err}
		var err error
		p,err=salesProfile(tx,ws,pageID,true);if err!=nil{return err}
		if p.SiteID==req.SiteID && p.Enabled==*req.Enabled && p.AutoDraft==req.AutoDraft {return nil}
		p.SiteID,p.Enabled,p.AutoDraft,p.Revision=req.SiteID,*req.Enabled,req.AutoDraft,p.Revision+1
		if err=tx.Save(&p).Error;err!=nil{return err}
		if err=tx.Model(&models.SalesAgentDraft{}).Where("workspace_id = ? AND page_id = ? AND status IN ?",ws,pageID,[]string{"queued","generating","ready","handoff"}).
			Updates(map[string]any{"status":"stale","error_code":"sales_setting_changed","lease_until":nil}).Error;err!=nil{return err}
		return salesAudit(tx,ws,0,0,agentActor(c),"settings_changed")
	})
	if err!=nil {agentFail(c,err);return}
	inboxrev.Bump();h.wake.Wake()
	c.JSON(200,gin.H{"setting":p})
}

func salesViewDraft(row models.SalesAgentDraft) gin.H {
	var fact *agents.SalesFact
	if row.FactJSON!="" {var f agents.SalesFact;if json.Unmarshal([]byte(row.FactJSON),&f)==nil {fact=&f}}
	return gin.H{"draft":row,"fact":fact}
}

// Status chỉ đọc dữ liệu hội thoại được phép xem, không làm thay đổi CRM hoặc đánh dấu đã đọc.
func (h *SalesAgentHandler) Status(c *gin.Context) {
	conv,ok:=h.Inbox.loadVisibleConversation(c);if !ok{return}
	ws:=uint(wsID(c))
 if !tenantOf(c).Viewing && (agentActor(c)==0 || !salesActorAllowed(h.DB,ws,agentActor(c),conv)) {agentFail(c,ae(404,"resource_not_found"));return}
	result:=gin.H{"available":h.available(),"send_available":h.sendAvailable(),"auto_available":h.Cfg!=nil && strings.TrimSpace(h.Cfg.FacebookAppSecret)!="",
		"setting":models.SalesAgentPage{PageID:conv.PageID},"draft":nil,"fact":nil,"can_generate":false,"can_send":false,"verified":false,"daily_limit":agents.SalesDailyLimit}
	if !h.ready {c.JSON(200,result);return}
	if _,err:=salesPage(h.DB,ws,conv.PageID);err!=nil {c.JSON(200,result);return}
	p,err:=salesProfile(h.DB,ws,conv.PageID,false)
	if err!=nil && !errors.Is(err,gorm.ErrRecordNotFound) {agentFail(c,err);return}
	result["setting"]=p
	m,merr:=salesLatest(h.DB,conv.ID)
	eligible:=merr==nil && salesTriggerEligible(m,time.Now())
	result["latest_message_id"]=m.ID
	verified:=agents.SalesWindow(time.Now(),salesVerifiedAt(h.DB,ws,conv.ID,m,conv.PageID))
	result["verified"]=verified
 legacy:=salesLegacyActive(h.DB,conv.PageID)
 result["legacy_auto_active"]=legacy
	_,siteErr:=salesSite(h.DB,ws,p.SiteID)
	allowed:=h.available() && p.Enabled && siteErr==nil && salesActorAllowed(h.DB,ws,agentActor(c),conv)
	result["can_generate"]=eligible && allowed
	var d models.SalesAgentDraft
	err=h.DB.Where("workspace_id = ? AND page_id = ? AND conversation_id = ? AND trigger_message_id = ?",ws,conv.PageID,conv.ID,m.ID).First(&d).Error
 if errors.Is(err,gorm.ErrRecordNotFound) {
  d=models.SalesAgentDraft{}
  err=h.DB.Where("workspace_id = ? AND page_id = ? AND conversation_id = ?",ws,conv.PageID,conv.ID).Order("id DESC").First(&d).Error
 }
	if err==nil {
		view:=salesViewDraft(d)
		result["draft"],result["fact"]=view["draft"],view["fact"]
		fresh:=eligible && m.ID==d.TriggerMessageID && p.Revision==d.ProfileRevision && p.SiteID==d.SiteID && salesMessageHash(m)==d.TriggerHash
		result["stale"]=!fresh
		result["can_send"]=fresh && allowed && h.sendAvailable() && verified && !legacy && d.Status=="ready"
		var audits []models.SalesAgentAudit
		if err=h.DB.Where("workspace_id = ? AND conversation_id = ? AND draft_id = ?",ws,conv.ID,d.ID).Order("id DESC").Limit(12).Find(&audits).Error;err==nil {result["audit"]=audits}
	} else if !errors.Is(err,gorm.ErrRecordNotFound) {agentFail(c,err);return}
	c.JSON(200,result)
}

type salesGenerateReq struct {
	MessageID uint `json:"message_id"`
	ProductID uint `json:"product_id"`
	Regenerate bool `json:"regenerate"`
}

func (h *SalesAgentHandler) Generate(c *gin.Context) {
	if !h.available() {agentFail(c,ae(503,"sales_disabled"));return}
	conv,ok:=h.Inbox.loadVisibleConversation(c);if !ok{return}
	var req salesGenerateReq
	if !agentBody(c,&req) {return}
	if req.MessageID==0 {agentFail(c,ae(400,"invalid_input"));return}
	d,err:=h.enqueueSales(uint(wsID(c)),conv,req,agentActor(c),false)
	if err!=nil {agentFail(c,err);return}
	c.JSON(202,salesViewDraft(d))
}

// Một dòng cho mỗi message; profile lock tuần tự hóa quota, re-generation và send claim.
func (h *SalesAgentHandler) enqueueSales(ws uint,conv models.Conversation,req salesGenerateReq,actor int64,automatic bool) (models.SalesAgentDraft,error) {
	var d models.SalesAgentDraft
	if !h.available() || (actor==0 && !automatic) {return d,ae(503,"sales_disabled")}
	changed:=false
	err:=h.DB.Transaction(func(tx *gorm.DB) error {
		p,err:=salesProfile(tx,ws,conv.PageID,true)
		if err!=nil || !p.Enabled || (automatic && !p.AutoDraft) {return ae(403,"sales_disabled")}
		if tx.Where("id = ? AND workspace_id = ? AND page_id = ?",conv.ID,ws,conv.PageID).First(&conv).Error!=nil ||
			!salesActorAllowed(tx,ws,actor,conv) {return ae(404,"resource_not_found")}
		if _,err=salesPage(tx,ws,p.PageID);err!=nil{return err}
		if _,err=salesSite(tx,ws,p.SiteID);err!=nil{return err}
		m,err:=salesLatest(tx,conv.ID)
		if err!=nil || m.ID!=req.MessageID || !salesTriggerEligible(m,time.Now()) {return ae(409,"sales_stale")}
		if automatic {
			at:=salesVerifiedAt(tx,ws,conv.ID,m,conv.PageID)
			if !agents.SalesWindow(time.Now(),at) || time.Since(at)>5*time.Minute {return ae(409,"sales_stale")}
		}
		if req.ProductID!=0 {
			var product models.Product
			if tx.Where("id = ? AND storefront_id = ? AND user_id = ? AND is_active = TRUE",req.ProductID,p.SiteID,ws).First(&product).Error!=nil {return ae(404,"resource_not_found")}
		}
		err=tx.Clauses(clause.Locking{Strength:"UPDATE"}).Where("workspace_id = ? AND conversation_id = ? AND trigger_message_id = ?",ws,conv.ID,req.MessageID).First(&d).Error
		if err==nil {
			if automatic || !req.Regenerate {return nil}
			switch d.Status {case "ready","handoff","failed","stale","discarded":default:return ae(409,"conflict")}
			if d.Attempt>=agents.SalesMaxAttempts {return ae(429,"sales_attempt_limit")}
			// Không tái tạo trên hồ sơ cũ; dùng revision và catalogue hiện tại.
			res:=tx.Model(&d).Updates(map[string]any{"site_id":p.SiteID,"profile_revision":p.Revision,"preferred_product_id":req.ProductID,"trigger_hash":salesMessageHash(m),
				"status":"queued","revision":gorm.Expr("revision + 1"),"requested_by":actor,"not_before":time.Now(),
				"lease_until":nil,"reply":"","intent":"","lead_suggestion":"","handoff_reason":"","error_code":"","product_id":0,"variant_id":0,"fact_json":"","facts_hash":""})
			if res.Error!=nil{return res.Error}
			if err=tx.First(&d,d.ID).Error;err!=nil{return err}
			changed=true
			return salesAudit(tx,ws,conv.ID,d.ID,actor,"regenerated")
		}
		if !errors.Is(err,gorm.ErrRecordNotFound) {return err}
		var count int64
		// Khóa owner row để quota chính xác giữa nhiều Fanpage của cùng workspace.
		var owner models.User
		if err=tx.Clauses(clause.Locking{Strength:"UPDATE"}).Where("id = ?",ws).First(&owner).Error;err!=nil{return err}
		if err=tx.Model(&models.SalesAgentDraft{}).Where("workspace_id = ? AND created_at >= ?",ws,time.Now().Add(-24*time.Hour)).Count(&count).Error;err!=nil{return err}
		if count>=agents.SalesDailyLimit {return ae(429,"sales_daily_limit")}
		notBefore:=time.Now()
		if automatic {notBefore=notBefore.Add(8*time.Second)}
		d=models.SalesAgentDraft{WorkspaceID:ws,PageID:conv.PageID,ConversationID:conv.ID,TriggerMessageID:m.ID,TriggerHash:salesMessageHash(m),SiteID:p.SiteID,
			ProfileRevision:p.Revision,PreferredProductID:req.ProductID,RequestedBy:actor,Revision:1,Status:"queued",NotBefore:notBefore}
		if err=tx.Create(&d).Error;err!=nil{return err}
		changed=true
		return salesAudit(tx,ws,conv.ID,d.ID,actor,"queued")
	})
	if err==nil && changed {h.wake.Wake();inboxrev.Bump()}
	return d,err
}

// Hook additive: chỉ gọi sau khi tin nhắn thật đã lưu và webhook mới được xác thực.
func (h *SalesAgentHandler) OnIncoming(page models.FacebookPage,conv models.Conversation,msg models.Message,received time.Time) {
	if !h.available() || page.WorkspaceID==0 || page.WorkspaceID!=conv.WorkspaceID || page.PageID!=conv.PageID ||
		msg.ConversationID!=conv.ID || msg.SenderType!="customer" || msg.ID==0 || msg.FBMessageID=="" ||
		!agents.SalesWindow(time.Now(),received) {return}
	p,err:=salesProfile(h.DB,page.WorkspaceID,page.PageID,false)
	if err!=nil || !p.Enabled || !salesOwner(h.DB,page.WorkspaceID) {return}
	receipt:=models.SalesInbound{MessageID:msg.ID,WorkspaceID:page.WorkspaceID,ConversationID:conv.ID,PageID:page.PageID,ReceivedAt:received,ContentHash:salesMessageHash(msg)}
	if h.DB.Clauses(clause.OnConflict{DoNothing:true}).Create(&receipt).Error!=nil {return}
	if p.AutoDraft && msg.AttachmentType=="" && time.Since(received)<=5*time.Minute {
		_,err=h.enqueueSales(page.WorkspaceID,conv,salesGenerateReq{MessageID:msg.ID},0,true)
		if err!=nil { // không trả lỗi cho webhook cũ; code an toàn, không log nội dung
			var e agentError
			if !errors.As(err,&e) {log.Print("[sales-agent] enqueue failed")}
		}
	}
}

func (h *SalesAgentHandler) Discard(c *gin.Context) {
	if !h.ready {agentFail(c,ae(503,"sales_disabled"));return}
	conv,ok:=h.Inbox.loadVisibleConversation(c);if !ok{return}
	ws:=uint(wsID(c));actor:=agentActor(c)
	if actor==0 || !salesActorAllowed(h.DB,ws,actor,conv) {agentFail(c,ae(403,"agent_forbidden"));return}
	var req struct{ ID uint `json:"id"`; Revision int `json:"revision"` }
	if !agentBody(c,&req){return}
	err:=h.DB.Transaction(func(tx *gorm.DB)error {
		res:=tx.Model(&models.SalesAgentDraft{}).Where("id = ? AND workspace_id = ? AND page_id = ? AND conversation_id = ? AND revision = ? AND status IN ?",req.ID,ws,conv.PageID,conv.ID,req.Revision,[]string{"queued","generating","ready","handoff","failed","stale"}).
			Updates(map[string]any{"status":"discarded","revision":gorm.Expr("revision + 1"),"lease_until":nil})
		if res.Error!=nil{return res.Error};if res.RowsAffected!=1{return ae(409,"conflict")}
		return salesAudit(tx,ws,conv.ID,req.ID,actor,"discarded")
	})
	if err!=nil {agentFail(c,err);return}
	inboxrev.Bump();c.JSON(200,gin.H{"status":"discarded"})
}
