package models

import "time"

// ContentPlan: một kế hoạch "Tạo bài tự động": mỗi ngày tạo bao nhiêu ảnh AI, ảnh thường, video; đăng lên Fanpage nào, giờ nào.
// Không đặt `default:` cho số / bool: 0 và false là giá trị hợp lệ.
type ContentPlan struct {
	ID          uint   `gorm:"primaryKey" json:"id"`
	WorkspaceID uint   `gorm:"index;not null" json:"-"`
	Name        string `gorm:"size:120" json:"name"`
	Brief       string `gorm:"type:text" json:"brief"`   // sản phẩm / chủ đề cho AI
	Samples     string `gorm:"type:text" json:"samples"` // bài mẫu của khách, ngăn nhau bằng dòng ---
	CTA         string `gorm:"size:80" json:"cta"`       // dòng nhỏ trên ảnh, vd. số điện thoại
	Color       string `gorm:"size:7" json:"color"`      // #rrggbb

	AIImages int `json:"ai_images"` // số bài mỗi ngày theo loại
	Images   int `json:"images"`
	Videos   int `json:"videos"`

	StylesJSON   string `gorm:"type:text" json:"-"`
	PhotoIDsJSON string `gorm:"type:text" json:"-"`       // [] = mọi ảnh trong kho
	UseRef       bool   `json:"use_ref"`                  // AI dựa theo ảnh sản phẩm trong kho
	AIEngine     string `gorm:"size:10" json:"ai_engine"` // dịch vụ tạo ảnh AI: gemini | muse | rỗng = tự chọn
	Ratio        string `gorm:"size:5" json:"ratio"`
	ClipIDsJSON  string `gorm:"type:text" json:"-"` // [] = mọi video nguồn
	VideoSeconds int    `json:"video_seconds"`
	VideoMute    bool   `json:"video_mute"`
	Music        int    `json:"music"` // 0 = không, -1 = luân phiên, > 0 = id nhạc

	PageIDsJSON string `gorm:"type:text" json:"-"`
	Spread      bool   `json:"spread"` // true: mỗi bài một Fanpage; false: mỗi bài lên mọi Fanpage đã chọn
	FromHour    int    `json:"from_hour"`
	ToHour      int    `json:"to_hour"`
	MakeHour    int    `json:"make_hour"`
	Active      bool   `gorm:"index" json:"active"` // tự chạy mỗi ngày
	Notify      bool   `json:"notify"`              // báo Telegram khi có bài chờ duyệt

	RunNow        bool       `json:"run_now"`
	Running       bool       `json:"running"`
	RunAttempts   int        `json:"-"`
	NotifyPending bool       `json:"-"`
	NextRunAt     *time.Time `gorm:"index" json:"next_run_at"`
	LastRunAt     *time.Time `json:"last_run_at"`
	LastError     string     `gorm:"type:text" json:"last_error"`
	PoolJSON      string     `gorm:"type:text" json:"-"` // kho đoạn hay AI đã chọn, dùng lại tới khi đổi video nguồn
	PoolSig       string     `gorm:"size:64" json:"-"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// ContentItem: một bài chờ duyệt. Chỉ khi được duyệt mới sinh ScheduledPost.
type ContentItem struct {
	ID          uint   `gorm:"primaryKey" json:"id"`
	WorkspaceID uint   `gorm:"index:idx_content_items_ws,priority:1;not null" json:"-"`
	PlanID      uint   `gorm:"index" json:"plan_id"`
	Kind        string `gorm:"size:10" json:"kind"`                                         // ai | image | video
	Status      string `gorm:"size:10;index:idx_content_items_ws,priority:2" json:"status"` // making | review | approved | rejected | failed | expired
	Headline    string `gorm:"size:200" json:"headline"`
	Caption     string `gorm:"type:text" json:"caption"`
	Note        string `gorm:"type:text" json:"note"`
	Error       string `gorm:"type:text" json:"error"`
	RecipeJSON  string `gorm:"type:text" json:"-"`
	Attempts    int    `json:"-"`

	PhotoID        uint `json:"-"` // ảnh thành phẩm
	BasePhotoID    uint `json:"-"` // ảnh AI gốc chưa có chữ, để sửa chữ mà không phải tạo lại
	VideoProjectID uint `gorm:"index" json:"video_project_id"`

	PageIDsJSON     string    `gorm:"type:text" json:"-"`
	ScheduledAt     time.Time `json:"scheduled_at"`
	ScheduledPostID uint      `gorm:"index" json:"scheduled_post_id"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// ContentPhoto: ảnh nguồn khách tải lên (source), ảnh AI gốc (ai) và ảnh thành phẩm (out).
type ContentPhoto struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	WorkspaceID uint      `gorm:"index;not null" json:"-"`
	Kind        string    `gorm:"size:10;index" json:"kind"`
	Key         string    `gorm:"size:40;uniqueIndex" json:"-"` // ngẫu nhiên, nằm trong địa chỉ công khai
	FileName    string    `gorm:"size:255" json:"file_name"`
	Width       int       `json:"width"`
	Height      int       `json:"height"`
	Size        int       `json:"size"`
	Data        []byte    `gorm:"type:bytea" json:"-"` // chỉ dùng khi chưa có kho R2 / S3
	StorageKey  string    `gorm:"size:300" json:"-"`
	CreatedAt   time.Time `json:"created_at"`
	URL         string    `gorm:"-" json:"url"`
}

// ContentAIUse đếm số ảnh AI mỗi khách mỗi ngày (giờ Việt Nam) để chặn phí ngoài ý muốn.
type ContentAIUse struct {
	WorkspaceID uint   `gorm:"primaryKey;autoIncrement:false"`
	Day         string `gorm:"primaryKey;size:10"`
	N           int
}
