package handlers

// Test tích hợp: thanh toán thủ công Zelle / Venmo / Check (shop_manual_pay.go).
//   TEST_DATABASE_URL=postgres://fbcrm:fbcrm_secret_password@localhost:5432/fbcrm_manualpay_test?sslmode=disable \
//   go test ./internal/handlers -run ManualPay -count=1 -v

import (
	"bytes"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

const manualPayPrice = 250000 // 2 cái = 500.000đ = 20,00 USD với tỉ giá giả lập bên dưới

// newManualPayEnv: môi trường sản phẩm + các route Zelle / Venmo / Check; tỉ giá được giả lập để khỏi gọi mạng
func newManualPayEnv(t *testing.T) (*productEnv, uint) {
	t.Helper()
	e := newProductEnv(t)
	rateCache.Lock()
	rateCache.rates = map[string]float64{"USD": 1.0 / 25000, "VND": 1}
	rateCache.updated, rateCache.fetched = time.Now(), time.Now()
	rateCache.Unlock()

	as := func(uid uint, fn gin.HandlerFunc) gin.HandlerFunc {
		return func(c *gin.Context) { c.Set("user_id", uid); fn(c) }
	}
	e.r.POST("/api/v1/storefront/public/payment-proofs", e.h.UploadPaymentProof)
	e.r.GET("/api/v1/storefront/public/checkout-config", e.h.PublicCheckoutConfig)
	e.r.GET("/api/v1/storefront/sites/:id/payment-settings", as(7, e.h.GetPaymentSettings))
	e.r.PUT("/api/v1/storefront/sites/:id/payment-settings", as(7, e.h.SavePaymentSettings))
	e.r.GET("/api/v1/storefront/sites/:id/orders/:oid/proofs/:pid", as(7, e.h.GetOrderProof))
	e.r.GET("/other/sites/:id/orders/:oid/proofs/:pid", as(8, e.h.GetOrderProof)) // chủ shop khác

	w, out := e.do("POST", e.base()+"/products", map[string]any{"name": "Áo thun", "price": manualPayPrice, "stock": 5})
	if w.Code != 201 {
		t.Fatalf("tạo sản phẩm: %d %s", w.Code, w.Body.String())
	}
	return e, uint(vtNum(vtMap(out["product"])["id"]))
}

// saveManualSettings bật Zelle (tài khoản + QR), Venmo (chỉ tài khoản), Check (tài khoản) và giữ COD
func (e *productEnv) saveManualSettings(t *testing.T, extra map[string]any) {
	t.Helper()
	body := map[string]any{
		"cod_enabled":   true,
		"zelle_enabled": true, "zelle_account": "Shop LLC", "zelle_contact": "pay@shop.example", "zelle_qr_url": "https://cdn.example.com/zelle-qr.png", "zelle_note": "Ghi mã đơn vào memo",
		"venmo_enabled": true, "venmo_account": "@shop-llc",
		"check_enabled": true, "check_account": "Shop LLC",
		"check_sample_front_url": "https://cdn.example.com/check-front.png", "check_sample_back_url": "https://cdn.example.com/check-back.png",
	}
	for k, v := range extra {
		body[k] = v
	}
	w, out := e.do("PUT", e.base()+"/payment-settings", body)
	if w.Code != 200 {
		t.Fatalf("lưu cài đặt: %d %v", w.Code, out)
	}
}

func (e *productEnv) uploadProof(t *testing.T, side string) string {
	t.Helper()
	w, out := e.upload("/api/v1/storefront/public/payment-proofs", "file", "shot.png", tinyPNG, map[string]string{"slug": "test-shop", "side": side})
	if w.Code != 201 {
		t.Fatalf("tải ảnh (%s): %d %s", side, w.Code, w.Body.String())
	}
	return out["ref"].(string)
}

func (e *productEnv) manualOrder(pid uint, extra map[string]any) (*httptest.ResponseRecorder, map[string]any) {
	body := map[string]any{
		"slug": "test-shop", "items": []map[string]any{{"product_id": pid, "qty": 2}},
		"customer_name": "John Smith", "phone": "+1 (415) 555-1234", "address": "1 Main St, Austin TX", "payment_method": "zelle",
	}
	for k, v := range extra {
		body[k] = v
	}
	orderLimiter.Lock() // test gọi liên tục từ một IP: không để giới hạn 8 đơn / 10 phút chen vào
	orderLimiter.hits = map[string][]time.Time{}
	orderLimiter.Unlock()
	return e.do("POST", "/api/v1/storefront/public/orders", body)
}

func (e *productEnv) pendingProofs() int64 {
	var n int64
	e.db.Raw("SELECT count(*) FROM order_payment_proofs WHERE order_id IS NULL").Scan(&n)
	return n
}

func TestManualPaySettingsAndConfig(t *testing.T) {
	e, _ := newManualPayEnv(t)

	// Chưa cấu hình: khách không thấy Zelle / Venmo / Check
	_, cfg := e.do("GET", "/api/v1/storefront/public/checkout-config?slug=test-shop", nil)
	if cfg["zelle"] != nil || cfg["venmo"] != nil || cfg["check"] != nil {
		t.Fatalf("chưa bật mà đã hiện: %v", cfg)
	}

	save := func(body map[string]any) int {
		body["cod_enabled"] = true
		w, _ := e.do("PUT", e.base()+"/payment-settings", body)
		return w.Code
	}
	// Bật mà không có tên tài khoản -> từ chối (cả ba cách), kể cả khi đã có QR
	for _, m := range []string{"zelle", "venmo", "check"} {
		if code := save(map[string]any{m + "_enabled": true}); code != 400 {
			t.Errorf("bật %s không có tên tài khoản phải 400, được %d", m, code)
		}
		if code := save(map[string]any{m + "_enabled": true, m + "_qr_url": "https://cdn.example.com/qr.png"}); code != 400 {
			t.Errorf("bật %s chỉ có QR (thiếu tên tài khoản) phải 400, được %d", m, code)
		}
	}
	// Zelle: có tên nhưng thiếu số điện thoại / Gmail -> từ chối
	if code := save(map[string]any{"zelle_enabled": true, "zelle_account": "Shop LLC"}); code != 400 {
		t.Errorf("bật Zelle thiếu số điện thoại / Gmail phải 400, được %d", code)
	}
	// Số điện thoại / Gmail của Zelle phải đúng dạng
	for _, bad := range []string{"not-an-email", "a@b", "Shop <a@b.com>", "12345", "abc-def-ghij"} {
		if code := save(map[string]any{"zelle_enabled": true, "zelle_account": "Shop LLC", "zelle_contact": bad}); code != 400 {
			t.Errorf("liên hệ Zelle %q phải bị từ chối (400), được %d", bad, code)
		}
	}
	for _, good := range []string{"pay@shop.example", "Shop.LLC@gmail.com", "(415) 555-1234", "+1 415 555 1234", "415-555-1234", "4155551234"} {
		if code := save(map[string]any{"zelle_enabled": true, "zelle_account": "Shop LLC", "zelle_contact": good}); code != 200 {
			t.Errorf("liên hệ Zelle %q phải được nhận (200), được %d", good, code)
		}
	}
	// Link QR không an toàn -> từ chối
	if code := save(map[string]any{"venmo_account": "@shop", "venmo_qr_url": "javascript:alert(1)"}); code != 400 {
		t.Errorf("link QR javascript: phải 400, được %d", code)
	}
	// Chỉ bật Zelle, tắt COD: vẫn hợp lệ (có ít nhất một cách thanh toán)
	w, _ := e.do("PUT", e.base()+"/payment-settings", map[string]any{"zelle_enabled": true, "zelle_account": "Shop LLC", "zelle_contact": "pay@shop.example"})
	if w.Code != 200 {
		t.Fatalf("chỉ Zelle: %d %s", w.Code, w.Body.String())
	}
	_, cfg = e.do("GET", "/api/v1/storefront/public/checkout-config?slug=test-shop", nil)
	if cfg["cod"] != false || cfg["zelle"] == nil {
		t.Errorf("chỉ bật Zelle thì COD phải tắt và Zelle hiện: %v", cfg)
	}

	// Đổi cổng nhận tiền: khách thấy ngay thông tin mới (tên tài khoản + số điện thoại / Gmail tách riêng)
	e.saveManualSettings(t, nil)
	_, cfg = e.do("GET", "/api/v1/storefront/public/checkout-config?slug=test-shop", nil)
	z := vtMap(cfg["zelle"])
	if z["account"] != "Shop LLC" || z["contact"] != "pay@shop.example" || z["qr_url"] != "https://cdn.example.com/zelle-qr.png" || z["note"] != "Ghi mã đơn vào memo" {
		t.Errorf("thông tin Zelle công khai sai: %v", z)
	}
	if v := vtMap(cfg["venmo"]); v["account"] != "@shop-llc" || v["contact"] != "" || v["qr_url"] != "" {
		t.Errorf("Venmo sai: %v", v)
	}
	if c := vtMap(cfg["check"]); c["account"] != "Shop LLC" || c["contact"] != "" {
		t.Errorf("Check sai: %v", c)
	}
	// 2 ảnh check mẫu chỉ có ở Check
	if c := vtMap(cfg["check"]); c["sample_front"] != "https://cdn.example.com/check-front.png" || c["sample_back"] != "https://cdn.example.com/check-back.png" {
		t.Errorf("Check phải trả 2 ảnh mẫu (mặt trước, mặt sau): %v", c)
	}
	if z := vtMap(cfg["zelle"]); z["sample_front"] != "" || z["sample_back"] != "" {
		t.Errorf("Zelle không có ảnh check mẫu: %v", z)
	}
	e.saveManualSettings(t, map[string]any{"venmo_enabled": true})
	_, cfg = e.do("GET", "/api/v1/storefront/public/checkout-config?slug=test-shop", nil)
	if v := vtMap(cfg["venmo"]); v["sample_front"] != "" || v["sample_back"] != "" {
		t.Errorf("Venmo không có ảnh check mẫu: %v", v)
	}
	// Ảnh mẫu không an toàn -> từ chối; bỏ ảnh mẫu thì khách không còn thấy
	if code := save(map[string]any{"check_account": "Shop LLC", "check_sample_front_url": "javascript:alert(1)"}); code != 400 {
		t.Errorf("link ảnh mẫu javascript: phải 400, được %d", code)
	}
	e.saveManualSettings(t, map[string]any{"check_sample_back_url": ""})
	_, cfg = e.do("GET", "/api/v1/storefront/public/checkout-config?slug=test-shop", nil)
	if c := vtMap(cfg["check"]); c["sample_front"] != "https://cdn.example.com/check-front.png" || c["sample_back"] != "" {
		t.Errorf("bỏ ảnh mẫu mặt sau: %v", c)
	}
	e.saveManualSettings(t, nil) // trả lại cấu hình đầy đủ
	// Chỉ Zelle có số điện thoại / Gmail: Venmo và Check gửi kèm cũng bị bỏ
	e.saveManualSettings(t, map[string]any{"venmo_contact": "x@y.com", "check_contact": "x@y.com"})
	_, cfg = e.do("GET", "/api/v1/storefront/public/checkout-config?slug=test-shop", nil)
	if vtMap(cfg["venmo"])["contact"] != "" || vtMap(cfg["check"])["contact"] != "" {
		t.Errorf("Venmo / Check không có ô số điện thoại / Gmail: %v %v", cfg["venmo"], cfg["check"])
	}
	// Mở lại cài đặt: chủ shop thấy lại đủ các ô đã nhập
	_, got := e.do("GET", e.base()+"/payment-settings", nil)
	if s := vtMap(got["settings"]); s["zelle_account"] != "Shop LLC" || s["zelle_contact"] != "pay@shop.example" || s["venmo_account"] != "@shop-llc" || s["check_account"] != "Shop LLC" {
		t.Errorf("cài đặt đọc lại sai: %v", s)
	}
	// Cấu hình cũ (đã lưu trước khi có ô số điện thoại / Gmail) vẫn chạy cho tới khi chủ shop lưu lại
	e.db.Exec("UPDATE shop_payment_settings SET zelle_contact = '', zelle_account = 'pay@old.example (Old LLC)'")
	_, cfg = e.do("GET", "/api/v1/storefront/public/checkout-config?slug=test-shop", nil)
	if cfg["zelle"] == nil {
		t.Errorf("Zelle cấu hình cũ không được biến mất")
	}
	e.saveManualSettings(t, nil) // trả lại cấu hình đầy đủ
	if cfg["check"] == nil || cfg["cod"] != true {
		t.Errorf("Check phải hiện, COD vẫn bật: %v", cfg)
	}
	// Tắt Venmo
	e.saveManualSettings(t, map[string]any{"venmo_enabled": false})
	_, cfg = e.do("GET", "/api/v1/storefront/public/checkout-config?slug=test-shop", nil)
	if cfg["venmo"] != nil {
		t.Errorf("đã tắt Venmo nhưng vẫn hiện: %v", cfg["venmo"])
	}
}

func TestManualPayOrderRequiresNameAndProof(t *testing.T) {
	e, pid := newManualPayEnv(t)
	e.saveManualSettings(t, map[string]any{"venmo_enabled": false}) // Venmo tắt
	proof := e.uploadProof(t, "proof")
	front, back := e.uploadProof(t, "front"), e.uploadProof(t, "back")

	bad := func(name string, extra map[string]any) {
		t.Helper()
		w, out := e.manualOrder(pid, extra)
		if w.Code != 400 {
			t.Errorf("%s: phải 400, được %d %v", name, w.Code, out)
		}
	}
	bad("thiếu tên Zelle", map[string]any{"proof_refs": []string{proof}})
	bad("tên Zelle chỉ có khoảng trắng", map[string]any{"payer_name": "   ", "proof_refs": []string{proof}})
	bad("thiếu ảnh Zelle", map[string]any{"payer_name": "John Smith"})
	bad("mã ảnh giả", map[string]any{"payer_name": "John Smith", "proof_refs": []string{"khong-ton-tai"}})
	bad("Zelle dùng ảnh mặt trước của check", map[string]any{"payer_name": "John Smith", "proof_refs": []string{front}})
	bad("Check thiếu tên", map[string]any{"payment_method": "check", "proof_refs": []string{front, back}})
	bad("Check chỉ có mặt trước", map[string]any{"payment_method": "check", "payer_name": "John Smith", "proof_refs": []string{front}})
	bad("Check chỉ có mặt sau", map[string]any{"payment_method": "check", "payer_name": "John Smith", "proof_refs": []string{back}})
	bad("Check dùng ảnh Zelle", map[string]any{"payment_method": "check", "payer_name": "John Smith", "proof_refs": []string{proof, proof}})
	bad("Venmo chưa bật", map[string]any{"payment_method": "venmo", "payer_name": "John", "proof_refs": []string{proof}})
	// Số điện thoại kiểu Mỹ chỉ được nhận cho Zelle / Venmo / Check, COD vẫn dùng số Việt Nam
	bad("COD với số điện thoại Mỹ", map[string]any{"payment_method": "cod"})
	bad("điện thoại rác", map[string]any{"phone": "abc", "payer_name": "John Smith", "proof_refs": []string{proof}})

	// Mọi lần thất bại không được tạo đơn hay trừ kho
	var n int64
	e.db.Raw("SELECT count(*) FROM shop_orders").Scan(&n)
	if n != 0 || e.productStock(pid) != 5 {
		t.Fatalf("đơn lỗi vẫn tạo đơn / trừ kho: %d đơn, kho %d", n, e.productStock(pid))
	}
	// Ảnh chưa bị "đốt" bởi các lần thất bại: dùng lại được
	w, out := e.manualOrder(pid, map[string]any{"payer_name": "  John Smith  ", "proof_refs": []string{proof}})
	if w.Code != 201 {
		t.Fatalf("Zelle hợp lệ: %d %v", w.Code, out)
	}
	if out["payment_method"] != "zelle" {
		t.Errorf("phương thức: %v", out["payment_method"])
	}
	if got := e.productStock(pid); got != 3 {
		t.Errorf("khách đã chuyển tiền: phải giữ hàng ngay, kho còn %d (muốn 3)", got)
	}

	// Chủ shop thấy: tên, tài khoản đã hiện cho khách, số USD, ảnh; trạng thái chờ xác nhận
	_, list := e.do("GET", e.base()+"/orders", nil)
	o := vtMap(vtList(list["orders"])[0])
	if o["payer_name"] != "John Smith" || o["pay_to"] != "Shop LLC · pay@shop.example" || o["payment_status"] != "pending" || o["status"] != "new" {
		t.Errorf("đơn Zelle sai: %v", o)
	}
	if o["phone"] != "+14155551234" {
		t.Errorf("số điện thoại Mỹ phải chuẩn hoá, được %v", o["phone"])
	}
	if o["currency"] != "USD" || vtNum(o["foreign_minor"]) != 2000 {
		t.Errorf("số tiền USD phải là 20,00: %v %v", o["currency"], o["foreign_minor"])
	}
	proofs := vtList(o["proofs"])
	if len(proofs) != 1 || vtMap(proofs[0])["side"] != "proof" {
		t.Fatalf("ảnh minh chứng của đơn: %v", o["proofs"])
	}

	// Ảnh đã gắn vào đơn thì không dùng lại cho đơn khác
	bad("dùng lại ảnh đã gắn đơn", map[string]any{"payer_name": "John Smith", "proof_refs": []string{proof}})

	// Check hợp lệ: đủ 2 mặt
	w, out = e.manualOrder(pid, map[string]any{"payment_method": "check", "payer_name": "John Smith", "proof_refs": []string{front, back}})
	if w.Code != 201 {
		t.Fatalf("Check hợp lệ: %d %v", w.Code, out)
	}
	_, list = e.do("GET", e.base()+"/orders", nil)
	var chk map[string]any
	for _, x := range vtList(list["orders"]) {
		if vtMap(x)["payment_method"] == "check" {
			chk = vtMap(x)
		}
	}
	if chk == nil || len(vtList(chk["proofs"])) != 2 || chk["pay_to"] != "Shop LLC" {
		t.Fatalf("đơn Check sai: %v", chk)
	}
	if e.pendingProofs() != 0 {
		t.Errorf("còn %d ảnh chưa gắn đơn", e.pendingProofs())
	}

	// Trang đơn của khách có tên đã nhập, không lộ dữ liệu nội bộ
	_, got := e.do("GET", "/api/v1/storefront/public/orders/"+out["code"].(string)+"?t="+out["token"].(string), nil)
	po := vtMap(got["order"])
	if po["payer_name"] != "John Smith" || po["payment_method"] != "check" || po["payment_status"] != "pending" {
		t.Errorf("trang đơn của khách: %v", po)
	}
	if _, leaked := po["pay_to"]; leaked {
		t.Errorf("không được trả pay_to cho trang công khai")
	}
}

func TestManualPayProofUpload(t *testing.T) {
	e, _ := newManualPayEnv(t)
	url := "/api/v1/storefront/public/payment-proofs"
	up := func(data []byte, extra map[string]string) (int, map[string]any) {
		w, out := e.upload(url, "file", "x.png", data, extra)
		return w.Code, out
	}

	if code, _ := up(tinyPNG, map[string]string{"slug": "khong-co", "side": "proof"}); code != 404 {
		t.Errorf("shop không tồn tại phải 404, được %d", code)
	}
	if code, _ := up(tinyPNG, map[string]string{"slug": "test-shop", "side": "selfie"}); code != 400 {
		t.Errorf("side lạ phải 400, được %d", code)
	}
	if code, _ := up([]byte("<svg onload=alert(1)></svg>"), map[string]string{"slug": "test-shop", "side": "proof"}); code != 400 {
		t.Errorf("không phải ảnh phải 400, được %d", code)
	}
	if code, _ := up(append(append([]byte{}, tinyPNG...), make([]byte, 2<<20)...), map[string]string{"slug": "test-shop", "side": "proof"}); code != 400 {
		t.Errorf("ảnh quá 2MB phải 400, được %d", code)
	}
	if e.pendingProofs() != 0 {
		t.Fatalf("upload lỗi vẫn lưu %d ảnh", e.pendingProofs())
	}

	code, out := up(tinyPNG, map[string]string{"slug": "test-shop", "side": "proof"})
	if code != 201 || out["ref"] == nil || len(out["ref"].(string)) < 32 {
		t.Fatalf("upload hợp lệ: %d %v", code, out)
	}
	first := out["ref"].(string)
	if _, leaked := out["id"]; leaked {
		t.Errorf("không trả id số cho khách")
	}

	// Thay ảnh: ảnh cũ chưa gắn đơn bị xoá
	if code, out = up(tinyPNG, map[string]string{"slug": "test-shop", "side": "proof", "replace": first}); code != 201 {
		t.Fatalf("thay ảnh: %d", code)
	}
	if e.pendingProofs() != 1 {
		t.Errorf("sau khi thay ảnh phải còn 1 ảnh chờ, được %d", e.pendingProofs())
	}

	// Ảnh mồ côi quá hạn bị dọn ở lần tải lên kế tiếp
	e.db.Exec("UPDATE order_payment_proofs SET created_at = ?", time.Now().Add(-7*time.Hour))
	if code, _ = up(tinyPNG, map[string]string{"slug": "test-shop", "side": "proof"}); code != 201 {
		t.Fatalf("upload sau khi hết hạn: %d", code)
	}
	if e.pendingProofs() != 1 {
		t.Errorf("ảnh mồ côi quá hạn phải bị xoá, còn %d ảnh chờ", e.pendingProofs())
	}

	// Giới hạn số ảnh chưa gắn đơn của mỗi website (chống làm đầy database)
	for i := 0; i < maxPendingProofs; i++ {
		e.db.Exec("INSERT INTO order_payment_proofs (storefront_id, ref, side, content_type, size, data, created_at) VALUES (?, ?, 'proof', 'image/png', 1, ?, now())", e.sf.ID, fmt.Sprintf("fill-%d", i), tinyPNG)
	}
	if code, _ = up(tinyPNG, map[string]string{"slug": "test-shop", "side": "proof"}); code != 429 {
		t.Errorf("quá nhiều ảnh chờ phải 429, được %d", code)
	}

	// Giới hạn theo IP
	proofLimiter.Lock()
	proofLimiter.hits = map[string][]time.Time{}
	proofLimiter.Unlock()
	e.db.Exec("DELETE FROM order_payment_proofs")
	limited := false
	for i := 0; i < 14; i++ {
		if code, _ = up(tinyPNG, map[string]string{"slug": "test-shop", "side": "proof"}); code == 429 {
			limited = true
		}
	}
	if !limited {
		t.Errorf("tải ảnh liên tục phải bị giới hạn theo IP")
	}
}

func TestManualPayOwnerReviewsAndConfirms(t *testing.T) {
	e, pid := newManualPayEnv(t)
	e.saveManualSettings(t, nil)
	front, back := e.uploadProof(t, "front"), e.uploadProof(t, "back")
	w, out := e.manualOrder(pid, map[string]any{"payment_method": "check", "payer_name": "John Smith", "proof_refs": []string{front, back}})
	if w.Code != 201 {
		t.Fatalf("đặt hàng: %d %v", w.Code, out)
	}
	_, list := e.do("GET", e.base()+"/orders", nil)
	o := vtMap(vtList(list["orders"])[0])
	oid := fmt.Sprint(vtNum(o["id"]))
	pf := vtMap(vtList(o["proofs"])[0])
	pfid := fmt.Sprint(vtNum(pf["id"]))

	// Chủ shop xem được ảnh gốc, ở dạng riêng tư (không cache, không nhúng script)
	get := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, bytes.NewReader(nil))
		rec := httptest.NewRecorder()
		e.r.ServeHTTP(rec, req)
		return rec
	}
	rec := get(e.base() + "/orders/" + oid + "/proofs/" + pfid)
	if rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), tinyPNG) || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("xem ảnh minh chứng: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("ảnh riêng tư phải no-store + nosniff: %q", cc)
	}
	// Chủ shop khác, đơn khác, ảnh không tồn tại -> 404
	if rec := get("/other/sites/" + fmt.Sprint(e.sf.ID) + "/orders/" + oid + "/proofs/" + pfid); rec.Code == 200 {
		t.Errorf("chủ shop khác không được xem ảnh (được %d)", rec.Code)
	}
	if rec := get(e.base() + "/orders/" + oid + "/proofs/99999"); rec.Code != 404 {
		t.Errorf("ảnh không tồn tại phải 404, được %d", rec.Code)
	}
	if rec := get(e.base() + "/orders/99999/proofs/" + pfid); rec.Code != 404 {
		t.Errorf("ảnh không thuộc đơn phải 404, được %d", rec.Code)
	}
	// Public không có cách nào lấy ảnh
	if rec := get("/api/v1/storefront/media/" + pfid); rec.Code == 200 {
		t.Errorf("ảnh minh chứng không được lộ qua thư viện ảnh công khai")
	}

	// Xác nhận đã nhận tiền
	w, out = e.do("PATCH", e.base()+"/orders/"+oid, map[string]any{"payment_status": "paid"})
	if w.Code != 200 {
		t.Fatalf("xác nhận: %d %v", w.Code, out)
	}
	ord := vtMap(out["order"])
	if ord["payment_status"] != "paid" || ord["paid_at"] == nil || len(vtList(ord["proofs"])) != 2 {
		t.Errorf("sau khi xác nhận: %v", ord)
	}
	if e.productStock(pid) != 3 {
		t.Errorf("xác nhận tiền không được trừ kho lần nữa: %d", e.productStock(pid))
	}

	// Huỷ đơn: hoàn kho; mở lại: trừ lại (đơn Zelle / Venmo / Check giữ hàng như COD)
	e.do("PATCH", e.base()+"/orders/"+oid, map[string]any{"status": "cancelled"})
	if e.productStock(pid) != 5 {
		t.Errorf("huỷ đơn phải hoàn kho: %d", e.productStock(pid))
	}
	e.do("PATCH", e.base()+"/orders/"+oid, map[string]any{"status": "confirmed"})
	if e.productStock(pid) != 3 {
		t.Errorf("mở lại đơn phải trừ kho lại: %d", e.productStock(pid))
	}
}
