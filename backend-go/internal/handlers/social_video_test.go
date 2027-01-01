package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"fb-multipage-crm/internal/agents"
	"fb-multipage-crm/internal/middleware"
	"fb-multipage-crm/internal/models"
	"fb-multipage-crm/internal/security"
	"github.com/gin-gonic/gin"
)

type socialTestTransport func(*http.Request) (*http.Response, error)

func (f socialTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func socialTestJSON(v any) *http.Response {
	raw, _ := json.Marshal(v)
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(raw))}
}
func TestSocialVideoInput(t *testing.T) {
	now := time.Now()
	p := socialPlanInput{SiteID: 1, Targets: []socialTarget{{Channel: "facebook", AccountID: "123", PageID: "123"}}, IntervalHours: 24, StartAt: now.Add(time.Minute * 5), Confirm: true}
	if err := socialCheckInput(p, now); err != nil {
		t.Fatal(err)
	}
	p.Confirm = false
	if socialCheckInput(p, now) == nil {
		t.Fatal("unapproved plan")
	}
	p.Confirm = true
	p.Targets = append(p.Targets, p.Targets[0])
	if socialCheckInput(p, now) == nil {
		t.Fatal("duplicate target")
	}
	p.Targets = p.Targets[:1]
	p.Targets[0].AccountID = "123?access_token=bad"
	if socialCheckInput(p, now) == nil {
		t.Fatal("invalid ID")
	}
	p.Targets = []socialTarget{{Channel: "youtube", AccountID: "channel", Version: "version"}}
	if socialCheckInput(p, now) == nil {
		t.Fatal("missing YouTube privacy")
	}
	p.YouTubePrivacy = "private"
	p.YouTubeCertified = true
	if err := socialCheckInput(p, now); err != nil {
		t.Fatal(err)
	}
	p.IntervalHours = 1
	if socialCheckInput(p, now) == nil {
		t.Fatal("unbounded frequency")
	}
}
func TestSocialVideoFlow(t *testing.T)  { socialFlow(t, false, false) }
func TestSocialStudioFlow(t *testing.T) { socialFlow(t, true, false) }
func TestSocialStudioOmni(t *testing.T) { socialFlow(t, true, true) }
func socialFlow(t *testing.T, studio, omni bool) {
	if _, e := exec.LookPath("ffmpeg"); e != nil {
		t.Skip("FFmpeg required")
	}
	e := newTenEnv(t)
	db := e.db
	if err := db.AutoMigrate(&models.AgentRuntimeSetting{}, &models.AgentProfile{}, &models.AgentCampaign{}, &models.AgentAudit{}, &models.SocialVideoPlan{}, &models.SocialVideoRun{}, &models.SocialVideoDelivery{}, &models.SocialVideoYouTube{}, &models.SocialVideoTikTok{}, &models.SocialVideoOAuthState{}, &models.BusinessSetting{}); err != nil {
		t.Fatal(err)
	}
	for _, model := range []any{&models.AgentRuntimeSetting{}, &models.AgentProfile{}, &models.AgentCampaign{}, &models.AgentAudit{}, &models.SocialVideoPlan{}, &models.SocialVideoRun{}, &models.SocialVideoDelivery{}, &models.SocialVideoYouTube{}, &models.SocialVideoTikTok{}, &models.SocialVideoOAuthState{}, &models.BusinessSetting{}} {
		if err := db.Where("1=1").Delete(model).Error; err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PAGEPILOT_AGENT_ENABLED", "true")
	t.Setenv("PAGEPILOT_AGENT_PUBLISH_ENABLED", "true")
	t.Setenv("PAGEPILOT_AGENTS_EMERGENCY_STOP", "false")
	t.Setenv("PAGEPILOT_AGENT_AI_MEDIA_ENABLED", "false")
	t.Setenv("SOCIAL_YOUTUBE_CLIENT_ID", "mock-client")
	t.Setenv("SOCIAL_YOUTUBE_CLIENT_SECRET", "mock-secret")
	t.Setenv("SOCIAL_YOUTUBE_REDIRECT_URL", "https://backend.example.test/api/v1/social-video/youtube/callback")
	t.Setenv("SOCIAL_TIKTOK_CLIENT_KEY", "mock-client")
	t.Setenv("SOCIAL_TIKTOK_CLIENT_SECRET", "mock-secret")
	t.Setenv("SOCIAL_TIKTOK_REDIRECT_URL", "https://backend.example.test/api/v1/social-video/tiktok/callback")
	t.Setenv("SOCIAL_TIKTOK_VERIFIED_PREFIX", "https://cdn.example.test/agent/")
	_, _ = e.register("Admin", "social-admin@example.test")
	owner, tok := e.register("Owner", "social-owner@example.test")
	other, foreign := e.register("Other", "social-other@example.test")
	ws := uint(owner)
	cfg := e.cfg
	cfg.FrontendURL = "https://example.test"
	cfg.S3Bucket = "bucket"
	cfg.S3AccessKey = "test"
	cfg.S3SecretKey = "test"
	cfg.S3PublicBase = "https://cdn.example.test"
	var mu sync.Mutex
	assets := map[string][]byte{}
	store := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if !strings.HasPrefix(r.URL.Path, "/bucket/agent/") {
			t.Errorf("unexpected storage URI: %s", r.URL.Path)
			w.WriteHeader(400)
			return
		}
		switch r.Method {
		case "PUT":
			b, _ := io.ReadAll(r.Body)
			assets[r.URL.Path] = b
			w.WriteHeader(200)
		case "GET":
			b := assets[r.URL.Path]
			if b == nil {
				w.WriteHeader(404)
				return
			}
			_, _ = w.Write(b)
		default:
			w.WriteHeader(400)
		}
	}))
	defer store.Close()
	cfg.S3Endpoint = store.URL
	draft := agents.Draft{Description: "Sản phẩm thử", SEOTitle: "Sản phẩm", SEODescription: "Xem chi tiết", Posts: []string{"Xem sản phẩm thử"}, FAQ: []agents.FAQ{{Question: "Xem ở đâu?", Answer: "Trên website"}}, VideoScript: "Xem sản phẩm"}
	var speech []string
	var audio []byte
	if studio {
		t.Setenv("PAGEPILOT_BUSINESS_TTS_MODEL", "test")
		t.Setenv("PAGEPILOT_BUSINESS_TTS_VOICE", "voice")
		t.Setenv("PAGEPILOT_BUSINESS_TTS_VOICE_VI", "viet")
		draft.VideoScript = "Giới thiệu sản phẩm | Mời bạn xem kỹ hơn | Tìm hiểu thêm tại cửa hàng"
		var err error
		audio, err = exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=frequency=500:duration=3.2", "-f", "mp3", "pipe:1").Output()
		if err != nil {
			t.Fatal(err)
		}
	}
	draftRaw, _ := json.Marshal(draft)
	t.Setenv("AI_BASE_URL", "https://ai.example.test/v1")
	t.Setenv("AI_API_KEY", "mock-key")
	t.Setenv("AI_MODEL", "mock-model")
	_ = db.Exec("DELETE FROM system_ai_configs").Error
	ai := &AIHandler{DB: db, Cfg: cfg, HTTPClient: &http.Client{Transport: socialTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "ai.example.test" || r.Method != "POST" {
			t.Errorf("unexpected AI request: %s", r.URL)
			return nil, fmt.Errorf("blocked")
		}
		if r.URL.Path == "/v1/audio/speech" {
			var body map[string]string
			if !studio || json.NewDecoder(r.Body).Decode(&body) != nil || body["voice"] != "viet" {
				t.Error("unexpected speech request")
			}
			speech = append(speech, body["input"])
			return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(audio))}, nil
		}
		if studio {
			b, _ := io.ReadAll(r.Body)
			if !bytes.Contains(b, []byte("Vietnamese")) {
				t.Error("missing language")
			}
		}
		return socialTestJSON(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(draftRaw)}}}}), nil
	})}}
	agent := &AgentHandler{DB: db, Cfg: cfg, AI: ai, ready: true, wake: newWaker()}
	h := &SocialVideoHandler{Agent: agent, DB: db, ready: true, wake: newWaker()}
	calls := map[string]int{}
	h.HTTP = &http.Client{Transport: socialTestTransport(func(r *http.Request) (*http.Response, error) {
		k := r.Method + " " + r.URL.Host + r.URL.Path
		calls[k]++
		switch k {
		case "GET graph.facebook.com/v27.0/333":
			return socialTestJSON(gin.H{"id": "333", "published": true, "status": gin.H{"video_status": "ready"}}), nil
		case "GET www.googleapis.com/youtube/v3/videos":
			return socialTestJSON(gin.H{"items": []any{gin.H{"id": "yt-video", "status": gin.H{"privacyStatus": "private", "uploadStatus": "processed"}}}}), nil
		case "POST open.tiktokapis.com/v2/post/publish/creator_info/query/":
			return socialTestJSON(gin.H{"error": gin.H{"code": "ok"}, "data": gin.H{"creator_nickname": "Owner", "privacy_level_options": []string{"SELF_ONLY", "PUBLIC_TO_EVERYONE"}, "duet_disabled": true, "max_video_post_duration_sec": 60}}), nil
		case "POST open.tiktokapis.com/v2/post/publish/video/init/":
			var post struct {
				Info   map[string]any    `json:"post_info"`
				Source map[string]string `json:"source_info"`
			}
			if json.NewDecoder(r.Body).Decode(&post) != nil || post.Info["title"] != "Edited caption" || post.Info["disable_duet"] != true || post.Info["brand_organic_toggle"] != true || !strings.HasSuffix(post.Source["video_url"], "-clean.mp4") {
				t.Error("wrong approved payload")
			}
			return socialTestJSON(gin.H{"data": gin.H{"publish_id": "direct-id"}, "error": gin.H{"code": "ok"}}), nil
		case "GET graph.facebook.com/v27.0/111":
			return socialTestJSON(map[string]any{"instagram_business_account": map[string]string{"id": "222", "username": "mock_ig"}}), nil
		case "POST graph-video.facebook.com/v27.0/113/videos":
			return nil, fmt.Errorf("simulated network interruption after submission")
		case "POST graph-video.facebook.com/v27.0/111/videos":
			_ = r.ParseForm()
			if r.Form.Get("file_url") == "" || !strings.Contains(r.Form.Get("description"), "utm_source=facebook") {
				t.Error("bad Facebook media/caption")
			}
			return socialTestJSON(map[string]string{"id": "333"}), nil
		case "POST graph.facebook.com/v27.0/222/media":
			_ = r.ParseForm()
			if r.Form.Get("media_type") != "REELS" || r.Form.Get("video_url") == "" {
				t.Error("missing Reels video")
			}
			return socialTestJSON(map[string]string{"id": "444"}), nil
		case "GET graph.facebook.com/v27.0/444":
			return socialTestJSON(map[string]string{"status_code": "FINISHED"}), nil
		case "POST graph.facebook.com/v27.0/222/media_publish":
			_ = r.ParseForm()
			if r.Form.Get("creation_id") != "444" {
				t.Error("wrong container")
			}
			return socialTestJSON(map[string]string{"id": "555"}), nil
		case "POST oauth2.googleapis.com/token":
			return socialTestJSON(map[string]any{"access_token": "yt-access", "refresh_token": "yt-refresh", "token_type": "Bearer", "expires_in": 3600}), nil
		case "GET www.googleapis.com/youtube/v3/channels":
			return socialTestJSON(map[string]any{"items": []any{map[string]any{"id": "UC_mock", "snippet": map[string]string{"title": "YouTube test"}}}}), nil
		case "POST www.googleapis.com/upload/youtube/v3/videos":
			b, _ := io.ReadAll(r.Body)
			if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/related;") || !bytes.Contains(b, []byte(`"privacyStatus":"private"`)) || !bytes.Contains(b, []byte("ftyp")) {
				t.Error("invalid YouTube multipart")
			}
			return socialTestJSON(map[string]string{"id": "yt-video"}), nil
		case "POST open.tiktokapis.com/v2/oauth/token/":
			return socialTestJSON(map[string]any{"access_token": "tt-access", "refresh_token": "tt-refresh", "open_id": "tt-id", "scope": "video.upload,user.info.basic,video.publish"}), nil
		case "GET open.tiktokapis.com/v2/user/info/":
			return socialTestJSON(map[string]any{"data": map[string]any{"user": map[string]string{"open_id": "tt-id", "display_name": "TikTok test"}}, "error": map[string]string{"code": "ok"}}), nil
		case "POST open.tiktokapis.com/v2/post/publish/inbox/video/init/":
			b, _ := io.ReadAll(r.Body)
			if !bytes.Contains(b, []byte("PULL_FROM_URL")) || !bytes.Contains(b, []byte("https://cdn.example.test/agent/")) {
				t.Error("bad TikTok draft request")
			}
			return socialTestJSON(map[string]any{"data": map[string]string{"publish_id": "mock-publish-id"}, "error": map[string]string{"code": "ok"}}), nil
		case "POST open.tiktokapis.com/v2/post/publish/status/fetch/":
			b, _ := io.ReadAll(r.Body)
			if bytes.Contains(b, []byte("direct-id")) {
				return socialTestJSON(gin.H{"data": gin.H{"status": "PUBLISH_COMPLETE"}, "error": gin.H{"code": "ok"}}), nil
			}
			return socialTestJSON(map[string]any{"data": map[string]string{"status": "SEND_TO_USER_INBOX"}, "error": map[string]string{"code": "ok"}}), nil
		default:
			t.Errorf("unmocked external request blocked: %s", k)
			return nil, fmt.Errorf("blocked")
		}
	})}
	mk := func(v any) {
		t.Helper()
		if err := db.Create(v).Error; err != nil {
			t.Fatal(err)
		}
	}
	mk(&models.AgentProfile{WorkspaceID: ws, Enabled: true})
	s := models.Storefront{UserID: ws, Slug: "social-shop", SiteTitle: "Social shop", IsPublished: true}
	mk(&s)
	sf2 := models.Storefront{UserID: uint(other), Slug: "foreign-shop", SiteTitle: "Foreign", IsPublished: true}
	mk(&sf2)
	photo := SiteMedia{UserID: ws, StorefrontID: s.ID, Kind: "image", FileName: "product.png", ContentType: "image/png", Size: int64(len(tinyPNG)), Data: tinyPNG, Width: 1, Height: 1}
	mk(&photo)
	p1 := models.Product{UserID: ws, StorefrontID: s.ID, Name: "Product one", Stock: 1, IsActive: true, ImageURL: fmt.Sprintf("https://example.test/api/v1/storefront/media/%d", photo.ID)}
	mk(&p1)
	p2 := models.Product{UserID: ws, StorefrontID: s.ID, Name: "Product two", Stock: 2, IsActive: true, ImageURL: p1.ImageURL}
	mk(&p2)
	mk(&models.Product{UserID: ws, StorefrontID: s.ID, Name: "No stock", Stock: 0, IsActive: true, ImageURL: p1.ImageURL})
	enc, _ := security.EncryptSecret("mock-page-token", cfg.JWTSecret)
	mk(&models.FacebookPage{WorkspaceID: ws, PageID: "111", Name: "Mock page", IsConnected: true, EncryptedPageToken: enc})
	mk(&models.FacebookPage{WorkspaceID: ws, PageID: "113", Name: "Mock uncertain page", IsConnected: true, EncryptedPageToken: enc})
	mk(&models.FacebookPage{WorkspaceID: uint(other), PageID: "999", Name: "Foreign", IsConnected: true, EncryptedPageToken: enc})
	g := e.r.Group("/social", middleware.JWTAuth(cfg.JWTSecret), middleware.Tenancy(db, true), middleware.OwnerOnly(), middleware.RequireFeature(models.FeaturePosts))
	g.GET("", h.Dashboard)
	g.POST("/mac", h.MacPair)
	g.DELETE("/mac", h.MacPair)
	g.PUT("/plan", h.Save)
	g.POST("/pause", h.Pause)
	g.POST("/instagram", h.InstagramCheck)
	g.POST("/youtube", h.YouTubeConnect)
	g.POST("/tiktok", h.TikTokConnect)
	g.POST("/deliveries/:id/creator", h.Creator)
	g.POST("/deliveries/:id/publish", h.DirectPublish)
	g.GET("/runs/:id/download", h.Download)
	e.r.GET("/yt-callback", h.YouTubeCallback)
	e.r.GET("/tt-callback", h.TikTokCallback)
	call := func(token, method, path string, body any, want int) map[string]any {
		t.Helper()
		code, res := e.call(token, method, path, body)
		if code != want {
			t.Fatalf("%s %s got %d want %d: %v", method, path, code, want, res)
		}
		return res
	}
	if omni {
		if err := db.AutoMigrate(&macVoiceDevice{}); err != nil {
			t.Fatal(err)
		}
		first := call(tok, "POST", "/social/mac", nil, 200)["token"].(string)
		token := call(tok, "POST", "/social/mac", nil, 200)["token"].(string)
		testMacExchange(t, h, ws, token, first)
		call(tok, "DELETE", "/social/mac", nil, 200)
		if macOnline(ws) || macHTTP(h, token, "/poll", nil).Code != 401 {
			t.Fatal("revocation failed")
		}
	}
	call(tok, "POST", "/social/instagram", gin.H{"page_id": "999"}, 409)
	call(tok, "POST", "/social/instagram", gin.H{"page_id": "111"}, 200)
	for _, channel := range []string{"youtube", "tiktok"} {
		out := call(tok, "POST", "/social/"+channel, nil, 200)
		u, _ := url.Parse(out["url"].(string))
		state := u.Query().Get("state")
		path := "/yt-callback"
		if channel == "tiktok" {
			path = "/tt-callback"
		}
		request := httptest.NewRequest("GET", path+"?code=mock&state="+url.QueryEscape(state), nil)
		w := httptest.NewRecorder()
		e.r.ServeHTTP(w, request)
		if w.Code != 303 || !strings.Contains(w.Header().Get("Location"), "connected") {
			t.Fatalf("OAuth %s: %d %s", channel, w.Code, w.Header().Get("Location"))
		}
		w = httptest.NewRecorder()
		e.r.ServeHTTP(w, request)
		if !strings.Contains(w.Header().Get("Location"), "error") {
			t.Fatal("replayed state")
		}
	}
	var yt models.SocialVideoYouTube
	var tt models.SocialVideoTikTok
	if err := db.First(&yt, "workspace_id=?", ws).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&tt, "workspace_id=?", ws).Error; err != nil {
		t.Fatal(err)
	}
	if yt.EncryptedRefresh == "yt-refresh" || tt.EncryptedRefresh == "tt-refresh" {
		t.Fatal("credentials not encrypted")
	}
	targets := []socialTarget{{Channel: "facebook", PageID: "111", AccountID: "111"}, {Channel: "facebook", PageID: "113", AccountID: "113"}, {Channel: "instagram", PageID: "111", AccountID: "222"}, {Channel: "youtube", AccountID: yt.ChannelID, Version: yt.Version}, {Channel: "tiktok", AccountID: tt.AccountID, Version: tt.Version}}
	req := socialPlanInput{SiteID: s.ID, Targets: targets, IntervalHours: 24, StartAt: time.Now().Add(2 * time.Minute), Confirm: true, YouTubePrivacy: "private", YouTubeCertified: true}
	if studio {
		req.StudioLanguages = []string{"vi", "en"}
		req.StudioNarration = true
		req.ProductIDs = []uint{p1.ID}
	}
	if omni {
		token := strings.Repeat("z", 40)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req map[string]string
			if r.Header.Get("Authorization") != "Bearer "+token || r.URL.Path != "/v1/audio/speech" || json.NewDecoder(r.Body).Decode(&req) != nil || req["voice"] != "female" || req["language"] != "vi" {
				t.Error("wrong OmniVoice profile")
			}
			speech = append(speech, req["input"])
			w.Write(audio)
		}))
		defer srv.Close()
		t.Setenv("PAGEPILOT_BUSINESS_TTS_MODEL", "")
		t.Setenv("PAGEPILOT_OMNIVOICE_URL", srv.URL)
		t.Setenv("PAGEPILOT_OMNIVOICE_TOKEN", token)
		req.StudioVoice = "omni-female"
	}
	noConsent := req
	noConsent.Confirm = false
	call(tok, "PUT", "/social/plan", noConsent, 400)
	noTenant := req
	noTenant.SiteID = sf2.ID
	call(tok, "PUT", "/social/plan", noTenant, 404)
	call(tok, "PUT", "/social/plan", req, 200)
	call(tok, "PUT", "/social/plan", req, 409)
	plan, _ := socialReadPlan(db, ws)
	if !plan.Enabled || plan.Revision != 1 {
		t.Fatal("plan not approved")
	}
	// Move the clock to the planned slot without sleeping. Two concurrent scans must not duplicate a campaign.
	now := time.Now().Add(-time.Second)
	db.Model(&plan).Update("next_run_at", now)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if er := h.enqueue(ws, time.Now()); er != nil {
				t.Errorf("enqueue: %v", er)
			}
		}()
	}
	wg.Wait()
	var runs []models.SocialVideoRun
	db.Where("workspace_id=?", ws).Find(&runs)
	if len(runs) != 1 {
		t.Fatalf("duplicate or missing run: %d", len(runs))
	}
	r := runs[0]
	var j models.AgentCampaign
	db.First(&j, r.CampaignID)
	if j.ProductID != p1.ID {
		t.Fatal("wrong product rotation")
	}
	lease := time.Now().Add(4 * time.Minute)
	db.Model(&j).Updates(map[string]any{"status": "generating", "attempts": 1, "lease_until": lease})
	db.First(&j, j.ID)
	agent.generate(j)
	db.First(&j, j.ID)
	if j.Status != "ready" || !readAgentCreative(j.CreativeJSON).BusinessVideo {
		t.Fatalf("generation failed %s %s %+v", j.Status, j.ErrorCode, readAgentCreative(j.CreativeJSON))
	}
	if err := h.syncRun(r.ID); err != nil {
		t.Fatal(err)
	}
	db.First(&r, r.ID)
	if r.VideoURL == "" || r.Caption == "" || r.Status != "ready" {
		t.Fatal("run not ready")
	}
	b, err := h.videoBytes(context.Background(), r)
	if err != nil || !bytes.Contains(b, []byte("ftyp")) {
		t.Fatal("missing MP4", err)
	}
	if studio {
		v := readAgentCreative(j.CreativeJSON)
		if v.StudioLanguage != "vi" || !v.Narrated || v.TikTokURL != r.VideoURL || strings.Join(speech, " | ") != draft.VideoScript {
			t.Fatal(v, speech)
		}
	}
	// Foreign workspace cannot see/download this run or resolve its token.
	call(foreign, "GET", fmt.Sprintf("/social/runs/%d/download", r.ID), nil, 404)
	out := call(foreign, "GET", "/social", nil, 200)
	if len(out["runs"].([]any)) != 0 {
		t.Fatal("tenant data leak")
	}
	for i := 0; i < 12; i++ {
		db.Model(&models.SocialVideoDelivery{}).Where("status=?", "polling").Update("next_at", time.Now().Add(-time.Second))
		if !h.deliverOne() {
			break
		}
	}
	var ds []models.SocialVideoDelivery
	db.Where("run_id=?", r.ID).Find(&ds)
	for _, d := range ds {
		want := map[string]string{"facebook": "submitted", "youtube": "submitted", "instagram": "published", "tiktok": "draft_sent"}[d.Channel]
		if d.AccountID == "113" {
			want = "uncertain"
		}
		if d.Status != want {
			t.Fatalf("%s got %s want %s (%s)", d.Channel, d.Status, want, d.ErrorCode)
		}
	}
	if calls["POST graph-video.facebook.com/v27.0/113/videos"] != 1 || calls["POST graph-video.facebook.com/v27.0/111/videos"] != 1 || calls["POST graph.facebook.com/v27.0/222/media_publish"] != 1 || calls["POST www.googleapis.com/upload/youtube/v3/videos"] != 1 || calls["POST open.tiktokapis.com/v2/post/publish/inbox/video/init/"] != 1 {
		t.Fatal("duplicate uploads", calls)
	}
	db.Model(&models.SocialVideoDelivery{}).Where("status='submitted'").Update("next_at", time.Now().Add(-time.Minute))
	h.checkSubmissions()
	var confirmed int64
	db.Model(&models.SocialVideoDelivery{}).Where("run_id=? AND ((channel='facebook' AND status='published') OR (channel='youtube' AND status='processed' AND visibility='private'))", r.ID).Count(&confirmed)
	if confirmed != 2 {
		t.Fatal("receipt checks", confirmed)
	}
	// Second slot advances product cursor, then pause cancels the queued job and deliveries.
	db.Model(&models.SocialVideoPlan{}).Where("workspace_id=?", ws).Update("next_run_at", time.Now().Add(-time.Second))
	if err := h.enqueue(ws, time.Now()); err != nil {
		t.Fatal(err)
	}
	var second models.SocialVideoRun
	db.Where("workspace_id=?", ws).Order("id DESC").First(&second)
	if second.ID == r.ID {
		t.Fatal("second slot absent")
	}
	j = models.AgentCampaign{}
	if err := db.First(&j, second.CampaignID).Error; err != nil {
		t.Fatal(err)
	}
	if studio {
		if j.ProductID != p1.ID || second.StudioLanguage != "en" {
			t.Fatal("language rotation", second)
		}
	} else if j.ProductID != p2.ID {
		t.Fatal("rotation failed")
	}
	call(tok, "POST", "/social/pause", nil, 200)
	db.First(&second, second.ID)
	if second.Status != "cancelled" || h.deliverOne() {
		t.Fatal("pause leaked submission")
	}
	db.First(&j, j.ID)
	if j.Status != "cancelled" {
		t.Fatal("queued AI was not cancelled")
	}

	req.Targets = []socialTarget{{Channel: "tiktok", Direct: true, AccountID: tt.AccountID, Version: tt.Version}}
	if studio {
		audio = []byte("bad MP3")
	}
	req.Revision = 2
	call(tok, "PUT", "/social/plan", req, 200)
	db.Model(&models.SocialVideoPlan{}).Where("workspace_id=?", ws).Update("next_run_at", time.Now().Add(-time.Second))
	if err := h.enqueue(ws, time.Now()); err != nil {
		t.Fatal(err)
	}
	var third models.SocialVideoRun
	db.Where("workspace_id=?", ws).Order("id DESC").First(&third)
	var directJob models.AgentCampaign
	db.First(&directJob, third.CampaignID)
	db.Model(&directJob).Updates(map[string]any{"status": "generating", "attempts": 1, "lease_until": lease})
	db.First(&directJob, directJob.ID)
	agent.generate(directJob)
	if err := h.syncRun(third.ID); err != nil {
		t.Fatal(err)
	}
	var d models.SocialVideoDelivery
	db.Where("run_id=?", third.ID).First(&d)
	if studio {
		if d.Status != "failed" || d.ErrorCode != "studio_voice_failed" || h.deliverOne() || len(speech) != 4 {
			t.Fatal("voice failure leaked", d, speech)
		}
		return
	}
	if d.Status != "review" || h.deliverOne() || d.ReviewURL == "" {
		t.Fatalf("unapproved Direct Post: %+v", d)
	}
	path := fmt.Sprintf("/social/deliveries/%d", d.ID)
	call(foreign, "POST", path+"/creator", nil, 409)
	call(tok, "POST", path+"/creator", nil, 200)
	v := directInput{Caption: "Edited caption", Privacy: "SELF_ONLY", Own: true}
	call(tok, "POST", path+"/publish", v, 400)
	v.Consent = true
	v.Duet = true
	call(tok, "POST", path+"/publish", v, 400)
	v.Duet = false
	v.Paid = true
	call(tok, "POST", path+"/publish", v, 400)
	v.Paid = false
	call(tok, "POST", path+"/publish", v, 202)
	call(tok, "POST", path+"/publish", v, 409)
	db.Model(&d).Update("next_at", time.Now().Add(-time.Second))
	h.deliverOne()
	db.First(&d, d.ID)
	if d.Status != "published" || calls["POST open.tiktokapis.com/v2/post/publish/video/init/"] != 1 {
		t.Fatal(d.Status, calls)
	}
}

func TestSocialVideoReceiptSafety(t *testing.T) {
	if s, _ := submissionFailure(errSocialRejected); s != "failed" {
		t.Fatal("explicit provider rejection must be visible")
	}
	if s, _ := submissionFailure(context.DeadlineExceeded); s != "uncertain" {
		t.Fatal("ambiguous delivery must never retry")
	}
	info := creatorInfo{Privacy: []string{"SELF_ONLY", "PUBLIC_TO_EVERYONE"}, CommentsOff: true}
	in := directInput{Consent: true, Own: true, Privacy: "SELF_ONLY"}
	if !in.valid(info) {
		t.Fatal("valid creator approval")
	}
	in.Comment = true
	if in.valid(info) {
		t.Fatal("creator disabled comments")
	}
	in.Comment = false
	in.Privacy = "MUTUAL_FOLLOW_FRIENDS"
	if in.valid(info) {
		t.Fatal("unavailable visibility")
	}
}

func TestSocialStudioGuardrails(t *testing.T) {
	for _, tc := range []struct {
		langs             []string
		voice, gen, valid bool
	}{
		{nil, false, true, true}, {nil, true, false, false}, {[]string{"vi", "en"}, true, false, true}, {[]string{"en", "en"}, false, false, false}, {[]string{"vi"}, false, true, false}, {[]string{"xx"}, false, false, false},
	} {
		if studioValid(tc.langs, tc.voice, tc.gen) != tc.valid {
			t.Fatal(tc)
		}
	}
	for _, bad := range []string{"one line", "a||b", "a|b|http://example.com", "a|b|" + strings.Repeat("X", 73)} {
		if studioLines(bad) != nil {
			t.Fatal(bad)
		}
	}
	for lang, name := range studioNames {
		sys, _ := agents.Prompt("{}", "sales", "")
		prompt := studioPrompt(sys, lang)
		if !strings.Contains(prompt, name) || strings.Contains(prompt, "BẢN NHÁP tiếng Việt") {
			t.Fatal(lang)
		}
	}
}

func macHTTP(h *SocialVideoHandler, token, path string, body []byte) *httptest.ResponseRecorder {
	g := gin.New()
	g.POST("/poll", h.MacExchange)
	g.POST("/result/:id", h.MacExchange)
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", path, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	g.ServeHTTP(w, req)
	return w
}
func testMacExchange(t *testing.T, h *SocialVideoHandler, ws uint, token, old string) {
	if macHTTP(h, old, "/poll", nil).Code != 401 {
		t.Fatal("old token")
	}
	// A database outage must not look like a revoked token.
	gone, stop := context.WithCancel(context.Background())
	stop()
	g := gin.New()
	g.POST("/poll", h.MacExchange)
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/poll", nil).WithContext(gone)
	req.Header.Set("Authorization", "Bearer "+token)
	g.ServeHTTP(w, req)
	if w.Code != 503 {
		t.Fatal("database error must be retryable", w.Code)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan bool, 1)
	go func() {
		w := macHTTP(h, token, "/poll", nil)
		var task macVoiceTask
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &task) != nil || task.Language != "vi" || task.Voice != "female" || task.Input != "Xin chào" {
			done <- false
			return
		}
		path := "/result/" + task.ID
		done <- macHTTP(h, old, path, nil).Code == 401 && macHTTP(h, token, path, []byte("ok")).Code == 204 && macHTTP(h, token, path, nil).Code == 409
	}()
	for !macOnline(ws) && ctx.Err() == nil {
		time.Sleep(time.Millisecond)
	}
	if _, err := requestMac(ctx, ws+10, "wrong", "vi", "mac-male"); err == nil {
		t.Fatal("workspace leak")
	}
	data, err := requestMac(ctx, ws, "Xin chào", "vi", "mac-female")
	if err != nil || string(data) != "ok" || !<-done {
		t.Fatal("Mac relay", err)
	}
}
