package models

import "time"

// AutoPostRule: một "luật tự động đăng". Gắn một KÊNH NGUỒN (CompetitorPage: TikTok / YouTube / Fanpage) vào một hoặc nhiều Fanpage của khách:
// hệ thống tự quét video mới của kênh nguồn, tự tải, tự nhờ AI viết lại chú thích và tự đăng theo khung giờ + giới hạn số bài mỗi ngày.
// Không dùng `default:` cho số nguyên / bool: 0 và false là giá trị hợp lệ (GORM sẽ biến chúng thành giá trị mặc định khi Create).
type AutoPostRule struct {
	ID          uint     `gorm:"primaryKey" json:"id"`
	WorkspaceID uint     `gorm:"index;not null" json:"workspace_id"`
	Name        string   `gorm:"size:120" json:"name"`
	SourceID    uint     `gorm:"index;not null" json:"source_id"` // CompetitorPage.ID
	PageIDsJSON string   `gorm:"type:text;not null" json:"-"`     // JSON ["page_id", ...] các Fanpage sẽ đăng
	PageIDs     []string `gorm:"-" json:"page_ids"`
	IsActive    bool     `gorm:"index" json:"is_active"`

	CaptionMode  string `gorm:"size:12" json:"caption_mode"`    // ai | original
	CaptionStyle string `gorm:"type:text" json:"caption_style"` // dặn thêm cho AI: giọng văn, sản phẩm, hashtag...
	AppendText   string `gorm:"type:text" json:"append_text"`   // câu kêu gọi luôn thêm vào cuối bài (số điện thoại, link...)
	CreditSource bool   `json:"credit_source"`                  // thêm dòng "Nguồn: <tên kênh>"

	DailyLimit    int       `json:"daily_limit"`     // tối đa bao nhiêu bài mỗi ngày
	WindowStart   int       `json:"window_start"`    // chỉ đăng từ giờ này (0–23, theo múi giờ của luật)
	WindowEnd     int       `json:"window_end"`      // … đến giờ này (1–24)
	MinGapMin     int       `json:"min_gap_min"`     // khoảng cách tối thiểu giữa hai bài (phút)
	CheckEveryMin int       `json:"check_every_min"` // bao lâu quét kênh nguồn một lần (phút)
	Timezone      string    `gorm:"size:60" json:"timezone"`
	MinViews      int       `json:"min_views"`     // chỉ lấy video có từ ngần này lượt xem trở lên
	StartFrom     time.Time `json:"start_from"`    // chỉ lấy video đăng SAU mốc này (video cũ không bị đăng ồ ạt)
	BackfillLeft  int       `json:"backfill_left"` // số video mới nhất có sẵn sẽ đăng ngay lượt quét đầu tiên (0 = không)

	NextCheckAt time.Time  `gorm:"index" json:"next_check_at"`
	LastSyncAt  *time.Time `json:"last_sync_at"`
	LastError   string     `gorm:"type:text" json:"last_error"`
	ConsecFails int        `json:"consec_fails"` // số video lỗi liên tiếp; từ 3 thì luật tự tạm dừng
	TotalPosted int        `json:"total_posted"`
	TotalFailed int        `json:"total_failed"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// AutoPostItem: một video của kênh nguồn đi qua luật (vừa là hàng chờ, vừa là nhật ký, vừa chống đăng trùng).
// (rule_id, source_post_id) duy nhất: một video chỉ được đưa vào một luật đúng một lần.
type AutoPostItem struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	RuleID       uint      `gorm:"uniqueIndex:idx_ap_item,priority:1;index" json:"rule_id"`
	WorkspaceID  uint      `gorm:"index;not null" json:"workspace_id"`
	SourcePostID string    `gorm:"size:180;uniqueIndex:idx_ap_item,priority:2;not null" json:"source_post_id"` // CompetitorPost.FBPostID
	SourceURL    string    `gorm:"type:text" json:"source_url"`
	Title        string    `gorm:"type:text" json:"title"`
	Cover        string    `gorm:"type:text" json:"cover"`
	Views        int       `json:"views"`
	SourceTime   time.Time `gorm:"index" json:"source_time"` // lúc video được đăng ở kênh nguồn

	Status          string     `gorm:"size:16;index" json:"status"` // queued | processing | scheduled | published | failed | skipped
	Error           string     `gorm:"type:text" json:"error"`
	Note            string     `gorm:"type:text" json:"note"` // ghi chú không phải lỗi (vd. AI lỗi nên dùng chú thích gốc)
	Attempts        int        `json:"attempts"`
	NextTryAt       time.Time  `json:"next_try_at"`
	Caption         string     `gorm:"type:text" json:"caption"`
	MediaPath       string     `gorm:"type:text" json:"-"` // file video tạm trên máy chủ (xoá sau khi đăng)
	ScheduledPostID uint       `gorm:"index" json:"scheduled_post_id"`
	ScheduledFor    *time.Time `gorm:"index" json:"scheduled_for"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}
