package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"strings"
	"time"

	"fb-multipage-crm/internal/agents"
	"fb-multipage-crm/internal/config"
	"fb-multipage-crm/internal/inboxrev"
	"fb-multipage-crm/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func salesProductURL(cfg *config.Config,s models.Storefront,id uint) string {
	if cfg==nil {return ""}
	u,err:=url.Parse(strings.TrimSpace(cfg.FrontendURL))
	if err!=nil || u.Scheme!="https" || u.Host=="" || u.User!=nil || (u.Path!="" && u.Path!="/") || u.RawQuery!="" || u.Fragment!="" || s.Slug=="" || strings.Contains(s.Slug,"/") {return ""}
	u.Path=fmt.Sprintf("/s/%s/p/%d",s.Slug,id)
	q:=u.Query()
	q.Set("utm_source","facebook");q.Set("utm_medium","messenger");q.Set("utm_campaign","sales_agent")
	u.RawQuery=q.Encode()
	return u.String()
}

// Chỉ load dữ liệu public, không trả cost, source URL, token hoặc thông tin khách.
func (h *SalesAgentHandler) productFact(db *gorm.DB,ws uint,s models.Storefront,id uint) (agents.SalesFact,error) {
	var f agents.SalesFact
	var p models.Product
	if db.Where("id = ? AND user_id = ? AND storefront_id = ? AND is_active = TRUE",id,ws,s.ID).First(&p).Error!=nil {return f,ae(404,"resource_not_found")}
	f=agents.SalesFact{ID:p.ID,Name:cutRunes(strings.Join(strings.Fields(htmlToText(p.Name))," "),255),
		Description:agents.RedactSalesText(cutRunes(strings.Join(strings.Fields(htmlToText(descriptionOut(p.Description)))," "),600)),
		Price:p.Price,PriceMax:p.Price,Available:p.Stock!=0,Variants:[]agents.SalesVariant{},URL:salesProductURL(h.Cfg,s,p.ID)}
	if f.Name=="" {return f,ae(409,"sales_product_changed")}
	var variants []models.ProductVariant
	if err:=db.Where("product_id = ? AND storefront_id = ?",p.ID,s.ID).Order("position ASC, id ASC").Limit(501).Find(&variants).Error;err!=nil{return f,err}
	if len(variants)>500 {return f,ae(409,"sales_product_changed")}
	if len(variants)>0 {
		f.HasVariants=true;f.Available=false;f.Price=variants[0].Price;f.PriceMax=variants[0].Price
		for _,v:=range variants {
			if v.Price<f.Price {f.Price=v.Price}
			if v.Price>f.PriceMax {f.PriceMax=v.Price}
			if v.Stock!=0 {f.Available=true}
			// Prompt hữu hạn. Biến thể không nằm trong danh sách không thể được model chọn.
			if len(f.Variants)<12 {f.Variants=append(f.Variants,agents.SalesVariant{ID:v.ID,Title:cutRunes(strings.Join(strings.Fields(htmlToText(v.Title))," "),160),Price:v.Price,Available:v.Stock!=0})}
		}
	}
	return f,nil
}

func salesFactsHash(f agents.SalesFact) string {
	raw,_:=json.Marshal(f)
	sum:=sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func (h *SalesAgentHandler) candidateFacts(ws uint,s models.Storefront,m models.Message,preferred uint) ([]agents.SalesFact,error) {
	facts:=[]agents.SalesFact{}
	ids:=[]uint{}
	if preferred!=0 {ids=append(ids,preferred)} else {
		var products []models.Product
		if err:=h.DB.Select("id","name","sku").Where("user_id = ? AND storefront_id = ? AND is_active = TRUE",ws,s.ID).Order("id ASC").Limit(200).Find(&products).Error;err!=nil{return facts,err}
		items:=[]agents.SalesMatch{}
		for _,p:=range products {items=append(items,agents.SalesMatch{ID:p.ID,Name:p.Name,SKU:p.SKU})}
		ids=agents.RankSales(m.Content,items)
	}
	for _,id:=range ids {
		f,err:=h.productFact(h.DB,ws,s,id)
		if err!=nil {return facts,err}
		facts=append(facts,f)
	}
	return facts,nil
}

// Live guard dùng ở cả worker và gửi. Mỗi query đều scope workspace/Page/catalogue.
func (h *SalesAgentHandler) liveSales(db *gorm.DB,d models.SalesAgentDraft,actor int64) (models.Conversation,models.FacebookPage,models.Storefront,models.Message,error) {
	var conv models.Conversation
	var page models.FacebookPage
	var site models.Storefront
	var msg models.Message
	if !h.available() {return conv,page,site,msg,ae(503,"sales_disabled")}
	p,err:=salesProfile(db,d.WorkspaceID,d.PageID,false)
	if err!=nil || !p.Enabled || p.Revision!=d.ProfileRevision || p.SiteID!=d.SiteID {return conv,page,site,msg,ae(409,"sales_setting_changed")}
	if db.Where("id = ? AND workspace_id = ? AND page_id = ?",d.ConversationID,d.WorkspaceID,d.PageID).First(&conv).Error!=nil ||
		!salesActorAllowed(db,d.WorkspaceID,actor,conv) {return conv,page,site,msg,ae(403,"agent_forbidden")}
	page,err=salesPage(db,d.WorkspaceID,d.PageID);if err!=nil{return conv,page,site,msg,err}
	site,err=salesSite(db,d.WorkspaceID,d.SiteID);if err!=nil{return conv,page,site,msg,err}
	msg,err=salesLatest(db,conv.ID)
	if err!=nil || msg.ID!=d.TriggerMessageID || salesMessageHash(msg)!=d.TriggerHash || !salesTriggerEligible(msg,time.Now()) {return conv,page,site,msg,ae(409,"sales_stale")}
	return conv,page,site,msg,nil
}

func (h *SalesAgentHandler) runSalesWorker() {
	lastClean:=time.Time{}
	for {
		if !h.available() {h.wake.Sleep(idleSleep);continue}
		now:=time.Now()
		if now.Sub(lastClean)>24*time.Hour {
			// Chỉ dọn metadata chứng thực mới của Sales Agent, không chạm các bảng Inbox cũ.
			if err:=h.DB.Where("received_at < ?",now.Add(-7*24*time.Hour)).Delete(&models.SalesInbound{}).Error;err==nil {lastClean=now}
		}
		// Không retry sau crash khi chưa biết model/Meta đã thực thi hay chưa.
		expired:=h.DB.Model(&models.SalesAgentDraft{}).Where("status = ? AND lease_until < ?","generating",now).
			Updates(map[string]any{"status":"failed","error_code":"sales_lease_expired","lease_until":nil})
		uncertain:=h.DB.Model(&models.SalesAgentDraft{}).Where("status = ? AND lease_until < ?","sending",now).
			Updates(map[string]any{"status":"uncertain","error_code":"sales_send_uncertain","lease_until":nil})
		if expired.RowsAffected+uncertain.RowsAffected>0 {inboxrev.Bump()}
		if expired.Error!=nil || uncertain.Error!=nil {h.wake.Sleep(time.Minute);continue}
		var job models.SalesAgentDraft
		err:=h.DB.Transaction(func(tx *gorm.DB) error {
			q:=tx.Clauses(clause.Locking{Strength:"UPDATE",Options:"SKIP LOCKED"}).
				Where("status = ? AND attempt < ? AND not_before <= ?","queued",agents.SalesMaxAttempts,now).
				Order("not_before ASC, id ASC").Limit(1).Find(&job)
			if q.Error!=nil{return q.Error}
			if q.RowsAffected==0{return nil}
			lease:=now.Add(2*time.Minute)
			job.Status,job.Attempt,job.LeaseUntil="generating",job.Attempt+1,&lease
			if err:=tx.Save(&job).Error;err!=nil{return err}
			return salesAudit(tx,job.WorkspaceID,job.ConversationID,job.ID,0,"generation_started")
		})
		if err!=nil {h.wake.Sleep(time.Minute);continue}
		if job.ID==0 {
			wait:=idleSleep
			var next models.SalesAgentDraft
			if q:=h.DB.Where("status = ? AND attempt < ?","queued",agents.SalesMaxAttempts).Order("not_before ASC").Limit(1).Find(&next);q.Error==nil && q.RowsAffected>0 {
				if d:=time.Until(next.NotBefore);d<wait {wait=d}
			}
			var inflight int64
			h.DB.Model(&models.SalesAgentDraft{}).Where("status IN ?",[]string{"generating","sending"}).Count(&inflight)
			if inflight>0 && wait>time.Minute {wait=time.Minute}
			if wait<time.Second {wait=time.Second}
			h.wake.Sleep(wait);continue
		}
		inboxrev.Bump();h.generateSales(job)
	}
}

func (h *SalesAgentHandler) salesJobCurrent(d models.SalesAgentDraft) bool {
	var count int64
	err:=h.DB.Model(&models.SalesAgentDraft{}).Where("id = ? AND workspace_id = ? AND status = ? AND attempt = ? AND revision = ? AND lease_until > ?",
		d.ID,d.WorkspaceID,"generating",d.Attempt,d.Revision,time.Now()).Count(&count).Error
	return err==nil && count==1
}

func (h *SalesAgentHandler) finishSales(job models.SalesAgentDraft,status,code string,r agents.SalesReply,fact *agents.SalesFact) {
	updates:=map[string]any{"status":status,"error_code":code,"lease_until":nil}
	if status=="ready" || status=="handoff" {
		updates["reply"]=r.Reply;updates["intent"]=r.Intent;updates["lead_suggestion"]=r.LeadSuggestion
		updates["handoff_reason"]=r.HandoffReason;updates["product_id"]=r.ProductID;updates["variant_id"]=r.VariantID
		if fact!=nil {raw,_:=json.Marshal(fact);updates["fact_json"]=string(raw);updates["facts_hash"]=salesFactsHash(*fact)}
	}
	err:=h.DB.Transaction(func(tx *gorm.DB)error {
		res:=tx.Model(&models.SalesAgentDraft{}).Where("id = ? AND workspace_id = ? AND status = ? AND attempt = ? AND revision = ? AND lease_until > ?",
			job.ID,job.WorkspaceID,"generating",job.Attempt,job.Revision,time.Now()).Updates(updates)
		if res.Error!=nil{return res.Error};if res.RowsAffected==0{return nil}
		return salesAudit(tx,job.WorkspaceID,job.ConversationID,job.ID,0,"generation_"+status)
	})
	if err!=nil {log.Printf("[sales-agent] finish draft %d failed",job.ID)}
	inboxrev.Bump()
}

func (h *SalesAgentHandler) generateSales(job models.SalesAgentDraft) {
	_,_,site,m,err:=h.liveSales(h.DB,job,job.RequestedBy)
	if err!=nil {h.finishSales(job,"stale","sales_stale",agents.SalesReply{},nil);return}
	if !h.salesJobCurrent(job) {return}
	// Khi khách gửi thông tin định danh/tiền/opt-out, không gọi provider.
	if reason:=agents.SalesSensitive(m.Content);reason!="" {
		h.finishSales(job,"handoff","",agents.SalesReply{Reply:"",Intent:"other",LeadSuggestion:"follow_up",HandoffReason:reason},nil)
		return
	}
	facts,err:=h.candidateFacts(job.WorkspaceID,site,m,job.PreferredProductID)
	if err!=nil {h.finishSales(job,"failed","sales_product_changed",agents.SalesReply{},nil);return}
	// Che URL và dấu hiệu PII trong cả mô tả/tên/biến thể gửi model; keep facts thật ở server.
	promptFacts:=append([]agents.SalesFact(nil),facts...)
	for i:=range promptFacts {
		promptFacts[i].Name=agents.RedactSalesText(promptFacts[i].Name)
		promptFacts[i].Variants=append([]agents.SalesVariant(nil),promptFacts[i].Variants...)
		for j:=range promptFacts[i].Variants {promptFacts[i].Variants[j].Title=agents.RedactSalesText(promptFacts[i].Variants[j].Title)}
	}
	system,user:=agents.SalesPrompt(m.Content,promptFacts)
	if h.Model==nil {h.finishSales(job,"failed","ai_unconfigured",agents.SalesReply{},nil);return}
	if !h.salesJobCurrent(job) {return}
	if _,_,_,latest,err:=h.liveSales(h.DB,job,job.RequestedBy);err!=nil || latest.Content!=m.Content {h.finishSales(job,"stale","sales_stale",agents.SalesReply{},nil);return}
	ctx,cancel:=context.WithTimeout(context.Background(),45*time.Second);defer cancel()
	raw,code:=h.Model.callModel(ctx,system,user)
	if code!="" {h.finishSales(job,"failed",code,agents.SalesReply{},nil);return}
	r,err:=agents.DecodeSalesReply(raw,facts)
	if err!=nil {h.finishSales(job,"failed","invalid_sales_draft",agents.SalesReply{},nil);return}
	_,_,site,latest,err:=h.liveSales(h.DB,job,job.RequestedBy)
	if err!=nil || latest.Content!=m.Content {h.finishSales(job,"stale","sales_stale",agents.SalesReply{},nil);return}
	var fact *agents.SalesFact
	for _,f:=range facts {
		if f.ID!=r.ProductID {continue}
		current,e:=h.productFact(h.DB,job.WorkspaceID,site,f.ID)
		if e!=nil || salesFactsHash(f)!=salesFactsHash(current) {h.finishSales(job,"stale","sales_product_changed",agents.SalesReply{},nil);return}
		fact=&current
		break
	}
	// Handoff không có nút gửi Sales Agent; nhân viên dùng luồng tư vấn cũ.
	if r.HandoffReason!="" || r.Intent=="complaint" {
		if r.HandoffReason=="" {r.HandoffReason="complaint"}
		h.finishSales(job,"handoff","",r,fact);return
	}
	h.finishSales(job,"ready","",r,fact)
}
