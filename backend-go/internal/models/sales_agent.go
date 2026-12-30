package models

import "time"

// SalesAgentPage ánh xạ Fanpage vào đúng một catalogue. Tắt mặc định, không sửa PageAISetting cũ.
type SalesAgentPage struct {
	ID          uint      `gorm:"primaryKey" json:"-"`
	WorkspaceID uint      `gorm:"not null;uniqueIndex:idx_sales_page,priority:1" json:"-"`
	PageID      string    `gorm:"size:100;not null;uniqueIndex:idx_sales_page,priority:2" json:"page_id"`
	SiteID      uint      `json:"site_id"`
	Enabled     bool      `gorm:"not null" json:"enabled"`
	AutoDraft   bool      `gorm:"not null" json:"auto_draft"`
	Revision    int       `gorm:"not null" json:"revision"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// SalesInbound chỉ ghi ID và thời điểm sự kiện Messenger đã xác thực chữ ký, không ghi payload/PSID.
type SalesInbound struct {
	MessageID      uint      `gorm:"primaryKey;autoIncrement:false" json:"-"`
	WorkspaceID    uint      `gorm:"not null;index" json:"-"`
	ConversationID uint      `gorm:"not null;index" json:"-"`
	PageID         string    `gorm:"size:100;not null" json:"-"`
	ReceivedAt     time.Time `gorm:"index;not null" json:"-"`
 ContentHash string `gorm:"size:64;not null" json:"-"`
}

// SalesAgentDraft vừa là bản nháp vừa là job bền vững. Một tin khách chỉ có một draft.
// Không lưu nội dung hội thoại đầu vào, tên khách, PSID, email, điện thoại, token hoặc raw model output.
type SalesAgentDraft struct {
	ID                 uint       `gorm:"primaryKey" json:"id"`
	WorkspaceID        uint       `gorm:"not null;uniqueIndex:idx_sales_trigger,priority:1;index" json:"-"`
	ConversationID     uint       `gorm:"not null;uniqueIndex:idx_sales_trigger,priority:2;index" json:"conversation_id"`
	TriggerMessageID   uint       `gorm:"not null;uniqueIndex:idx_sales_trigger,priority:3" json:"trigger_message_id"`
 TriggerHash string `gorm:"size:64;not null" json:"-"`
	PageID             string     `gorm:"size:100;not null;index" json:"-"`
	SiteID             uint       `gorm:"not null" json:"-"`
	ProfileRevision    int        `json:"-"`
	PreferredProductID uint       `json:"preferred_product_id"`
	ProductID          uint       `json:"product_id"`
	VariantID          uint       `json:"variant_id"`
	FactsHash          string     `gorm:"size:64" json:"-"`
	FactJSON           string     `gorm:"type:text" json:"-"`
	Reply              string     `gorm:"type:text" json:"reply"`
	Intent             string     `gorm:"size:30" json:"intent"`
	LeadSuggestion     string     `gorm:"size:20" json:"lead_suggestion"`
	HandoffReason      string     `gorm:"size:30" json:"handoff_reason,omitempty"`
	Status             string     `gorm:"size:20;not null;index:idx_sales_job,priority:1" json:"status"`
	ErrorCode          string     `gorm:"size:40" json:"error_code,omitempty"`
	Attempt            int        `gorm:"not null" json:"attempt"`
	Revision           int        `gorm:"not null" json:"revision"`
	NotBefore          time.Time  `gorm:"index:idx_sales_job,priority:2" json:"-"`
	LeaseUntil         *time.Time `gorm:"index" json:"-"`
	RequestedBy        int64      `json:"-"` // 0 = webhook đã xác thực
	ApprovedBy         *int64     `json:"approved_by,omitempty"`
	SentMessageID      string     `gorm:"size:150" json:"-"`
	CreatedAt          time.Time  `gorm:"index" json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

// Nhật ký metadata, không copy nội dung.
type SalesAgentAudit struct {
	ID             uint      `gorm:"primaryKey" json:"id"`
	WorkspaceID    uint      `gorm:"not null;index" json:"-"`
	ConversationID uint      `gorm:"not null;index" json:"-"`
	DraftID        uint      `gorm:"index" json:"draft_id"`
	ActorID        int64     `json:"actor_id"`
	Action         string    `gorm:"size:40;not null" json:"action"`
	CreatedAt      time.Time `json:"created_at"`
}
