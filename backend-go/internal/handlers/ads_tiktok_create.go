package handlers

// Tạo chiến dịch TikTok: quảng cáo video, đưa khách vào website hoặc bán hàng qua pixel.
//   POST /ads/accounts/:id/video   tải video lên thư viện quảng cáo, trả về video_id để dùng khi tạo

import (
	"bytes"
	"context"
	"crypto/md5"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"fb-multipage-crm/internal/models"

	"github.com/gin-gonic/gin"
)

const tiktokMaxVideo = 100 << 20 // TikTok nhận tới 500 MB, nhưng máy chủ phải giữ tạm trên đĩa

var tiktokAges = []struct {
	from, to int
	name     string
}{{18, 24, "AGE_18_24"}, {25, 34, "AGE_25_34"}, {35, 44, "AGE_35_44"}, {45, 54, "AGE_45_54"}, {55, 65, "AGE_55_100"}}

// tiktokAgeGroups: TikTok chỉ nhận nhóm tuổi có sẵn. nil = khoảng tuổi không khớp các nhóm.
// Luôn gửi rõ các nhóm: bỏ trống thì TikTok chạy cả cho người 13–17 tuổi.
func tiktokAgeGroups(from, to int) (out []string) {
	ok := false
	for _, g := range tiktokAges {
		if g.from >= from && g.to <= to {
			out = append(out, g.name)
			ok = ok || g.from == from
		}
	}
	if !ok || len(out) == 0 || tiktokAges[0].to > to {
		return nil
	}
	for _, g := range tiktokAges {
		if g.to == to {
			return out
		}
	}
	return nil
}

// adsHasEmoji: TikTok không nhận biểu tượng cảm xúc trong tên và nội dung
func adsHasEmoji(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool {
		return r >= 0x1F000 || r == 0x200D || r == 0xFE0F || r >= 0x2600 && r <= 0x27BF || r >= 0x2B00 && r <= 0x2BFF
	})
}

func (d *adsDraft) cleanTikTok() error {
	switch d.Goal {
	case "sales":
		if !adsIDRe.MatchString(d.PixelID) {
			return adsInvalid("Quảng cáo bán hàng cần pixel. Hãy chọn pixel đã gắn trên website.")
		}
	case "traffic":
	default:
		return adsInvalid("Hãy chọn mục tiêu quảng cáo.")
	}
	id := tiktokIdentityRe.FindStringSubmatch(d.Identity)
	switch {
	case id == nil:
		return adsInvalid("Hãy chọn tài khoản TikTok đứng tên quảng cáo.")
	case adsHasEmoji(d.Name) || adsHasEmoji(d.Text):
		return adsInvalid("TikTok không cho dùng biểu tượng cảm xúc trong tên chiến dịch và nội dung quảng cáo.")
	case !adsCTAs[d.CTA]:
		return adsInvalid("Nút kêu gọi không hợp lệ.")
	case tiktokAgeGroups(d.AgeMin, d.AgeMax) == nil || (d.Gender != "" && d.Gender != "male" && d.Gender != "female"):
		return adsInvalid("Hãy chọn lại độ tuổi theo các nhóm có sẵn của TikTok.")
	}
	if d.PostID != "" {
		if !adsIDRe.MatchString(d.PostID) || id[1] == "CUSTOMIZED_USER" {
			return adsInvalid("Hãy chọn video đã đăng để quảng cáo.")
		}
		return nil
	}
	if !adsSafeID(d.VideoID) || id[1] == "AUTH_CODE" {
		return adsInvalid("Hãy chọn video quảng cáo.")
	}
	d.Text = strings.Join(strings.Fields(d.Text), " ")
	if n := utf8.RuneCountInString(d.Text); n < 1 || n > 100 {
		return adsInvalid("Hãy viết nội dung quảng cáo, tối đa 100 ký tự.")
	}
	if ct := http.DetectContentType(d.Image); ct != "image/jpeg" && ct != "image/png" {
		return adsInvalid("Chưa có ảnh bìa của video. Hãy chọn lại video.")
	}
	return nil
}

func adsSafeID(s string) bool {
	return s != "" && len(s) <= 80 && !strings.ContainsFunc(s, func(r rune) bool {
		return !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '_' || r == '-')
	})
}

// sendFile gửi một tệp kèm mã MD5 mà TikTok dùng để kiểm tra; không đọc cả tệp vào RAM.
func (t *tiktokAds) sendFile(ctx context.Context, path, cred, field, name string, fields map[string]string, file io.ReadSeeker, size int64, out any) error {
	sum := md5.New()
	if _, err := io.Copy(sum, file); err != nil {
		return &adsError{Msg: "Không đọc được tệp vừa chọn. Hãy thử lại."}
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return &adsError{Msg: "Không đọc được tệp vừa chọn. Hãy thử lại."}
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = w.WriteField(k, v)
	}
	_ = w.WriteField("upload_type", "UPLOAD_BY_FILE")
	_ = w.WriteField("file_name", name)
	_ = w.WriteField(strings.TrimSuffix(field, "_file")+"_signature", fmt.Sprintf("%x", sum.Sum(nil)))
	if _, err := w.CreateFormFile(field, name); err != nil {
		return err
	}
	head := bytes.Clone(buf.Bytes())
	buf.Reset()
	_ = w.Close()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tiktokAdsBase+path, io.MultiReader(bytes.NewReader(head), file, bytes.NewReader(buf.Bytes())))
	if err != nil {
		return err
	}
	req.ContentLength = int64(len(head)) + size + int64(buf.Len())
	req.Header.Set("Content-Type", w.FormDataContentType())
	return t.send(t.upload, req, tiktokToken(cred), out)
}

var tiktokVideoExt = map[string]bool{".mp4": true, ".mov": true, ".mpeg": true, ".avi": true}

func (h *AdsHandler) UploadVideo(c *gin.Context) {
	a, p, cred, ok := h.load(c)
	if !ok {
		return
	}
	t, ok := p.(*tiktokAds)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu không hợp lệ."})
		return
	}
	if !allowImport(uint(wsID(c))) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "Bạn thao tác quá nhanh, vui lòng thử lại sau ít phút."})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, tiktokMaxVideo+1<<20)
	if err := c.Request.ParseMultipartForm(4 << 20); err != nil { // phần vượt 4 MB nằm ở tệp tạm trên đĩa
		c.JSON(http.StatusBadRequest, gin.H{"error": "Không nhận được video. Video tối đa 100 MB."})
		return
	}
	defer c.Request.MultipartForm.RemoveAll()
	file, hdr, err := c.Request.FormFile("video")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Không nhận được video. Video tối đa 100 MB."})
		return
	}
	defer file.Close()
	ext := strings.ToLower(filepath.Ext(hdr.Filename))
	if !tiktokVideoExt[ext] || hdr.Size == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "TikTok chỉ nhận video MP4, MOV, MPEG hoặc AVI."})
		return
	}
	var r []struct {
		ID string `json:"video_id"`
	}
	// Tên phải khác nhau trong cùng tài khoản quảng cáo
	name := fmt.Sprintf("pagepilot-%d%s", time.Now().UnixNano(), ext)
	err = t.sendFile(c.Request.Context(), "/file/video/ad/upload/", cred, "video_file", name, map[string]string{"advertiser_id": a.ExternalID}, file, hdr.Size, &r)
	if err == nil && (len(r) == 0 || !adsSafeID(r[0].ID)) {
		err = &adsError{Msg: "TikTok không nhận video này. Hãy thử video khác."}
	}
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"video_id": r[0].ID})
}

// create: ảnh bìa được gửi TRƯỚC khi có chiến dịch, nên ảnh sai thì không có gì phải dọn.
func (t *tiktokAds) create(ctx context.Context, a models.AdAccount, cred string, d adsDraft) (string, error) {
	token, adv := tiktokToken(cred), a.ExternalID
	id := tiktokIdentityRe.FindStringSubmatch(d.Identity)
	before := func(err error) error { // lỗi khi chưa tạo chiến dịch nào
		var ae *adsError
		if errors.As(err, &ae) && ae.Code == "network" {
			return &adsError{Msg: "Mất kết nối khi đang gửi nội dung quảng cáo. Chưa có chiến dịch nào được tạo, hãy thử lại."}
		}
		return err
	}
	ad := map[string]any{"ad_name": d.Name, "ad_format": "SINGLE_VIDEO", "identity_type": id[1], "identity_id": id[2], "call_to_action": d.CTA,
		"landing_page_url": d.URL, "operation_status": "ENABLE"}
	if id[3] != "" {
		ad["identity_authorized_bc_id"] = id[3]
	}
	if d.PostID != "" {
		ad["tiktok_item_id"] = d.PostID
	} else {
		if id[1] == "CUSTOMIZED_USER" {
			list, err := t.identities(ctx, a, cred)
			if err != nil {
				return "", before(err)
			}
			for _, v := range list {
				if v.ID == d.Identity {
					ad["display_name"] = cutRunes(v.Name, 40)
				}
			}
		} else {
			ad["dark_post_status"] = "ON" // chỉ chạy quảng cáo, không đăng video lên trang cá nhân
		}
		var img struct {
			ID string `json:"image_id"`
		}
		name := fmt.Sprintf("pagepilot-%d.jpg", time.Now().UnixNano())
		if err := t.sendFile(ctx, "/file/image/ad/upload/", cred, "image_file", name, map[string]string{"advertiser_id": adv}, bytes.NewReader(d.Image), int64(len(d.Image)), &img); err != nil {
			return "", before(err)
		}
		ad["video_id"], ad["image_ids"], ad["ad_text"] = d.VideoID, []string{img.ID}, d.Text
	}

	const layout = "2006-01-02 15:04:05" // giờ UTC
	places := make([]string, len(d.Places))
	for i, p := range d.Places {
		places[i] = p.ID
	}
	set := map[string]any{"advertiser_id": adv, "adgroup_name": d.Name, "promotion_type": "WEBSITE", "placement_type": "PLACEMENT_TYPE_NORMAL", "placements": []string{"PLACEMENT_TIKTOK"},
		"location_ids": places, "age_groups": tiktokAgeGroups(d.AgeMin, d.AgeMax), "gender": map[string]string{"": "GENDER_UNLIMITED", "male": "GENDER_MALE", "female": "GENDER_FEMALE"}[d.Gender],
		"schedule_type": "SCHEDULE_FROM_NOW", "schedule_start_time": time.Now().UTC().Add(5 * time.Minute).Format(layout), "bid_type": "BID_TYPE_NO_BID", "pacing": "PACING_MODE_SMOOTH",
		"optimization_goal": "CLICK", "billing_event": "CPC", "operation_status": "ENABLE"}
	if d.EndDate != "" {
		end, _ := time.ParseInLocation(adDateLayout, d.EndDate, adsZone(a))
		set["schedule_type"], set["schedule_end_time"] = "SCHEDULE_START_END", end.AddDate(0, 0, 1).Add(-time.Second).UTC().Format(layout)
	}
	objective := "TRAFFIC"
	if d.Goal == "sales" {
		objective = "WEB_CONVERSIONS"
		set["optimization_goal"], set["billing_event"], set["pixel_id"], set["optimization_event"] = "CONVERT", "OCPM", d.PixelID, "SHOPPING" // SHOPPING = đã thanh toán
	}

	var camp struct {
		ID string `json:"campaign_id"`
	}
	err := t.call(ctx, "/campaign/create/", token, nil, map[string]any{"advertiser_id": adv, "request_id": strconv.FormatInt(time.Now().UnixNano(), 10), "campaign_name": d.Name,
		"objective_type": objective, "budget_mode": "BUDGET_MODE_DYNAMIC_DAILY_BUDGET", "budget": d.Budget, "budget_optimize_on": true, "operation_status": "DISABLE"}, &camp)
	if err != nil {
		return "", err
	}
	if !adsIDRe.MatchString(camp.ID) {
		return "", &adsError{Msg: "TikTok không xác nhận đã tạo. Hãy bấm Làm mới để kiểm tra."}
	}
	var grp struct {
		ID string `json:"adgroup_id"`
	}
	set["campaign_id"] = camp.ID
	if err = t.call(ctx, "/adgroup/create/", token, nil, set, &grp); err == nil {
		err = t.call(ctx, "/ad/create/", token, nil, map[string]any{"advertiser_id": adv, "adgroup_id": grp.ID, "creatives": []any{ad}}, nil)
	}
	if err == nil {
		return camp.ID, nil
	}
	// Hỏng giữa chừng: xoá chiến dịch vừa tạo để không để lại bản dở dang
	clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if t.remove(clean, a, cred, "campaign", camp.ID) != nil {
		return camp.ID, &adsError{Msg: "Chưa tạo xong: " + err.Error() + " Chiến dịch dở dang vẫn còn, đang ở trạng thái tắt. Hãy xoá nó trong danh sách rồi tạo lại."}
	}
	var ae *adsError
	if errors.As(err, &ae) && ae.Code == "network" {
		return "", &adsError{Msg: "Mất kết nối khi đang tạo. Phần dở dang đã được xoá, hãy thử lại."}
	}
	return "", err
}
