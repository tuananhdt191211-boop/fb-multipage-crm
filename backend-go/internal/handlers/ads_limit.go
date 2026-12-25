package handlers

// Hạn mức chi tiêu của tài khoản quảng cáo (xem docs/ads-manager.md). Hai loại, dùng riêng hay cùng lúc đều được:
//   - Hạn mức trên Facebook (spend_cap): Facebook tự dừng mọi quảng cáo khi chạm. Google không có loại tương đương qua API.
//   - PagePilot canh theo ngày / tháng, cho cả hai nền tảng: báo khi tới 80% và 100%, tắt chiến dịch nếu khách chọn.
//
//   GET /ads/accounts/:id/limit             cài đặt + số đã tiêu
//   PUT /ads/accounts/:id/limit             {amount, period, pause}; amount = 0 là tắt
//   PUT /ads/accounts/:id/limit/platform    {action: set | reset | remove, amount}

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"fb-multipage-crm/internal/models"
	"fb-multipage-crm/internal/security"

	"github.com/gin-gonic/gin"
)

const (
	limitEvery    = 15 * time.Minute // số tiền trên nền tảng cũng cập nhật chậm vài phút, hỏi dày hơn không chính xác hơn
	limitReload   = 6 * time.Hour
	limitWarn     = 80
	limitPausing  = 99 // đã chạm mức nhưng chưa tắt hết chiến dịch: lượt sau làm tiếp
	limitFull     = 100
	limitUserName = "Tự động (hạn mức)"
)

// adsCap: hạn mức do chính nền tảng giữ. Cap = 0: không giới hạn.
type adsCap struct {
	Cap   float64 `json:"cap"`
	Spent float64 `json:"spent"` // tính từ lần đặt / đặt lại gần nhất
}

// adsCapper: nền tảng tự dừng quảng cáo khi chạm hạn mức (chỉ Facebook)
type adsCapper interface {
	spendCap(ctx context.Context, a models.AdAccount, cred string) (adsCap, error)
	setSpendCap(ctx context.Context, a models.AdAccount, cred, action string, amount float64) error
}

func (m *metaAds) spendCap(ctx context.Context, a models.AdAccount, cred string) (adsCap, error) {
	var r struct {
		Cap   adsNum `json:"spend_cap"`
		Spent adsNum `json:"amount_spent"`
	}
	err := m.call(ctx, http.MethodGet, "act_"+a.ExternalID, url.Values{"fields": {"spend_cap,amount_spent"}}, cred, &r)
	unit := float64(metaCurrencyUnit(a.Currency))
	return adsCap{float64(r.Cap) / unit, float64(r.Spent) / unit}, err
}

// setSpendCap: Facebook ĐỌC spend_cap ra theo đơn vị nhỏ nhất (xu) nhưng GHI theo đơn vị chính (23.50 = 23,50 đô la).
// Gửi spend_cap = 0 không gỡ được hạn mức, phải dùng spend_cap_action = delete.
func (m *metaAds) setSpendCap(ctx context.Context, a models.AdAccount, cred, action string, amount float64) error {
	switch action {
	case "reset":
		return m.update(ctx, cred, "act_"+a.ExternalID, "spend_cap_action", "reset")
	case "remove":
		return m.update(ctx, cred, "act_"+a.ExternalID, "spend_cap_action", "delete")
	}
	return m.update(ctx, cred, "act_"+a.ExternalID, "spend_cap", strconv.FormatFloat(amount, 'f', -1, 64))
}

// spend: tổng tiền đã tiêu của cả tài khoản, một lượt gọi
func (m *metaAds) spend(ctx context.Context, a models.AdAccount, cred, from, to string) (float64, error) {
	rows, _, err := metaList[metaInsight](ctx, m, "act_"+a.ExternalID+"/insights", url.Values{
		"level": {"account"}, "fields": {"spend"}, "time_range": {fmt.Sprintf(`{"since":"%s","until":"%s"}`, from, to)},
	}, cred)
	total := 0.0
	for _, r := range rows {
		total += float64(r.Spend)
	}
	return total, err
}

func (g *googleAds) spend(ctx context.Context, a models.AdAccount, cred, from, to string) (float64, error) {
	rows, _, err := g.search(ctx, a.ExternalID, a.LoginCustomerID, cred, fmt.Sprintf("SELECT metrics.cost_micros FROM customer WHERE segments.date BETWEEN '%s' AND '%s'", from, to))
	total := 0.0
	for _, r := range rows {
		total += float64(r.Metrics.CostMicros) / 1e6
	}
	return total, err
}

// limitSpan: ngày đầu và ngày hiện tại của kỳ, theo múi giờ của tài khoản quảng cáo
func limitSpan(a models.AdAccount, period string, now time.Time) (from, to string) {
	loc, err := time.LoadLocation(a.Timezone)
	if err != nil {
		loc = time.UTC
	}
	n := now.In(loc)
	to = n.Format(adDateLayout)
	if period == "month" {
		return to[:8] + "01", to
	}
	return to, to
}

func limitKey(a models.AdAccount, now time.Time) string {
	from, _ := limitSpan(a, a.LimitPeriod, now)
	return a.LimitPeriod + " " + from
}

// limitLevel: mức đã xử lý trong kỳ hiện tại (0 | 80 | 99 | 100). LimitMark = "day 2026-12-25|80".
func limitLevel(a models.AdAccount, now time.Time) int {
	key, lv, _ := strings.Cut(a.LimitMark, "|")
	if a.LimitAmount <= 0 || key != limitKey(a, now) {
		return 0
	}
	n, _ := strconv.Atoi(lv)
	return n
}

// ----------------------------------------------------------------- API

func (h *AdsHandler) GetLimit(c *gin.Context) {
	a, p, cred, ok := h.load(c)
	if !ok {
		return
	}
	// Lỗi nền tảng không chặn cả hộp thoại: token hỏng vẫn phải tắt được hạn mức
	out := gin.H{"amount": a.LimitAmount, "period": a.LimitPeriod, "pause": a.LimitPause, "level": limitLevel(a, h.now()), "watch_error": a.LimitError,
		"platform": nil, "spent_day": nil, "spent_month": nil, "error": "", "can_notify": alertHasChat(new(h.alertOf(a.WorkspaceID)))}
	ctx := c.Request.Context()
	for _, period := range []string{"day", "month"} {
		from, to := limitSpan(a, period, h.now())
		if v, err := p.spend(ctx, a, cred, from, to); err != nil {
			out["error"] = err.Error()
		} else {
			out["spent_"+period] = v
		}
	}
	if cp, ok := p.(adsCapper); ok {
		if v, err := cp.spendCap(ctx, a, cred); err != nil {
			out["error"] = err.Error()
		} else {
			out["platform"] = v
		}
	}
	c.JSON(http.StatusOK, out)
}

func (h *AdsHandler) SaveLimit(c *gin.Context) {
	a, _, _, ok := h.load(c)
	if !ok {
		return
	}
	var req struct {
		Amount float64 `json:"amount"`
		Period string  `json:"period"`
		Pause  bool    `json:"pause"`
	}
	if c.ShouldBindJSON(&req) != nil || (req.Period != "day" && req.Period != "month") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	amount := adsRound(req.Amount, a.Currency)
	if !(req.Amount >= 0) || amount > adsMaxBudget || (req.Amount > 0 && amount == 0) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Hạn mức không hợp lệ."})
		return
	}
	up := map[string]any{"limit_amount": amount, "limit_period": req.Period, "limit_pause": req.Pause, "limit_mark": "", "limit_error": ""}
	if err := h.DB.Model(&models.AdAccount{}).Where("id = ?", a.ID).Updates(up).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Không lưu được hạn mức."})
		return
	}
	h.limitsChanged()
	c.JSON(http.StatusOK, gin.H{"amount": amount, "period": req.Period, "pause": req.Pause})
}

func (h *AdsHandler) SavePlatformLimit(c *gin.Context) {
	a, p, cred, ok := h.load(c)
	if !ok {
		return
	}
	cp, ok := p.(adsCapper)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Google Ads không cho đặt hạn mức tài khoản từ bên ngoài."})
		return
	}
	var req struct {
		Action string  `json:"action"`
		Amount float64 `json:"amount"`
	}
	if c.ShouldBindJSON(&req) != nil || (req.Action != "set" && req.Action != "reset" && req.Action != "remove") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	amount := adsRound(req.Amount, a.Currency)
	if req.Action == "set" && (!(amount > 0) || amount > adsMaxBudget) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Hạn mức không hợp lệ."})
		return
	}
	ctx := c.Request.Context()
	old, err := cp.spendCap(ctx, a, cred)
	if err != nil {
		h.fail(c, err)
		return
	}
	if req.Action == "reset" && old.Cap <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Tài khoản này chưa có hạn mức trên Facebook."})
		return
	}
	want := map[string]float64{"set": amount, "reset": old.Cap, "remove": 0}[req.Action]
	err = cp.setSpendCap(ctx, a, cred, req.Action, amount)
	now := old
	if err == nil {
		// Đọc lại: chỉ tin con số Facebook thật sự đang giữ, vì sai đơn vị ở đây là sai gấp 100 lần
		if now, err = cp.spendCap(ctx, a, cred); err != nil {
			err = &adsError{Msg: "Đã gửi thay đổi nhưng chưa đọc lại được từ Facebook. Hãy mở lại hạn mức để kiểm tra.", Code: "network"}
		} else if math.Abs(now.Cap-want) > 0.005 {
			err = &adsError{Msg: "Facebook đang giữ hạn mức khác với số bạn nhập: " + adsMoney(now.Cap, a.Currency) + ". Hãy kiểm tra lại trong Trình quản lý quảng cáo."}
		}
	} else if ae := (*adsError)(nil); errors.As(err, &ae) && ae.Code == "network" {
		err = &adsError{Msg: "Mất kết nối khi đang gửi thay đổi nên chưa chắc đã áp dụng. Hãy mở lại hạn mức để kiểm tra.", Code: "network"}
	}
	num := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	e := AdEntity{ID: a.ExternalID, Name: a.Name}
	if req.Action == "reset" {
		h.record(c, a, e, "limit_zero", num(old.Spent), num(now.Spent), err)
	} else {
		h.record(c, a, e, "limit", num(old.Cap), num(want), err)
	}
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"platform": now})
}

// ----------------------------------------------------------------- Canh hạn mức

func (h *AdsHandler) limitsChanged() {
	h.limitDirty.Store(true)
	h.limitWake.Wake()
}

func (h *AdsHandler) limitedAccounts() []models.AdAccount {
	var list []models.AdAccount
	h.DB.Where("limit_amount > 0 AND workspace_id IN (?)", h.DB.Model(&models.User{}).Select("id").Where("is_active = ?", true)).Find(&list)
	return list
}

// RunLimits chạy mãi trong nền. Danh sách giữ trong RAM, chỉ đụng database khi có thay đổi, để Neon được nghỉ.
func (h *AdsHandler) RunLimits() {
	h.limitWake.Sleep(45 * time.Second)
	var list []models.AdAccount
	var loaded time.Time
	for {
		if h.limitDirty.Swap(false) || time.Since(loaded) > limitReload {
			list, loaded = h.limitedAccounts(), time.Now()
		}
		for i := range list {
			h.checkLimit(&list[i])
		}
		wait := limitEvery
		if len(list) == 0 {
			wait = limitReload
		}
		if !h.limitDirty.Load() {
			h.limitWake.Sleep(wait)
		}
	}
}

// updateLimit chỉ ghi khi hạn mức vẫn như lúc đọc: khách vừa đổi hoặc máy chủ khác vừa xử lý thì bỏ qua và đọc lại.
func (h *AdsHandler) updateLimit(a *models.AdAccount, mark string) bool {
	if h.DB.Model(&models.AdAccount{}).Where("id = ? AND limit_mark = ? AND limit_amount = ? AND limit_period = ? AND limit_pause = ?", a.ID, a.LimitMark, a.LimitAmount, a.LimitPeriod, a.LimitPause).
		Update("limit_mark", mark).RowsAffected == 0 {
		h.limitDirty.Store(true)
		return false
	}
	a.LimitMark = mark
	return true
}

func (h *AdsHandler) checkLimit(a *models.AdAccount) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[ads] canh hạn mức tài khoản %d gặp lỗi bất ngờ: %v", a.ID, r)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	now := h.now()
	have := limitLevel(*a, now)
	if have >= limitFull {
		return
	}
	p := h.platforms[a.Platform]
	from, to := limitSpan(*a, a.LimitPeriod, now)
	cred, err := security.DecryptSecret(a.EncCredential, h.Cfg.JWTSecret)
	if err != nil || cred == "" {
		err = &adsError{Msg: "Không đọc được khoá đã lưu. Hãy kết nối lại tài khoản quảng cáo.", Code: "reconnect"}
	}
	spent := 0.0
	if err == nil {
		spent, err = p.spend(ctx, *a, cred, from, to)
	}
	title := "<b>" + html.EscapeString(a.Name) + "</b> (" + map[string]string{models.AdPlatformMeta: "Facebook", models.AdPlatformGoogle: "Google"}[a.Platform] + ")"
	h.limitFailed(ctx, a, title, err)
	if err != nil || spent < a.LimitAmount*limitWarn/100 {
		return
	}
	name := map[string]string{"day": "hôm nay", "month": "tháng này"}[a.LimitPeriod]
	line := fmt.Sprintf("%s\nĐã tiêu %s: <b>%s</b> / hạn mức %s", title, name, adsMoney(spent, a.Currency), adsMoney(a.LimitAmount, a.Currency))
	key := limitKey(*a, now)
	mark := func(level int) bool { return h.updateLimit(a, fmt.Sprintf("%s|%d", key, level)) }
	switch {
	case spent < a.LimitAmount:
		if have < limitWarn && mark(limitWarn) {
			h.notify(ctx, a.WorkspaceID, "⚠️ <b>Sắp chạm hạn mức quảng cáo</b>", line)
		}
	case !a.LimitPause:
		if mark(limitFull) {
			h.notify(ctx, a.WorkspaceID, "🛑 <b>Đã chạm hạn mức quảng cáo</b>", line, "Quảng cáo vẫn đang chạy vì bạn chọn chỉ báo. Hãy vào PagePilot nếu muốn tắt.")
		}
	default:
		// Ghi 99 trước, 100 sau khi tắt xong: máy chủ dừng giữa chừng thì lượt sau làm tiếp
		if have < limitPausing && !mark(limitPausing) {
			return
		}
		done, failed := h.pauseAll(ctx, *a, p, cred, from, to)
		if failed == nil {
			if mark(limitFull) {
				h.notify(ctx, a.WorkspaceID, "🛑 <b>Đã chạm hạn mức quảng cáo</b>", line, fmt.Sprintf("PagePilot đã tắt %d chiến dịch. Bạn cần tự bật lại khi muốn chạy tiếp.", done))
			}
		} else if have < limitPausing {
			h.notify(ctx, a.WorkspaceID, "🛑 <b>Đã chạm hạn mức nhưng chưa tắt hết quảng cáo</b>", line, "Lỗi: "+html.EscapeString(failed.Error())+"\nPagePilot sẽ thử lại sau ít phút. Để chắc chắn, hãy tự kiểm tra trên nền tảng.")
		}
	}
}

// limitFailed ghi lại khi không đọc được số tiền: khách phải biết hạn mức đang không được canh.
func (h *AdsHandler) limitFailed(ctx context.Context, a *models.AdAccount, title string, err error) {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	if msg == a.LimitError {
		return
	}
	h.DB.Model(&models.AdAccount{}).Where("id = ?", a.ID).Update("limit_error", msg)
	a.LimitError = msg
	var ae *adsError
	if errors.As(err, &ae) && (ae.Code == "reconnect" || ae.Code == "permission") { // lỗi mạng, quá lượt gọi sẽ tự hết
		h.notify(ctx, a.WorkspaceID, "⚠️ <b>Không canh được hạn mức quảng cáo</b>", title+"\n"+html.EscapeString(msg))
	}
}

// pauseAll tắt mọi chiến dịch đang bật, có ghi nhật ký. Gặp lỗi vẫn tắt tiếp các chiến dịch còn lại.
func (h *AdsHandler) pauseAll(ctx context.Context, a models.AdAccount, p adsPlatform, cred, from, to string) (done int, failed error) {
	rep, err := p.report(ctx, a, cred, from, to)
	if err != nil {
		return 0, err
	}
	for _, e := range rep.Campaigns {
		if !e.Active || e.State == "archived" || e.State == "ended" {
			continue
		}
		err := p.setActive(ctx, a, cred, e, false)
		h.logChange(a, e, "status", "on", "off", limitUserName, err)
		if err != nil {
			failed = err
			continue
		}
		done++
	}
	return done, failed
}

// notify gửi tin ngắn tới mọi nơi nhận đã chọn ở phần báo cáo, kể cả khi báo cáo hằng ngày đang tắt.
func (h *AdsHandler) notify(ctx context.Context, ws int64, blocks ...string) {
	set := h.alertOf(ws)
	for _, ch := range alertChannels(&set) {
		if *ch.chatID == "" {
			continue
		}
		tok, err := security.DecryptSecret(*ch.enc, h.Cfg.JWTSecret)
		if err == nil && ch.key == chanZalo {
			err = h.sendZalo(ctx, tok, *ch.chatID, blocks)
		} else if err == nil {
			err = h.sendTelegram(ctx, set.ID, tok, *ch.chatID, strings.Join(blocks, "\n\n"))
		}
		if err != nil {
			log.Printf("[ads] không gửi được báo hạn mức của không gian %d qua %s: %v", ws, ch.key, err)
		}
	}
}
