package handlers

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"fb-multipage-crm/internal/models"
	"github.com/gin-gonic/gin"
)

const agentGeminiBase = "https://generativelanguage.googleapis.com/v1beta"

func (h *AgentHandler) generativeAvailable() bool {
	store := agentCreativeStore(h.Cfg)
	return envAgentFlag("PAGEPILOT_AGENT_AI_MEDIA_ENABLED") && store != nil &&
		agentMediaURL(store.PublicBase) != "" && strings.TrimSpace(os.Getenv("GEMINI_IMAGE_API_KEY")) != "" &&
		strings.TrimSpace(os.Getenv("AI_IMAGE_MODEL")) != "" && videoAIKey() != ""
}

// Một yêu cầu tạo ảnh, không chuyển model hay tự thử lại khi không rõ nhà cung cấp đã tính phí.
func agentGeminiImage(ctx context.Context, client *http.Client, base, model, key string, ref []byte) ([]byte, error) {
	body, _ := json.Marshal(map[string]any{
		"contents": []any{map[string]any{"parts": []any{
			map[string]any{"inline_data": map[string]string{"mime_type": "image/jpeg", "data": base64.StdEncoding.EncodeToString(ref)}},
			map[string]string{"text": "Create a polished square commercial product photograph from the reference. Preserve the exact product geometry, colors, packaging and labels. Clean studio backdrop and realistic lighting. No new text, claims, logos or prices."},
		}}},
		"generationConfig": map[string]any{"responseModalities": []string{"TEXT", "IMAGE"}},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/models/"+url.PathEscape(model)+":generateContent", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", key)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("image provider status %d", resp.StatusCode)
	}
	var result struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Thought    bool
					InlineData struct{ Data string }
				}
			}
		}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 24<<20)).Decode(&result); err != nil {
		return nil, err
	}
	for _, c := range result.Candidates {
		for _, p := range c.Content.Parts {
			if !p.Thought && p.InlineData.Data != "" {
				b, err := base64.StdEncoding.DecodeString(p.InlineData.Data)
				if err != nil {
					return nil, err
				}
				if _, err := decodeCreativePhoto(b); err != nil {
					return nil, err
				}
				return b, nil
			}
		}
	}
	return nil, fmt.Errorf("no image")
}

// Fencing bền vững: mỗi chiến dịch chỉ được khởi tạo một lần, kể cả crash/Retry.
func (h *AgentHandler) reserveGenerative(job models.AgentCampaign) bool {
	res := h.DB.Model(&models.AgentCampaign{}).Where("id = ? AND workspace_id = ? AND status = ? AND attempts = ? AND generative_enabled = TRUE AND generative_started = FALSE AND lease_until > ?", job.ID, job.WorkspaceID, "generating", job.Attempts, time.Now()).Update("generative_started", true)
	return res.Error == nil && res.RowsAffected == 1
}

// Giữ sản phẩm gốc/dựng FFmpeg nếu AI lỗi; chỉ gửi ảnh công khai của sản phẩm, không gửi dữ liệu khách hàng.
func (h *AgentHandler) enhanceCreative(ctx context.Context, job models.AgentCampaign, p models.Product, v *agentCreative, keys *[]string) {
	v.AIWarning = "generative_unavailable"
	if !h.generativeAvailable() || h.paused(job) {
		return
	}
	var ref bytes.Buffer
	for _, m := range p.Media {
		raw := m.URL
		if m.Type != "image" {
			raw = m.Poster
		}
		if raw == "" {
			continue
		}
		data, err := h.creativeSource(p, raw)
		if err != nil {
			continue
		}
		img, err := decodeCreativePhoto(data)
		if err != nil {
			continue
		}
		if jpeg.Encode(&ref, creativeFrame(img, 768, 768), &jpeg.Options{Quality: 85}) == nil {
			break
		}
		ref.Reset()
	}
	if ref.Len() == 0 {
		v.AIWarning = "creative_no_photos"
		return
	}
	if ctx.Err() != nil || h.paused(job) || !h.generativeAvailable() {
		return
	}
	if !h.reserveGenerative(job) {
		v.AIWarning = "generative_not_retried"
		return
	}

	store := agentCreativeStore(h.Cfg)
	prefix := fmt.Sprintf("agent/%d/%d/%s-ai", job.WorkspaceID, job.ID, randomKeyPart())
	// Bỏ thành phẩm local đã được thay thế; giữ nguyên khi AI lỗi.
	replace := func(ext, key string) {
		for i := 0; i < len(*keys); i++ {
			if strings.HasSuffix((*keys)[i], ext) {
				h.removeCreative([]string{(*keys)[i]})
				*keys = append((*keys)[:i], (*keys)[i+1:]...)
				break
			}
		}
		*keys = append(*keys, key)
	}
	v.AIWarning = "generative_partial"
	imageCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	client := &http.Client{Timeout: 90 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	data, err := agentGeminiImage(imageCtx, client, agentGeminiBase, strings.TrimSpace(os.Getenv("AI_IMAGE_MODEL")), strings.TrimSpace(os.Getenv("GEMINI_IMAGE_API_KEY")), ref.Bytes())
	if err == nil && !h.paused(job) && h.generativeAvailable() {
		if img, err := decodeCreativePhoto(data); err == nil {
			var out bytes.Buffer
			if jpeg.Encode(&out, img, &jpeg.Options{Quality: 90}) == nil {
				key := prefix + ".jpg"
				if store.Put(imageCtx, key, "image/jpeg", bytes.NewReader(out.Bytes()), int64(out.Len())) == nil {
					replace(".jpg", key)
					v.ImageURL = store.PublicURL(key)
					v.ImageGenerated = true
					v.AIImage = true
				}
			}
		}
	}
	cancel()
	if ctx.Err() != nil || h.paused(job) || !h.generativeAvailable() {
		return
	}
	dir, err := os.MkdirTemp("", "agent-ai-video-")
	if err != nil {
		return
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "scene.mp4")
	adapter := &VideoHandler{aiBase: agentGeminiBase, aiWait: 5 * time.Second}
	req := aiClipReq{Ratio: "9:16", Seconds: 8, Image: base64.StdEncoding.EncodeToString(ref.Bytes())}
	if err := adapter.omniVideo(ctx, "Create a short silent vertical studio product showcase from the reference. Slow camera movement. Keep exact product geometry, colors, packaging and labels. No text, claims, music or audio.", req, "image/jpeg", path); err != nil {
		return
	}
	if ctx.Err() != nil || h.paused(job) || !h.generativeAvailable() || !validVideoFile(path) {
		return
	}
	// Loại bỏ audio do model có thể tự sinh, không dùng nhạc ngoài.
	silent := filepath.Join(dir, "silent.mp4")
	if err := agentSilentVideo(ctx, path, silent); err != nil {
		return
	}
	f, err := os.Open(silent)
	if err != nil {
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() > videoMaxClipBytes {
		return
	}
	key := prefix + ".mp4"
	if store.Put(ctx, key, "video/mp4", f, st.Size()) == nil {
		replace(".mp4", key)
		v.VideoURL = store.PublicURL(key)
		v.VideoGenerated = true
		v.AIVideo = true
	}
	if v.AIImage && v.AIVideo {
		v.AIWarning = ""
	}
}

// Chỉ số ghi nhận theo UTM và phiên còn lưu; không phải doanh thu nhân quả hoặc ROAS.
type agentMetrics struct {
	Visits        int64 `json:"visits"`
	CartSessions  int64 `json:"cart_sessions"`
	OrderSessions int64 `json:"order_sessions"`
	Orders        int64 `json:"orders"`
	PaidOrders    int64 `json:"paid_orders"`
	OrderValue    int64 `json:"order_value"`
	PaidValue     int64 `json:"paid_value"`
}

func (h *AgentHandler) Metrics(c *gin.Context) {
	if !h.ready {
		agentFail(c, ae(503, "agent_disabled"))
		return
	}
	id, err := agentID(c)
	if err != nil {
		agentFail(c, err)
		return
	}
	ws := agentWS(c)
	var job models.AgentCampaign
	if h.DB.Where("id = ? AND workspace_id = ?", id, ws).First(&job).Error != nil {
		agentFail(c, ae(404, "resource_not_found"))
		return
	}
	var site models.Storefront
	if h.DB.Where("id = ? AND user_id = ?", job.SiteID, ws).First(&site).Error != nil {
		agentFail(c, ae(404, "resource_not_found"))
		return
	}
	if job.ApprovedAt == nil {
		c.JSON(200, gin.H{"metrics": nil})
		return
	}
	m, err := h.campaignMetrics(job)
	if err != nil {
		agentFail(c, err)
		return
	}
	c.JSON(200, gin.H{"metrics": m})
}

func (h *AgentHandler) campaignMetrics(job models.AgentCampaign) (agentMetrics, error) {
	var m agentMetrics
	if job.ApprovedAt == nil {
		return m, nil
	}
	err := h.DB.Raw(`WITH visits AS (
 SELECT sid, stage FROM store_sessions WHERE storefront_id = ? AND source = 'facebook' AND campaign = ? AND started_at >= ?
), orders AS (
 SELECT o.track_sid, o.total, o.payment_status FROM shop_orders o JOIN visits v ON v.sid = o.track_sid
 WHERE o.storefront_id = ? AND o.user_id = ? AND o.created_at >= ? AND o.status <> 'cancelled'
)
SELECT (SELECT count(*) FROM visits) AS visits,
 (SELECT count(*) FROM visits WHERE stage >= ?) AS cart_sessions,
 count(DISTINCT track_sid) AS order_sessions, count(*) AS orders,
 count(*) FILTER (WHERE payment_status = 'paid') AS paid_orders,
 coalesce(sum(total),0) AS order_value, coalesce(sum(total) FILTER (WHERE payment_status = 'paid'),0) AS paid_value
 FROM orders`, job.SiteID, fmt.Sprintf("agent_%d", job.ID), *job.ApprovedAt, job.SiteID, job.WorkspaceID, *job.ApprovedAt, stageAddToCart).Scan(&m).Error
	return m, err
}

func agentSilentVideo(ctx context.Context, src, dst string) error {
	return exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-y", "-i", src, "-map", "0:v:0", "-an", "-c:v", "copy", "-movflags", "+faststart", dst).Run()
}
