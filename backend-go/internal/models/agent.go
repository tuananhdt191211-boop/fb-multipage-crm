package models

import "time"

// AgentProfile: Agent luôn tắt cho tới khi chủ workspace bật.
type AgentProfile struct {
	WorkspaceID uint      `gorm:"primaryKey;autoIncrement:false" json:"workspace_id"`
	Enabled     bool      `gorm:"not null" json:"enabled"`
 AutoDraft   bool      `gorm:"not null;default:false" json:"auto_draft"`
	AutoCreative bool `gorm:"not null;default:false" json:"auto_creative"`
	BrandVoice  string    `gorm:"type:text" json:"brand_voice"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// AgentCampaign cũng là job bền vững trong MVP. Nội dung nháp chỉ có hiệu lực khi duyệt.
type AgentCampaign struct {
	ID            uint       `gorm:"primaryKey" json:"id"`
	WorkspaceID   uint       `gorm:"not null;index;uniqueIndex:idx_agent_request,priority:1" json:"-"`
	SiteID        uint       `gorm:"not null;index" json:"site_id"`
	ProductID     uint       `gorm:"not null;index" json:"product_id"`
	ProductName   string     `gorm:"size:255" json:"product_name"`
	ProductHash   string     `gorm:"size:64" json:"-"`
	RequestKey    string     `gorm:"size:100;not null;uniqueIndex:idx_agent_request,priority:2" json:"-"`
	Goal          string     `gorm:"size:30" json:"goal"`
	BrandVoice    string     `gorm:"type:text" json:"-"`
	Status        string     `gorm:"size:20;not null;index" json:"status"`
	CreativeEnabled bool `gorm:"not null;default:false" json:"creative_enabled"`
	GenerativeEnabled bool `gorm:"not null;default:false" json:"generative_enabled"`
 GenerativeStarted bool `gorm:"not null;default:false" json:"-"`
 CreativeJSON string `gorm:"type:text" json:"-"`
	DraftJSON     string     `gorm:"type:text" json:"-"`
	Revision      int        `gorm:"not null" json:"revision"`
	Attempts      int        `gorm:"not null" json:"attempts"`
	LeaseUntil    *time.Time `gorm:"index" json:"-"`
	ErrorCode     string     `gorm:"size:40" json:"error_code,omitempty"`
	CreatedBy     int64      `json:"created_by"`
	ApprovedBy    *int64     `json:"approved_by,omitempty"`
	ApprovedAt    *time.Time `json:"approved_at,omitempty"`
	ApprovalJSON  string     `gorm:"type:text" json:"-"`
	CreatedAt     time.Time  `gorm:"index" json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

type AgentAudit struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	WorkspaceID uint      `gorm:"not null;index" json:"-"`
	CampaignID  uint      `gorm:"index" json:"campaign_id"`
	ActorID     int64     `json:"actor_id"` // 0 = worker
	Action      string    `gorm:"size:40;not null" json:"action"`
	CreatedAt   time.Time `json:"created_at"`
}
