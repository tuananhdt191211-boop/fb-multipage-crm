package models

import "time"

// AgentWorkflowSetting is opt-in for each workspace. No publishing or messaging permissions are granted here.
type AgentWorkflowSetting struct {
	WorkspaceID uint      `gorm:"primaryKey;autoIncrement:false" json:"workspace_id"`
	Enabled     bool      `gorm:"not null;default:false" json:"enabled"`
	AutoEnroll  bool      `gorm:"not null;default:false" json:"auto_enroll"`
	Creative    bool      `gorm:"not null;default:false" json:"creative"`
	Revision    int       `gorm:"not null;default:0" json:"revision"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Intake is a durable backlog. A campaign is created only when the existing 24-hour quota permits it.
type AgentWorkflowItem struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	WorkspaceID uint      `gorm:"not null;index:idx_workflow_queue,priority:1;uniqueIndex:idx_workflow_product,priority:1" json:"-"`
	SiteID      uint      `gorm:"not null;uniqueIndex:idx_workflow_product,priority:2" json:"site_id"`
	ProductID   uint      `gorm:"not null;uniqueIndex:idx_workflow_product,priority:3" json:"product_id"`
	ProductName string    `gorm:"size:255" json:"product_name"`
	Priority    int       `gorm:"not null;default:0" json:"priority"`
	Creative    bool      `gorm:"not null;default:false" json:"creative"`
	Generative  bool      `gorm:"not null;default:false" json:"generative"`
	Status      string    `gorm:"size:20;not null;index:idx_workflow_queue,priority:2" json:"status"`
	CampaignID  uint      `gorm:"index" json:"campaign_id"`
	ErrorCode   string    `gorm:"size:40" json:"error_code,omitempty"`
	CreatedBy   int64     `json:"-"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}
