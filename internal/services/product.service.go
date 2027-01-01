package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"mime/multipart"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/dto"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/repository"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/utils"
	"github.com/redis/go-redis/v9"
)

const (
	cacheKeyProductPrefix = "product:details:"
	cacheKeyFilters       = "catalog:filters:v1"
	cacheKeyNewArrivals   = "catalog:new_arrivals:v1"
	cacheKeyBestSellers   = "catalog:best_sellers:v1"

	productCacheTTL = 15 * time.Minute
	catalogCacheTTL = 10 * time.Minute
	maxUploadConcur = 4
)

var (
	ErrForbiddenAction = errors.New("not authorized to modify this product")
	slugNonAlphaRegex  = regexp.MustCompile(`[^a-z0-9]+`)
)

type ProductService interface {
	CreateProduct(ctx context.Context, req *dto.CreateProductRequest, createdBy uuid.UUID, variantFiles map[int][]*multipart.FileHeader) (*dto.ProductResponse, error)
	GetProductByID(ctx context.Context, productID uuid.UUID, userID *uuid.UUID) (*dto.ProductResponse, error)
	UpdateProduct(ctx context.Context, productID, actorID uuid.UUID, isAdmin bool, req *dto.UpdateProductRequest) (*dto.ProductResponse, error)
	UpdateProductStatus(ctx context.Context, productID, actorID uuid.UUID, isAdmin bool, status string) error
	DeleteProduct(ctx context.Context, productID, actorID uuid.UUID, isAdmin bool) error

	AddVariant(ctx context.Context, productID uuid.UUID, input dto.CreateVariantInput, files []*multipart.FileHeader) (*models.ProductVariant, error)
	UpdateVariant(ctx context.Context, variantID uuid.UUID, req *dto.UpdateVariantRequest) error
	DeleteVariant(ctx context.Context, variantID uuid.UUID) error
	AdjustVariantStock(ctx context.Context, variantID uuid.UUID, req *dto.AdjustStockRequest) (int, error)
	ReorderImages(ctx context.Context, req dto.ReorderProductImagesRequest) error
	DeleteImage(ctx context.Context, imageID uuid.UUID) error

	GetFilters(ctx context.Context) (*dto.FiltersResponse, error)
	GetNewArrivals(ctx context.Context, limit int) ([]dto.ProductResponse, error)
	GetBestSellers(ctx context.Context, limit int) ([]dto.ProductResponse, error)
	InvalidateCatalogCaches(ctx context.Context)
	InvalidateProductCache(ctx context.Context, productID uuid.UUID)
}

type productService struct {
	repo  repository.ProductRepository
	redis *redis.Client
}

func NewProductService(repo repository.ProductRepository, redisClient *redis.Client) ProductService {
	return &productService{
		repo:  repo,
		redis: redisClient,
	}
}

// ==========================================
// CREATE PRODUCT (CONCURRENT MEDIA + ROLLBACK)
// ==========================================

func (s *productService) CreateProduct(
	ctx context.Context,
	req *dto.CreateProductRequest,
	createdBy uuid.UUID,
	variantFiles map[int][]*multipart.FileHeader,
) (*dto.ProductResponse, error) {
	brandID, err := uuid.Parse(req.BrandID)
	if err != nil {
		return nil, fmt.Errorf("invalid brand_id: %w", err)
	}
	categoryID, err := uuid.Parse(req.CategoryID)
	if err != nil {
		return nil, fmt.Errorf("invalid category_id: %w", err)
	}

	var variantInputs []dto.CreateVariantInput
	if err := json.Unmarshal([]byte(req.VariantsJSON), &variantInputs); err != nil {
		return nil, fmt.Errorf("invalid variants JSON payload: %w", err)
	}
	if len(variantInputs) == 0 {
		return nil, errors.New("at least one product variant is required")
	}

	// Upload all variant images concurrently before opening the DB transaction
	uploadedImages, uploadedPublicIDs, err := s.uploadAllVariantImages(ctx, variantFiles)
	if err != nil {
		s.cleanupCloudinaryAsync(uploadedPublicIDs)
		return nil, err
	}

	productID := uuid.New()
	productStatus := normalizeProductStatus(req.Status)
	currency := strings.ToUpper(strings.TrimSpace(req.Currency))
	if currency == "" {
		currency = "INR"
	}

	isReturnable := true
	if req.IsReturnable != nil {
		isReturnable = *req.IsReturnable
	}
	isCod := true
	if req.IsCodAvailable != nil {
		isCod = *req.IsCodAvailable
	}

	hasExplicitDefault := false
	for _, vi := range variantInputs {
		if vi.IsDefault {
			hasExplicitDefault = true
			break
		}
	}

	variants := make([]models.ProductVariant, 0, len(variantInputs))
	variantAttrMap := make(map[uuid.UUID][]uuid.UUID, len(variantInputs))
	var minBasePrice int64 = -1

	for idx, vi := range variantInputs {
		if strings.TrimSpace(vi.SKU) == "" {
			s.cleanupCloudinaryAsync(uploadedPublicIDs)
			return nil, fmt.Errorf("variant #%d: SKU is required", idx+1)
		}
		if vi.Price <= 0 {
			s.cleanupCloudinaryAsync(uploadedPublicIDs)
			return nil, fmt.Errorf("variant #%d: price must be greater than 0", idx+1)
		}
		if vi.Stock < 0 {
			s.cleanupCloudinaryAsync(uploadedPublicIDs)
			return nil, fmt.Errorf("variant #%d: stock cannot be negative", idx+1)
		}

		attrIDs := make([]uuid.UUID, 0, len(vi.AttributeValueIDs))
		for _, rawAttrID := range vi.AttributeValueIDs {
			parsed, err := uuid.Parse(rawAttrID)
			if err != nil {
				s.cleanupCloudinaryAsync(uploadedPublicIDs)
				return nil, fmt.Errorf("variant #%d: invalid attribute value ID %q", idx+1, rawAttrID)
			}
			attrIDs = append(attrIDs, parsed)
		}

		variantID := uuid.New()
		minorPrice := dto.RupeesToMinorUnits(vi.Price)
		if minBasePrice == -1 || minorPrice < minBasePrice {
			minBasePrice = minorPrice
		}

		vStatus := normalizeProductStatus(vi.Status)
		if vi.Status == "" {
			vStatus = models.ProductActive
		}

		isDef := vi.IsDefault
		if !hasExplicitDefault && idx == 0 {
			isDef = true
		}

		varImgs := uploadedImages[idx]
		for imgIdx := range varImgs {
			varImgs[imgIdx].VariantID = variantID
			varImgs[imgIdx].IsPrimary = imgIdx == vi.PrimaryIndex
		}

		variants = append(variants, models.ProductVariant{
			ID:              variantID,
			ProductID:       productID,
			Sku:             strings.ToUpper(strings.TrimSpace(vi.SKU)),
			Price:           minorPrice,
			DiscountPercent: vi.DiscountPercent,
			IsDefault:       isDef,
			Stock:           vi.Stock,
			Status:          vStatus,
			WeightGrams:     vi.WeightGrams,
			LengthCm:        vi.LengthCm,
			BreadthCm:       vi.BreadthCm,
			HeightCm:        vi.HeightCm,
			HSNCode:         strings.TrimSpace(vi.HSNCode),
			TaxRatePercent:  vi.TaxRatePercent,
			Slug:            generateUniqueSlug(vi.SKU),
			Images:          varImgs,
		})
		variantAttrMap[variantID] = attrIDs
	}

	product := &models.Product{
		ID:               productID,
		Name:             strings.TrimSpace(req.Name),
		BrandID:          brandID,
		CategoryID:       categoryID,
		ShortDescription: strings.TrimSpace(req.ShortDescription),
		Description:      strings.TrimSpace(req.Description),
		BasePrice:        minBasePrice,
		Currency:         currency,
		Status:           productStatus,
		IsReturnable:     isReturnable,
		IsCodAvailable:   isCod,
		CreatedBy:        createdBy,
		Slug:             generateUniqueSlug(req.Name),
		Variants:         variants,
	}

	if err := s.repo.CreateProduct(ctx, product, variantAttrMap); err != nil {
		s.cleanupCloudinaryAsync(uploadedPublicIDs)
		return nil, err
	}

	s.InvalidateCatalogCaches(ctx)
	return s.repo.GetProductByUUID(ctx, productID)
}

// ==========================================
// PRODUCT READS WITH REDIS CACHE-ASIDE
// ==========================================

func (s *productService) GetProductByID(ctx context.Context, productID uuid.UUID, userID *uuid.UUID) (*dto.ProductResponse, error) {
	cacheKey := cacheKeyProductPrefix + productID.String()

	if cached, ok := s.getJSONCache(ctx, cacheKey); ok {
		var resp dto.ProductResponse
		if err := json.Unmarshal(cached, &resp); err == nil {
			if userID != nil {
				resp.IsWishlisted = s.repo.IsProductWishlisted(ctx, *userID, productID)
			}
			return &resp, nil
		}
	}

	product, err := s.repo.GetProductByUUID(ctx, productID)
	if err != nil {
		return nil, err
	}

	s.setJSONCache(ctx, cacheKey, product, productCacheTTL)

	if userID != nil {
		product.IsWishlisted = s.repo.IsProductWishlisted(ctx, *userID, productID)
	}
	return product, nil
}

func (s *productService) GetFilters(ctx context.Context) (*dto.FiltersResponse, error) {
	if cached, ok := s.getJSONCache(ctx, cacheKeyFilters); ok {
		var filters dto.FiltersResponse
		if err := json.Unmarshal(cached, &filters); err == nil {
			return &filters, nil
		}
	}

	brands, err := s.repo.GetBrands(ctx)
	if err != nil {
		return nil, err
	}
	categories, err := s.repo.GetAllCategories(ctx)
	if err != nil {
		return nil, err
	}
	attrTypes, err := s.repo.GetAttributeTypes(ctx)
	if err != nil {
		return nil, err
	}
	priceRange, _ := s.repo.GetPriceRange(ctx)

	brandDTOs := make([]dto.BrandResponse, len(brands))
	for i, b := range brands {
		brandDTOs[i] = dto.BrandResponse{ID: b.ID.String(), Name: b.Name}
	}

	catDTOs := make([]dto.CategoryResponse, len(categories))
	for i, c := range categories {
		var pid *string
		if c.ParentID != nil {
			v := c.ParentID.String()
			pid = &v
		}
		catDTOs[i] = dto.CategoryResponse{ID: c.ID.String(), Name: c.Name, ParentID: pid}
	}

	attrDTOs := make([]dto.AttributeTypeResponse, len(attrTypes))
	for i, at := range attrTypes {
		vals := make([]dto.AttributeValueResponse, len(at.Values))
		for j, v := range at.Values {
			vals[j] = dto.AttributeValueResponse{
				ID:       v.ID.String(),
				Value:    v.Value,
				MetaInfo: v.MetaInfo,
			}
		}
		attrDTOs[i] = dto.AttributeTypeResponse{
			ID:     at.ID.String(),
			Name:   at.Name,
			Values: vals,
		}
	}

	resp := &dto.FiltersResponse{
		Brands:     brandDTOs,
		Categories: catDTOs,
		Attributes: attrDTOs,
		PriceRange: priceRange,
	}

	s.setJSONCache(ctx, cacheKeyFilters, resp, catalogCacheTTL)
	return resp, nil
}

func (s *productService) GetNewArrivals(ctx context.Context, limit int) ([]dto.ProductResponse, error) {
	if limit <= 0 {
		limit = 12
	}
	if limit == 12 {
		if cached, ok := s.getJSONCache(ctx, cacheKeyNewArrivals); ok {
			var items []dto.ProductResponse
			if err := json.Unmarshal(cached, &items); err == nil {
				return items, nil
			}
		}
	}

	items, err := s.repo.GetNewArrivals(ctx, limit)
	if err != nil {
		return nil, err
	}
	if limit == 12 {
		s.setJSONCache(ctx, cacheKeyNewArrivals, items, catalogCacheTTL)
	}
	return items, nil
}

func (s *productService) GetBestSellers(ctx context.Context, limit int) ([]dto.ProductResponse, error) {
	if limit <= 0 {
		limit = 12
	}
	if limit == 12 {
		if cached, ok := s.getJSONCache(ctx, cacheKeyBestSellers); ok {
			var items []dto.ProductResponse
			if err := json.Unmarshal(cached, &items); err == nil {
				return items, nil
			}
		}
	}

	items, err := s.repo.GetBestSellers(ctx, limit)
	if err != nil {
		return nil, err
	}
	if limit == 12 {
		s.setJSONCache(ctx, cacheKeyBestSellers, items, catalogCacheTTL)
	}
	return items, nil
}

// ==========================================
// UPDATES, STATUS, STOCK & DELETES
// ==========================================

func (s *productService) UpdateProduct(ctx context.Context, productID, actorID uuid.UUID, isAdmin bool, req *dto.UpdateProductRequest) (*dto.ProductResponse, error) {
	existing, err := s.repo.GetProductModelByUUID(ctx, productID)
	if err != nil {
		return nil, err
	}
	if !isAdmin && existing.CreatedBy != actorID {
		return nil, ErrForbiddenAction
	}

	updates := make(map[string]any)
	if req.Name != nil {
		updates["name"] = strings.TrimSpace(*req.Name)
	}
	if req.BrandID != nil {
		updates["brand_id"] = *req.BrandID
	}
	if req.CategoryID != nil {
		updates["category_id"] = *req.CategoryID
	}
	if req.ShortDescription != nil {
		updates["short_description"] = strings.TrimSpace(*req.ShortDescription)
	}
	if req.Description != nil {
		updates["description"] = strings.TrimSpace(*req.Description)
	}
	if req.Currency != nil {
		updates["currency"] = strings.ToUpper(strings.TrimSpace(*req.Currency))
	}
	if req.Status != nil {
		updates["status"] = normalizeProductStatus(*req.Status)
	}
	if req.IsReturnable != nil {
		updates["is_returnable"] = *req.IsReturnable
	}
	if req.IsCodAvailable != nil {
		updates["is_cod_available"] = *req.IsCodAvailable
	}

	if len(updates) > 0 {
		if err := s.repo.UpdateProductFields(ctx, productID, updates); err != nil {
			return nil, err
		}
		s.InvalidateProductCache(ctx, productID)
		s.InvalidateCatalogCaches(ctx)
	}

	return s.repo.GetProductByUUID(ctx, productID)
}

func (s *productService) UpdateProductStatus(ctx context.Context, productID, actorID uuid.UUID, isAdmin bool, status string) error {
	existing, err := s.repo.GetProductModelByUUID(ctx, productID)
	if err != nil {
		return err
	}
	if !isAdmin && existing.CreatedBy != actorID {
		return ErrForbiddenAction
	}

	if err := s.repo.UpdateProductFields(ctx, productID, map[string]any{
		"status": normalizeProductStatus(status),
	}); err != nil {
		return err
	}

	s.InvalidateProductCache(ctx, productID)
	s.InvalidateCatalogCaches(ctx)
	return nil
}

func (s *productService) DeleteProduct(ctx context.Context, productID, actorID uuid.UUID, isAdmin bool) error {
	existing, err := s.repo.GetProductModelByUUID(ctx, productID)
	if err != nil {
		return err
	}
	if !isAdmin && existing.CreatedBy != actorID {
		return ErrForbiddenAction
	}

	publicIDs, err := s.repo.DeleteProduct(ctx, productID)
	if err != nil {
		return err
	}

	s.InvalidateProductCache(ctx, productID)
	s.InvalidateCatalogCaches(ctx)
	s.cleanupCloudinaryAsync(publicIDs)
	return nil
}

func (s *productService) AddVariant(ctx context.Context, productID uuid.UUID, input dto.CreateVariantInput, files []*multipart.FileHeader) (*models.ProductVariant, error) {
	if _, err := s.repo.GetProductModelByUUID(ctx, productID); err != nil {
		return nil, err
	}

	uploadedMap, publicIDs, err := s.uploadAllVariantImages(ctx, map[int][]*multipart.FileHeader{0: files})
	if err != nil {
		s.cleanupCloudinaryAsync(publicIDs)
		return nil, err
	}

	variantID := uuid.New()
	imgs := uploadedMap[0]
	for i := range imgs {
		imgs[i].VariantID = variantID
		imgs[i].IsPrimary = i == input.PrimaryIndex
	}

	attrIDs := make([]uuid.UUID, 0, len(input.AttributeValueIDs))
	for _, raw := range input.AttributeValueIDs {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			s.cleanupCloudinaryAsync(publicIDs)
			return nil, fmt.Errorf("invalid attribute_value_id %q", raw)
		}
		attrIDs = append(attrIDs, parsed)
	}

	variant := &models.ProductVariant{
		ID:              variantID,
		ProductID:       productID,
		Sku:             strings.ToUpper(strings.TrimSpace(input.SKU)),
		Price:           dto.RupeesToMinorUnits(input.Price),
		DiscountPercent: input.DiscountPercent,
		IsDefault:       input.IsDefault,
		Stock:           input.Stock,
		Status:          normalizeProductStatus(input.Status),
		WeightGrams:     input.WeightGrams,
		HSNCode:         strings.TrimSpace(input.HSNCode),
		TaxRatePercent:  input.TaxRatePercent,
		Slug:            generateUniqueSlug(input.SKU),
		Images:          imgs,
	}

	if err := s.repo.AddVariant(ctx, variant, attrIDs); err != nil {
		s.cleanupCloudinaryAsync(publicIDs)
		return nil, err
	}

	s.InvalidateProductCache(ctx, productID)
	s.InvalidateCatalogCaches(ctx)
	return variant, nil
}

func (s *productService) UpdateVariant(ctx context.Context, variantID uuid.UUID, req *dto.UpdateVariantRequest) error {
	updates := make(map[string]any)
	if req.SKU != nil {
		updates["sku"] = strings.ToUpper(strings.TrimSpace(*req.SKU))
	}
	if req.Price != nil {
		updates["price"] = dto.RupeesToMinorUnits(*req.Price)
	}
	if req.Stock != nil {
		updates["stock"] = *req.Stock
	}
	if req.DiscountPercent != nil {
		updates["discount_percent"] = *req.DiscountPercent
	}
	if req.IsDefault != nil {
		updates["is_default"] = *req.IsDefault
	}
	if req.Status != nil {
		updates["status"] = normalizeProductStatus(*req.Status)
	}
	if req.WeightGrams != nil {
		updates["weight_grams"] = *req.WeightGrams
	}
	if req.HSNCode != nil {
		updates["hsn_code"] = strings.TrimSpace(*req.HSNCode)
	}
	if req.TaxRatePercent != nil {
		updates["tax_rate_percent"] = *req.TaxRatePercent
	}

	if len(updates) == 0 {
		return nil
	}

	productID, err := s.repo.UpdateVariantFields(ctx, variantID, updates)
	if err != nil {
		return err
	}

	s.InvalidateProductCache(ctx, productID)
	s.InvalidateCatalogCaches(ctx)
	return nil
}

func (s *productService) DeleteVariant(ctx context.Context, variantID uuid.UUID) error {
	productID, publicIDs, err := s.repo.DeleteVariant(ctx, variantID)
	if err != nil {
		return err
	}
	s.InvalidateProductCache(ctx, productID)
	s.InvalidateCatalogCaches(ctx)
	s.cleanupCloudinaryAsync(publicIDs)
	return nil
}

func (s *productService) AdjustVariantStock(ctx context.Context, variantID uuid.UUID, req *dto.AdjustStockRequest) (int, error) {
	if req.Delta == nil && req.NewStock == nil {
		return 0, errors.New("provide either delta or new_stock")
	}
	nextStock, productID, err := s.repo.AdjustVariantStock(ctx, variantID, req.Delta, req.NewStock)
	if err != nil {
		return 0, err
	}
	s.InvalidateProductCache(ctx, productID)
	return nextStock, nil
}

func (s *productService) ReorderImages(ctx context.Context, req dto.ReorderProductImagesRequest) error {
	if err := s.repo.ReorderProductImages(ctx, req); err != nil {
		return err
	}
	if pid, err := uuid.Parse(req.ProductID); err == nil {
		s.InvalidateProductCache(ctx, pid)
	}
	return nil
}

func (s *productService) DeleteImage(ctx context.Context, imageID uuid.UUID) error {
	publicID, productID, err := s.repo.DeleteProductImage(ctx, imageID)
	if err != nil {
		return err
	}
	if productID != uuid.Nil {
		s.InvalidateProductCache(ctx, productID)
	}
	if publicID != "" {
		s.cleanupCloudinaryAsync([]string{publicID})
	}
	return nil
}

// ==========================================
// CACHE & MEDIA HELPERS
// ==========================================

func (s *productService) InvalidateProductCache(ctx context.Context, productID uuid.UUID) {
	if s.redis == nil || productID == uuid.Nil {
		return
	}
	if err := s.redis.Del(ctx, cacheKeyProductPrefix+productID.String()).Err(); err != nil {
		log.Printf("[CACHE] failed to delete product key %s: %v", productID, err)
	}
}

func (s *productService) InvalidateCatalogCaches(ctx context.Context) {
	if s.redis == nil {
		return
	}
	_ = s.redis.Del(ctx, cacheKeyFilters, cacheKeyNewArrivals, cacheKeyBestSellers).Err()
}

func (s *productService) getJSONCache(ctx context.Context, key string) ([]byte, bool) {
	if s.redis == nil {
		return nil, false
	}
	val, err := s.redis.Get(ctx, key).Bytes()
	if err != nil || len(val) == 0 {
		return nil, false
	}
	return val, true
}

func (s *productService) setJSONCache(ctx context.Context, key string, data any, ttl time.Duration) {
	if s.redis == nil {
		return
	}
	bytes, err := json.Marshal(data)
	if err != nil {
		return
	}
	_ = s.redis.Set(ctx, key, bytes, ttl).Err()
}

func (s *productService) uploadAllVariantImages(
	ctx context.Context,
	variantFiles map[int][]*multipart.FileHeader,
) (map[int][]models.ProductImage, []string, error) {
	type uploadJob struct {
		variantIdx int
		sortOrder  int
		file       *multipart.FileHeader
	}

	var jobs []uploadJob
	for vIdx, files := range variantFiles {
		for sortIdx, fh := range files {
			jobs = append(jobs, uploadJob{variantIdx: vIdx, sortOrder: sortIdx, file: fh})
		}
	}

	resultMap := make(map[int][]models.ProductImage)
	if len(jobs) == 0 {
		return resultMap, nil, nil
	}

	var (
		mu        sync.Mutex
		wg        sync.WaitGroup
		sem       = make(chan struct{}, maxUploadConcur)
		firstErr  error
		publicIDs []string
	)

	for vIdx, files := range variantFiles {
		resultMap[vIdx] = make([]models.ProductImage, len(files))
	}

	for _, job := range jobs {
		wg.Add(1)
		sem <- struct{}{}

		go func(j uploadJob) {
			defer wg.Done()
			defer func() { <-sem }()

			url, pubID, err := uploadVariantFile(ctx, j.file)
			mu.Lock()
			defer mu.Unlock()

			if err != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("variant #%d image upload failed: %w", j.variantIdx+1, err)
				}
				return
			}

			publicIDs = append(publicIDs, pubID)
			resultMap[j.variantIdx][j.sortOrder] = models.ProductImage{
				ImageURL:  url,
				PublicID:  pubID,
				SortOrder: j.sortOrder,
			}
		}(job)
	}

	wg.Wait()
	if firstErr != nil {
		return nil, publicIDs, firstErr
	}
	return resultMap, publicIDs, nil
}

func uploadVariantFile(ctx context.Context, fh *multipart.FileHeader) (string, string, error) {
	res, err := utils.UploadFileToCloudinaryWithContext(ctx, fh, "products")
	if err != nil {
		return "", "", err
	}
	return res.ImageUrl, res.Public_Id, nil
}

func (s *productService) cleanupCloudinaryAsync(publicIDs []string) {
	if len(publicIDs) == 0 {
		return
	}
	go func(ids []string) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		for _, pid := range ids {
			if pid == "" {
				continue
			}
			if err := utils.DeleteFileFromCloudinaryWithContext(ctx, pid); err != nil {
				log.Printf("[CLOUDINARY] failed to delete orphan asset %s: %v", pid, err)
			}
		}
	}(publicIDs)
}

func normalizeProductStatus(raw string) models.ProductStatus {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "published", "active":
		return models.ProductActive
	case "inactive":
		return models.ProductInactive
	case "archived":
		return models.ProductArchived
	default:
		return models.ProductDraft
	}
}

func generateUniqueSlug(input string) string {
	base := strings.ToLower(strings.TrimSpace(input))
	base = slugNonAlphaRegex.ReplaceAllString(base, "-")
	base = strings.Trim(base, "-")
	if len(base) > 90 {
		base = strings.TrimRight(base[:90], "-")
	}
	if base == "" {
		base = "item"
	}
	return fmt.Sprintf("%s-%s", base, uuid.NewString()[:8])
}
