package repository

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/dto"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"gorm.io/gorm"
)

const (
	defaultPageLimit   = 12
	maxPageLimit       = 100
	newArrivalDays     = -30
	newArrivalLimit    = 12
	bestSellerLimit    = 12
	tableProductImages = "product_images"
	tableVariantAttrs  = "variant_attributes"
	tableWishlistItems = "wishlist_items wi"
)

var (
	ErrProductNotFound   = errors.New("product not found")
	ErrVariantNotFound   = errors.New("variant not found")
	ErrInsufficientStock = errors.New("insufficient stock available")
	ErrCategoryNotFound  = errors.New("category not found")
	ErrBrandNotFound     = errors.New("brand not found")
	ErrAttributeNotFound = errors.New("attribute not found")
)

type ProductQueryFilter struct {
	Page       string
	Limit      string
	Search     string
	Brand      string
	CategoryID string
	Status     string
	MinPrice   string
	MaxPrice   string
	Discount   string
	Sort       string // newest | price_asc | price_desc | discount_desc
	InStock    string // "true"
}

type ProductRepository interface {
	// Products (User + Admin)
	CreateProduct(ctx context.Context, product *models.Product, variantAttrMap map[uuid.UUID][]uuid.UUID) error
	CreateNewProduct(ctx context.Context, product *models.Product) error
	GetAllProducts(ctx context.Context, userID *uuid.UUID, filters ProductQueryFilter) ([]dto.ProductResponse, int64, error)
	GetAllProductsForAdmin(ctx context.Context, userID *uuid.UUID, filters ProductQueryFilter) ([]dto.ProductResponse, int64, error)
	GetProductByUUID(ctx context.Context, id uuid.UUID) (*dto.ProductResponse, error)
	GetProductModelByUUID(ctx context.Context, id uuid.UUID) (*models.Product, error)
	GetNewArrivals(ctx context.Context, limit int) ([]dto.ProductResponse, error)
	GetBestSellers(ctx context.Context, limit int) ([]dto.ProductResponse, error)
	GetRelatedProducts(ctx context.Context, productID uuid.UUID, limit int) ([]dto.ProductResponse, error)
	UpdateProduct(ctx context.Context, product *models.Product) error
	UpdateProductFields(ctx context.Context, id uuid.UUID, updates map[string]any) error
	DeleteProduct(ctx context.Context, id uuid.UUID) ([]string, error) // returns Cloudinary PublicIDs for async cleanup
	IsProductWishlisted(ctx context.Context, userID, productID uuid.UUID) bool

	// Variants, Stock & Images
	AddVariant(ctx context.Context, variant *models.ProductVariant, attrValueIDs []uuid.UUID) error
	UpdateStock(ctx context.Context, tx *gorm.DB, variantID uuid.UUID, qty int) error
	AdjustVariantStock(ctx context.Context, variantID uuid.UUID, delta *int, absolute *int) (int, uuid.UUID, error)
	GetLowStockVariants(ctx context.Context, threshold int, limit int) ([]dto.LowStockVariantResponse, error)
	GetImagesByProductID(ctx context.Context, productID string) ([]models.ProductImage, error)
	ReorderProductImages(ctx context.Context, req dto.ReorderProductImagesRequest) error
	DeleteProductImage(ctx context.Context, imageID uuid.UUID) (string, uuid.UUID, error)
	GetVariantByID(ctx context.Context, productID, variantID string) (*dto.ProductVariantResponse, error)
	GetVariantByVariantID(ctx context.Context, variantID uuid.UUID) (*models.ProductVariant, error)
	UpdateVariant(ctx context.Context, variant *models.ProductVariant) error
	UpdateVariantFields(ctx context.Context, variantID uuid.UUID, updates map[string]any) (uuid.UUID, error)
	DeleteVariant(ctx context.Context, variantID uuid.UUID) (uuid.UUID, []string, error)
	GetProductIDsFromVariantIDs(ctx context.Context, variantIDs []uuid.UUID) ([]uuid.UUID, error)
	GetPriceRange(ctx context.Context) (dto.PriceRangeResponse, error)

	// Categories
	CreateCategory(ctx context.Context, req dto.CreateCategoryRequest) (*models.Category, error)
	GetAllCategories(ctx context.Context) ([]models.Category, error)
	GetCategoryByID(ctx context.Context, id uuid.UUID) (*models.Category, error)
	GetCategoryDescendantIDs(ctx context.Context, rootID uuid.UUID) ([]uuid.UUID, error)
	UpdateCategory(ctx context.Context, id uuid.UUID, req dto.UpdateCategoryRequest) error
	DeleteCategory(ctx context.Context, id uuid.UUID) error

	// Brands
	GetBrands(ctx context.Context) ([]models.Brand, error)
	CreateBrand(ctx context.Context, name string) (*models.Brand, error)
	UpdateBrand(ctx context.Context, id uuid.UUID, name string) error
	DeleteBrand(ctx context.Context, id uuid.UUID) error

	// Attributes
	CreateAttribute(ctx context.Context, name string) (*models.AttributeType, error)
	GetAttributeTypes(ctx context.Context) ([]models.AttributeType, error)
	GetAttributeByID(ctx context.Context, id uuid.UUID) (*models.AttributeType, error)
	CreateAttributeValue(ctx context.Context, req dto.CreateAttributeValueRequest, typeID uuid.UUID) (*models.AttributeValue, error)
	GetAttributeValuesByAttributeID(ctx context.Context, attributeID uuid.UUID) ([]dto.AttributeValueResponse, error)
	GetAllAttributeValues(ctx context.Context) ([]dto.AttributeValueResponse, error)
	GetAttributeValueByID(ctx context.Context, id uuid.UUID) (*dto.AttributeValueResponse, error)
}

type productRepository struct {
	db *gorm.DB
}

func NewProductRepository(db *gorm.DB) ProductRepository {
	return &productRepository{db: db}
}

// ==========================================
// PRODUCTS
// ==========================================

func (r *productRepository) CreateProduct(ctx context.Context, product *models.Product, variantAttrMap map[uuid.UUID][]uuid.UUID) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit("Variants.VariantAttributes").Create(product).Error; err != nil {
			return fmt.Errorf("failed to create product: %w", err)
		}

		pivots := make([]models.VariantAttribute, 0)
		for _, variant := range product.Variants {
			seen := make(map[uuid.UUID]struct{})
			for _, attrID := range variantAttrMap[variant.ID] {
				if _, dup := seen[attrID]; dup {
					continue
				}
				seen[attrID] = struct{}{}
				pivots = append(pivots, models.VariantAttribute{
					VariantID:        variant.ID,
					AttributeValueID: attrID,
				})
			}
		}

		if len(pivots) > 0 {
			if err := tx.Create(&pivots).Error; err != nil {
				return fmt.Errorf("failed to insert variant attributes: %w", err)
			}
		}
		return nil
	})
}

func (r *productRepository) CreateNewProduct(ctx context.Context, product *models.Product) error {
	if err := r.db.WithContext(ctx).Create(product).Error; err != nil {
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
		Joins("LEFT JOIN brands ON brands.id = products.brand_id AND brands.deleted_at IS NULL").
		Where("products.deleted_at IS NULL")

	// Storefront only exposes active products; Admin can view all or filter by status
	if !isAdmin {
		query = query.Where("products.status = ?", models.ProductActive)
	} else if st := strings.ToLower(strings.TrimSpace(filters.Status)); st != "" && st != "all" {
		if st == "published" {
			st = string(models.ProductActive)
		}
		query = query.Where("products.status = ?", st)
	}

	// Recursive category filter (includes child subcategories)
	if catID, err := uuid.Parse(strings.TrimSpace(filters.CategoryID)); err == nil {
		catIDs, err := r.GetCategoryDescendantIDs(ctx, catID)
		if err == nil && len(catIDs) > 0 {
			query = query.Where("products.category_id IN ?", catIDs)
		} else {
			query = query.Where("products.category_id = ?", catID)
		}
	}

	query = applyProductFilters(query, filters, isAdmin)

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("failed to count products: %w", err)
	}
	if total == 0 {
		return []dto.ProductResponse{}, 0, nil
	}

	offset, parsedLimit := getPagination(filters.Page, filters.Limit)

	var products []models.Product
	if err := query.
		Preload("Brand").
		Preload("Category").
		Order(resolveSortOrder(filters.Sort)).
		Limit(parsedLimit).
		Offset(offset).
		Find(&products).Error; err != nil {
		return nil, 0, fmt.Errorf("failed to fetch products: %w", err)
	}

	if len(products) == 0 {
		return []dto.ProductResponse{}, total, nil
	}

	productIDs := extractProductIDs(products)
	variantQuery := r.db.WithContext(ctx).
		Where("product_id IN ? AND deleted_at IS NULL", productIDs)

	if !isAdmin {
		variantQuery = variantQuery.
			Where("status = ?", models.ProductActive).
			Preload("Images", func(db *gorm.DB) *gorm.DB {
				return db.Where("deleted_at IS NULL").Order("is_primary DESC, sort_order ASC")
			}).
			Order("is_default DESC, price ASC")
	} else {
		variantQuery = variantQuery.
			Preload("Images", func(db *gorm.DB) *gorm.DB {
				return db.Where("deleted_at IS NULL").Order("is_primary DESC, sort_order ASC")
			}).
			Order("is_default DESC, created_at ASC")
	}

	var variants []models.ProductVariant
	if err := variantQuery.Find(&variants).Error; err != nil {
		return nil, 0, fmt.Errorf("failed to fetch variants: %w", err)
	}

	wishlistMap := r.fetchWishlistMap(ctx, userID, productIDs)
	return buildProductResponses(products, variants, wishlistMap, isAdmin), total, nil
}

func (r *productRepository) GetProductModelByUUID(ctx context.Context, id uuid.UUID) (*models.Product, error) {
	var product models.Product
	if err := r.db.WithContext(ctx).First(&product, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrProductNotFound
		}
		return nil, fmt.Errorf("failed to fetch product: %w", err)
	}
	return &product, nil
}

func (r *productRepository) GetProductByUUID(ctx context.Context, id uuid.UUID) (*dto.ProductResponse, error) {
	var product models.Product
	if err := r.db.WithContext(ctx).
		Preload("Brand").
		Preload("Category").
		First(&product, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrProductNotFound
		}
		return nil, fmt.Errorf("failed to fetch product: %w", err)
	}

	var variants []models.ProductVariant
	if err := r.db.WithContext(ctx).
		Preload("Images", func(db *gorm.DB) *gorm.DB {
			return db.Where("deleted_at IS NULL").Order("is_primary DESC, sort_order ASC")
		}).
		Preload("VariantAttributes.AttributeValue.AttributeType").
		Where("product_id = ? AND deleted_at IS NULL", id).
		Order("is_default DESC, price ASC").
		Find(&variants).Error; err != nil {
		return nil, fmt.Errorf("failed to fetch variants: %w", err)
	}

	response := dto.ProductResponse{
		ID:             product.ID.String(),
		Slug:           product.Slug,
		Name:           product.Name,
		ShortDesc:      product.ShortDescription,
		Description:    product.Description,
		BasePrice:      dto.MinorUnitsToRupees(product.BasePrice),
		Currency:       product.Currency,
		Status:         string(product.Status),
		IsReturnable:   product.IsReturnable,
		IsCodAvailable: product.IsCodAvailable,
		CreatedBy:      product.CreatedBy.String(),
		CreatedAt:      product.CreatedAt,
		Brand: dto.BrandResponse{
			ID:   product.Brand.ID.String(),
			Name: product.Brand.Name,
		},
	}

	if product.Category.ID != uuid.Nil {
		cat := &dto.CategoryResponse{
			ID:   product.Category.ID.String(),
			Name: product.Category.Name,
		}
		if product.Category.ParentID != nil {
			pid := product.Category.ParentID.String()
			cat.ParentID = &pid
		}
		response.Category = cat
	}

	allAttrGroupMap := make(map[string][]dto.AttributeValueResponse)
	seenGlobalAttr := make(map[string]map[string]struct{})
	var allAttribute []map[string]dto.AttributeValueResponse
	totalStock := 0

	for _, v := range variants {
		totalStock += v.Stock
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
			attrObj[attrGroupName] = val

			if seenGlobalAttr[attrGroupName] == nil {
				seenGlobalAttr[attrGroupName] = make(map[string]struct{})
			}
			if _, exists := seenGlobalAttr[attrGroupName][val.ID]; !exists {
				seenGlobalAttr[attrGroupName][val.ID] = struct{}{}
				allAttrGroupMap[attrGroupName] = append(allAttrGroupMap[attrGroupName], val)
			}
		}

		allAttribute = append(allAttribute, attrObj)

		attributeGroups := make([]dto.AttributeGroup, 0, len(attrGroupMap))
		for name, values := range attrGroupMap {
			attributeGroups = append(attributeGroups, dto.AttributeGroup{Name: name, Values: values})
		}

		price := dto.MinorUnitsToRupees(v.Price)
		response.Variants = append(response.Variants, dto.ProductVariantResponse{
			ID:              v.ID.String(),
			SKU:             v.Sku,
			Slug:            v.Slug,
			Price:           price,
			OriginalPrice:   price,
			DiscountPercent: v.DiscountPercent,
			FinalPrice:      calcFinalPrice(price, v.DiscountPercent),
			Stock:           v.Stock,
			IsDefault:       v.IsDefault,
			Status:          string(v.Status),
			Images:          mapImagesToDTO(v.Images),
			AttributeGroup:  attributeGroups,
		})
	}

	response.TotalStock = totalStock
	response.AttrGroupMap = allAttrGroupMap
	response.AllAttribute = allAttribute

	return &response, nil
}

func (r *productRepository) GetNewArrivals(ctx context.Context, limit int) ([]dto.ProductResponse, error) {
	if limit <= 0 || limit > 40 {
		limit = newArrivalLimit
	}

	cutoff := time.Now().AddDate(0, 0, newArrivalDays)
	var products []models.Product
	if err := r.db.WithContext(ctx).
		Preload("Brand").
		Preload("Category").
		Where("status = ? AND created_at >= ?", models.ProductActive, cutoff).
		Order("created_at DESC").
		Limit(limit).
		Find(&products).Error; err != nil {
		return nil, fmt.Errorf("failed to fetch new arrivals: %w", err)
	}

	// Graceful fallback if store has no products created in the last 30 days
	if len(products) == 0 {
		if err := r.db.WithContext(ctx).
			Preload("Brand").
			Preload("Category").
			Where("status = ?", models.ProductActive).
			Order("created_at DESC").
			Limit(limit).
			Find(&products).Error; err != nil {
			return nil, fmt.Errorf("failed to fetch latest products: %w", err)
		}
	}
	if len(products) == 0 {
		return []dto.ProductResponse{}, nil
	}

	return r.hydrateProductsWithDefaultVariants(ctx, products)
}

func (r *productRepository) GetBestSellers(ctx context.Context, limit int) ([]dto.ProductResponse, error) {
	if limit <= 0 || limit > 40 {
		limit = bestSellerLimit
	}

	type topProductRow struct {
		ProductID uuid.UUID
		UnitsSold int64
	}
	var topRows []topProductRow

	_ = r.db.WithContext(ctx).
		Table("order_items oi").
		Select("pv.product_id, COALESCE(SUM(oi.quantity), 0) AS units_sold").
		Joins("JOIN product_variants pv ON pv.id = oi.variant_id AND pv.deleted_at IS NULL").
		Joins("JOIN products p ON p.id = pv.product_id AND p.deleted_at IS NULL AND p.status = ?", models.ProductActive).
		Group("pv.product_id").
		Order("units_sold DESC").
		Limit(limit).
		Scan(&topRows).Error

	if len(topRows) == 0 {
		return r.GetNewArrivals(ctx, limit)
	}

	orderedIDs := make([]uuid.UUID, len(topRows))
	for i, row := range topRows {
		orderedIDs[i] = row.ProductID
	}

	var products []models.Product
	if err := r.db.WithContext(ctx).
		Preload("Brand").
		Preload("Category").
		Where("id IN ? AND status = ?", orderedIDs, models.ProductActive).
		Find(&products).Error; err != nil {
		return nil, fmt.Errorf("failed to fetch best sellers: %w", err)
	}

	// Preserve sales rank order
	byID := make(map[uuid.UUID]models.Product, len(products))
	for _, p := range products {
		byID[p.ID] = p
	}
	ordered := make([]models.Product, 0, len(orderedIDs))
	for _, id := range orderedIDs {
		if p, ok := byID[id]; ok {
			ordered = append(ordered, p)
		}
	}

	return r.hydrateProductsWithDefaultVariants(ctx, ordered)
}

func (r *productRepository) GetRelatedProducts(ctx context.Context, productID uuid.UUID, limit int) ([]dto.ProductResponse, error) {
	if limit <= 0 || limit > 20 {
		limit = 8
	}

	var current models.Product
	if err := r.db.WithContext(ctx).Select("id, category_id, brand_id").First(&current, "id = ?", productID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrProductNotFound
		}
		return nil, err
	}

	var products []models.Product
	if err := r.db.WithContext(ctx).
		Preload("Brand").
		Preload("Category").
		Where("id <> ? AND status = ? AND (category_id = ? OR brand_id = ?)", current.ID, models.ProductActive, current.CategoryID, current.BrandID).
		Order("CASE WHEN category_id = '" + current.CategoryID.String() + "' THEN 0 ELSE 1 END, created_at DESC").
		Limit(limit).
		Find(&products).Error; err != nil {
		return nil, fmt.Errorf("failed to fetch related products: %w", err)
	}

	if len(products) == 0 {
		return []dto.ProductResponse{}, nil
	}
	return r.hydrateProductsWithDefaultVariants(ctx, products)
}

func (r *productRepository) UpdateProduct(ctx context.Context, product *models.Product) error {
	if err := r.db.WithContext(ctx).Model(&models.Product{}).Where("id = ?", product.ID).Updates(product).Error; err != nil {
		return fmt.Errorf("failed to update product: %w", err)
	}
	return nil
}

func (r *productRepository) UpdateProductFields(ctx context.Context, id uuid.UUID, updates map[string]any) error {
	res := r.db.WithContext(ctx).Model(&models.Product{}).Where("id = ? AND deleted_at IS NULL", id).Updates(updates)
	if res.Error != nil {
		return fmt.Errorf("failed to update product: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrProductNotFound
	}
	return nil
}

func (r *productRepository) DeleteProduct(ctx context.Context, id uuid.UUID) ([]string, error) {
	var publicIDs []string

	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var variantIDs []uuid.UUID
		if err := tx.Model(&models.ProductVariant{}).
			Where("product_id = ?", id).
			Pluck("id", &variantIDs).Error; err != nil {
			return err
		}

		if len(variantIDs) > 0 {
			_ = tx.Model(&models.ProductImage{}).
				Where("variant_id IN ?", variantIDs).
				Pluck("public_id", &publicIDs).Error

			if err := tx.Where("variant_id IN ?", variantIDs).Delete(&models.ProductImage{}).Error; err != nil {
				return err
			}
			if err := tx.Where("product_id = ?", id).Delete(&models.ProductVariant{}).Error; err != nil {
				return err
			}
		}

		res := tx.Where("id = ?", id).Delete(&models.Product{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrProductNotFound
		}
		return nil
	})

	return publicIDs, err
}

func (r *productRepository) IsProductWishlisted(ctx context.Context, userID, productID uuid.UUID) bool {
	var count int64
	_ = r.db.WithContext(ctx).Table(tableWishlistItems).
		Joins("JOIN product_variants pv ON pv.id = wi.variant_id").
		Joins("JOIN wishlists w ON w.id = wi.wishlist_id").
		Where("w.user_id = ? AND pv.product_id = ?", userID, productID).
		Limit(1).
		Count(&count).Error
	return count > 0
}

// ==========================================
// VARIANTS, STOCK & IMAGES
// ==========================================

func (r *productRepository) AddVariant(ctx context.Context, variant *models.ProductVariant, attrValueIDs []uuid.UUID) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if variant.IsDefault {
			_ = tx.Model(&models.ProductVariant{}).
				Where("product_id = ?", variant.ProductID).
				Update("is_default", false).Error
		}

		if err := tx.Create(variant).Error; err != nil {
			return fmt.Errorf("failed to create variant: %w", err)
		}

		if len(attrValueIDs) > 0 {
			pivots := make([]models.VariantAttribute, 0, len(attrValueIDs))
			for _, attrID := range attrValueIDs {
				pivots = append(pivots, models.VariantAttribute{
					VariantID:        variant.ID,
					AttributeValueID: attrID,
				})
			}
			if err := tx.Create(&pivots).Error; err != nil {
				return fmt.Errorf("failed to attach variant attributes: %w", err)
			}
		}
		return nil
	})
}

// UpdateStock atomically deducts variant stock safely (preventing negative stock races).
func (r *productRepository) UpdateStock(ctx context.Context, tx *gorm.DB, variantID uuid.UUID, qty int) error {
	db := r.db.WithContext(ctx)
	if tx != nil {
		db = tx.WithContext(ctx)
	}
	res := db.Model(&models.ProductVariant{}).
		Where("id = ? AND stock >= ? AND deleted_at IS NULL", variantID, qty).
		Update("stock", gorm.Expr("stock - ?", qty))
	if res.Error != nil {
		return fmt.Errorf("failed to deduct variant stock: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrInsufficientStock
	}
	return nil
}

// AdjustVariantStock supports both relative (+10/-2) and absolute stock updates for Admin.
func (r *productRepository) AdjustVariantStock(ctx context.Context, variantID uuid.UUID, delta *int, absolute *int) (int, uuid.UUID, error) {
	var variant models.ProductVariant
	if err := r.db.WithContext(ctx).Select("id, product_id, stock").First(&variant, "id = ?", variantID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, uuid.Nil, ErrVariantNotFound
		}
		return 0, uuid.Nil, err
	}

	nextStock := variant.Stock
	if absolute != nil {
		nextStock = *absolute
	} else if delta != nil {
		nextStock = variant.Stock + *delta
	}
	if nextStock < 0 {
		return 0, variant.ProductID, ErrInsufficientStock
	}

	if err := r.db.WithContext(ctx).Model(&models.ProductVariant{}).
		Where("id = ?", variantID).
		Update("stock", nextStock).Error; err != nil {
		return 0, variant.ProductID, fmt.Errorf("failed to update stock: %w", err)
	}

	return nextStock, variant.ProductID, nil
}

func (r *productRepository) GetLowStockVariants(ctx context.Context, threshold int, limit int) ([]dto.LowStockVariantResponse, error) {
	if threshold <= 0 {
		threshold = 5
	}
	if limit <= 0 || limit > 100 {
		limit = 25
	}

	var variants []models.ProductVariant
	if err := r.db.WithContext(ctx).
		Preload("Product").
		Preload("Images", func(db *gorm.DB) *gorm.DB {
			return db.Where("deleted_at IS NULL").Order("is_primary DESC, sort_order ASC")
		}).
		Where("stock <= ? AND deleted_at IS NULL", threshold).
		Order("stock ASC, updated_at DESC").
		Limit(limit).
		Find(&variants).Error; err != nil {
		return nil, fmt.Errorf("failed to fetch low stock variants: %w", err)
	}

	out := make([]dto.LowStockVariantResponse, 0, len(variants))
	for _, v := range variants {
		img := ""
		if len(v.Images) > 0 {
			img = v.Images[0].ImageURL
		}
		out = append(out, dto.LowStockVariantResponse{
			VariantID:   v.ID.String(),
			ProductID:   v.ProductID.String(),
			ProductName: v.Product.Name,
			SKU:         v.Sku,
			Stock:       v.Stock,
			Price:       dto.MinorUnitsToRupees(v.Price),
			ImageURL:    img,
		})
	}
	return out, nil
}

// GetImagesByProductID fixes the missing product_id column bug by joining product_variants.
func (r *productRepository) GetImagesByProductID(ctx context.Context, productID string) ([]models.ProductImage, error) {
	var images []models.ProductImage
	err := r.db.WithContext(ctx).
		Table(tableProductImages+" pi").
		Select("pi.id, pi.variant_id, pi.image_url, pi.is_primary, pi.sort_order, pi.public_id").
		Joins("JOIN product_variants pv ON pv.id = pi.variant_id AND pv.deleted_at IS NULL").
		Where("pv.product_id = ? AND pi.deleted_at IS NULL", productID).
		Order("pi.is_primary DESC, pi.sort_order ASC").
		Scan(&images).Error

	if err != nil {
		return nil, fmt.Errorf("failed to fetch images: %w", err)
	}
	return images, nil
}

// ReorderProductImages safely scopes updates to variants belonging to req.ProductID.
func (r *productRepository) ReorderProductImages(ctx context.Context, req dto.ReorderProductImagesRequest) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, img := range req.Images {
			updates := map[string]any{"sort_order": img.SortOrder}
			if img.IsPrimary != nil {
				updates["is_primary"] = *img.IsPrimary
			}
			if err := tx.Model(&models.ProductImage{}).
				Where("id = ? AND variant_id IN (SELECT id FROM product_variants WHERE product_id = ? AND deleted_at IS NULL)", img.ID, req.ProductID).
				Updates(updates).Error; err != nil {
				return fmt.Errorf("failed to reorder image %s: %w", img.ID, err)
			}
		}
		return nil
	})
}

func (r *productRepository) DeleteProductImage(ctx context.Context, imageID uuid.UUID) (string, uuid.UUID, error) {
	var img models.ProductImage
	if err := r.db.WithContext(ctx).First(&img, "id = ?", imageID).Error; err != nil {
		return "", uuid.Nil, err
	}

	var variant models.ProductVariant
	_ = r.db.WithContext(ctx).Select("product_id").First(&variant, "id = ?", img.VariantID).Error

	if err := r.db.WithContext(ctx).Delete(&img).Error; err != nil {
		return "", uuid.Nil, err
	}
	return img.PublicID, variant.ProductID, nil
}

func (r *productRepository) GetVariantByID(ctx context.Context, productID string, variantID string) (*dto.ProductVariantResponse, error) {
	var variant models.ProductVariant
	if err := r.db.WithContext(ctx).
		Where("product_id = ? AND id = ? AND deleted_at IS NULL", productID, variantID).
		Preload("Images", func(db *gorm.DB) *gorm.DB {
			return db.Where("deleted_at IS NULL").Order("is_primary DESC, sort_order ASC")
		}).
		Preload("VariantAttributes.AttributeValue.AttributeType").
		First(&variant).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrVariantNotFound
		}
		return nil, fmt.Errorf("failed to fetch variant: %w", err)
	}

	attributeGroups := make([]dto.AttributeGroup, 0, len(variant.VariantAttributes))
	for _, va := range variant.VariantAttributes {
		attributeGroups = append(attributeGroups, dto.AttributeGroup{
			Name: va.AttributeValue.AttributeType.Name,
			Values: []dto.AttributeValueResponse{
				{
					ID:       va.AttributeValue.ID.String(),
					Value:    va.AttributeValue.Value,
					MetaInfo: va.AttributeValue.MetaInfo,
				},
			},
		})
	}

	price := dto.MinorUnitsToRupees(variant.Price)
	return &dto.ProductVariantResponse{
		ID:              variant.ID.String(),
		SKU:             variant.Sku,
		Slug:            variant.Slug,
		Price:           price,
		OriginalPrice:   price,
		DiscountPercent: variant.DiscountPercent,
		FinalPrice:      calcFinalPrice(price, variant.DiscountPercent),
		Stock:           variant.Stock,
		IsDefault:       variant.IsDefault,
		Status:          string(variant.Status),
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
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrVariantNotFound
		}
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

func (r *productRepository) UpdateVariantFields(ctx context.Context, variantID uuid.UUID, updates map[string]any) (uuid.UUID, error) {
	var variant models.ProductVariant
	if err := r.db.WithContext(ctx).Select("id, product_id").First(&variant, "id = ?", variantID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return uuid.Nil, ErrVariantNotFound
		}
		return uuid.Nil, err
	}

	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if isDef, ok := updates["is_default"].(bool); ok && isDef {
			if err := tx.Model(&models.ProductVariant{}).
				Where("product_id = ? AND id <> ?", variant.ProductID, variantID).
				Update("is_default", false).Error; err != nil {
				return err
			}
		}
		return tx.Model(&models.ProductVariant{}).Where("id = ?", variantID).Updates(updates).Error
	})
	return variant.ProductID, err
}

func (r *productRepository) DeleteVariant(ctx context.Context, variantID uuid.UUID) (uuid.UUID, []string, error) {
	var variant models.ProductVariant
	if err := r.db.WithContext(ctx).Select("id, product_id").First(&variant, "id = ?", variantID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return uuid.Nil, nil, ErrVariantNotFound
		}
		return uuid.Nil, nil, err
	}

	var publicIDs []string
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		_ = tx.Model(&models.ProductImage{}).Where("variant_id = ?", variantID).Pluck("public_id", &publicIDs).Error
		if err := tx.Where("variant_id = ?", variantID).Delete(&models.ProductImage{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", variantID).Delete(&models.ProductVariant{}).Error
	})
	return variant.ProductID, publicIDs, err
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

func (r *productRepository) GetPriceRange(ctx context.Context) (dto.PriceRangeResponse, error) {
	type priceBounds struct {
		MinPrice int64
		MaxPrice int64
	}
	var bounds priceBounds
	err := r.db.WithContext(ctx).
		Table("product_variants pv").
		Select("COALESCE(MIN(pv.price), 0) AS min_price, COALESCE(MAX(pv.price), 0) AS max_price").
		Joins("JOIN products p ON p.id = pv.product_id AND p.deleted_at IS NULL AND p.status = ?", models.ProductActive).
		Where("pv.deleted_at IS NULL AND pv.status = ?", models.ProductActive).
		Scan(&bounds).Error
	if err != nil {
		return dto.PriceRangeResponse{}, err
	}
	return dto.PriceRangeResponse{
		Min: dto.MinorUnitsToRupees(bounds.MinPrice),
		Max: dto.MinorUnitsToRupees(bounds.MaxPrice),
	}, nil
}

// ==========================================
// CATEGORIES, BRANDS & ATTRIBUTES
// ==========================================

func (r *productRepository) CreateCategory(ctx context.Context, req dto.CreateCategoryRequest) (*models.Category, error) {
	if req.ParentID != nil {
		var count int64
		if err := r.db.WithContext(ctx).Model(&models.Category{}).Where("id = ?", *req.ParentID).Count(&count).Error; err != nil {
			return nil, fmt.Errorf("failed to verify parent category: %w", err)
		}
		if count == 0 {
			return nil, errors.New("parent category not found")
		}
	}

	cat := &models.Category{Name: strings.TrimSpace(req.Name), ParentID: req.ParentID}
	if err := r.db.WithContext(ctx).Create(cat).Error; err != nil {
		return nil, fmt.Errorf("failed to create category: %w", err)
	}
	return cat, nil
}

func (r *productRepository) GetAllCategories(ctx context.Context) ([]models.Category, error) {
	var categories []models.Category
	if err := r.db.WithContext(ctx).Order("name ASC").Find(&categories).Error; err != nil {
		return nil, fmt.Errorf("failed to fetch categories: %w", err)
	}
	return categories, nil
}

func (r *productRepository) GetCategoryByID(ctx context.Context, id uuid.UUID) (*models.Category, error) {
	var cat models.Category
	if err := r.db.WithContext(ctx).Preload("Children").First(&cat, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrCategoryNotFound
		}
		return nil, err
	}
	return &cat, nil
}

// GetCategoryDescendantIDs returns rootID plus all nested subcategory IDs in one PostgreSQL recursive CTE.
func (r *productRepository) GetCategoryDescendantIDs(ctx context.Context, rootID uuid.UUID) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	sql := `
		WITH RECURSIVE category_tree AS (
			SELECT id FROM categories WHERE id = ? AND deleted_at IS NULL
			UNION ALL
			SELECT c.id FROM categories c
			INNER JOIN category_tree ct ON c.parent_id = ct.id
			WHERE c.deleted_at IS NULL
		)
		SELECT id FROM category_tree;
	`
	if err := r.db.WithContext(ctx).Raw(sql, rootID).Scan(&ids).Error; err != nil {
		return nil, err
	}
	return ids, nil
}

func (r *productRepository) UpdateCategory(ctx context.Context, id uuid.UUID, req dto.UpdateCategoryRequest) error {
	updates := make(map[string]any)
	if req.Name != nil {
		updates["name"] = strings.TrimSpace(*req.Name)
	}
	if req.ParentID != nil {
		if *req.ParentID == id {
			return errors.New("category cannot be its own parent")
		}
		updates["parent_id"] = req.ParentID
	}
	if len(updates) == 0 {
		return nil
	}

	res := r.db.WithContext(ctx).Model(&models.Category{}).Where("id = ?", id).Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrCategoryNotFound
	}
	return nil
}

func (r *productRepository) DeleteCategory(ctx context.Context, id uuid.UUID) error {
	res := r.db.WithContext(ctx).Where("id = ?", id).Delete(&models.Category{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrCategoryNotFound
	}
	return nil
}

func (r *productRepository) GetBrands(ctx context.Context) ([]models.Brand, error) {
	var brands []models.Brand
	if err := r.db.WithContext(ctx).Order("name ASC").Find(&brands).Error; err != nil {
		return nil, fmt.Errorf("failed to fetch brands: %w", err)
	}
	return brands, nil
}

func (r *productRepository) CreateBrand(ctx context.Context, name string) (*models.Brand, error) {
	brand := &models.Brand{Name: strings.TrimSpace(name)}
	if err := r.db.WithContext(ctx).Create(brand).Error; err != nil {
		return nil, fmt.Errorf("failed to create brand: %w", err)
	}
	return brand, nil
}

func (r *productRepository) UpdateBrand(ctx context.Context, id uuid.UUID, name string) error {
	res := r.db.WithContext(ctx).Model(&models.Brand{}).Where("id = ?", id).Update("name", strings.TrimSpace(name))
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrBrandNotFound
	}
	return nil
}

func (r *productRepository) DeleteBrand(ctx context.Context, id uuid.UUID) error {
	res := r.db.WithContext(ctx).Where("id = ?", id).Delete(&models.Brand{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrBrandNotFound
	}
	return nil
}

func (r *productRepository) CreateAttribute(ctx context.Context, name string) (*models.AttributeType, error) {
	attr := &models.AttributeType{Name: strings.TrimSpace(name)}
	if err := r.db.WithContext(ctx).Create(attr).Error; err != nil {
		return nil, fmt.Errorf("failed to create attribute: %w", err)
	}
	return attr, nil
}

func (r *productRepository) GetAttributeTypes(ctx context.Context) ([]models.AttributeType, error) {
	var types []models.AttributeType
	if err := r.db.WithContext(ctx).Preload("Values").Order("name ASC").Find(&types).Error; err != nil {
		return nil, fmt.Errorf("failed to fetch attribute types: %w", err)
	}
	return types, nil
}

func (r *productRepository) GetAttributeByID(ctx context.Context, id uuid.UUID) (*models.AttributeType, error) {
	var attr models.AttributeType
	if err := r.db.WithContext(ctx).Preload("Values").First(&attr, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrAttributeNotFound
		}
		return nil, err
	}
	return &attr, nil
}

func (r *productRepository) CreateAttributeValue(ctx context.Context, req dto.CreateAttributeValueRequest, typeID uuid.UUID) (*models.AttributeValue, error) {
	val := &models.AttributeValue{
		Value:           strings.TrimSpace(req.Value),
		AttributeTypeID: typeID,
		MetaInfo:        strings.TrimSpace(req.MetaInfo),
	}
	if err := r.db.WithContext(ctx).Create(val).Error; err != nil {
		return nil, fmt.Errorf("failed to create attribute value: %w", err)
	}
	return val, nil
}

func (r *productRepository) GetAttributeValuesByAttributeID(ctx context.Context, attributeID uuid.UUID) ([]dto.AttributeValueResponse, error) {
	var values []dto.AttributeValueResponse
	err := r.db.WithContext(ctx).Model(&models.AttributeValue{}).
		Select("id, attribute_type_id, value, meta_info").
		Where("attribute_type_id = ?", attributeID).
		Order("value ASC").
		Find(&values).Error
	if err != nil {
		return nil, fmt.Errorf("failed to fetch attribute values: %w", err)
	}
	return values, nil
}

func (r *productRepository) GetAllAttributeValues(ctx context.Context) ([]dto.AttributeValueResponse, error) {
	var values []dto.AttributeValueResponse
	err := r.db.WithContext(ctx).
		Table("attribute_values av").
		Select("av.id, av.attribute_type_id, at.name AS attribute_name, av.value, av.meta_info").
		Joins("JOIN attribute_types at ON at.id = av.attribute_type_id").
		Order("at.name ASC, av.value ASC").
		Scan(&values).Error
	return values, err
}

func (r *productRepository) GetAttributeValueByID(ctx context.Context, id uuid.UUID) (*dto.AttributeValueResponse, error) {
	var val dto.AttributeValueResponse
	err := r.db.WithContext(ctx).
		Table("attribute_values av").
		Select("av.id, av.attribute_type_id, at.name AS attribute_name, av.value, av.meta_info").
		Joins("JOIN attribute_types at ON at.id = av.attribute_type_id").
		Where("av.id = ?", id).
		Take(&val).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrAttributeNotFound
		}
		return nil, err
	}
	return &val, nil
}

// ==========================================
// PRIVATE HELPERS
// ==========================================

func (r *productRepository) hydrateProductsWithDefaultVariants(ctx context.Context, products []models.Product) ([]dto.ProductResponse, error) {
	productIDs := extractProductIDs(products)
	var variants []models.ProductVariant
	if err := r.db.WithContext(ctx).
		Where("product_id IN ? AND deleted_at IS NULL AND status = ?", productIDs, models.ProductActive).
		Preload("Images", func(db *gorm.DB) *gorm.DB {
			return db.Where("deleted_at IS NULL").Order("is_primary DESC, sort_order ASC")
		}).
		Order("is_default DESC, price ASC").
		Find(&variants).Error; err != nil {
		return nil, fmt.Errorf("failed to fetch product variants: %w", err)
	}
	return buildProductResponses(products, variants, nil, false), nil
}

func (r *productRepository) fetchWishlistMap(ctx context.Context, userID *uuid.UUID, productIDs []uuid.UUID) map[uuid.UUID]bool {
	wishlistMap := make(map[uuid.UUID]bool)
	if userID == nil || len(productIDs) == 0 {
		return wishlistMap
	}

	var wProductIDs []uuid.UUID
	_ = r.db.WithContext(ctx).Table(tableWishlistItems).
		Joins("JOIN product_variants pv ON pv.id = wi.variant_id").
		Joins("JOIN wishlists w ON w.id = wi.wishlist_id").
		Where("w.user_id = ? AND pv.product_id IN ?", *userID, productIDs).
		Pluck("DISTINCT pv.product_id", &wProductIDs).Error

	for _, id := range wProductIDs {
		wishlistMap[id] = true
	}
	return wishlistMap
}

func applyProductFilters(query *gorm.DB, f ProductQueryFilter, isAdmin bool) *gorm.DB {
	if s := strings.TrimSpace(f.Search); s != "" {
		pattern := "%" + s + "%"
		query = query.Where(
			"products.name ILIKE ? OR products.short_description ILIKE ? OR brands.name ILIKE ? OR EXISTS (SELECT 1 FROM product_variants pv WHERE pv.product_id = products.id AND pv.deleted_at IS NULL AND pv.sku ILIKE ?)",
			pattern, pattern, pattern, pattern,
		)
	}

	if b := strings.TrimSpace(f.Brand); b != "" {
		parts := strings.Split(b, ",")
		names := make([]string, 0, len(parts))
		for _, part := range parts {
			if cleaned := strings.ToLower(strings.TrimSpace(part)); cleaned != "" {
				names = append(names, cleaned)
			}
		}
		if len(names) > 0 {
			query = query.Where("LOWER(brands.name) IN ?", names)
		}
	}

	// Price, discount, and stock filters evaluated against active variants via EXISTS (no duplicate rows!)
	var variantConds []string
	var variantArgs []any

	if !isAdmin {
		variantConds = append(variantConds, "pv.status = ?")
		variantArgs = append(variantArgs, models.ProductActive)
	}
	if minP, err := strconv.ParseFloat(strings.TrimSpace(f.MinPrice), 64); err == nil && minP > 0 {
		variantConds = append(variantConds, "(pv.price * (100 - pv.discount_percent) / 100.0) >= ?")
		variantArgs = append(variantArgs, dto.RupeesToMinorUnits(minP))
	}
	if maxP, err := strconv.ParseFloat(strings.TrimSpace(f.MaxPrice), 64); err == nil && maxP > 0 {
		variantConds = append(variantConds, "(pv.price * (100 - pv.discount_percent) / 100.0) <= ?")
		variantArgs = append(variantArgs, dto.RupeesToMinorUnits(maxP))
	}
	if disc, err := strconv.ParseFloat(strings.TrimSpace(f.Discount), 64); err == nil && disc > 0 {
		variantConds = append(variantConds, "pv.discount_percent >= ?")
		variantArgs = append(variantArgs, disc)
	}
	if strings.EqualFold(strings.TrimSpace(f.InStock), "true") {
		variantConds = append(variantConds, "pv.stock > 0")
	}

	if len(variantArgs) > 0 && (f.MinPrice != "" || f.MaxPrice != "" || f.Discount != "" || strings.EqualFold(f.InStock, "true")) {
		subSQL := "EXISTS (SELECT 1 FROM product_variants pv WHERE pv.product_id = products.id AND pv.deleted_at IS NULL AND " + strings.Join(variantConds, " AND ") + ")"
		query = query.Where(subSQL, variantArgs...)
	}

	return query
}

func resolveSortOrder(sortKey string) string {
	switch strings.ToLower(strings.TrimSpace(sortKey)) {
	case "price_asc":
		return "products.base_price ASC, products.created_at DESC"
	case "price_desc":
		return "products.base_price DESC, products.created_at DESC"
	case "oldest":
		return "products.created_at ASC"
	default:
		return "products.created_at DESC"
	}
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
	if limit > maxPageLimit {
		limit = maxPageLimit
	}
	return (p - 1) * limit, limit
}

func extractProductIDs(products []models.Product) []uuid.UUID {
	ids := make([]uuid.UUID, len(products))
	for i, p := range products {
		ids[i] = p.ID
	}
	return ids
}

func calcFinalPrice(price, discountPercent float64) float64 {
	if discountPercent <= 0 {
		return price
	}
	final := price - (price * discountPercent / 100.0)
	return math.Round(final*100) / 100
}

func buildProductResponses(products []models.Product, variants []models.ProductVariant, wishlistMap map[uuid.UUID]bool, includeAdminFields bool) []dto.ProductResponse {
	variantMap := make(map[uuid.UUID][]dto.ProductVariantResponse)
	stockMap := make(map[uuid.UUID]int)

	for _, v := range variants {
		stockMap[v.ProductID] += v.Stock
		// Storefront listing only needs the first/default variant per card to keep JSON payloads light
		if !includeAdminFields && len(variantMap[v.ProductID]) >= 1 {
			continue
		}

		price := dto.MinorUnitsToRupees(v.Price)
		vResponse := dto.ProductVariantResponse{
			ID:              v.ID.String(),
			SKU:             v.Sku,
			Slug:            v.Slug,
			Price:           price,
			OriginalPrice:   price,
			DiscountPercent: v.DiscountPercent,
			FinalPrice:      calcFinalPrice(price, v.DiscountPercent),
			Stock:           v.Stock,
			IsDefault:       v.IsDefault,
			Images:          mapImagesToDTO(v.Images),
		}
		if includeAdminFields {
			vResponse.Status = string(v.Status)
		}
		variantMap[v.ProductID] = append(variantMap[v.ProductID], vResponse)
	}

	responses := make([]dto.ProductResponse, len(products))
	for i, p := range products {
		resp := dto.ProductResponse{
			ID:             p.ID.String(),
			Slug:           p.Slug,
			Name:           p.Name,
			ShortDesc:      p.ShortDescription,
			BasePrice:      dto.MinorUnitsToRupees(p.BasePrice),
			Currency:       p.Currency,
			Status:         string(p.Status),
			IsReturnable:   p.IsReturnable,
			IsCodAvailable: p.IsCodAvailable,
			CreatedAt:      p.CreatedAt,
			IsWishlisted:   wishlistMap != nil && wishlistMap[p.ID],
			TotalStock:     stockMap[p.ID],
			Brand: dto.BrandResponse{
				ID:   p.Brand.ID.String(),
				Name: p.Brand.Name,
			},
			Variants: variantMap[p.ID],
		}

		if p.Category.ID != uuid.Nil {
			resp.Category = &dto.CategoryResponse{
				ID:   p.Category.ID.String(),
				Name: p.Category.Name,
			}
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
			VariantID: img.VariantID.String(),
			URL:       img.ImageURL,
			IsPrimary: img.IsPrimary,
			SortOrder: img.SortOrder,
			PublicID:  img.PublicID,
		}
	}
	return dtos
}
