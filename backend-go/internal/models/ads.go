package models

import "time"

// Nền tảng quảng cáo
const (
	AdPlatformMeta   = "meta"
	AdPlatformGoogle = "google"
)

// AdAccount: một tài khoản quảng cáo Facebook / Google mà khách đã kết nối (xem docs/ads-manager.md).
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
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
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
	Action      string    `gorm:"size:10" json:"action"` // status | budget
	OldValue    string    `gorm:"size:40" json:"old_value"`
	NewValue    string    `gorm:"size:40" json:"new_value"`
	Error       string    `gorm:"type:text" json:"error"` // "" = thành công
	UserName    string    `gorm:"size:120" json:"user_name"`
	CreatedAt   time.Time `gorm:"index" json:"created_at"`
}
