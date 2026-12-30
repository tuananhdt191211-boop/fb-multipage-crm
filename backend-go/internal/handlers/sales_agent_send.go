package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"fb-multipage-crm/internal/agents"
	"fb-multipage-crm/internal/inboxrev"
	"fb-multipage-crm/internal/models"
	"fb-multipage-crm/internal/security"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Phần giá/link được dựng ở backend từ dữ kiện đã duyệt, không lấy giá/link từ LLM.
func salesFactText(f agents.SalesFact,variant uint) (string,error) {
	if f.URL=="" {return "",ae(409,"sales_site_unavailable")}
	title:=f.Name
	price:=fmt.Sprintf("%d VND",f.Price)
	available:=f.Available
	if variant!=0 {
		found:=false
		for _,v:=range f.Variants {if v.ID==variant {title+=" - "+v.Title;price=fmt.Sprintf("%d VND",v.Price);available=v.Available;found=true;break}}
		if !found{return "",ae(409,"sales_product_changed")}
	} else if f.HasVariants {
		if f.PriceMax!=f.Price {price=fmt.Sprintf("%d - %d VND",f.Price,f.PriceMax)}
		price+=" (theo phân loại)"
	}
	stock:="Còn hàng"
	if !available {stock="Hết hàng"}
	return fmt.Sprintf("%s\nGiá: %s\n%s\nXem sản phẩm: %s",title,price,stock,f.URL),nil
}

type salesPrepared struct {
	Conv models.Conversation
	Page models.FacebookPage
	Text string
}

func (h *SalesAgentHandler) prepareSalesSend(db *gorm.DB,d models.SalesAgentDraft,actor int64,reply string) (salesPrepared,error) {
	var prep salesPrepared
	if !h.sendAvailable() || actor==0 {return prep,ae(503,"sales_send_disabled")}
	conv,page,site,msg,err:=h.liveSales(db,d,actor)
	if err!=nil{return prep,err}
	if salesLegacyActive(db,page.PageID) {return prep,ae(409,"sales_legacy_auto_active")}
 if agents.SalesSensitive(msg.Content)!="" || d.HandoffReason!="" {return prep,ae(409,"sales_handoff")}
	received:=salesVerifiedAt(db,d.WorkspaceID,conv.ID,msg,conv.PageID)
 if !agents.SalesWindow(time.Now(),received) {return prep,ae(409,"sales_unverified_window")}
 var newer int64
 if db.Model(&models.Message{}).Where("conversation_id = ? AND id <> ? AND sent_at > ?",conv.ID,msg.ID,received).Count(&newer).Error!=nil || newer>0 {return prep,ae(409,"sales_stale")}
	if !agents.ValidSalesReply(reply) {return prep,ae(400,"invalid_sales_draft")}
	full:=strings.TrimSpace(reply)
	if d.ProductID!=0 {
		f,e:=h.productFact(db,d.WorkspaceID,site,d.ProductID)
		if e!=nil || salesFactsHash(f)!=d.FactsHash {return prep,ae(409,"sales_product_changed")}
		suffix,e:=salesFactText(f,d.VariantID)
		if e!=nil{return prep,e}
		full+="\n\n"+suffix
	}
	// Messenger text tối đa 2000 ký tự; giữ biên dư cho ký tự Unicode.
	if utf8.RuneCountInString(full)>1500 {return prep,ae(400,"invalid_sales_draft")}
	return salesPrepared{Conv:conv,Page:page,Text:full},nil
}

func (h *SalesAgentHandler) ApproveAndSend(c *gin.Context) {
	if !h.sendAvailable() {agentFail(c,ae(503,"sales_send_disabled"));return}
	conv,ok:=h.Inbox.loadVisibleConversation(c);if !ok{return}
	ws,actor:=uint(wsID(c)),agentActor(c)
	if actor==0 || !salesActorAllowed(h.DB,ws,actor,conv) {agentFail(c,ae(403,"agent_forbidden"));return}
	var req struct { ID uint `json:"id"`; Revision int `json:"revision"`; Reply string `json:"reply"`; Confirmed bool `json:"confirmed"` }
	if !agentBody(c,&req){return}
	if !req.Confirmed || req.ID==0 || req.Revision<1 || !agents.ValidSalesReply(req.Reply) {agentFail(c,ae(400,"invalid_sales_draft"));return}
	var d models.SalesAgentDraft
	err:=h.DB.Transaction(func(tx *gorm.DB)error {
		// Cùng lock order với enqueue và thay đổi setting.
		if _,err:=salesProfile(tx,ws,conv.PageID,true);err!=nil{return ae(409,"sales_setting_changed")}
		if err:=tx.Clauses(clause.Locking{Strength:"UPDATE"}).Where("id = ? AND workspace_id = ? AND page_id = ? AND conversation_id = ?",req.ID,ws,conv.PageID,conv.ID).First(&d).Error;err!=nil {return ae(404,"resource_not_found")}
		if d.Status!="ready" || d.Revision!=req.Revision {return ae(409,"conflict")}
		if _,err:=h.prepareSalesSend(tx,d,actor,req.Reply);err!=nil{return err}
		// Chặn gửi song song từ Sales Agent của cùng cuộc trò chuyện.
		var count int64
		if err:=tx.Model(&models.SalesAgentDraft{}).Where("workspace_id = ? AND conversation_id = ? AND status = ?",ws,conv.ID,"sending").Count(&count).Error;err!=nil{return err}
		if count>0 {return ae(409,"conflict")}
		lease:=time.Now().Add(2*time.Minute)
		d.Status,d.LeaseUntil,d.ApprovedBy,d.Reply="sending",&lease,&actor,strings.TrimSpace(req.Reply)
		if err:=tx.Save(&d).Error;err!=nil{return err}
		return salesAudit(tx,ws,conv.ID,d.ID,actor,"approved")
	})
	if err!=nil {agentFail(c,err);return}
	inboxrev.Bump()
	h.wake.Wake()

	// Kiểm tra lại ngay trước side effect (sau khi nhả transaction).
	prep,err:=h.prepareSalesSend(h.DB,d,actor,req.Reply)
	if err!=nil {
		h.finishSend(d,"stale","sales_stale",actor)
		agentFail(c,err);return
	}
	token,err:=security.DecryptSecret(prep.Page.EncryptedPageToken,h.Inbox.encKey())
	if err!=nil || token=="" {
		h.finishSend(d,"rejected","sales_page_unavailable",actor)
		agentFail(c,ae(409,"sales_page_unavailable"));return
	}
	// Không gọi handler SendMessage cũ vì Sales Agent không bao giờ dùng fallback Message Tag.
	// Dùng adapter Graph riêng nhưng dùng cùng bảng messages và thông báo Inbox hiện có.
	var count int64
	if err=h.DB.Model(&models.SalesAgentDraft{}).Where("id = ? AND workspace_id = ? AND status = ? AND revision = ? AND lease_until > ?",d.ID,ws,"sending",d.Revision,time.Now()).Count(&count).Error;err!=nil || count!=1 || !h.sendAvailable() {
		h.finishSend(d,"stale","sales_stale",actor);agentFail(c,ae(409,"sales_stale"));return
	}
	// Lặp lại xác minh facts, thời gian và phân quyền ngay trước request Meta.
	fresh,err:=h.prepareSalesSend(h.DB,d,actor,req.Reply)
	if err!=nil || fresh.Text!=prep.Text || fresh.Page.ID!=prep.Page.ID || fresh.Page.EncryptedPageToken!=prep.Page.EncryptedPageToken || fresh.Conv.CustomerPSID!=prep.Conv.CustomerPSID {
		h.finishSend(d,"stale","sales_stale",actor);agentFail(c,ae(409,"sales_stale"));return
	}
	fbID,state:=h.sendSalesResponse(c.Request.Context(),fresh.Page.PageID,fresh.Conv.CustomerPSID,token,fresh.Text)
	if state!="sent" {
		code:="sales_send_uncertain"
		if state=="rejected" {code="sales_send_rejected"}
		h.finishSend(d,state,code,actor)
		agentFail(c,ae(502,code));return
	}
	now:=time.Now()
	msg:=models.Message{ConversationID:conv.ID,FBMessageID:fbID,SenderType:"page",SenderName:fresh.Page.Name,Content:fresh.Text,SentAt:now}
	err=h.DB.Transaction(func(tx *gorm.DB)error {
		// Echo có thể đã lưu message_id; xác nhận nó thực sự thuộc đúng hội thoại.
		if err:=tx.Clauses(clause.OnConflict{DoNothing:true}).Create(&msg).Error;err!=nil{return err}
		var stored models.Message
		if err:=tx.Where("fb_message_id = ? AND conversation_id = ? AND sender_type = ?",fbID,conv.ID,"page").First(&stored).Error;err!=nil{return err}
		msg=stored
		// Không ghi đè LastMessage nếu khách/nhân viên vừa gửi tin khác trong lúc Graph đang xử lý.
		if err:=tx.Model(&models.Conversation{}).Where("id = ? AND workspace_id = ? AND page_id = ?",conv.ID,ws,conv.PageID).
			Where("NOT EXISTS (SELECT 1 FROM messages WHERE conversation_id = ? AND id > ? AND fb_message_id <> ?)",conv.ID,d.TriggerMessageID,fbID).
			Updates(map[string]any{"last_message":fresh.Text,"last_message_time":now}).Error;err!=nil{return err}
		res:=tx.Model(&models.SalesAgentDraft{}).Where("id = ? AND workspace_id = ? AND status = ? AND revision = ?",d.ID,ws,"sending",d.Revision).
			Updates(map[string]any{"status":"sent","sent_message_id":fbID,"lease_until":nil})
		if res.Error!=nil{return res.Error};if res.RowsAffected!=1{return ae(409,"sales_send_uncertain")}
		return salesAudit(tx,ws,conv.ID,d.ID,actor,"sent")
	})
	if err!=nil {
		// Graph đã trả ID nhưng DB chưa xác nhận: không tự retry.
		log.Printf("[sales-agent] reconciliation required draft %d",d.ID)
		h.finishSend(d,"uncertain","sales_send_uncertain",actor)
		agentFail(c,ae(502,"sales_send_uncertain"));return
	}
	inboxrev.Bump()
	c.JSON(200,gin.H{"status":"sent","message":msg})
}

func (h *SalesAgentHandler) finishSend(d models.SalesAgentDraft,status,code string,actor int64) {
	err:=h.DB.Transaction(func(tx *gorm.DB)error {
		res:=tx.Model(&models.SalesAgentDraft{}).Where("id = ? AND workspace_id = ? AND status = ? AND revision = ?",d.ID,d.WorkspaceID,"sending",d.Revision).
			Updates(map[string]any{"status":status,"error_code":code,"lease_until":nil})
		if res.Error!=nil{return res.Error};if res.RowsAffected==0{return nil}
		return salesAudit(tx,d.WorkspaceID,d.ConversationID,d.ID,actor,"send_"+status)
	})
	if err!=nil {log.Printf("[sales-agent] finish send draft %d failed",d.ID)}
	inboxrev.Bump()
}

// Không gửi token trong query string, không gọi lại, không theo redirect, không log raw lỗi.
func (h *SalesAgentHandler) sendSalesResponse(parent context.Context,pageID,psid,token,text string) (string,string) {
	if h.HTTPClient==nil || pageID=="" || psid=="" || token=="" {return "","rejected"}
	ctx,cancel:=context.WithTimeout(parent,20*time.Second);defer cancel()
	payload:=map[string]any{"recipient":map[string]string{"id":psid},"messaging_type":"RESPONSE","message":map[string]string{"text":text}}
	b,_:=json.Marshal(payload)
	req,err:=http.NewRequestWithContext(ctx,http.MethodPost,strings.TrimRight(fbGraphBase,"/")+"/"+url.PathEscape(pageID)+"/messages",bytes.NewReader(b))
	if err!=nil{return "","rejected"}
	req.Header.Set("Content-Type","application/json")
	req.Header.Set("Authorization","Bearer "+token)
	client:=*h.HTTPClient
	client.CheckRedirect=func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}
	resp,err:=client.Do(req)
	if err!=nil{return "","uncertain"}
	defer resp.Body.Close()
	raw,err:=io.ReadAll(io.LimitReader(resp.Body,64*1024+1))
	if err!=nil || len(raw)>64*1024{return "","uncertain"}
	var result struct{MessageID string `json:"message_id"`;Error *struct{Code int `json:"code"`} `json:"error"`}
	if json.Unmarshal(raw,&result)!=nil {return "","uncertain"}
	if resp.StatusCode>=200 && resp.StatusCode<300 && result.Error==nil && result.MessageID!="" && len(result.MessageID)<=150 {return result.MessageID,"sent"}
	if resp.StatusCode>=400 && resp.StatusCode<500 && result.Error!=nil {return "","rejected"}
	return "","uncertain"
}
