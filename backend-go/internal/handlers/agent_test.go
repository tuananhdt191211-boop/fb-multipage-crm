package handlers

import (
 "encoding/json"
 "context"
 "io"
 "net/http/httptest"
 "strings"
 "os/exec"
 "fmt"
 "net/http"
 "testing"
 "time"

 "fb-multipage-crm/internal/config"
 "fb-multipage-crm/internal/models"
 "fb-multipage-crm/internal/agents"
 "github.com/gin-gonic/gin"
)

// Chạy với TEST_DATABASE_URL trỏ tới DB thử nghiệm (_test). Không chạy worker hoặc gọi AI/Meta thật.
func TestAgentCampaignLifecycle(t *testing.T) {
 e:=newProductEnv(t)
 db:=e.db
 if err:=db.AutoMigrate(&models.User{},&models.FacebookPage{},&models.ScheduledPost{},&models.AgentRuntimeSetting{},&models.AgentProfile{},&models.AgentCampaign{},&models.AgentAudit{});err!=nil {t.Fatal(err)}
 t.Setenv("PAGEPILOT_AGENT_ENABLED","true")
 t.Setenv("PAGEPILOT_AGENT_PUBLISH_ENABLED","false")
 u:=models.User{FullName:"Agent test",Email:fmt.Sprintf("agent-%d@example.test",time.Now().UnixNano()),SystemRole:models.RoleCustomer,IsActive:true}
 if err:=db.Create(&u).Error;err!=nil {t.Fatal(err)}
 ws:=uint(u.ID)
 t.Cleanup(func(){
  db.Where("workspace_id = ?",ws).Delete(&models.AgentAudit{})
  db.Where("workspace_id = ?",ws).Delete(&models.ScheduledPost{})
  db.Where("workspace_id = ?",ws).Delete(&models.AgentCampaign{})
  db.Where("workspace_id = ?",ws).Delete(&models.AgentProfile{})
  db.Where("workspace_id = ?",ws).Delete(&models.FacebookPage{})
  db.Delete(&u)
 })
 if err:=db.Model(&e.sf).Update("user_id",ws).Error;err!=nil {t.Fatal(err)}
 media:=SiteMedia{UserID:ws,StorefrontID:e.sf.ID,Kind:"image",FileName:"product.png",ContentType:"image/png",Size:int64(len(tinyPNG)),Data:tinyPNG,Width:1,Height:1}
 if err:=db.Create(&media).Error;err!=nil{t.Fatal(err)}
 p:=models.Product{StorefrontID:e.sf.ID,UserID:ws,Name:"Áo khoác thử",Description:"Áo khoác",IsActive:true,Stock:10,ImageURL:fmt.Sprintf("https://example.test/api/v1/storefront/media/%d",media.ID)}
 if err:=db.Create(&p).Error;err!=nil {t.Fatal(err)}
 page:=models.FacebookPage{WorkspaceID:ws,PageID:fmt.Sprintf("agent-page-%d",u.ID),Name:"Page thử",EncryptedPageToken:"not-a-real-token",IsConnected:true}
 if err:=db.Create(&page).Error;err!=nil {t.Fatal(err)}
 h:=&AgentHandler{DB:db,Cfg:&config.Config{FrontendURL:"https://example.test"},ready:true,wake:newWaker()}
 g:=e.r.Group("/agent-test",func(c *gin.Context){c.Set("user_id",u.ID)})
 g.PUT("/profile",h.SaveProfile)
 g.POST("/campaigns",h.Create)
 g.POST("/campaigns/:id/approve",h.Approve)
 g.PUT("/campaigns/:id/draft",h.SaveDraft)
 g.POST("/campaigns/:id/cancel",h.Cancel)
 foreign:=e.r.Group("/agent-foreign",func(c *gin.Context){c.Set("user_id",u.ID+10000000)})
 foreign.GET("/campaigns/:id",h.Detail)
 path:="/agent-test"
 call:=func(method,url string,body any,want int) map[string]any {
  t.Helper()
  w,result:=e.do(method,url,body)
  if w.Code!=want {t.Fatalf("%s %s: got %d want %d: %s",method,url,w.Code,want,w.Body.String())}
  return result
 }
 create:=gin.H{"site_id":e.sf.ID,"product_id":p.ID,"goal":"sales","request_key":"agent-test-request","creative":true}
 call(http.MethodPost,path+"/campaigns",create,403)
 call(http.MethodPut,path+"/profile",gin.H{"enabled":true,"brand_voice":"Thân thiện"},200)
 out:=call(http.MethodPost,path+"/campaigns",create,202)
 id:=uint(out["campaign"].(map[string]any)["id"].(float64))
 again:=call(http.MethodPost,path+"/campaigns",create,202)
 if uint(again["campaign"].(map[string]any)["id"].(float64))!=id {t.Fatal("duplicate campaign")}
 uri:=fmt.Sprintf("%s/campaigns/%d",path,id)
 call(http.MethodGet,fmt.Sprintf("/agent-foreign/campaigns/%d",id),nil,404)
 var creative agentCreative
 if _,ffmpegErr:=exec.LookPath("ffmpeg");ffmpegErr==nil {
  var uploaded []string
  objectStore:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
   if r.Method!="PUT" || !strings.HasPrefix(r.URL.Path,"/bucket/agent/") {t.Errorf("unexpected storage request %s %s",r.Method,r.URL.Path);w.WriteHeader(400);return}
   b,err:=io.ReadAll(r.Body);if err!=nil || len(b)==0 {t.Error("empty asset upload")}
   uploaded=append(uploaded,r.Header.Get("Content-Type"));w.WriteHeader(200)
  }))
  defer objectStore.Close()
  h.Cfg.S3Endpoint=objectStore.URL;h.Cfg.S3Bucket="bucket";h.Cfg.S3AccessKey="test";h.Cfg.S3SecretKey="test";h.Cfg.S3PublicBase="https://cdn.example.test"
  lease:=time.Now().Add(2*time.Minute)
  if err:=db.Model(&models.AgentCampaign{}).Where("id = ?",id).Updates(map[string]any{"status":"generating","attempts":1,"lease_until":lease}).Error;err!=nil {t.Fatal(err)}
  var job models.AgentCampaign
  if err:=db.First(&job,id).Error;err!=nil {t.Fatal(err)}
  if err:=db.First(&p,p.ID).Error;err!=nil {t.Fatal(err)}
  var keys []string
  creative,keys=h.buildCreative(context.Background(),job,p)
  if !creative.ImageGenerated || !creative.VideoGenerated || len(keys)!=2 || len(uploaded)!=2 {t.Fatalf("creative build failed: %+v, uploads %v",creative,uploaded)}
 } else {creative=agentCreative{ImageURL:"https://cdn.example.test/agent/photo.jpg",VideoURL:"https://cdn.example.test/agent/video.mp4"}}
 creativeRaw,_:=json.Marshal(creative)
 d:=agents.Draft{Description:"Áo khoác",SEOTitle:"Áo khoác",SEODescription:"Xem áo khoác",Posts:[]string{"Khám phá áo khoác","Xem video sản phẩm"},FAQ:[]agents.FAQ{{Question:"Mua ở đâu?",Answer:"Xem trang sản phẩm"}},VideoScript:"Giới thiệu áo khoác"}
 raw,_:=json.Marshal(d)
 if err:=db.Model(&models.AgentCampaign{}).Where("id = ?",id).Updates(map[string]any{"status":"ready","revision":1,"draft_json":string(raw),"creative_json":string(creativeRaw)}).Error;err!=nil {t.Fatal(err)}
 call(http.MethodPut,uri+"/draft",gin.H{"revision":0,"draft":d},409)
 call(http.MethodPut,uri+"/draft",gin.H{"revision":1,"draft":d},200)
 approve:=gin.H{"revision":2,"page_ids":[]string{page.PageID},"start_at":time.Now().Add(time.Hour).UTC().Format(time.RFC3339),"gap_minutes":60,"apply_seo":true}
 call(http.MethodPost,uri+"/approve",approve,503)
 t.Setenv("PAGEPILOT_AGENT_PUBLISH_ENABLED","true")
 approve["page_ids"]=[]string{"foreign-page"}
 call(http.MethodPost,uri+"/approve",approve,400)
 approve["page_ids"]=[]string{page.PageID}
 approve["media"]=[]string{"image","audio"}
 call(http.MethodPost,uri+"/approve",approve,400) // Không nhận loại media ngoài danh sách
 approve["media"]=[]string{"image","video"}
 call(http.MethodPost,uri+"/approve",approve,200)
 call(http.MethodPost,uri+"/approve",approve,409)
 var posts []models.ScheduledPost
 if err:=db.Where("agent_campaign_id = ?",id).Order("id").Find(&posts).Error;err!=nil || len(posts)!=2 {t.Fatalf("expected exactly two scheduled posts, got %v %v",len(posts),err)}
 if posts[0].MediaType!="image" || posts[0].MediaURL!=creative.ImageURL || posts[1].MediaType!="video" || posts[1].MediaURL!=creative.VideoURL {t.Fatal("wrong approved media")}
 if !agentPostAllowed(db,posts[0]) {t.Fatal("approved post should be allowed")}
 tampered:=posts[0];tampered.MediaURL="https://other.example.test/image.jpg";if agentPostAllowed(db,tampered){t.Fatal("accepted unapproved media")}
 call(http.MethodPost,uri+"/cancel",nil,200)
 if agentPostAllowed(db,posts[0]) {t.Fatal("cancelled post allowed")}
 if err:=db.First(&posts[0],posts[0].ID).Error;err!=nil || posts[0].Status!="cancelled" {t.Fatal("scheduled post not cancelled",err)}
 h.AutoDraft(ws,e.sf.ID,p.ID,u.ID) // chưa opt-in
 var n int64
 db.Model(&models.AgentCampaign{}).Where("workspace_id = ?",ws).Count(&n)
 if n!=1 {t.Fatal("auto draft without opt-in")}
 call(http.MethodPut,path+"/profile",gin.H{"enabled":true,"auto_draft":true,"brand_voice":"Thân thiện"},200)
 h.AutoDraft(ws,e.sf.ID,p.ID,u.ID)
 h.AutoDraft(ws,e.sf.ID,p.ID,u.ID)
 db.Model(&models.AgentCampaign{}).Where("workspace_id = ?",ws).Count(&n)
 if n!=2 {t.Fatalf("expected one automatic campaign; total=%d",n)}

}
