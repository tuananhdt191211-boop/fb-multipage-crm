package handlers

// Danh mục sản phẩm (giai đoạn 4). Mỗi website có nhiều danh mục; một sản phẩm có thể thuộc nhiều danh mục.
//   - Danh mục là dữ liệu "sống" như sản phẩm (không qua bản nháp / xuất bản); trang công khai /c/<đường-dẫn> do giao diện dựng từ
//     danh sách sản phẩm đã tải ở trang chủ (mỗi sản phẩm mang category_ids), nên không cần API riêng cho từng danh mục.
//   - Liên kết tới danh mục trong section / menu viết dạng category:<id> (theo id, nên đổi đường dẫn không làm gãy liên kết).
//   - Chỉ danh mục đang hiện và có sản phẩm đang bán mới vào sơ đồ trang (sitemap).

import (
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"fb-multipage-crm/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	maxCategoriesPerSite = 100
	maxCategoryNameRunes = 120
	maxCategoryDescRunes = 2000
	maxCategoryProducts  = 2000
)

var categoryLinkRe = regexp.MustCompile(`^[0-9]{1,10}$`)

func migrateCategories(db *gorm.DB) {
	_ = db.AutoMigrate(&models.ProductCategory{}, &models.ProductCategoryLink{})
}

func validateCategorySlug(slug string) string {
	switch {
	case slug == "" || len(slug) > 80:
		return "Đường dẫn danh mục dài 1–80 ký tự."
	case !pageSlugRe.MatchString(slug):
		return "Đường dẫn danh mục chỉ gồm chữ thường không dấu, số và dấu gạch ngang."
	}
	return ""
}

func (h *StorefrontHandler) categorySlugTaken(siteID uint, slug string, exceptID uint) bool {
	var n int64
	h.DB.Model(&models.ProductCategory{}).Where("storefront_id = ? AND slug = ? AND id <> ?", siteID, slug, exceptID).Count(&n)
	return n > 0
}

func (h *StorefrontHandler) uniqueCategorySlug(siteID uint, base string, exceptID uint) string {
	if base == "" {
		base = "danh-muc"
	}
	slug := base
	for i := 2; h.categorySlugTaken(siteID, slug, exceptID); i++ {
		slug = base + "-" + strconv.Itoa(i)
		if i > 500 {
			break
		}
	}
	return slug
}

// plainLine: chữ thuần một dòng (bỏ thẻ HTML, gộp khoảng trắng), cắt n ký tự
func plainLine(s string, n int) string { return oneLine(s, n) }

// plainText: chữ thuần nhiều dòng (giữ xuống dòng), cắt n ký tự
func plainText(s string, n int) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	s = strings.Map(func(r rune) rune {
		if r < 32 && r != '\n' {
			return -1
		}
		return r
	}, s)
	return cutRunes(strings.TrimSpace(s), n)
}

type adminCategory struct {
	models.ProductCategory
	ProductIDs []uint `json:"product_ids"`
}

func (h *StorefrontHandler) adminCategories(sf *models.Storefront) []adminCategory {
	var cats []models.ProductCategory
	h.DB.Where("storefront_id = ?", sf.ID).Order("position ASC, id ASC").Find(&cats)
	type row struct{ CategoryID, ProductID uint }
	var rows []row
	h.DB.Table("product_category_links AS l").
		Select("l.category_id AS category_id, l.product_id AS product_id").
		Joins("JOIN products p ON p.id = l.product_id").
		Where("p.storefront_id = ?", sf.ID).Order("p.sort_order ASC, p.id ASC").Scan(&rows)
	byCat := map[uint][]uint{}
	for _, r := range rows {
		byCat[r.CategoryID] = append(byCat[r.CategoryID], r.ProductID)
	}
	out := make([]adminCategory, 0, len(cats))
	for _, c := range cats {
		ids := byCat[c.ID]
		if ids == nil {
			ids = []uint{}
		}
		out = append(out, adminCategory{ProductCategory: c, ProductIDs: ids})
	}
	return out
}

// ListCategories GET /api/v1/storefront/sites/:id/categories
func (h *StorefrontHandler) ListCategories(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, gin.H{"categories": h.adminCategories(sf), "max_categories": maxCategoriesPerSite})
}

type categoryReq struct {
	Name        *string `json:"name"`
	Slug        *string `json:"slug"`
	Description *string `json:"description"`
	ImageURL    *string `json:"image_url"`
	IsActive    *bool   `json:"is_active"`
}

func (h *StorefrontHandler) loadOwnedCategory(c *gin.Context, sf *models.Storefront) (models.ProductCategory, bool) {
	id, err := strconv.Atoi(c.Param("cid"))
	var cat models.ProductCategory
	if err != nil || id <= 0 || h.DB.Where("id = ? AND storefront_id = ?", id, sf.ID).Limit(1).Find(&cat).RowsAffected == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Không tìm thấy danh mục."})
		return cat, false
	}
	return cat, true
}

// CreateCategory POST /api/v1/storefront/sites/:id/categories
func (h *StorefrontHandler) CreateCategory(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	var req categoryReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu danh mục không hợp lệ."})
		return
	}
	name := ""
	if req.Name != nil {
		name = plainLine(*req.Name, maxCategoryNameRunes)
	}
	if name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Tên danh mục là bắt buộc."})
		return
	}
	var count int64
	h.DB.Model(&models.ProductCategory{}).Where("storefront_id = ?", sf.ID).Count(&count)
	if count >= maxCategoriesPerSite {
		c.JSON(http.StatusForbidden, gin.H{"error": "Đã đạt số danh mục tối đa của website."})
		return
	}
	slug := ""
	if req.Slug != nil {
		slug = strings.ToLower(strings.TrimSpace(*req.Slug))
	}
	if slug == "" {
		slug = h.uniqueCategorySlug(sf.ID, slugify(name), 0)
	} else {
		if msg := validateCategorySlug(slug); msg != "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": msg})
			return
		}
		if h.categorySlugTaken(sf.ID, slug, 0) {
			c.JSON(http.StatusConflict, gin.H{"error": "Đường dẫn danh mục đã có."})
			return
		}
	}
	var maxPos struct{ P int }
	h.DB.Model(&models.ProductCategory{}).Select("COALESCE(MAX(position), -1) AS p").Where("storefront_id = ?", sf.ID).Scan(&maxPos)
	cat := models.ProductCategory{StorefrontID: sf.ID, UserID: sf.UserID, Slug: slug, Name: name, Position: maxPos.P + 1, IsActive: true}
	if req.Description != nil {
		cat.Description = plainText(*req.Description, maxCategoryDescRunes)
	}
	if req.ImageURL != nil {
		cat.ImageURL = safeMediaURL(*req.ImageURL)
	}
	if req.IsActive != nil {
		cat.IsActive = *req.IsActive
	}
	if err := h.DB.Create(&cat).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Tạo danh mục thất bại."})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"category": adminCategory{ProductCategory: cat, ProductIDs: []uint{}}})
}

// UpdateCategory PATCH /api/v1/storefront/sites/:id/categories/:cid
func (h *StorefrontHandler) UpdateCategory(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	cat, ok := h.loadOwnedCategory(c, sf)
	if !ok {
		return
	}
	var req categoryReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu danh mục không hợp lệ."})
		return
	}
	if req.Name != nil {
		name := plainLine(*req.Name, maxCategoryNameRunes)
		if name == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Tên danh mục là bắt buộc."})
			return
		}
		cat.Name = name
	}
	if req.Slug != nil {
		slug := strings.ToLower(strings.TrimSpace(*req.Slug))
		if msg := validateCategorySlug(slug); msg != "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": msg})
			return
		}
		if h.categorySlugTaken(sf.ID, slug, cat.ID) {
			c.JSON(http.StatusConflict, gin.H{"error": "Đường dẫn danh mục đã có."})
			return
		}
		cat.Slug = slug
	}
	if req.Description != nil {
		cat.Description = plainText(*req.Description, maxCategoryDescRunes)
	}
	if req.ImageURL != nil {
		cat.ImageURL = safeMediaURL(*req.ImageURL)
	}
	if req.IsActive != nil {
		cat.IsActive = *req.IsActive
	}
	if err := h.DB.Save(&cat).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Lưu danh mục thất bại."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"category": cat})
}

// DeleteCategory DELETE /api/v1/storefront/sites/:id/categories/:cid (sản phẩm trong danh mục không bị xoá)
func (h *StorefrontHandler) DeleteCategory(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	cat, ok := h.loadOwnedCategory(c, sf)
	if !ok {
		return
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("category_id = ?", cat.ID).Delete(&models.ProductCategoryLink{}).Error; err != nil {
			return err
		}
		return tx.Delete(&cat).Error
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Xoá danh mục thất bại."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Đã xoá danh mục."})
}

// ReorderCategories PUT /api/v1/storefront/sites/:id/categories/order {ids:[...]}
func (h *StorefrontHandler) ReorderCategories(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	var req struct {
		IDs []uint `json:"ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.IDs) > maxCategoriesPerSite {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu danh mục không hợp lệ."})
		return
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		for i, id := range req.IDs {
			if err := tx.Model(&models.ProductCategory{}).Where("id = ? AND storefront_id = ?", id, sf.ID).Update("position", i).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Lưu thứ tự danh mục thất bại."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"categories": h.adminCategories(sf)})
}

// uniqueIDs bỏ id trùng / bằng 0, giữ thứ tự
func uniqueIDs(in []uint) []uint {
	seen := map[uint]bool{}
	out := make([]uint, 0, len(in))
	for _, id := range in {
		if id != 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// SetCategoryProducts PUT /api/v1/storefront/sites/:id/categories/:cid/products {product_ids:[...]} — thay toàn bộ sản phẩm của danh mục
func (h *StorefrontHandler) SetCategoryProducts(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	cat, ok := h.loadOwnedCategory(c, sf)
	if !ok {
		return
	}
	var req struct {
		ProductIDs []uint `json:"product_ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.ProductIDs) > maxCategoryProducts {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu danh mục không hợp lệ."})
		return
	}
	ids := uniqueIDs(req.ProductIDs)
	if len(ids) > 0 {
		var n int64
		h.DB.Model(&models.Product{}).Where("storefront_id = ? AND id IN ?", sf.ID, ids).Count(&n)
		if int(n) != len(ids) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Có sản phẩm không thuộc website này."})
			return
		}
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("category_id = ?", cat.ID).Delete(&models.ProductCategoryLink{}).Error; err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		links := make([]models.ProductCategoryLink, 0, len(ids))
		for _, id := range ids {
			links = append(links, models.ProductCategoryLink{ProductID: id, CategoryID: cat.ID})
		}
		return tx.Create(&links).Error
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Lưu danh mục thất bại."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"categories": h.adminCategories(sf)})
}

// SetProductCategories PUT /api/v1/storefront/sites/:id/products/:pid/categories {category_ids:[...]} — thay toàn bộ danh mục của sản phẩm
func (h *StorefrontHandler) SetProductCategories(c *gin.Context) {
	sf, ok := h.loadOwned(c)
	if !ok {
		return
	}
	pid, err := strconv.Atoi(c.Param("pid"))
	var p models.Product
	if err != nil || pid <= 0 || h.DB.Select("id").Where("id = ? AND storefront_id = ?", pid, sf.ID).Limit(1).Find(&p).RowsAffected == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Không tìm thấy sản phẩm."})
		return
	}
	var req struct {
		CategoryIDs []uint `json:"category_ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.CategoryIDs) > maxCategoriesPerSite {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu danh mục không hợp lệ."})
		return
	}
	ids := uniqueIDs(req.CategoryIDs)
	if len(ids) > 0 {
		var n int64
		h.DB.Model(&models.ProductCategory{}).Where("storefront_id = ? AND id IN ?", sf.ID, ids).Count(&n)
		if int(n) != len(ids) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Có danh mục không thuộc website này."})
			return
		}
	}
	err = h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("product_id = ?", p.ID).Delete(&models.ProductCategoryLink{}).Error; err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		links := make([]models.ProductCategoryLink, 0, len(ids))
		for _, id := range ids {
			links = append(links, models.ProductCategoryLink{ProductID: p.ID, CategoryID: id})
		}
		return tx.Create(&links).Error
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Lưu danh mục của sản phẩm thất bại."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"categories": h.adminCategories(sf)})
}

// deleteSiteCategories dọn danh mục (và liên kết) của một website — gọi khi xoá website
func (h *StorefrontHandler) deleteSiteCategories(siteID uint) {
	h.DB.Exec("DELETE FROM product_category_links WHERE category_id IN (SELECT id FROM product_categories WHERE storefront_id = ?)", siteID)
	h.DB.Where("storefront_id = ?", siteID).Delete(&models.ProductCategory{})
}

// ----------------------------------------------------------------- Công khai

// publicCategories: danh mục đang hiện (kèm số sản phẩm đang bán) + với mỗi sản phẩm, id các danh mục đang hiện của nó.
// activeProducts: id các sản phẩm đang bán của website.
func (h *StorefrontHandler) publicCategories(siteID uint, activeProducts map[uint]bool) ([]gin.H, map[uint][]uint) {
	var cats []models.ProductCategory
	h.DB.Where("storefront_id = ? AND is_active = ?", siteID, true).Order("position ASC, id ASC").Find(&cats)
	out := make([]gin.H, 0, len(cats))
	byProduct := map[uint][]uint{}
	if len(cats) == 0 {
		return out, byProduct
	}
	ids := make([]uint, len(cats))
	for i, c := range cats {
		ids[i] = c.ID
	}
	var links []models.ProductCategoryLink
	h.DB.Where("category_id IN ?", ids).Find(&links)
	count := map[uint]int{}
	for _, l := range links {
		if !activeProducts[l.ProductID] {
			continue
		}
		count[l.CategoryID]++
		byProduct[l.ProductID] = append(byProduct[l.ProductID], l.CategoryID)
	}
	for _, c := range cats {
		out = append(out, gin.H{"id": c.ID, "slug": c.Slug, "name": c.Name, "description": c.Description, "image_url": c.ImageURL, "count": count[c.ID]})
	}
	for pid := range byProduct {
		sort.Slice(byProduct[pid], func(i, j int) bool { return byProduct[pid][i] < byProduct[pid][j] })
	}
	return out, byProduct
}

// publicCategoryBySlug: danh mục đang hiện theo đường dẫn (cho SEO)
func (h *StorefrontHandler) publicCategoryBySlug(siteID uint, slug string) (models.ProductCategory, bool) {
	var cat models.ProductCategory
	ok := slug != "" && h.DB.Where("storefront_id = ? AND slug = ? AND is_active = ?", siteID, slug, true).Limit(1).Find(&cat).RowsAffected > 0
	return cat, ok
}

// sitemapCategories: danh mục đang hiện có ít nhất một sản phẩm đang bán
func (h *StorefrontHandler) sitemapCategories(siteID uint) []models.ProductCategory {
	var cats []models.ProductCategory
	h.DB.Raw(`SELECT c.* FROM product_categories c
		WHERE c.storefront_id = ? AND c.is_active = ?
		AND EXISTS (SELECT 1 FROM product_category_links l JOIN products p ON p.id = l.product_id WHERE l.category_id = c.id AND p.is_active = ?)
		ORDER BY c.position ASC, c.id ASC`, siteID, true, true).Scan(&cats)
	return cats
}

// safeCategoryLink: "category:<id>" hợp lệ → dạng chuẩn, ngược lại "" (dùng trong safeLink)
func safeCategoryLink(v string) string {
	id := strings.TrimLeft(strings.TrimSpace(v[len("category:"):]), "0")
	if id != "" && categoryLinkRe.MatchString(id) {
		return "category:" + id
	}
	return ""
}
