package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"fb-multipage-crm/internal/middleware"
	"fb-multipage-crm/internal/models"
	"fb-multipage-crm/internal/security"
 "fb-multipage-crm/internal/utils"

	"github.com/gin-gonic/gin"
)

// Graph giả: một request RESPONSE, không fallback tag hoặc retry. Không dùng token thật.
func TestSalesSendResponseAdapter(t *testing.T) {
	var calls atomic.Int32
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		calls.Add(1)
		if r.Method!="POST" || r.URL.Path!="/test-page/messages" || r.URL.RawQuery!="" || r.Header.Get("Authorization")!="Bearer test-token" {t.Error("wrong graph request")}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		if body["messaging_type"]!="RESPONSE" || body["tag"]!=nil {t.Error("unexpected message tag")}
		w.Header().Set("Content-Type","application/json")
		_,_=w.Write([]byte(`{"message_id":"mock-message"}`))
	}))
	defer server.Close()
	old:=fbGraphBase;fbGraphBase=server.URL;defer func(){fbGraphBase=old}()
	h:=&SalesAgentHandler{HTTPClient:server.Client()}
	id,state:=h.sendSalesResponse(context.Background(),"test-page","test-psid","test-token","Hello")
	if id!="mock-message" || state!="sent" || calls.Load()!=1 {t.Fatalf("wrong result: %q %q",id,state)}
	failure:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){calls.Add(1);w.WriteHeader(500);_,_=w.Write([]byte(`{"error":{"code":2}}`))}))
	defer failure.Close();fbGraphBase=failure.URL
	_,state=h.sendSalesResponse(context.Background(),"test-page","test-psid","test-token","Hello")
	if state!="uncertain" || calls.Load()!=2 {t.Fatal("retry or incorrect ambiguous result")}
}

func TestSalesAgentLifecycle(t *testing.T) {
	e:=newTenEnv(t)
	db:=e.db
	migrateInboxCRM(db)
	if err:=db.AutoMigrate(&models.AgentRuntimeSetting{},&models.SalesAgentPage{},&models.SalesAgentDraft{},&models.SalesInbound{},&models.SalesAgentAudit{});err!=nil {t.Fatal(err)}
	if err:=db.Exec("TRUNCATE sales_agent_pages, sales_agent_drafts, sales_inbounds, sales_agent_audits RESTART IDENTITY").Error;err!=nil {t.Fatal(err)}
	t.Setenv("PAGEPILOT_SALES_AGENT_ENABLED","true")
	t.Setenv("PAGEPILOT_SALES_AGENT_SEND_ENABLED","false")
	e.cfg.FrontendURL="https://store.example.test"
	e.cfg.FacebookAppSecret="webhook-test-secret"
	_,_ = e.register("Admin","sales-admin@example.test")
	uid,token:=e.register("Owner","sales-owner@example.test")
	other,foreignToken:=e.register("Foreign","sales-foreign@example.test")
	ws:=uint(uid)
	pageToken,_:=security.EncryptSecret("fake-page-token",e.cfg.JWTSecret)
	page:=models.FacebookPage{WorkspaceID:ws,PageID:"sales-page",Name:"Shop Page",EncryptedPageToken:pageToken,IsConnected:true}
	site:=models.Storefront{UserID:ws,Slug:"sales-shop",SiteTitle:"Shop",IsPublished:true}
	foreignSite:=models.Storefront{UserID:uint(other),Slug:"sales-other",SiteTitle:"Other",IsPublished:true}
	for _,record:=range []any{&page,&site,&foreignSite} {if err:=db.Create(record).Error;err!=nil {t.Fatal(err)}}
	product:=models.Product{StorefrontID:site.ID,UserID:ws,Name:"Áo khoác bomber",SKU:"BM18",Description:"Áo khoác",Price:350000,CostPrice:1234567,Stock:3,IsActive:true,SourceURL:"https://supplier.example.test/private"}
	foreignProduct:=models.Product{StorefrontID:foreignSite.ID,UserID:uint(other),Name:"Foreign",Price:1,Stock:1,IsActive:true}
	for _,p:=range []*models.Product{&product,&foreignProduct} {if err:=db.Create(p).Error;err!=nil{t.Fatal(err)}}
	v:=models.ProductVariant{ProductID:product.ID,StorefrontID:site.ID,Title:"Đen / L",Price:350000,CostPrice:1234567,Stock:3}
	if err:=db.Create(&v).Error;err!=nil{t.Fatal(err)}
	conv:=models.Conversation{WorkspaceID:ws,PageID:page.PageID,PageName:page.Name,ThreadID:"sales-thread",CustomerPSID:"private-psid",CustomerName:"private-customer",LastMessageTime:time.Now()}
	if err:=db.Create(&conv).Error;err!=nil{t.Fatal(err)}
	m:=models.Message{ConversationID:conv.ID,FBMessageID:"sales-incoming",SenderType:"customer",SenderName:conv.CustomerName,Content:"Áo khoác bomber còn size L không?",SentAt:time.Now().Add(-time.Second)}
	if err:=db.Create(&m).Error;err!=nil{t.Fatal(err)}
	var modelCalls,graphCalls atomic.Int32
	model:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		modelCalls.Add(1)
		body,_:=io.ReadAll(r.Body)
		for _,forbidden:=range []string{"private-psid","private-customer","supplier.example.test","1234567",pageToken,"fake-page-token","Foreign"} {if strings.Contains(string(body),forbidden){t.Error("private data in model input")}}
		reply:=fmt.Sprintf(`{"reply":"Dạ em gửi thông tin mẫu áo nhé.","intent":"availability","lead_suggestion":"new","product_id":%d,"variant_id":%d,"handoff_reason":""}`,product.ID,v.ID)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices":[]any{map[string]any{"message":map[string]any{"content":reply}}}})
	}))
	defer model.Close()
	t.Setenv("AI_BASE_URL",model.URL)
	t.Setenv("AI_API_KEY","test-key")
	t.Setenv("AI_MODEL","test-model")
	graph:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		graphCalls.Add(1)
		var payload struct {
			MessagingType string `json:"messaging_type"`
			Tag string `json:"tag"`
			Message struct{Text string `json:"text"`} `json:"message"`
			Recipient struct{ID string `json:"id"`} `json:"recipient"`
		}
		json.NewDecoder(r.Body).Decode(&payload)
		if payload.MessagingType!="RESPONSE" || payload.Tag!="" || payload.Recipient.ID!=conv.CustomerPSID ||
			!strings.Contains(payload.Message.Text,"350000 VND") || !strings.Contains(payload.Message.Text,"utm_campaign=sales_agent") {t.Error("wrong message payload")}
		_,_=w.Write([]byte(`{"message_id":"sales-sent-proof"}`))
	}))
	defer graph.Close()
	old:=fbGraphBase;fbGraphBase=graph.URL;defer func(){fbGraphBase=old}()
	h:=&SalesAgentHandler{DB:db,Cfg:e.cfg,Inbox:&InboxHandler{DB:db,Cfg:e.cfg},HTTPClient:graph.Client(),ready:true,wake:newWaker(),
		Model:&AgentHandler{AI:&AIHandler{Cfg:e.cfg,HTTPClient:model.Client()}}}
	g:=e.r.Group("/test-sales",middleware.JWTAuth(e.cfg.JWTSecret),middleware.Tenancy(db,true),middleware.RequireFeature(models.FeatureInbox),middleware.RequireFeature(models.FeatureAgents),middleware.RequireFeature(models.FeatureSites),middleware.RequireFeature(models.FeatureAI))
	g.PUT("/pages/:page_id",middleware.OwnerOnly(),h.SaveSetting)
	g.GET("/conversations/:id",h.Status)
	g.POST("/conversations/:id/generate",h.Generate)
	g.POST("/conversations/:id/send",h.ApproveAndSend)
	g.POST("/conversations/:id/discard",h.Discard)
	url:=fmt.Sprintf("/test-sales/conversations/%d",conv.ID)
	setting:="/test-sales/pages/"+page.PageID
	call:=func(tok,method,path string,body any,want int) map[string]any {
		t.Helper();code,out:=e.call(tok,method,path,body)
		if code!=want {t.Fatalf("%s %s: got %d want %d %v",method,path,code,want,out)}
		return out
	}
	// Staff bị giới hạn assignment phải không thấy draft; quyền được kiểm tra lại live.
 staff:=models.User{FullName:"Staff",Email:"sales-staff@example.test",SystemRole:models.RoleStaff,OwnerID:&uid,IsActive:true}
 if err:=db.Create(&staff).Error;err!=nil {t.Fatal(err)}
 staffToken,err:=utils.GenerateJWT(staff.ID,staff.SystemRole,e.cfg.JWTSecret)
 if err!=nil {t.Fatal(err)}
 if err:=db.Save(&InboxSettings{WorkspaceID:uid,StaffOnlyAssigned:true}).Error;err!=nil {t.Fatal(err)}
 invalidateInboxSettings(uid)
 call(staffToken,"GET",url,nil,404)
 staffID:=uint(staff.ID)
 if err:=db.Model(&conv).Update("assigned_user_id",staffID).Error;err!=nil{t.Fatal(err)}
 call(staffToken,"GET",url,nil,200)
 if err:=db.Model(&conv).Update("assigned_user_id",nil).Error;err!=nil{t.Fatal(err)}
 call(staffToken,"GET",url,nil,404)
 call(foreignToken,"GET",url,nil,404)
	call(foreignToken,"PUT",setting,gin.H{"enabled":true,"site_id":foreignSite.ID},404)
	call(token,"POST",url+"/generate",gin.H{"message_id":m.ID},403)
	call(token,"PUT",setting,gin.H{"enabled":true,"site_id":foreignSite.ID},409)
	call(token,"PUT",setting,gin.H{"enabled":true,"site_id":site.ID,"auto_draft":true},200)
	call(token,"POST",url+"/generate",gin.H{"message_id":m.ID,"product_id":foreignProduct.ID},404)
	// Sự kiện đã ký (test gọi hook nội bộ sau khi kiểm tra chữ ký ở TestSalesWebhookSignature).
	h.OnIncoming(page,conv,m,time.Now().Add(-2*time.Second))
	h.OnIncoming(page,conv,m,time.Now().Add(-2*time.Second))
	var d models.SalesAgentDraft
	if err:=db.Where("workspace_id = ? AND conversation_id = ?",ws,conv.ID).First(&d).Error;err!=nil{t.Fatal(err)}
	var count int64
	db.Model(&models.SalesAgentDraft{}).Where("workspace_id = ?",ws).Count(&count)
	if count!=1 {t.Fatal("duplicate webhook draft")}
	// Chạy một job thủ công, không khởi động worker nền.
	lease:=time.Now().Add(time.Minute)
	d.Status,d.Attempt,d.LeaseUntil="generating",1,&lease
	if err:=db.Save(&d).Error;err!=nil{t.Fatal(err)}
	h.generateSales(d)
	if err:=db.First(&d,d.ID).Error;err!=nil || d.Status!="ready" || d.ProductID!=product.ID || d.VariantID!=v.ID || modelCalls.Load()!=1 {t.Fatalf("bad generated draft: %s %v",d.Status,err)}
	approve:=gin.H{"id":d.ID,"revision":d.Revision,"reply":d.Reply,"confirmed":true}
	call(token,"POST",url+"/send",approve,503)
	t.Setenv("PAGEPILOT_SALES_AGENT_SEND_ENABLED","true")
	oldAI:=models.PageAISetting{PageID:page.PageID,AutoReply:true}
	if err:=db.Create(&oldAI).Error;err!=nil {t.Fatal(err)}
	call(token,"POST",url+"/send",approve,409)
	if err:=db.Model(&oldAI).Update("auto_reply",false).Error;err!=nil {t.Fatal(err)}
	// Tồn kho biến thể đổi sau lúc duyệt, không được gửi lại thông tin cũ.
	db.Model(&v).Update("stock",0)
	call(token,"POST",url+"/send",approve,409)
	db.Model(&v).Update("stock",3)
	if graphCalls.Load()!=0 {t.Fatal("sent without matching permission or facts")}
	call(token,"POST",url+"/send",approve,200)
	call(token,"POST",url+"/send",approve,409)
	if graphCalls.Load()!=1 {t.Fatal("sent twice")}
	db.First(&d,d.ID)
	if d.Status!="sent" {t.Fatal("missing send receipt")}
	// Tư vấn không tự chốt deal.
	db.First(&conv,conv.ID)
	if conv.LeadStatus=="closed" {t.Fatal("AI altered lead")}

	// Dữ liệu nhạy cảm không chuyển đến AI, chỉ tạo handoff.
	private:=models.Message{ConversationID:conv.ID,FBMessageID:"private-input",SenderType:"customer",Content:"địa chỉ 12 phố test",SentAt:time.Now().Add(10*time.Millisecond)}
	time.Sleep(20*time.Millisecond)
	if err:=db.Create(&private).Error;err!=nil {t.Fatal(err)}
	out:=call(token,"POST",url+"/generate",gin.H{"message_id":private.ID},202)
	id:=uint(out["draft"].(map[string]any)["id"].(float64))
	d=models.SalesAgentDraft{}
	db.First(&d,id)
	lease=time.Now().Add(time.Minute);d.Status,d.Attempt,d.LeaseUntil="generating",1,&lease;db.Save(&d)
	h.generateSales(d);db.First(&d,id)
	if d.Status!="handoff" || d.HandoffReason!="sensitive" || modelCalls.Load()!=1 {t.Fatal("private message sent to model or wrong handoff")}
	if graphCalls.Load()!=1 {t.Fatal("handoff sent")}
 // Tin được kéo về mà chưa có bằng chứng webhook: cho tạo nháp nhưng không gửi mới.
 unsigned:=models.Message{ConversationID:conv.ID,FBMessageID:"sync-only-input",SenderType:"customer",Content:"Áo khoác bomber còn size L không?",SentAt:time.Now().Add(5*time.Millisecond)}
 time.Sleep(10*time.Millisecond)
 if err:=db.Create(&unsigned).Error;err!=nil {t.Fatal(err)}
 out=call(token,"POST",url+"/generate",gin.H{"message_id":unsigned.ID},202)
 id=uint(out["draft"].(map[string]any)["id"].(float64))
 d=models.SalesAgentDraft{};db.First(&d,id)
 lease=time.Now().Add(time.Minute);d.Status,d.Attempt,d.LeaseUntil="generating",1,&lease;db.Save(&d)
 h.generateSales(d);db.First(&d,id)
 if d.Status!="ready" || modelCalls.Load()!=2 {t.Fatal("manual draft did not generate")}
 approve=gin.H{"id":d.ID,"revision":d.Revision,"reply":d.Reply,"confirmed":true}
 call(token,"POST",url+"/send",approve,409)
 if graphCalls.Load()!=1 {t.Fatal("unsigned message allowed send")}

}

func TestSalesOAuthPagePreservedAndScoped(t *testing.T) {
	e:=newTenEnv(t)
	first,_:=e.register("One","oauth-one@example.test")
	second,_:=e.register("Two","oauth-two@example.test")
	h:=&AuthHandler{DB:e.db,Cfg:e.cfg}
	p:=models.FacebookPage{PageID:"oauth-test-page",Name:"Original",EncryptedPageToken:"safe-fake",IsConnected:true}
	if err:=h.saveOAuthPage(first,p);err!=nil {t.Fatal(err)}
	p.Name="Taken"
	if err:=h.saveOAuthPage(second,p);err==nil {t.Fatal("OAuth allowed cross-tenant overwrite")}
	var actual models.FacebookPage
	e.db.Where("page_id = ?",p.PageID).First(&actual)
	if actual.WorkspaceID!=uint(first)||actual.Name!="Original" {t.Fatal("Page ownership changed")}
	p.Name="Updated"
	if err:=h.saveOAuthPage(first,p);err!=nil {t.Fatal(err)}
	e.db.First(&actual,actual.ID)
	if actual.Name!="Updated" {t.Fatal("legacy auto-sync update no longer works")}
}
