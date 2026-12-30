package handlers

// Đọc / ghi bảng tính dùng chung: file Excel (.xlsx), CSV và link Google Sheet (docs/sheet-import-export.md).
//   - Đọc: luôn trả về lưới chữ [][]string; ô SỐ trong Excel được viết lại thành số thuần ("120000") để không nhầm với chữ "120.000".
//   - Ghi: file .xlsx thật; ô chữ luôn là chữ (không bao giờ thành công thức, số điện thoại không mất số 0 đầu).

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"fb-multipage-crm/internal/models"

	"github.com/gin-gonic/gin"
	"github.com/xuri/excelize/v2"
	"golang.org/x/text/unicode/norm"
)

const (
	maxSheetFileBytes  = 8 << 20
	maxSheetUnzipBytes = 40 << 20 // chống "bom nén": file nhỏ nhưng bung ra rất lớn
	maxSheetRows       = 2000
	maxSheetScanRows   = 20000 // số dòng tối đa đi qua (file hay có hàng nghìn dòng trống phía dưới)
	maxSheetCols       = 80
	maxExcelCell       = 32767 // giới hạn của Excel cho một ô (tính theo UTF-16)
	maxExportRows      = 20000
	xlsxMime           = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
)

// googleSheetBase, sheetFetchClient: biến để test trỏ tới máy chủ giả
var (
	googleSheetBase  = "https://docs.google.com"
	sheetFetchClient = func() *http.Client { return newSafeHTTPClient(30 * time.Second) }
)

// ----------------------------------------------------------------- Đọc

type sheetData struct {
	Rows      [][]string
	Sheets    []string // tên các trang tính (chỉ file Excel)
	Sheet     string   // trang tính đang đọc
	Truncated bool     // còn dòng phía sau chưa đọc
}

func blankRow(row []string) bool {
	for _, v := range row {
		if v != "" {
			return false
		}
	}
	return true
}

// addRow dọn chữ trong ô rồi thêm dòng (giữ dòng trống ở giữa để số dòng báo cho người dùng khớp với file Excel). false = đã đủ dòng.
func (d *sheetData) addRow(row []string, filled *int) bool {
	if len(row) > maxSheetCols {
		row = row[:maxSheetCols]
	}
	out := make([]string, len(row))
	for i, v := range row {
		out[i] = strings.TrimSpace(strings.ReplaceAll(norm.NFC.String(v), "\u00a0", " "))
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	if len(out) > 0 {
		if *filled > maxSheetRows { // dòng tiêu đề + maxSheetRows dòng dữ liệu
			d.Truncated = true
			return false
		}
		*filled++
	}
	d.Rows = append(d.Rows, out)
	return len(d.Rows) < maxSheetScanRows
}

func (d *sheetData) trimTail() {
	for len(d.Rows) > 0 && blankRow(d.Rows[len(d.Rows)-1]) {
		d.Rows = d.Rows[:len(d.Rows)-1]
	}
}

// readSheetFile nhận nội dung file và tự nhận dạng Excel / CSV. sheet = tên trang tính muốn đọc (rỗng = trang đầu tiên có dữ liệu).
func readSheetFile(data []byte, sheet string) (*sheetData, error) {
	switch {
	case len(data) == 0:
		return nil, errors.New("File trống.")
	case bytes.HasPrefix(data, []byte("PK")):
		return readXLSX(data, sheet)
	case bytes.HasPrefix(data, []byte{0xD0, 0xCF, 0x11, 0xE0}):
		return nil, errors.New("Đây là file Excel đời cũ (.xls) hoặc file có mật khẩu. Hãy mở bằng Excel rồi lưu lại dạng .xlsx không đặt mật khẩu.")
	}
	return readCSV(data)
}

func readCSV(data []byte) (*sheetData, error) {
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return nil, errors.New("Không đọc được file này. Hãy dùng file .xlsx, hoặc lưu CSV dạng \"CSV UTF-8\".")
	}
	text := strings.TrimPrefix(string(data), bomChar)
	if strings.TrimSpace(text) == "" {
		return nil, errors.New("File trống.")
	}
	first, _, _ := strings.Cut(strings.TrimLeft(text, "\r\n"), "\n")
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = csvDelimiter(first)
	r.LazyQuotes = true
	r.FieldsPerRecord = -1
	d, filled := &sheetData{}, 0
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("Không đọc được file CSV: %s", shortErr(err))
		}
		if !d.addRow(row, &filled) {
			break
		}
	}
	d.trimTail()
	return d, nil
}

// ambiguousNumRe: số thực / số dạng 8.93E+12 trong Excel — phải biết ô là SỐ hay CHỮ mới hiểu đúng ("120.000" gõ dạng chữ là 120 nghìn)
var ambiguousNumRe = regexp.MustCompile(`^-?\d+(\.\d+)?([eE][+-]?\d+)?$`)

func plainNumber(v string) string {
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || math.IsInf(f, 0) || math.IsNaN(f) || math.Abs(f) >= 1e15 {
		return v
	}
	if r := math.Round(f); math.Abs(f-r) < 1e-6 {
		return strconv.FormatFloat(r, 'f', 0, 64)
	}
	return strconv.FormatFloat(f, 'f', 2, 64) // luôn 2 số lẻ nên không bao giờ giống dấu phân cách hàng nghìn
}

func readXLSX(data []byte, want string) (d *sheetData, err error) {
	bad := errors.New("Không mở được file Excel. File có thể bị hỏng hoặc có mật khẩu.")
	defer func() { // file cố tình làm hỏng không được phép làm sập máy chủ
		if recover() != nil {
			d, err = nil, bad
		}
	}()
	f, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{RawCellValue: true, UnzipSizeLimit: maxSheetUnzipBytes, UnzipXMLSizeLimit: maxSheetUnzipBytes})
	if err != nil {
		if strings.Contains(err.Error(), "size") {
			return nil, errors.New("File Excel quá nặng (thường do chèn nhiều ảnh vào ô). Hãy xoá ảnh chèn trong file, thay bằng link ảnh.")
		}
		return nil, bad
	}
	defer f.Close()

	names := f.GetSheetList()
	order := names
	if want != "" {
		order = nil
		for _, n := range names {
			if n == want {
				order = []string{n}
			}
		}
		if order == nil {
			return nil, errors.New("Không tìm thấy trang tính đã chọn trong file.")
		}
	}
	for _, name := range order {
		d = &sheetData{Sheets: names, Sheet: name}
		rows, rerr := f.Rows(name)
		if rerr != nil {
			continue // trang biểu đồ: không có ô
		}
		filled := 0
		for rows.Next() {
			cols, cerr := rows.Columns()
			if cerr != nil {
				_ = rows.Close()
				return nil, bad
			}
			for ci, v := range cols {
				if ci >= maxSheetCols || !strings.ContainsAny(v, ".eE") || !ambiguousNumRe.MatchString(v) {
					continue
				}
				ref, _ := excelize.CoordinatesToCellName(ci+1, len(d.Rows)+1)
				if t, terr := f.GetCellType(name, ref); terr == nil && (t == excelize.CellTypeUnset || t == excelize.CellTypeNumber) {
					cols[ci] = plainNumber(v)
				}
			}
			if !d.addRow(cols, &filled) {
				break
			}
		}
		_ = rows.Close()
		d.trimTail()
		if len(d.Rows) > 0 {
			return d, nil
		}
	}
	return nil, errors.New("Trang tính không có dữ liệu.")
}

// ----------------------------------------------------------------- Google Sheet

var (
	gsheetPubRe = regexp.MustCompile(`^/spreadsheets/(?:u/\d+/)?d/e/([A-Za-z0-9_-]{20,200})(?:/|$)`)
	gsheetIDRe  = regexp.MustCompile(`^/spreadsheets/(?:u/\d+/)?d/([A-Za-z0-9_-]{20,200})(?:/|$)`)
	digitsRe    = regexp.MustCompile(`^\d{1,20}$`)
)

// googleSheetCSVURL đổi link người dùng dán thành link tải CSV của đúng trang tính đang mở (gid trong link).
func googleSheetCSVURL(raw string) (string, error) {
	bad := errors.New("Link không phải Google Sheet. Hãy dán link dạng https://docs.google.com/spreadsheets/d/...")
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || !strings.EqualFold(u.Hostname(), "docs.google.com") {
		return "", bad
	}
	gid := u.Query().Get("gid")
	if frag, ferr := url.ParseQuery(strings.TrimPrefix(u.Fragment, "?")); ferr == nil && frag.Get("gid") != "" {
		gid = frag.Get("gid")
	}
	if !digitsRe.MatchString(gid) {
		gid = ""
	}
	q := url.Values{}
	var path string
	if m := gsheetPubRe.FindStringSubmatch(u.Path); m != nil {
		path = "/spreadsheets/d/e/" + m[1] + "/pub"
		q.Set("output", "csv")
		if gid != "" {
			q.Set("single", "true")
		}
	} else if m := gsheetIDRe.FindStringSubmatch(u.Path); m != nil {
		path = "/spreadsheets/d/" + m[1] + "/export"
		q.Set("format", "csv")
	} else {
		return "", bad
	}
	if gid != "" {
		q.Set("gid", gid)
	}
	return googleSheetBase + path + "?" + q.Encode(), nil
}

func fetchGoogleSheet(raw string) (*sheetData, error) {
	link, err := googleSheetCSVURL(raw)
	if err != nil {
		return nil, err
	}
	private := errors.New("Google Sheet này đang để riêng tư. Trong Google Sheet bấm Chia sẻ, chọn \"Bất kỳ ai có đường liên kết\" ở quyền Người xem rồi thử lại. Hoặc tải file về dạng .xlsx và chọn file.")
	data, ctype, final, err := fetchLimited(sheetFetchClient(), link, maxSheetFileBytes, nil)
	if err != nil {
		switch msg := err.Error(); {
		case strings.Contains(msg, "HTTP 401"), strings.Contains(msg, "HTTP 403"):
			return nil, private
		case strings.Contains(msg, "HTTP 404"), strings.Contains(msg, "HTTP 400"):
			return nil, errors.New("Không tìm thấy Google Sheet hoặc trang tính trong link. Hãy mở lại sheet và sao chép link mới.")
		case strings.Contains(msg, "quá lớn"):
			return nil, errors.New("Google Sheet quá lớn (tối đa 8 MB).")
		}
		return nil, errors.New("Không tải được Google Sheet, vui lòng thử lại sau ít phút.")
	}
	// Sheet riêng tư: Google chuyển sang trang đăng nhập (HTTP 200 nhưng là HTML)
	if strings.Contains(strings.ToLower(ctype), "text/html") || strings.Contains(final, "accounts.google.com") {
		return nil, private
	}
	d, err := readCSV(data)
	if err == nil && len(d.Rows) == 0 {
		return nil, errors.New("Trang tính không có dữ liệu.")
	}
	return d, err
}

// ----------------------------------------------------------------- Ghi Excel

type xlsxCol struct {
	Title string
	Width float64
}

type xlsxSheet struct {
	Name string
	Cols []xlsxCol
	Rows [][]any // string, số, time.Time / *time.Time (hiện theo giờ Việt Nam)
}

func excelLen(s string) int { return len(utf16.Encode([]rune(s))) }

// clipCell cắt chữ vừa một ô Excel
func clipCell(s string) string {
	if len(s) <= maxExcelCell || excelLen(s) <= maxExcelCell {
		return s
	}
	return truncRunes(s, maxExcelCell/2-1) + "…"
}

func buildXLSX(sheets []xlsxSheet) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	head, err := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"059669"}},
		Alignment: &excelize.Alignment{Vertical: "center"},
	})
	if err != nil {
		return nil, err
	}
	dateFmt := "dd/mm/yyyy hh:mm"
	date, err := f.NewStyle(&excelize.Style{CustomNumFmt: &dateFmt})
	if err != nil {
		return nil, err
	}
	money, err := f.NewStyle(&excelize.Style{NumFmt: 3}) // #,##0
	if err != nil {
		return nil, err
	}
	for i, s := range sheets {
		if i == 0 {
			err = f.SetSheetName("Sheet1", s.Name)
		} else {
			_, err = f.NewSheet(s.Name)
		}
		if err != nil {
			return nil, err
		}
		sw, err := f.NewStreamWriter(s.Name)
		if err != nil {
			return nil, err
		}
		titles := make([]any, len(s.Cols))
		for ci, col := range s.Cols {
			if err := sw.SetColWidth(ci+1, ci+1, col.Width); err != nil {
				return nil, err
			}
			titles[ci] = excelize.Cell{StyleID: head, Value: col.Title}
		}
		if err := sw.SetPanes(&excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}); err != nil {
			return nil, err
		}
		if err := sw.SetRow("A1", titles, excelize.RowOpts{Height: 22}); err != nil {
			return nil, err
		}
		for ri, row := range s.Rows {
			out := make([]any, len(row))
			for ci, v := range row {
				switch t := v.(type) {
				case string:
					out[ci] = clipCell(t)
				case int64: // số tiền
					out[ci] = excelize.Cell{StyleID: money, Value: t}
				case time.Time:
					out[ci] = excelize.Cell{StyleID: date, Value: t.In(vnLocation)}
				case *time.Time:
					if t != nil {
						out[ci] = excelize.Cell{StyleID: date, Value: t.In(vnLocation)}
					}
				default:
					out[ci] = v
				}
			}
			ref, _ := excelize.CoordinatesToCellName(1, ri+2)
			if err := sw.SetRow(ref, out); err != nil {
				return nil, err
			}
		}
		if err := sw.Flush(); err != nil {
			return nil, err
		}
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func sendXLSX(c *gin.Context, name string, sheets []xlsxSheet) {
	data, err := buildXLSX(sheets)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Tạo file Excel thất bại."})
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-%s.xlsx"`, name, time.Now().In(vnLocation).Format("2006-01-02")))
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, xlsxMime, data)
}

// ----------------------------------------------------------------- Xuất đơn hàng, email đăng ký, khách trong Hộp thư

var (
	orderStatusVi = map[string]string{"new": "Mới", "confirmed": "Đã xác nhận", "shipping": "Đang giao", "completed": "Hoàn thành", "cancelled": "Đã huỷ"}
	payStatusVi   = map[string]string{"unpaid": "Chưa thu tiền", "pending": "Chờ thanh toán", "paid": "Đã thanh toán", "failed": "Thanh toán lỗi"}
	payMethodVi   = map[string]string{"cod": "COD", "vnpay": "VNPay", "paypal": "PayPal", "stripe": "Thẻ QT (Stripe)", "zelle": "Zelle", "venmo": "Venmo", "check": "Check"}
	leadStatusVi  = map[string]string{"new": "Khách mới", "hesitant": "Phân vân", "closed": "Chốt đơn", "follow_up": "Chăm lại"}
)

func labelOr(m map[string]string, k string) string {
	if v, ok := m[k]; ok {
		return v
	}
	return k
}

// ExportOrders GET /api/v1/storefront/sites/:id/orders/export?status=&q= — cùng bộ lọc với danh sách đơn.
// Hai trang tính: mỗi dòng một đơn, và mỗi dòng một món hàng trong đơn.
func (h *StorefrontHandler) ExportOrders(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	var list []ShopOrder
	if err := h.orderListQuery(c, sf.ID).Order("id DESC").Limit(maxExportRows).Find(&list).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Không tải được đơn hàng."})
		return
	}
	orders := xlsxSheet{Name: "Đơn hàng", Cols: []xlsxCol{
		{"Mã đơn", 18}, {"Thời gian", 17}, {"Trạng thái", 14}, {"Khách hàng", 22}, {"Số điện thoại", 15}, {"Email", 24}, {"Địa chỉ", 40}, {"Ghi chú", 28},
		{"Sản phẩm", 50}, {"Tiền hàng", 14}, {"Mã giảm giá", 14}, {"Giảm giá", 12}, {"Phí ship", 12}, {"Tổng tiền", 14},
		{"Thanh toán", 16}, {"Tình trạng thanh toán", 20}, {"Ngày thanh toán", 17}, {"Người chuyển tiền", 20},
	}}
	lines := xlsxSheet{Name: "Chi tiết sản phẩm", Cols: []xlsxCol{
		{"Mã đơn", 18}, {"Thời gian", 17}, {"Trạng thái", 14}, {"Khách hàng", 22}, {"Số điện thoại", 15}, {"Sản phẩm", 44}, {"Phân loại", 18}, {"SKU", 16}, {"Đơn giá", 14}, {"Số lượng", 10}, {"Thành tiền", 14},
	}}
	for _, o := range list {
		items := make([]string, 0, len(o.Items))
		for _, it := range o.Items {
			name := it.Name
			if it.VariantTitle != "" {
				name += " (" + it.VariantTitle + ")"
			}
			items = append(items, fmt.Sprintf("%s x%d", name, it.Qty))
			lines.Rows = append(lines.Rows, []any{o.Code, o.CreatedAt, labelOr(orderStatusVi, o.Status), o.CustomerName, o.Phone, it.Name, it.VariantTitle, it.SKU, it.Price, it.Qty, it.LineTotal})
		}
		orders.Rows = append(orders.Rows, []any{
			o.Code, o.CreatedAt, labelOr(orderStatusVi, o.Status), o.CustomerName, o.Phone, o.Email, o.Address, o.Note,
			strings.Join(items, "\n"), o.Subtotal, o.DiscountCode, o.DiscountAmount, o.ShippingFee, o.Total,
			labelOr(payMethodVi, o.PaymentMethod), labelOr(payStatusVi, o.PaymentStatus), o.PaidAt, o.PayerName,
		})
	}
	sendXLSX(c, "don-hang", []xlsxSheet{orders, lines})
}

// ExportSubscribers GET /api/v1/storefront/sites/:id/subscribers/export
func (h *StorefrontHandler) ExportSubscribers(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	var list []SiteSubscriber
	if err := h.DB.Where("storefront_id = ?", sf.ID).Order("id DESC").Limit(maxExportRows).Find(&list).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Không tải được danh sách email."})
		return
	}
	s := xlsxSheet{Name: "Email đăng ký", Cols: []xlsxCol{{"Email", 36}, {"Ngày đăng ký", 18}}}
	for _, x := range list {
		s.Rows = append(s.Rows, []any{x.Email, x.CreatedAt})
	}
	sendXLSX(c, "email-dang-ky", []xlsxSheet{s})
}

// ExportConversations GET /api/v1/inbox/conversations/export?page_id=&q= — hồ sơ khách trong Hộp thư (không kèm nội dung cả cuộc trò chuyện).
// Dùng chung conversationQuery với danh sách nên nhân viên bị giới hạn chỉ xuất được khách được giao cho mình.
func (h *InboxHandler) ExportConversations(c *gin.Context) {
	ws := wsID(c)
	var list []conversationWithCRM
	if err := h.conversationQuery(c).Order("last_message_time DESC").Limit(maxExportRows).Find(&list).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Không thể tải danh sách hội thoại"})
		return
	}
	var tags []InboxTag
	h.DB.Where("workspace_id = ?", ws).Find(&tags)
	tagName := map[uint]string{}
	for _, t := range tags {
		tagName[t.ID] = t.Name
	}
	tagIDs := h.tagIDsByConversation(ws)
	var users []models.User
	h.DB.Where("id = ? OR owner_id = ?", ws, ws).Find(&users)
	userName := map[int64]string{}
	for _, u := range users {
		userName[u.ID] = u.FullName
	}

	s := xlsxSheet{Name: "Khách hàng", Cols: []xlsxCol{
		{"Tên khách", 24}, {"Số điện thoại", 15}, {"Địa chỉ", 36}, {"Trạng thái", 14}, {"Thẻ", 24}, {"Ghi chú chăm sóc", 40}, {"Hẹn chăm lại", 17},
		{"Người phụ trách", 20}, {"Fanpage", 26}, {"Tin nhắn cuối", 50}, {"Thời gian nhắn cuối", 18},
	}}
	for _, v := range list {
		names := []string{}
		for _, id := range tagIDs[v.ID] {
			names = append(names, tagName[id])
		}
		who := ""
		if v.AssignedUserID != nil {
			who = userName[int64(*v.AssignedUserID)]
		}
		lead := v.LeadStatus
		if lead == "" {
			lead = "new"
		}
		s.Rows = append(s.Rows, []any{v.CustomerName, v.CustomerPhone, v.CustomerAddress, labelOr(leadStatusVi, lead), strings.Join(names, ", "), v.CareNote, v.NextFollowUpAt,
			who, v.PageName, v.LastMessage, v.LastMessageTime})
	}
	sendXLSX(c, "khach-hang", []xlsxSheet{s})
}

// SheetConfig GET /api/v1/storefront/sheet-config và /api/v1/inbox/sheet-config
// Mã Client ID của Google là thông tin công khai; trình duyệt dùng nó để xin quyền tạo file trong Drive của chính người dùng (quyền drive.file).
func (h *StorefrontHandler) SheetConfig(c *gin.Context) {
	id := ""
	if h.Cfg != nil {
		id = strings.TrimSpace(h.Cfg.GoogleClientID)
	}
	c.JSON(http.StatusOK, gin.H{"google_client_id": id})
}
