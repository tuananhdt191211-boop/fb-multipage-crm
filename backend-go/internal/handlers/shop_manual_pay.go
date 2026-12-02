package handlers

// Thanh toán thủ công kiểu Mỹ: Zelle, Venmo, Check
// ---------------------------------------------------------------------------
// - Chủ shop tự nhập tài khoản nhận tiền + ảnh QR cho từng cách (đổi được bất cứ lúc nào ở tab "Thanh toán & ship";
//   đơn lưu lại tài khoản đã hiện cho khách lúc đặt vào cột pay_to để đối chiếu khi đã đổi cổng).
// - Khách chuyển tiền (hoặc ký check) rồi BẮT BUỘC: nhập tên của chính họ trên Zelle / Venmo / Check và gửi ảnh
//     Zelle / Venmo: ảnh chụp màn hình chuyển tiền thành công (side = "proof")
//     Check:         ảnh 2 mặt của tờ check (side = "front" và "back")
//   Ảnh được tải lên TRƯỚC qua POST /public/payment-proofs, đơn chỉ nhận mã ảnh (proof_refs). Máy chủ kiểm tra lại
//   khi tạo đơn nên không thể bỏ qua bước này bằng cách gọi API trực tiếp.
// - Ảnh minh chứng chứa thông tin tài chính (số tài khoản trên check...) nên KHÔNG đưa vào thư viện ảnh công khai:
//   lưu riêng trong PostgreSQL, chỉ chủ shop (đã đăng nhập, đúng website) mới xem được. Ảnh tải lên mà không gắn
//   vào đơn nào sẽ bị xoá sau vài giờ.
// - Đơn có payment_status = "pending" tới khi chủ shop xem ảnh và bấm "Đã nhận tiền" (UpdateOrderStatus).
//   Kho được giữ ngay khi đặt (khách đã chuyển tiền), huỷ đơn thì hoàn kho.

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	maxProofBytes       = 2 << 20 // 2MB / ảnh (giao diện đã nén trước khi tải lên)
	maxProofsPerOrder   = 3
	maxPendingProofs    = 60 // ảnh chưa gắn vào đơn của mỗi website: chặn kẻ xấu làm đầy database
	proofOrphanLifetime = 6 * time.Hour
)

// Số điện thoại quốc tế cho khách ở nước ngoài: +14155551234
var intlPhoneRe = regexp.MustCompile(`^\+?[0-9]{7,15}$`)

func isManualMethod(m string) bool { return m == "zelle" || m == "venmo" || m == "check" }

// ----------------------------------------------------------------- Model

type OrderPaymentProof struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	StorefrontID uint      `gorm:"index;not null" json:"-"`
	Ref          string    `gorm:"size:64;uniqueIndex;not null" json:"-"` // mã ngẫu nhiên, khó đoán: khách đưa vào đơn khi đặt
	OrderID      *uint     `gorm:"index" json:"-"`                        // nil = chưa gắn vào đơn nào
	Side         string    `gorm:"size:10" json:"side"`                   // proof | front | back
	ContentType  string    `gorm:"size:50;not null" json:"-"`
	Size         int64     `json:"size"`
	Data         []byte    `gorm:"type:bytea" json:"-"`
	CreatedAt    time.Time `gorm:"index" json:"created_at"`
}

// orderProofMeta: thông tin nhẹ (không có dữ liệu ảnh) trả cùng đơn hàng cho chủ shop
type orderProofMeta struct {
	ID   uint   `json:"id"`
	Side string `json:"side"`
}

// ----------------------------------------------------------------- Cài đặt của chủ shop

func manualFields(ps ShopPaymentSettings, m string) (enabled bool, qr, account, note string) {
	switch m {
	case "zelle":
		return ps.ZelleEnabled, ps.ZelleQRURL, ps.ZelleAccount, ps.ZelleNote
	case "venmo":
		return ps.VenmoEnabled, ps.VenmoQRURL, ps.VenmoAccount, ps.VenmoNote
	case "check":
		return ps.CheckEnabled, ps.CheckQRURL, ps.CheckAccount, ps.CheckNote
	}
	return false, "", "", ""
}

// manualReady: đã bật và có gì đó để khách thanh toán tới (tài khoản hoặc ảnh QR)
func manualReady(ps ShopPaymentSettings, m string) bool {
	en, qr, acc, _ := manualFields(ps, m)
	return en && (qr != "" || acc != "")
}

func anyManualReady(ps ShopPaymentSettings) bool {
	return manualReady(ps, "zelle") || manualReady(ps, "venmo") || manualReady(ps, "check")
}

// manualPublic: phần được phép hiện cho khách ở trang thanh toán (nil = không bật)
func manualPublic(ps ShopPaymentSettings, m string) any {
	if !manualReady(ps, m) {
		return nil
	}
	_, qr, acc, note := manualFields(ps, m)
	return gin.H{"qr_url": qr, "account": acc, "note": note}
}

// manualPayTo: tài khoản nhận tiền đang hiện cho khách, chụp lại vào đơn
func manualPayTo(ps ShopPaymentSettings, m string) string {
	_, qr, acc, _ := manualFields(ps, m)
	if acc != "" {
		return trimTo(acc, 300)
	}
	return trimTo("QR: "+qr, 300)
}

// cleanManual chuẩn hoá một cách thanh toán; trả (qr, tài khoản, lời nhắn, lỗi)
func cleanManual(label string, enabled bool, qr, acc, note string) (string, string, string, string) {
	qr = strings.TrimSpace(qr)
	if qr != "" && (len(qr) > 600 || safeMediaURL(qr) == "") {
		return "", "", "", fmt.Sprintf("Link ảnh QR của %s không hợp lệ.", label)
	}
	acc = trimTo(acc, 300)
	note = trimTo(note, 600)
	if enabled && qr == "" && acc == "" {
		return "", "", "", fmt.Sprintf("Cần nhập tài khoản nhận tiền hoặc ảnh QR để bật %s.", label)
	}
	return qr, acc, note, ""
}

// applyManualSettings ghi cài đặt Zelle / Venmo / Check vào ps; trả thông báo lỗi (rỗng = ổn)
func applyManualSettings(ps *ShopPaymentSettings,
	ze bool, zqr, zacc, znote string,
	ve bool, vqr, vacc, vnote string,
	ce bool, cqr, cacc, cnote string) string {
	var msg string
	if zqr, zacc, znote, msg = cleanManual("Zelle", ze, zqr, zacc, znote); msg != "" {
		return msg
	}
	if vqr, vacc, vnote, msg = cleanManual("Venmo", ve, vqr, vacc, vnote); msg != "" {
		return msg
	}
	if cqr, cacc, cnote, msg = cleanManual("Check", ce, cqr, cacc, cnote); msg != "" {
		return msg
	}
	ps.ZelleEnabled, ps.ZelleQRURL, ps.ZelleAccount, ps.ZelleNote = ze, zqr, zacc, znote
	ps.VenmoEnabled, ps.VenmoQRURL, ps.VenmoAccount, ps.VenmoNote = ve, vqr, vacc, vnote
	ps.CheckEnabled, ps.CheckQRURL, ps.CheckAccount, ps.CheckNote = ce, cqr, cacc, cnote
	return ""
}

// ----------------------------------------------------------------- Kiểm tra khi khách đặt hàng

func manualLabel(m string) string {
	switch m {
	case "zelle":
		return "Zelle"
	case "venmo":
		return "Venmo"
	}
	return "Check"
}

// validateManualPayment kiểm tra tên người trả + ảnh minh chứng; trả các ảnh hợp lệ (chưa có dữ liệu) hoặc thông báo lỗi
func (h *StorefrontHandler) validateManualPayment(siteID uint, method, payer string, refs []string) ([]OrderPaymentProof, string) {
	label := manualLabel(method)
	if len([]rune(strings.TrimSpace(payer))) < 2 {
		if method == "check" {
			return nil, "Vui lòng nhập tên in trên tờ Check (tên chủ tài khoản)."
		}
		return nil, fmt.Sprintf("Vui lòng nhập tên tài khoản %s của bạn (tên người chuyển tiền).", label)
	}
	seen := map[string]bool{}
	clean := make([]string, 0, len(refs))
	for _, r := range refs {
		r = strings.TrimSpace(r)
		if r != "" && !seen[r] {
			seen[r] = true
			clean = append(clean, r)
		}
	}
	if len(clean) == 0 {
		if method == "check" {
			return nil, "Vui lòng gửi ảnh Check đã ký, đủ 2 mặt (mặt trước và mặt sau)."
		}
		return nil, fmt.Sprintf("Vui lòng gửi ảnh chụp màn hình chuyển tiền %s thành công.", label)
	}
	if len(clean) > maxProofsPerOrder {
		return nil, "Đính kèm quá nhiều ảnh."
	}
	var rows []OrderPaymentProof
	if err := h.DB.Select("id", "ref", "side").Where("storefront_id = ? AND order_id IS NULL AND ref IN ?", siteID, clean).Find(&rows).Error; err != nil || len(rows) != len(clean) {
		return nil, "Ảnh minh chứng đã hết hạn hoặc không hợp lệ, vui lòng tải ảnh lên lại."
	}
	sides := map[string]int{}
	for _, r := range rows {
		sides[r.Side]++
	}
	if method == "check" {
		if sides["front"] != 1 || sides["back"] != 1 || len(rows) != 2 {
			return nil, "Vui lòng gửi ảnh Check đã ký, đủ 2 mặt (mặt trước và mặt sau)."
		}
	} else if sides["proof"] != len(rows) {
		return nil, fmt.Sprintf("Vui lòng gửi ảnh chụp màn hình chuyển tiền %s thành công.", label)
	}
	return rows, ""
}

// attachProofs gắn ảnh vào đơn vừa tạo (trong cùng transaction): mỗi ảnh chỉ dùng được cho một đơn
func attachProofs(tx *gorm.DB, siteID, orderID uint, proofs []OrderPaymentProof) error {
	ids := make([]uint, 0, len(proofs))
	for _, p := range proofs {
		ids = append(ids, p.ID)
	}
	res := tx.Model(&OrderPaymentProof{}).Where("id IN ? AND storefront_id = ? AND order_id IS NULL", ids, siteID).Update("order_id", orderID)
	if res.Error != nil {
		return res.Error
	}
	if int(res.RowsAffected) != len(ids) {
		return errors.New("Ảnh minh chứng đã được dùng cho đơn khác hoặc đã hết hạn, vui lòng tải ảnh lên lại.")
	}
	return nil
}

// fillProofMeta điền danh sách ảnh minh chứng (chỉ id + mặt) cho các đơn Zelle / Venmo / Check
func (h *StorefrontHandler) fillProofMeta(list []ShopOrder) {
	ids := make([]uint, 0)
	for _, o := range list {
		if isManualMethod(o.PaymentMethod) {
			ids = append(ids, o.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	var rows []struct {
		ID      uint
		OrderID uint
		Side    string
	}
	h.DB.Model(&OrderPaymentProof{}).Select("id, order_id, side").Where("order_id IN ?", ids).Order("id ASC").Scan(&rows)
	byOrder := map[uint][]orderProofMeta{}
	for _, r := range rows {
		byOrder[r.OrderID] = append(byOrder[r.OrderID], orderProofMeta{ID: r.ID, Side: r.Side})
	}
	for i := range list {
		list[i].Proofs = byOrder[list[i].ID]
	}
}

// ----------------------------------------------------------------- API

var proofLimiter = struct {
	sync.Mutex
	hits map[string][]time.Time
}{hits: map[string][]time.Time{}}

// allowProofUpload: tối đa 12 ảnh / 10 phút / IP
func allowProofUpload(ip string) bool {
	proofLimiter.Lock()
	defer proofLimiter.Unlock()
	now := time.Now()
	keep := proofLimiter.hits[ip][:0]
	for _, t := range proofLimiter.hits[ip] {
		if now.Sub(t) < 10*time.Minute {
			keep = append(keep, t)
		}
	}
	if len(keep) >= 12 {
		proofLimiter.hits[ip] = keep
		return false
	}
	proofLimiter.hits[ip] = append(keep, now)
	return true
}

// UploadPaymentProof POST /api/v1/storefront/public/payment-proofs (multipart: slug, side, file, replace?)
// Khách tải ảnh minh chứng lên trước khi đặt hàng; trả mã ảnh để đưa vào proof_refs của đơn.
func (h *StorefrontHandler) UploadPaymentProof(c *gin.Context) {
	if !allowProofUpload(c.ClientIP()) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "Bạn tải ảnh quá nhanh, vui lòng thử lại sau ít phút."})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxProofBytes+(1<<20))
	sf, ok := h.publishedSiteBySlug(c.PostForm("slug"))
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "Không tìm thấy cửa hàng."})
		return
	}
	side := c.PostForm("side")
	if side != "proof" && side != "front" && side != "back" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	fh, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Vui lòng chọn ảnh (tối đa 2MB)."})
		return
	}
	if fh.Size <= 0 || fh.Size > maxProofBytes {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Ảnh tối đa 2MB."})
		return
	}
	f, err := fh.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Không đọc được ảnh."})
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxProofBytes+1))
	if err != nil || len(data) == 0 || len(data) > maxProofBytes {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Ảnh không hợp lệ hoặc quá lớn."})
		return
	}
	ctype, isImage := detectImageType(data)
	if !isImage {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Chỉ nhận ảnh JPG, PNG, WEBP hoặc GIF."})
		return
	}

	// Dọn ảnh mồ côi (khách tải lên rồi bỏ đi) và ảnh khách vừa thay thế
	h.DB.Where("storefront_id = ? AND order_id IS NULL AND created_at < ?", sf.ID, time.Now().Add(-proofOrphanLifetime)).Delete(&OrderPaymentProof{})
	if old := strings.TrimSpace(c.PostForm("replace")); old != "" {
		h.DB.Where("storefront_id = ? AND order_id IS NULL AND ref = ?", sf.ID, old).Delete(&OrderPaymentProof{})
	}
	var pending int64
	h.DB.Model(&OrderPaymentProof{}).Where("storefront_id = ? AND order_id IS NULL", sf.ID).Count(&pending)
	if pending >= maxPendingProofs {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "Hệ thống đang nhận quá nhiều ảnh, vui lòng thử lại sau ít phút."})
		return
	}

	p := OrderPaymentProof{StorefrontID: sf.ID, Ref: randomToken(), Side: side, ContentType: ctype, Size: int64(len(data)), Data: data}
	if err := h.DB.Create(&p).Error; err != nil {
		log.Printf("[payment-proof] lưu ảnh lỗi: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Lưu ảnh thất bại, vui lòng thử lại."})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"ref": p.Ref, "side": p.Side})
}

// GetOrderProof GET /api/v1/storefront/sites/:id/orders/:oid/proofs/:pid — chủ shop xem ảnh minh chứng (riêng tư, cần đăng nhập)
func (h *StorefrontHandler) GetOrderProof(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	var p OrderPaymentProof
	if h.DB.Where("id = ? AND order_id = ? AND storefront_id = ?", c.Param("pid"), c.Param("oid"), sf.ID).First(&p).Error != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Không tìm thấy ảnh."})
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "default-src 'none'; sandbox")
	c.Data(http.StatusOK, p.ContentType, p.Data)
}
