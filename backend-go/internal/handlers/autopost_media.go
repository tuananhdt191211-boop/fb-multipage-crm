package handlers

// Tự động đăng — phần "tay chân": tải video của kênh nguồn về máy chủ, viết chú thích (AI hoặc giữ nguyên) và ghép chú thích cuối cùng.
// Video lưu tạm ở uploads/auto/ rồi được bộ lập lịch đăng hiện có (PostHandler) tải lên Fanpage; đăng xong thì xoá file.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"fb-multipage-crm/internal/models"
)

const (
	autoDir           = "uploads/auto"
	autoMaxVideoBytes = 150 << 20 // Facebook nhận video lớn hơn nhiều, nhưng máy chủ miễn phí chỉ có ít bộ nhớ / ổ đĩa
	autoMinVideoBytes = 20 << 10
	autoCaptionMax    = 5000
)

// ---------------------------------------------------------------- Tải video

// downloadToFile tải về ổ đĩa (không nạp cả file vào bộ nhớ), tối đa max byte; ghi ra file .part rồi đổi tên khi đủ.
func downloadToFile(ctx context.Context, client *http.Client, rawURL, dest string, max int64) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return errors.New("link video không hợp lệ")
	}
	if err := checkFetchURL(u); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0 Safari/537.36")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("máy chủ video trả HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > max {
		return errors.New("video quá lớn")
	}
	tmp := dest + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(resp.Body, max+1))
	_ = f.Close()
	if err != nil || n > max {
		_ = os.Remove(tmp)
		if err == nil {
			err = errors.New("video quá lớn")
		}
		return err
	}
	return os.Rename(tmp, dest)
}

// validVideoFile: đủ lớn và có dấu hiệu của tệp MP4 / MOV ("ftyp" ở byte 4–8), tránh đăng nhầm trang lỗi HTML
func validVideoFile(path string) bool {
	st, err := os.Stat(path)
	if err != nil || st.Size() < autoMinVideoBytes {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 12)
	if _, err := io.ReadFull(f, head); err != nil {
		return false
	}
	return string(head[4:8]) == "ftyp"
}

// tiktokDirectURL hỏi tikwm (hoặc RapidAPI khi có RAPIDAPI_KEY) link mp4 không logo của một video TikTok
func (h *AutoPostHandler) tiktokDirectURL(videoURL string) (string, error) {
	if h.Comp == nil {
		return "", errors.New("chưa cấu hình bộ lấy dữ liệu TikTok")
	}
	data, err := h.Comp.tikwmGet("/api/", url.Values{"url": {videoURL}, "hd": {"1"}})
	if err != nil {
		return "", err
	}
	var v struct {
		Play   looseString `json:"play"`
		HDPlay looseString `json:"hdplay"`
		Images []string    `json:"images"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return "", errors.New("không đọc được dữ liệu video TikTok")
	}
	if len(v.Images) > 0 {
		return "", errors.New("đây là bài ảnh, không phải video")
	}
	u := tikwmAbs(string(v.HDPlay))
	if u == "" {
		u = tikwmAbs(string(v.Play))
	}
	if u == "" {
		return "", errors.New("TikTok không trả link video (video có thể đã bị xoá hoặc để riêng tư)")
	}
	return u, nil
}

func (h *AutoPostHandler) dlClient() *http.Client {
	if h.dl != nil {
		return h.dl
	}
	return newSafeHTTPClient(5 * time.Minute)
}

// runYtDlp tải bằng yt-dlp (YouTube, Facebook, Instagram, và TikTok khi tikwm không dùng được)
func runYtDlp(ctx context.Context, sourceURL, dir, base string) (string, error) {
	bin, err := exec.LookPath("yt-dlp")
	if err != nil {
		return "", errors.New("máy chủ chưa cài yt-dlp nên chưa tải được video từ nguồn này")
	}
	args := []string{
		"--no-playlist", "--no-warnings", "--socket-timeout", "30", "--retries", "2",
		"--max-filesize", "150M",
		"-f", "bv*[ext=mp4]+ba[ext=m4a]/b[ext=mp4]/best",
		"--merge-output-format", "mp4",
		"-o", filepath.Join(dir, base+".%(ext)s"),
		sourceURL,
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if i := strings.LastIndex(msg, "ERROR:"); i >= 0 {
			msg = strings.TrimSpace(msg[i:])
		}
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(cutRunes(msg, 300))
	}
	matches, _ := filepath.Glob(filepath.Join(dir, base+".*"))
	for _, m := range matches {
		if strings.HasSuffix(m, ".part") {
			continue
		}
		return m, nil
	}
	return "", errors.New("yt-dlp chạy xong nhưng không thấy file video")
}

// downloadVideo tải video của một bài ở kênh nguồn về uploads/auto/<base>.mp4 và trả đường dẫn tương đối (dấu /)
func (h *AutoPostHandler) downloadVideo(ctx context.Context, platform, sourceURL, dir, base string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", errors.New("không tạo được thư mục lưu video")
	}
	dest := filepath.Join(dir, base+".mp4")
	_ = os.Remove(dest)
	var firstErr error
	if platform == "tiktok" {
		direct, err := h.tiktokDirectURL(sourceURL)
		if err == nil {
			err = downloadToFile(ctx, h.dlClient(), direct, dest, autoMaxVideoBytes)
		}
		if err == nil && validVideoFile(dest) {
			return filepath.ToSlash(dest), nil
		}
		if err == nil {
			err = errors.New("tệp tải về không phải video")
		}
		_ = os.Remove(dest)
		firstErr = err
		if _, lerr := exec.LookPath("yt-dlp"); lerr != nil {
			return "", firstErr
		}
	}
	got, err := runYtDlp(ctx, sourceURL, dir, base)
	if err != nil {
		if firstErr != nil {
			return "", fmt.Errorf("%v; yt-dlp: %v", firstErr, err)
		}
		return "", err
	}
	if !validVideoFile(got) {
		_ = os.Remove(got)
		return "", errors.New("tệp tải về không phải video hợp lệ")
	}
	return filepath.ToSlash(got), nil
}

// ---------------------------------------------------------------- Chú thích

func cleanSourceText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(s, "\n")
	var out []string
	blank := 0
	for _, ln := range lines {
		ln = strings.TrimRight(ln, " \t")
		if strings.TrimSpace(ln) == "" {
			blank++
			if blank > 1 {
				continue
			}
		} else {
			blank = 0
		}
		out = append(out, ln)
	}
	return cutRunes(strings.TrimSpace(strings.Join(out, "\n")), 1500)
}

// finalizeCaption ghép chú thích với câu kêu gọi cố định + dòng ghi nguồn của luật, rồi cắt cho vừa giới hạn của Facebook
func finalizeCaption(rule models.AutoPostRule, caption, sourceName string) string {
	parts := []string{strings.TrimSpace(caption)}
	if t := strings.TrimSpace(rule.AppendText); t != "" {
		parts = append(parts, t)
	}
	if rule.CreditSource && strings.TrimSpace(sourceName) != "" {
		parts = append(parts, "Nguồn: "+strings.TrimSpace(sourceName))
	}
	var keep []string
	for _, p := range parts {
		if p != "" {
			keep = append(keep, p)
		}
	}
	out := strings.Join(keep, "\n\n")
	if utf8.RuneCountInString(out) > autoCaptionMax {
		out = cutRunes(out, autoCaptionMax)
	}
	return out
}

const autoCaptionSystemPrompt = `Bạn là biên tập viên mạng xã hội. Viết lại chú thích cho một video để đăng lên Fanpage Facebook.
Quy tắc: viết bằng tiếng Việt (nếu nội dung gốc không phải tiếng Việt thì giữ ngôn ngữ đó), tự nhiên, câu mở đầu thu hút, 2–4 câu ngắn, tối đa 5 hashtag ở cuối.
KHÔNG sao chép nguyên văn nội dung gốc, KHÔNG nhắc tên kênh gốc, KHÔNG bịa giá, khuyến mãi, chứng nhận, cam kết hay số liệu không có trong nội dung gốc.
Chỉ trả về JSON đúng dạng {"caption": "nội dung chú thích"}.`

// makeCaption trả (chú thích hoàn chỉnh, ghi chú). AI lỗi / chưa cấu hình thì tự dùng chú thích gốc và ghi chú lại lý do.
func (h *AutoPostHandler) makeCaption(rule models.AutoPostRule, item models.AutoPostItem, src models.CompetitorPost) (string, string) {
	source := cleanSourceText(firstNonEmpty(src.Content, item.Title))
	name := src.CompetitorName
	if rule.CaptionMode != "ai" {
		return finalizeCaption(rule, source, name), ""
	}
	if h.AI == nil {
		return finalizeCaption(rule, source, name), "Chưa cấu hình AI nên dùng chú thích gốc."
	}
	var user strings.Builder
	user.WriteString("Nội dung gốc của video:\n\"\"\"\n")
	user.WriteString(source)
	user.WriteString("\n\"\"\"\n")
	if st := strings.TrimSpace(rule.CaptionStyle); st != "" {
		user.WriteString("\nChỉ dẫn thêm của chủ Fanpage (giọng văn, sản phẩm, hashtag...):\n")
		user.WriteString(cutRunes(st, 1000))
		user.WriteString("\n")
	}
	reply, err := h.AI.callUniversalChatAI(autoCaptionSystemPrompt, user.String(), true)
	if err != nil {
		return finalizeCaption(rule, source, name), "AI chưa trả lời được nên dùng chú thích gốc: " + cutRunes(err.Error(), 160)
	}
	raw, perr := parseAIObject(reply)
	if perr != nil {
		return finalizeCaption(rule, source, name), "AI trả về định dạng lạ nên dùng chú thích gốc."
	}
	cap, _ := raw["caption"].(string)
	cap = cleanSourceText(cap)
	if utf8.RuneCountInString(cap) < 10 {
		return finalizeCaption(rule, source, name), "AI trả về chú thích quá ngắn nên dùng chú thích gốc."
	}
	return finalizeCaption(rule, cap, name), ""
}
