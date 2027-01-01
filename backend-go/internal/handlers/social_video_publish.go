package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"regexp"
	"strings"
	"time"

	"fb-multipage-crm/internal/models"
	"fb-multipage-crm/internal/security"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var errSocialRejected = errors.New("provider rejected submission")

func submissionFailure(e error) (string, string) {
	if errors.Is(e, errSocialRejected) {
		return "failed", "social_provider_failed"
	}
	return "uncertain", "social_uncertain"
}

var socialIDPattern = regexp.MustCompile(`^[0-9]{1,40}$`)

func socialNumeric(s string) bool { return socialIDPattern.MatchString(s) }

const socialGraph = "https://graph.facebook.com/v27.0"
const socialGraphVideo = "https://graph-video.facebook.com/v27.0"

func (h *SocialVideoHandler) pageToken(db *gorm.DB, ws uint, id string) (models.FacebookPage, string, error) {
	var p models.FacebookPage
	if !socialNumeric(id) || db.Where("workspace_id=? AND page_id=? AND is_connected=TRUE", ws, id).First(&p).Error != nil {
		return p, "", ae(409, "social_target_unavailable")
	}
	token, err := security.DecryptSecret(p.EncryptedPageToken, (&PostHandler{Cfg: h.Agent.Cfg}).encKey())
	if err != nil || token == "" {
		return p, "", ae(409, "social_target_unavailable")
	}
	return p, token, nil
}

// All requests use fixed official hosts. Provider response bodies, URLs and tokens never enter logs/database errors.
func (h *SocialVideoHandler) provider(ctx context.Context, method, endpoint, token string, body io.Reader, ctype string, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	resp, err := h.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != 408 {
		return errSocialRejected
	}
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("provider rejected: HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
}

type socialGraphResult struct {
	ID         string `json:"id"`
	StatusCode string `json:"status_code"`
	Account    *struct {
		ID       string `json:"id"`
		Username string `json:"username"`
	} `json:"instagram_business_account"`
	Error *struct{} `json:"error"`
}

func (h *SocialVideoHandler) graph(ctx context.Context, method, endpoint, token string, form url.Values) (socialGraphResult, error) {
	var r socialGraphResult
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	err := h.provider(ctx, method, endpoint, token, body, "application/x-www-form-urlencoded", &r)
	if err != nil {
		return r, err
	}
	if r.Error != nil {
		return r, errSocialRejected
	}
	return r, nil
}
func (h *SocialVideoHandler) instagram(ctx context.Context, pageID, token string) (socialTarget, error) {
	r, err := h.graph(ctx, "GET", socialGraph+"/"+pageID+"?fields="+url.QueryEscape("instagram_business_account{id,username}"), token, nil)
	if err != nil || r.Account == nil || !socialNumeric(r.Account.ID) || r.Account.Username == "" {
		return socialTarget{}, ae(409, "social_instagram_unavailable")
	}
	return socialTarget{Channel: "instagram", AccountID: r.Account.ID, AccountName: r.Account.Username, PageID: pageID}, nil
}
func (h *SocialVideoHandler) InstagramCheck(c *gin.Context) {
	if !h.allowed(c) {
		return
	}
	var req struct {
		PageID string `json:"page_id"`
	}
	if !agentBody(c, &req) {
		return
	}
	_, token, err := h.pageToken(h.DB, agentWS(c), req.PageID)
	if err != nil {
		agentFail(c, err)
		return
	}
	t, err := h.instagram(c.Request.Context(), req.PageID, token)
	if err != nil {
		agentFail(c, err)
		return
	}
	c.JSON(200, gin.H{"target": t})
}
func socialTargetStillConnected(db *gorm.DB, ws uint, t socialTarget) bool {
	switch t.Channel {
	case "facebook", "instagram":
		var count int64
		return db.Model(&models.FacebookPage{}).Where("workspace_id=? AND page_id=? AND is_connected=TRUE", ws, t.PageID).Count(&count).Error == nil && count == 1
	case "youtube":
		var count int64
		return db.Model(&models.SocialVideoYouTube{}).Where("workspace_id=? AND channel_id=? AND version=? AND encrypted_refresh<>''", ws, t.AccountID, t.Version).Count(&count).Error == nil && count == 1
	case "tiktok":
		if t.AccountID == "export" {
			return true
		}
		var count int64
		return db.Model(&models.SocialVideoTikTok{}).Where("workspace_id=? AND account_id=? AND version=? AND encrypted_refresh<>''", ws, t.AccountID, t.Version).Count(&count).Error == nil && count == 1
	}
	return false
}
func (h *SocialVideoHandler) resolveTarget(ctx context.Context, ws uint, t socialTarget) (socialTarget, error) {
	switch t.Channel {
	case "facebook", "instagram":
		p, token, err := h.pageToken(h.DB, ws, t.PageID)
		if err != nil {
			return t, err
		}
		if t.Channel == "facebook" {
			return socialTarget{Channel: "facebook", AccountID: p.PageID, AccountName: p.Name, PageID: p.PageID}, nil
		}
		linked, err := h.instagram(ctx, p.PageID, token)
		if err != nil {
			return t, err
		}
		if linked.AccountID != t.AccountID {
			return t, ae(409, "social_target_unavailable")
		}
		return linked, nil
	case "youtube":
		var a models.SocialVideoYouTube
		if h.youtubeConfig() == nil || h.DB.Where("workspace_id=? AND channel_id=? AND version=? AND encrypted_refresh<>''", ws, t.AccountID, t.Version).First(&a).Error != nil {
			return t, ae(409, "social_youtube_unavailable")
		}
		return socialTarget{Channel: "youtube", AccountID: a.ChannelID, AccountName: a.ChannelName, Version: a.Version}, nil
	case "tiktok":
		if t.AccountID == "export" {
			return socialTarget{Channel: "tiktok", AccountID: "export", AccountName: "TikTok"}, nil
		}
		var a models.SocialVideoTikTok
		if h.tiktokConfig() == nil || h.DB.Where("workspace_id=? AND account_id=? AND version=? AND encrypted_refresh<>''", ws, t.AccountID, t.Version).First(&a).Error != nil {
			return t, ae(409, "social_tiktok_unavailable")
		}
		if (t.Direct && !a.CanPublish) || (!t.Direct && a.CanPublish && !a.CanUpload) {
			return t, ae(409, "social_tiktok_unavailable")
		}
		return socialTarget{Channel: "tiktok", Direct: t.Direct, AccountID: a.AccountID, AccountName: a.AccountName, Version: a.Version}, nil
	}
	return t, ae(400, "social_invalid_target")
}
func (h *SocialVideoHandler) eligible(db *gorm.DB, d models.SocialVideoDelivery, r models.SocialVideoRun) (models.SocialVideoPlan, models.AgentCampaign, models.Storefront, models.Product, bool) {
	var plan models.SocialVideoPlan
	var j models.AgentCampaign
	var site models.Storefront
	var p models.Product
	window := time.Hour
	if d.Direct {
		window = 7 * 24 * time.Hour
	}
	if !socialPlanActive(db, d.WorkspaceID, r.PlanRevision) || time.Since(r.Slot) > window || r.Status != "ready" || agentMediaURL(r.VideoURL) == "" {
		return plan, j, site, p, false
	}
	if db.Where("workspace_id=? AND revision=?", d.WorkspaceID, r.PlanRevision).First(&plan).Error != nil || db.Where("id=? AND workspace_id=? AND status=?", r.CampaignID, d.WorkspaceID, "ready").First(&j).Error != nil {
		return plan, j, site, p, false
	}
	if !socialTargetStillConnected(db, d.WorkspaceID, socialTarget{Channel: d.Channel, AccountID: d.AccountID, PageID: d.PageID, Version: d.ConnectionVersion}) {
		return plan, j, site, p, false
	}
	approved := false
	for _, t := range socialTargets(plan) {
		if t.Channel == d.Channel && t.AccountID == d.AccountID && t.PageID == d.PageID && t.Version == d.ConnectionVersion && t.Direct == d.Direct {
			approved = true
		}
	}
	if !approved {
		return plan, j, site, p, false
	}
	site, p, err := agentProduct(db, d.WorkspaceID, j.SiteID, j.ProductID, false)
	v := readAgentCreative(j.CreativeJSON)
	return plan, j, site, p, err == nil && agentPublic(site, p) && agentFingerprint(p) == j.ProductHash && v.VideoGenerated && v.VideoURL == r.VideoURL
}
func (h *SocialVideoHandler) stillEligible(d models.SocialVideoDelivery, r models.SocialVideoRun) bool {
	var count int64
	if h.DB.Model(&models.SocialVideoDelivery{}).Where("id=? AND workspace_id=? AND status=? AND lease_until>?", d.ID, d.WorkspaceID, "sending", time.Now()).Count(&count).Error != nil || count != 1 {
		return false
	}
	_, _, _, _, ok := h.eligible(h.DB, d, r)
	return ok
}
func (h *SocialVideoHandler) deliverOne() bool {
	var d models.SocialVideoDelivery
	q := h.DB.Where("status IN ? AND next_at<=?", []string{"pending", "polling"}, time.Now()).Order("next_at,id").Limit(1).Find(&d)
	if q.Error != nil || q.RowsAffected == 0 {
		return false
	}
	var r models.SocialVideoRun
	var plan models.SocialVideoPlan
	var j models.AgentCampaign
	var site models.Storefront
	var product models.Product
	claimed := false
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if _, e := agentLockedProfile(tx, d.WorkspaceID); e != nil {
			return e
		}
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND status IN ? AND next_at<=?", d.ID, []string{"pending", "polling"}, time.Now()).First(&d).Error; e != nil {
			return e
		}
		if e := tx.Where("id=? AND workspace_id=?", d.RunID, d.WorkspaceID).First(&r).Error; e != nil {
			return e
		}
		var ok bool
		plan, j, site, product, ok = h.eligible(tx, d, r)
		if !ok {
			return tx.Model(&d).Updates(map[string]any{"status": "cancelled", "error_code": "social_paused_or_stale"}).Error
		}
		lease := time.Now().Add(4 * time.Minute)
		d.LeaseUntil = &lease
		d.Status = "sending"
		if e := tx.Save(&d).Error; e != nil {
			return e
		}
		claimed = true
		return nil
	})
	if err != nil {
		return false
	}
	if !claimed {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	status, code, external, container := "failed", "social_provider_failed", "", d.ContainerID
	if !h.stillEligible(d, r) {
		status, code = "cancelled", "social_paused_or_stale"
	} else {
		caption := r.Caption
		if d.Channel == "facebook" || d.Channel == "youtube" {
			link, e := agentProductURL(h.Agent.Cfg, site, product, j.ID, 0)
			if e == nil {
				u, _ := url.Parse(link)
				q := u.Query()
				q.Set("utm_source", d.Channel)
				u.RawQuery = q.Encode()
				caption += "\n\n" + u.String()
			}
		}
		switch d.Channel {
		case "facebook", "instagram":
			_, token, e := h.pageToken(h.DB, d.WorkspaceID, d.PageID)
			if e != nil {
				code = "social_target_unavailable"
				break
			}
			if d.Channel == "facebook" {
				if !h.stillEligible(d, r) {
					status, code = "cancelled", "social_paused_or_stale"
					break
				}
				result, e := h.graph(ctx, "POST", socialGraphVideo+"/"+d.PageID+"/videos", token, url.Values{"file_url": {r.VideoURL}, "description": {caption}})
				if e == nil && socialNumeric(result.ID) {
					status, code, external = "submitted", "", result.ID
				} else {
					status, code = submissionFailure(e)
				}
			} else {
				linked, e := h.instagram(ctx, d.PageID, token)
				if e != nil || linked.AccountID != d.AccountID {
					code = "social_instagram_unavailable"
					break
				}
				if !h.stillEligible(d, r) {
					status, code = "cancelled", "social_paused_or_stale"
					break
				}
				if container == "" {
					result, e := h.graph(ctx, "POST", socialGraph+"/"+d.AccountID+"/media", token, url.Values{"media_type": {"REELS"}, "video_url": {r.VideoURL}, "caption": {cutRunes(caption, 2100)}, "share_to_feed": {"true"}})
					if e == nil && socialNumeric(result.ID) {
						status, code, container = "polling", "", result.ID
					} else {
						status, code = submissionFailure(e)
					}
				} else {
					if !socialNumeric(container) {
						break
					}
					result, e := h.graph(ctx, "GET", socialGraph+"/"+container+"?fields=status_code", token, nil)
					if e != nil || result.StatusCode == "IN_PROGRESS" {
						if d.Polls < 25 {
							status, code = "polling", ""
						} else {
							code = "social_instagram_timeout"
						}
					} else if result.StatusCode == "FINISHED" {
						if !h.stillEligible(d, r) {
							status, code = "cancelled", "social_paused_or_stale"
							break
						}
						published, e := h.graph(ctx, "POST", socialGraph+"/"+d.AccountID+"/media_publish", token, url.Values{"creation_id": {container}})
						if e == nil && socialNumeric(published.ID) {
							status, code, external = "published", "", published.ID
						} else {
							status, code = submissionFailure(e)
						}
					} else {
						code = "social_instagram_failed"
					}
				}
			}
		case "youtube":
			status, code, external = h.youtubePublish(ctx, d, r, plan, j, caption)
		case "tiktok":
			status, code, external, container = h.tiktokDraft(ctx, d, r)
		}
	}
	// Fence this specific claim; after a crash we never claim an uncertain submission again.
	fields := map[string]any{"status": status, "error_code": code, "external_id": external, "container_id": container, "lease_until": nil, "polls": gorm.Expr("polls+1"), "next_at": time.Now().Add(time.Minute)}
	h.DB.Model(&models.SocialVideoDelivery{}).Where("id=? AND workspace_id=? AND status=? AND lease_until=?", d.ID, d.WorkspaceID, "sending", *d.LeaseUntil).Updates(fields)
	return true
}
func (h *SocialVideoHandler) videoBytes(ctx context.Context, r models.SocialVideoRun) ([]byte, error) {
	store := agentCreativeStore(h.Agent.Cfg)
	if store == nil {
		return nil, errors.New("storage unavailable")
	}
	prefix := fmt.Sprintf("agent/%d/%d/", r.WorkspaceID, r.CampaignID)
	key := strings.TrimPrefix(r.VideoURL, strings.TrimRight(store.PublicBase, "/")+"/")
	if !strings.HasPrefix(key, prefix) || !strings.HasSuffix(key, ".mp4") || strings.Contains(key, "..") {
		return nil, errors.New("invalid video key")
	}
	// Storage API is signed and fixed by operator configuration. No user-supplied downloads.
	b, e := store.Get(ctx, key)
	if e != nil || len(b) == 0 || len(b) > 30<<20 {
		return nil, errors.New("video unavailable")
	}
	return b, nil
}
func (h *SocialVideoHandler) Download(c *gin.Context) {
	if !h.allowed(c) {
		return
	}
	id, err := agentID(c)
	if err != nil {
		agentFail(c, err)
		return
	}
	var r models.SocialVideoRun
	if h.DB.Where("id=? AND workspace_id=? AND status=?", id, agentWS(c), "ready").First(&r).Error != nil {
		agentFail(c, ae(404, "resource_not_found"))
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 45*time.Second)
	defer cancel()
	b, err := h.videoBytes(ctx, r)
	if err != nil {
		agentFail(c, ae(409, "social_video_missing"))
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=pagepilot-video-%d.mp4", r.ID))
	c.Header("Cache-Control", "no-store")
	c.Data(200, "video/mp4", b)
}
func youtubeMultipart(j models.AgentCampaign, caption, privacy string, video []byte) (*bytes.Buffer, string, error) {
	// Shorts are identified by YouTube from the vertical video dimensions and duration, not a separate API.
	v := readAgentCreative(j.CreativeJSON)
	raw, err := json.Marshal(map[string]any{"snippet": map[string]any{"title": cutRunes(j.ProductName, 90), "description": cutRunes(caption, 4500), "categoryId": "22"}, "status": map[string]any{"privacyStatus": privacy, "selfDeclaredMadeForKids": false, "containsSyntheticMedia": v.AIVideo || v.Narrated}})
	if err != nil {
		return nil, "", err
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	head := make(textproto.MIMEHeader)
	head.Set("Content-Type", "application/json; charset=UTF-8")
	part, e := w.CreatePart(head)
	if e != nil {
		return nil, "", e
	}
	if _, e = part.Write(raw); e != nil {
		return nil, "", e
	}
	head = make(textproto.MIMEHeader)
	head.Set("Content-Type", "video/mp4")
	part, e = w.CreatePart(head)
	if e != nil {
		return nil, "", e
	}
	if _, e = part.Write(video); e != nil {
		return nil, "", e
	}
	if e = w.Close(); e != nil {
		return nil, "", e
	}
	return &buf, "multipart/related; boundary=" + w.Boundary(), nil
}
func (h *SocialVideoHandler) youtubePublish(ctx context.Context, d models.SocialVideoDelivery, r models.SocialVideoRun, plan models.SocialVideoPlan, j models.AgentCampaign, caption string) (string, string, string) {
	token, err := h.youtubeAccess(ctx, d.WorkspaceID, d.AccountID, d.ConnectionVersion)
	if err != nil {
		return "failed", "social_youtube_unavailable", ""
	}
	b, err := h.videoBytes(ctx, r)
	if err != nil {
		return "failed", "social_video_missing", ""
	}
	body, ctype, err := youtubeMultipart(j, caption, plan.YouTubePrivacy, b)
	if err != nil {
		return "failed", "social_provider_failed", ""
	}
	if !h.stillEligible(d, r) {
		return "cancelled", "social_paused_or_stale", ""
	}
	var result struct {
		ID string `json:"id"`
	}
	err = h.provider(ctx, "POST", "https://www.googleapis.com/upload/youtube/v3/videos?uploadType=multipart&part=snippet,status", token, body, ctype, &result)
	if err != nil || result.ID == "" {
		state, reason := submissionFailure(err)
		return state, reason, ""
	}
	return "submitted", "", result.ID
}
