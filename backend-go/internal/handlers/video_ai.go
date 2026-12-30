package handlers

// Tạo video — phần AI: tạo cảnh quay bằng Gemini Omni Flash (tính phí theo giây, nên phải có khoá riêng GEMINI_VIDEO_API_KEY và có giới hạn mỗi ngày) hoặc Muse Video (muse.go),
// và viết chữ trên video + chú thích bằng AI chữ có sẵn của hệ thống.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"fb-multipage-crm/internal/models"

	"github.com/gin-gonic/gin"
)

func videoAIKey() string { return strings.TrimSpace(os.Getenv("GEMINI_VIDEO_API_KEY")) }

var (
	errAIVideoNet    = errors.New("không kết nối được dịch vụ tạo video AI")
	errAIVideoPolicy = errors.New("AI không tạo được video cho mô tả này (có thể vướng chính sách nội dung). Hãy đổi mô tả rồi thử lại.")
)

// videoAIEngines: dịch vụ tạo cảnh sẽ dùng; khách không chọn thì ưu tiên Gemini. Rỗng = chưa có khoá nào
func videoAIEngines(want string) []string {
	return aiEngines(want, []string{engineGemini, engineMuse}, map[string]string{engineGemini: videoAIKey(), engineMuse: museKey()})
}

func videoAIModels() []string {
	if m := strings.TrimSpace(os.Getenv("AI_VIDEO_MODEL")); m != "" {
		return []string{m}
	}
	return []string{"gemini-omni-1.2-flash", "gemini-omni-1.1-flash"} // thử lần lượt khi Google chưa mở / đã ngừng một bản
}

// videoAIDailyLimit: số cảnh AI mỗi khách được tạo trong 24 giờ (AI_VIDEO_DAILY_LIMIT, mặc định 5)
func videoAIDailyLimit() int {
	if n, err := strconv.Atoi(strings.TrimSpace(os.Getenv("AI_VIDEO_DAILY_LIMIT"))); err == nil && n >= 0 {
		return n
	}
	return 5
}

func (h *VideoHandler) aiLeft(ws int64) int {
	var n int64
	h.DB.Model(&models.VideoClip{}).Where("workspace_id = ? AND kind = ? AND status <> ? AND created_at > ?", ws, "ai", "failed", time.Now().Add(-24*time.Hour)).Count(&n)
	if left := videoAIDailyLimit() - int(n); left > 0 {
		return left
	}
	return 0
}

type aiClipReq struct {
	Engine  string `json:"engine"` // gemini | muse; rỗng = tự chọn
	Prompt  string `json:"prompt"`
	Ratio   string `json:"ratio"`   // 9:16 | 16:9
	Seconds int    `json:"seconds"` // gợi ý cho AI, không phải cam kết
	Image   string `json:"image"`   // ảnh gốc (base64, không có tiền tố data:) để AI làm chuyển động; rỗng = tạo từ mô tả
}

// GenerateClip POST /api/v1/videos/ai-clip — tạo một cảnh bằng AI, chạy nền rồi hiện trong thư viện
func (h *VideoHandler) GenerateClip(c *gin.Context) {
	ws := wsID(c)
	if len(videoAIEngines("")) == 0 {
		videoErr(c, http.StatusServiceUnavailable, "Chưa bật tạo video bằng AI: máy chủ cần khoá GEMINI_VIDEO_API_KEY hoặc MUSE_API_KEY.")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<20)
	var req aiClipReq
	if err := c.ShouldBindJSON(&req); err != nil {
		videoErr(c, http.StatusBadRequest, "Dữ liệu không hợp lệ.")
		return
	}
	req.Prompt = cutRunes(strings.TrimSpace(req.Prompt), 2000)
	if utf8.RuneCountInString(req.Prompt) < 5 {
		videoErr(c, http.StatusBadRequest, "Hãy mô tả cảnh muốn tạo.")
		return
	}
	if req.Ratio != "16:9" {
		req.Ratio = "9:16"
	}
	if !intIn(req.Seconds, 3, 10) {
		req.Seconds = 8
	}
	mime := ""
	if req.Image != "" {
		raw, err := base64.StdEncoding.DecodeString(req.Image)
		if err == nil {
			mime, _ = detectImageType(raw)
		}
		if mime != "image/jpeg" && mime != "image/png" {
			videoErr(c, http.StatusBadRequest, "Ảnh không hợp lệ (chỉ nhận JPG, PNG).")
			return
		}
	}
	if !h.clipRoom(ws) {
		videoErr(c, http.StatusBadRequest, "Thư viện đã đầy. Hãy xoá bớt tệp không dùng.")
		return
	}
	if h.aiLeft(ws) == 0 {
		videoErr(c, http.StatusTooManyRequests, "Đã hết lượt tạo cảnh AI trong 24 giờ, hãy quay lại sau.")
		return
	}
	clip := models.VideoClip{WorkspaceID: uint(ws), Kind: "ai", Status: "generating", FileName: oneLine(req.Prompt, 80), Prompt: req.Prompt}
	if err := h.DB.Create(&clip).Error; err != nil {
		videoErr(c, http.StatusInternalServerError, "Không lưu được tệp.")
		return
	}
	go h.runAIClip(clip, req, mime)
	c.JSON(http.StatusAccepted, gin.H{"message": "AI đang tạo cảnh, thường mất vài phút. Xong sẽ hiện trong thư viện.", "clip": clip})
}

func (h *VideoHandler) runAIClip(clip models.VideoClip, req aiClipReq, mime string) {
	h.aiSlots <- struct{}{}
	defer func() { <-h.aiSlots }()
	fail := func(msg string) {
		h.DB.Model(&models.VideoClip{}).Where("id = ?", clip.ID).Updates(map[string]any{"status": "failed", "error": cutRunes(msg, 400)})
	}
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[video] tạo cảnh AI %d gặp lỗi bất ngờ: %v", clip.ID, r)
			fail("Lỗi hệ thống bất ngờ khi tạo cảnh AI.")
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	if err := os.MkdirAll(videoDir, 0o755); err != nil {
		fail("Không tạo được thư mục lưu video.")
		return
	}
	clip.Path = newVideoPath("mp4")
	run := h.omniVideo
	if engines := videoAIEngines(req.Engine); len(engines) > 0 && engines[0] == engineMuse {
		run = h.museClip
	}
	if err := run(ctx, h.englishPrompt(req), req, mime, clip.Path); err != nil {
		_ = os.Remove(clip.Path)
		fail(err.Error())
		return
	}
	if !validVideoFile(clip.Path) {
		_ = os.Remove(clip.Path)
		fail("AI trả về tệp không phải video.")
		return
	}
	if msg := h.fillClip(ctx, &clip, "video/mp4"); msg != "" {
		_ = os.Remove(clip.Path)
		fail(msg)
		return
	}
	if st, err := os.Stat(clip.Path); err == nil {
		clip.Size = st.Size()
	}
	clip.Status = "ready"
	h.DB.Save(&clip)
}

const videoPromptSystem = `You write prompts for a text-to-video model. Turn the user's idea (often Vietnamese) into one vivid English prompt for a single continuous shot: subject, action, setting, camera movement, lighting, mood, sound. Keep every concrete detail the user gave; do not invent brand names, prices or claims. No on-screen text unless the user asked for it. Return JSON {"prompt": "..."} under 120 words.`

// englishPrompt: model tạo video chỉ hỗ trợ tốt tiếng Anh. AI chữ chưa cấu hình / lỗi thì dùng nguyên mô tả của khách.
func (h *VideoHandler) englishPrompt(req aiClipReq) string {
	prompt := req.Prompt
	if h.AI != nil {
		if reply, err := h.AI.callUniversalChatAI(videoPromptSystem, req.Prompt, true); err == nil {
			if o, err := parseAIObject(reply); err == nil {
				if s, _ := o["prompt"].(string); len(strings.TrimSpace(s)) > 20 {
					prompt = cutRunes(strings.TrimSpace(s), 2000)
				}
			}
		}
	}
	return fmt.Sprintf("%s\nLength: about %d seconds.", prompt, req.Seconds)
}

type omniMedia struct {
	Type string `json:"type"`
	URI  string `json:"uri"`
	Data string `json:"data"`
}

type omniResp struct {
	ID          string     `json:"id"`
	Status      string     `json:"status"`
	OutputVideo *omniMedia `json:"output_video"`
	Steps       []struct {
		Type    string          `json:"type"`
		Content json.RawMessage `json:"content"`
	} `json:"steps"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (r *omniResp) video() *omniMedia {
	if r.OutputVideo != nil && (r.OutputVideo.URI != "" || r.OutputVideo.Data != "") {
		return r.OutputVideo
	}
	for _, s := range r.Steps {
		if s.Type != "model_output" {
			continue
		}
		var items []omniMedia
		_ = json.Unmarshal(s.Content, &items)
		for i := range items {
			if items[i].Type == "video" && (items[i].URI != "" || items[i].Data != "") {
				return &items[i]
			}
		}
	}
	return nil
}

func (h *VideoHandler) omniCall(ctx context.Context, method, u string, body []byte) (*omniResp, int, error) {
	req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", videoAIKey())
	resp, err := (&http.Client{Timeout: 10 * time.Minute}).Do(req)
	if err != nil {
		return nil, 0, errAIVideoNet
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, resp.StatusCode, errors.New("dịch vụ tạo video AI ngắt kết nối giữa chừng")
	}
	var out omniResp
	_ = json.Unmarshal(raw, &out)
	if resp.StatusCode/100 != 2 || out.Error != nil {
		msg := fmt.Sprintf("HTTP %d", resp.StatusCode)
		if out.Error != nil && out.Error.Message != "" {
			msg = out.Error.Message
		}
		return &out, resp.StatusCode, errors.New("dịch vụ tạo video AI báo lỗi: " + cutRunes(msg, 300))
	}
	return &out, resp.StatusCode, nil
}

// omniVideo gọi Gemini Interactions API tạo một cảnh và ghi MP4 ra dest
// (tài liệu: https://ai.google.dev/gemini-api/docs/omni)
func (h *VideoHandler) omniVideo(ctx context.Context, prompt string, req aiClipReq, mime, dest string) error {
	var input any = prompt
	if req.Image != "" {
		input = []map[string]any{
			{"type": "image", "data": req.Image, "mime_type": mime},
			{"type": "text", "text": prompt},
		}
	}
	var res *omniResp
	var err error
	for _, model := range videoAIModels() {
		body, _ := json.Marshal(map[string]any{
			"model": model, "input": input,
			"response_format": map[string]any{"type": "video", "aspect_ratio": req.Ratio, "resolution": "720p", "delivery": "uri"},
		})
		var code int
		res, code, err = h.omniCall(ctx, http.MethodPost, h.aiBase+"/interactions", body)
		if code != http.StatusNotFound {
			break
		}
	}
	if err != nil {
		return err
	}
	for res.video() == nil && res.ID != "" && (res.Status == "in_progress" || res.Status == "queued") {
		if err := sleepCtx(ctx, h.aiWait); err != nil {
			return err
		}
		if res, _, err = h.omniCall(ctx, http.MethodGet, h.aiBase+"/interactions/"+url.PathEscape(res.ID), nil); err != nil {
			return err
		}
	}
	v := res.video()
	if v == nil {
		return errAIVideoPolicy
	}
	if v.Data != "" {
		raw, err := base64.StdEncoding.DecodeString(v.Data)
		if err != nil {
			return errors.New("AI trả về tệp không phải video.")
		}
		return os.WriteFile(dest, raw, 0o644)
	}
	return h.omniDownload(ctx, v.URI, dest)
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return errors.New("AI tạo video quá lâu, hãy thử lại sau")
	case <-time.After(d):
		return nil
	}
}

// omniDownload tải tệp kết quả; tệp có thể chưa sẵn sàng ngay nên thử lại vài lần. Khoá chỉ được gửi tới đúng máy chủ của Gemini API.
func (h *VideoHandler) omniDownload(ctx context.Context, uri, dest string) error {
	base, _ := url.Parse(h.aiBase)
	u, err := url.Parse(uri)
	if err != nil || u.Host != base.Host || u.Scheme != base.Scheme {
		return errors.New("AI trả về địa chỉ tải video không hợp lệ")
	}
	if !strings.HasSuffix(u.Path, ":download") {
		u.Path += ":download"
	}
	u.RawQuery = "alt=media"
	client := &http.Client{Timeout: 5 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("quá nhiều lần chuyển hướng")
		}
		if r.URL.Host != base.Host {
			r.Header.Del("x-goog-api-key")
		}
		return nil
	}}
	last := ""
	for i := 0; i < 24; i++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return err
		}
		req.Header.Set("x-goog-api-key", videoAIKey())
		resp, err := client.Do(req)
		if err == nil && resp.StatusCode == http.StatusOK {
			f, ferr := os.Create(dest)
			if ferr != nil {
				resp.Body.Close()
				return ferr
			}
			n, cerr := io.Copy(f, io.LimitReader(resp.Body, videoMaxClipBytes+1))
			_ = f.Close()
			resp.Body.Close()
			if cerr == nil && n <= videoMaxClipBytes {
				return nil
			}
			last = "tải dở dang"
		} else if err == nil {
			last = fmt.Sprintf("HTTP %d", resp.StatusCode)
			resp.Body.Close()
		} else {
			last = "không kết nối được"
		}
		if err := sleepCtx(ctx, h.aiWait); err != nil {
			return err
		}
	}
	return errors.New("không tải được video AI đã tạo: " + last)
}

// ---------------------------------------------------------------- Viết chữ + chú thích

const videoTextSystem = `Bạn là người viết nội dung video ngắn cho Fanpage bán hàng Việt Nam. Dựa vào mô tả của chủ shop, viết: "title" (tên video ngắn, dưới 60 ký tự), "caption" (chú thích đăng Facebook tự nhiên, 2–5 câu, có lời kêu gọi và 3–5 hashtag), "texts" (mảng đúng số đoạn được yêu cầu, mỗi phần tử là chữ hiện trên video, tối đa 8 từ; đoạn đầu phải gây tò mò, đoạn cuối kêu gọi hành động). Tuyệt đối không bịa giá, khuyến mãi, chứng nhận, công dụng không có trong mô tả. Chỉ trả JSON {"title","caption","texts"}.`

// WriteText POST /api/v1/videos/ai-text {brief, count}
func (h *VideoHandler) WriteText(c *gin.Context) {
	var req struct {
		Brief string `json:"brief"`
		Count int    `json:"count"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || utf8.RuneCountInString(strings.TrimSpace(req.Brief)) < 5 {
		videoErr(c, http.StatusBadRequest, "Hãy mô tả ngắn về video hoặc sản phẩm.")
		return
	}
	if req.Count < 1 {
		req.Count = 1
	}
	if req.Count > videoMaxParts {
		req.Count = videoMaxParts
	}
	if h.AI == nil {
		videoErr(c, http.StatusServiceUnavailable, "Chưa cấu hình AI.")
		return
	}
	reply, err := h.AI.callUniversalChatAI(videoTextSystem, fmt.Sprintf("Số đoạn: %d\nMô tả:\n%s", req.Count, cutRunes(strings.TrimSpace(req.Brief), 3000)), true)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "AI chưa trả lời được: " + cutRunes(err.Error(), 200)})
		return
	}
	o, err := parseAIObject(reply)
	if err != nil {
		videoErr(c, http.StatusBadGateway, "AI trả về định dạng lạ, hãy thử lại.")
		return
	}
	title, _ := o["title"].(string)
	caption, _ := o["caption"].(string)
	texts := []string{}
	if arr, ok := o["texts"].([]any); ok {
		for _, v := range arr {
			if s, ok := v.(string); ok && len(texts) < req.Count {
				texts = append(texts, cutRunes(strings.TrimSpace(s), 200))
			}
		}
	}
	c.JSON(http.StatusOK, gin.H{"title": oneLine(title, 160), "caption": cleanSourceText(caption), "texts": texts})
}
