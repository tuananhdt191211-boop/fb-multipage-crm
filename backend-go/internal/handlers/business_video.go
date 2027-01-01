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
	"image/jpeg"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"fb-multipage-crm/internal/models"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

func businessFormat(v string) bool { return v == "9:16" || v == "1:1" || v == "16:9" }
func speechConfig(ai *AIHandler) (string, string) {
	var cfg SystemAIConfig
	if ai.DB != nil && ai.DB.Select("provider", "profiles").First(&cfg, 1).Error == nil {
		p := cfg.profileMap()[cfg.Provider]
		if p.TTSModel != "" && p.TTSVoice != "" {
			return p.TTSModel, p.TTSVoice
		}
	}
	return strings.TrimSpace(os.Getenv("PAGEPILOT_BUSINESS_TTS_MODEL")), strings.TrimSpace(os.Getenv("PAGEPILOT_BUSINESS_TTS_VOICE"))
}
func businessTTSAvailable(h *AgentHandler) bool {
	if h == nil || h.AI == nil || h.AI.HTTPClient == nil {
		return false
	}
	model, voice := speechConfig(h.AI)
	if model == "" || voice == "" {
		return false
	}
	_, keys, _ := h.AI.resolveAIConfig()
	return len(keys) > 0
}
func businessDimensions(format string) (int, int) {
	switch format {
	case "1:1":
		return 720, 720
	case "16:9":
		return 1280, 720
	default:
		return 720, 1280
	}
}
func businessLines(text string, face font.Face, limit int, maxLines int) []string {
	words := strings.Fields(text)
	out := []string{}
	line := ""
	for _, word := range words {
		if len(out) >= maxLines {
			break
		}
		if len([]rune(word)) > 60 {
			word = string([]rune(word)[:60])
		}
		candidate := strings.TrimSpace(line + " " + word)
		if font.MeasureString(face, candidate).Ceil() > limit && line != "" {
			out = append(out, line)
			line = word
		} else {
			line = candidate
		}
	}
	if len(out) < maxLines && line != "" {
		out = append(out, line)
	}
	return out
}
func businessText(dst *image.RGBA, face font.Face, text string, x, y, w, lines int, col color.Color) {
	d := font.Drawer{Dst: dst, Src: image.NewUniform(col), Face: face}
	for _, v := range businessLines(text, face, w, lines) {
		// hard clip long single words to the available canvas.
		r := []rune(v)
		for len(r) > 0 && font.MeasureString(face, string(r)).Ceil() > w {
			r = r[:len(r)-1]
		}
		d.Dot = fixed.P(x, y)
		d.DrawString(string(r))
		y += face.Metrics().Height.Ceil() + 3
	}
}
func renderBusinessVideo(ctx context.Context, photos []image.Image, dir, format, name string) (string, string, error) {
	if len(photos) == 0 || !businessFormat(format) {
		return "", "", errors.New("business video unavailable")
	}
	w, h := businessDimensions(format)
	f, err := opentype.Parse(goregular.TTF)
	if err != nil {
		return "", "", err
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: 34, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return "", "", err
	}
	defer face.Close()
	small, err := opentype.NewFace(f, &opentype.FaceOptions{Size: 24, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return "", "", err
	}
	defer small.Close()
	captions := []string{"Khám phá " + name, "Xem chi tiết sản phẩm", "Xem giá và phân loại trên website"}
	var list strings.Builder
	for i, caption := range captions {
		frame := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(frame, frame.Bounds(), image.NewUniform(color.RGBA{248, 250, 248, 255}), image.Point{}, draw.Src)
		pic := creativeFrame(photos[i%len(photos)], w, h-230)
		xdraw.CatmullRom.Scale(frame, image.Rect(0, 45, w, h-185), pic, pic.Bounds(), draw.Src, nil)
		draw.Draw(frame, image.Rect(0, h-180, w, h), image.NewUniform(color.RGBA{5, 79, 63, 255}), image.Point{}, draw.Src)
		businessText(frame, face, caption, 28, h-126, w-56, 2, color.White)
		businessText(frame, small, name, 28, h-34, w-56, 1, color.White)
		path := filepath.Join(dir, fmt.Sprintf("scene-%d.jpg", i))
		file, e := os.Create(path)
		if e != nil {
			return "", "", e
		}
		e = jpeg.Encode(file, frame, &jpeg.Options{Quality: 87})
		file.Close()
		if e != nil {
			return "", "", e
		}
		fmt.Fprintf(&list, "file 'scene-%d.jpg'\nduration 4\n", i)
	}
	list.WriteString("file 'scene-2.jpg'\n")
	if err = os.WriteFile(filepath.Join(dir, "business-frames.txt"), []byte(list.String()), 0600); err != nil {
		return "", "", err
	}
	out := filepath.Join(dir, "business.mp4")
	cmd := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-loglevel", "error", "-protocol_whitelist", "file", "-f", "concat", "-safe", "1", "-i", filepath.Join(dir, "business-frames.txt"), "-t", "12", "-vf", "fps=24,format=yuv420p", "-c:v", "libx264", "-preset", "veryfast", "-crf", "25", "-threads", "1", "-an", "-movflags", "+faststart", "-y", out)
	if err = cmd.Run(); err != nil {
		return "", "", err
	}
	info, err := os.Stat(out)
	if err != nil || info.Size() <= 0 || info.Size() > 12<<20 {
		return "", "", errors.New("invalid business video")
	}
	return out, strings.Join(captions, ". ") + ".", nil
}

// Optional compatible speech endpoint using the configured provider. Never retries or follows redirects.
func (h *AgentHandler) businessVoice(ctx context.Context, job models.AgentCampaign, task models.BusinessTask, script, video, dir string) (string, error) {
	if !businessTTSAvailable(h) || h.paused(job) {
		return "", errors.New("voice unavailable")
	}
	// Fencing: even a worker retry cannot automatically make a second billable speech request.
	q := h.DB.Model(&models.BusinessTask{}).Where("id=? AND workspace_id=? AND campaign_id=? AND narration_started=FALSE", task.ID, job.WorkspaceID, job.ID).Update("narration_started", true)
	if q.Error != nil || q.RowsAffected != 1 {
		return "", errors.New("voice already attempted")
	}
	audio, err := speechMP3(ctx, h.AI, script)
	if err != nil {
		return "", err
	}
	file := filepath.Join(dir, "voice.mp3")
	if err = os.WriteFile(file, audio, 0600); err != nil {
		return "", err
	}
	out := filepath.Join(dir, "voiced.mp4")
	cmd := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-loglevel", "error", "-protocol_whitelist", "file", "-i", video, "-protocol_whitelist", "file", "-i", file, "-map", "0:v:0", "-map", "1:a:0", "-af", "apad", "-c:v", "copy", "-c:a", "aac", "-t", "12", "-movflags", "+faststart", "-y", out)
	if err = cmd.Run(); err != nil {
		return "", err
	}
	info, err := os.Stat(out)
	if err != nil || info.Size() <= 0 || info.Size() > 12<<20 {
		return "", errors.New("invalid voiced video")
	}
	return out, nil
}
func (h *AgentHandler) businessMediaPlan(job models.AgentCampaign) (models.BusinessPlan, models.BusinessTask, bool) {
	var p models.BusinessPlan
	var t models.BusinessTask
	if !strings.HasPrefix(job.RequestKey, "business-task-") {
		return p, t, false
	}
	if h.DB.Where("campaign_id=? AND workspace_id=?", job.ID, job.WorkspaceID).First(&t).Error != nil {
		return p, t, false
	}
	if h.DB.Where("id=? AND workspace_id=?", t.PlanID, job.WorkspaceID).First(&p).Error != nil {
		return p, t, false
	}
	return p, t, true
}

func speechMP3(ctx context.Context, ai *AIHandler, script string) ([]byte, error) {
	return speechLocalized(ctx, ai, script, "")
}
func speechLocalized(ctx context.Context, ai *AIHandler, script, language string) ([]byte, error) {
	model, voice := speechConfig(ai)
	if model == "" || voice == "" {
		return nil, errors.New("voice unavailable")
	}
	if language != "" {
		if override := strings.TrimSpace(os.Getenv("PAGEPILOT_BUSINESS_TTS_VOICE_" + strings.ToUpper(language))); override != "" {
			voice = override
		}
	}
	base, keys, _ := ai.resolveAIConfig()
	if len(keys) == 0 {
		return nil, errors.New("voice unavailable")
	}
	body, _ := json.Marshal(map[string]string{"model": model, "voice": voice, "input": cutRunes(script, 600), "response_format": "mp3"})
	return postSpeech(ctx, ai.HTTPClient, strings.TrimRight(base, "/")+"/audio/speech", keys[0], body)
}

func validVoice(voice string, enabled bool) bool {
	return voice == "" || (enabled && (voice == "omni-female" || voice == "omni-male" || isMacVoice(voice)))
}

func omniConfig() (string, string) {
	raw := strings.TrimSpace(os.Getenv("PAGEPILOT_OMNIVOICE_URL"))
	token := strings.TrimSpace(os.Getenv("PAGEPILOT_OMNIVOICE_TOKEN"))
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(token) < 32 || (u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost"))) {
		return "", ""
	}
	return strings.TrimRight(raw, "/") + "/v1/audio/speech", token
}
func omniReady() bool { endpoint, _ := omniConfig(); return endpoint != "" }
func voiceReady(h *AgentHandler, ws uint, voice string) bool {
	if isMacVoice(voice) {
		return macOnline(ws)
	}
	if voice == "" {
		return businessTTSAvailable(h)
	}
	return validVoice(voice, true) && omniReady()
}

// Separate credentials and destination. Never fall back to a different provider.
func selectedSpeech(ctx context.Context, ai *AIHandler, ws uint, text, lang, voice string) ([]byte, error) {
	if isMacVoice(voice) {
		return requestMac(ctx, ws, text, lang, voice)
	}
	if voice == "" {
		return speechLocalized(ctx, ai, text, lang)
	}
	endpoint, token := omniConfig()
	if endpoint == "" || !validVoice(voice, true) || studioNames[lang] == "" {
		return nil, errors.New("voice unavailable")
	}
	body, _ := json.Marshal(map[string]string{"voice": strings.TrimPrefix(voice, "omni-"), "input": text, "language": lang})
	return postSpeech(ctx, http.DefaultClient, endpoint, token, body)
}
func postSpeech(ctx context.Context, httpClient *http.Client, endpoint, key string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	client := *httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, errors.New("voice provider failed")
	}
	audio, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20+1))
	if err != nil || len(audio) == 0 || len(audio) > 10<<20 {
		return nil, errors.New("invalid voice")
	}
	return audio, nil
}
