package models

import "time"

// VideoClip: một tệp nguồn trong "Tạo video": video khách tải lên (upload), video do AI tạo (ai) hoặc nhạc nền (music).
type VideoClip struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	WorkspaceID uint      `gorm:"index;not null" json:"-"`
	Kind        string    `gorm:"size:10;index" json:"kind"`   // upload | ai | music
	Status      string    `gorm:"size:12;index" json:"status"` // ready | generating | failed | deleted (giữ dòng AI đã xoá để tính giới hạn mỗi ngày)
	FileName    string    `gorm:"size:255" json:"file_name"`
	Path        string    `gorm:"type:text" json:"-"` // uploads/videos/... trên máy chủ
	StorageKey  string    `gorm:"size:300" json:"-"`  // khoá ở kho ngoài (khi đã cấu hình R2 / S3)
	Size        int64     `json:"size"`
	DurationMs  int       `json:"duration_ms"`
	Width       int       `json:"width"`
	Height      int       `json:"height"`
	HasAudio    bool      `json:"has_audio"`
	Prompt      string    `gorm:"type:text" json:"prompt"`
	Error       string    `gorm:"type:text" json:"error"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	URL         string    `gorm:"-" json:"url"`
}

// VideoProject: một video thành phẩm dựng từ các VideoClip; dựng xong có thể tự tạo ScheduledPost để đăng lên Fanpage.
type VideoProject struct {
	ID           uint   `gorm:"primaryKey" json:"id"`
	WorkspaceID  uint   `gorm:"index;not null" json:"-"`
	BatchID      uint   `gorm:"index;default:0" json:"batch_id"` // > 0: thuộc một loạt video (VideoBatch)
	Title        string `gorm:"size:160" json:"title"`
	SpecJSON     string `gorm:"type:text" json:"-"`
	OverlaysJSON string `gorm:"type:text" json:"-"`          // {"0": "<png base64>"}: chữ của từng đoạn, trình duyệt vẽ sẵn
	Status       string `gorm:"size:12;index" json:"status"` // queued | rendering | ready | failed
	Progress     int    `json:"progress"`
	Attempts     int    `json:"-"`
	Error        string `gorm:"type:text" json:"error"`
	Path         string `gorm:"type:text" json:"-"`
	StorageKey   string `gorm:"size:300" json:"-"`
	Size         int64  `json:"size"`
	DurationMs   int    `json:"duration_ms"`

	Caption         string     `gorm:"type:text" json:"caption"`
	PageIDsJSON     string     `gorm:"type:text" json:"-"`
	PostMode        string     `gorm:"size:10" json:"post_mode"` // none | now | schedule: việc cần làm khi dựng xong
	ScheduledAt     *time.Time `json:"scheduled_at"`
	ScheduledPostID uint       `gorm:"index" json:"scheduled_post_id"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// VideoBatch: một lần "tạo hàng loạt"; từng video là một VideoProject có BatchID.
type VideoBatch struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	WorkspaceID  uint      `gorm:"index;not null" json:"-"`
	Title        string    `gorm:"size:160" json:"title"`
	OverlaysJSON string    `gorm:"type:text" json:"-"` // chữ mở đầu dùng chung cho cả loạt: {"<videoSpec.HookKey>": "<png base64>"}
	Count        int       `json:"count"`
	PostMode     string    `gorm:"size:10" json:"post_mode"` // none | schedule
	CreatedAt    time.Time `json:"created_at"`
}
