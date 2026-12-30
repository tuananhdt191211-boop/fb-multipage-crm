package handlers

// Trang "Khoá API" (chỉ admin): điền khoá Muse, Gemini và kho Cloudflare R2 ngay trong app, dùng ngay không cần deploy.
// Giá trị được mã hoá trong bảng system_secrets và được ưu tiên hơn biến môi trường. Khoá bí mật không bao giờ gửi lại trình duyệt.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"fb-multipage-crm/internal/config"
	"fb-multipage-crm/internal/models"
	"fb-multipage-crm/internal/security"
	"fb-multipage-crm/internal/storage"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type keyField struct {
	name   string
	secret bool
}

// Tên trùng với biến môi trường tương ứng
var keyGroups = map[string][]keyField{
	"muse":   {{"MUSE_API_KEY", true}},
	"gemini": {{"GEMINI_VIDEO_API_KEY", true}},
	"r2":     {{"R2_ACCOUNT_ID", false}, {"R2_BUCKET", false}, {"R2_PUBLIC_URL", false}, {"R2_ACCESS_KEY_ID", true}, {"R2_SECRET_ACCESS_KEY", true}},
}

// savedKeys: bản sao trong bộ nhớ của system_secrets (đã giải mã). Mỗi lần lưu thay cả bảng nên đọc không cần khoá.
var savedKeys atomic.Pointer[map[string]string]

func storedKey(name string) string {
	if m := savedKeys.Load(); m != nil {
		return (*m)[name]
	}
	return ""
}

// appKey: khoá điền trong app, không có thì lấy biến môi trường
func appKey(name string) string {
	return firstNonEmpty(storedKey(name), strings.TrimSpace(os.Getenv(name)))
}

type KeysHandler struct {
	DB       *gorm.DB
	Cfg      *config.Config
	Store    *storage.Live
	envStore *storage.S3 // kho theo biến môi trường, dùng lại khi gỡ kho đã điền trong app

	geminiBase string
	r2Endpoint func(account string) string
	http       *http.Client // gọi Gemini, Muse
	public     *http.Client // tải thử qua địa chỉ công khai do người dùng nhập
	wait       time.Duration
}

func NewKeysHandler(db *gorm.DB, cfg *config.Config, store *storage.Live) *KeysHandler {
	h := &KeysHandler{DB: db, Cfg: cfg, Store: store, envStore: store.Get(),
		geminiBase: strings.TrimRight(firstNonEmpty(os.Getenv("GEMINI_IMAGE_BASE"), "https://generativelanguage.googleapis.com/v1beta"), "/"),
		r2Endpoint: func(id string) string { return "https://" + id + ".r2.cloudflarestorage.com" },
		http:       &http.Client{Timeout: 20 * time.Second}, public: newSafeHTTPClient(20 * time.Second), wait: 2 * time.Second}
	_ = db.AutoMigrate(&models.SystemSecret{})
	if err := h.load(); err != nil {
		log.Printf("[keys] không đọc được khoá đã lưu: %v", err)
	}
	return h
}

// load đọc lại mọi khoá và dựng lại kho lưu trữ
func (h *KeysHandler) load() error {
	var rows []models.SystemSecret
	if err := h.DB.Find(&rows).Error; err != nil {
		return err
	}
	m := map[string]string{}
	for _, r := range rows {
		v, err := security.DecryptSecret(r.Enc, h.Cfg.JWTSecret)
		if err != nil {
			log.Printf("[keys] không giải mã được %s (JWT_SECRET đã đổi?), hãy điền lại", r.Name)
			continue
		}
		m[r.Name] = v
	}
	savedKeys.Store(&m)
	s := h.r2Of(m)
	if s == nil {
		s = h.envStore
	}
	h.Store.Set(s)
	return nil
}

func (h *KeysHandler) r2Of(m map[string]string) *storage.S3 {
	if m["R2_ACCOUNT_ID"] == "" {
		return nil
	}
	return storage.New(storage.Config{Endpoint: h.r2Endpoint(m["R2_ACCOUNT_ID"]), Bucket: m["R2_BUCKET"], AccessKey: m["R2_ACCESS_KEY_ID"], SecretKey: m["R2_SECRET_ACCESS_KEY"], PublicBase: m["R2_PUBLIC_URL"]})
}

func keyHint(v string) string {
	if len(v) < 12 {
		return "••••"
	}
	return "••••" + v[len(v)-4:]
}

// List GET /api/v1/admin/keys
func (h *KeysHandler) List(c *gin.Context) {
	out := gin.H{}
	for g, fields := range keyGroups {
		source, values, hints := "", gin.H{}, gin.H{}
		for _, f := range fields {
			v := storedKey(f.name)
			if v != "" {
				source = "app"
			} else if source != "app" {
				if v = strings.TrimSpace(os.Getenv(f.name)); v == "" && f.name == "GEMINI_VIDEO_API_KEY" {
					v = strings.TrimSpace(os.Getenv("GEMINI_IMAGE_API_KEY"))
				}
				if v != "" {
					source = "env"
				}
			}
			if v == "" {
				continue
			}
			if f.secret {
				hints[f.name] = keyHint(v)
			} else {
				values[f.name] = v
			}
		}
		ready := source != ""
		if g == "r2" {
			ready = h.Store.Get() != nil
			if ready && source == "" {
				source = "env" // cấu hình bằng nhóm biến S3_*
			}
		}
		out[g] = gin.H{"source": source, "ready": ready, "values": values, "hints": hints}
	}
	c.JSON(http.StatusOK, gin.H{"groups": out})
}

var (
	r2AccountRe = regexp.MustCompile(`^[0-9a-f]{32}$`)
	r2BucketRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$`)
	apiKeyRe    = regexp.MustCompile(`^[\x21-\x7e]{8,512}$`)
)

// Save PUT /api/v1/admin/keys/:group {values}: thử khoá trước, sai thì không lưu
func (h *KeysHandler) Save(c *gin.Context) {
	group := c.Param("group")
	fields, ok := keyGroups[group]
	var req struct {
		Values map[string]string `json:"values"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
	if !ok || c.ShouldBindJSON(&req) != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	vals := map[string]string{}
	for _, f := range fields {
		v := strings.TrimSpace(req.Values[f.name])
		if v == "" && f.secret && group == "r2" {
			v = appKey(f.name) // để trống = giữ khoá cũ
		}
		if v == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Hãy điền đủ các ô."})
			return
		}
		if f.secret && !apiKeyRe.MatchString(v) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Khoá có ký tự lạ hoặc bị thiếu. Hãy chép lại nguyên khoá."})
			return
		}
		vals[f.name] = v
	}
	note, err := h.check(c.Request.Context(), group, vals)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	rows := []models.SystemSecret{}
	for name, v := range vals {
		enc, err := security.EncryptSecret(v, h.Cfg.JWTSecret)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Không mã hoá được khoá."})
			return
		}
		rows = append(rows, models.SystemSecret{Name: name, Enc: enc, UpdatedAt: time.Now()})
	}
	err = h.DB.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "name"}}, DoUpdates: clause.AssignmentColumns([]string{"enc", "updated_at"})}).Create(&rows).Error
	if err == nil {
		err = h.load()
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Không lưu được khoá."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": note})
}

// Remove DELETE /api/v1/admin/keys/:group: xoá khoá điền trong app, quay về biến môi trường nếu có
func (h *KeysHandler) Remove(c *gin.Context) {
	names := []string{}
	for _, f := range keyGroups[c.Param("group")] {
		names = append(names, f.name)
	}
	if len(names) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	err := h.DB.Where("name IN ?", names).Delete(&models.SystemSecret{}).Error
	if err == nil {
		err = h.load()
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Không xoá được."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Đã xoá khoá."})
}

// check thử khoá thật (không tốn phí). Dịch vụ không trả lời thì vẫn cho lưu, kèm ghi chú.
func (h *KeysHandler) check(ctx context.Context, group string, v map[string]string) (string, error) {
	if group == "r2" {
		return "Đã lưu. Tải thử một tệp lên kho và mở lại thành công.", h.checkR2(ctx, v)
	}
	var req *http.Request
	var err error
	if group == "muse" {
		if req, err = http.NewRequestWithContext(ctx, http.MethodGet, museBase()+"/models", nil); err == nil {
			req.Header.Set("Authorization", "Bearer "+v["MUSE_API_KEY"])
		}
	} else {
		if req, err = http.NewRequestWithContext(ctx, http.MethodGet, h.geminiBase+"/models?pageSize=1", nil); err == nil {
			req.Header.Set("x-goog-api-key", v["GEMINI_VIDEO_API_KEY"])
		}
	}
	if err != nil {
		return "", errors.New("Khoá không hợp lệ.")
	}
	resp, err := h.http.Do(req)
	if err != nil {
		return "Đã lưu, nhưng chưa thử được khoá vì dịch vụ không trả lời.", nil
	}
	resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		return "Đã lưu. Khoá dùng được.", nil
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden:
		return "", errors.New("Dịch vụ từ chối khoá này. Hãy kiểm tra lại khoá, quyền của khoá và khu vực được hỗ trợ.")
	}
	return "Đã lưu, nhưng chưa thử được khoá vì dịch vụ không trả lời.", nil
}

func (h *KeysHandler) checkR2(ctx context.Context, v map[string]string) error {
	v["R2_ACCOUNT_ID"] = strings.ToLower(v["R2_ACCOUNT_ID"])
	v["R2_PUBLIC_URL"] = strings.TrimRight(v["R2_PUBLIC_URL"], "/")
	if !r2AccountRe.MatchString(v["R2_ACCOUNT_ID"]) {
		return errors.New("Account ID gồm 32 ký tự số và chữ a đến f. Hãy chép ở trang R2 của Cloudflare.")
	}
	if !r2BucketRe.MatchString(v["R2_BUCKET"]) {
		return errors.New("Tên bucket không đúng dạng, ví dụ pagepilot-media.")
	}
	u, err := url.Parse(v["R2_PUBLIC_URL"])
	if err != nil || u.Scheme != "https" || u.Host == "" || u.RawQuery != "" || u.User != nil || checkFetchURL(u) != nil {
		return errors.New("Địa chỉ công khai phải có dạng https://pub-xxxx.r2.dev hoặc tên miền của bạn.")
	}
	if strings.HasSuffix(u.Host, ".r2.cloudflarestorage.com") {
		return errors.New("Đây là địa chỉ API, không phải địa chỉ công khai. Hãy bật Public Development URL trong phần Settings của bucket rồi chép địa chỉ đó.")
	}
	s := h.r2Of(v)
	if s == nil {
		return errors.New("Hãy điền đủ các ô.")
	}
	ctx, cancel := context.WithTimeout(ctx, 50*time.Second)
	defer cancel()
	id := make([]byte, 12)
	_, _ = rand.Read(id)
	key, body := "check/"+hex.EncodeToString(id)+".txt", []byte("pagepilot "+hex.EncodeToString(id))
	if err := s.Put(ctx, key, "text/plain", bytes.NewReader(body), int64(len(body))); err != nil {
		log.Printf("[keys] thử R2: %v", err)
		switch msg := err.Error(); {
		case strings.Contains(msg, "NoSuchBucket"):
			return errors.New("Không tìm thấy bucket này trong tài khoản Cloudflare.")
		case strings.Contains(msg, "HTTP 401"), strings.Contains(msg, "HTTP 403"):
			return errors.New("Cloudflare từ chối khoá. Hãy kiểm tra Access Key ID, Secret Access Key và quyền Object Read & Write cho bucket này.")
		}
		return errors.New("Không tải được tệp thử lên kho. Hãy kiểm tra lại Account ID và khoá.")
	}
	defer func() { _ = s.Delete(context.WithoutCancel(ctx), key) }()
	for i := 0; i < 3; i++ { // địa chỉ công khai mới bật có thể mất vài giây
		if i > 0 && sleepCtx(ctx, h.wait) != nil {
			break
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.PublicURL(key), nil)
		if err != nil {
			break
		}
		resp, err := h.public.Do(req)
		if err != nil {
			continue
		}
		got, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK && bytes.Equal(got, body) {
			return nil
		}
	}
	return errors.New("Khoá đúng nhưng không mở được tệp qua địa chỉ công khai. Hãy kiểm tra đã bật Public Development URL và chép đúng địa chỉ của bucket này.")
}
