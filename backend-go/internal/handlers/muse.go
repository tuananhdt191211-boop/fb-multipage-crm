package handlers

// Muse của Meta (Meta Model API, https://dev.meta.ai/docs): tạo ảnh cho "Tạo bài tự động" và tạo cảnh quay cho "Tạo video".
// Tính phí theo ảnh / theo giây, dùng một khoá, điền ở trang Khoá API hoặc biến MUSE_API_KEY; không có = tắt.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	engineGemini = "gemini"
	engineMuse   = "muse"
)

func museKey() string { return appKey("MUSE_API_KEY") }

// museBase: MUSE_API_BASE chỉ dùng khi chạy thử với máy chủ giả.
func museBase() string {
	return strings.TrimRight(firstNonEmpty(os.Getenv("MUSE_API_BASE"), "https://api.meta.ai/v1"), "/")
}

func museImageModels() []string {
	if m := strings.TrimSpace(os.Getenv("MUSE_IMAGE_MODEL")); m != "" {
		return []string{m}
	}
	return []string{"muse-image-2.0", "muse-image-1.0"}
}

func museVideoModel() string {
	return firstNonEmpty(strings.TrimSpace(os.Getenv("MUSE_VIDEO_MODEL")), "muse-video-2.0")
}

// aiEngines xếp các dịch vụ đã có khoá theo thứ tự ưu tiên. want có khoá thì chỉ dùng đúng dịch vụ đó.
func aiEngines(want string, order []string, key map[string]string) []string {
	if key[want] != "" {
		return []string{want}
	}
	out := []string{}
	for _, e := range order {
		if key[e] != "" {
			out = append(out, e)
		}
	}
	return out
}

func museReq(ctx context.Context, method, path string, in any) (*http.Request, error) {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, museBase()+path, body)
	if err != nil {
		return nil, err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+museKey())
	return req, nil
}

func dataURL(mime string, b64 string) string { return "data:" + mime + ";base64," + b64 }

// museImageReq: size chỉ quyết định tỉ lệ khung, ảnh trả về có thể khác số điểm ảnh; bước vẽ sẽ cắt lại cho đúng khung.
func museImageReq(ctx context.Context, model, prompt, ratio string, ref []byte) (*http.Request, error) {
	size := contentRatios[ratio]
	in := map[string]any{"model": model, "prompt": prompt, "n": 1, "size": fmt.Sprintf("%dx%d", size[0], size[1]), "response_format": "b64_json", "output_format": "jpeg"}
	path := "/images/generations"
	if len(ref) > 0 {
		path = "/images/edits"
		in["images"] = []any{map[string]any{"image_url": dataURL("image/jpeg", base64.StdEncoding.EncodeToString(ref))}}
	}
	return museReq(ctx, http.MethodPost, path, in)
}

func museImageOf(raw []byte) ([]byte, error) {
	var r struct {
		Data []struct {
			B64 string `json:"b64_json"`
		} `json:"data"`
	}
	_ = json.Unmarshal(raw, &r)
	for _, d := range r.Data {
		if b, err := base64.StdEncoding.DecodeString(d.B64); err == nil && len(b) > 0 {
			return b, nil
		}
	}
	return nil, errNoAIImage
}

type museVideo struct {
	ID     string `json:"id"`
	Status string `json:"status"` // queued | in_progress | completed | failed
	Error  *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (h *VideoHandler) museCall(ctx context.Context, method, path string, in any) (*museVideo, error) {
	req, err := museReq(ctx, method, path, in)
	if err != nil {
		return nil, err
	}
	resp, err := (&http.Client{Timeout: 2 * time.Minute}).Do(req)
	if err != nil {
		return nil, errAIVideoNet
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, errAIVideoNet
	}
	var v museVideo
	_ = json.Unmarshal(raw, &v)
	if resp.StatusCode/100 != 2 || v.Status == "failed" {
		msg := fmt.Sprintf("HTTP %d", resp.StatusCode)
		if v.Error != nil {
			if v.Error.Code == "content_policy_violation" {
				return nil, errAIVideoPolicy
			}
			msg = firstNonEmpty(v.Error.Message, v.Error.Code, msg)
		}
		err = errors.New("dịch vụ tạo video AI báo lỗi: " + cutRunes(msg, 300))
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			err = &museBusy{err}
		}
		return nil, err
	}
	if v.ID == "" {
		return nil, errAIVideoPolicy
	}
	return &v, nil
}

// museBusy: lỗi tạm thời, hỏi lại trạng thái được. Lệnh tạo video thì không gọi lại để khỏi trả phí hai lần.
type museBusy struct{ error }

// museClip tạo một cảnh bằng Muse Video và ghi MP4 ra dest (https://dev.meta.ai/docs/muse-video)
func (h *VideoHandler) museClip(ctx context.Context, prompt string, req aiClipReq, mime, dest string) error {
	in := map[string]any{"model": museVideoModel(), "prompt": prompt, "duration": max(req.Seconds, 4), "ratio": req.Ratio, "resolution": "720p"}
	if req.Image != "" {
		in["prompt"] = "Bring the product photo @Image1 to life, keeping the product exactly the same.\n" + prompt
		in["reference_images"] = []any{map[string]any{"image_url": dataURL(mime, req.Image)}}
	}
	v, err := h.museCall(ctx, http.MethodPost, "/videos", in)
	if err != nil {
		return err
	}
	path := "/videos/" + url.PathEscape(v.ID)
	for v.Status != "completed" {
		if err := sleepCtx(ctx, h.museWait); err != nil {
			return err
		}
		next, err := h.museCall(ctx, http.MethodGet, path, nil)
		var busy *museBusy
		if errors.As(err, &busy) || errors.Is(err, errAIVideoNet) {
			continue // video vẫn đang được làm; ctx giới hạn tổng thời gian chờ
		}
		if err != nil {
			return err
		}
		v = next
	}
	last := ""
	for i := 0; i < 6; i++ {
		if i > 0 {
			if err := sleepCtx(ctx, h.museWait); err != nil {
				return err
			}
		}
		if last = museSave(ctx, path+"/content", dest); last == "" {
			return nil
		}
	}
	return errors.New("không tải được video AI đã tạo: " + last)
}

// museSave tải tệp kết quả; net/http tự bỏ khoá khi bị chuyển sang tên miền khác. Trả "" khi xong.
func museSave(ctx context.Context, path, dest string) string {
	req, err := museReq(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err.Error()
	}
	resp, err := (&http.Client{Timeout: 5 * time.Minute}).Do(req)
	if err != nil {
		return "không kết nối được"
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Sprintf("HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(dest)
	if err != nil {
		return "không ghi được tệp"
	}
	n, err := io.Copy(f, io.LimitReader(resp.Body, videoMaxClipBytes+1))
	if cerr := f.Close(); err != nil || cerr != nil || n > videoMaxClipBytes {
		return "tải dở dang"
	}
	return ""
}
