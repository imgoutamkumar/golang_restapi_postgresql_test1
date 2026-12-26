package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"sync"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/errgroup"

	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/dto"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/repository"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/utils"
)

// ErrCacheMiss is returned when an item is not found in Redis.
var ErrCacheMiss = errors.New("item not found in cache")

// ProductService defines the interface for product business logic.
type ProductService interface {
	GetProductImages(ctx context.Context, productID string) ([]dto.ProductImageResponse, error)
	GetVariantWithCache(ctx context.Context, variantID string) (*models.ProductVariant, error)
	CreateProduct(ctx context.Context, req *dto.CreateProductRequest, userID uuid.UUID, variantFiles map[int][]*multipart.FileHeader) (*models.Product, error)
	GetVariantByID(ctx context.Context, productID string, variantID string) (*dto.ProductVariantResponse, error)
}

type productService struct {
	repo  repository.ProductRepository
	redis *redis.Client
}

// NewProductService creates a new instance of the product service.
func NewProductService(repo repository.ProductRepository, redisClient *redis.Client) ProductService {
	return &productService{
		repo:  repo,
		redis: redisClient,
	}
}

// GetProductImages retrieves all images for a specific product.
func (s *productService) GetProductImages(ctx context.Context, productID string) ([]dto.ProductImageResponse, error) {
	images, err := s.repo.GetImagesByProductID(ctx, productID)
	if err != nil {
		return nil, fmt.Errorf("failed to get product images from repository: %w", err)
	}

	responseImages := make([]dto.ProductImageResponse, len(images))
	for i, img := range images {
		responseImages[i] = dto.ProductImageResponse{
			ID:        img.ID.String(),
			URL:       img.ImageURL,
			IsPrimary: img.IsPrimary,
			PublicID:  img.PublicID,
		}
	}

	return responseImages, nil
}

// GetVariantWithCache attempts to fetch a product variant from Redis cache.
func (s *productService) GetVariantWithCache(ctx context.Context, variantID string) (*models.ProductVariant, error) {
	cacheKey := fmt.Sprintf("product_variant:details:%s", variantID)

	val, err := s.redis.Get(ctx, cacheKey).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return nil, ErrCacheMiss
		}
		// Log this in production, but we return the error to let the caller decide on DB fallback
		return nil, fmt.Errorf("redis error while fetching variant %s: %w", variantID, err)
	}

	var productVariant models.ProductVariant
	if err := json.Unmarshal([]byte(val), &productVariant); err != nil {
		return nil, fmt.Errorf("failed to unmarshal cached variant %s: %w", variantID, err)
	}

	return &productVariant, nil
}

// CreateProduct orchestrates the creation of a product, its variants, and concurrent image uploads.
func (s *productService) CreateProduct(ctx context.Context, req *dto.CreateProductRequest, userID uuid.UUID, variantFiles map[int][]*multipart.FileHeader) (*models.Product, error) {
	brandID, err := uuid.Parse(req.BrandID)
	if err != nil {
		return nil, fmt.Errorf("invalid brand ID format: %w", err)
	}

	categoryID, err := uuid.Parse(req.CategoryID)
	if err != nil {
		return nil, fmt.Errorf("invalid category ID format: %w", err)
	}

	var variantReqs []dto.CreateVariantRequest
	if err := json.Unmarshal([]byte(req.VariantsJSON), &variantReqs); err != nil {
		return nil, fmt.Errorf("failed to parse variants JSON: %w", err)
	}

	product := &models.Product{
		ID:               uuid.New(),
		Name:             req.Name,
		BrandID:          brandID,
		CategoryID:       categoryID,
		ShortDescription: req.ShortDescription,
		Description:      req.Description,
		Status:           models.ProductStatus(req.Status),
		Currency:         req.Currency,
		Slug:             utils.GenerateSlug(req.Name),
		CreatedBy:        userID,                                          // Fixed: Storing UUID as string based on your handler usage
		Variants:         make([]models.ProductVariant, len(variantReqs)), // Pre-allocate to allow pointer mutation
	}

	variantAttrMap := make(map[uuid.UUID][]uuid.UUID)

	var uploadedPublicIDs []string
	var mu sync.Mutex

	eg, _ := errgroup.WithContext(ctx)
	folderPath := fmt.Sprintf("fashion/products/%s", product.ID.String())

	for i, vReq := range variantReqs {
		files := variantFiles[i]
		if len(files) == 0 {
			return nil, fmt.Errorf("images required for variant at index %d", i)
		}
		if vReq.PrimaryIndex < 0 || vReq.PrimaryIndex >= len(files) {
			return nil, fmt.Errorf("invalid primary image index %d for variant index %d", vReq.PrimaryIndex, i)
		}

		// Update the pre-allocated variant slice directly
		vPtr := &product.Variants[i]
		vPtr.ID = uuid.New()
		vPtr.ProductID = product.ID
		vPtr.Sku = vReq.SKU
		vPtr.Price = int64(vReq.Price)
		vPtr.Stock = vReq.Stock
		vPtr.DiscountPercent = vReq.DiscountPercent
		vPtr.IsDefault = *vReq.IsDefault
		vPtr.Status = models.ProductStatus(vReq.Status)
		vPtr.Slug = utils.GenerateSlug(vReq.SKU)
		vPtr.Images = make([]models.ProductImage, len(files))

		// Parse attributes synchronously
		var attrIDs []uuid.UUID
		for _, attrStr := range vReq.AttributeValueIDs {
			parsedID, err := uuid.Parse(attrStr)
			if err != nil {
				return nil, fmt.Errorf("invalid attribute ID format '%s': %w", attrStr, err)
			}
			attrIDs = append(attrIDs, parsedID)
		}
		variantAttrMap[vPtr.ID] = attrIDs

		// Schedule concurrent uploads
		for imgIdx, fileHeader := range files {
			imgIdx, fileHeader := imgIdx, fileHeader // Capture for goroutine closure

			eg.Go(func() error {
				// Note: If Cloudinary utility supports Context, pass egCtx to it for cancellation support.
				uploadData, err := utils.UploadFileToCloudinary(fileHeader, folderPath)
				if err != nil {
					return fmt.Errorf("failed to upload image %s: %w", fileHeader.Filename, err)
				}

				// Thread-safe update of the specific index in the slice (no mutex needed for this)
				vPtr.Images[imgIdx] = models.ProductImage{
					VariantID: vPtr.ID,
					ImageURL:  uploadData.ImageUrl,
					IsPrimary: imgIdx == vReq.PrimaryIndex,
					SortOrder: imgIdx,
					PublicID:  uploadData.Public_Id,
				}

				// Mutex required ONLY for appending to the shared tracker slice
				mu.Lock()
				uploadedPublicIDs = append(uploadedPublicIDs, uploadData.Public_Id)
				mu.Unlock()

				return nil
			})
		}
	}

	// Wait for all uploads to complete
	if err := eg.Wait(); err != nil {
		s.cleanupUploadedImages(uploadedPublicIDs) // Rollback partial uploads
		return nil, err
	}

	// Save everything via the repository layer (Handles DB Transaction)
	if err := s.repo.CreateProduct(ctx, product, variantAttrMap); err != nil {
		s.cleanupUploadedImages(uploadedPublicIDs) // Rollback if DB commit fails
		return nil, fmt.Errorf("failed to save product to database: %w", err)
	}

	return product, nil
}

// GetVariantByID retrieves a specific variant directly from the DB.
func (s *productService) GetVariantByID(ctx context.Context, productID string, variantID string) (*dto.ProductVariantResponse, error) {
	productVariant, err := s.repo.GetVariantByID(ctx, productID, variantID)
	if err != nil {
		return nil, fmt.Errorf("failed to retrieve product variant (ID: %s): %w", variantID, err)
	}
	return productVariant, nil
}

// cleanupUploadedImages acts as a rollback mechanism for third-party storage.
// It is fired synchronously here to guarantee cleanup before returning an error to the user.
func (s *productService) cleanupUploadedImages(publicIDs []string) {
	for _, publicID := range publicIDs {
		// Log errors internally if deletion fails; don't break the rollback loop.
		if err := utils.DeleteFileFromCloudinary(publicID); err != nil {
			fmt.Printf("[Cleanup Warning] Failed to delete orphaned image %s from Cloudinary: %v\n", publicID, err)
		}
	}
}
