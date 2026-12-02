package handlers

// Hai section bán hàng: "Đếm ngược flash sale" (countdown) và "Popup mã giảm giá" (popup).
// Máy chủ chỉ làm sạch cấu hình (đúng kiểu, đúng khoảng giá trị); việc hiển thị do StoreRenderer / CountdownSection / DiscountPopup ở web.
//   countdown: heading, subtitle, end_at (RFC3339), expired_mode (message | hide), expired_text, button_text, button_link, show_days
//   popup:     heading, text, code (mã giảm giá sẽ hiện ra), image_url, collect_email, success_text, button_text,
//              trigger (delay | scroll | exit), delay_seconds, scroll_percent, show_again_days
// Mã giảm giá trong popup chỉ là chữ chủ shop nhập: mã có thật hay không do trang thanh toán kiểm tra (shop_discounts.go).

import (
	"strings"
	"time"
)

// pickOf giữ giá trị chuỗi nếu nằm trong danh sách cho phép, không thì dùng mặc định
func pickOf(data map[string]interface{}, key, def string, allowed ...string) {
	s, _ := data[key].(string)
	for _, a := range allowed {
		if s == a {
			return
		}
	}
	data[key] = def
}

// clampNum ép số (JSON luôn là float64) vào khoảng [min, max]; không phải số thì dùng mặc định
func clampNum(data map[string]interface{}, key string, def, min, max float64) {
	v, ok := data[key].(float64)
	if !ok {
		data[key] = def
		return
	}
	if v < min {
		v = min
	} else if v > max {
		v = max
	}
	data[key] = float64(int64(v))
}

func limitStr(data map[string]interface{}, key string, n int) {
	if s, ok := data[key].(string); ok {
		data[key] = trimTo(s, n)
	}
}

func keepBool(data map[string]interface{}, keys ...string) {
	for _, k := range keys {
		if _, ok := data[k].(bool); !ok {
			delete(data, k)
		}
	}
}

func normalizeCountdown(data map[string]interface{}) {
	end, _ := data["end_at"].(string)
	if t, err := time.Parse(time.RFC3339, strings.TrimSpace(end)); err == nil {
		data["end_at"] = t.UTC().Format(time.RFC3339)
	} else {
		data["end_at"] = "" // chưa đặt hạn: trang hiện nhắc chủ shop đặt ngày kết thúc
	}
	pickOf(data, "expired_mode", "message", "message", "hide")
	limitStr(data, "heading", 160)
	limitStr(data, "subtitle", 300)
	limitStr(data, "expired_text", 200)
	limitStr(data, "button_text", 60)
	keepBool(data, "show_days")
}

func normalizePopup(data map[string]interface{}) {
	pickOf(data, "trigger", "delay", "delay", "scroll", "exit")
	clampNum(data, "delay_seconds", 5, 1, 120)
	clampNum(data, "scroll_percent", 40, 10, 90)
	clampNum(data, "show_again_days", 7, 1, 60)
	code, _ := data["code"].(string)
	if code = normalizeDiscountCode(code); !discountCodeRe.MatchString(code) {
		code = "" // chữ lạ / quá dài: bỏ (mã thật chỉ gồm chữ không dấu, số, - và _)
	}
	data["code"] = code
	limitStr(data, "heading", 160)
	limitStr(data, "text", 400)
	limitStr(data, "success_text", 300)
	limitStr(data, "button_text", 60)
	keepBool(data, "collect_email")
}
