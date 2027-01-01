package models

import "time"

// A single bounded, versioned autopilot plan per workspace. No implicit activation.
type SocialVideoPlan struct {
	WorkspaceID     uint       `gorm:"primaryKey;autoIncrement:false" json:"-"`
	Revision        int        `gorm:"not null" json:"revision"`
	Enabled         bool       `gorm:"not null" json:"enabled"`
	SiteID          uint       `json:"site_id"`
	ProductIDsJSON  string     `gorm:"type:text" json:"-"`
	TargetsJSON     string     `gorm:"type:text" json:"-"`
	IntervalHours   int        `json:"interval_hours"`
	NextRunAt       time.Time  `gorm:"index" json:"next_run_at"`
	LastProductID   uint       `json:"last_product_id"`
	StudioLanguages string     `gorm:"size:64" json:"-"`
	StudioVoice     string     `gorm:"size:24" json:"studio_voice,omitempty"`
	StudioNarration bool       `json:"studio_narration"`
	Generative      bool       `json:"generative"`
	YouTubePrivacy  string     `gorm:"size:12" json:"youtube_privacy"`
	ApprovedBy      int64      `json:"approved_by"`
	ApprovedAt      *time.Time `json:"approved_at"`
	LastError       string     `gorm:"size:60" json:"last_error,omitempty"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

type SocialVideoRun struct {
	ID              uint      `gorm:"primaryKey" json:"id"`
	WorkspaceID     uint      `gorm:"index;not null;uniqueIndex:idx_social_slot,priority:1" json:"-"`
	StudioLanguage  string    `gorm:"size:8" json:"studio_language,omitempty"`
	StudioVoice     string    `gorm:"size:24" json:"studio_voice,omitempty"`
	StudioNarration bool      `json:"studio_narration"`
	PlanRevision    int       `gorm:"not null;uniqueIndex:idx_social_slot,priority:2" json:"-"`
	Slot            time.Time `gorm:"not null;uniqueIndex:idx_social_slot,priority:3" json:"slot"`
	CampaignID      uint      `gorm:"uniqueIndex;not null" json:"campaign_id"`
	ProductName     string    `json:"product_name"`
	Status          string    `gorm:"size:24;index" json:"status"`
	Caption         string    `gorm:"type:text" json:"caption,omitempty"`
	VideoURL        string    `gorm:"type:text" json:"video_url,omitempty"`
	ErrorCode       string    `gorm:"size:60" json:"error_code,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type SocialVideoDelivery struct {
	Direct       bool   `json:"direct"`
	ReviewURL    string `gorm:"type:text" json:"review_url,omitempty"`
	FinalCaption string `gorm:"type:text" json:"final_caption,omitempty"`
	Visibility   string `json:"visibility,omitempty"`
	Checks       int    `json:"-"`

	ID                uint       `gorm:"primaryKey" json:"id"`
	WorkspaceID       uint       `gorm:"index;not null" json:"-"`
	RunID             uint       `gorm:"index;not null" json:"run_id"`
	Channel           string     `gorm:"size:16;not null" json:"channel"`
	AccountID         string     `gorm:"size:128" json:"account_id"`
	AccountName       string     `gorm:"size:255" json:"account_name"`
	PageID            string     `gorm:"size:100" json:"page_id,omitempty"`
	ConnectionVersion string     `gorm:"size:80" json:"-"`
	Status            string     `gorm:"size:24;index" json:"status"`
	ContainerID       string     `gorm:"size:128" json:"-"`
	ExternalID        string     `gorm:"size:128" json:"external_id,omitempty"`
	ErrorCode         string     `gorm:"size:60" json:"error_code,omitempty"`
	NextAt            time.Time  `gorm:"index" json:"-"`
	LeaseUntil        *time.Time `json:"-"`
	Polls             int        `json:"-"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

// OAuth credentials are encrypted at rest; only channel name/ID/version are returned.
type SocialVideoYouTube struct {
	WorkspaceID      uint      `gorm:"primaryKey;autoIncrement:false" json:"-"`
	ChannelID        string    `gorm:"size:128" json:"channel_id"`
	ChannelName      string    `gorm:"size:255" json:"channel_name"`
	Version          string    `gorm:"size:80" json:"version"`
	EncryptedRefresh string    `gorm:"type:text" json:"-"`
	UpdatedAt        time.Time `json:"updated_at"`
}
type SocialVideoOAuthState struct {
	Provider    string    `gorm:"size:16;index" json:"-"`
	StateHash   string    `gorm:"primaryKey;size:64" json:"-"`
	WorkspaceID uint      `gorm:"index" json:"-"`
	Verifier    string    `gorm:"size:128" json:"-"`
	ExpiresAt   time.Time `gorm:"index" json:"-"`
}

// TikTok Upload sends a draft to a user's inbox, not a public post.
type SocialVideoTikTok struct {
	CanPublish       bool      `json:"can_publish"`
	CanUpload        bool      `json:"can_upload"`
	WorkspaceID      uint      `gorm:"primaryKey;autoIncrement:false" json:"-"`
	AccountID        string    `gorm:"size:128" json:"account_id"`
	AccountName      string    `gorm:"size:255" json:"account_name"`
	Version          string    `gorm:"size:80" json:"version"`
	EncryptedRefresh string    `gorm:"type:text" json:"-"`
	UpdatedAt        time.Time `json:"updated_at"`
}
