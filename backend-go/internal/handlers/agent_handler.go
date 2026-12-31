package handlers

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
 "log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"fb-multipage-crm/internal/agents"
	"fb-multipage-crm/internal/config"
	"fb-multipage-crm/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type AgentHandler struct {
	DB *gorm.DB
	Cfg *config.Config
	AI *AIHandler
	ready bool
	wake *waker
 workflowReady bool
 workflowWake *waker
}

func NewAgentHandler(db *gorm.DB, cfg *config.Config, ai *AIHandler) *AgentHandler {
	h := &AgentHandler{DB:db, Cfg:cfg, AI:ai, wake:newWaker()}
	if err := db.AutoMigrate(&models.AgentProfile{}, &models.AgentCampaign{}, &models.AgentAudit{}, &models.ScheduledPost{}); err != nil {
  log.Print("[agent] migration failed; disabled")
  return h
 }
 h.ready = true
 h.initWorkflow()
	if h.ready {
		go h.runWorker()
	}
	return h
}

type agentError struct { status int; code string }
func (e agentError) Error() string { return e.code }
func ae(status int, code string) error { return agentError{status,code} }
func agentFail(c *gin.Context, err error) {
	var e agentError
	if errors.As(err,&e) { c.JSON(e.status,gin.H{"code":e.code}); return }
	c.JSON(http.StatusInternalServerError,gin.H{"code":"agent_internal"})
}
func (h *AgentHandler) available(c *gin.Context) bool {
	if !h.ready || !agentFlag(h.DB, "PAGEPILOT_AGENT_ENABLED") {
		agentFail(c,ae(503,"agent_disabled")); return false
	}
	return true
}
func agentWS(c *gin.Context) uint { return uint(wsID(c)) }
func agentActor(c *gin.Context) int64 { return c.GetInt64("user_id") }
func agentBody(c *gin.Context, out any) bool {
	c.Request.Body=http.MaxBytesReader(c.Writer,c.Request.Body,64*1024)
	if err:=c.ShouldBindJSON(out); err!=nil { agentFail(c,ae(400,"invalid_input")); return false }
	return true
}
func agentID(c *gin.Context) (uint,error) {
	id,err:=strconv.ParseUint(c.Param("id"),10,64)
	if err!=nil || id==0 { return 0,ae(400,"invalid_input") }
	return uint(id),nil
}
func agentAudit(tx *gorm.DB, ws, campaign uint, actor int64, action string) error {
	return tx.Create(&models.AgentAudit{WorkspaceID:ws,CampaignID:campaign,ActorID:actor,Action:action}).Error
}

func agentOwnerAllowed(db *gorm.DB, ws uint, posting bool) bool {
	var user models.User
	if db.Where("id = ? AND is_active = TRUE",ws).First(&user).Error!=nil { return false }
	if user.SystemRole==models.RoleAdmin { return true }
	if user.SystemRole!=models.RoleCustomer { return false }
	need:=[]string{models.FeatureAgents,models.FeatureSites,models.FeatureAI}
	if posting { need=append(need,models.FeaturePosts) }
	if user.Features==nil { return true }
	for _,wanted:=range need {
		found:=false
		for _,f:=range user.Features { if wanted==f { found=true; break } }
		if !found { return false }
	}
	return true
}

func agentLockedProfile(tx *gorm.DB, ws uint) (models.AgentProfile,error) {
	p:=models.AgentProfile{WorkspaceID:ws}
	if err:=tx.Clauses(clause.OnConflict{DoNothing:true}).Create(&p).Error; err!=nil { return p,err }
	err:=tx.Clauses(clause.Locking{Strength:"UPDATE"}).Where("workspace_id = ?",ws).First(&p).Error
	return p,err
}
func agentProduct(db *gorm.DB, ws, siteID, productID uint, lock bool) (models.Storefront,models.Product,error) {
	var s models.Storefront
	var p models.Product
	siteQuery:=db.Where("id = ? AND user_id = ?",siteID,ws)
	productQuery:=db.Where("id = ? AND storefront_id = ? AND user_id = ?",productID,siteID,ws)
	if lock {
		siteQuery=siteQuery.Clauses(clause.Locking{Strength:"UPDATE"})
		productQuery=productQuery.Clauses(clause.Locking{Strength:"UPDATE"})
	}
	if err:=siteQuery.First(&s).Error; err!=nil { return s,p,ae(404,"resource_not_found") }
	if err:=productQuery.First(&p).Error; err!=nil { return s,p,ae(404,"resource_not_found") }
	return s,p,nil
}
func agentFingerprint(p models.Product) string {
	// Giá/tên/mô tả thay đổi thì phải tạo nháp mới; tồn kho kiểm tra live khi thực thi.
	raw,_:=json.Marshal([]any{p.ID,p.StorefrontID,p.Name,p.Description,p.Price,p.ComparePrice,p.OptionsJSON,p.MediaJSON,p.ImageURL,p.SKU,p.Tags,p.PageTemplateID})
	sum:=sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
func agentProductURL(cfg *config.Config,s models.Storefront,p models.Product,campaign uint,index int) (string,error) {
	if cfg==nil { return "",ae(409,"site_unavailable") }
	u,err:=url.Parse(strings.TrimSpace(cfg.FrontendURL))
	if err!=nil || u.Scheme!="https" || u.Host=="" || u.User!=nil || (u.Path!="" && u.Path!="/") || u.RawQuery!="" || u.Fragment!="" {
		return "",ae(409,"site_unavailable")
	}
	u.Path=fmt.Sprintf("/s/%s/p/%d",s.Slug,p.ID)
	q:=u.Query()
	q.Set("utm_source","facebook"); q.Set("utm_medium","organic")
	q.Set("utm_campaign",fmt.Sprintf("agent_%d",campaign)); q.Set("utm_content",fmt.Sprintf("post_%d",index+1))
	u.RawQuery=q.Encode()
	return u.String(),nil
}
func agentPublic(s models.Storefront,p models.Product) bool { return s.IsPublished && p.IsActive && p.Stock != 0 }

func (h *AgentHandler) Profile(c *gin.Context) {
	ws:=agentWS(c)
	p:=models.AgentProfile{WorkspaceID:ws}
	if h.ready {
		err:=h.DB.Where("workspace_id = ?",ws).First(&p).Error
		if err!=nil && !errors.Is(err,gorm.ErrRecordNotFound) { agentFail(c,err); return }
	}
	c.JSON(200,gin.H{"profile":p,"available":h.ready && agentFlag(h.DB, "PAGEPILOT_AGENT_ENABLED"),"publish_available":agentFlag(h.DB, "PAGEPILOT_AGENT_PUBLISH_ENABLED"),"daily_limit":agentDailyLimit(h.DB,agentWS(c)),"generative_available":h.generativeAvailable()})
}
func (h *AgentHandler) SaveProfile(c *gin.Context) {
	if !h.available(c) { return }
	var req struct { Enabled *bool `json:"enabled"`; AutoDraft *bool `json:"auto_draft"`; AutoCreative *bool `json:"auto_creative"`; BrandVoice string `json:"brand_voice"` }
	if !agentBody(c,&req) { return }
	if req.Enabled==nil || len([]rune(req.BrandVoice))>1000 { agentFail(c,ae(400,"invalid_input")); return }
	ws:=agentWS(c); var p models.AgentProfile
	err:=h.DB.Transaction(func(tx *gorm.DB) error {
		var err error
		p,err=agentLockedProfile(tx,ws); if err!=nil { return err }
		if !agentOwnerAllowed(tx,ws,false) { return ae(403,"agent_forbidden") }
		p.Enabled=*req.Enabled; if req.AutoDraft!=nil {p.AutoDraft=*req.AutoDraft}; p.BrandVoice=strings.TrimSpace(req.BrandVoice); if req.AutoCreative!=nil {p.AutoCreative=*req.AutoCreative}
		if err=tx.Save(&p).Error; err!=nil { return err }
		if !p.Enabled {
   if h.workflowReady {if err=tx.Model(&models.AgentWorkflowItem{}).Where("workspace_id = ? AND status IN ?",ws,[]string{"waiting","blocked"}).Update("status","cancelled").Error;err!=nil{return err}}
			if err=tx.Model(&models.AgentCampaign{}).Where("workspace_id = ? AND status IN ?",ws,[]string{"queued","generating","ready","scheduled"}).Updates(map[string]any{"status":"cancelled","lease_until":nil}).Error; err!=nil { return err }
			if err=tx.Model(&models.ScheduledPost{}).Where("workspace_id = ? AND agent_campaign_id > 0 AND status = ?",ws,"pending").Update("status","cancelled").Error; err!=nil { return err }
		}
		return agentAudit(tx,ws,0,agentActor(c),"profile_updated")
	})
	if err!=nil { agentFail(c,err); return }
	h.wake.Wake(); h.wakeWorkflow(); schedulerWake.Wake()
	c.JSON(200,gin.H{"profile":p})
}

func (h *AgentHandler) Create(c *gin.Context) {
	if !h.available(c) { return }
	var req struct { SiteID uint `json:"site_id"`; ProductID uint `json:"product_id"`; Goal string `json:"goal"`; Creative bool `json:"creative"`; Generative bool `json:"generative"`; RequestKey string `json:"request_key"` }
	if !agentBody(c,&req) { return }
	req.RequestKey=strings.TrimSpace(req.RequestKey)
	if req.SiteID==0 || req.ProductID==0 || !agents.AllowedGoal(req.Goal) || len(req.RequestKey)<8 || len(req.RequestKey)>100 || (strings.HasPrefix(req.RequestKey,"auto-product-") || strings.HasPrefix(req.RequestKey,"workflow-intake-") || strings.HasPrefix(req.RequestKey,"business-task-") || strings.HasPrefix(req.RequestKey,socialPrefix)) {
		agentFail(c,ae(400,"invalid_input"));return
	}
	ws:=agentWS(c); var campaign models.AgentCampaign
	err:=h.DB.Transaction(func(tx *gorm.DB) error {
		profile,err:=agentLockedProfile(tx,ws); if err!=nil { return err }
		if !profile.Enabled || !agentOwnerAllowed(tx,ws,false) { return ae(403,"agent_forbidden") }
		// Lặp request không tạo thêm job/chi phí.
		err=tx.Where("workspace_id = ? AND request_key = ?",ws,req.RequestKey).First(&campaign).Error
		if err==nil {
			if campaign.ProductID!=req.ProductID || campaign.SiteID!=req.SiteID || campaign.Goal!=req.Goal || campaign.CreativeEnabled!=req.Creative || campaign.GenerativeEnabled!=req.Generative { return ae(409,"conflict") }
			return nil
		}
		if !errors.Is(err,gorm.ErrRecordNotFound) { return err }
		if req.Generative && (!req.Creative || !h.generativeAvailable()) { return ae(400,"generative_unavailable") }
		var count int64
		if err=tx.Model(&models.AgentCampaign{}).Where("workspace_id = ? AND created_at >= ?",ws,time.Now().Add(-24*time.Hour)).Count(&count).Error; err!=nil { return err }
		if count>=int64(agentDailyLimit(tx,ws)) { return ae(429,"daily_limit") }
        if cfg,e:=businessSetting(tx,ws); e!=nil {return e}else {if ok,e:=businessBudgetAllows(tx,ws,cfg);e!=nil{return e}else if !ok{return ae(429,"daily_limit")}}
		_,p,err:=agentProduct(tx,ws,req.SiteID,req.ProductID,true); if err!=nil { return err }
		campaign=models.AgentCampaign{WorkspaceID:ws,SiteID:req.SiteID,ProductID:p.ID,ProductName:p.Name,ProductHash:agentFingerprint(p),
			RequestKey:req.RequestKey,Goal:req.Goal,CreativeEnabled:req.Creative,GenerativeEnabled:req.Generative,BrandVoice:profile.BrandVoice,Status:"queued",CreatedBy:agentActor(c)}
		if err=tx.Create(&campaign).Error; err!=nil { return err }
		return agentAudit(tx,ws,campaign.ID,agentActor(c),"created")
	})
	if err!=nil { agentFail(c,err); return }
	h.wake.Wake()
	c.JSON(http.StatusAccepted,gin.H{"campaign":campaign})
}
func (h *AgentHandler) List(c *gin.Context) {
	if !h.ready { agentFail(c,ae(503,"agent_disabled"));return }
	rows:=[]models.AgentCampaign{}
	if err:=h.DB.Where("workspace_id = ?",agentWS(c)).Order("id DESC").Limit(100).Find(&rows).Error; err!=nil { agentFail(c,err);return }
	c.JSON(200,gin.H{"campaigns":rows})
}
func (h *AgentHandler) Detail(c *gin.Context) {
	if !h.ready { agentFail(c,ae(503,"agent_disabled"));return }
	id,err:=agentID(c); if err!=nil { agentFail(c,err);return }
	ws:=agentWS(c)
	var campaign models.AgentCampaign
	if err=h.DB.Where("id = ? AND workspace_id = ?",id,ws).First(&campaign).Error; err!=nil { agentFail(c,ae(404,"resource_not_found"));return }
	var draft *agents.Draft
	if campaign.DraftJSON!="" {
		d,e:=agents.DecodeDraft(campaign.DraftJSON); if e==nil { draft=&d }
	}
	posts:=[]models.ScheduledPost{}; logs:=[]models.AgentAudit{}
	if err=h.DB.Where("agent_campaign_id = ? AND workspace_id = ?",id,ws).Order("scheduled_at").Find(&posts).Error; err!=nil { agentFail(c,err);return }
	if err=h.DB.Where("campaign_id = ? AND workspace_id = ?",id,ws).Order("id DESC").Limit(30).Find(&logs).Error; err!=nil { agentFail(c,err);return }
	// Không trả lỗi provider/raw log chứa thông tin nhạy cảm.
	for i:=range posts { posts[i].PublishResults="" }
	c.JSON(200,gin.H{"campaign":campaign,"draft":draft,"creative":readAgentCreative(campaign.CreativeJSON),"posts":posts,"audit":logs})
}
func (h *AgentHandler) SaveDraft(c *gin.Context) {
	if !h.available(c) { return }
	id,err:=agentID(c); if err!=nil { agentFail(c,err);return }
	var req struct { Revision int `json:"revision"`; Draft agents.Draft `json:"draft"` }
	if !agentBody(c,&req) { return }
	if err=req.Draft.Normalize(); err!=nil { agentFail(c,ae(400,"invalid_draft"));return }
	raw,_:=json.Marshal(req.Draft); ws:=agentWS(c)
	err=h.DB.Transaction(func(tx *gorm.DB) error {
		profile,err:=agentLockedProfile(tx,ws); if err!=nil { return err }
  if !profile.Enabled || !agentOwnerAllowed(tx,ws,false) { return ae(403,"agent_forbidden") }
  res:=tx.Model(&models.AgentCampaign{}).Where("id = ? AND workspace_id = ? AND status = ? AND revision = ? AND request_key NOT LIKE ?",id,ws,"ready",req.Revision,socialPrefix+"%").
			Updates(map[string]any{"draft_json":string(raw),"revision":gorm.Expr("revision + 1")})
		if res.Error!=nil { return res.Error }; if res.RowsAffected!=1 { return ae(409,"conflict") }
		return agentAudit(tx,ws,id,agentActor(c),"draft_edited")
	})
	if err!=nil { agentFail(c,err);return }
	c.JSON(200,gin.H{"revision":req.Revision+1})
}
func (h *AgentHandler) Retry(c *gin.Context) {
	if !h.available(c) { return }
	id,err:=agentID(c); if err!=nil { agentFail(c,err);return }; ws:=agentWS(c)
	err=h.DB.Transaction(func(tx *gorm.DB) error {
		profile,err:=agentLockedProfile(tx,ws); if err!=nil { return err }
		if !profile.Enabled || !agentOwnerAllowed(tx,ws,false) { return ae(403,"agent_forbidden") }
		res:=tx.Model(&models.AgentCampaign{}).Where("id = ? AND workspace_id = ? AND status = ? AND attempts < ? AND request_key NOT LIKE ?",id,ws,"failed",agents.MaxAttempts,socialPrefix+"%").
			Updates(map[string]any{"status":"queued","error_code":"","lease_until":nil})
		if res.Error!=nil { return res.Error }; if res.RowsAffected!=1 { return ae(409,"conflict") }
		return agentAudit(tx,ws,id,agentActor(c),"retry_requested")
	})
	if err!=nil { agentFail(c,err);return }
	h.wake.Wake(); c.JSON(202,gin.H{"status":"queued"})
}
func (h *AgentHandler) Cancel(c *gin.Context) {
	if !h.ready { agentFail(c,ae(503,"agent_disabled"));return }
	id,err:=agentID(c); if err!=nil { agentFail(c,err);return }; ws:=agentWS(c)
	err=h.DB.Transaction(func(tx *gorm.DB) error {
		if _,err:=agentLockedProfile(tx,ws); err!=nil { return err }
		res:=tx.Model(&models.AgentCampaign{}).Where("id = ? AND workspace_id = ? AND status IN ?",id,ws,[]string{"queued","generating","ready","failed","scheduled"}).
			Updates(map[string]any{"status":"cancelled","lease_until":nil})
		if res.Error!=nil { return res.Error }; if res.RowsAffected!=1 { return ae(409,"conflict") }
		if err:=tx.Model(&models.ScheduledPost{}).Where("agent_campaign_id = ? AND workspace_id = ? AND status = ?",id,ws,"pending").Update("status","cancelled").Error; err!=nil { return err }
		return agentAudit(tx,ws,id,agentActor(c),"cancelled")
	})
	if err!=nil { agentFail(c,err);return }
	schedulerWake.Wake(); c.JSON(200,gin.H{"status":"cancelled"})
}
