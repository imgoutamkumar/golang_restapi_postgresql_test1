package repository

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/dto"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"gorm.io/gorm"
)

const (
	defaultPageLimit    = 10
	newArrivalDays      = -30
	newArrivalLimit     = 10
	statusActive        = "active"
	tableProductImages  = "product_images"
	tableVariantAttrs   = "variant_attributes"
	tableWishlistItems  = "wishlist_items wi"
)

// ProductQueryFilter groups pagination and filtering parameters to avoid parameter creep.
type ProductQueryFilter struct {
	Page     string
	Limit    string
	Search   string
	Brand    string
	MinPrice string
	MaxPrice string
	Discount string
}

// ProductRepository defines the interface for product-related database operations.
type ProductRepository interface {
	// Products
	CreateProduct(ctx context.Context, product *models.Product, variantAttrMap map[uuid.UUID][]uuid.UUID) error
	CreateNewProduct(ctx context.Context, product *models.Product) error
	GetAllProducts(ctx context.Context, userID *uuid.UUID, filters ProductQueryFilter) ([]dto.ProductResponse, int64, error)
	GetAllProductsForAdmin(ctx context.Context, userID *uuid.UUID, filters ProductQueryFilter) ([]dto.ProductResponse, int64, error)
	GetProductByUUID(ctx context.Context, id uuid.UUID) (*dto.ProductResponse, error)
	GetNewArrivals(ctx context.Context) ([]dto.ProductResponse, error)
	UpdateProduct(ctx context.Context, product *models.Product) error
	UpdateStock(ctx context.Context, tx *gorm.DB, productID uuid.UUID, qty int) error

	// Variants & Images
	GetImagesByProductID(ctx context.Context, productID string) ([]models.ProductImage, error)
	ReorderProductImages(ctx context.Context, req dto.ReorderProductImagesRequest) error
	GetVariantByID(ctx context.Context, productID, variantID string) (*dto.ProductVariantResponse, error)
	GetVariantByVariantID(ctx context.Context, variantID uuid.UUID) (*models.ProductVariant, error)
	UpdateVariant(ctx context.Context, variant *models.ProductVariant) error
	GetProductIDsFromVariantIDs(ctx context.Context, variantIDs []uuid.UUID) ([]uuid.UUID, error)

	// Categories & Brands
	CreateCategory(ctx context.Context, req dto.CreateCategoryRequest) error
	GetAllCategories(ctx context.Context) ([]models.Category, error)
	GetBrands(ctx context.Context) ([]models.Brand, error)
	CreateBrand(ctx context.Context, name string) error

	// Attributes
	CreateAttribute(ctx context.Context, name string) error
	CreateAttributeValue(ctx context.Context, req dto.CreateAttributeValueRequest, typeID uuid.UUID) error
	GetAttributeTypes(ctx context.Context) ([]models.AttributeType, error)
	GetAttributeValuesByAttributeID(ctx context.Context, attributeID uuid.UUID) ([]dto.AttributeValueResponse, error)
}

type productRepository struct {
	db *gorm.DB
}

// NewProductRepository creates a new instance of the product repository
func NewProductRepository(db *gorm.DB) ProductRepository {
	return &productRepository{db: db}
}

// ==========================================
// PRODUCTS
// ==========================================

func (r *productRepository) CreateProduct(ctx context.Context, product *models.Product, variantAttrMap map[uuid.UUID][]uuid.UUID) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Create product + variants + images
		if err := tx.Omit("Variants.AttributeValues.*").Create(product).Error; err != nil {
			return fmt.Errorf("failed to create product: %w", err)
		}

		type Pivot struct {
			VariantID        uuid.UUID `gorm:"type:uuid"`
			AttributeValueID uuid.UUID `gorm:"type:uuid"`
		}

		var pivots []Pivot
		for _, variant := range product.Variants {
			for _, attrID := range variantAttrMap[variant.ID] {
				pivots = append(pivots, Pivot{
					VariantID:        variant.ID,
					AttributeValueID: attrID,
				})
			}
		}

		if len(pivots) > 0 {
			if err := tx.Table(tableVariantAttrs).Create(&pivots).Error; err != nil {
				return fmt.Errorf("failed to insert variant attributes: %w", err)
			}
		}

		return nil
	})
}

func (r *productRepository) CreateNewProduct(ctx context.Context, product *models.Product) error {
	if err := r.db.WithContext(ctx).Omit("Variants.AttributeValues.*").Create(product).Error; err != nil {
		return fmt.Errorf("failed to create new product: %w", err)
	}
	return nil
}

func (r *productRepository) GetAllProducts(ctx context.Context, userID *uuid.UUID, filters ProductQueryFilter) ([]dto.ProductResponse, int64, error) {
	return r.getProductsHelper(ctx, userID, filters, false)
}

func (r *productRepository) GetAllProductsForAdmin(ctx context.Context, userID *uuid.UUID, filters ProductQueryFilter) ([]dto.ProductResponse, int64, error) {
	return r.getProductsHelper(ctx, userID, filters, true)
}

func (r *productRepository) getProductsHelper(ctx context.Context, userID *uuid.UUID, filters ProductQueryFilter, isAdmin bool) ([]dto.ProductResponse, int64, error) {
	var total int64
	query := r.db.WithContext(ctx).Model(&models.Product{}).
		Joins("LEFT JOIN brands ON brands.id = products.brand_id").
		Where("products.deleted_at IS NULL")

	query = applyProductFilters(query, filters.Search, filters.Brand)
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("failed to count products: %w", err)
	}

	offset, parsedLimit := getPagination(filters.Page, filters.Limit)

	var products []models.Product
	if err := query.Preload("Brand").
		Order("products.created_at DESC").
		Limit(parsedLimit).
		Offset(offset).
		Find(&products).Error; err != nil {
		return nil, 0, fmt.Errorf("failed to fetch products: %w", err)
	}

	if len(products) == 0 {
		return []dto.ProductResponse{}, total, nil
	}

	productIDs := extractProductIDs(products)
	variantQuery := r.db.WithContext(ctx).Where("product_id IN (?)", productIDs)

	if !isAdmin {
		variantQuery = variantQuery.Where("is_default = ?", true).
			Preload("Images", "is_primary = ?", true)
	} else {
		variantQuery = variantQuery.Preload("Images")
	}

	var variants []models.ProductVariant
	if err := variantQuery.Find(&variants).Error; err != nil {
		return nil, 0, fmt.Errorf("failed to fetch variants: %w", err)
	}

	wishlistMap := r.fetchWishlistMap(ctx, userID, productIDs)
	return buildProductResponses(products, variants, wishlistMap, isAdmin), total, nil
}

func (r *productRepository) GetProductByUUID(ctx context.Context, id uuid.UUID) (*dto.ProductResponse, error) {
	var product models.Product

	if err := r.db.WithContext(ctx).Preload("Brand").First(&product, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("product not found")
		}
		return nil, fmt.Errorf("failed to fetch product: %w", err)
	}

	var variants []models.ProductVariant
	if err := r.db.WithContext(ctx).
		Preload("Images", func(db *gorm.DB) *gorm.DB {
			return db.Where("deleted_at IS NULL").Order("sort_order ASC")
		}).
		Preload("VariantAttributes.AttributeValue.AttributeType").
		Where("product_id = ?", id).
		Find(&variants).Error; err != nil {
		return nil, fmt.Errorf("failed to fetch variants: %w", err)
	}

	response := dto.ProductResponse{
		ID:        product.ID.String(),
		Name:      product.Name,
		ShortDesc: product.ShortDescription,
		BasePrice: float64(product.BasePrice),
		Brand: dto.BrandResponse{
			ID:   product.Brand.ID.String(),
			Name: product.Brand.Name,
		},
	}

	allAttrGroupMap := make(map[string][]dto.AttributeValueResponse)
	var allAttribute []map[string]dto.AttributeValueResponse

	for _, v := range variants {
		attrGroupMap := make(map[string][]dto.AttributeValueResponse)
		attrObj := make(map[string]dto.AttributeValueResponse)

		for _, va := range v.VariantAttributes {
			attrGroupName := va.AttributeValue.AttributeType.Name
			val := dto.AttributeValueResponse{
				ID:        va.AttributeValue.ID.String(),
				Value:     va.AttributeValue.Value,
				MetaInfo:  va.AttributeValue.MetaInfo,
				VariantID: v.ID.String(),
			}
			attrGroupMap[attrGroupName] = append(attrGroupMap[attrGroupName], val)
			allAttrGroupMap[attrGroupName] = append(allAttrGroupMap[attrGroupName], val)
			attrObj[attrGroupName] = val
		}

		allAttribute = append(allAttribute, attrObj)

		var attributeGroups []dto.AttributeGroup
		for name, values := range attrGroupMap {
			attributeGroups = append(attributeGroups, dto.AttributeGroup{Name: name, Values: values})
		}

		response.Variants = append(response.Variants, dto.ProductVariantResponse{
			ID:              v.ID.String(),
			SKU:             v.Sku,
			Price:           float64(v.Price),
			DiscountPercent: float64(v.DiscountPercent),
			OriginalPrice:   float64(v.Price),
			FinalPrice:      float64(v.Price) - (float64(v.Price) * float64(v.DiscountPercent) / 100),
			Stock:           v.Stock,
			Images:          mapImagesToDTO(v.Images),
			AttributeGroup:  attributeGroups,
		})
	}

	response.AttrGroupMap = allAttrGroupMap
	response.AllAttribute = allAttribute

	return &response, nil
}

func (r *productRepository) GetNewArrivals(ctx context.Context) ([]dto.ProductResponse, error) {
	var products []models.Product
	if err := r.db.WithContext(ctx).
		Preload("Brand").
		Order("created_at DESC").
		Limit(newArrivalLimit).
		Find(&products).Error; err != nil {
		return nil, fmt.Errorf("failed to fetch new products: %w", err)
	}

	if len(products) == 0 {
		return []dto.ProductResponse{}, nil
	}

	productIDs := extractProductIDs(products)
	var allVariants []models.ProductVariant
	cutoffDate := time.Now().AddDate(0, 0, newArrivalDays)

	if err := r.db.WithContext(ctx).
		Where("product_id IN (?) AND created_at > ? AND status = ?", productIDs, cutoffDate, statusActive).
		Preload("Images", "is_primary = ?", true).
		Order("created_at DESC").
		Find(&allVariants).Error; err != nil {
		return nil, fmt.Errorf("failed to fetch new arrival variants: %w", err)
	}

	return buildProductResponses(products, allVariants, nil, false), nil
}

func (r *productRepository) UpdateProduct(ctx context.Context, product *models.Product) error {
	if err := r.db.WithContext(ctx).Model(&models.Product{}).Where("id = ?", product.ID).Updates(product).Error; err != nil {
		return fmt.Errorf("failed to update product: %w", err)
	}
	return nil
}

// UpdateStock updates the stock of a product. Accepts an optional GORM transaction for atomic updates.
func (r *productRepository) UpdateStock(ctx context.Context, tx *gorm.DB, productID uuid.UUID, qty int) error {
	db := r.db.WithContext(ctx)
	if tx != nil {
		db = tx.WithContext(ctx)
	}
	if err := db.Model(&models.Product{}).
		Where("id = ?", productID).
		Update("stock", gorm.Expr("stock - ?", qty)).Error; err != nil {
		return fmt.Errorf("failed to update product stock: %w", err)
	}
	return nil
}

// ==========================================
// VARIANTS & IMAGES
// ==========================================

func (r *productRepository) GetImagesByProductID(ctx context.Context, productID string) ([]models.ProductImage, error) {
	var images []models.ProductImage
	err := r.db.WithContext(ctx).Table(tableProductImages).
		Select("id, image_url, is_primary, public_id").
		Where("product_id = ?", productID).
		Order("sort_order ASC").
		Scan(&images).Error

	if err != nil {
		return nil, fmt.Errorf("failed to fetch images: %w", err)
	}
	return images, nil
}

func (r *productRepository) ReorderProductImages(ctx context.Context, req dto.ReorderProductImagesRequest) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, img := range req.Images {
			if err := tx.Exec(`UPDATE product_images SET sort_order = ? WHERE id = ? AND product_id = ?`,
				img.SortOrder, img.ID, req.ProductID).Error; err != nil {
				return fmt.Errorf("failed to reorder image ID %s: %w", img.ID, err)
			}
		}
		return nil
	})
}

func (r *productRepository) GetVariantByID(ctx context.Context, productID string, variantID string) (*dto.ProductVariantResponse, error) {
	var variant models.ProductVariant
	if err := r.db.WithContext(ctx).
		Where("product_id = ? AND id = ?", productID, variantID).
		Preload("Images").
		Preload("VariantAttributes.AttributeValue.AttributeType").
		First(&variant).Error; err != nil {
		return nil, fmt.Errorf("failed to fetch variant: %w", err)
	}

	var attributeGroups []dto.AttributeGroup
	for _, va := range variant.VariantAttributes {
		attributeGroups = append(attributeGroups, dto.AttributeGroup{
			Name: va.AttributeValue.AttributeType.Name,
			Values: []dto.AttributeValueResponse{
				{ID: va.AttributeValue.ID.String(), Value: va.AttributeValue.Value},
			},
		})
	}

	return &dto.ProductVariantResponse{
		ID:              variant.ID.String(),
		SKU:             variant.Sku,
		Price:           float64(variant.Price),
		DiscountPercent: float64(variant.DiscountPercent),
		FinalPrice:      float64(variant.Price) - (float64(variant.Price) * float64(variant.DiscountPercent) / 100),
		Stock:           variant.Stock,
		Images:          mapImagesToDTO(variant.Images),
		AttributeGroup:  attributeGroups,
	}, nil
}

func (r *productRepository) GetVariantByVariantID(ctx context.Context, variantID uuid.UUID) (*models.ProductVariant, error) {
	var variant models.ProductVariant
	err := r.db.WithContext(ctx).Where("id = ?", variantID).
		Preload("Images").
		Preload("VariantAttributes.AttributeValue.AttributeType").
		First(&variant).Error

	if err != nil {
		return nil, fmt.Errorf("failed to fetch variant by ID: %w", err)
	}
	return &variant, nil
}

func (r *productRepository) UpdateVariant(ctx context.Context, variant *models.ProductVariant) error {
	if err := r.db.WithContext(ctx).Model(&models.ProductVariant{}).Where("id = ?", variant.ID).Updates(variant).Error; err != nil {
		return fmt.Errorf("failed to update variant: %w", err)
	}
	return nil
}

func (r *productRepository) GetProductIDsFromVariantIDs(ctx context.Context, variantIDs []uuid.UUID) ([]uuid.UUID, error) {
	var productIDs []uuid.UUID
	err := r.db.WithContext(ctx).Model(&models.ProductVariant{}).
		Where("id IN ?", variantIDs).
		Pluck("DISTINCT product_id", &productIDs).Error

	if err != nil {
		return nil, fmt.Errorf("failed to pluck product IDs: %w", err)
	}
	return productIDs, nil
}

// ==========================================
// CATEGORIES, BRANDS, ATTRIBUTES
// ==========================================

func (r *productRepository) CreateCategory(ctx context.Context, req dto.CreateCategoryRequest) error {
	if req.ParentID != nil {
		var count int64
		if err := r.db.WithContext(ctx).Model(&models.Category{}).Where("id = ?", *req.ParentID).Count(&count).Error; err != nil {
			return fmt.Errorf("failed to verify parent category: %w", err)
		}
		if count == 0 {
			return errors.New("parent category not found")
		}
	}

	if err := r.db.WithContext(ctx).Create(&models.Category{Name: req.Name, ParentID: req.ParentID}).Error; err != nil {
		return fmt.Errorf("failed to create category: %w", err)
	}
	return nil
}

func (r *productRepository) GetAllCategories(ctx context.Context) ([]models.Category, error) {
	var categories []models.Category
	if err := r.db.WithContext(ctx).Find(&categories).Error; err != nil {
		return nil, fmt.Errorf("failed to fetch categories: %w", err)
	}
	return categories, nil
}

func (r *productRepository) GetBrands(ctx context.Context) ([]models.Brand, error) {
	var brands []models.Brand
	if err := r.db.WithContext(ctx).Model(&models.Brand{}).Find(&brands).Error; err != nil {
		return nil, fmt.Errorf("failed to fetch brands: %w", err)
	}
	return brands, nil
}

func (r *productRepository) CreateBrand(ctx context.Context, name string) error {
	if err := r.db.WithContext(ctx).Create(&models.Brand{Name: name}).Error; err != nil {
		return fmt.Errorf("failed to create brand: %w", err)
	}
	return nil
}

func (r *productRepository) CreateAttribute(ctx context.Context, name string) error {
	if err := r.db.WithContext(ctx).Create(&models.AttributeType{Name: name}).Error; err != nil {
		return fmt.Errorf("failed to create attribute: %w", err)
	}
	return nil
}

func (r *productRepository) CreateAttributeValue(ctx context.Context, req dto.CreateAttributeValueRequest, typeID uuid.UUID) error {
	if err := r.db.WithContext(ctx).Create(&models.AttributeValue{
		Value:           req.Value,
		AttributeTypeID: typeID,
		MetaInfo:        req.MetaInfo,
	}).Error; err != nil {
		return fmt.Errorf("failed to create attribute value: %w", err)
	}
	return nil
}

func (r *productRepository) GetAttributeTypes(ctx context.Context) ([]models.AttributeType, error) {
	var types []models.AttributeType
	if err := r.db.WithContext(ctx).Model(&models.AttributeType{}).Find(&types).Error; err != nil {
		return nil, fmt.Errorf("failed to fetch attribute types: %w", err)
	}
	return types, nil
}

func (r *productRepository) GetAttributeValuesByAttributeID(ctx context.Context, attributeID uuid.UUID) ([]dto.AttributeValueResponse, error) {
	var values []dto.AttributeValueResponse
	err := r.db.WithContext(ctx).Model(&models.AttributeValue{}).
		Select("id, value, meta_info").
		Where("attribute_type_id = ?", attributeID).
		Find(&values).Error

	if err != nil {
		return nil, fmt.Errorf("failed to fetch attribute values: %w", err)
	}
	return values, nil
}

// ==========================================
// PRIVATE HELPER FUNCTIONS
// ==========================================

func (r *productRepository) fetchWishlistMap(ctx context.Context, userID *uuid.UUID, productIDs []uuid.UUID) map[uuid.UUID]bool {
	wishlistMap := make(map[uuid.UUID]bool)
	if userID == nil || len(productIDs) == 0 {
		return wishlistMap
	}

	var wProductIDs []uuid.UUID
	r.db.WithContext(ctx).Table(tableWishlistItems).
		Joins("JOIN product_variants pv ON pv.id = wi.variant_id").
		Joins("JOIN wishlists w ON w.id = wi.wishlist_id").
		Where("w.user_id = ? AND pv.product_id IN (?)", *userID, productIDs).
		Pluck("DISTINCT pv.product_id", &wProductIDs)

	for _, id := range wProductIDs {
		wishlistMap[id] = true
	}
	return wishlistMap
}

func applyProductFilters(query *gorm.DB, search, brand string) *gorm.DB {
	if search != "" {
		searchStr := "%" + strings.ToLower(strings.TrimSpace(search)) + "%"
		query = query.Where("LOWER(products.name) ILIKE ? OR LOWER(products.description) ILIKE ?", searchStr, searchStr)
	}
	if brand != "" {
		rawBrands := strings.Split(brand, ",")
		brands := make([]string, len(rawBrands))
		for i, b := range rawBrands {
			brands[i] = strings.ToLower(strings.TrimSpace(b))
		}
		query = query.Where("LOWER(brands.name) IN ?", brands)
	}
	return query
}

func getPagination(pageStr, limitStr string) (offset, limit int) {
	p, err := strconv.Atoi(pageStr)
	if err != nil || p <= 0 {
		p = 1
	}
	limit, err = strconv.Atoi(limitStr)
	if err != nil || limit <= 0 {
		limit = defaultPageLimit
	}
	offset = (p - 1) * limit
	return offset, limit
}

func extractProductIDs(products []models.Product) []uuid.UUID {
	ids := make([]uuid.UUID, len(products))
	for i, p := range products {
		ids[i] = p.ID
	}
	return ids
}

func buildProductResponses(products []models.Product, variants []models.ProductVariant, wishlistMap map[uuid.UUID]bool, includeAdminFields bool) []dto.ProductResponse {
	// Group variants by Product ID
	variantMap := make(map[uuid.UUID][]dto.ProductVariantResponse)
	for _, v := range variants {
		vResponse := dto.ProductVariantResponse{
			ID:              v.ID.String(),
			SKU:             v.Sku,
			Price:           float64(v.Price),
			DiscountPercent: float64(v.DiscountPercent),
			FinalPrice:      float64(v.Price) - (float64(v.Price) * float64(v.DiscountPercent) / 100),
			Stock:           v.Stock,
			Images:          mapImagesToDTO(v.Images),
		}
		if includeAdminFields {
			vResponse.OriginalPrice = float64(v.Price)
			vResponse.Status = string(v.Status)
		}
		variantMap[v.ProductID] = append(variantMap[v.ProductID], vResponse)
	}

	responses := make([]dto.ProductResponse, len(products))
	for i, p := range products {
		isWishlisted := false
		if wishlistMap != nil {
			isWishlisted = wishlistMap[p.ID]
		}

		resp := dto.ProductResponse{
			ID:           p.ID.String(),
			Name:         p.Name,
			ShortDesc:    p.ShortDescription,
			Currency:     p.Currency,
			CreatedAt:    p.CreatedAt,
			IsWishlisted: isWishlisted,
			Brand: dto.BrandResponse{
				ID:   p.Brand.ID.String(),
				Name: p.Brand.Name,
			},
			Variants: variantMap[p.ID],
		}

		if p.CreatedBy != uuid.Nil {
			resp.CreatedBy = p.CreatedBy.String()
		}
		responses[i] = resp
	}
	return responses
}

func mapImagesToDTO(images []models.ProductImage) []dto.ProductImageResponse {
	dtos := make([]dto.ProductImageResponse, len(images))
	for i, img := range images {
		dtos[i] = dto.ProductImageResponse{
			ID:        img.ID.String(),
			URL:       img.ImageURL,
			IsPrimary: img.IsPrimary,
			PublicID:  img.PublicID,
		}
	}
	return dtos
}