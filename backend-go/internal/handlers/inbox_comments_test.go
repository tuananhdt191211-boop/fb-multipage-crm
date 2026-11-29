package handlers

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"fb-multipage-crm/internal/middleware"
	"fb-multipage-crm/internal/models"
	"fb-multipage-crm/internal/security"
)

// fakeCommentGraph giả lập Graph API của Facebook cho phần bình luận; ghi lại mọi yêu cầu.
type fakeCommentGraph struct {
	mu   sync.Mutex
	reqs []commentGraphReq
	feed string // JSON trả về cho GET /{page}/feed
}

type commentGraphReq struct {
	Method, Path string
	Form         url.Values
}

func (g *fakeCommentGraph) handler(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	g.mu.Lock()
	g.reqs = append(g.reqs, commentGraphReq{r.Method, strings.TrimPrefix(r.URL.Path, "/"), r.Form})
	feed := g.feed
	g.mu.Unlock()
	path := strings.TrimPrefix(r.URL.Path, "/")
	w.Header().Set("Content-Type", "application/json")
	switch {
	case strings.Contains(path, "BAD"):
		_, _ = io.WriteString(w, `{"error":{"message":"(#200) Permission denied","code":200}}`)
	case r.Method == http.MethodGet && strings.HasSuffix(path, "/feed"):
		_, _ = io.WriteString(w, feed)
	case r.Method == http.MethodGet:
		_, _ = io.WriteString(w, `{"message":"Giày mới về, giảm 20%","permalink_url":"https://facebook.com/PG1/posts/1"}`)
	case r.Method == http.MethodPost && strings.HasSuffix(path, "/comments"):
		_, _ = io.WriteString(w, `{"id":"reply_new_1"}`)
	case r.Method == http.MethodPost && strings.HasSuffix(path, "/messages"):
		_, _ = io.WriteString(w, `{"recipient_id":"psid_77","message_id":"m_pr_1"}`)
	default:
		_, _ = io.WriteString(w, `{"success":true}`)
	}
}

func (g *fakeCommentGraph) find(method, suffix string) *commentGraphReq {
	g.mu.Lock()
	defer g.mu.Unlock()
	for i := len(g.reqs) - 1; i >= 0; i-- {
		if g.reqs[i].Method == method && strings.HasSuffix(g.reqs[i].Path, suffix) {
			return &g.reqs[i]
		}
	}
	return nil
}

func (g *fakeCommentGraph) count(method, suffix string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	for _, r := range g.reqs {
		if r.Method == method && strings.HasSuffix(r.Path, suffix) {
			n++
		}
	}
	return n
}

type commentEnv struct {
	*tenEnv
	g        *fakeCommentGraph
	h        *InboxHandler
	aID, bID int64
	aTok     string
	bTok     string
	page     models.FacebookPage
}

func newCommentEnv(t *testing.T) *commentEnv {
	e := newTenEnv(t)
	migrateInboxCRM(e.db)
	e.db.Exec("TRUNCATE inbox_tags, conversation_tags, inbox_settings, chat_translations, post_comments RESTART IDENTITY")
	inboxSettingsCache.Lock()
	inboxSettingsCache.m = map[int64]cachedInboxSettings{}
	inboxSettingsCache.Unlock()
	g := &fakeCommentGraph{}
	srv := httptest.NewServer(http.HandlerFunc(g.handler))
	old := fbGraphBase
	fbGraphBase = srv.URL
	t.Cleanup(func() { fbGraphBase = old; srv.Close() })

	h := &InboxHandler{DB: e.db, Cfg: e.cfg, HTTPClient: &http.Client{Timeout: 5 * time.Second}}
	grp := e.r.Group("/api/v1/inbox", middleware.JWTAuth(e.cfg.JWTSecret), middleware.Tenancy(e.db, true), middleware.RequireFeature(models.FeatureInbox))
	grp.GET("/comments", h.ListComments)
	grp.POST("/comments/sync", h.SyncComments)
	grp.PUT("/comments/:id", h.UpdateComment)
	grp.POST("/comments/:id/reply", h.ReplyComment)
	grp.POST("/comments/:id/hide", h.HideComment)
	grp.POST("/comments/:id/like", h.LikeComment)
	grp.POST("/comments/:id/private-reply", h.PrivateReplyComment)
	grp.DELETE("/comments/:id", h.DeleteComment)
	grp.PUT("/settings", h.SaveInboxSettings)

	ce := &commentEnv{tenEnv: e, g: g, h: h}
	ce.aID, ce.aTok = e.register("Chủ A", "a@cm.vn")
	ce.bID, ce.bTok = e.register("Chủ B", "b@cm.vn")
	enc, err := security.EncryptSecret("tok-PG1", e.cfg.JWTSecret)
	if err != nil {
		t.Fatal(err)
	}
	ce.page = models.FacebookPage{WorkspaceID: uint(ce.aID), PageID: "PG1", Name: "Shop A", EncryptedPageToken: enc, IsConnected: true}
	if err := e.db.Create(&ce.page).Error; err != nil {
		t.Fatal(err)
	}
	return ce
}

func (e *commentEnv) addComment(c PostComment) PostComment {
	if c.WorkspaceID == 0 {
		c.WorkspaceID = e.aID
	}
	if c.PageID == "" {
		c.PageID = "PG1"
	}
	if c.PostID == "" {
		c.PostID = "PG1_post1"
	}
	if c.Status == "" {
		c.Status = "new"
	}
	if c.CommentCreatedAt.IsZero() {
		c.CommentCreatedAt = time.Now()
	}
	if err := e.db.Create(&c).Error; err != nil {
		e.t.Fatal(err)
	}
	return c
}

func (e *commentEnv) listCommentsBy(tok, query string) (map[string]any, []map[string]any) {
	code, out := e.call(tok, "GET", "/api/v1/inbox/comments"+query, nil)
	if code != 200 {
		e.t.Fatalf("list comments: %d %v", code, out)
	}
	var rows []map[string]any
	for _, v := range out["comments"].([]any) {
		rows = append(rows, v.(map[string]any))
	}
	return out["counts"].(map[string]any), rows
}

func TestShouldAutoHide(t *testing.T) {
	all := InboxSettings{AutoHidePhone: true, AutoHideLinks: true, AutoHideKeywords: "Spam\nbán sỉ"}
	cases := []struct {
		msg    string
		hide   bool
		reason string
	}{
		{"cho mình xin giá, sđt 0912345678 nhé", true, "phone"},
		{"liên hệ 0912 345 678", true, "phone"},
		{"zalo: 091.234.5678", true, "phone"},
		{"gọi +84 912 345 678", true, "phone"},
		{"84912345678", true, "phone"},
		{"call +1 415 555 2671", true, "phone"},
		{"giá 1.500.000 ạ", false, ""},
		{"size 38 hay 39 vậy shop", false, ""},
		{"mình đặt 2 đôi, 450k mỗi đôi", false, ""},
		{"xem tại www.shopgiare.vn nè", true, "link"},
		{"https://bit.ly/abc", true, "link"},
		{"mua ở shopxyz.com rẻ hơn", true, "link"},
		{"BÁN SỈ giá tốt inbox", true, "keyword"},
		{"đây là SPAM", true, "keyword"},
		{"sản phẩm đẹp quá, cho mình xin màu đen", false, ""},
	}
	for _, c := range cases {
		got, why := shouldAutoHide(all, c.msg)
		if got != c.hide || why != c.reason {
			t.Errorf("%q: ẩn=%v (%s), muốn %v (%s)", c.msg, got, why, c.hide, c.reason)
		}
	}
	if hide, _ := shouldAutoHide(InboxSettings{}, "0912345678 www.a.com spam"); hide {
		t.Error("tắt hết luật thì không được ẩn")
	}
	if hide, _ := shouldAutoHide(InboxSettings{AutoHideLinks: true}, "0912345678"); hide {
		t.Error("chỉ bật luật liên kết thì không ẩn theo số điện thoại")
	}
}

func TestIngestFeedCommentLifecycleAndAutoHide(t *testing.T) {
	e := newCommentEnv(t)
	key := e.cfg.JWTSecret
	feed := func(v feedValue) *PostComment { return ingestFeedComment(e.db, e.h.HTTPClient, key, e.page, v) }
	mk := func(verb, id, parent, from, name, msg string) feedValue {
		v := feedValue{Item: "comment", Verb: verb, CommentID: id, PostID: "PG1_post1", ParentID: parent, Message: msg, CreatedTime: time.Now().Unix()}
		v.From.ID, v.From.Name = from, name
		return v
	}

	// Bình luận gốc của khách: parent_id == post_id → gốc; lấy luôn nội dung bài viết
	c1 := feed(mk("add", "c1", "PG1_post1", "u1", "Lan", "Giày này còn size 38 không shop?"))
	if c1 == nil || c1.Status != "new" || c1.ParentID != "" || c1.IsPage || c1.FromName != "Lan" {
		t.Fatalf("bình luận gốc: %+v", c1)
	}
	var row PostComment
	row = PostComment{} // First(&row) với id cũ sẽ thêm điều kiện id = ... nên phải làm mới
	e.db.Where("comment_id = ?", "c1").First(&row)
	if row.PostMessage != "Giày mới về, giảm 20%" || row.PostURL != "https://facebook.com/PG1/posts/1" || row.WorkspaceID != e.aID {
		t.Errorf("thông tin bài viết / không gian: %+v", row)
	}
	// Trùng sự kiện không tạo thêm dòng; "edited" cập nhật nội dung
	feed(mk("add", "c1", "PG1_post1", "u1", "Lan", "Giày này còn size 38 không shop?"))
	feed(mk("edited", "c1", "PG1_post1", "u1", "Lan", "Giày này còn size 38 và 39 không shop?"))
	var n int64
	e.db.Model(&PostComment{}).Where("comment_id = ?", "c1").Count(&n)
	row = PostComment{} // First(&row) với id cũ sẽ thêm điều kiện id = ... nên phải làm mới
	e.db.Where("comment_id = ?", "c1").First(&row)
	if n != 1 || row.Message != "Giày này còn size 38 và 39 không shop?" {
		t.Errorf("trùng / sửa: n=%d %q", n, row.Message)
	}
	// Trả lời của người khác dưới bình luận gốc không tạo việc mới
	r1 := feed(mk("add", "c1r1", "c1", "u2", "Hoa", "mình cũng hỏi"))
	if r1 == nil || r1.ParentID != "c1" || r1.Status != "done" {
		t.Errorf("trả lời của khách khác: %+v", r1)
	}
	// Fanpage trả lời ngay trên Facebook: bình luận gốc chuyển sang đã trả lời
	r2 := feed(mk("add", "c1r2", "c1", "PG1", "Shop A", "Dạ còn ạ"))
	row = PostComment{} // First(&row) với id cũ sẽ thêm điều kiện id = ... nên phải làm mới
	e.db.Where("comment_id = ?", "c1").First(&row)
	if r2 == nil || !r2.IsPage || r2.Status != "done" || row.Status != "replied" {
		t.Errorf("Fanpage trả lời: %+v, gốc=%s", r2, row.Status)
	}
	// Ẩn / hiện / xoá từ phía Facebook
	feed(mk("hide", "c1", "PG1_post1", "u1", "Lan", ""))
	row = PostComment{} // First(&row) với id cũ sẽ thêm điều kiện id = ... nên phải làm mới
	e.db.Where("comment_id = ?", "c1").First(&row)
	if !row.IsHidden {
		t.Error("verb hide")
	}
	feed(mk("unhide", "c1", "PG1_post1", "u1", "Lan", ""))
	row = PostComment{} // First(&row) với id cũ sẽ thêm điều kiện id = ... nên phải làm mới
	e.db.Where("comment_id = ?", "c1").First(&row)
	if row.IsHidden {
		t.Error("verb unhide")
	}
	feed(mk("remove", "c1r1", "c1", "u2", "Hoa", ""))
	row = PostComment{} // First(&row) với id cũ sẽ thêm điều kiện id = ... nên phải làm mới
	e.db.Where("comment_id = ?", "c1r1").First(&row)
	if !row.IsDeleted {
		t.Error("verb remove")
	}
	// Sự kiện không phải bình luận / thiếu id bị bỏ qua
	if feed(feedValue{Item: "status", Verb: "add", CommentID: "x", PostID: "p"}) != nil || feed(feedValue{Item: "comment", Verb: "add", PostID: "p"}) != nil {
		t.Error("phải bỏ qua sự kiện không phải bình luận")
	}

	// Luật tự ẩn
	e.db.Save(&InboxSettings{WorkspaceID: e.aID, AutoHidePhone: true, AutoHideKeywords: "spam"})
	invalidateInboxSettings(e.aID)
	before := e.g.count("POST", "phone1")
	p1 := feed(mk("add", "phone1", "PG1_post1", "u3", "Minh", "tư vấn giúp mình qua 0912 345 678 nhé"))
	k1 := feed(mk("add", "spam1", "PG1_post1", "u4", "Bot", "SPAM spam"))
	ok1 := feed(mk("add", "fine1", "PG1_post1", "u5", "Nga", "đẹp quá, cho xin giá"))
	pg := feed(mk("add", "pagephone", "PG1_post1", "PG1", "Shop A", "gọi 0909 000 111 để đặt"))
	if !p1.IsHidden || !p1.AutoHidden || !k1.IsHidden || ok1.IsHidden || pg.IsHidden {
		t.Errorf("tự ẩn: phone=%v keyword=%v bình thường=%v fanpage=%v", p1.IsHidden, k1.IsHidden, ok1.IsHidden, pg.IsHidden)
	}
	req := e.g.find("POST", "phone1")
	if req == nil || req.Form.Get("is_hidden") != "true" || req.Form.Get("access_token") != "tok-PG1" || e.g.count("POST", "phone1") != before+1 {
		t.Errorf("phải gọi Graph để ẩn bằng token của Fanpage: %+v", req)
	}
	if e.g.count("POST", "fine1") != 0 || e.g.count("POST", "pagephone") != 0 {
		t.Error("không được ẩn bình luận bình thường hoặc của chính Fanpage")
	}
}

func TestCommentsListFilterAndIsolation(t *testing.T) {
	e := newCommentEnv(t)
	now := time.Now()
	root1 := e.addComment(PostComment{CommentID: "r1", FromName: "Lan", Message: "còn hàng không?", CommentCreatedAt: now.Add(-3 * time.Hour)})
	e.addComment(PostComment{CommentID: "r1a", ParentID: "r1", FromName: "Shop A", IsPage: true, Message: "Dạ còn ạ", Status: "done", CommentCreatedAt: now.Add(-2 * time.Hour)})
	e.addComment(PostComment{CommentID: "r2", FromName: "Hoa", Message: "ship Hà Nội mấy ngày?", PostMessage: "Giày mới về", CommentCreatedAt: now.Add(-1 * time.Hour)})
	e.addComment(PostComment{CommentID: "r3", FromName: "Minh", Message: "xong rồi", Status: "done", CommentCreatedAt: now.Add(-5 * time.Hour)})
	e.addComment(PostComment{CommentID: "r4", FromName: "Bot", Message: "spam", Status: "done", IsHidden: true, CommentCreatedAt: now.Add(-6 * time.Hour)})
	e.addComment(PostComment{CommentID: "gone", FromName: "X", Message: "đã xoá", IsDeleted: true})
	e.addComment(PostComment{CommentID: "rp2", PageID: "PG2", FromName: "Khác", Message: "page khác"})
	_ = root1

	counts, rows := e.listCommentsBy(e.aTok, "")
	ids := []string{}
	for _, r := range rows {
		ids = append(ids, r["comment_id"].(string))
	}
	if fmt.Sprint(ids) != "[rp2 r2 r1]" { // mới nhất trước
		// rp2 thuộc PG2 nhưng cùng không gian nên vẫn hiện; thứ tự theo thời gian giảm dần
		t.Errorf("danh sách mặc định: %v", ids)
	}
	if counts["new"] != 3.0 || counts["done"] != 2.0 || counts["hidden"] != 1.0 {
		t.Errorf("đếm theo trạng thái (không tính đã xoá / trả lời con): %v", counts)
	}
	// Bình luận gốc kèm các trả lời
	_, rows = e.listCommentsBy(e.aTok, "?status=all")
	for _, r := range rows {
		if r["comment_id"] == "r1" && len(r["replies"].([]any)) != 1 {
			t.Errorf("r1 phải có 1 trả lời: %v", r["replies"])
		}
		if r["replies"] == nil {
			t.Errorf("replies phải là [] chứ không phải null: %v", r["comment_id"])
		}
	}
	if len(rows) != 5 {
		t.Errorf("status=all: %d", len(rows))
	}
	if _, rows = e.listCommentsBy(e.aTok, "?status=hidden"); len(rows) != 1 || rows[0]["comment_id"] != "r4" {
		t.Errorf("hidden: %v", rows)
	}
	if _, rows = e.listCommentsBy(e.aTok, "?status=all&page_id=PG2"); len(rows) != 1 {
		t.Errorf("lọc theo Page: %d", len(rows))
	}
	if _, rows = e.listCommentsBy(e.aTok, "?status=all&q=h%C3%A0+n%E1%BB%99i"); len(rows) != 1 || rows[0]["comment_id"] != "r2" { // "hà nội"
		t.Errorf("tìm kiếm: %v", rows)
	}
	if _, rows = e.listCommentsBy(e.aTok, "?status=all&q=giày+mới"); len(rows) != 1 { // tìm trong nội dung bài viết
		t.Errorf("tìm theo bài viết: %d", len(rows))
	}
	// Khách hàng khác không thấy và không thao tác được
	if _, rows = e.listCommentsBy(e.bTok, "?status=all"); len(rows) != 0 {
		t.Errorf("B thấy bình luận của A: %d", len(rows))
	}
	for name, call := range map[string]func() int{
		"reply": func() int {
			c, _ := e.call(e.bTok, "POST", fmt.Sprintf("/api/v1/inbox/comments/%d/reply", root1.ID), map[string]any{"message": "x"})
			return c
		},
		"hide": func() int {
			c, _ := e.call(e.bTok, "POST", fmt.Sprintf("/api/v1/inbox/comments/%d/hide", root1.ID), map[string]any{"hidden": true})
			return c
		},
		"delete": func() int {
			c, _ := e.call(e.bTok, "DELETE", fmt.Sprintf("/api/v1/inbox/comments/%d", root1.ID), nil)
			return c
		},
		"update": func() int {
			c, _ := e.call(e.bTok, "PUT", fmt.Sprintf("/api/v1/inbox/comments/%d", root1.ID), map[string]any{"status": "done"})
			return c
		},
	} {
		if got := call(); got != 404 {
			t.Errorf("B %s bình luận của A: %d, muốn 404", name, got)
		}
	}
	if len(e.g.reqs) != 0 {
		t.Errorf("không được gọi Facebook khi bị từ chối: %v", e.g.reqs)
	}
}

func TestCommentActionsCallFacebook(t *testing.T) {
	e := newCommentEnv(t)
	root := e.addComment(PostComment{CommentID: "root1", FromID: "u1", FromName: "Lan", Message: "còn hàng không?", PostMessage: "Giày mới về", PostURL: "https://facebook.com/x"})
	kid := e.addComment(PostComment{CommentID: "kid1", ParentID: "root1", FromID: "u2", FromName: "Hoa", Message: "mình cũng hỏi", Status: "done"})
	path := func(id uint, action string) string { return fmt.Sprintf("/api/v1/inbox/comments/%d/%s", id, action) }

	// Trả lời công khai: luôn gắn dưới bình luận gốc, kể cả khi bấm trả lời một câu trả lời
	if code, out := e.call(e.aTok, "POST", path(root.ID, "reply"), map[string]any{"message": "   "}); code != 400 {
		t.Errorf("trả lời trống: %d %v", code, out)
	}
	code, out := e.call(e.aTok, "POST", path(kid.ID, "reply"), map[string]any{"message": "Dạ còn ạ, mời bạn nhắn tin cho shop"})
	if code != 200 {
		t.Fatalf("trả lời: %d %v", code, out)
	}
	if r := e.g.find("POST", "root1/comments"); r == nil || r.Form.Get("message") != "Dạ còn ạ, mời bạn nhắn tin cho shop" || r.Form.Get("access_token") != "tok-PG1" {
		t.Errorf("Graph reply: %+v", r)
	}
	var re, rt PostComment
	e.db.Where("comment_id = ?", "reply_new_1").First(&re)
	e.db.First(&rt, root.ID)
	if !re.IsPage || re.ParentID != "root1" || re.Status != "done" || re.FromName != "Shop A" || rt.Status != "replied" {
		t.Errorf("sau khi trả lời: reply=%+v gốc=%s", re, rt.Status)
	}

	// Ẩn rồi hiện lại
	if code, _ = e.call(e.aTok, "POST", path(root.ID, "hide"), map[string]any{"hidden": true}); code != 200 {
		t.Fatalf("ẩn: %d", code)
	}
	if r := e.g.find("POST", "root1"); r == nil || r.Form.Get("is_hidden") != "true" {
		t.Errorf("Graph hide: %+v", r)
	}
	e.db.First(&rt, root.ID)
	if !rt.IsHidden {
		t.Error("chưa đánh dấu ẩn")
	}
	e.call(e.aTok, "POST", path(root.ID, "hide"), map[string]any{"hidden": false})
	if r := e.g.find("POST", "root1"); r.Form.Get("is_hidden") != "false" {
		t.Errorf("Graph unhide: %+v", r)
	}
	e.db.First(&rt, root.ID)
	if rt.IsHidden || rt.AutoHidden {
		t.Error("chưa hiện lại")
	}

	// Thích
	if code, _ = e.call(e.aTok, "POST", path(root.ID, "like"), nil); code != 200 || e.g.find("POST", "root1/likes") == nil {
		t.Errorf("thích: %d", code)
	}

	// Nhắn riêng: mở hội thoại trong Hộp thư, lưu tin, gắn với bình luận; lần sau cùng người đó dùng lại hội thoại
	code, out = e.call(e.aTok, "POST", path(root.ID, "private-reply"), map[string]any{"message": "Chào Lan, shop báo giá nhé"})
	if code != 200 || out["conversation_id"] == nil || out["conversation_id"].(float64) == 0 {
		t.Fatalf("nhắn riêng: %d %v", code, out)
	}
	pr := e.g.find("POST", "PG1/messages")
	if pr == nil || !strings.Contains(pr.Form.Get("recipient"), `"comment_id":"root1"`) || !strings.Contains(pr.Form.Get("message"), "báo giá") {
		t.Errorf("Graph private reply: %+v", pr)
	}
	var conv models.Conversation
	e.db.Where("page_id = ? AND customer_ps_id = ?", "PG1", "psid_77").First(&conv)
	var msg models.Message
	e.db.Where("conversation_id = ?", conv.ID).First(&msg)
	e.db.First(&rt, root.ID)
	if conv.ID == 0 || conv.CustomerName != "Lan" || conv.WorkspaceID != uint(e.aID) || msg.SenderType != "page" || msg.FBMessageID != "m_pr_1" || rt.ConversationID == nil || *rt.ConversationID != conv.ID || rt.Status != "replied" {
		t.Errorf("hội thoại từ bình luận: conv=%+v msg=%+v comment=%+v", conv, msg, rt)
	}
	e.call(e.aTok, "POST", path(kid.ID, "private-reply"), map[string]any{"message": "Hoa ơi"})
	var nConv int64
	e.db.Model(&models.Conversation{}).Where("page_id = ? AND customer_ps_id = ?", "PG1", "psid_77").Count(&nConv)
	if nConv != 1 {
		t.Errorf("không được tạo trùng hội thoại: %d", nConv)
	}
	own := e.addComment(PostComment{CommentID: "own1", FromID: "PG1", IsPage: true, Message: "của shop", Status: "done"})
	if code, _ = e.call(e.aTok, "POST", path(own.ID, "private-reply"), map[string]any{"message": "x"}); code != 400 {
		t.Errorf("nhắn riêng cho bình luận của Fanpage: %d", code)
	}

	// Facebook từ chối: báo lỗi nguyên văn, không đổi dữ liệu
	bad := e.addComment(PostComment{CommentID: "BADroot", FromName: "Z", Message: "z"})
	if code, out = e.call(e.aTok, "POST", path(bad.ID, "hide"), map[string]any{"hidden": true}); code != 502 || !strings.Contains(fmt.Sprint(out["error"]), "Permission denied") {
		t.Errorf("Graph báo lỗi: %d %v", code, out)
	}
	var bc PostComment
	e.db.First(&bc, bad.ID)
	if bc.IsHidden {
		t.Error("không được đánh dấu ẩn khi Facebook từ chối")
	}
	if code, _ = e.call(e.aTok, "POST", path(bad.ID, "reply"), map[string]any{"message": "hi"}); code != 502 {
		t.Errorf("trả lời bị từ chối: %d", code)
	}

	// Đổi trạng thái, giao cho nhân viên
	staffID, _ := e.addStaff(e.aTok, "An", "s1@cm.vn", []string{"inbox"})
	if code, _ = e.call(e.aTok, "PUT", fmt.Sprintf("/api/v1/inbox/comments/%d", root.ID), map[string]any{"status": "weird"}); code != 400 {
		t.Errorf("trạng thái lạ: %d", code)
	}
	if code, _ = e.call(e.aTok, "PUT", fmt.Sprintf("/api/v1/inbox/comments/%d", root.ID), map[string]any{"assigned_user_id": e.bID}); code != 400 {
		t.Errorf("giao cho người của khách hàng khác: %d", code)
	}
	if code, out = e.call(e.aTok, "PUT", fmt.Sprintf("/api/v1/inbox/comments/%d", root.ID), map[string]any{"status": "done", "assigned_user_id": staffID}); code != 200 || out["comment"].(map[string]any)["assigned_user_id"] != float64(staffID) || out["comment"].(map[string]any)["status"] != "done" {
		t.Errorf("cập nhật: %d %v", code, out)
	}
	if code, out = e.call(e.aTok, "PUT", fmt.Sprintf("/api/v1/inbox/comments/%d", root.ID), map[string]any{"clear_assignee": true}); code != 200 || out["comment"].(map[string]any)["assigned_user_id"] != nil {
		t.Errorf("bỏ giao: %d %v", code, out)
	}

	// Xoá: gỡ cả các trả lời con
	if code, _ = e.call(e.aTok, "DELETE", fmt.Sprintf("/api/v1/inbox/comments/%d", root.ID), nil); code != 200 || e.g.find("DELETE", "root1") == nil {
		t.Errorf("xoá: %d", code)
	}
	var del int64
	e.db.Model(&PostComment{}).Where("is_deleted = ? AND (comment_id = ? OR parent_id = ?)", true, "root1", "root1").Count(&del)
	if del != 3 { // gốc + kid1 + reply_new_1
		t.Errorf("số bình luận bị gỡ: %d", del)
	}
	if code, _ = e.call(e.aTok, "POST", path(root.ID, "like"), nil); code != 404 {
		t.Errorf("thao tác trên bình luận đã xoá: %d", code)
	}
}

func TestSyncCommentsKeepsWorkflowState(t *testing.T) {
	e := newCommentEnv(t)
	ts := func(ago time.Duration) string { return time.Now().UTC().Add(-ago).Format("2006-01-02T15:04:05-0700") }
	e.g.feed = fmt.Sprintf(`{"data":[{"id":"PG1_post1","message":"Giày mới về","permalink_url":"https://facebook.com/PG1/posts/1","comments":{"data":[
	 {"id":"s_new","message":"còn hàng không?","created_time":%q,"from":{"id":"u1","name":"Lan"},"comments":{"data":[]}},
	 {"id":"s_replied","message":"ship bao lâu?","created_time":%q,"from":{"id":"u2","name":"Hoa"},"comments":{"data":[{"id":"s_replied_r","message":"Dạ 2 ngày ạ","created_time":%q,"from":{"id":"PG1","name":"Shop A"}}]}},
	 {"id":"s_old","message":"hỏi từ lâu","created_time":%q,"from":{"id":"u3","name":"Minh"},"comments":{"data":[]}}
	]}}]}`, ts(2*time.Hour), ts(3*time.Hour), ts(2*time.Hour), ts(40*24*time.Hour))

	code, out := e.call(e.aTok, "POST", "/api/v1/inbox/comments/sync", map[string]any{"page_id": "PG1"})
	if code != 200 || out["synced"] != 4.0 {
		t.Fatalf("đồng bộ: %d %v", code, out)
	}
	get := func(id string) PostComment {
		var c PostComment
		e.db.Where("comment_id = ?", id).First(&c)
		return c
	}
	if g := get("s_new"); g.Status != "new" || g.FromName != "Lan" || g.PostMessage != "Giày mới về" || g.PostURL == "" || g.ParentID != "" {
		t.Errorf("s_new: %+v", g)
	}
	if g := get("s_replied"); g.Status != "replied" {
		t.Errorf("đã có Fanpage trả lời thì là replied: %s", g.Status)
	}
	if g := get("s_replied_r"); g.ParentID != "s_replied" || !g.IsPage || g.Status != "done" {
		t.Errorf("trả lời con: %+v", g)
	}
	if g := get("s_old"); g.Status != "done" {
		t.Errorf("bình luận quá 14 ngày coi như đã xử lý: %s", g.Status)
	}
	if rq := e.g.find("GET", "PG1/feed"); rq == nil || rq.Form.Get("access_token") != "tok-PG1" || !strings.Contains(rq.Form.Get("fields"), "comments") {
		t.Errorf("yêu cầu feed: %+v", rq)
	}

	// Đồng bộ lại không được xoá trạng thái / người phụ trách nhân viên đã đặt, nhưng cập nhật nội dung + ẩn
	staffID, _ := e.addStaff(e.aTok, "An", "s1@cm.vn", []string{"inbox"})
	e.db.Model(&PostComment{}).Where("comment_id = ?", "s_new").Updates(map[string]any{"status": "done", "assigned_user_id": uint(staffID)})
	e.g.feed = strings.Replace(e.g.feed, "còn hàng không?", "còn hàng size 38 không?", 1)
	e.g.feed = strings.Replace(e.g.feed, `"id":"s_new",`, `"id":"s_new","is_hidden":true,`, 1)
	if code, _ = e.call(e.aTok, "POST", "/api/v1/inbox/comments/sync", map[string]any{}); code != 200 {
		t.Fatalf("đồng bộ lại: %d", code)
	}
	g := get("s_new")
	if g.Status != "done" || g.AssignedUserID == nil || int64(*g.AssignedUserID) != staffID || g.Message != "còn hàng size 38 không?" || !g.IsHidden {
		t.Errorf("giữ trạng thái, cập nhật nội dung: %+v", g)
	}
	var n int64
	e.db.Model(&PostComment{}).Count(&n)
	if n != 4 {
		t.Errorf("không được tạo trùng: %d", n)
	}

	// Facebook từ chối (thiếu quyền): báo rõ cách khắc phục
	e.db.Model(&models.FacebookPage{}).Where("page_id = ?", "PG1").Update("page_id", "BADPG")
	e.db.Model(&PostComment{}).Where("1 = 1").Update("page_id", "BADPG")
	code, out = e.call(e.aTok, "POST", "/api/v1/inbox/comments/sync", map[string]any{})
	if code != 502 || !strings.Contains(fmt.Sprint(out["error"]), "pages_read_engagement") {
		t.Errorf("thiếu quyền: %d %v", code, out)
	}
	if code, _ = e.call(e.bTok, "POST", "/api/v1/inbox/comments/sync", map[string]any{}); code != 404 {
		t.Errorf("khách hàng không có Fanpage: %d", code)
	}
}

func TestCommentsStaffOnlySeeAssigned(t *testing.T) {
	e := newCommentEnv(t)
	s1, s1Tok := e.addStaff(e.aTok, "An", "s1@cm.vn", []string{"inbox"})
	mine := e.addComment(PostComment{CommentID: "m1", Message: "của An", AssignedUserID: func() *uint { v := uint(s1); return &v }()})
	other := e.addComment(PostComment{CommentID: "o1", Message: "chưa giao"})

	if _, rows := e.listCommentsBy(s1Tok, "?status=all"); len(rows) != 2 {
		t.Errorf("mặc định nhân viên thấy tất cả: %d", len(rows))
	}
	if code, _ := e.call(e.aTok, "PUT", "/api/v1/inbox/settings", map[string]any{"staff_only_assigned": true}); code != 200 {
		t.Fatal("bật giới hạn")
	}
	counts, rows := e.listCommentsBy(s1Tok, "?status=all")
	if len(rows) != 1 || rows[0]["comment_id"] != "m1" || counts["new"] != 1.0 {
		t.Errorf("giới hạn: %v counts=%v", rows, counts)
	}
	if code, _ := e.call(s1Tok, "POST", fmt.Sprintf("/api/v1/inbox/comments/%d/like", other.ID), nil); code != 404 {
		t.Errorf("thao tác trên bình luận chưa giao: %d", code)
	}
	if code, _ := e.call(s1Tok, "POST", fmt.Sprintf("/api/v1/inbox/comments/%d/like", mine.ID), nil); code != 200 {
		t.Errorf("thao tác trên bình luận của mình: %d", code)
	}
	if code, _ := e.call(s1Tok, "PUT", fmt.Sprintf("/api/v1/inbox/comments/%d", mine.ID), map[string]any{"clear_assignee": true}); code != 403 {
		t.Errorf("nhân viên bị giới hạn bỏ giao: %d", code)
	}
	if _, rows = e.listCommentsBy(e.aTok, "?status=all"); len(rows) != 2 {
		t.Errorf("chủ vẫn thấy tất cả: %d", len(rows))
	}
	_ = json.Marshal
}
