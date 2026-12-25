package handlers

// Gửi báo cáo qua Zalo Bot (https://docs.zaloplatforms.com/docs/BOT). Dùng Zalo Bot chứ không dùng Official Account:
// OA phải trả phí theo năm và chỉ nhắn được cho người vừa tương tác trong 7 ngày.
// API gần giống Telegram nhưng: mỗi tin tối đa 2.000 ký tự, getUpdates trả MỖI LẦN một tin và báo lỗi 408 khi hết tin.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"log"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ZALO_BOT_BASE chỉ dùng khi chạy thử với máy chủ giả.
var zaloBase = adsBase("ZALO_BOT_BASE", "https://bot-api.zaloplatforms.com")

const (
	zaloMaxRunes = 1900 // giới hạn 2.000, chừa chỗ vì biểu tượng cảm xúc có thể bị tính là 2 ký tự
	zaloMaxParts = 3    // mỗi tin đều trừ vào hạn mức tháng của bot

	zaloMaxUpdates = 20 // số tin đọc tối đa mỗi lần tìm nơi nhận
)

// zaloWait: thời gian chờ khách nhắn cho bot. Phải ngắn hơn giới hạn 40 giây của h.http.
var zaloWait = 30 * time.Second

var (
	zaloTokenRe = regexp.MustCompile(`^[0-9]{5,25}:[A-Za-z0-9_-]{10,200}$`) // nằm trong đường dẫn URL nên phải kiểm chặt
	zaloChatRe  = regexp.MustCompile(`^[A-Za-z0-9_-]{4,80}$`)
)

// zalo gọi một phương thức của Zalo Bot API. empty = getUpdates hết tin (mã 408).
func (h *AdsHandler) zalo(ctx context.Context, token, method string, in, out any) (empty bool, err error) {
	b, err := json.Marshal(in)
	if err != nil {
		return false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, zaloBase+"/bot"+token+"/"+method, bytes.NewReader(b))
	if err != nil {
		return false, &adsError{Msg: "Mã bot Zalo không hợp lệ.", Code: "invalid"}
	}
	req.Header.Set("Content-Type", "application/json")
	status, body, err := adsDo(h.http, req)
	if err != nil {
		return false, &adsError{Msg: "Không kết nối được tới Zalo. Hãy thử lại sau ít phút.", Code: "network"}
	}
	var r struct {
		OK          bool            `json:"ok"`
		Description string          `json:"description"`
		Code        int             `json:"error_code"`
		Result      json.RawMessage `json:"result"`
	}
	if json.Unmarshal(body, &r) != nil {
		return false, &adsError{Msg: fmt.Sprintf("Zalo trả lỗi HTTP %d. Hãy thử lại sau.", status)}
	}
	if !r.OK {
		if r.Code == 0 {
			r.Code = status
		}
		switch r.Code {
		case http.StatusRequestTimeout:
			return true, nil
		case http.StatusUnauthorized, http.StatusNotFound:
			return false, &adsError{Msg: "Mã bot Zalo không đúng hoặc đã được đổi. Hãy nối lại bot.", Code: "reconnect"}
		case http.StatusForbidden:
			return false, &adsError{Msg: "Bot Zalo không gửi được vào cuộc trò chuyện này. Hãy nhắn cho bot một câu rồi chọn lại nơi nhận.", Code: "permission"}
		case http.StatusTooManyRequests:
			return false, &adsError{Msg: "Bot Zalo đã hết lượt gửi (bản miễn phí có hạn mức mỗi tháng). Hãy thử lại sau.", Code: "rate_limited"}
		}
		return false, &adsError{Msg: "Zalo báo lỗi: " + r.Description, Code: "invalid"}
	}
	if out != nil && len(r.Result) > 0 {
		return false, adsDecode(r.Result, out)
	}
	return false, nil
}

func (h *AdsHandler) zaloName(ctx context.Context, token string) (string, error) {
	var me struct {
		ID      string `json:"id"`
		Account string `json:"account_name"`
		Display string `json:"display_name"`
	}
	if _, err := h.zalo(ctx, token, "getMe", map[string]any{}, &me); err != nil {
		return "", err
	}
	for _, s := range []string{me.Display, me.Account, me.ID} {
		if s != "" {
			return oneLine(s, 100), nil
		}
	}
	return "Zalo Bot", nil
}

// zaloID nhận cả mã dạng chữ lẫn dạng số.
type zaloID string

func (z *zaloID) UnmarshalJSON(b []byte) error {
	if s := strings.Trim(string(b), `"`); s != "null" {
		*z = zaloID(s)
	}
	return nil
}

type zaloUpdate struct {
	Event   string `json:"event_name"`
	Message struct {
		From struct {
			Name        string `json:"name"`
			DisplayName string `json:"display_name"`
		} `json:"from"`
		Chat struct {
			ID    zaloID `json:"id"`
			Type  string `json:"chat_type"`
			Title string `json:"title"`
		} `json:"chat"`
	} `json:"message"`
}

// zaloChats chờ tin nhắn tới bot trong zaloWait: khách bấm tìm rồi mới nhắn cũng thấy.
// Thấy nơi đầu tiên thì chỉ vét nốt các tin đang xếp hàng.
func (h *AdsHandler) zaloChats(ctx context.Context, tok string) ([]alertChat, error) {
	// Bot đang đặt webhook thì getUpdates không trả tin. Không tự gỡ: có thể phần mềm khác của khách đang dùng bot này.
	var hook struct {
		URL string `json:"url"`
	}
	if _, err := h.zalo(ctx, tok, "getWebhookInfo", map[string]any{}, &hook); err == nil && hook.URL != "" {
		return nil, &adsError{Msg: "Bot Zalo này đang nối với một phần mềm khác nên không đọc được tin nhắn ở đây. Hãy tạo một bot mới trong Zalo Bot Manager để nhận báo cáo.", Code: "invalid"}
	}
	chats := []alertChat{}
	seen := map[string]bool{}
	deadline := time.Now().Add(zaloWait)
	for got := 0; got < zaloMaxUpdates; {
		wait := time.Until(deadline)
		if len(chats) > 0 {
			wait = min(wait, 2*time.Second)
		}
		if wait <= 0 {
			break
		}
		var raw json.RawMessage
		start := time.Now()
		empty, err := h.zalo(ctx, tok, "getUpdates", map[string]string{"timeout": strconv.Itoa(int(math.Ceil(wait.Seconds())))}, &raw)
		if err != nil {
			if len(chats) > 0 { // tin đã đọc không lấy lại được: trả những gì đã có
				break
			}
			return nil, err
		}
		// Hiện trả một tin mỗi lần; nhận cả dạng danh sách phòng khi Zalo đổi cho giống Telegram
		var ups []zaloUpdate
		if json.Unmarshal(raw, &ups) != nil {
			var one zaloUpdate
			if json.Unmarshal(raw, &one) == nil {
				ups = []zaloUpdate{one}
			}
		}
		if empty || len(ups) == 0 {
			if len(chats) > 0 {
				break
			}
			if time.Since(start) < time.Second { // Zalo trả lời ngay thay vì chờ: đừng hỏi dồn dập
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(min(time.Second, wait)):
				}
			}
			continue
		}
		got++
		for _, u := range ups {
			m := u.Message
			id := string(m.Chat.ID)
			if !zaloChatRe.MatchString(id) {
				log.Printf("[ads] Zalo: tin %q không có mã cuộc trò chuyện dùng được", oneLine(u.Event, 60)) // không ghi nội dung tin
				continue
			}
			if seen[id] {
				continue
			}
			seen[id] = true
			name := m.From.DisplayName
			if name == "" {
				name = m.From.Name
			}
			if m.Chat.Type == "GROUP" {
				if name = m.Chat.Title; name == "" {
					name = "Nhóm Zalo " + id[max(0, len(id)-4):]
				}
			}
			if name == "" {
				name = id
			}
			chats = append(chats, alertChat{id, oneLine(name, 200)})
		}
	}
	return chats, nil
}

// zaloParts đổi các khối HTML thành chữ thường và chia thành vài tin, không cắt giữa khối.
func zaloParts(blocks []string) []string {
	plain := strings.NewReplacer("<b>", "", "</b>", "")
	var parts []string
	cur := ""
	for _, b := range blocks {
		b = cutRunes(html.UnescapeString(plain.Replace(b)), zaloMaxRunes)
		if cur != "" && len([]rune(cur))+len([]rune(b))+2 > zaloMaxRunes {
			parts = append(parts, cur)
			cur = ""
		}
		if len(parts) == zaloMaxParts {
			return parts
		}
		if cur != "" {
			cur += "\n\n"
		}
		cur += b
	}
	return append(parts, cur)
}

func (h *AdsHandler) sendZalo(ctx context.Context, tok, chat string, blocks []string) error {
	for _, p := range zaloParts(blocks) {
		empty, err := h.zalo(ctx, tok, "sendMessage", map[string]string{"chat_id": chat, "text": p}, nil)
		if err != nil {
			return err
		}
		if empty {
			return &adsError{Msg: "Zalo trả lời quá chậm. Hãy thử lại sau ít phút.", Code: "network"}
		}
	}
	return nil
}
