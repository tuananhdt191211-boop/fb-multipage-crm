package handlers

// Hộp thư: gắn thẻ khách, chia khách cho nhân viên, cài đặt chia khách.
//   GET    /inbox/meta                         thẻ (kèm số khách), danh sách người nhận khách, tôi là ai, cài đặt
//   POST   /inbox/tags                         tạo thẻ
//   PUT    /inbox/tags/:id                     đổi tên / màu thẻ                 (chỉ chủ tài khoản)
//   DELETE /inbox/tags/:id                     xoá thẻ khỏi mọi khách             (chỉ chủ tài khoản)
//   PUT    /inbox/conversations/:id/tags       đặt lại tập thẻ của một khách {tag_ids: []}
//   PUT    /inbox/conversations/:id/assign     giao khách cho một người {user_id: số | null}
//   PUT    /inbox/settings                     cài đặt chia khách                 (chỉ chủ tài khoản)
//
// Chia khách: người nhận là chủ tài khoản hoặc nhân viên đang hoạt động được cấp trang Hộp thư. Cài đặt (theo khách hàng):
//   - StaffOnlyAssigned: nhân viên chỉ thấy / trả lời được những khách đã giao cho mình (chủ và admin thấy tất cả).
//   - AutoAssign: khách MỚI tự được giao cho nhân viên đang có ít khách chưa chốt nhất (có thể giới hạn trong một nhóm nhân viên).

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"fb-multipage-crm/internal/middleware"
	"fb-multipage-crm/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	maxInboxTags         = 60
	maxTagsPerCustomer   = 12
	maxTagNameRunes      = 30
	inboxSettingsTTL     = 15 * time.Second
	defaultTagColor      = "slate"
	conversationTagTable = "conversation_tags"
)

// Bảng màu thẻ (tên màu Tailwind; giao diện tự map sang lớp CSS)
var tagColors = map[string]bool{"slate": true, "red": true, "orange": true, "amber": true, "lime": true, "emerald": true, "teal": true, "sky": true, "blue": true, "violet": true, "pink": true}

// InboxTag là một thẻ do khách hàng (chủ tài khoản hoặc nhân viên) tự tạo để phân loại khách trong hộp thư.
type InboxTag struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	WorkspaceID int64     `gorm:"not null;index" json:"-"`
	Name        string    `gorm:"size:40;not null" json:"name"`
	Color       string    `gorm:"size:16;not null;default:'slate'" json:"color"`
	CreatedAt   time.Time `json:"created_at"`
}

func (InboxTag) TableName() string { return "inbox_tags" }

// ConversationTag nối một hội thoại với một thẻ.
type ConversationTag struct {
	ConversationID uint `gorm:"primaryKey;autoIncrement:false"`
	TagID          uint `gorm:"primaryKey;autoIncrement:false;index"`
}

func (ConversationTag) TableName() string { return conversationTagTable }

// InboxSettings: cài đặt hộp thư của một khách hàng (một dòng cho mỗi không gian dữ liệu).
type InboxSettings struct {
	WorkspaceID       int64     `gorm:"primaryKey;autoIncrement:false" json:"-"`
	StaffOnlyAssigned bool      `json:"staff_only_assigned"`
	AutoAssign        bool      `json:"auto_assign"`
	AutoAssignUserIDs []int64   `gorm:"serializer:json;type:jsonb" json:"auto_assign_user_ids"`
	AutoHidePhone     bool      `json:"auto_hide_phone"`                     // bình luận: tự ẩn bình luận có số điện thoại (inbox_comments.go)
	AutoHideLinks     bool      `json:"auto_hide_links"`                     // ... có liên kết
	AutoHideKeywords  string    `gorm:"type:text" json:"auto_hide_keywords"` // ... có từ khoá (mỗi dòng một từ)
	UpdatedAt         time.Time `json:"updated_at"`
}

func (InboxSettings) TableName() string { return "inbox_settings" }

func migrateInboxCRM(db *gorm.DB) {
	_ = db.AutoMigrate(&InboxTag{}, &ConversationTag{}, &InboxSettings{}, &ChatTranslation{}, &PostComment{})
}

// ----------------------------------------------------------------- Cài đặt (có đệm ngắn, mỗi yêu cầu hộp thư đều hỏi tới)

type cachedInboxSettings struct {
	s   InboxSettings
	exp time.Time
}

var inboxSettingsCache = struct {
	sync.Mutex
	m map[int64]cachedInboxSettings
}{m: map[int64]cachedInboxSettings{}}

func inboxSettingsFor(db *gorm.DB, ws int64) InboxSettings {
	inboxSettingsCache.Lock()
	if c, ok := inboxSettingsCache.m[ws]; ok && time.Now().Before(c.exp) {
		inboxSettingsCache.Unlock()
		return c.s
	}
	inboxSettingsCache.Unlock()
	s := InboxSettings{WorkspaceID: ws}
	db.Where("workspace_id = ?", ws).Limit(1).Find(&s)
	s.WorkspaceID = ws
	if s.AutoAssignUserIDs == nil {
		s.AutoAssignUserIDs = []int64{} // JSON [] (không phải null) để giao diện không phải kiểm tra
	}
	inboxSettingsCache.Lock()
	if len(inboxSettingsCache.m) > 2000 {
		inboxSettingsCache.m = map[int64]cachedInboxSettings{}
	}
	inboxSettingsCache.m[ws] = cachedInboxSettings{s: s, exp: time.Now().Add(inboxSettingsTTL)}
	inboxSettingsCache.Unlock()
	return s
}

func invalidateInboxSettings(ws int64) {
	inboxSettingsCache.Lock()
	delete(inboxSettingsCache.m, ws)
	inboxSettingsCache.Unlock()
}

// ----------------------------------------------------------------- Ai được thấy khách nào

// staffScope: nhân viên có đang bị giới hạn chỉ thấy khách được giao cho mình không (và id của họ).
func staffScope(db *gorm.DB, c *gin.Context) (restricted bool, uid int64) {
	t, ok := middleware.TenantOf(c)
	if !ok || t.Role != models.RoleStaff {
		return false, 0
	}
	if !inboxSettingsFor(db, t.WorkspaceID).StaffOnlyAssigned {
		return false, 0
	}
	return true, t.UserID
}

// hiddenFromStaff: khách này có phải là khách mà nhân viên đang đăng nhập KHÔNG được thấy không.
func hiddenFromStaff(db *gorm.DB, c *gin.Context, assigned *uint) bool {
	restricted, uid := staffScope(db, c)
	return restricted && (assigned == nil || int64(*assigned) != uid)
}

func userHasInbox(u models.User) bool {
	if u.Features == nil {
		return true // tài khoản cũ chưa đặt danh sách trang = được dùng tất cả
	}
	for _, f := range u.Features {
		if f == models.FeatureInbox {
			return true
		}
	}
	return false
}

type assignee struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url"`
	Role      string `json:"role"`       // owner | staff
	OpenCount int64  `json:"open_count"` // số khách chưa chốt đang giao cho người này
}

// listAssignees: chủ tài khoản + nhân viên đang hoạt động được cấp Hộp thư.
func listAssignees(db *gorm.DB, ws int64) []assignee {
	out := []assignee{}
	var owner models.User
	if db.Where("id = ?", ws).Limit(1).Find(&owner).RowsAffected > 0 {
		out = append(out, assignee{ID: owner.ID, Name: owner.FullName, AvatarURL: owner.AvatarURL, Role: "owner"})
	}
	var staff []models.User
	db.Where("owner_id = ? AND system_role = ? AND is_active = ?", ws, models.RoleStaff, true).Order("full_name ASC, id ASC").Find(&staff)
	for _, s := range staff {
		if userHasInbox(s) {
			out = append(out, assignee{ID: s.ID, Name: s.FullName, AvatarURL: s.AvatarURL, Role: "staff"})
		}
	}
	if len(out) > 0 {
		ids := make([]int64, len(out))
		for i, a := range out {
			ids[i] = a.ID
		}
		var counts []struct {
			AssignedUserID int64
			N              int64
		}
		db.Raw(`SELECT assigned_user_id, COUNT(*) AS n FROM conversations WHERE workspace_id = ? AND assigned_user_id IN ? AND COALESCE(lead_status, 'new') <> 'closed' GROUP BY assigned_user_id`, ws, ids).Scan(&counts)
		byID := map[int64]int64{}
		for _, c := range counts {
			byID[c.AssignedUserID] = c.N
		}
		for i := range out {
			out[i].OpenCount = byID[out[i].ID]
		}
	}
	return out
}

func isAssignable(db *gorm.DB, ws, uid int64) bool {
	for _, a := range listAssignees(db, ws) {
		if a.ID == uid {
			return true
		}
	}
	return false
}

// autoAssignNew giao khách MỚI cho nhân viên đang có ít khách chưa chốt nhất (khi chủ bật "Tự động chia khách").
// Gọi ngay sau khi tạo hội thoại; không làm gì nếu tắt, chưa có nhân viên phù hợp, hoặc khách đã có người nhận.
func autoAssignNew(db *gorm.DB, conv *models.Conversation) {
	if conv == nil || conv.ID == 0 || conv.AssignedUserID != nil || conv.WorkspaceID == 0 {
		return
	}
	ws := int64(conv.WorkspaceID)
	s := inboxSettingsFor(db, ws)
	if !s.AutoAssign {
		return
	}
	allowed := map[int64]bool{}
	for _, id := range s.AutoAssignUserIDs {
		allowed[id] = true
	}
	var best *assignee
	for _, a := range listAssignees(db, ws) {
		if a.Role != "staff" || (len(allowed) > 0 && !allowed[a.ID]) {
			continue
		}
		a := a
		if best == nil || a.OpenCount < best.OpenCount {
			best = &a
		}
	}
	if best == nil {
		return
	}
	uid := uint(best.ID)
	if db.Model(&models.Conversation{}).Where("id = ? AND assigned_user_id IS NULL", conv.ID).Update("assigned_user_id", uid).RowsAffected > 0 {
		conv.AssignedUserID = &uid
	}
}

// ----------------------------------------------------------------- Thẻ

type tagOut struct {
	InboxTag
	Count int64 `json:"count"`
}

func loadTags(db *gorm.DB, ws int64) []tagOut {
	var tags []InboxTag
	db.Where("workspace_id = ?", ws).Order("LOWER(name) ASC, id ASC").Find(&tags)
	out := make([]tagOut, len(tags))
	if len(tags) == 0 {
		return out
	}
	ids := make([]uint, len(tags))
	for i, t := range tags {
		ids[i] = t.ID
	}
	var counts []struct {
		TagID uint
		N     int64
	}
	db.Raw(`SELECT tag_id, COUNT(*) AS n FROM conversation_tags WHERE tag_id IN ? GROUP BY tag_id`, ids).Scan(&counts)
	byID := map[uint]int64{}
	for _, c := range counts {
		byID[c.TagID] = c.N
	}
	for i, t := range tags {
		out[i] = tagOut{InboxTag: t, Count: byID[t.ID]}
	}
	return out
}

// InboxMeta GET /api/v1/inbox/meta
func (h *InboxHandler) InboxMeta(c *gin.Context) {
	ws := wsID(c)
	t, _ := middleware.TenantOf(c)
	c.JSON(http.StatusOK, gin.H{
		"tags":      loadTags(h.DB, ws),
		"assignees": listAssignees(h.DB, ws),
		"me":        gin.H{"id": c.GetInt64("user_id"), "name": t.Name, "is_owner": t.IsOwner || t.IsAdmin, "role": t.Role},
		"settings":  inboxSettingsFor(h.DB, ws),
	})
}

func cleanTagInput(name, color string) (string, string) {
	name = oneLine(name, maxTagNameRunes)
	color = strings.ToLower(strings.TrimSpace(color))
	if !tagColors[color] {
		color = defaultTagColor
	}
	return name, color
}

type tagReq struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

func (h *InboxHandler) tagNameTaken(ws int64, name string, exceptID uint) bool {
	var n int64
	h.DB.Model(&InboxTag{}).Where("workspace_id = ? AND LOWER(name) = LOWER(?) AND id <> ?", ws, name, exceptID).Count(&n)
	return n > 0
}

// CreateTag POST /api/v1/inbox/tags
func (h *InboxHandler) CreateTag(c *gin.Context) {
	ws := wsID(c)
	var req tagReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu thẻ không hợp lệ."})
		return
	}
	name, color := cleanTagInput(req.Name, req.Color)
	if name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Hãy nhập tên thẻ."})
		return
	}
	var n int64
	h.DB.Model(&InboxTag{}).Where("workspace_id = ?", ws).Count(&n)
	if n >= maxInboxTags {
		c.JSON(http.StatusForbidden, gin.H{"error": "Đã đạt tối đa 60 thẻ. Hãy xoá bớt thẻ không dùng.", "code": "limit_reached"})
		return
	}
	if h.tagNameTaken(ws, name, 0) {
		c.JSON(http.StatusConflict, gin.H{"error": "Đã có thẻ trùng tên này."})
		return
	}
	tag := InboxTag{WorkspaceID: ws, Name: name, Color: color}
	if err := h.DB.Create(&tag).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Không tạo được thẻ."})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"tag": tagOut{InboxTag: tag}})
}

func (h *InboxHandler) loadTag(c *gin.Context, ws int64) (InboxTag, bool) {
	var tag InboxTag
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 || h.DB.Where("id = ? AND workspace_id = ?", id, ws).Limit(1).Find(&tag).RowsAffected == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Không tìm thấy thẻ."})
		return tag, false
	}
	return tag, true
}

func ownerOnlyAction(c *gin.Context) bool {
	if t, ok := middleware.TenantOf(c); ok && (t.IsOwner || t.IsAdmin) {
		return true
	}
	c.JSON(http.StatusForbidden, gin.H{"error": "Chỉ chủ tài khoản mới được thực hiện thao tác này.", "code": "owner_only"})
	return false
}

// UpdateTag PUT /api/v1/inbox/tags/:id
func (h *InboxHandler) UpdateTag(c *gin.Context) {
	if !ownerOnlyAction(c) {
		return
	}
	ws := wsID(c)
	tag, ok := h.loadTag(c, ws)
	if !ok {
		return
	}
	var req tagReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu thẻ không hợp lệ."})
		return
	}
	name, color := cleanTagInput(req.Name, req.Color)
	if name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Hãy nhập tên thẻ."})
		return
	}
	if h.tagNameTaken(ws, name, tag.ID) {
		c.JSON(http.StatusConflict, gin.H{"error": "Đã có thẻ trùng tên này."})
		return
	}
	tag.Name, tag.Color = name, color
	h.DB.Save(&tag) // bảng inbox_tags nằm trong danh sách được theo dõi (inboxrev): các tab khác tự tải lại thẻ
	c.JSON(http.StatusOK, gin.H{"tag": tag})
}

// DeleteTag DELETE /api/v1/inbox/tags/:id
func (h *InboxHandler) DeleteTag(c *gin.Context) {
	if !ownerOnlyAction(c) {
		return
	}
	tag, ok := h.loadTag(c, wsID(c))
	if !ok {
		return
	}
	h.DB.Where("tag_id = ?", tag.ID).Delete(&ConversationTag{})
	h.DB.Delete(&tag)
	c.JSON(http.StatusOK, gin.H{"message": "Đã xoá thẻ."})
}

// loadVisibleConversation lấy hội thoại thuộc không gian dữ liệu và mà người đang đăng nhập được phép thấy.
func (h *InboxHandler) loadVisibleConversation(c *gin.Context) (models.Conversation, bool) {
	var conv models.Conversation
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID hội thoại không hợp lệ"})
		return conv, false
	}
	if h.DB.Where("id = ? AND workspace_id = ?", id, wsID(c)).Limit(1).Find(&conv).RowsAffected == 0 || hiddenFromStaff(h.DB, c, conv.AssignedUserID) {
		c.JSON(http.StatusNotFound, gin.H{"error": "Không tìm thấy hội thoại"})
		return conv, false
	}
	return conv, true
}

type conversationTagsReq struct {
	TagIDs []uint `json:"tag_ids"`
}

// SetConversationTags PUT /api/v1/inbox/conversations/:id/tags — đặt lại toàn bộ tập thẻ của khách
func (h *InboxHandler) SetConversationTags(c *gin.Context) {
	conv, ok := h.loadVisibleConversation(c)
	if !ok {
		return
	}
	var req conversationTagsReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu thẻ không hợp lệ."})
		return
	}
	ids := []uint{}
	seen := map[uint]bool{}
	for _, id := range req.TagIDs {
		if id > 0 && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) > maxTagsPerCustomer {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Mỗi khách chỉ gắn tối đa 12 thẻ."})
		return
	}
	if len(ids) > 0 {
		var n int64
		h.DB.Model(&InboxTag{}).Where("workspace_id = ? AND id IN ?", wsID(c), ids).Count(&n)
		if int(n) != len(ids) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Có thẻ không tồn tại."})
			return
		}
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("conversation_id = ?", conv.ID).Delete(&ConversationTag{}).Error; err != nil {
			return err
		}
		for _, id := range ids {
			if err := tx.Create(&ConversationTag{ConversationID: conv.ID, TagID: id}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Không lưu được thẻ."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"conversation_id": conv.ID, "tag_ids": ids})
}

// tagIDsByConversation: thẻ của các hội thoại thuộc không gian này (một truy vấn)
func (h *InboxHandler) tagIDsByConversation(ws int64) map[uint][]uint {
	var links []ConversationTag
	h.DB.Raw(`SELECT l.conversation_id, l.tag_id FROM conversation_tags l JOIN inbox_tags t ON t.id = l.tag_id WHERE t.workspace_id = ? ORDER BY l.tag_id`, ws).Scan(&links)
	out := map[uint][]uint{}
	for _, l := range links {
		out[l.ConversationID] = append(out[l.ConversationID], l.TagID)
	}
	return out
}

// ----------------------------------------------------------------- Giao khách

type assignReq struct {
	UserID *int64 `json:"user_id"`
}

// AssignConversation PUT /api/v1/inbox/conversations/:id/assign
func (h *InboxHandler) AssignConversation(c *gin.Context) {
	conv, ok := h.loadVisibleConversation(c)
	if !ok {
		return
	}
	var req assignReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	ws := wsID(c)
	if req.UserID == nil || *req.UserID == 0 {
		if restricted, _ := staffScope(h.DB, c); restricted {
			c.JSON(http.StatusForbidden, gin.H{"error": "Bạn không thể bỏ giao khách khi đang ở chế độ chỉ thấy khách được giao. Hãy giao cho người khác.", "code": "staff_restricted"})
			return
		}
		h.DB.Model(&models.Conversation{}).Where("id = ?", conv.ID).Update("assigned_user_id", nil)
		c.JSON(http.StatusOK, gin.H{"conversation_id": conv.ID, "assigned_user_id": nil})
		return
	}
	if !isAssignable(h.DB, ws, *req.UserID) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Người này không thể nhận khách (không phải nhân viên đang hoạt động có quyền dùng Hộp thư)."})
		return
	}
	uid := uint(*req.UserID)
	h.DB.Model(&models.Conversation{}).Where("id = ?", conv.ID).Update("assigned_user_id", uid)
	c.JSON(http.StatusOK, gin.H{"conversation_id": conv.ID, "assigned_user_id": uid})
}

// ----------------------------------------------------------------- Cài đặt

type inboxSettingsReq struct {
	StaffOnlyAssigned bool    `json:"staff_only_assigned"`
	AutoAssign        bool    `json:"auto_assign"`
	AutoAssignUserIDs []int64 `json:"auto_assign_user_ids"`
	AutoHidePhone     bool    `json:"auto_hide_phone"`
	AutoHideLinks     bool    `json:"auto_hide_links"`
	AutoHideKeywords  string  `json:"auto_hide_keywords"`
}

// cleanHideKeywords: mỗi dòng một từ khoá, tối đa 50 dòng × 40 ký tự
func cleanHideKeywords(raw string) string {
	seen := map[string]bool{}
	var out []string
	for _, line := range strings.Split(raw, "\n") {
		k := oneLine(line, 40)
		if lk := strings.ToLower(k); k != "" && !seen[lk] && len(out) < 50 {
			seen[lk] = true
			out = append(out, k)
		}
	}
	return strings.Join(out, "\n")
}

// SaveInboxSettings PUT /api/v1/inbox/settings
func (h *InboxHandler) SaveInboxSettings(c *gin.Context) {
	if !ownerOnlyAction(c) {
		return
	}
	ws := wsID(c)
	var req inboxSettingsReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	valid := map[int64]bool{}
	for _, a := range listAssignees(h.DB, ws) {
		valid[a.ID] = a.Role == "staff"
	}
	ids := []int64{}
	for _, id := range req.AutoAssignUserIDs {
		if valid[id] {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	s := InboxSettings{
		WorkspaceID: ws, StaffOnlyAssigned: req.StaffOnlyAssigned, AutoAssign: req.AutoAssign, AutoAssignUserIDs: ids,
		AutoHidePhone: req.AutoHidePhone, AutoHideLinks: req.AutoHideLinks, AutoHideKeywords: cleanHideKeywords(req.AutoHideKeywords),
	}
	if err := h.DB.Save(&s).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Không lưu được cài đặt."})
		return
	}
	invalidateInboxSettings(ws)
	c.JSON(http.StatusOK, gin.H{"settings": s})
}
