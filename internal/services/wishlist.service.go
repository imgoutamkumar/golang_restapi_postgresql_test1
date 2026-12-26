package services

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/repository"
	"gorm.io/gorm"
)

// WishlistRepository defines the required database operations for the wishlist service.
// (Defined here in the services package to match your signature perfectly)
type WishlistRepository interface {
	GetWishlistItemByVariantID(ctx context.Context, wishlistID uuid.UUID, variantID uuid.UUID) (*models.WishlistItem, error)
	GetWishlistByUserID(ctx context.Context, userID uuid.UUID) (*models.Wishlist, error)
}

// WishlistService defines the interface for wishlist business logic.
type WishlistService interface {
	IsItemExists(ctx context.Context, wishlistID uuid.UUID, variantID uuid.UUID) (bool, error)
	GetWishlistedVariantIDs(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
	GetProductIDsFromVariantIDs(ctx context.Context, variantIDs []uuid.UUID) ([]uuid.UUID, error)
}

type wishlistService struct {
	wishlistRepo WishlistRepository
	productRepo  repository.ProductRepository
}

// NewWishlistService creates a new instance of WishlistService.
func NewWishlistService(wishlistRepo WishlistRepository, productRepo repository.ProductRepository) WishlistService {
	return &wishlistService{
		wishlistRepo: wishlistRepo,
		productRepo:  productRepo,
	}
}

// IsItemExists checks whether a specific variant already exists in a wishlist.
func (s *wishlistService) IsItemExists(ctx context.Context, wishlistID uuid.UUID, variantID uuid.UUID) (bool, error) {
	_, err := s.wishlistRepo.GetWishlistItemByVariantID(ctx, wishlistID, variantID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, fmt.Errorf("failed to check wishlist item existence: %w", err)
	}

	return true, nil
}

// GetWishlistedVariantIDs retrieves all variant IDs present in a user's wishlist.
func (s *wishlistService) GetWishlistedVariantIDs(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	wishlist, err := s.wishlistRepo.GetWishlistByUserID(ctx, userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return []uuid.UUID{}, nil
		}
		return nil, fmt.Errorf("failed to fetch wishlist for user %s: %w", userID, err)
	}

	variantIDs := make([]uuid.UUID, len(wishlist.Items))
	for i, item := range wishlist.Items {
		variantIDs[i] = item.VariantID
	}

	return variantIDs, nil
}

// GetProductIDsFromVariantIDs maps a list of variant IDs to their parent product IDs.
func (s *wishlistService) GetProductIDsFromVariantIDs(ctx context.Context, variantIDs []uuid.UUID) ([]uuid.UUID, error) {
	if len(variantIDs) == 0 {
		return []uuid.UUID{}, nil
	}

	productIDs, err := s.productRepo.GetProductIDsFromVariantIDs(ctx, variantIDs)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch product IDs from variant IDs: %w", err)
	}

	return productIDs, nil
}