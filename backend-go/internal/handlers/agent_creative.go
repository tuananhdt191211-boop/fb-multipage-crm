package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"fb-multipage-crm/internal/config"
	"fb-multipage-crm/internal/models"
	"fb-multipage-crm/internal/storage"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

type agentCreative struct {
 StudioLanguage string `json:"studio_language,omitempty"`
 TikTokURL string `json:"tiktok_url,omitempty"`
	ImageURL       string `json:"image_url,omitempty"`
	VideoURL       string `json:"video_url,omitempty"`
	ImageGenerated bool   `json:"image_generated"`
	VideoGenerated bool   `json:"video_generated"`
	AIImage bool `json:"ai_image"`
 AIVideo bool `json:"ai_video"`
 AIWarning string `json:"ai_warning,omitempty"`
 Warning        string `json:"warning,omitempty"`
 BusinessVideo bool `json:"business_video,omitempty"`
 Narrated bool `json:"narrated,omitempty"`
 VoiceWarning string `json:"voice_warning,omitempty"`
}

func readAgentCreative(raw string) agentCreative {
	var v agentCreative
	_ = json.Unmarshal([]byte(raw), &v)
	return v
}

func agentCreativeStore(cfg *config.Config) *storage.S3 {
	if cfg == nil {
		return nil
	}
	return storage.New(storage.Config{Endpoint: cfg.S3Endpoint, Region: cfg.S3Region, Bucket: cfg.S3Bucket,
		AccessKey: cfg.S3AccessKey, SecretKey: cfg.S3SecretKey, PublicBase: cfg.S3PublicBase})
}

func agentMediaURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || checkFetchURL(u) != nil {
		return ""
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil && isBlockedIP(ip) {
		return ""
	}
	return u.String()
}

func (v agentCreative) media(kind string) (string, bool) {
	switch kind {
	case "none":
		return "", true
	case "image":
		return v.ImageURL, v.ImageURL != "" && agentMediaURL(v.ImageURL) != ""
	case "video":
		return v.VideoURL, v.VideoURL != "" && agentMediaURL(v.VideoURL) != ""
	default:
		return "", false
	}
}

// Chỉ tải ảnh đã có trong sản phẩm thuộc workspace. URL thư viện nội bộ phải
// khớp cả website lẫn chủ sở hữu; các nguồn khác đi qua bộ chặn SSRF chung.
func (h *AgentHandler) creativeSource(p models.Product, raw string) ([]byte, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	const prefix = "/api/v1/storefront/media/"
	if strings.HasPrefix(u.Path, prefix) {
		id, err := strconv.ParseUint(strings.TrimPrefix(u.Path, prefix), 10, 64)
		if err != nil || id == 0 {
			return nil, errors.New("invalid media")
		}
		var m SiteMedia
		if err = h.DB.Where("id = ? AND user_id = ? AND storefront_id = ? AND kind = ? AND size <= ?", id, p.UserID, p.StorefrontID, "image", maxSiteMediaBytes).First(&m).Error; err != nil {
			return nil, err
		}
		if len(m.Data) > 0 && len(m.Data) <= maxSiteMediaBytes {
			return m.Data, nil
		}
		raw = m.URL
	}
	if agentMediaURL(raw) == "" {
		return nil, errors.New("invalid media")
	}
	data, _, _, err := fetchLimited(newSafeHTTPClient(8*time.Second), raw, maxSiteMediaBytes, nil)
	return data, err
}

func decodeCreativePhoto(data []byte) (image.Image, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 6000 || cfg.Height > 6000 || int64(cfg.Width)*int64(cfg.Height) > 16000000 {
		return nil, errors.New("unsupported image")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	return img, err
}

// Khung quảng cáo giữ nguyên hình dáng sản phẩm, không cắt mất ảnh hay bịa chi tiết.
func creativeFrame(src image.Image, w, h int) image.Image {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.RGBA{246, 247, 248, 255}}, image.Point{}, draw.Src)
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return dst
	}
	roomW, roomH := w-80, h-120
	tw, th := roomW, sh*roomW/sw
	if th > roomH {
		th = roomH
		tw = sw * roomH / sh
	}
	if tw < 1 {
		tw = 1
	}
	if th < 1 {
		th = 1
	}
	x0, y0 := (w-tw)/2, (h-th)/2
	// Khung trung tính, không thay đổi màu hoặc chi tiết sản phẩm.
	xdraw.CatmullRom.Scale(dst, image.Rect(x0, y0, x0+tw, y0+th), src, b, draw.Over, nil)
	return dst
}

// Chỉ ffmpeg đọc các JPEG do server tạo, không bao giờ đưa URL hoặc file gốc cho ffmpeg.
func renderCreativeVideo(ctx context.Context, photos []image.Image, dir string) (string, error) {
	if len(photos) == 0 || len(photos) > 3 {
		return "", errors.New("no photos")
	}
	var list strings.Builder
	for i, img := range photos {
		name := fmt.Sprintf("frame-%d.jpg", i)
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			return "", err
		}
		err = jpeg.Encode(f, creativeFrame(img, 720, 1280), &jpeg.Options{Quality: 86})
		closeErr := f.Close()
		if err != nil {
			return "", err
		}
		if closeErr != nil {
			return "", closeErr
		}
		fmt.Fprintf(&list, "file '%s'\nduration 3\n", name)
	}
	fmt.Fprintf(&list, "file 'frame-%d.jpg'\n", len(photos)-1)
	if err := os.WriteFile(filepath.Join(dir, "frames.txt"), []byte(list.String()), 0600); err != nil {
		return "", err
	}
	out := filepath.Join(dir, "creative.mp4")
	cmd := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-loglevel", "error", "-protocol_whitelist", "file", "-f", "concat", "-safe", "1", "-i", filepath.Join(dir, "frames.txt"), "-t", strconv.Itoa(3*len(photos)), "-vf", "fps=24,format=yuv420p", "-c:v", "libx264", "-preset", "veryfast", "-crf", "25", "-threads", "1", "-an", "-movflags", "+faststart", "-y", out)
	if err := cmd.Run(); err != nil {
		return "", err
	}
	info, err := os.Stat(out)
	if err != nil || info.Size() <= 0 || info.Size() > 12<<20 {
		return "", errors.New("invalid video")
	}
	return out, nil
}

func (h *AgentHandler) buildCreative(ctx context.Context, job models.AgentCampaign, p models.Product) (agentCreative, []string) {
	return h.buildCreativeWithStudio(ctx,job,p,nil)
}
func (h *AgentHandler) buildCreativeWithStudio(ctx context.Context,job models.AgentCampaign,p models.Product,studio *studioScenePlan)(agentCreative,[]string){
 v := agentCreative{}
 var keys []string
	var sources []string
	seen := map[string]bool{}
	for _, m := range p.Media {
		if m.Type == "video" && v.VideoURL == "" {
			v.VideoURL = agentMediaURL(m.URL)
		}
		raw := m.URL
		if m.Type != "image" {
			raw = m.Poster
		}
		if raw == "" || seen[raw] {
			continue
		}
		seen[raw] = true
		if v.ImageURL == "" {
			v.ImageURL = agentMediaURL(raw)
		}
		if len(sources) < 3 {
			sources = append(sources, raw)
		}
	}
	store := agentCreativeStore(h.Cfg)
	if store == nil {
		v.Warning = "creative_storage_missing"
		return v, keys
	}
	if agentMediaURL(store.PublicBase) == "" {
		v.Warning = "creative_storage_missing"
		return v, keys
	}
	var photos []image.Image
	for _, raw := range sources {
		if ctx.Err() != nil || h.paused(job) {
			break
		}
		if data, err := h.creativeSource(p, raw); err == nil {
			if img, err := decodeCreativePhoto(data); err == nil {
				photos = append(photos, img)
			}
		}
	}
	if len(photos) == 0 {
		v.Warning = "creative_no_photos"
		return v, keys
	}
	if ctx.Err() != nil || h.paused(job) {
		return v, keys
	}
	prefix := fmt.Sprintf("agent/%d/%d/%s", job.WorkspaceID, job.ID, randomKeyPart())
	var photo bytes.Buffer
	if err := jpeg.Encode(&photo, creativeFrame(photos[0], 1080, 1080), &jpeg.Options{Quality: 88}); err == nil {
		key := prefix + ".jpg"
		if err := store.Put(ctx, key, "image/jpeg", bytes.NewReader(photo.Bytes()), int64(photo.Len())); err == nil {
			v.ImageURL = store.PublicURL(key)
			v.ImageGenerated = true
			keys = append(keys, key)
		} else {
			v.Warning = "creative_upload_failed"
		}
	}
	if ctx.Err() != nil || h.paused(job) {
		return v, keys
	}
	dir, err := os.MkdirTemp("", "pagepilot-creative-")
	if err != nil {
		v.Warning = "creative_video_failed"
		return v, keys
	}
	defer os.RemoveAll(dir)
	var path string
 if studio!=nil {
 path,err=h.renderAgentStudio(ctx,job,photos,dir,studio)
 if err!=nil {v.Warning=err.Error();return v,keys}
 v.BusinessVideo=true
 v.StudioLanguage=studio.language
 v.Narrated=studio.narrate
 }else if plan,task,ok:=h.businessMediaPlan(job);ok && !plan.Generative {
  var script string
  path,script,err=renderBusinessVideo(ctx,photos,dir,plan.Format,p.Name)
  if err==nil{
   v.BusinessVideo=true
   if plan.Narration {
    if voiced,e:=h.businessVoice(ctx,job,task,script,path,dir);e==nil{path=voiced;v.Narrated=true}else{v.VoiceWarning="business_voice_unavailable"}
   }
  }
 }else if strings.HasPrefix(job.RequestKey,socialPrefix) {
 path,_,err=renderBusinessVideo(ctx,photos,dir,"9:16",p.Name)
 if err==nil {v.BusinessVideo=true}
 }else{path,err=renderCreativeVideo(ctx,photos,dir)}
	if err != nil {
		v.Warning = "creative_video_failed"
		return v, keys
	}
	f, err := os.Open(path)
	if err != nil {
		v.Warning = "creative_video_failed"
		return v, keys
	}
	defer f.Close()
	size, err := f.Stat()
	if err != nil {
		v.Warning = "creative_video_failed"
		return v, keys
	}
	key := prefix + ".mp4"
	if ctx.Err() != nil || h.paused(job) {
		return v, keys
	}
	if err := store.Put(ctx, key, "video/mp4", f, size.Size()); err != nil {
		v.Warning = "creative_upload_failed"
		return v, keys
	}
	v.VideoURL = store.PublicURL(key)
	v.VideoGenerated = true
 keys = append(keys, key)
 if studio!=nil {v.TikTokURL=v.VideoURL} else if strings.HasPrefix(job.RequestKey,socialPrefix) && !h.paused(job) {
  var n int64
  if h.DB.Table("social_video_deliveries AS d").Joins("JOIN social_video_runs AS r ON r.id=d.run_id AND r.workspace_id=d.workspace_id").Where("r.campaign_id=? AND r.workspace_id=? AND d.channel=? AND d.account_id<>?",job.ID,job.WorkspaceID,"tiktok","export").Count(&n).Error==nil && n>0 {
   if path,e:=renderCreativeVideo(ctx,photos,dir);e==nil{
    if data,e:=os.ReadFile(path);e==nil && !h.paused(job){
     k:=prefix+"-clean.mp4"
     if store.Put(ctx,k,"video/mp4",bytes.NewReader(data),int64(len(data)))==nil {v.TikTokURL=store.PublicURL(k);keys=append(keys,k)}
    }
   }
  }
 }
	return v, keys
}

func (h *AgentHandler) removeCreative(keys []string) {
	store := agentCreativeStore(h.Cfg)
	if store == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for _, key := range keys {
		_ = store.Delete(ctx, key)
	}
}
