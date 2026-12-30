package handlers

// Tạo bài tự động — phần AI: viết tiêu đề + chú thích bằng AI chữ của hệ thống, và tạo ảnh bằng Gemini hoặc Muse (tính phí theo ảnh, xem muse.go).

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"fb-multipage-crm/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// contentImageKey: khoá Gemini có bật thanh toán. Khoá điền trong app dùng chung cho ảnh và video; biến môi trường thì có thể tách riêng.
func contentImageKey() string {
	return firstNonEmpty(storedKey("GEMINI_VIDEO_API_KEY"), strings.TrimSpace(os.Getenv("GEMINI_IMAGE_API_KEY")), videoAIKey())
}

var (
	errNoImageKey = errors.New("Chưa bật tạo ảnh AI: quản trị viên cần điền khoá Muse hoặc Gemini ở trang Khoá API.")
	errNoAIImage  = errors.New("AI không tạo được ảnh cho nội dung này (có thể vướng chính sách nội dung). Hãy đổi mô tả rồi thử lại.")
)

// contentImageEngines: dịch vụ tạo ảnh sẽ dùng theo lựa chọn của kế hoạch; rỗng = chưa có khoá nào
func contentImageEngines(want string) []string {
	return aiEngines(want, []string{engineMuse, engineGemini}, map[string]string{engineMuse: museKey(), engineGemini: contentImageKey()})
}

func contentImageModels() []string {
	if m := strings.TrimSpace(os.Getenv("AI_IMAGE_MODEL")); m != "" {
		return []string{m}
	}
	return []string{"gemini-nano-banana-2.1", "gemini-3.1-flash-lite-image", "gemini-3.1-flash-image"} // thử lần lượt khi Google chưa mở / đã ngừng một bản
}

// contentAILimit: số ảnh AI mỗi khách mỗi ngày (AI_IMAGE_DAILY_LIMIT, mặc định 20)
func contentAILimit() int {
	if n, err := strconv.Atoi(strings.TrimSpace(os.Getenv("AI_IMAGE_DAILY_LIMIT"))); err == nil && n >= 0 {
		return n
	}
	return 20
}

func contentDay(now time.Time) string { return now.In(loadTZ(autoDefaultTZ)).Format("2006-01-02") }

func (h *ContentHandler) aiUsed(ws uint) int {
	var u models.ContentAIUse
	h.DB.Where("workspace_id = ? AND day = ?", ws, contentDay(h.now())).Limit(1).Find(&u)
	return u.N
}

func (h *ContentHandler) countAI(ws uint, d int) {
	h.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "workspace_id"}, {Name: "day"}},
		DoUpdates: clause.Assignments(map[string]any{"n": gorm.Expr("content_ai_uses.n + ?", d)}),
	}).Create(&models.ContentAIUse{WorkspaceID: ws, Day: contentDay(h.now()), N: max(d, 0)})
}

// ---------------------------------------------------------------- Viết chữ

type contentText struct {
	Headline string
	Caption  string
	Scene    string // mô tả cảnh bằng tiếng Anh cho AI vẽ ảnh
}

const contentTextSystem = `Bạn viết nội dung Facebook cho Fanpage bán hàng Việt Nam. Dựa vào mô tả của chủ shop, viết đúng số bài được yêu cầu, mỗi bài một góc nhìn khác hẳn nhau (vấn đề của khách, công dụng, chất liệu, cách dùng, hỏi đáp, tình huống, mẹo hay...).
- "headline": chữ hiện trên ảnh hoặc video, tối đa 9 từ, không emoji.
- "caption": chú thích đăng Facebook tự nhiên, 2–5 câu, có lời kêu gọi và 3–5 hashtag.
- "scene": tiếng Anh, dưới 60 từ, tả một bức ảnh quảng cáo chân thật hợp với bài: bối cảnh, ánh sáng, góc chụp, người (nếu cần). Không có chữ trong ảnh.
Tuyệt đối không bịa giá, khuyến mãi, chứng nhận, công dụng, cam kết không có trong mô tả. Nếu có bài mẫu thì theo giọng văn của bài mẫu, không chép lại. Không dùng lại các tiêu đề đã có.
Chỉ trả JSON {"posts": [{"headline": "...", "caption": "...", "scene": "..."}]}`

const contentTextChunk = 12

func contentSamples(s string) []string {
	out := []string{}
	cur := []string{}
	flush := func() {
		if t := strings.TrimSpace(strings.Join(cur, "\n")); t != "" {
			out = append(out, cutRunes(t, autoCaptionMax))
		}
		cur = nil
	}
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if t := strings.TrimSpace(l); len(t) >= 3 && strings.Trim(t, "-") == "" {
			flush()
			continue
		}
		cur = append(cur, l)
	}
	flush()
	return out
}

// writeTexts trả đúng n bài. AI lỗi thì dùng bài mẫu của khách, không có bài mẫu thì để trống cho khách tự viết; note cho biết lý do.
func (h *ContentHandler) writeTexts(p models.ContentPlan, n int, old []string) (out []contentText, note string) {
	samples := contentSamples(p.Samples)
	for h.ask != nil && len(out) < n {
		want := min(contentTextChunk, n-len(out))
		used := old
		for _, t := range out {
			used = append(used, t.Headline)
		}
		if len(used) > 60 {
			used = used[len(used)-60:]
		}
		msg := "Số bài: " + strconv.Itoa(want) + "\nMô tả:\n" + p.Brief
		if len(samples) > 0 {
			msg += "\n\nBài mẫu:\n" + cutRunes(strings.Join(samples[:min(5, len(samples))], "\n---\n"), 4000)
		}
		if len(used) > 0 {
			msg += "\n\nTiêu đề đã có:\n" + strings.Join(used, "\n")
		}
		reply, err := h.ask(contentTextSystem, msg)
		var o map[string]any
		if err == nil {
			o, err = parseAIObject(reply)
		}
		got := 0
		if err == nil {
			arr, _ := o["posts"].([]any)
			for _, x := range arr {
				m, _ := x.(map[string]any)
				str := func(k string) string { s, _ := m[k].(string); return strings.TrimSpace(s) }
				if t := (contentText{oneLine(str("headline"), 120), cleanSourceText(str("caption")), cutRunes(str("scene"), 800)}); t.Caption != "" && got < want {
					out = append(out, t)
					got++
				}
			}
		}
		if got == 0 {
			break
		}
	}
	if len(out) >= n {
		return out, ""
	}
	note = "AI chưa viết được chú thích, hãy tự viết trước khi duyệt."
	if len(samples) > 0 {
		note = "AI chưa viết được nên dùng bài mẫu của bạn."
	}
	for i := 0; len(out) < n; i++ {
		t := contentText{}
		if len(samples) > 0 {
			t.Caption = samples[i%len(samples)]
			t.Headline = oneLine(strings.SplitN(t.Caption, "\n", 2)[0], 60)
		}
		out = append(out, t)
	}
	return out, note
}

// ---------------------------------------------------------------- Tạo ảnh

func contentImagePrompt(scene, brief string, ref bool) string {
	s := "Create one photorealistic advertising photo for a Facebook post.\nScene: " + firstNonEmpty(scene, brief)
	if scene != "" {
		s += "\nProduct (described by the shop owner, may be Vietnamese): " + cutRunes(brief, 1200)
	}
	if ref {
		s += "\nThe attached photo shows the real product. Keep its shape, colours, material, logo and proportions exactly the same; only change the setting, lighting and camera angle."
	}
	return s + "\nNo added text, captions, watermarks, prices or logos. Natural lighting, realistic hands and faces."
}

func geminiImageReq(ctx context.Context, base, model, prompt, ratio string, ref []byte) (*http.Request, error) {
	parts := []map[string]any{}
	if len(ref) > 0 {
		parts = append(parts, map[string]any{"inline_data": map[string]any{"mime_type": "image/jpeg", "data": base64.StdEncoding.EncodeToString(ref)}})
	}
	parts = append(parts, map[string]any{"text": prompt})
	body, _ := json.Marshal(map[string]any{
		"contents": []any{map[string]any{"role": "user", "parts": parts}},
		"generationConfig": map[string]any{
			"responseModalities": []string{"TEXT", "IMAGE"},
			"responseFormat":     map[string]any{"image": map[string]any{"aspectRatio": ratio, "imageSize": "1K"}},
		},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/models/"+model+":generateContent", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", contentImageKey())
	return req, nil
}

// makeImage tạo một ảnh bằng dịch vụ khách chọn (Muse hoặc Gemini); trả dữ liệu ảnh.
// Khách để "tự chọn" mà có đủ hai khoá: dùng Muse trước vì rẻ hơn, Muse lỗi thì chuyển sang Gemini.
func (h *ContentHandler) makeImage(ctx context.Context, engine, prompt, ratio string, ref []byte) (b []byte, err error) {
	err = errNoImageKey
	for _, e := range contentImageEngines(engine) {
		if e == engineMuse {
			b, err = h.callImage(ctx, museImageModels(), museImageOf, func(m string) (*http.Request, error) { return museImageReq(ctx, m, prompt, ratio, ref) })
		} else {
			b, err = h.callImage(ctx, contentImageModels(), imageOf, func(m string) (*http.Request, error) { return geminiImageReq(ctx, h.aiBase, m, prompt, ratio, ref) })
		}
		if err == nil || ctx.Err() != nil {
			break
		}
	}
	return b, err
}

// callImage thử lần lượt các model, chờ rồi thử lại khi dịch vụ quá tải
func (h *ContentHandler) callImage(ctx context.Context, models []string, parse func([]byte) ([]byte, error), build func(model string) (*http.Request, error)) ([]byte, error) {
	last := errors.New("không tạo được ảnh")
	for i, try := 0, 0; i < len(models); {
		req, err := build(models[i])
		if err != nil {
			return nil, err
		}
		resp, err := h.http.Do(req)
		code := 0
		var raw []byte
		if err == nil {
			code = resp.StatusCode
			raw, err = io.ReadAll(io.LimitReader(resp.Body, 40<<20))
			resp.Body.Close()
		}
		if err != nil {
			last = errors.New("không kết nối được dịch vụ tạo ảnh AI")
		} else if code == http.StatusOK {
			return parse(raw)
		} else {
			var e struct {
				Error struct {
					Message string `json:"message"`
					Code    any    `json:"code"` // Gemini trả số, Muse trả chữ
				} `json:"error"`
			}
			_ = json.Unmarshal(raw, &e)
			last = errors.New("dịch vụ tạo ảnh AI báo lỗi: " + cutRunes(firstNonEmpty(e.Error.Message, fmt.Sprintf("HTTP %d", code)), 300))
			if code == http.StatusNotFound || e.Error.Code == "model_not_found" {
				i, try = i+1, 0
				continue
			}
			if code != http.StatusTooManyRequests && code < 500 {
				return nil, last
			}
		}
		// Quá tải / quá nhanh / mất mạng: chờ rồi thử lại, tối đa 3 lần
		if try++; try >= 3 {
			return nil, last
		}
		select {
		case <-ctx.Done():
			return nil, errors.New("AI tạo ảnh quá lâu, hãy thử lại sau")
		case <-time.After(h.retryWait * time.Duration(try)):
		}
	}
	return nil, last
}

func imageOf(raw []byte) ([]byte, error) {
	type inline struct {
		Data string `json:"data"`
	}
	var r struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Thought bool    `json:"thought"`
					A       *inline `json:"inlineData"`
					B       *inline `json:"inline_data"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	_ = json.Unmarshal(raw, &r)
	for _, c := range r.Candidates {
		for _, p := range c.Content.Parts {
			if p.A == nil {
				p.A = p.B
			}
			if p.A == nil || p.A.Data == "" || p.Thought {
				continue
			}
			if b, err := base64.StdEncoding.DecodeString(p.A.Data); err == nil {
				return b, nil
			}
		}
	}
	return nil, errNoAIImage
}
