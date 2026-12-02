package handlers

// Test tích hợp: mã giảm giá + hai section bán hàng (đếm ngược, popup).
//   TEST_DATABASE_URL=postgres://fbcrm:fbcrm_secret_password@localhost:5432/fbcrm_manualpay_test?sslmode=disable \
//   go test ./internal/handlers -run 'Discount|SalesBlocks' -count=1 -p 1 -v

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"fb-multipage-crm/internal/models"

	"github.com/gin-gonic/gin"
)

const discPrice = 100000 // giá 1 sản phẩm; phí ship 30.000đ, miễn phí từ 500.000đ

func newDiscountEnv(t *testing.T) (*productEnv, uint) {
	t.Helper()
	e := newProductEnv(t)
	discountLimiter.Lock()
	discountLimiter.hits = map[string][]time.Time{}
	discountLimiter.Unlock()

	as := func(uid uint, fn gin.HandlerFunc) gin.HandlerFunc {
		return func(c *gin.Context) { c.Set("user_id", uid); fn(c) }
	}
	e.r.GET("/api/v1/storefront/public/discount", e.h.PublicCheckDiscount)
	e.r.GET("/api/v1/storefront/sites/:id/discounts", as(7, e.h.ListDiscounts))
	e.r.POST("/api/v1/storefront/sites/:id/discounts", as(7, e.h.CreateDiscount))
	e.r.PUT("/api/v1/storefront/sites/:id/discounts/:did", as(7, e.h.UpdateDiscount))
	e.r.DELETE("/api/v1/storefront/sites/:id/discounts/:did", as(7, e.h.DeleteDiscount))
	e.r.PUT("/other/sites/:id/discounts/:did", as(8, e.h.UpdateDiscount))
	e.r.DELETE("/other/sites/:id/discounts/:did", as(8, e.h.DeleteDiscount))

	if err := e.db.Create(&ShopPaymentSettings{StorefrontID: e.sf.ID, CODEnabled: true, ShippingFee: 30000, FreeShipFrom: 500000}).Error; err != nil {
		t.Fatal(err)
	}
	w, out := e.do("POST", e.base()+"/products", map[string]any{"name": "Áo thun", "price": discPrice, "stock": 50})
	if w.Code != 201 {
		t.Fatalf("tạo sản phẩm: %d %s", w.Code, w.Body.String())
	}
	return e, uint(vtNum(vtMap(out["product"])["id"]))
}

// doRaw: gọi API chỉ lấy mã trạng thái (an toàn khi gọi từ nhiều goroutine cùng lúc)
func (e *productEnv) doRaw(method, path string, body []byte) (int, []byte) {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	e.r.ServeHTTP(w, req)
	return w.Code, w.Body.Bytes()
}

func (e *productEnv) newDiscount(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	w, out := e.do("POST", e.base()+"/discounts", body)
	if w.Code != 201 {
		t.Fatalf("tạo mã %v: %d %s", body, w.Code, w.Body.String())
	}
	return vtMap(out["discount"])
}

func (e *productEnv) discOrder(pid uint, qty int, code string) (int, map[string]any) {
	orderLimiter.Lock()
	orderLimiter.hits = map[string][]time.Time{}
	orderLimiter.Unlock()
	body := map[string]any{
		"slug": "test-shop", "items": []map[string]any{{"product_id": pid, "qty": qty}}, "customer_name": "Khách Thử",
		"phone": "0912345678", "address": "1 Lê Lợi", "payment_method": "cod",
	}
	if code != "" {
		body["discount_code"] = code
	}
	w, out := e.do("POST", "/api/v1/storefront/public/orders", body)
	return w.Code, out
}

func (e *productEnv) orderCount() int64 {
	var n int64
	e.db.Raw("SELECT count(*) FROM shop_orders").Scan(&n)
	return n
}

func (e *productEnv) usedCount(code string) int {
	var n int
	e.db.Raw("SELECT used_count FROM shop_discounts WHERE code = ?", code).Scan(&n)
	return n
}

func (e *productEnv) lastOrder(t *testing.T) map[string]any {
	t.Helper()
	_, list := e.do("GET", e.base()+"/orders", nil)
	l := vtList(list["orders"])
	if len(l) == 0 {
		t.Fatal("chưa có đơn nào")
	}
	return vtMap(l[0])
}

func TestDiscountCRUDAndValidation(t *testing.T) {
	e, _ := newDiscountEnv(t)

	d := e.newDiscount(t, map[string]any{"code": " save10 ", "kind": "percent", "value": 10, "note": "Khách quen"})
	if d["code"] != "SAVE10" || vtNum(d["value"]) != 10 || vtNum(d["used_count"]) != 0 {
		t.Errorf("mã tạo ra sai (phải chuẩn hoá thành chữ HOA): %v", d)
	}
	id := fmt.Sprint(vtNum(d["id"]))

	bad := func(name string, body map[string]any, want int) {
		t.Helper()
		if w, _ := e.do("POST", e.base()+"/discounts", body); w.Code != want {
			t.Errorf("%s: phải %d, được %d", name, want, w.Code)
		}
	}
	bad("trùng mã (không phân biệt hoa thường)", map[string]any{"code": "Save10", "kind": "fixed", "value": 5000}, 409)
	bad("mã quá ngắn", map[string]any{"code": "ab", "kind": "fixed", "value": 5000}, 400)
	bad("mã có khoảng trắng", map[string]any{"code": "BAD CODE", "kind": "fixed", "value": 5000}, 400)
	bad("mã có dấu tiếng Việt", map[string]any{"code": "GIẢMGIÁ", "kind": "fixed", "value": 5000}, 400)
	bad("loại lạ", map[string]any{"code": "WHAT", "kind": "bogo", "value": 5}, 400)
	bad("phần trăm 0", map[string]any{"code": "ZERO", "kind": "percent", "value": 0}, 400)
	bad("phần trăm 101", map[string]any{"code": "OVER", "kind": "percent", "value": 101}, 400)
	bad("số tiền 0", map[string]any{"code": "NOMONEY", "kind": "fixed", "value": 0}, 400)
	bad("đơn tối thiểu âm", map[string]any{"code": "NEGMIN", "kind": "fixed", "value": 5000, "min_subtotal": -1}, 400)
	bad("hết hạn trước khi bắt đầu", map[string]any{"code": "BACKWARD", "kind": "fixed", "value": 5000, "starts_at": "2030-01-02T00:00:00Z", "ends_at": "2030-01-01T00:00:00Z"}, 400)
	bad("thời gian sai định dạng", map[string]any{"code": "BADTIME", "kind": "fixed", "value": 5000, "ends_at": "ngay mai"}, 400)
	fs := e.newDiscount(t, map[string]any{"code": "FREESHIP", "kind": "freeship", "value": 777})
	if vtNum(fs["value"]) != 0 {
		t.Errorf("mã miễn phí ship không có giá trị: %v", fs["value"])
	}

	// Sửa: đổi giá trị / tạm dừng, giữ nguyên chữ mã + số lượt đã dùng
	e.db.Exec("UPDATE shop_discounts SET used_count = 4 WHERE code = 'SAVE10'")
	w, out := e.do("PUT", e.base()+"/discounts/"+id, map[string]any{"code": "HACKED", "kind": "percent", "value": 25, "paused": true, "max_uses": 50, "min_subtotal": 100000, "note": ""})
	if w.Code != 200 {
		t.Fatalf("sửa mã: %d %s", w.Code, w.Body.String())
	}
	u := vtMap(out["discount"])
	if u["code"] != "SAVE10" || vtNum(u["value"]) != 25 || u["paused"] != true || vtNum(u["used_count"]) != 4 || u["note"] != "" {
		t.Errorf("sau khi sửa: %v", u)
	}
	// Bỏ tạm dừng + xoá điều kiện (giá trị rỗng / false phải được ghi, không bị GORM bỏ qua)
	e.do("PUT", e.base()+"/discounts/"+id, map[string]any{"kind": "percent", "value": 25, "paused": false, "max_uses": 0, "min_subtotal": 0})
	var row ShopDiscount
	e.db.First(&row, id)
	if row.Paused || row.MaxUses != 0 || row.MinSubtotal != 0 {
		t.Errorf("giá trị 0 / false phải được lưu: %+v", row)
	}

	// Chủ shop khác không sửa / xoá được; danh sách chỉ có mã của mình
	if w, _ := e.do("PUT", "/other/sites/"+fmt.Sprint(e.sf.ID)+"/discounts/"+id, map[string]any{"kind": "percent", "value": 1}); w.Code == 200 {
		t.Errorf("chủ shop khác không được sửa mã (được %d)", w.Code)
	}
	if w, _ := e.do("DELETE", "/other/sites/"+fmt.Sprint(e.sf.ID)+"/discounts/"+id, nil); w.Code == 200 {
		t.Errorf("chủ shop khác không được xoá mã (được %d)", w.Code)
	}
	_, list := e.do("GET", e.base()+"/discounts", nil)
	if len(vtList(list["discounts"])) != 2 {
		t.Errorf("danh sách có %d mã, muốn 2", len(vtList(list["discounts"])))
	}
	if w, _ := e.do("DELETE", e.base()+"/discounts/"+id, nil); w.Code != 200 {
		t.Errorf("xoá mã: %d", w.Code)
	}
	if w, _ := e.do("DELETE", e.base()+"/discounts/"+id, nil); w.Code != 404 {
		t.Errorf("xoá lần hai phải 404, được %d", w.Code)
	}
}

func TestDiscountOrderMath(t *testing.T) {
	e, pid := newDiscountEnv(t)
	e.newDiscount(t, map[string]any{"code": "SAVE10", "kind": "percent", "value": 10})
	e.newDiscount(t, map[string]any{"code": "MINUS50", "kind": "fixed", "value": 50000})
	e.newDiscount(t, map[string]any{"code": "HUGE", "kind": "fixed", "value": 999999})
	e.newDiscount(t, map[string]any{"code": "FREESHIP", "kind": "freeship"})
	e.newDiscount(t, map[string]any{"code": "BIGORDER", "kind": "percent", "value": 20, "min_subtotal": 300000})
	e.newDiscount(t, map[string]any{"code": "OFF100", "kind": "percent", "value": 100})

	check := func(name, code string, qty int, wantTotal, wantDisc int64) {
		t.Helper()
		status, out := e.discOrder(pid, qty, code)
		if status != 201 {
			t.Fatalf("%s: %d %v", name, status, out)
		}
		o := e.lastOrder(t)
		if int64(vtNum(o["total"])) != wantTotal || int64(vtNum(o["discount_amount"])) != wantDisc {
			t.Errorf("%s: tổng %v giảm %v, muốn %d / %d", name, o["total"], o["discount_amount"], wantTotal, wantDisc)
		}
		if int64(vtNum(out["total"])) != wantTotal {
			t.Errorf("%s: API trả tổng %v, muốn %d", name, out["total"], wantTotal)
		}
	}
	// 2 cái = 200.000 + ship 30.000
	check("giảm 10% (gõ chữ thường)", "save10", 2, 210000, 20000)
	check("giảm 50.000", "MINUS50", 2, 180000, 50000)
	check("giảm số tiền lớn hơn tạm tính: chỉ giảm tối đa bằng tạm tính, vẫn trả ship", "HUGE", 2, 30000, 200000)
	check("miễn phí ship", "FREESHIP", 2, 200000, 30000)
	o := e.lastOrder(t)
	if int64(vtNum(o["shipping_fee"])) != 30000 || o["discount_code"] != "FREESHIP" {
		t.Errorf("miễn phí ship: phí ship vẫn ghi 30.000đ và giảm đúng bằng phí ship: %v", o)
	}
	check("đơn đủ mức tối thiểu (400.000đ, giảm 20%)", "BIGORDER", 4, 400000+30000-80000, 80000)
	// 6 cái = 600.000 ≥ 500.000: đã miễn phí ship
	check("giảm 100% đơn miễn phí ship: tổng 0đ (COD được phép)", "OFF100", 6, 0, 600000)
	check("không dùng mã", "", 2, 230000, 0)

	if e.usedCount("SAVE10") != 1 || e.usedCount("OFF100") != 1 {
		t.Errorf("mỗi đơn dùng mã phải trừ 1 lượt: SAVE10=%d OFF100=%d", e.usedCount("SAVE10"), e.usedCount("OFF100"))
	}

	// Những lần bị từ chối: không tạo đơn, không trừ kho, không trừ lượt
	before := e.orderCount()
	stockBefore := e.productStock(pid)
	rej := func(name, code string, qty int, wantReason string) {
		t.Helper()
		status, out := e.discOrder(pid, qty, code)
		if status != 400 || out["discount_error"] != wantReason {
			t.Errorf("%s: phải 400 / %s, được %d %v", name, wantReason, status, out)
		}
	}
	rej("mã không tồn tại", "NOPE", 2, "not_found")
	rej("chưa đủ đơn tối thiểu (200.000 < 300.000)", "BIGORDER", 2, "min_subtotal")
	rej("miễn phí ship khi đơn đã được miễn phí", "FREESHIP", 6, "no_shipping")
	e.db.Exec("UPDATE shop_discounts SET paused = true WHERE code = 'MINUS50'")
	rej("mã tạm dừng", "MINUS50", 2, "paused")
	e.db.Exec("UPDATE shop_discounts SET paused = false, starts_at = ? WHERE code = 'MINUS50'", time.Now().Add(48*time.Hour))
	rej("chưa đến ngày bắt đầu", "MINUS50", 2, "not_started")
	e.db.Exec("UPDATE shop_discounts SET starts_at = NULL, ends_at = ? WHERE code = 'MINUS50'", time.Now().Add(-time.Hour))
	rej("đã hết hạn", "MINUS50", 2, "expired")
	if e.orderCount() != before || e.productStock(pid) != stockBefore {
		t.Errorf("đơn bị từ chối vẫn tạo đơn / trừ kho: %d đơn (trước %d), kho %d (trước %d)", e.orderCount(), before, e.productStock(pid), stockBefore)
	}
	if e.usedCount("MINUS50") != 1 {
		t.Errorf("lượt dùng bị đổi khi từ chối: %d", e.usedCount("MINUS50"))
	}
}

func TestDiscountUsageLimitAndConcurrency(t *testing.T) {
	e, pid := newDiscountEnv(t)
	e.newDiscount(t, map[string]any{"code": "ONLY2", "kind": "fixed", "value": 10000, "max_uses": 2})
	for i := 0; i < 2; i++ {
		if status, out := e.discOrder(pid, 1, "ONLY2"); status != 201 {
			t.Fatalf("lượt %d: %d %v", i+1, status, out)
		}
	}
	status, out := e.discOrder(pid, 1, "ONLY2")
	if status != 400 || out["discount_error"] != "used_up" {
		t.Errorf("hết lượt phải 400 used_up, được %d %v", status, out)
	}
	if e.usedCount("ONLY2") != 2 {
		t.Errorf("used_count = %d, muốn 2", e.usedCount("ONLY2"))
	}

	// Nhiều đơn cùng lúc dùng một mã còn đúng 1 lượt: chỉ một đơn thành công
	e.newDiscount(t, map[string]any{"code": "LASTONE", "kind": "fixed", "value": 10000, "max_uses": 1})
	e.db.Exec("TRUNCATE shop_orders RESTART IDENTITY")
	orderLimiter.Lock()
	orderLimiter.hits = map[string][]time.Time{}
	orderLimiter.Unlock()
	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount, rejected := 0, 0
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			body, _ := json.Marshal(map[string]any{
				"slug": "test-shop", "items": []map[string]any{{"product_id": pid, "qty": 1}}, "customer_name": "Khách",
				"phone": "0912345678", "address": "1 Lê Lợi", "payment_method": "cod", "discount_code": "LASTONE",
			})
			w, _ := e.doRaw("POST", "/api/v1/storefront/public/orders", body)
			mu.Lock()
			defer mu.Unlock()
			if w == 201 {
				okCount++
			} else if w == 400 || w == 409 {
				rejected++
			}
		}()
	}
	wg.Wait()
	if okCount != 1 || rejected != 5 {
		t.Errorf("6 đơn cùng lúc, mã còn 1 lượt: thành công %d, bị từ chối %d (muốn 1 / 5)", okCount, rejected)
	}
	if e.usedCount("LASTONE") != 1 || e.orderCount() != 1 {
		t.Errorf("used_count = %d, số đơn = %d (muốn 1 / 1)", e.usedCount("LASTONE"), e.orderCount())
	}
}

func TestDiscountCancelAndReopenReleaseUse(t *testing.T) {
	e, pid := newDiscountEnv(t)
	e.newDiscount(t, map[string]any{"code": "LIMITED", "kind": "fixed", "value": 10000, "max_uses": 1})
	if status, out := e.discOrder(pid, 1, "LIMITED"); status != 201 {
		t.Fatalf("đặt hàng: %d %v", status, out)
	}
	oid := fmt.Sprint(vtNum(e.lastOrder(t)["id"]))
	patch := func(status string) {
		t.Helper()
		if w, _ := e.do("PATCH", e.base()+"/orders/"+oid, map[string]any{"status": status}); w.Code != 200 {
			t.Fatalf("đổi trạng thái %s: %d", status, w.Code)
		}
	}
	if e.usedCount("LIMITED") != 1 {
		t.Fatalf("sau khi đặt: used_count = %d", e.usedCount("LIMITED"))
	}
	patch("cancelled")
	if e.usedCount("LIMITED") != 0 {
		t.Errorf("huỷ đơn phải hoàn lượt: used_count = %d", e.usedCount("LIMITED"))
	}
	patch("cancelled") // huỷ lại khi đã huỷ: không hoàn thêm lần nữa
	if e.usedCount("LIMITED") != 0 {
		t.Errorf("không được hoàn lượt hai lần: %d", e.usedCount("LIMITED"))
	}
	// Mã đã được trả lượt nên khách khác dùng được
	if status, out := e.discOrder(pid, 1, "LIMITED"); status != 201 {
		t.Errorf("sau khi hoàn lượt, mã dùng lại được: %d %v", status, out)
	}
	patch("confirmed") // mở lại đơn cũ: trừ lại lượt (dù mã đã hết lượt, đơn này vốn đã hưởng mã)
	if e.usedCount("LIMITED") != 2 {
		t.Errorf("mở lại đơn đã huỷ phải trừ lại lượt: used_count = %d (muốn 2)", e.usedCount("LIMITED"))
	}
	patch("cancelled")
	if e.usedCount("LIMITED") != 1 {
		t.Errorf("huỷ lần nữa: used_count = %d (muốn 1)", e.usedCount("LIMITED"))
	}
}

func TestDiscountPublicPreview(t *testing.T) {
	e, _ := newDiscountEnv(t)
	e.newDiscount(t, map[string]any{"code": "SAVE10", "kind": "percent", "value": 10, "min_subtotal": 100000})
	get := func(q string) (int, map[string]any) {
		w, out := e.do("GET", "/api/v1/storefront/public/discount?slug=test-shop&"+q, nil)
		return w.Code, out
	}
	if code, out := get("code=save10&subtotal=200000&shipping=30000"); code != 200 || out["valid"] != true || vtNum(out["discount"]) != 20000 || out["code"] != "SAVE10" {
		t.Errorf("xem trước hợp lệ: %d %v", code, out)
	}
	if _, out := get("code=SAVE10&subtotal=50000&shipping=30000"); out["valid"] != false || out["reason"] != "min_subtotal" || vtNum(out["min_subtotal"]) != 100000 {
		t.Errorf("chưa đủ tối thiểu: %v", out)
	}
	if _, out := get("code=NOPE&subtotal=200000"); out["valid"] != false || out["reason"] != "not_found" {
		t.Errorf("mã không có: %v", out)
	}
	if _, out := get("code=&subtotal=200000"); out["valid"] != false {
		t.Errorf("mã rỗng: %v", out)
	}
	if w, _ := e.do("GET", "/api/v1/storefront/public/discount?slug=khong-co&code=SAVE10&subtotal=1", nil); w.Code != 404 {
		t.Errorf("shop không có phải 404, được %d", w.Code)
	}
	// Mã của website khác không dùng được ở website này
	sf2 := models.Storefront{UserID: 9, Slug: "other-shop", SiteTitle: "Shop khác", IsPublished: true}
	e.db.Create(&sf2)
	e.db.Create(&ShopDiscount{StorefrontID: sf2.ID, Code: "ONLYOTHER", Kind: "fixed", Value: 1000})
	if _, out := get("code=ONLYOTHER&subtotal=200000"); out["valid"] != false || out["reason"] != "not_found" {
		t.Errorf("mã của shop khác phải 'không tồn tại': %v", out)
	}
	if status, out := e.discOrder(e.mustProduct(t), 1, "ONLYOTHER"); status != 400 || out["discount_error"] != "not_found" {
		t.Errorf("đặt hàng bằng mã của shop khác: %d %v", status, out)
	}
	// Chống dò mã: quá nhiều lần thử từ một IP bị chặn
	limited := false
	for i := 0; i < 30; i++ {
		if code, _ := get(fmt.Sprintf("code=GUESS%d&subtotal=1", i)); code == 429 {
			limited = true
			break
		}
	}
	if !limited {
		t.Errorf("thử mã liên tục phải bị giới hạn (429)")
	}
}

func (e *productEnv) mustProduct(t *testing.T) uint {
	t.Helper()
	var id uint
	e.db.Raw("SELECT id FROM products WHERE storefront_id = ? LIMIT 1", e.sf.ID).Scan(&id)
	if id == 0 {
		t.Fatal("không có sản phẩm")
	}
	return id
}

func TestSalesBlocksSanitize(t *testing.T) {
	end := "2030-06-01T20:00:00+07:00"
	raw := `[
	  {"id":"cd1","type":"countdown","enabled":true,"data":{"heading":"` + strings.Repeat("x", 400) + `","end_at":"` + end + `","expired_mode":"explode","button_link":"javascript:alert(1)","show_days":"yes"}},
	  {"id":"cd2","type":"countdown","enabled":true,"data":{"end_at":"ngày mai","expired_mode":"hide"}},
	  {"id":"pp1","type":"popup","enabled":true,"data":{"code":" save10 ","trigger":"explode","delay_seconds":9999,"scroll_percent":-5,"show_again_days":"abc","collect_email":"true","image_url":"javascript:x"}},
	  {"id":"pp2","type":"popup","enabled":true,"data":{"code":"có dấu & lạ!","trigger":"exit","delay_seconds":12,"scroll_percent":55,"show_again_days":3,"collect_email":true}}
	]`
	out, err := sanitizeBlocksJSON(raw)
	if err != nil {
		t.Fatalf("hai loại section mới phải được nhận: %v", err)
	}
	var blocks []struct {
		ID   string
		Type string
		Data map[string]any
	}
	if err := json.Unmarshal([]byte(out), &blocks); err != nil || len(blocks) != 4 {
		t.Fatalf("kết quả: %v %s", err, out)
	}
	cd1, cd2, pp1, pp2 := blocks[0].Data, blocks[1].Data, blocks[2].Data, blocks[3].Data
	if cd1["end_at"] != "2030-06-01T13:00:00Z" {
		t.Errorf("end_at phải đổi về UTC: %v", cd1["end_at"])
	}
	if cd1["expired_mode"] != "message" {
		t.Errorf("expired_mode lạ phải về message: %v", cd1["expired_mode"])
	}
	if h, _ := cd1["heading"].(string); len([]rune(h)) != 160 {
		t.Errorf("tiêu đề phải cắt ở 160 ký tự, được %d", len([]rune(h)))
	}
	if cd1["button_link"] != "" {
		t.Errorf("link javascript: phải bị loại: %v", cd1["button_link"])
	}
	if _, has := cd1["show_days"]; has {
		t.Errorf("show_days không phải bool phải bị bỏ")
	}
	if cd2["end_at"] != "" || cd2["expired_mode"] != "hide" {
		t.Errorf("end_at sai định dạng phải xoá, expired_mode hide giữ nguyên: %v", cd2)
	}
	if pp1["code"] != "SAVE10" || pp1["trigger"] != "delay" || vtNum(pp1["delay_seconds"]) != 120 || vtNum(pp1["scroll_percent"]) != 10 || vtNum(pp1["show_again_days"]) != 7 {
		t.Errorf("popup 1 chưa làm sạch đúng: %v", pp1)
	}
	if _, has := pp1["collect_email"]; has {
		t.Errorf("collect_email không phải bool phải bị bỏ")
	}
	if pp1["image_url"] != "" {
		t.Errorf("ảnh javascript: phải bị loại: %v", pp1["image_url"])
	}
	if pp2["code"] != "" || pp2["trigger"] != "exit" || vtNum(pp2["delay_seconds"]) != 12 || vtNum(pp2["scroll_percent"]) != 55 || vtNum(pp2["show_again_days"]) != 3 || pp2["collect_email"] != true {
		t.Errorf("popup 2: mã lạ phải bị bỏ, giá trị hợp lệ giữ nguyên: %v", pp2)
	}
	if _, err := sanitizeBlocksJSON(`[{"id":"x","type":"bogus","enabled":true,"data":{}}]`); err == nil {
		t.Errorf("loại section lạ vẫn phải bị từ chối")
	}
}
