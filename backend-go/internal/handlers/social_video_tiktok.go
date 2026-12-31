package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"strings"
	"time"

	"fb-multipage-crm/internal/models"
	"fb-multipage-crm/internal/security"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type socialTikTokConfig struct{ Key, Secret, Redirect, Prefix string }

func (h *SocialVideoHandler) tiktokConfig() *socialTikTokConfig {
	cfg := &socialTikTokConfig{strings.TrimSpace(os.Getenv("SOCIAL_TIKTOK_CLIENT_KEY")), strings.TrimSpace(os.Getenv("SOCIAL_TIKTOK_CLIENT_SECRET")), strings.TrimSpace(os.Getenv("SOCIAL_TIKTOK_REDIRECT_URL")), strings.TrimRight(strings.TrimSpace(os.Getenv("SOCIAL_TIKTOK_VERIFIED_PREFIX")), "/") + "/"}
	u, e := url.Parse(cfg.Redirect)
	p, pe := url.Parse(cfg.Prefix)
	if cfg.Key == "" || cfg.Secret == "" || e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "/api/v1/social-video/tiktok/callback" || pe != nil || p.Scheme != "https" || p.Host == "" || p.User != nil || p.RawQuery != "" || p.Fragment != "" || agentMediaURL(cfg.Prefix) == "" {
		return nil
	}
	store := agentCreativeStore(h.Agent.Cfg)
	if store == nil || !strings.HasPrefix(strings.TrimRight(store.PublicBase, "/")+"/agent/", cfg.Prefix) {
		return nil
	}
	return cfg
}
func (h *SocialVideoHandler) TikTokConnect(c *gin.Context) {
	if !h.allowed(c) {
		return
	}
	cfg := h.tiktokConfig()
	if cfg == nil {
		agentFail(c, ae(409, "social_tiktok_unavailable"))
		return
	}
	state, e := socialRandom()
	if e != nil {
		agentFail(c, e)
		return
	}
	ws := agentWS(c)
	e = h.DB.Transaction(func(tx *gorm.DB) error {
		if _, e := agentLockedProfile(tx, ws); e != nil {
			return e
		}
		if e := tx.Where("(workspace_id=? AND provider=?) OR expires_at<?", ws, "tiktok", time.Now()).Delete(&models.SocialVideoOAuthState{}).Error; e != nil {
			return e
		}
		return tx.Create(&models.SocialVideoOAuthState{StateHash: socialStateHash(state), Provider: "tiktok", WorkspaceID: ws, ExpiresAt: time.Now().Add(10 * time.Minute)}).Error
	})
	if e != nil {
		agentFail(c, e)
		return
	}
	scope := "user.info.basic,video.upload"
	if c.Query("mode") == "direct" {
		scope = "user.info.basic,video.publish"
	}
	params := url.Values{"client_key": {cfg.Key}, "response_type": {"code"}, "scope": {scope}, "redirect_uri": {cfg.Redirect}, "state": {state}, "disable_auto_auth": {"1"}}
	c.JSON(200, gin.H{"url": "https://www.tiktok.com/v2/auth/authorize/?" + params.Encode()})
}

type socialTikTokToken struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	OpenID  string `json:"open_id"`
	Scope   string `json:"scope"`
	Error   string `json:"error"`
}

func (h *SocialVideoHandler) tiktokToken(ctx context.Context, cfg *socialTikTokConfig, form url.Values) (socialTikTokToken, error) {
	var t socialTikTokToken
	form.Set("client_key", cfg.Key)
	form.Set("client_secret", cfg.Secret)
	err := h.provider(ctx, "POST", "https://open.tiktokapis.com/v2/oauth/token/", "", strings.NewReader(form.Encode()), "application/x-www-form-urlencoded", &t)
	if err != nil || t.Error != "" || t.Access == "" || t.Refresh == "" || t.OpenID == "" || len(t.OpenID) > 128 {
		return t, errors.New("token unavailable")
	}
	scopes := map[string]bool{}
	for _, s := range strings.Split(t.Scope, ",") {
		scopes[strings.TrimSpace(s)] = true
	}
	if (!scopes["video.upload"] && !scopes["video.publish"]) || !scopes["user.info.basic"] {
		return t, errors.New("scope unavailable")
	}
	return t, nil
}
func (h *SocialVideoHandler) tiktokAccount(ctx context.Context, t socialTikTokToken) (string, error) {
	var r struct {
		Data struct {
			User struct {
				ID   string `json:"open_id"`
				Name string `json:"display_name"`
			} `json:"user"`
		} `json:"data"`
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if e := h.provider(ctx, "GET", "https://open.tiktokapis.com/v2/user/info/?fields=open_id,display_name", t.Access, nil, "", &r); e != nil || r.Error.Code != "ok" || r.Data.User.ID != t.OpenID || r.Data.User.Name == "" {
		return "", errors.New("account unavailable")
	}
	return cutRunes(r.Data.User.Name, 250), nil
}
func (h *SocialVideoHandler) TikTokCallback(c *gin.Context) {
	finish := func(ok bool) {
		v := "error"
		if ok {
			v = "connected"
		}
		c.Redirect(303, strings.TrimRight(h.Agent.Cfg.FrontendURL, "/")+"/agents/social-video?tiktok="+v)
	}
	cfg := h.tiktokConfig()
	state, code := c.Query("state"), c.Query("code")
	if !h.ready || cfg == nil || len(state) != 43 || len(code) == 0 || len(code) > 4096 || c.Query("error") != "" {
		finish(false)
		return
	}
	var row models.SocialVideoOAuthState
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("provider=? AND state_hash=? AND expires_at>?", "tiktok", socialStateHash(state), time.Now()).First(&row).Error; e != nil {
			return e
		}
		return tx.Delete(&row).Error
	})
	if err != nil || !agentOwnerAllowed(h.DB, row.WorkspaceID, true) {
		finish(false)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 40*time.Second)
	defer cancel()
	t, e := h.tiktokToken(ctx, cfg, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {cfg.Redirect}})
	if e != nil {
		finish(false)
		return
	}
	name, e := h.tiktokAccount(ctx, t)
	if e != nil {
		finish(false)
		return
	}
	enc, e := security.EncryptSecret(t.Refresh, (&PostHandler{Cfg: h.Agent.Cfg}).encKey())
	if e != nil {
		finish(false)
		return
	}
	version, e := socialRandom()
	if e != nil {
		finish(false)
		return
	}
	err = h.DB.Transaction(func(tx *gorm.DB) error {
		if _, e := agentLockedProfile(tx, row.WorkspaceID); e != nil {
			return e
		}
		if !agentOwnerAllowed(tx, row.WorkspaceID, true) {
			return errors.New("forbidden")
		}
		a := models.SocialVideoTikTok{CanPublish: hasScope(t.Scope, "video.publish"), CanUpload: hasScope(t.Scope, "video.upload"), WorkspaceID: row.WorkspaceID, AccountID: t.OpenID, AccountName: name, Version: version, EncryptedRefresh: enc}
		return tx.Save(&a).Error
	})
	finish(err == nil)
}
func (h *SocialVideoHandler) TikTokDisconnect(c *gin.Context) {
	if !h.allowed(c) {
		return
	}
	ws := agentWS(c)
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if _, e := agentLockedProfile(tx, ws); e != nil {
			return e
		}
		if e := tx.Where("workspace_id=? AND provider=?", ws, "tiktok").Delete(&models.SocialVideoOAuthState{}).Error; e != nil {
			return e
		}
		if e := tx.Where("workspace_id=?", ws).Delete(&models.SocialVideoTikTok{}).Error; e != nil {
			return e
		}
		return tx.Model(&models.SocialVideoDelivery{}).Where("workspace_id=? AND channel=? AND account_id<>? AND status IN ?", ws, "tiktok", "export", []string{"pending", "waiting", "polling", "review"}).Updates(map[string]any{"status": "cancelled", "error_code": "social_tiktok_unavailable"}).Error
	})
	if err != nil {
		agentFail(c, err)
		return
	}
	c.JSON(200, gin.H{"status": "disconnected"})
}
func (h *SocialVideoHandler) tiktokAccess(ctx context.Context, cfg *socialTikTokConfig, d models.SocialVideoDelivery) (string, error) {
	var a models.SocialVideoTikTok
	if h.DB.Where("workspace_id=? AND account_id=? AND version=?", d.WorkspaceID, d.AccountID, d.ConnectionVersion).First(&a).Error != nil {
		return "", errors.New("not connected")
	}
	secret, err := security.DecryptSecret(a.EncryptedRefresh, (&PostHandler{Cfg: h.Agent.Cfg}).encKey())
	if err != nil {
		return "", err
	}
	t, err := h.tiktokToken(ctx, cfg, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {secret}})
	if err != nil || t.OpenID != a.AccountID {
		return "", errors.New("refresh failed")
	}
	if (d.Direct && !hasScope(t.Scope, "video.publish")) || (!d.Direct && !hasScope(t.Scope, "video.upload")) {
		return "", errors.New("scope unavailable")
	}
	if t.Refresh != secret {
		enc, err := security.EncryptSecret(t.Refresh, (&PostHandler{Cfg: h.Agent.Cfg}).encKey())
		if err != nil {
			return "", err
		}
		res := h.DB.Model(&models.SocialVideoTikTok{}).Where("workspace_id=? AND version=? AND encrypted_refresh=?", d.WorkspaceID, a.Version, a.EncryptedRefresh).Update("encrypted_refresh", enc)
		if res.Error != nil || res.RowsAffected != 1 {
			return "", errors.New("connection changed")
		}
	}
	return t.Access, nil
}

type socialTikTokPostResult struct {
	Data struct {
		PublishID string `json:"publish_id"`
		Status    string `json:"status"`
	} `json:"data"`
	Error struct {
		Code string `json:"code"`
	} `json:"error"`
}

func (h *SocialVideoHandler) tiktokDraft(ctx context.Context, d models.SocialVideoDelivery, r models.SocialVideoRun) (status, code, external, container string) {
	container = d.ContainerID
	cfg := h.tiktokConfig()
	if cfg == nil || !strings.HasPrefix(r.VideoURL, cfg.Prefix) {
		return "failed", "social_tiktok_unavailable", "", container
	}
	token, e := h.tiktokAccess(ctx, cfg, d)
	if e != nil {
		return "failed", "social_tiktok_unavailable", "", container
	}
	if !h.stillEligible(d, r) {
		return "cancelled", "social_paused_or_stale", "", container
	}
	var result socialTikTokPostResult
	if container == "" {
		if d.Direct {
			return "failed", "social_provider_failed", "", ""
		}
		if d.ReviewURL != "" {
			r.VideoURL = d.ReviewURL
		}
		raw, _ := json.Marshal(map[string]any{"source_info": map[string]string{"source": "PULL_FROM_URL", "video_url": r.VideoURL}})
		e = h.provider(ctx, "POST", "https://open.tiktokapis.com/v2/post/publish/inbox/video/init/", token, bytes.NewReader(raw), "application/json", &result)
		if e != nil || result.Error.Code != "ok" || result.Data.PublishID == "" || len(result.Data.PublishID) > 128 {
			if e == nil && result.Error.Code != "" && result.Error.Code != "ok" {
				return "failed", "social_provider_failed", "", ""
			}
			state, reason := submissionFailure(e)
			return state, reason, "", ""
		}
		return "polling", "", "", result.Data.PublishID
	}
	raw, _ := json.Marshal(map[string]string{"publish_id": container})
	e = h.provider(ctx, "POST", "https://open.tiktokapis.com/v2/post/publish/status/fetch/", token, bytes.NewReader(raw), "application/json", &result)
	if e == nil && result.Error.Code == "ok" {
		switch result.Data.Status {
		case "SEND_TO_USER_INBOX":
			return "draft_sent", "", container, container
		case "PUBLISH_COMPLETE":
			return "published", "", container, container
		case "FAILED":
			return "failed", "social_provider_failed", "", container
		}
	}
	if d.Polls >= 25 {
		return "uncertain", "social_uncertain", "", container
	}
	return "polling", "", "", container
}
