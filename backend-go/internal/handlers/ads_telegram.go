package handlers

// Báo cáo quảng cáo hằng ngày qua Telegram và Zalo (phần gọi Zalo ở ads_zalo.go). Mỗi khách dùng bot riêng của mình
// (tạo ở @BotFather hoặc Zalo Bot Manager), khoá bot được mã hoá.
// Lịch chạy nằm trong ad_alerts.next_run_at; vòng RunAlerts ngủ tới lượt kế tiếp để database (Neon) được nghỉ.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"fb-multipage-crm/internal/models"
	"fb-multipage-crm/internal/security"

	"github.com/gin-gonic/gin"
)

// TELEGRAM_API_BASE chỉ dùng khi chạy thử với máy chủ giả.
var telegramBase = adsBase("TELEGRAM_API_BASE", "https://api.telegram.org")

const (
	telegramMaxRunes  = 4000 // Telegram cho 4096 ký tự một tin
	alertMaxFails     = 3
	alertRetryAfter   = 30 * time.Minute
	alertItemsPerPart = 4
)

var (
	botTokenRe = regexp.MustCompile(`^[0-9]{5,15}:[A-Za-z0-9_-]{30,64}$`) // token nằm trong đường dẫn URL nên phải kiểm chặt
	chatIDRe   = regexp.MustCompile(`^-?[0-9]{1,20}$`)
)

// telegram gọi một phương thức của Bot API. movedTo khác rỗng = nhóm đã được nâng cấp và đổi mã.
func (h *AdsHandler) telegram(ctx context.Context, token, method string, in, out any) (movedTo string, err error) {
	b, err := json.Marshal(in)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, telegramBase+"/bot"+token+"/"+method, bytes.NewReader(b))
	if err != nil {
		return "", &adsError{Msg: "Mã bot Telegram không hợp lệ.", Code: "invalid"}
	}
	req.Header.Set("Content-Type", "application/json")
	status, body, err := adsDo(h.http, req)
	if err != nil {
		return "", &adsError{Msg: "Không kết nối được tới Telegram. Hãy thử lại sau ít phút.", Code: "network"}
	}
	var r struct {
		OK          bool            `json:"ok"`
		Description string          `json:"description"`
		Result      json.RawMessage `json:"result"`
		Parameters  struct {
			MigrateTo int64 `json:"migrate_to_chat_id"`
		} `json:"parameters"`
	}
	if json.Unmarshal(body, &r) != nil {
		return "", &adsError{Msg: fmt.Sprintf("Telegram trả lỗi HTTP %d. Hãy thử lại sau.", status)}
	}
	if !r.OK {
		if r.Parameters.MigrateTo != 0 {
			return strconv.FormatInt(r.Parameters.MigrateTo, 10), &adsError{Msg: "Nhóm Telegram đã đổi mã."}
		}
		switch status {
		case http.StatusUnauthorized, http.StatusNotFound:
			return "", &adsError{Msg: "Mã bot Telegram không đúng hoặc đã bị thu hồi. Hãy nối lại bot.", Code: "reconnect"}
		case http.StatusForbidden:
			return "", &adsError{Msg: "Bot không gửi được vào cuộc trò chuyện này: bot bị chặn hoặc đã bị xoá khỏi nhóm.", Code: "permission"}
		case http.StatusConflict:
			return "", &adsError{Msg: "Bot này đang được phần mềm khác sử dụng. Hãy tạo bot riêng cho PagePilot ở @BotFather.", Code: "invalid"}
		case http.StatusTooManyRequests:
			return "", &adsError{Msg: "Telegram đang giới hạn lượt gửi. Hãy thử lại sau ít phút.", Code: "rate_limited"}
		}
		return "", &adsError{Msg: "Telegram báo lỗi: " + r.Description, Code: "invalid"}
	}
	if out != nil {
		return "", adsDecode(r.Result, out)
	}
	return "", nil
}

// alertOf trả cài đặt đã lưu, hoặc mặc định (chưa ghi vào database)
func (h *AdsHandler) alertOf(ws int64) models.AdAlert {
	var a models.AdAlert
	if h.DB.Where("workspace_id = ?", ws).Limit(1).Find(&a).RowsAffected == 0 {
		a = models.AdAlert{WorkspaceID: ws, SendHour: 8, Timezone: "Asia/Ho_Chi_Minh", Days: 7, UseAI: true, TargetCurrency: "VND", TargetRoas: 3}
	}
	return a
}

const (
	chanTelegram = "telegram"
	chanZalo     = "zalo"
)

// alertChannel trỏ thẳng vào các cột của một kênh trong AdAlert, để nối / gỡ / gửi dùng chung một đoạn mã.
type alertChannel struct {
	key                         string
	enc, bot, chatID, chatTitle *string
}

func alertChannels(a *models.AdAlert) []alertChannel {
	return []alertChannel{
		{chanTelegram, &a.EncBotToken, &a.BotName, &a.ChatID, &a.ChatTitle},
		{chanZalo, &a.EncZaloToken, &a.ZaloBotName, &a.ZaloChatID, &a.ZaloChatTitle},
	}
}

func alertChannelOf(a *models.AdAlert, key string) (alertChannel, bool) {
	for _, ch := range alertChannels(a) {
		if ch.key == key || (key == "" && ch.key == chanTelegram) {
			return ch, true
		}
	}
	return alertChannel{}, false
}

func alertHasChat(a *models.AdAlert) bool { return a.ChatID != "" || a.ZaloChatID != "" }

func (h *AdsHandler) botToken(c *gin.Context, ch alertChannel) (string, bool) {
	tok, err := security.DecryptSecret(*ch.enc, h.Cfg.JWTSecret)
	if err != nil || tok == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Chưa nối bot."})
		return "", false
	}
	return tok, true
}

func (h *AdsHandler) sendAlertJSON(c *gin.Context, a models.AdAlert) {
	c.JSON(http.StatusOK, gin.H{"alert": a, "timezones": autoTimezones, "ai_ready": h.ask != nil})
}

func (h *AdsHandler) GetAlert(c *gin.Context) { h.sendAlertJSON(c, h.alertOf(wsID(c))) }

func (h *AdsHandler) saveAlert(c *gin.Context, a *models.AdAlert) bool {
	if err := h.DB.Save(a).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Không lưu được cài đặt báo cáo."})
		return false
	}
	h.wake.Wake()
	return true
}

// ConnectBot POST /ads/alert/bot {channel, token}
func (h *AdsHandler) ConnectBot(c *gin.Context) {
	var req struct {
		Channel string `json:"channel"`
		Token   string `json:"token"`
	}
	a := h.alertOf(wsID(c))
	bad := c.ShouldBindJSON(&req) != nil
	ch, ok := alertChannelOf(&a, req.Channel)
	token := strings.TrimSpace(req.Token)
	switch {
	case bad || !ok:
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	case ch.key == chanTelegram && !botTokenRe.MatchString(token):
		c.JSON(http.StatusBadRequest, gin.H{"error": "Mã bot không đúng dạng. Hãy chép nguyên mã mà @BotFather gửi, ví dụ 123456789:AA..."})
		return
	case ch.key == chanZalo && !zaloTokenRe.MatchString(token):
		c.JSON(http.StatusBadRequest, gin.H{"error": "Mã bot không đúng dạng. Hãy chép nguyên Bot Token mà Zalo Bot Manager gửi."})
		return
	}
	if !allowImport(uint(wsID(c))) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "Bạn thao tác quá nhanh, vui lòng thử lại sau ít phút."})
		return
	}
	var name string
	var err error
	if ch.key == chanZalo {
		name, err = h.zaloName(c.Request.Context(), token)
	} else {
		var me struct {
			Username string `json:"username"`
		}
		_, err = h.telegram(c.Request.Context(), token, "getMe", map[string]any{}, &me)
		name = me.Username
	}
	if err != nil {
		h.fail(c, err)
		return
	}
	enc, err := security.EncryptSecret(token, h.Cfg.JWTSecret)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Không mã hoá được khoá."})
		return
	}
	if *ch.bot != name { // bot khác chưa chắc gửi được vào nơi nhận cũ
		*ch.chatID, *ch.chatTitle = "", ""
	}
	*ch.enc, *ch.bot, a.LastError = enc, name, ""
	a.Enabled = a.Enabled && alertHasChat(&a)
	if h.saveAlert(c, &a) {
		h.sendAlertJSON(c, a)
	}
}

// RemoveBot DELETE /ads/alert/bot?channel=
func (h *AdsHandler) RemoveBot(c *gin.Context) {
	a := h.alertOf(wsID(c))
	ch, ok := alertChannelOf(&a, c.Query("channel"))
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	*ch.enc, *ch.bot, *ch.chatID, *ch.chatTitle, a.LastError = "", "", "", "", ""
	a.Enabled = a.Enabled && alertHasChat(&a) // kênh còn lại vẫn chạy tiếp
	if h.saveAlert(c, &a) {
		h.sendAlertJSON(c, a)
	}
}

type telegramChat struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	First    string `json:"first_name"`
	Last     string `json:"last_name"`
	Username string `json:"username"`
}

func (t telegramChat) name() string {
	for _, s := range []string{t.Title, strings.TrimSpace(t.First + " " + t.Last), t.Username} {
		if s != "" {
			return oneLine(s, 200)
		}
	}
	return strconv.FormatInt(t.ID, 10)
}

type alertChat struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// FindChats POST /ads/alert/chats?channel=: những nơi vừa nhắn cho bot hoặc vừa thêm bot vào
func (h *AdsHandler) FindChats(c *gin.Context) {
	a := h.alertOf(wsID(c))
	ch, ok := alertChannelOf(&a, c.Query("channel"))
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	tok, ok := h.botToken(c, ch)
	if !ok {
		return
	}
	find := h.telegramChats
	if ch.key == chanZalo {
		find = h.zaloChats
	}
	chats, err := find(c.Request.Context(), tok)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"chats": chats})
}

// telegramChats: Telegram chỉ giữ tin nhắn tới bot trong 24 giờ
func (h *AdsHandler) telegramChats(ctx context.Context, tok string) ([]alertChat, error) {
	var ups []struct {
		Message *struct {
			Chat telegramChat `json:"chat"`
		} `json:"message"`
		ChannelPost *struct {
			Chat telegramChat `json:"chat"`
		} `json:"channel_post"`
		Member *struct {
			Chat telegramChat `json:"chat"`
		} `json:"my_chat_member"`
	}
	in := map[string]any{"limit": 100, "timeout": 0, "allowed_updates": []string{"message", "channel_post", "my_chat_member"}}
	if _, err := h.telegram(ctx, tok, "getUpdates", in, &ups); err != nil {
		return nil, err
	}
	chats := []alertChat{}
	seen := map[int64]bool{}
	for i := len(ups) - 1; i >= 0; i-- { // mới nhất trước
		var ch telegramChat
		switch u := ups[i]; {
		case u.Message != nil:
			ch = u.Message.Chat
		case u.ChannelPost != nil:
			ch = u.ChannelPost.Chat
		case u.Member != nil:
			ch = u.Member.Chat
		}
		if ch.ID != 0 && !seen[ch.ID] {
			seen[ch.ID] = true
			chats = append(chats, alertChat{strconv.FormatInt(ch.ID, 10), ch.name()})
		}
	}
	return chats, nil
}

// SaveAlert PUT /ads/alert
func (h *AdsHandler) SaveAlert(c *gin.Context) {
	var req models.AdAlert
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	zone := false
	for _, z := range autoTimezones {
		zone = zone || z == req.Timezone
	}
	bad := func(v float64) bool { return !(v >= 0 && v <= adsMaxBudget) }
	if !zone || req.SendHour < 0 || req.SendHour > 23 || req.Days < 1 || req.Days > 30 || len(req.TargetCurrency) > 8 ||
		bad(req.TargetRoas) || bad(req.TargetMessageCost) || bad(req.TargetResultCost) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	a := h.alertOf(wsID(c))
	if req.ChatID != a.ChatID && req.ChatID != "" {
		tg, _ := alertChannelOf(&a, chanTelegram)
		tok, ok := h.botToken(c, tg)
		if !ok {
			return
		}
		if !chatIDRe.MatchString(req.ChatID) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Nơi nhận Telegram không hợp lệ."})
			return
		}
		var ch telegramChat
		if _, err := h.telegram(c.Request.Context(), tok, "getChat", map[string]any{"chat_id": req.ChatID}, &ch); err != nil {
			h.fail(c, err)
			return
		}
		a.ChatID, a.ChatTitle = req.ChatID, ch.name()
	}
	if req.ZaloChatID != a.ZaloChatID && req.ZaloChatID != "" {
		// Zalo không có lệnh tra cứu nơi nhận: chỉ kiểm dạng mã, tên hiển thị lấy theo lần tìm vừa rồi
		if a.EncZaloToken == "" || !zaloChatRe.MatchString(req.ZaloChatID) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Nơi nhận Zalo không hợp lệ."})
			return
		}
		a.ZaloChatID, a.ZaloChatTitle = req.ZaloChatID, oneLine(req.ZaloChatTitle, 200)
	}
	if req.Enabled && !alertHasChat(&a) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Hãy chọn nơi nhận trước khi bật báo cáo."})
		return
	}
	a.Enabled, a.SendHour, a.Timezone, a.Days, a.UseAI = req.Enabled, req.SendHour, req.Timezone, req.Days, req.UseAI
	a.TargetRoas, a.TargetCurrency, a.TargetMessageCost, a.TargetResultCost = req.TargetRoas, req.TargetCurrency, req.TargetMessageCost, req.TargetResultCost
	a.NextRunAt, a.Fails, a.LastError, a.Pending = nextAlertRun(h.now(), a.SendHour, a.Timezone), 0, "", ""
	if h.saveAlert(c, &a) {
		h.sendAlertJSON(c, a)
	}
}

// SendAlertNow POST /ads/alert/send
func (h *AdsHandler) SendAlertNow(c *gin.Context) {
	a := h.alertOf(wsID(c))
	if !alertHasChat(&a) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Hãy chọn nơi nhận trước."})
		return
	}
	if !allowImport(uint(wsID(c))) || (a.UseAI && !insightsLimiter.allow(uint(wsID(c)))) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "Bạn thao tác quá nhanh, vui lòng thử lại sau ít phút."})
		return
	}
	if _, err := h.deliver(c.Request.Context(), a, ""); err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Đã gửi báo cáo."})
}

// ----------------------------------------------------------------- Soạn và gửi

// deliver phân tích một lần rồi gửi tới từng kênh đã chọn nơi nhận. only khác rỗng = chỉ gửi các kênh có tên trong đó.
// failed là các kênh chưa gửi được, để lần thử lại không gửi trùng vào kênh đã nhận.
func (h *AdsHandler) deliver(ctx context.Context, a models.AdAlert, only string) (failed string, err error) {
	res := h.analyze(ctx, a.WorkspaceID, a)
	if a.UseAI {
		h.addAI(&res)
	}
	var bad, msgs []string
	sent := false
	for _, ch := range alertChannels(&a) {
		if *ch.chatID == "" || (only != "" && !strings.Contains(only, ch.key)) {
			continue
		}
		tok, derr := security.DecryptSecret(*ch.enc, h.Cfg.JWTSecret)
		var e error
		switch {
		case derr != nil || tok == "":
			e = &adsError{Msg: "Không đọc được mã bot đã lưu. Hãy nối lại bot.", Code: "reconnect"}
		case ch.key == chanZalo:
			e = h.sendZalo(ctx, tok, *ch.chatID, alertBlocks(res))
		default:
			e = h.sendTelegram(ctx, a.ID, tok, *ch.chatID, alertText(res))
		}
		if e != nil {
			bad, msgs, err = append(bad, ch.key), append(msgs, e.Error()), e
			continue
		}
		sent = true
	}
	up := map[string]any{}
	if sent {
		up["last_sent_at"] = h.now()
	}
	if len(bad) == 0 {
		up["last_error"], up["fails"], up["pending"] = "", 0, ""
	} else if len(bad) > 1 {
		err = &adsError{Msg: strings.Join(msgs, " "), Code: "invalid"}
	}
	if len(up) > 0 {
		h.DB.Model(&models.AdAlert{}).Where("id = ?", a.ID).Updates(up)
	}
	return strings.Join(bad, ","), err
}

func (h *AdsHandler) sendTelegram(ctx context.Context, alertID uint, tok, chat, text string) error {
	in := map[string]any{"chat_id": chat, "text": text, "parse_mode": "HTML", "link_preview_options": map[string]any{"is_disabled": true}}
	moved, err := h.telegram(ctx, tok, "sendMessage", in, nil)
	if moved != "" {
		h.DB.Model(&models.AdAlert{}).Where("id = ?", alertID).Update("chat_id", moved)
		in["chat_id"] = moved
		_, err = h.telegram(ctx, tok, "sendMessage", in, nil)
	}
	return err
}

// SendTelegram gửi một tin chữ thuần vào cuộc trò chuyện đã nối với bot (dùng chung cho "Tạo bài tự động")
func (h *AdsHandler) SendTelegram(ws int64, text string) error {
	a := h.alertOf(ws)
	tok, err := security.DecryptSecret(a.EncBotToken, h.Cfg.JWTSecret)
	if err != nil || tok == "" || a.ChatID == "" {
		return &adsError{Msg: "Chưa nối bot Telegram."}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	in := map[string]any{"chat_id": a.ChatID, "text": cutRunes(text, telegramMaxRunes)}
	moved, err := h.telegram(ctx, tok, "sendMessage", in, nil)
	if moved != "" {
		h.DB.Model(&models.AdAlert{}).Where("id = ?", a.ID).Update("chat_id", moved)
		in["chat_id"] = moved
		_, err = h.telegram(ctx, tok, "sendMessage", in, nil)
	}
	return err
}

func alertChange(now, before float64) string {
	if before <= 0 || now <= 0 {
		return ""
	}
	p := (now - before) / before * 100
	if p >= 0 {
		return fmt.Sprintf(" (+%.0f%%)", p)
	}
	return fmt.Sprintf(" (%.0f%%)", p)
}

// alertText ghép từng khối và dừng trước giới hạn của Telegram, không cắt giữa thẻ HTML.
func alertText(r adsAnalysis) string {
	blocks := alertBlocks(r)
	out := blocks[0]
	for _, b := range blocks[1:] {
		if len([]rune(out))+len([]rune(b))+2 > telegramMaxRunes {
			continue // khối quá dài thì bỏ, khối ngắn hơn phía sau vẫn được giữ
		}
		out += "\n\n" + b
	}
	return out
}

// alertBlocks soạn báo cáo thành từng khối HTML (chỉ dùng thẻ <b>); khối đầu là tiêu đề.
func alertBlocks(r adsAnalysis) []string {
	esc := html.EscapeString
	d := func(s string) string { return s[8:10] + "/" + s[5:7] }
	period := d(r.From) + " – " + d(r.To)
	if r.From == r.To {
		period = d(r.To)
	}
	blocks := []string{"📊 <b>Báo cáo quảng cáo</b> " + period}
	if r.Accounts == 0 {
		return append(blocks, "Chưa kết nối tài khoản quảng cáo nào.")
	}
	for _, e := range r.Errors {
		blocks = append(blocks, "⚠️ Không lấy được số liệu "+esc(cutRunes(e, 250)))
	}
	for _, cur := range sortedKeys(r.Totals) {
		t, p := r.Totals[cur], r.Prev[cur]
		line := "Chi phí: <b>" + adsMoney(t.Spend, cur) + "</b>" + alertChange(t.Spend, p.Spend)
		if t.Messages > 0 {
			line += "\nTin nhắn: <b>" + adsCount(t.Messages) + "</b>" + alertChange(t.Messages, p.Messages)
		}
		if t.Conversions > 0 {
			line += "\nMua / chuyển đổi: <b>" + adsCount(t.Conversions) + "</b>" + alertChange(t.Conversions, p.Conversions)
		}
		blocks = append(blocks, line)
	}
	part := func(verdict, title string) {
		n, more := 0, 0
		for _, it := range r.Items {
			if it.Verdict != verdict {
				continue
			}
			if n++; n > alertItemsPerPart {
				more++
				continue
			}
			s := ""
			if n == 1 {
				s = title + "\n"
			}
			label := "Facebook"
			if it.Platform == models.AdPlatformGoogle {
				label = "Google"
			}
			s += "• <b>" + esc(cutRunes(it.Name, 70)) + "</b> (" + label + ")\n" + esc(it.Reason)
			if it.Tip != "" {
				s += "\n👉 " + esc(it.Tip)
			}
			blocks = append(blocks, s)
		}
		if more > 0 {
			blocks = append(blocks, fmt.Sprintf("… và %d chiến dịch khác", more))
		}
	}
	part("good", "✅ <b>Chiến dịch tốt</b>")
	part("bad", "🔻 <b>Cần xem lại</b>")
	if len(r.Items) == 0 && len(r.Errors) == 0 {
		blocks = append(blocks, "Không có chiến dịch nào đang bật và tiêu tiền trong kỳ này.")
	} else if len(r.Items) > 0 && r.Items[0].Verdict == "watch" {
		blocks = append(blocks, fmt.Sprintf("Chưa có chiến dịch nào nổi bật hẳn. %d chiến dịch đang ở mức bình thường hoặc chưa đủ dữ liệu.", len(r.Items)))
	}
	if r.AI != "" {
		s := "🤖 <b>Nhận xét của AI</b>\n" + esc(r.AI)
		for _, t := range r.AITips {
			s += "\n• " + esc(t)
		}
		blocks = append(blocks, s)
	}
	return blocks
}

func sortedKeys(m map[string]AdMetrics) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ----------------------------------------------------------------- Lịch gửi

// nextAlertRun: lần kế tiếp đồng hồ ở múi giờ đó chỉ đúng `hour` giờ
func nextAlertRun(now time.Time, hour int, zone string) time.Time {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		loc = time.UTC
	}
	n := now.In(loc)
	t := time.Date(n.Year(), n.Month(), n.Day(), hour, 0, 0, 0, loc)
	if !t.After(now) {
		t = time.Date(n.Year(), n.Month(), n.Day()+1, hour, 0, 0, 0, loc)
	}
	return t
}

// RunAlerts chạy mãi trong nền. Máy chủ ngủ quên giờ gửi thì gửi bù ngay khi thức dậy.
func (h *AdsHandler) RunAlerts() {
	h.wake.Sleep(30 * time.Second)
	for {
		h.runDueAlerts()
		wait := idleSleep
		var next models.AdAlert
		if h.DB.Where("enabled = ?", true).Order("next_run_at").Limit(1).Find(&next).RowsAffected > 0 {
			wait = min(wait, time.Until(next.NextRunAt))
		}
		h.wake.Sleep(max(wait, 10*time.Second))
	}
}

func (h *AdsHandler) runDueAlerts() {
	var due []models.AdAlert
	h.DB.Where("enabled = ? AND next_run_at <= ?", true, h.now()).Order("next_run_at").Limit(50).Find(&due)
	for _, a := range due {
		h.runAlert(a)
	}
}

func (h *AdsHandler) runAlert(a models.AdAlert) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[ads] báo cáo của không gian %d gặp lỗi bất ngờ: %v", a.WorkspaceID, r)
		}
	}()
	// Nhận lượt trước khi gửi: hai máy chủ cùng chạy lúc deploy cũng chỉ một bên gửi
	next := nextAlertRun(h.now(), a.SendHour, a.Timezone)
	if h.DB.Model(&models.AdAlert{}).Where("id = ? AND enabled = ? AND next_run_at <= ?", a.ID, true, h.now()).Update("next_run_at", next).RowsAffected == 0 {
		return
	}
	var active int64
	h.DB.Model(&models.User{}).Where("id = ? AND is_active = ?", a.WorkspaceID, true).Count(&active)
	if active == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	failed, err := h.deliver(ctx, a, a.Pending)
	if err == nil {
		return
	}
	up := map[string]any{"last_error": err.Error(), "fails": a.Fails + 1, "pending": failed}
	if a.Fails+1 < alertMaxFails {
		if t := h.now().Add(alertRetryAfter); t.Before(next) {
			up["next_run_at"] = t
		}
	} else {
		up["fails"], up["pending"] = 0, "" // hết lượt thử hôm nay, mai chạy lại từ đầu
	}
	h.DB.Model(&models.AdAlert{}).Where("id = ?", a.ID).Updates(up)
}
