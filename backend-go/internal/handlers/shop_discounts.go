package handlers

// Mã giảm giá của website bán hàng
// ---------------------------------------------------------------------------
// - Chủ shop tạo mã (giảm %, giảm số tiền cố định, hoặc miễn phí vận chuyển) kèm điều kiện: đơn tối thiểu, số lượt dùng tối đa, thời gian hiệu lực, tạm dừng.
// - Khách nhập mã ở trang thanh toán (hoặc mã tự áp dụng từ popup / link ?discount=MÃ). Máy chủ KHÔNG tin số tiền giảm từ trình duyệt:
//   khi tạo đơn, mã được tra lại, tính lại trên tạm tính + phí ship lấy từ database, rồi trừ lượt dùng trong cùng transaction với việc tạo đơn.
// - Tổng đơn = tạm tính + phí ship − giảm giá. Giảm giá không bao giờ vượt quá tạm tính (mã miễn phí ship thì bằng đúng phí ship).
// - Huỷ đơn hoàn lại lượt dùng của mã (một lần), mở lại đơn thì trừ lại.
// - API công khai chỉ để XEM TRƯỚC số tiền giảm (GET /public/discount); có giới hạn số lần thử theo IP để không dò mã được.

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const maxDiscountsPerSite = 200

// errDiscountGone: mã vừa hết lượt dùng (hoặc bị tạm dừng) giữa lúc kiểm tra và lúc tạo đơn
var errDiscountGone = errors.New("discount gone")

var discountCodeRe = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{2,31}$`)

type ShopDiscount struct {
	ID           uint       `gorm:"primaryKey" json:"id"`
	StorefrontID uint       `gorm:"not null;uniqueIndex:idx_shop_discount_code" json:"-"`
	Code         string     `gorm:"size:32;not null;uniqueIndex:idx_shop_discount_code" json:"code"`
	Kind         string     `gorm:"size:10;not null" json:"kind"` // percent | fixed | freeship
	Value        int64      `json:"value"`                        // percent: 1..100; fixed: số tiền VND; freeship: không dùng
	MinSubtotal  int64      `json:"min_subtotal"`                 // tạm tính tối thiểu (VND), 0 = không yêu cầu
	MaxUses      int        `json:"max_uses"`                     // 0 = không giới hạn
	UsedCount    int        `json:"used_count"`
	StartsAt     *time.Time `json:"starts_at"`
	EndsAt       *time.Time `json:"ends_at"`
	Paused       bool       `json:"paused"` // không đặt default cho cột bool (GORM đổi false thành true khi tạo)
	Note         string     `gorm:"size:120" json:"note"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

func migrateDiscounts(db *gorm.DB) {
	_ = db.AutoMigrate(&ShopDiscount{})
}

// normalizeDiscountCode: chữ HOA, bỏ khoảng trắng hai đầu
func normalizeDiscountCode(raw string) string {
	return strings.ToUpper(strings.TrimSpace(raw))
}

// Lý do mã không dùng được: mã cố định để giao diện dịch đúng ngôn ngữ của khách
const (
	discNotFound  = "not_found"
	discPaused    = "paused"
	discNotYet    = "not_started"
	discExpired   = "expired"
	discUsedUp    = "used_up"
	discMinOrder  = "min_subtotal"
	discNoShip    = "no_shipping"
	discEmptyCart = "empty_cart"
)

// discountReasonText: thông báo tiếng Việt cho lỗi trả về từ API tạo đơn (giao diện ưu tiên dịch theo mã lý do)
func discountReasonText(reason string, d *ShopDiscount) string {
	switch reason {
	case discNotFound:
		return "Mã giảm giá không tồn tại."
	case discPaused:
		return "Mã giảm giá đang tạm dừng."
	case discNotYet:
		return "Mã giảm giá chưa đến thời gian áp dụng."
	case discExpired:
		return "Mã giảm giá đã hết hạn."
	case discUsedUp:
		return "Mã giảm giá đã hết lượt sử dụng."
	case discMinOrder:
		if d != nil {
			return "Đơn hàng cần tối thiểu " + strconv.FormatInt(d.MinSubtotal, 10) + "đ để dùng mã này."
		}
		return "Đơn hàng chưa đạt mức tối thiểu của mã này."
	case discNoShip:
		return "Đơn này đã được miễn phí vận chuyển nên không cần mã."
	}
	return "Mã giảm giá không hợp lệ."
}

// compute tính số tiền giảm cho một đơn; reason khác rỗng nghĩa là mã không dùng được lúc này
func (d *ShopDiscount) compute(subtotal, ship int64, now time.Time) (amount int64, reason string) {
	switch {
	case d.Paused:
		return 0, discPaused
	case d.StartsAt != nil && now.Before(*d.StartsAt):
		return 0, discNotYet
	case d.EndsAt != nil && now.After(*d.EndsAt):
		return 0, discExpired
	case d.MaxUses > 0 && d.UsedCount >= d.MaxUses:
		return 0, discUsedUp
	case subtotal <= 0:
		return 0, discEmptyCart
	case d.MinSubtotal > 0 && subtotal < d.MinSubtotal:
		return 0, discMinOrder
	}
	switch d.Kind {
	case "percent":
		amount = subtotal * d.Value / 100
	case "fixed":
		amount = d.Value
	case "freeship":
		if ship <= 0 {
			return 0, discNoShip
		}
		return ship, ""
	}
	if amount > subtotal {
		amount = subtotal
	}
	if amount < 0 {
		amount = 0
	}
	return amount, ""
}

// findDiscount tra mã (không phân biệt hoa thường) trong đúng website
func (h *StorefrontHandler) findDiscount(siteID uint, code string) (*ShopDiscount, bool) {
	code = normalizeDiscountCode(code)
	if code == "" {
		return nil, false
	}
	var d ShopDiscount
	if h.DB.Where("storefront_id = ? AND code = ?", siteID, code).Limit(1).Find(&d).RowsAffected == 0 {
		return nil, false
	}
	return &d, true
}

// ----------------------------------------------------------------- API công khai (xem trước)

// Chống dò mã: tối đa 25 lần thử / 10 phút / IP
var discountLimiter = struct {
	sync.Mutex
	hits map[string][]time.Time
}{hits: map[string][]time.Time{}}

func allowDiscountTry(ip string) bool {
	discountLimiter.Lock()
	defer discountLimiter.Unlock()
	now := time.Now()
	keep := discountLimiter.hits[ip][:0]
	for _, t := range discountLimiter.hits[ip] {
		if now.Sub(t) < 10*time.Minute {
			keep = append(keep, t)
		}
	}
	if len(keep) >= 25 {
		discountLimiter.hits[ip] = keep
		return false
	}
	discountLimiter.hits[ip] = append(keep, now)
	return true
}

// PublicCheckDiscount GET /api/v1/storefront/public/discount?slug=&code=&subtotal=&shipping=
// Chỉ để hiện trước số tiền giảm (tạm tính / phí ship do trình duyệt gửi lên, chỉ dùng để tính xem trước). Số tiền thật do CreatePublicOrder tính lại.
func (h *StorefrontHandler) PublicCheckDiscount(c *gin.Context) {
	if !allowDiscountTry(c.ClientIP()) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "Bạn thử mã quá nhiều lần, vui lòng thử lại sau ít phút."})
		return
	}
	sf, ok := h.publishedSiteBySlug(c.Query("slug"))
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "Không tìm thấy cửa hàng."})
		return
	}
	d, found := h.findDiscount(sf.ID, c.Query("code"))
	if !found {
		c.JSON(http.StatusOK, gin.H{"valid": false, "reason": discNotFound})
		return
	}
	subtotal, _ := strconv.ParseInt(c.Query("subtotal"), 10, 64)
	ship, _ := strconv.ParseInt(c.Query("shipping"), 10, 64)
	amount, reason := d.compute(subtotal, ship, time.Now())
	if reason != "" {
		c.JSON(http.StatusOK, gin.H{"valid": false, "reason": reason, "min_subtotal": d.MinSubtotal, "code": d.Code})
		return
	}
	c.JSON(http.StatusOK, gin.H{"valid": true, "code": d.Code, "kind": d.Kind, "value": d.Value, "discount": amount, "min_subtotal": d.MinSubtotal})
}

// ----------------------------------------------------------------- API chủ shop

type discountReq struct {
	Code        string  `json:"code"`
	Kind        string  `json:"kind"`
	Value       int64   `json:"value"`
	MinSubtotal int64   `json:"min_subtotal"`
	MaxUses     int     `json:"max_uses"`
	StartsAt    *string `json:"starts_at"`
	EndsAt      *string `json:"ends_at"`
	Paused      bool    `json:"paused"`
	Note        string  `json:"note"`
}

func parseOptTime(s *string) (*time.Time, bool) {
	if s == nil || strings.TrimSpace(*s) == "" {
		return nil, true
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(*s))
	if err != nil {
		return nil, false
	}
	return &t, true
}

// fillDiscount kiểm tra yêu cầu và ghi vào d; trả thông báo lỗi (rỗng = ổn)
func fillDiscount(d *ShopDiscount, req discountReq, isNew bool) string {
	if isNew {
		code := normalizeDiscountCode(req.Code)
		if !discountCodeRe.MatchString(code) {
			return "Mã chỉ gồm chữ không dấu, số, dấu - hoặc _, dài 3–32 ký tự."
		}
		d.Code = code
	}
	switch req.Kind {
	case "percent":
		if req.Value < 1 || req.Value > 100 {
			return "Phần trăm giảm phải từ 1 đến 100."
		}
	case "fixed":
		if req.Value < 1 || req.Value > 1000000000 {
			return "Số tiền giảm không hợp lệ."
		}
	case "freeship":
		req.Value = 0
	default:
		return "Loại mã giảm giá không hợp lệ."
	}
	if req.MinSubtotal < 0 || req.MinSubtotal > 10000000000 {
		return "Đơn tối thiểu không hợp lệ."
	}
	if req.MaxUses < 0 || req.MaxUses > 1000000 {
		return "Số lượt dùng tối đa không hợp lệ."
	}
	starts, ok1 := parseOptTime(req.StartsAt)
	ends, ok2 := parseOptTime(req.EndsAt)
	if !ok1 || !ok2 {
		return "Thời gian hiệu lực không hợp lệ."
	}
	if starts != nil && ends != nil && !ends.After(*starts) {
		return "Thời gian kết thúc phải sau thời gian bắt đầu."
	}
	d.Kind, d.Value, d.MinSubtotal, d.MaxUses = req.Kind, req.Value, req.MinSubtotal, req.MaxUses
	d.StartsAt, d.EndsAt, d.Paused = starts, ends, req.Paused
	d.Note = trimTo(req.Note, 120)
	return ""
}

// ListDiscounts GET /api/v1/storefront/sites/:id/discounts
func (h *StorefrontHandler) ListDiscounts(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	var list []ShopDiscount
	h.DB.Where("storefront_id = ?", sf.ID).Order("id DESC").Limit(maxDiscountsPerSite).Find(&list)
	c.JSON(http.StatusOK, gin.H{"discounts": list})
}

// CreateDiscount POST /api/v1/storefront/sites/:id/discounts
func (h *StorefrontHandler) CreateDiscount(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	var req discountReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	var n int64
	h.DB.Model(&ShopDiscount{}).Where("storefront_id = ?", sf.ID).Count(&n)
	if n >= maxDiscountsPerSite {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Mỗi website tối đa 200 mã giảm giá. Hãy xoá bớt mã không dùng."})
		return
	}
	d := ShopDiscount{StorefrontID: sf.ID}
	if msg := fillDiscount(&d, req, true); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}
	var dup int64
	h.DB.Model(&ShopDiscount{}).Where("storefront_id = ? AND code = ?", sf.ID, d.Code).Count(&dup)
	if dup > 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "Mã này đã tồn tại. Hãy chọn mã khác."})
		return
	}
	if err := h.DB.Create(&d).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Không tạo được mã giảm giá."})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"discount": d})
}

// UpdateDiscount PUT /api/v1/storefront/sites/:id/discounts/:did — không đổi được chữ mã (đơn cũ đã lưu mã này)
func (h *StorefrontHandler) UpdateDiscount(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	var d ShopDiscount
	if h.DB.Where("id = ? AND storefront_id = ?", c.Param("did"), sf.ID).First(&d).Error != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Không tìm thấy mã giảm giá."})
		return
	}
	var req discountReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	if msg := fillDiscount(&d, req, false); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}
	// Select("*") để ghi cả giá trị rỗng / false / nil (GORM bỏ qua giá trị 0 khi Save chỉ vài trường)
	if err := h.DB.Select("*").Omit("id", "storefront_id", "code", "used_count", "created_at").Save(&d).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Lưu mã giảm giá thất bại."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"discount": d})
}

// DeleteDiscount DELETE /api/v1/storefront/sites/:id/discounts/:did
func (h *StorefrontHandler) DeleteDiscount(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	res := h.DB.Where("id = ? AND storefront_id = ?", c.Param("did"), sf.ID).Delete(&ShopDiscount{})
	if res.Error != nil || res.RowsAffected == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Không tìm thấy mã giảm giá."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// ----------------------------------------------------------------- Dùng khi tạo / huỷ đơn

// useDiscount trừ một lượt dùng (nguyên tử: hai đơn cùng lúc không vượt quá giới hạn); false = vừa hết lượt / bị tạm dừng
func useDiscount(tx *gorm.DB, id uint) bool {
	res := tx.Model(&ShopDiscount{}).
		Where("id = ? AND paused = ? AND (max_uses = 0 OR used_count < max_uses)", id, false).
		UpdateColumn("used_count", gorm.Expr("used_count + 1"))
	return res.Error == nil && res.RowsAffected > 0
}

// releaseDiscount hoàn lại một lượt dùng khi đơn bị huỷ (không bao giờ xuống dưới 0)
func releaseDiscount(tx *gorm.DB, siteID uint, code string) {
	if code == "" {
		return
	}
	_ = tx.Model(&ShopDiscount{}).Where("storefront_id = ? AND code = ? AND used_count > 0", siteID, code).
		UpdateColumn("used_count", gorm.Expr("used_count - 1")).Error
}

// reuseDiscount trừ lại một lượt khi mở lại đơn đã huỷ (không chặn nếu đã hết lượt: đơn này vốn đã được hưởng mã)
func reuseDiscount(tx *gorm.DB, siteID uint, code string) {
	if code == "" {
		return
	}
	_ = tx.Model(&ShopDiscount{}).Where("storefront_id = ? AND code = ?", siteID, code).
		UpdateColumn("used_count", gorm.Expr("used_count + 1")).Error
}
