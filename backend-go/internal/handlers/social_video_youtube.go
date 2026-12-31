package handlers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"strings"
	"time"

	"fb-multipage-crm/internal/models"
	"fb-multipage-crm/internal/security"
	"github.com/gin-gonic/gin"
	"golang.org/x/oauth2"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func socialRandom() (string, error) {
	var b [32]byte
	_, e := rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:]), e
}
func socialStateHash(s string) string { b := sha256.Sum256([]byte(s)); return hex.EncodeToString(b[:]) }
func (h *SocialVideoHandler) youtubeConfig() *oauth2.Config {
	id, secret, redirect := strings.TrimSpace(os.Getenv("SOCIAL_YOUTUBE_CLIENT_ID")), strings.TrimSpace(os.Getenv("SOCIAL_YOUTUBE_CLIENT_SECRET")), strings.TrimSpace(os.Getenv("SOCIAL_YOUTUBE_REDIRECT_URL"))
	u, e := url.Parse(redirect)
	if id == "" || secret == "" || e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "/api/v1/social-video/youtube/callback" {
		return nil
	}
	return &oauth2.Config{ClientID: id, ClientSecret: secret, RedirectURL: redirect, Scopes: []string{"https://www.googleapis.com/auth/youtube.upload", "https://www.googleapis.com/auth/youtube.readonly"}, Endpoint: oauth2.Endpoint{AuthURL: "https://accounts.google.com/o/oauth2/v2/auth", TokenURL: "https://oauth2.googleapis.com/token", AuthStyle: oauth2.AuthStyleInParams}}
}
func (h *SocialVideoHandler) YouTubeConnect(c *gin.Context) {
	if !h.allowed(c) {
		return
	}
	cfg := h.youtubeConfig()
	if cfg == nil {
		agentFail(c, ae(409, "social_youtube_unavailable"))
		return
	}
	state, e := socialRandom()
	if e != nil {
		agentFail(c, e)
		return
	}
	verifier, e := socialRandom()
	if e != nil {
		agentFail(c, e)
		return
	}
	ws := agentWS(c)
	e = h.DB.Transaction(func(tx *gorm.DB) error {
		if _, err := agentLockedProfile(tx, ws); err != nil {
			return err
		}
		if err := tx.Where("(workspace_id=? AND provider=?) OR expires_at<?", ws, "youtube", time.Now()).Delete(&models.SocialVideoOAuthState{}).Error; err != nil {
			return err
		}
		return tx.Create(&models.SocialVideoOAuthState{Provider: "youtube", StateHash: socialStateHash(state), WorkspaceID: ws, Verifier: verifier, ExpiresAt: time.Now().Add(10 * time.Minute)}).Error
	})
	if e != nil {
		agentFail(c, e)
		return
	}
	challenge := sha256.Sum256([]byte(verifier))
	c.JSON(200, gin.H{"url": cfg.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.SetAuthURLParam("prompt", "consent select_account"), oauth2.SetAuthURLParam("code_challenge", base64.RawURLEncoding.EncodeToString(challenge[:])), oauth2.SetAuthURLParam("code_challenge_method", "S256"))})
}
func (h *SocialVideoHandler) youtubeChannel(ctx context.Context, token string) (string, string, error) {
	var result struct {
		Items []struct {
			ID      string `json:"id"`
			Snippet struct {
				Title string `json:"title"`
			} `json:"snippet"`
		} `json:"items"`
	}
	if err := h.provider(ctx, "GET", "https://www.googleapis.com/youtube/v3/channels?part=id,snippet&mine=true", token, nil, "", &result); err != nil || len(result.Items) != 1 || result.Items[0].ID == "" || len(result.Items[0].ID) > 128 {
		return "", "", errors.New("channel unavailable")
	}
	return result.Items[0].ID, cutRunes(result.Items[0].Snippet.Title, 250), nil
}
func (h *SocialVideoHandler) YouTubeCallback(c *gin.Context) {
	// Only the one-time state binds this provider callback to an authenticated owner.
	// Never accept workspace IDs from query strings or return tokens/code in a redirect.
	finish := func(ok bool) {
		v := "error"
		if ok {
			v = "connected"
		}
		base := strings.TrimRight(h.Agent.Cfg.FrontendURL, "/")
		c.Redirect(303, base+"/agents/social-video?youtube="+v)
	}
	cfg := h.youtubeConfig()
	state, code := c.Query("state"), c.Query("code")
	if !h.ready || cfg == nil || len(state) != 43 || len(code) < 1 || len(code) > 4096 || c.Query("error") != "" {
		finish(false)
		return
	}
	var row models.SocialVideoOAuthState
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("state_hash=? AND provider=? AND expires_at>?", socialStateHash(state), "youtube", time.Now()).First(&row).Error; e != nil {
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
	ctx = context.WithValue(ctx, oauth2.HTTPClient, h.HTTP)
	token, err := cfg.Exchange(ctx, code, oauth2.SetAuthURLParam("code_verifier", row.Verifier))
	if err != nil || token.RefreshToken == "" || token.AccessToken == "" {
		finish(false)
		return
	}
	id, name, err := h.youtubeChannel(ctx, token.AccessToken)
	if err != nil {
		finish(false)
		return
	}
	enc, err := security.EncryptSecret(token.RefreshToken, (&PostHandler{Cfg: h.Agent.Cfg}).encKey())
	if err != nil {
		finish(false)
		return
	}
	version, err := socialRandom()
	if err != nil {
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
		a := models.SocialVideoYouTube{WorkspaceID: row.WorkspaceID, ChannelID: id, ChannelName: name, Version: version, EncryptedRefresh: enc}
		return tx.Save(&a).Error
	})
	finish(err == nil)
}
func (h *SocialVideoHandler) youtubeAccess(ctx context.Context, ws uint, id, version string) (string, error) {
	cfg := h.youtubeConfig()
	if cfg == nil {
		return "", errors.New("not configured")
	}
	var a models.SocialVideoYouTube
	if h.DB.Where("workspace_id=? AND channel_id=? AND version=?", ws, id, version).First(&a).Error != nil {
		return "", errors.New("not connected")
	}
	refresh, err := security.DecryptSecret(a.EncryptedRefresh, (&PostHandler{Cfg: h.Agent.Cfg}).encKey())
	if err != nil || refresh == "" {
		return "", errors.New("not connected")
	}
	tok, err := cfg.TokenSource(context.WithValue(ctx, oauth2.HTTPClient, h.HTTP), &oauth2.Token{RefreshToken: refresh}).Token()
	if err != nil || tok.AccessToken == "" {
		return "", errors.New("refresh failed")
	}
	// verify the current granted channel still matches the approved account
	current, _, err := h.youtubeChannel(ctx, tok.AccessToken)
	if err != nil || current != id {
		return "", errors.New("channel changed")
	}
	return tok.AccessToken, nil
}
func (h *SocialVideoHandler) YouTubeDisconnect(c *gin.Context) {
	if !h.allowed(c) {
		return
	}
	ws := agentWS(c)
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if _, e := agentLockedProfile(tx, ws); e != nil {
			return e
		}
		if e := tx.Where("workspace_id=? AND provider=?", ws, "youtube").Delete(&models.SocialVideoOAuthState{}).Error; e != nil {
			return e
		}
		if e := tx.Where("workspace_id=?", ws).Delete(&models.SocialVideoYouTube{}).Error; e != nil {
			return e
		}
		return tx.Model(&models.SocialVideoDelivery{}).Where("workspace_id=? AND channel=? AND status IN ?", ws, "youtube", []string{"pending", "waiting"}).Updates(map[string]any{"status": "cancelled", "error_code": "social_youtube_unavailable"}).Error
	})
	if err != nil {
		agentFail(c, err)
		return
	}
	c.JSON(200, gin.H{"status": "disconnected"})
}
