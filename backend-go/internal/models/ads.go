package models

import "time"

// Nền tảng quảng cáo
const (
	AdPlatformMeta   = "meta"
	AdPlatformGoogle = "google"
	AdPlatformTikTok = "tiktok"
)

// AdAccount: một tài khoản quảng cáo Facebook / Google / TikTok mà khách đã kết nối (xem docs/ads-manager.md).
// Chiến dịch và số liệu KHÔNG lưu ở đây: luôn đọc trực tiếp từ nền tảng (có đệm ngắn trong RAM).
type AdAccount struct {
	ID              uint       `gorm:"primaryKey" json:"id"`
	WorkspaceID     int64      `gorm:"not null;uniqueIndex:idx_ad_account,priority:1" json:"-"`
	Platform        string     `gorm:"size:10;not null;uniqueIndex:idx_ad_account,priority:2" json:"platform"`
	ExternalID      string     `gorm:"size:40;not null;uniqueIndex:idx_ad_account,priority:3" json:"external_id"` // chỉ chữ số (không có act_ / dấu gạch)
	Name            string     `gorm:"size:200" json:"name"`
	Currency        string     `gorm:"size:8" json:"currency"`
	Timezone        string     `gorm:"size:60" json:"timezone"`
	LoginCustomerID string     `gorm:"size:40" json:"-"` // Google: tài khoản quản lý (MCC) dùng để truy cập; "" = truy cập thẳng
	EncCredential   string     `gorm:"type:text;not null" json:"-"`
	TokenExpiresAt  *time.Time `json:"token_expires_at"` // Facebook: lúc token hết hạn (nil = không hết hạn hoặc không biết)

	// Hạn mức PagePilot tự canh (ads_limit.go), tính theo tiền và múi giờ của tài khoản
	LimitAmount float64 `json:"limit_amount"`                 // 0 = không canh
	LimitPeriod string  `gorm:"size:10" json:"limit_period"`  // day | month
	LimitPause  bool    `json:"limit_pause"`                  // chạm mức thì tắt chiến dịch; false = chỉ báo
	LimitMark   string  `gorm:"size:40" json:"-"`             // mức đã xử lý trong kỳ: "day 2026-12-25|80"
	LimitError  string  `gorm:"type:text" json:"limit_error"` // lần canh gần nhất không đọc được số tiền
	LimitLevel  int     `gorm:"-" json:"limit_level"`         // 0 | 80 | 99 | 100

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// AdChange: nhật ký mỗi lần bật / tắt / đổi ngân sách từ PagePilot (vì các thao tác này ảnh hưởng tới tiền thật).
type AdChange struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	WorkspaceID int64     `gorm:"not null;index" json:"-"`
	Platform    string    `gorm:"size:10" json:"platform"`
	AccountName string    `gorm:"size:200" json:"account_name"`
	Currency    string    `gorm:"size:8" json:"currency"`
	TargetID    string    `gorm:"size:40" json:"target_id"`
	TargetName  string    `gorm:"size:300" json:"target_name"`
	Action      string    `gorm:"size:10" json:"action"` // status | budget | create | delete | limit | limit_zero
	OldValue    string    `gorm:"size:40" json:"old_value"`
	NewValue    string    `gorm:"size:40" json:"new_value"`
	Error       string    `gorm:"type:text" json:"error"` // "" = thành công
	UserName    string    `gorm:"size:120" json:"user_name"`
	CreatedAt   time.Time `gorm:"index" json:"created_at"`
}

// AdAlert: báo cáo quảng cáo tự gửi qua Telegram và / hoặc Zalo. Mỗi không gian dữ liệu một dòng.
// Không đặt `default:` cho số / bool: 0 và false là giá trị hợp lệ.
type AdAlert struct {
	ID          uint   `gorm:"primaryKey" json:"-"`
	WorkspaceID int64  `gorm:"not null;uniqueIndex" json:"-"`
	EncBotToken string `gorm:"type:text" json:"-"`
	BotName     string `gorm:"size:100" json:"bot_name"` // "" = chưa nối bot
	ChatID      string `gorm:"size:40" json:"chat_id"`
	ChatTitle   string `gorm:"size:200" json:"chat_title"`

	EncZaloToken  string `gorm:"type:text" json:"-"`
	ZaloBotName   string `gorm:"size:100" json:"zalo_bot_name"`
	ZaloChatID    string `gorm:"size:80" json:"zalo_chat_id"`
	ZaloChatTitle string `gorm:"size:200" json:"zalo_chat_title"`

	Enabled  bool   `gorm:"index" json:"enabled"`
	SendHour int    `json:"send_hour"` // 0–23 theo Timezone
	Timezone string `gorm:"size:60" json:"timezone"`
	Days     int    `json:"days"` // phân tích bao nhiêu ngày gần nhất, tính tới hết hôm qua
	UseAI    bool   `json:"use_ai"`

	// Mục tiêu (0 = tự so với các chiến dịch khác / kỳ trước). Hai mục chi phí chỉ áp dụng cho tài khoản dùng đúng loại tiền TargetCurrency.
	TargetRoas        float64 `json:"target_roas"`
	TargetCurrency    string  `gorm:"size:8" json:"target_currency"`
	TargetMessageCost float64 `json:"target_message_cost"`
	TargetResultCost  float64 `json:"target_result_cost"`

	// Quy đổi khi xem và khi báo cáo (ads_currency.go). Không ảnh hưởng ngân sách trên nền tảng.
	DisplayCurrency string `gorm:"size:8" json:"-"`    // "" = giữ tiền của từng tài khoản
	CustomRates     string `gorm:"type:text" json:"-"` // JSON {"USD":25500}: 1 USD = 25.500 DisplayCurrency; không có thì dùng tỉ giá tự động

	NextRunAt  time.Time  `gorm:"index" json:"next_run_at"`
	LastSentAt *time.Time `json:"last_sent_at"`
	LastError  string     `gorm:"type:text" json:"last_error"`
	Fails      int        `json:"-"`                // số lần gửi lỗi liên tiếp trong lượt hôm nay
	Pending    string     `gorm:"size:40" json:"-"` // lượt thử lại chỉ gửi kênh còn lỗi ("" = mọi kênh)
	CreatedAt  time.Time  `json:"-"`
	UpdatedAt  time.Time  `json:"-"`
}
