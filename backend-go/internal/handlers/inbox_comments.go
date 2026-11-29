package handlers

// Quản lý bình luận trên bài viết của Fanpage (cùng Hộp thư).
//   GET    /inbox/comments                       danh sách bình luận gốc (kèm các trả lời) + số lượng theo trạng thái
//   POST   /inbox/comments/sync                  kéo bình luận gần đây từ Facebook (lưới an toàn khi webhook chưa bật)
//   PUT    /inbox/comments/:id                   đổi trạng thái (new | done) / giao cho nhân viên
//   POST   /inbox/comments/:id/reply             trả lời công khai dưới bình luận
//   POST   /inbox/comments/:id/hide              ẩn / hiện lại {hidden: bool}
//   POST   /inbox/comments/:id/like              thích bình luận
//   POST   /inbox/comments/:id/private-reply     nhắn riêng cho người bình luận (mở thành hội thoại trong Hộp thư)
//   DELETE /inbox/comments/:id                   xoá bình luận trên Facebook
//
// Thời gian thực: Meta Developers → Webhooks → Page → đăng ký trường "feed" (webhook_handler.go gọi ingestFeedComment).
// Quyền cần có của Page Access Token: pages_read_engagement, pages_manage_engagement (trả lời / ẩn / xoá), pages_messaging (nhắn riêng).
// Luật tự ẩn (Cài đặt → Bình luận): ẩn ngay bình luận có số điện thoại / liên kết / từ khoá để giữ gọn và bảo vệ thông tin khách;
// nhân viên vẫn thấy và xử lý trong công cụ này.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"fb-multipage-crm/internal/models"
	"fb-multipage-crm/internal/security"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// fbGraphBase: địa chỉ Graph API của Facebook. Biến để kiểm thử trỏ sang máy chủ giả (test Go đặt trực tiếp,
// còn khi chạy thử cả hệ thống thì đặt biến môi trường FB_GRAPH_BASE; bình thường KHÔNG đặt).
var fbGraphBase = func() string {
	if v := strings.TrimRight(strings.TrimSpace(os.Getenv("FB_GRAPH_BASE")), "/"); v != "" {
		return v
	}
	return "https://graph.facebook.com/v21.0"
}()

const (
	commentListLimit   = 200
	commentSyncPosts   = 10
	commentSyncOldDays = 14 // bình luận cũ hơn thế (khi kéo lần đầu) coi như đã xử lý, không dồn vào "Cần trả lời"
	commentMaxRunes    = 4000
)

// PostComment là một bình luận (hoặc trả lời) trên bài viết của Fanpage.
type PostComment struct {
	ID               uint      `gorm:"primaryKey" json:"id"`
	WorkspaceID      int64     `gorm:"not null;index" json:"-"`
	PageID           string    `gorm:"size:100;not null;index:idx_post_comments_page_time,priority:1" json:"page_id"`
	PostID           string    `gorm:"size:120;not null;index" json:"post_id"`
	CommentID        string    `gorm:"size:150;not null;uniqueIndex" json:"comment_id"`
	ParentID         string    `gorm:"size:150;index" json:"parent_id"` // "" = bình luận gốc
	FromID           string    `gorm:"size:100" json:"from_id"`
	FromName         string    `gorm:"size:200" json:"from_name"`
	Message          string    `gorm:"type:text" json:"message"`
	AttachmentURL    string    `gorm:"type:text" json:"attachment_url"`
	IsPage           bool      `json:"is_page"` // do chính Fanpage viết
	IsHidden         bool      `json:"is_hidden"`
	AutoHidden       bool      `json:"auto_hidden"` // bị luật tự ẩn ẩn đi
	IsDeleted        bool      `gorm:"index" json:"is_deleted"`
	Status           string    `gorm:"size:12;not null;default:'new';index" json:"status"` // new | replied | done
	AssignedUserID   *uint     `gorm:"index" json:"assigned_user_id"`
	ConversationID   *uint     `json:"conversation_id"` // sau khi nhắn riêng
	PostMessage      string    `gorm:"type:text" json:"post_message"`
	PostURL          string    `gorm:"type:text" json:"post_url"`
	CommentCreatedAt time.Time `gorm:"index:idx_post_comments_page_time,priority:2" json:"created_time"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

func (PostComment) TableName() string { return "post_comments" }

// ----------------------------------------------------------------- Gọi Graph API

// fbGraph gọi Graph API; trả về JSON đã giải mã hoặc lỗi mang nội dung báo của Facebook.
func fbGraph(client *http.Client, method, path, token string, form url.Values) (map[string]any, error) {
	if form == nil {
		form = url.Values{}
	}
	form.Set("access_token", token)
	var req *http.Request
	var err error
	if method == http.MethodGet {
		req, err = http.NewRequest(method, fbGraphBase+"/"+path+"?"+form.Encode(), nil)
	} else {
		req, err = http.NewRequest(method, fbGraphBase+"/"+path, strings.NewReader(form.Encode()))
		if err == nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
	}
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("không gửi được yêu cầu tới Facebook")
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	var out map[string]any
	_ = json.Unmarshal(body, &out)
	if e, ok := out["error"].(map[string]any); ok {
		msg, _ := e["message"].(string)
		if msg == "" {
			msg = "Facebook báo lỗi"
		}
		return nil, fmt.Errorf("%s", msg)
	}
	if out == nil {
		out = map[string]any{}
	}
	// Một số lệnh (xoá / ẩn) trả về `true` thay vì đối tượng
	if string(body) == "true" {
		out["success"] = true
	}
	return out, nil
}

func (h *InboxHandler) pageToken(page models.FacebookPage) (string, bool) {
	tok, err := security.DecryptSecret(page.EncryptedPageToken, h.encKey())
	return tok, err == nil && tok != ""
}

// ----------------------------------------------------------------- Luật tự ẩn

var (
	// Số điện thoại Việt Nam (0xxx / 84xxx / +84xxx, có thể cách bằng dấu cách . -) hoặc số quốc tế bắt đầu bằng +mã nước.
	// Không dùng "mọi dãy 9 chữ số" để giá tiền (1.500.000) không bị ẩn nhầm.
	commentPhoneRe = regexp.MustCompile(`(?:^|\D)(?:(?:\+?84|0)(?:[\s.\-]?\d){8,10}|\+\d{1,3}(?:[\s.\-]?\d){8,12})(?:\D|$)`)
	commentLinkRe  = regexp.MustCompile(`(?i)(?:https?://|www\.|\b[a-z0-9][a-z0-9\-]{1,}\.(?:com|vn|net|org|info|xyz|me|io|co|biz|shop|top|site|online)\b)`)
)

// shouldAutoHide cho biết bình luận có khớp luật tự ẩn không (và lý do, để hiển thị cho nhân viên).
func shouldAutoHide(s InboxSettings, msg string) (bool, string) {
	if s.AutoHidePhone && commentPhoneRe.MatchString(msg) {
		return true, "phone"
	}
	if s.AutoHideLinks && commentLinkRe.MatchString(msg) {
		return true, "link"
	}
	low := strings.ToLower(msg)
	for _, kw := range strings.Split(s.AutoHideKeywords, "\n") {
		if kw = strings.ToLower(strings.TrimSpace(kw)); kw != "" && strings.Contains(low, kw) {
			return true, "keyword"
		}
	}
	return false, ""
}

// ----------------------------------------------------------------- Ghi bình luận vào database (webhook + đồng bộ dùng chung)

type feedValue struct {
	Item      string `json:"item"`
	Verb      string `json:"verb"`
	CommentID string `json:"comment_id"`
	PostID    string `json:"post_id"`
	ParentID  string `json:"parent_id"`
	Message   string `json:"message"`
	Photo     string `json:"photo"`
	From      struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"from"`
	CreatedTime int64 `json:"created_time"`
}

// ingestFeedComment xử lý một thay đổi "feed" từ webhook. Trả về bình luận vừa tạo / cập nhật (nil nếu bỏ qua).
func ingestFeedComment(db *gorm.DB, client *http.Client, encKey string, page models.FacebookPage, v feedValue) *PostComment {
	if v.Item != "comment" || v.CommentID == "" || v.PostID == "" {
		return nil
	}
	switch v.Verb {
	case "remove":
		db.Model(&PostComment{}).Where("comment_id = ? AND page_id = ?", v.CommentID, page.PageID).Update("is_deleted", true)
		return nil
	case "hide", "unhide":
		db.Model(&PostComment{}).Where("comment_id = ? AND page_id = ?", v.CommentID, page.PageID).Update("is_hidden", v.Verb == "hide")
		return nil
	case "add", "edited", "":
	default:
		return nil
	}
	parent := v.ParentID
	if parent == v.PostID {
		parent = ""
	}
	created := time.Now()
	if v.CreatedTime > 0 {
		created = time.Unix(v.CreatedTime, 0)
	}
	isPage := v.From.ID == page.PageID
	c := PostComment{
		WorkspaceID: int64(page.WorkspaceID), PageID: page.PageID, PostID: v.PostID, CommentID: v.CommentID, ParentID: parent,
		FromID: v.From.ID, FromName: oneLine(v.From.Name, 200), Message: cutRunes(strings.TrimSpace(v.Message), commentMaxRunes),
		AttachmentURL: safeMediaURL(v.Photo), IsPage: isPage, Status: "new", CommentCreatedAt: created,
	}
	if isPage {
		c.Status = "done"
	}
	// Chỉ bình luận gốc mới cần "trả lời"; trả lời của người khác dưới bình luận gốc không tạo việc mới
	if parent != "" && !isPage {
		c.Status = "done"
	}
	if v.Verb == "edited" {
		db.Model(&PostComment{}).Where("comment_id = ? AND page_id = ?", v.CommentID, page.PageID).Updates(map[string]any{"message": c.Message})
	}
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&c).Error; err != nil || c.ID == 0 {
		var ex PostComment
		if db.Where("comment_id = ?", v.CommentID).Limit(1).Find(&ex).RowsAffected > 0 {
			return &ex
		}
		return nil
	}
	if isPage && parent != "" { // Fanpage vừa trả lời (kể cả trả lời ngay trên Facebook): bình luận gốc chuyển sang "đã trả lời"
		db.Model(&PostComment{}).Where("comment_id = ? AND status = ?", parent, "new").Update("status", "replied")
	}
	// Luật tự ẩn (chỉ với bình luận của người khác, chưa bị ẩn)
	if !isPage {
		if hide, _ := shouldAutoHide(inboxSettingsFor(db, int64(page.WorkspaceID)), c.Message); hide {
			if tok, err := security.DecryptSecret(page.EncryptedPageToken, encKey); err == nil && tok != "" {
				if _, err := fbGraph(client, http.MethodPost, c.CommentID, tok, url.Values{"is_hidden": {"true"}}); err == nil {
					db.Model(&c).Updates(map[string]any{"is_hidden": true, "auto_hidden": true})
					c.IsHidden, c.AutoHidden = true, true
				}
			}
		}
		if parent == "" {
			fillPostInfo(db, client, encKey, page, c.PostID)
		}
	}
	return &c
}

// fillPostInfo lấy nội dung + đường dẫn bài viết (một lần cho mỗi bài) để hiển thị cạnh bình luận.
func fillPostInfo(db *gorm.DB, client *http.Client, encKey string, page models.FacebookPage, postID string) {
	var known PostComment
	if db.Where("post_id = ? AND post_message <> ''", postID).Limit(1).Find(&known).RowsAffected > 0 {
		db.Model(&PostComment{}).Where("post_id = ? AND post_message = ''", postID).Updates(map[string]any{"post_message": known.PostMessage, "post_url": known.PostURL})
		return
	}
	tok, err := security.DecryptSecret(page.EncryptedPageToken, encKey)
	if err != nil || tok == "" {
		return
	}
	out, err := fbGraph(client, http.MethodGet, postID, tok, url.Values{"fields": {"message,permalink_url"}})
	if err != nil {
		return
	}
	msg, _ := out["message"].(string)
	link, _ := out["permalink_url"].(string)
	if msg == "" {
		msg = "(bài viết không có chữ)"
	}
	db.Model(&PostComment{}).Where("post_id = ?", postID).Updates(map[string]any{"post_message": cutRunes(oneLine(msg, 300), 300), "post_url": safeMediaURL(link)})
}

// ----------------------------------------------------------------- Danh sách

type commentOut struct {
	PostComment
	Replies []PostComment `json:"replies"`
}

// loadVisibleComment lấy bình luận thuộc không gian dữ liệu và người đăng nhập được phép thấy.
func (h *InboxHandler) loadVisibleComment(c *gin.Context) (PostComment, models.FacebookPage, bool) {
	var cm PostComment
	var page models.FacebookPage
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 || h.DB.Where("id = ? AND workspace_id = ? AND is_deleted = ?", id, wsID(c), false).Limit(1).Find(&cm).RowsAffected == 0 || hiddenFromStaff(h.DB, c, cm.AssignedUserID) {
		c.JSON(http.StatusNotFound, gin.H{"error": "Không tìm thấy bình luận."})
		return cm, page, false
	}
	if h.DB.Where("page_id = ? AND workspace_id = ?", cm.PageID, wsID(c)).Limit(1).Find(&page).RowsAffected == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Không tìm thấy Fanpage quản lý bình luận này."})
		return cm, page, false
	}
	return cm, page, true
}

// ListComments GET /api/v1/inbox/comments?page_id=&status=new|replied|done|hidden|all&q=
func (h *InboxHandler) ListComments(c *gin.Context) {
	ws := wsID(c)
	markInboxUse(ws)
	base := h.DB.Model(&PostComment{}).Where("workspace_id = ? AND is_deleted = ? AND parent_id = ?", ws, false, "")
	if restricted, uid := staffScope(h.DB, c); restricted {
		base = base.Where("assigned_user_id = ?", uid)
	}
	if pid := strings.TrimSpace(c.Query("page_id")); pid != "" && pid != "all" {
		base = base.Where("page_id = ?", pid)
	}
	var counts []struct {
		Status string
		Hidden bool
		N      int64
	}
	base.Session(&gorm.Session{}).Select("status, is_hidden AS hidden, COUNT(*) AS n").Group("status, is_hidden").Scan(&counts)
	cnt := map[string]int64{"new": 0, "replied": 0, "done": 0, "hidden": 0}
	for _, r := range counts {
		cnt[r.Status] += r.N
		if r.Hidden {
			cnt["hidden"] += r.N
		}
	}

	if c.Query("counts_only") == "1" { // chỉ lấy số lượng (hiện số trên thẻ "Bình luận"): một truy vấn nhẹ
		c.JSON(http.StatusOK, gin.H{"counts": cnt})
		return
	}

	q := base.Session(&gorm.Session{})
	switch st := c.DefaultQuery("status", "new"); st {
	case "new", "replied", "done":
		q = q.Where("status = ?", st)
	case "hidden":
		q = q.Where("is_hidden = ?", true)
	}
	if s := strings.TrimSpace(c.Query("q")); s != "" {
		like := "%" + s + "%"
		q = q.Where("message ILIKE ? OR from_name ILIKE ? OR post_message ILIKE ?", like, like, like)
	}
	var roots []PostComment
	q.Order("comment_created_at DESC, id DESC").Limit(commentListLimit).Find(&roots)

	out := make([]commentOut, len(roots))
	if len(roots) > 0 {
		ids := make([]string, len(roots))
		for i, r := range roots {
			ids[i] = r.CommentID
		}
		var kids []PostComment
		h.DB.Where("workspace_id = ? AND is_deleted = ? AND parent_id IN ?", ws, false, ids).Order("comment_created_at ASC, id ASC").Find(&kids)
		byParent := map[string][]PostComment{}
		for _, k := range kids {
			byParent[k.ParentID] = append(byParent[k.ParentID], k)
		}
		for i, r := range roots {
			out[i] = commentOut{PostComment: r, Replies: byParent[r.CommentID]}
			if out[i].Replies == nil {
				out[i].Replies = []PostComment{}
			}
		}
	}
	c.JSON(http.StatusOK, gin.H{"comments": out, "counts": cnt})
}

// ----------------------------------------------------------------- Đồng bộ từ Facebook

type fbComment struct {
	ID          string `json:"id"`
	Message     string `json:"message"`
	CreatedTime string `json:"created_time"`
	IsHidden    bool   `json:"is_hidden"`
	From        struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"from"`
	Attachment *struct {
		Media *struct {
			Image *struct {
				Src string `json:"src"`
			} `json:"image"`
		} `json:"media"`
	} `json:"attachment"`
	Comments *struct {
		Data []fbComment `json:"data"`
	} `json:"comments"`
}

func parseFBTime(s string) time.Time {
	for _, layout := range []string{"2006-01-02T15:04:05-0700", time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Now()
}

func (h *InboxHandler) syncPageComments(page models.FacebookPage) (int, error) {
	tok, ok := h.pageToken(page)
	if !ok {
		return 0, fmt.Errorf("Lỗi giải mã Page Access Token")
	}
	const nested = "id,message,created_time,is_hidden,from{id,name},attachment{media{image{src}}}"
	fields := "id,message,permalink_url,created_time,comments.limit(30).order(reverse_chronological){" + nested + ",comments.limit(10){" + nested + "}}"
	out, err := fbGraph(h.HTTPClient, http.MethodGet, page.PageID+"/feed", tok, url.Values{"fields": {fields}, "limit": {strconv.Itoa(commentSyncPosts)}})
	if err != nil {
		return 0, err
	}
	raw, _ := json.Marshal(out["data"])
	var posts []struct {
		ID           string `json:"id"`
		Message      string `json:"message"`
		PermalinkURL string `json:"permalink_url"`
		Comments     *struct {
			Data []fbComment `json:"data"`
		} `json:"comments"`
	}
	_ = json.Unmarshal(raw, &posts)

	cutoff := time.Now().AddDate(0, 0, -commentSyncOldDays)
	n := 0
	save := func(post int, postID, parent string, fc fbComment, hasPageReply bool) {
		created := parseFBTime(fc.CreatedTime)
		isPage := fc.From.ID == page.PageID
		status := "new"
		if isPage || parent != "" || created.Before(cutoff) {
			status = "done"
		} else if hasPageReply {
			status = "replied"
		}
		att := ""
		if fc.Attachment != nil && fc.Attachment.Media != nil && fc.Attachment.Media.Image != nil {
			att = safeMediaURL(fc.Attachment.Media.Image.Src)
		}
		msg := posts[post].Message
		if msg == "" {
			msg = "(bài viết không có chữ)"
		}
		row := PostComment{
			WorkspaceID: int64(page.WorkspaceID), PageID: page.PageID, PostID: postID, CommentID: fc.ID, ParentID: parent,
			FromID: fc.From.ID, FromName: oneLine(fc.From.Name, 200), Message: cutRunes(strings.TrimSpace(fc.Message), commentMaxRunes), AttachmentURL: att,
			IsPage: isPage, IsHidden: fc.IsHidden, Status: status, PostMessage: cutRunes(oneLine(msg, 300), 300), PostURL: safeMediaURL(posts[post].PermalinkURL),
			CommentCreatedAt: created,
		}
		// Không ghi đè trạng thái / người phụ trách đã có; chỉ cập nhật nội dung và trạng thái ẩn
		res := h.DB.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "comment_id"}}, DoUpdates: clause.AssignmentColumns([]string{"message", "is_hidden", "post_message", "post_url", "updated_at"})}).Create(&row)
		if res.Error == nil {
			n++
		}
	}
	for i, p := range posts {
		if p.Comments == nil {
			continue
		}
		for _, top := range p.Comments.Data {
			hasPageReply := false
			if top.Comments != nil {
				for _, r := range top.Comments.Data {
					if r.From.ID == page.PageID {
						hasPageReply = true
					}
				}
			}
			save(i, p.ID, "", top, hasPageReply)
			if top.Comments != nil {
				for _, r := range top.Comments.Data {
					save(i, p.ID, top.ID, r, false)
				}
			}
		}
	}
	return n, nil
}

// SyncComments POST /api/v1/inbox/comments/sync {page_id}
func (h *InboxHandler) SyncComments(c *gin.Context) {
	ws := wsID(c)
	var req struct {
		PageID string `json:"page_id"`
	}
	_ = c.ShouldBindJSON(&req)
	q := h.DB.Where("workspace_id = ? AND is_connected = ?", ws, true)
	if pid := strings.TrimSpace(req.PageID); pid != "" && pid != "all" {
		q = q.Where("page_id = ?", pid)
	}
	var pages []models.FacebookPage
	q.Find(&pages)
	if len(pages) == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Không tìm thấy Fanpage."})
		return
	}
	total := 0
	failures := []gin.H{}
	for _, p := range pages {
		n, err := h.syncPageComments(p)
		if err != nil {
			failures = append(failures, gin.H{"page": p.Name, "error": cutRunes(err.Error(), 300)})
			continue
		}
		total += n
	}
	if len(failures) == len(pages) {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Facebook chưa cho đọc bình luận: " + failures[0]["error"].(string) + ". Hãy kiểm tra Fanpage đã cấp quyền pages_read_engagement và pages_manage_engagement.", "failures": failures})
		return
	}
	c.JSON(http.StatusOK, gin.H{"synced": total, "failures": failures})
}

// ----------------------------------------------------------------- Thao tác trên một bình luận

type commentUpdateReq struct {
	Status         *string `json:"status"`
	AssignedUserID *int64  `json:"assigned_user_id"`
	ClearAssignee  bool    `json:"clear_assignee"`
}

// UpdateComment PUT /api/v1/inbox/comments/:id
func (h *InboxHandler) UpdateComment(c *gin.Context) {
	cm, _, ok := h.loadVisibleComment(c)
	if !ok {
		return
	}
	var req commentUpdateReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	upd := map[string]any{}
	if req.Status != nil {
		st := *req.Status
		if st != "new" && st != "done" && st != "replied" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Trạng thái không hợp lệ."})
			return
		}
		upd["status"] = st
	}
	if req.ClearAssignee {
		if restricted, _ := staffScope(h.DB, c); restricted {
			c.JSON(http.StatusForbidden, gin.H{"error": "Bạn không thể bỏ giao khi đang ở chế độ chỉ thấy khách được giao. Hãy giao cho người khác.", "code": "staff_restricted"})
			return
		}
		upd["assigned_user_id"] = nil
	} else if req.AssignedUserID != nil && *req.AssignedUserID > 0 {
		if !isAssignable(h.DB, wsID(c), *req.AssignedUserID) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Người này không thể nhận khách (không phải nhân viên đang hoạt động có quyền dùng Hộp thư)."})
			return
		}
		upd["assigned_user_id"] = uint(*req.AssignedUserID)
	}
	if len(upd) > 0 {
		h.DB.Model(&PostComment{}).Where("id = ?", cm.ID).Updates(upd)
	}
	h.DB.First(&cm, cm.ID)
	c.JSON(http.StatusOK, gin.H{"comment": cm})
}

type commentTextReq struct {
	Message string `json:"message"`
}

func cleanCommentText(c *gin.Context) (string, bool) {
	var req commentTextReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return "", false
	}
	msg := cutRunes(strings.TrimSpace(req.Message), commentMaxRunes)
	if msg == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Nội dung không được để trống."})
		return "", false
	}
	return msg, true
}

// ReplyComment POST /api/v1/inbox/comments/:id/reply — trả lời công khai (luôn gắn dưới bình luận gốc: Facebook chỉ có 2 cấp)
func (h *InboxHandler) ReplyComment(c *gin.Context) {
	cm, page, ok := h.loadVisibleComment(c)
	if !ok {
		return
	}
	msg, ok := cleanCommentText(c)
	if !ok {
		return
	}
	tok, okTok := h.pageToken(page)
	if !okTok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Lỗi giải mã Page Access Token"})
		return
	}
	rootID := cm.CommentID
	if cm.ParentID != "" {
		rootID = cm.ParentID
	}
	out, err := fbGraph(h.HTTPClient, http.MethodPost, rootID+"/comments", tok, url.Values{"message": {msg}})
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Facebook không cho trả lời: " + cutRunes(err.Error(), 300)})
		return
	}
	newID, _ := out["id"].(string)
	if newID == "" {
		newID = fmt.Sprintf("local_%d_%d", cm.ID, time.Now().UnixNano())
	}
	reply := PostComment{
		WorkspaceID: cm.WorkspaceID, PageID: cm.PageID, PostID: cm.PostID, CommentID: newID, ParentID: rootID, FromID: page.PageID, FromName: page.Name,
		Message: msg, IsPage: true, Status: "done", PostMessage: cm.PostMessage, PostURL: cm.PostURL, CommentCreatedAt: time.Now(),
	}
	h.DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&reply)
	h.DB.Model(&PostComment{}).Where("comment_id = ? AND workspace_id = ?", rootID, cm.WorkspaceID).Update("status", "replied")
	c.JSON(http.StatusOK, gin.H{"reply": reply})
}

// HideComment POST /api/v1/inbox/comments/:id/hide {hidden: bool}
func (h *InboxHandler) HideComment(c *gin.Context) {
	cm, page, ok := h.loadVisibleComment(c)
	if !ok {
		return
	}
	var req struct {
		Hidden bool `json:"hidden"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	tok, okTok := h.pageToken(page)
	if !okTok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Lỗi giải mã Page Access Token"})
		return
	}
	if _, err := fbGraph(h.HTTPClient, http.MethodPost, cm.CommentID, tok, url.Values{"is_hidden": {strconv.FormatBool(req.Hidden)}}); err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Facebook không cho ẩn / hiện bình luận: " + cutRunes(err.Error(), 300)})
		return
	}
	h.DB.Model(&PostComment{}).Where("id = ?", cm.ID).Updates(map[string]any{"is_hidden": req.Hidden, "auto_hidden": false})
	c.JSON(http.StatusOK, gin.H{"id": cm.ID, "is_hidden": req.Hidden})
}

// LikeComment POST /api/v1/inbox/comments/:id/like
func (h *InboxHandler) LikeComment(c *gin.Context) {
	cm, page, ok := h.loadVisibleComment(c)
	if !ok {
		return
	}
	tok, okTok := h.pageToken(page)
	if !okTok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Lỗi giải mã Page Access Token"})
		return
	}
	if _, err := fbGraph(h.HTTPClient, http.MethodPost, cm.CommentID+"/likes", tok, nil); err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Facebook không cho thích bình luận: " + cutRunes(err.Error(), 300)})
		return
	}
	c.JSON(http.StatusOK, gin.H{"id": cm.ID, "liked": true})
}

// DeleteComment DELETE /api/v1/inbox/comments/:id
func (h *InboxHandler) DeleteComment(c *gin.Context) {
	cm, page, ok := h.loadVisibleComment(c)
	if !ok {
		return
	}
	tok, okTok := h.pageToken(page)
	if !okTok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Lỗi giải mã Page Access Token"})
		return
	}
	if _, err := fbGraph(h.HTTPClient, http.MethodDelete, cm.CommentID, tok, nil); err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Facebook không cho xoá bình luận: " + cutRunes(err.Error(), 300)})
		return
	}
	h.DB.Model(&PostComment{}).Where("id = ? OR parent_id = ?", cm.ID, cm.CommentID).Update("is_deleted", true)
	c.JSON(http.StatusOK, gin.H{"message": "Đã xoá bình luận."})
}

// PrivateReplyComment POST /api/v1/inbox/comments/:id/private-reply — nhắn riêng cho người bình luận.
// Facebook cho phép đúng MỘT tin nhắn riêng cho mỗi bình luận, trong vòng 7 ngày; sau đó khách nhắn lại thì trò chuyện bình thường.
func (h *InboxHandler) PrivateReplyComment(c *gin.Context) {
	cm, page, ok := h.loadVisibleComment(c)
	if !ok {
		return
	}
	if cm.IsPage {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Không thể nhắn riêng cho bình luận của chính Fanpage."})
		return
	}
	msg, ok := cleanCommentText(c)
	if !ok {
		return
	}
	tok, okTok := h.pageToken(page)
	if !okTok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Lỗi giải mã Page Access Token"})
		return
	}
	recipient, _ := json.Marshal(map[string]string{"comment_id": cm.CommentID})
	text, _ := json.Marshal(map[string]string{"text": msg})
	out, err := fbGraph(h.HTTPClient, http.MethodPost, page.PageID+"/messages", tok, url.Values{"recipient": {string(recipient)}, "message": {string(text)}, "messaging_type": {"RESPONSE"}})
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Facebook không cho nhắn riêng: " + cutRunes(err.Error(), 300)})
		return
	}
	psid, _ := out["recipient_id"].(string)
	mid, _ := out["message_id"].(string)
	var conv models.Conversation
	if psid != "" {
		now := time.Now()
		if h.DB.Where("page_id = ? AND customer_ps_id = ?", page.PageID, psid).Limit(1).Find(&conv).RowsAffected == 0 {
			conv = models.Conversation{
				WorkspaceID: page.WorkspaceID, PageID: page.PageID, PageName: page.Name, ThreadID: "t_" + psid, CustomerPSID: psid,
				CustomerName: firstNonEmpty(cm.FromName, "Khách hàng #"+tail(psid, 4)), LastMessage: msg, LastMessageTime: now,
			}
			if h.DB.Create(&conv).Error == nil {
				autoAssignNew(h.DB, &conv)
			}
		} else {
			h.DB.Model(&models.Conversation{}).Where("id = ?", conv.ID).Updates(map[string]any{"last_message": msg, "last_message_time": now})
		}
		if conv.ID > 0 {
			h.DB.Create(&models.Message{ConversationID: conv.ID, FBMessageID: firstNonEmpty(mid, fmt.Sprintf("pr_%d_%d", cm.ID, now.UnixNano())), SenderType: "page", SenderName: page.Name, Content: msg, SentAt: now})
		}
	}
	upd := map[string]any{"status": "replied"}
	if conv.ID > 0 {
		upd["conversation_id"] = conv.ID
	}
	h.DB.Model(&PostComment{}).Where("id = ?", cm.ID).Updates(upd)
	c.JSON(http.StatusOK, gin.H{"conversation_id": conv.ID, "message_id": mid})
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}
