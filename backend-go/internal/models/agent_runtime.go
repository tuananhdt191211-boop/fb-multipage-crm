package models

import "time"

// AgentRuntimeSetting is the system-wide switchboard. ID=1; it contains no API
// keys. A missing row inherits the existing environment flags for compatibility.
type AgentRuntimeSetting struct {
	ID             uint      `gorm:"primaryKey;autoIncrement:false" json:"-"`
	ProductEnabled bool      `gorm:"not null" json:"product_enabled"`
	PublishEnabled bool      `gorm:"not null" json:"publish_enabled"`
	SalesEnabled   bool      `gorm:"not null" json:"sales_enabled"`
	SendEnabled    bool      `gorm:"not null" json:"send_enabled"`
	Revision       uint      `gorm:"not null" json:"revision"`
	UpdatedBy      int64     `json:"updated_by"`
	UpdatedAt      time.Time `json:"updated_at"`
}
