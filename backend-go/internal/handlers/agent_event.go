package handlers

import (
 "errors"
 "fmt"
 "log"
 "time"

 "fb-multipage-crm/internal/models"
 "gorm.io/gorm"
)

// AutoDraft là hook sau khi commit sản phẩm. Không rollback sản phẩm khi Agent lỗi.
// Chỉ tạo nháp nếu chủ workspace đã bật cả Agent và automation.
// request_key cố định cho mỗi sản phẩm, kể cả khi gọi lại PATCH.
func (h *AgentHandler) AutoDraft(ws, siteID, productID uint, actor int64) {
 if h==nil || !h.ready || !agentFlag(h.DB, "PAGEPILOT_AGENT_ENABLED") {return}
 if h.workflowAutoEnroll(ws,siteID,productID,actor) {return}
 var profile models.AgentProfile
 if h.DB.Where("workspace_id = ? AND enabled = TRUE AND auto_draft = TRUE",ws).First(&profile).Error!=nil {return}
 queued:=false
 err:=h.DB.Transaction(func(tx *gorm.DB) error {
  profile,err:=agentLockedProfile(tx,ws)
  if err!=nil{return err}
  if !profile.Enabled || !profile.AutoDraft || !agentOwnerAllowed(tx,ws,false){return nil}
  key:=fmt.Sprintf("auto-product-%d-%d",siteID,productID)
  var existing models.AgentCampaign
  err=tx.Where("workspace_id = ? AND request_key = ?",ws,key).First(&existing).Error
  if err==nil{return nil}
  if !errors.Is(err,gorm.ErrRecordNotFound){return err}
  s,p,err:=agentProduct(tx,ws,siteID,productID,true)
  if err!=nil {return err}
  if !agentPublic(s,p){return nil}
  var count int64
  if err=tx.Model(&models.AgentCampaign{}).Where("workspace_id = ? AND created_at >= ?",ws,time.Now().Add(-24*time.Hour)).Count(&count).Error;err!=nil{return err}
  if count>=int64(agentDailyLimit(tx,ws)){return nil}
  if cfg,e:=businessSetting(tx,ws);e!=nil{return e}else{if ok,e:=businessBudgetAllows(tx,ws,cfg);e!=nil{return e}else if !ok{return nil}}
  campaign:=models.AgentCampaign{WorkspaceID:ws,SiteID:siteID,ProductID:productID,ProductName:p.Name,ProductHash:agentFingerprint(p),RequestKey:key,Goal:"sales",CreativeEnabled:profile.AutoCreative,BrandVoice:profile.BrandVoice,Status:"queued",CreatedBy:actor}
  if err=tx.Create(&campaign).Error;err!=nil{return err}
  if err=agentAudit(tx,ws,campaign.ID,actor,"auto_created");err!=nil{return err}
  queued=true
  return nil
 })
 if err!=nil {log.Printf("[agent] auto draft enqueue failed (product %d)",productID);return}
 if queued {h.wake.Wake()}
}
