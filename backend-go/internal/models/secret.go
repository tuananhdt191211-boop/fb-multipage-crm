package models

import "time"

// SystemSecret: một giá trị cấu hình do quản trị viên điền ở trang "Khoá API", luôn mã hoá trước khi lưu.
type SystemSecret struct {
	Name      string `gorm:"primaryKey;size:60"`
	Enc       string `gorm:"type:text"`
	UpdatedAt time.Time
}
