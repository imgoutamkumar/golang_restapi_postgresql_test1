package services

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/dto"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/repository"
	"gorm.io/gorm"
)

type WishlistService interface {
	IsItemExists(ctx context.Context, wishlistID, variantID uuid.UUID) (bool, error)
	GetWishlistedVariantIDs(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
	GetProductIDsFromVariantIDs(ctx context.Context, variantIDs []uuid.UUID) ([]uuid.UUID, error)
	GetUserWishlist(ctx context.Context, userID uuid.UUID) (*dto.WishlistResponse, error)
	ToggleItem(ctx context.Context, userID, variantID uuid.UUID) (added bool, err error)
}

type wishlistService struct {
	wishlistRepo repository.WishlistRepository
	productRepo  repository.ProductRepository
}

func NewWishlistService(wishlistRepo repository.WishlistRepository, productRepo repository.ProductRepository) WishlistService {
	return &wishlistService{
		wishlistRepo: wishlistRepo,
		productRepo:  productRepo,
	}
}

func (s *wishlistService) IsItemExists(ctx context.Context, wishlistID, variantID uuid.UUID) (bool, error) {
	_, err := s.wishlistRepo.GetWishlistItemByVariantID(ctx, wishlistID, variantID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, fmt.Errorf("check wishlist item: %w", err)
	}
	return true, nil
}

func (s *wishlistService) GetWishlistedVariantIDs(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	wishlist, err := s.wishlistRepo.GetWishlistByUserID(ctx, userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return []uuid.UUID{}, nil
		}
		return nil, fmt.Errorf("fetch wishlist for user %s: %w", userID, err)
	}

	ids := make([]uuid.UUID, len(wishlist.Items))
	for i, item := range wishlist.Items {
		ids[i] = item.VariantID
	}
	return ids, nil
}

func (s *wishlistService) GetProductIDsFromVariantIDs(ctx context.Context, variantIDs []uuid.UUID) ([]uuid.UUID, error) {
	if len(variantIDs) == 0 {
		return []uuid.UUID{}, nil
	}
	return s.productRepo.GetProductIDsFromVariantIDs(ctx, variantIDs)
}

func (s *wishlistService) GetUserWishlist(ctx context.Context, userID uuid.UUID) (*dto.WishlistResponse, error) {
	wishlist, err := s.wishlistRepo.GetWishlistWithDetails(ctx, userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return &dto.WishlistResponse{
				Name:  "My Wishlist",
				Total: 0,
				Items: []dto.WishlistItemResponse{},
			}, nil
		}
		return nil, err
	}

	items := make([]dto.WishlistItemResponse, 0, len(wishlist.Items))
	for _, wi := range wishlist.Items {
		v := wi.Variant
		if v.ID == uuid.Nil {
			continue
		}

		imgURL := ""
		if len(v.Images) > 0 {
			imgURL = v.Images[0].ImageURL
		}

		attrs := make(map[string]string, len(v.VariantAttributes))
		for _, va := range v.VariantAttributes {
			if va.AttributeValue.AttributeType.Name != "" {
				attrs[va.AttributeValue.AttributeType.Name] = va.AttributeValue.Value
			}
		}

		mrp := dto.MinorUnitsToRupees(v.Price)
		finalPrice := mrp
		if v.DiscountPercent > 0 {
			finalPrice = math.Round((mrp-(mrp*v.DiscountPercent/100.0))*100) / 100
		}

		items = append(items, dto.WishlistItemResponse{
			ID:              wi.ID.String(),
			VariantID:       v.ID.String(),
			ProductID:       v.ProductID.String(),
			ProductName:     v.Product.Name,
			BrandName:       v.Product.Brand.Name,
			SKU:             v.Sku,
			ImageURL:        imgURL,
			Attributes:      attrs,
			Price:           mrp,
			DiscountPercent: v.DiscountPercent,
			FinalPrice:      finalPrice,
			Stock:           v.Stock,
			InStock:         v.Stock > 0 && v.Status == models.ProductActive,
			AddedAt:         wi.CreatedAt,
		})
	}

	return &dto.WishlistResponse{
		WishlistID: wishlist.ID.String(),
		Name:       wishlist.Name,
		Total:      len(items),
		Items:      items,
	}, nil
}

func (s *wishlistService) ToggleItem(ctx context.Context, userID, variantID uuid.UUID) (bool, error) {
	// Ensure variant exists before adding
	if _, err := s.productRepo.GetVariantByVariantID(ctx, variantID); err != nil {
		return false, err
	}

	wishlist, err := s.wishlistRepo.GetOrCreateDefaultWishlist(ctx, userID)
	if err != nil {
		return false, err
	}

	exists, err := s.IsItemExists(ctx, wishlist.ID, variantID)
	if err != nil {
		return false, err
	}

	if exists {
		if err := s.wishlistRepo.RemoveWishlistItem(ctx, wishlist.ID, variantID); err != nil {
			return false, err
		}
		return false, nil
	}

	if err := s.wishlistRepo.AddNewWishlistItem(ctx, &models.WishlistItem{
		WishlistID: wishlist.ID,
		VariantID:  variantID,
	}); err != nil {
		return false, err
	}
	return true, nil
}
