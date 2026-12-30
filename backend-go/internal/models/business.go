package models

import "time"

// Business OS stores business goals and an explicit, reviewable execution plan.
// Platform tokens and customer identifiers beyond the scoped conversation ID are never stored here.
type BusinessSetting struct {
	WorkspaceID         uint      `gorm:"primaryKey;autoIncrement:false" json:"-"`
	Enabled             bool      `json:"enabled"`
	Knowledge           string    `gorm:"type:text" json:"knowledge"`
	Audience            string    `gorm:"size:500" json:"audience"`
	DailyLimit          int       `json:"daily_limit"`
	EstimatePerCampaign int64     `json:"estimate_per_campaign"`
	DailyBudget         int64     `json:"daily_budget"`
	MonthlyBudget       int64     `json:"monthly_budget"`
	Revision            int       `json:"revision"`
	UpdatedAt           time.Time `json:"updated_at"`
}
type BusinessPlan struct {
	ID          uint       `gorm:"primaryKey" json:"id"`
	WorkspaceID uint       `gorm:"index;not null;uniqueIndex:idx_business_request,priority:1" json:"-"`
	RequestKey  string     `gorm:"size:100;uniqueIndex:idx_business_request,priority:2" json:"-"`
	RequestHash string     `gorm:"size:64" json:"-"`
	SiteID      uint       `gorm:"index;not null" json:"site_id"`
	Goal        string     `gorm:"size:30" json:"goal"`
	Brief       string     `gorm:"type:text" json:"brief"`
	Strategy    string     `gorm:"type:text" json:"strategy"`
	Status      string     `gorm:"size:24;index" json:"status"` // planning, review, approved, complete, cancelled
	AIStatus    string     `gorm:"size:24" json:"ai_status"`
	ErrorCode   string     `gorm:"size:40" json:"error_code,omitempty"`
	Creative    bool       `json:"creative"`
	Generative  bool       `json:"generative"`
	Format      string     `gorm:"size:8" json:"format"`
	Narration   bool       `json:"narration"`
	AdBudget    int64      `json:"ad_budget"` // proposal only
	Revision    int        `json:"revision"`
	CreatedBy   int64      `json:"-"`
	ApprovedBy  int64      `json:"approved_by,omitempty"`
	ApprovedAt  *time.Time `json:"approved_at,omitempty"`
	LeaseUntil  *time.Time `gorm:"index" json:"-"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}
type BusinessTask struct {
	ID               uint      `gorm:"primaryKey" json:"id"`
	WorkspaceID      uint      `gorm:"index;not null" json:"-"`
	PlanID           uint      `gorm:"index;not null;uniqueIndex:idx_business_task,priority:1" json:"plan_id"`
	ProductID        uint      `gorm:"not null;uniqueIndex:idx_business_task,priority:2" json:"product_id"`
	ProductName      string    `gorm:"size:255" json:"product_name"`
	ProductHash      string    `gorm:"size:64" json:"-"`
	Status           string    `gorm:"size:24;index" json:"status"`
	CampaignID       uint      `gorm:"index" json:"campaign_id"`
	Estimate         int64     `json:"estimate"`
	NarrationStarted bool      `gorm:"not null;default:false" json:"-"`
	Reason           string    `gorm:"size:300" json:"reason"`
	ErrorCode        string    `gorm:"size:40" json:"error_code,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}
type BusinessOrderDraft struct {
	ID             uint      `gorm:"primaryKey" json:"id"`
	WorkspaceID    uint      `gorm:"index;not null;uniqueIndex:idx_business_sales,priority:1" json:"-"`
	SalesDraftID   uint      `gorm:"not null;uniqueIndex:idx_business_sales,priority:2" json:"sales_draft_id"`
	ConversationID uint      `gorm:"index" json:"conversation_id"`
	SiteID         uint      `json:"site_id"`
	ProductID      uint      `json:"product_id"`
	VariantID      uint      `json:"variant_id"`
	ProductName    string    `gorm:"size:255" json:"product_name"`
	VariantName    string    `gorm:"size:255" json:"variant_name"`
	UnitPrice      int64     `json:"unit_price"`
	Quantity       int       `json:"quantity"`
	Status         string    `gorm:"size:24" json:"status"` // review, approved, cancelled
	Revision       int       `json:"revision"`
	ApprovedBy     int64     `json:"approved_by,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}
