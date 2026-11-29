package handlers

import (
	"fmt"
	"net/http"
	"testing"

	"fb-multipage-crm/internal/middleware"
	"fb-multipage-crm/internal/models"
)

// newCRMEnv: môi trường phân quyền thật + các route thẻ / chia khách của hộp thư
func newCRMEnv(t *testing.T) *tenEnv {
	e := newTenEnv(t)
	migrateInboxCRM(e.db)
	e.db.Exec("TRUNCATE inbox_tags, conversation_tags, inbox_settings RESTART IDENTITY")
	inboxSettingsCache.Lock()
	inboxSettingsCache.m = map[int64]cachedInboxSettings{}
	inboxSettingsCache.Unlock()
	h := &InboxHandler{DB: e.db, Cfg: e.cfg, HTTPClient: &http.Client{}}
	g := e.r.Group("/api/v1/inbox", middleware.JWTAuth(e.cfg.JWTSecret), middleware.Tenancy(e.db, true), middleware.RequireFeature(models.FeatureInbox))
	g.GET("/meta", h.InboxMeta)
	g.POST("/tags", h.CreateTag)
	g.PUT("/tags/:id", h.UpdateTag)
	g.DELETE("/tags/:id", h.DeleteTag)
	g.PUT("/conversations/:id/tags", h.SetConversationTags)
	g.PUT("/conversations/:id/assign", h.AssignConversation)
	g.PUT("/settings", h.SaveInboxSettings)
	return e
}

func (e *tenEnv) addStaff(ownerTok, name, email string, features []string) (int64, string) {
	e.t.Helper()
	code, out := e.call(ownerTok, "POST", "/api/v1/team", map[string]any{"full_name": name, "email": email, "password": "matkhau1", "features": features})
	if code != 201 {
		e.t.Fatalf("tạo nhân viên %s: %d %v", email, code, out)
	}
	middleware.InvalidateAllUsers()
	_, tok := e.login(email, "matkhau1")
	return int64(out["staff"].(map[string]any)["id"].(float64)), tok
}

func idsOf(list any, key string) []int {
	out := []int{}
	arr, _ := list.([]any)
	for _, v := range arr {
		out = append(out, int(v.(map[string]any)[key].(float64)))
	}
	return out
}

func (e *tenEnv) listConvs(tok string) map[uint]map[string]any {
	e.t.Helper()
	code, out := e.call(tok, "GET", "/api/v1/inbox/conversations", nil)
	if code != 200 {
		e.t.Fatalf("list: %d %v", code, out)
	}
	m := map[uint]map[string]any{}
	for _, v := range out["conversations"].([]any) {
		c := v.(map[string]any)
		m[uint(c["id"].(float64))] = c
	}
	return m
}

func TestInboxTagsLifecycleAndIsolation(t *testing.T) {
	e := newCRMEnv(t)
	aID, aTok := e.register("Chủ A", "a@crm.vn")
	bID, bTok := e.register("Chủ B", "b@crm.vn")
	_, sTok := e.addStaff(aTok, "NV1", "s1@crm.vn", []string{"inbox"})
	c1 := e.addConversation(aID, "PA", "u1")
	c2 := e.addConversation(aID, "PA", "u2")
	cB := e.addConversation(bID, "PB", "ub")

	code, out := e.call(aTok, "GET", "/api/v1/inbox/meta", nil)
	if code != 200 || len(out["tags"].([]any)) != 0 || len(out["assignees"].([]any)) != 2 || out["me"].(map[string]any)["is_owner"] != true {
		t.Fatalf("meta ban đầu: %d %v", code, out)
	}

	// Tạo thẻ: tên trống / trùng (không phân biệt hoa thường) / màu lạ
	if code, _ = e.call(aTok, "POST", "/api/v1/inbox/tags", map[string]any{"name": "  ", "color": "red"}); code != 400 {
		t.Errorf("tên trống: %d", code)
	}
	code, out = e.call(aTok, "POST", "/api/v1/inbox/tags", map[string]any{"name": "VIP", "color": "red"})
	if code != 201 {
		t.Fatalf("tạo thẻ: %d %v", code, out)
	}
	vip := uint(out["tag"].(map[string]any)["id"].(float64))
	if code, _ = e.call(aTok, "POST", "/api/v1/inbox/tags", map[string]any{"name": "vip", "color": "blue"}); code != 409 {
		t.Errorf("trùng tên: %d", code)
	}
	code, out = e.call(sTok, "POST", "/api/v1/inbox/tags", map[string]any{"name": "<b>Hỏi giá</b>", "color": "không-có-màu này"})
	if code != 201 || out["tag"].(map[string]any)["name"] != "Hỏi giá" || out["tag"].(map[string]any)["color"] != "slate" {
		t.Fatalf("nhân viên tạo thẻ (tên được làm sạch, màu lạ → slate): %d %v", code, out)
	}
	askID := uint(out["tag"].(map[string]any)["id"].(float64))
	// Thẻ của khách hàng khác trùng tên vẫn tạo được (mỗi khách hàng một danh sách riêng)
	if code, _ = e.call(bTok, "POST", "/api/v1/inbox/tags", map[string]any{"name": "VIP"}); code != 201 {
		t.Errorf("khách hàng B tạo thẻ VIP: %d", code)
	}

	// Đổi tên / xoá chỉ chủ tài khoản
	if code, out = e.call(sTok, "PUT", fmt.Sprintf("/api/v1/inbox/tags/%d", vip), map[string]any{"name": "VIP 2"}); code != 403 || out["code"] != "owner_only" {
		t.Errorf("nhân viên đổi tên thẻ: %d %v", code, out)
	}
	if code, _ = e.call(sTok, "DELETE", fmt.Sprintf("/api/v1/inbox/tags/%d", vip), nil); code != 403 {
		t.Errorf("nhân viên xoá thẻ: %d", code)
	}
	if code, _ = e.call(aTok, "PUT", fmt.Sprintf("/api/v1/inbox/tags/%d", askID), map[string]any{"name": "VIP", "color": "red"}); code != 409 {
		t.Errorf("đổi tên thành tên đã có: %d", code)
	}
	if code, out = e.call(aTok, "PUT", fmt.Sprintf("/api/v1/inbox/tags/%d", vip), map[string]any{"name": "Khách VIP", "color": "violet"}); code != 200 || out["tag"].(map[string]any)["name"] != "Khách VIP" {
		t.Errorf("đổi tên: %d %v", code, out)
	}

	// Gắn thẻ cho khách
	path := func(id uint) string { return fmt.Sprintf("/api/v1/inbox/conversations/%d/tags", id) }
	if code, out = e.call(sTok, "PUT", path(c1), map[string]any{"tag_ids": []uint{vip, askID}}); code != 200 {
		t.Fatalf("gắn thẻ: %d %v", code, out)
	}
	if code, _ = e.call(aTok, "PUT", path(c2), map[string]any{"tag_ids": []uint{askID, askID}}); code != 200 { // trùng id được gộp
		t.Errorf("gắn thẻ trùng: %d", code)
	}
	convs := e.listConvs(aTok)
	if fmt.Sprint(convs[c1]["tag_ids"]) != fmt.Sprint([]any{float64(vip), float64(askID)}) || fmt.Sprint(convs[c2]["tag_ids"]) != fmt.Sprint([]any{float64(askID)}) {
		t.Errorf("tag_ids trong danh sách: %v %v", convs[c1]["tag_ids"], convs[c2]["tag_ids"])
	}
	code, out = e.call(aTok, "GET", "/api/v1/inbox/meta", nil)
	counts := map[string]float64{}
	for _, tg := range out["tags"].([]any) {
		m := tg.(map[string]any)
		counts[m["name"].(string)] = m["count"].(float64)
	}
	if counts["Khách VIP"] != 1 || counts["Hỏi giá"] != 2 {
		t.Errorf("số khách mỗi thẻ: %v", counts)
	}

	// Thẻ của người khác / khách của người khác / quá nhiều thẻ
	var bTag InboxTag
	e.db.Where("workspace_id = ?", bID).First(&bTag)
	if code, _ = e.call(aTok, "PUT", path(c1), map[string]any{"tag_ids": []uint{bTag.ID}}); code != 400 {
		t.Errorf("dùng thẻ của khách hàng khác: %d", code)
	}
	if code, _ = e.call(bTok, "PUT", path(c1), map[string]any{"tag_ids": []uint{bTag.ID}}); code != 404 {
		t.Errorf("gắn thẻ vào khách của khách hàng khác: %d", code)
	}
	if code, _ = e.call(aTok, "PUT", path(cB), map[string]any{"tag_ids": []uint{vip}}); code != 404 {
		t.Errorf("A gắn thẻ vào khách của B: %d", code)
	}
	many := []uint{}
	for i := 0; i < maxTagsPerCustomer+1; i++ {
		many = append(many, uint(i+1))
	}
	if code, _ = e.call(aTok, "PUT", path(c1), map[string]any{"tag_ids": many}); code != 400 {
		t.Errorf("quá 12 thẻ: %d", code)
	}
	if _, out = e.call(bTok, "GET", "/api/v1/inbox/meta", nil); len(out["tags"].([]any)) != 1 {
		t.Errorf("B chỉ thấy thẻ của mình: %v", out["tags"])
	}

	// Xoá thẻ gỡ luôn khỏi mọi khách; đặt tập rỗng gỡ hết
	if code, _ = e.call(aTok, "DELETE", fmt.Sprintf("/api/v1/inbox/tags/%d", askID), nil); code != 200 {
		t.Fatalf("xoá thẻ: %d", code)
	}
	convs = e.listConvs(aTok)
	if fmt.Sprint(convs[c1]["tag_ids"]) != fmt.Sprint([]any{float64(vip)}) || len(convs[c2]["tag_ids"].([]any)) != 0 {
		t.Errorf("sau khi xoá thẻ: %v %v", convs[c1]["tag_ids"], convs[c2]["tag_ids"])
	}
	if code, _ = e.call(aTok, "PUT", path(c1), map[string]any{"tag_ids": []uint{}}); code != 200 {
		t.Errorf("gỡ hết thẻ: %d", code)
	}
	if convs = e.listConvs(aTok); len(convs[c1]["tag_ids"].([]any)) != 0 {
		t.Errorf("còn thẻ: %v", convs[c1]["tag_ids"])
	}
}

func TestInboxAssignStaffScopeAndAutoAssign(t *testing.T) {
	e := newCRMEnv(t)
	aID, aTok := e.register("Chủ A", "a@crm.vn")
	bID, bTok := e.register("Chủ B", "b@crm.vn")
	s1, s1Tok := e.addStaff(aTok, "An", "s1@crm.vn", []string{"inbox"})
	s2, s2Tok := e.addStaff(aTok, "Bình", "s2@crm.vn", []string{"inbox", "posts"})
	s3, _ := e.addStaff(aTok, "Chi", "s3@crm.vn", []string{"posts"}) // không có Hộp thư
	c1 := e.addConversation(aID, "PA", "u1")
	c2 := e.addConversation(aID, "PA", "u2")
	c3 := e.addConversation(aID, "PA", "u3")
	_ = e.addConversation(bID, "PB", "ub")
	assign := func(tok string, conv uint, uid any) (int, map[string]any) {
		return e.call(tok, "PUT", fmt.Sprintf("/api/v1/inbox/conversations/%d/assign", conv), map[string]any{"user_id": uid})
	}

	// Người nhận hợp lệ: chủ + nhân viên có Hộp thư (không có nhân viên không được cấp Hộp thư)
	_, meta := e.call(aTok, "GET", "/api/v1/inbox/meta", nil)
	if got := idsOf(meta["assignees"], "id"); fmt.Sprint(got) != fmt.Sprint([]int{int(aID), int(s1), int(s2)}) {
		t.Fatalf("danh sách người nhận: %v", got)
	}
	if code, _ := assign(aTok, c1, s3); code != 400 {
		t.Errorf("giao cho nhân viên không có Hộp thư: %d", code)
	}
	if code, _ := assign(aTok, c1, bID); code != 400 {
		t.Errorf("giao cho người của khách hàng khác: %d", code)
	}
	if code, _ := assign(aTok, c1, 99999); code != 400 {
		t.Errorf("giao cho id không có: %d", code)
	}
	if code, out := assign(aTok, c1, s1); code != 200 || out["assigned_user_id"] != float64(s1) {
		t.Fatalf("giao khách: %d %v", code, out)
	}
	if convs := e.listConvs(aTok); convs[c1]["assigned_user_id"] != float64(s1) || convs[c2]["assigned_user_id"] != nil {
		t.Errorf("assigned_user_id: %v %v", convs[c1]["assigned_user_id"], convs[c2]["assigned_user_id"])
	}
	_, meta = e.call(aTok, "GET", "/api/v1/inbox/meta", nil)
	open := map[int]float64{}
	for _, a := range meta["assignees"].([]any) {
		m := a.(map[string]any)
		open[int(m["id"].(float64))] = m["open_count"].(float64)
	}
	if open[int(s1)] != 1 || open[int(s2)] != 0 {
		t.Errorf("số khách đang giữ: %v", open)
	}
	// Khách đã chốt không tính là đang giữ
	e.db.Exec("UPDATE conversations SET lead_status = 'closed' WHERE id = ?", c1)
	if _, meta = e.call(aTok, "GET", "/api/v1/inbox/meta", nil); meta["assignees"].([]any)[1].(map[string]any)["open_count"] != float64(0) {
		t.Errorf("khách đã chốt vẫn tính: %v", meta["assignees"])
	}
	e.db.Exec("UPDATE conversations SET lead_status = 'new' WHERE id = ?", c1)
	if code, _ := assign(bTok, c1, bID); code != 404 {
		t.Errorf("khách hàng khác giao khách của A: %d", code)
	}

	// Mặc định nhân viên thấy tất cả; cài đặt chỉ chủ được sửa
	if convs := e.listConvs(s2Tok); len(convs) != 3 {
		t.Errorf("mặc định nhân viên thấy mọi khách: %d", len(convs))
	}
	if code, out := e.call(s1Tok, "PUT", "/api/v1/inbox/settings", map[string]any{"staff_only_assigned": true}); code != 403 || out["code"] != "owner_only" {
		t.Errorf("nhân viên sửa cài đặt: %d %v", code, out)
	}
	if code, out := e.call(aTok, "PUT", "/api/v1/inbox/settings", map[string]any{"staff_only_assigned": true, "auto_hide_keywords": "  Spam \n spam\n\nlink xấu "}); code != 200 || out["settings"].(map[string]any)["auto_hide_keywords"] != "Spam\nlink xấu" {
		t.Fatalf("bật chỉ thấy khách được giao: %d %v", code, out)
	}

	// Nhân viên bị giới hạn: chỉ thấy khách của mình ở danh sách, tin nhắn, CRM, thẻ, giao khách
	if convs := e.listConvs(s1Tok); len(convs) != 1 || convs[c1] == nil {
		t.Errorf("s1 chỉ thấy c1: %v", convs)
	}
	if convs := e.listConvs(s2Tok); len(convs) != 0 {
		t.Errorf("s2 chưa có khách nào: %d", len(convs))
	}
	if convs := e.listConvs(aTok); len(convs) != 3 {
		t.Errorf("chủ vẫn thấy tất cả: %d", len(convs))
	}
	if code, _ := e.call(s1Tok, "GET", fmt.Sprintf("/api/v1/inbox/conversations/%d/messages", c1), nil); code != 200 {
		t.Errorf("s1 đọc khách của mình: %d", code)
	}
	for name, call := range map[string]func() int{
		"đọc tin nhắn": func() int {
			c, _ := e.call(s1Tok, "GET", fmt.Sprintf("/api/v1/inbox/conversations/%d/messages", c2), nil)
			return c
		},
		"gửi tin": func() int {
			c, _ := e.call(s1Tok, "POST", fmt.Sprintf("/api/v1/inbox/conversations/%d/messages", c2), map[string]any{"content": "hi"})
			return c
		},
		"sửa CRM": func() int {
			c, _ := e.call(s1Tok, "PUT", fmt.Sprintf("/api/v1/inbox/conversations/%d/crm", c2), map[string]any{"lead_status": "closed"})
			return c
		},
		"gắn thẻ": func() int {
			c, _ := e.call(s1Tok, "PUT", fmt.Sprintf("/api/v1/inbox/conversations/%d/tags", c2), map[string]any{"tag_ids": []uint{}})
			return c
		},
		"tự nhận khách chưa giao": func() int { c, _ := assign(s1Tok, c2, s1); return c },
	} {
		if got := call(); got != 404 {
			t.Errorf("s1 %s khách của người khác: %d, muốn 404", name, got)
		}
	}
	if code, out := assign(s1Tok, c1, nil); code != 403 || out["code"] != "staff_restricted" {
		t.Errorf("nhân viên bị giới hạn bỏ giao khách: %d %v", code, out)
	}
	// Chuyển khách cho đồng nghiệp: người cũ không còn thấy
	if code, _ := assign(s1Tok, c1, s2); code != 200 {
		t.Fatalf("chuyển khách: %d", code)
	}
	if convs := e.listConvs(s1Tok); len(convs) != 0 {
		t.Errorf("s1 không còn thấy khách đã chuyển: %d", len(convs))
	}
	if convs := e.listConvs(s2Tok); len(convs) != 1 {
		t.Errorf("s2 nhận được khách: %d", len(convs))
	}
	// Chủ bỏ giao
	if code, out := assign(aTok, c1, nil); code != 200 || out["assigned_user_id"] != nil {
		t.Errorf("chủ bỏ giao: %d %v", code, out)
	}
	// Tắt giới hạn thì có hiệu lực ngay (đệm cài đặt bị xoá)
	e.call(aTok, "PUT", "/api/v1/inbox/settings", map[string]any{"staff_only_assigned": false})
	if convs := e.listConvs(s1Tok); len(convs) != 3 {
		t.Errorf("tắt giới hạn: %d", len(convs))
	}

	// ----- Tự động chia khách mới
	newConv := func(psid string) models.Conversation {
		cv := models.Conversation{WorkspaceID: uint(aID), PageID: "PA", PageName: "P", ThreadID: "t_" + psid, CustomerPSID: psid, CustomerName: psid}
		e.db.Create(&cv)
		autoAssignNew(e.db, &cv)
		var re models.Conversation
		e.db.First(&re, cv.ID)
		return re
	}
	if cv := newConv("off-1"); cv.AssignedUserID != nil {
		t.Errorf("tắt tự chia mà vẫn giao: %v", *cv.AssignedUserID)
	}
	// s2 đang giữ 0 (c1 đã bỏ giao), s1 giữ 0; c2, c3 chưa giao. Giao tay c2 cho s1 → s1 giữ 1
	assign(aTok, c2, s1)
	if code, out := e.call(aTok, "PUT", "/api/v1/inbox/settings", map[string]any{"auto_assign": true, "auto_assign_user_ids": []int64{s1, s2, s3, aID, 99999}}); code != 200 || fmt.Sprint(out["settings"].(map[string]any)["auto_assign_user_ids"]) != fmt.Sprint([]any{float64(s1), float64(s2)}) {
		t.Fatalf("bật tự chia (chỉ giữ nhân viên hợp lệ): %d %v", code, out)
	}
	got := map[int64]int{}
	for i := 0; i < 5; i++ {
		cv := newConv(fmt.Sprintf("auto-%d", i))
		if cv.AssignedUserID == nil {
			t.Fatalf("khách mới chưa được giao: %d", i)
		}
		got[int64(*cv.AssignedUserID)]++
	}
	if got[s1]+got[s2] != 5 || got[s1] != 2 || got[s2] != 3 { // s1 đã giữ 1, s2 giữ 0 → cân bằng: 3 + 3 = ... (s1 2 mới, s2 3 mới)
		t.Errorf("chia đều theo số khách đang giữ: %v", got)
	}
	// Giới hạn trong một nhóm nhân viên
	e.call(aTok, "PUT", "/api/v1/inbox/settings", map[string]any{"auto_assign": true, "auto_assign_user_ids": []int64{s2}})
	for i := 0; i < 3; i++ {
		if cv := newConv(fmt.Sprintf("only-s2-%d", i)); cv.AssignedUserID == nil || int64(*cv.AssignedUserID) != s2 {
			t.Errorf("phải giao cho s2: %v", cv.AssignedUserID)
		}
	}
	// Khách đã có người nhận thì không bị giao lại
	cv := models.Conversation{WorkspaceID: uint(aID), PageID: "PA", ThreadID: "t_pre", CustomerPSID: "pre", CustomerName: "pre"}
	s1u := uint(s1)
	cv.AssignedUserID = &s1u
	e.db.Create(&cv)
	autoAssignNew(e.db, &cv)
	var re models.Conversation
	e.db.First(&re, cv.ID)
	if re.AssignedUserID == nil || int64(*re.AssignedUserID) != s1 {
		t.Errorf("giao lại khách đã có người nhận: %v", re.AssignedUserID)
	}
	// Không còn nhân viên phù hợp (chỉ định s3 không có Hộp thư) → để trống
	e.call(aTok, "PUT", "/api/v1/inbox/settings", map[string]any{"auto_assign": true, "auto_assign_user_ids": []int64{s3}})
	// (s3 bị lọc khỏi danh sách hợp lệ nên danh sách rỗng = tất cả nhân viên đủ điều kiện)
	if cv := newConv("fallback"); cv.AssignedUserID == nil {
		t.Errorf("danh sách rỗng nghĩa là mọi nhân viên đủ điều kiện")
	}
	_ = c3
}
