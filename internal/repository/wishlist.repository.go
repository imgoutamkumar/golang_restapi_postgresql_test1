package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"gorm.io/gorm"
)

// WishlistRepository defines the interface for wishlist database operations.
type WishlistRepository interface {
	CreateWishlist(ctx context.Context, wishlist *models.Wishlist) (*models.Wishlist, error)
	GetDefaultWishlistByUserID(ctx context.Context, userID uuid.UUID) (*models.Wishlist, error)
	GetWishlistByUserID(ctx context.Context, userID uuid.UUID) (*models.Wishlist, error)
	AddNewWishlistItem(ctx context.Context, wishlistItem *models.WishlistItem) error
	GetWishlistItemByVariantID(ctx context.Context, wishlistID uuid.UUID, variantID uuid.UUID) (*models.WishlistItem, error)
	RemoveWishlistItem(ctx context.Context, wishlistID uuid.UUID, variantID uuid.UUID) error
	RemoveProductFromAllWishlists(ctx context.Context, userID uuid.UUID, productID uuid.UUID) error
}

type wishlistRepository struct {
	db *gorm.DB
}

// NewWishlistRepository creates a new instance of WishlistRepository.
func NewWishlistRepository(db *gorm.DB) WishlistRepository {
	return &wishlistRepository{
		db: db,
	}
}

// CreateWishlist inserts a new wishlist into the database.
func (r *wishlistRepository) CreateWishlist(ctx context.Context, wishlist *models.Wishlist) (*models.Wishlist, error) {
	if err := r.db.WithContext(ctx).Create(wishlist).Error; err != nil {
		return nil, err
	}
	return wishlist, nil
}

// GetDefaultWishlistByUserID retrieves the default "My Wishlist" for a specific user.
func (r *wishlistRepository) GetDefaultWishlistByUserID(ctx context.Context, userID uuid.UUID) (*models.Wishlist, error) {
	var wishlist models.Wishlist
	err := r.db.WithContext(ctx).
		Where("user_id = ? AND name = ?", userID, "My Wishlist").
		First(&wishlist).
		Error
	if err != nil {
		return nil, err
	}
	return &wishlist, nil
}

// GetWishlistByUserID retrieves the user's primary wishlist, preloading its items.
func (r *wishlistRepository) GetWishlistByUserID(ctx context.Context, userID uuid.UUID) (*models.Wishlist, error) {
	var wishlist models.Wishlist
	err := r.db.WithContext(ctx).
		Preload("Items").
		Where("user_id = ?", userID).
		First(&wishlist).
		Error
	if err != nil {
		return nil, err
	}
	return &wishlist, nil
}

// AddNewWishlistItem inserts a new item record into a wishlist.
func (r *wishlistRepository) AddNewWishlistItem(ctx context.Context, wishlistItem *models.WishlistItem) error {
	return r.db.WithContext(ctx).Create(wishlistItem).Error
}

// GetWishlistItemByVariantID checks if a specific variant exists within a given wishlist.
func (r *wishlistRepository) GetWishlistItemByVariantID(ctx context.Context, wishlistID uuid.UUID, variantID uuid.UUID) (*models.WishlistItem, error) {
	var wishlistItem models.WishlistItem
	err := r.db.WithContext(ctx).
		Where("wishlist_id = ? AND variant_id = ?", wishlistID, variantID).
		First(&wishlistItem).
		Error
	if err != nil {
		return nil, err
	}
	return &wishlistItem, nil
}

// RemoveWishlistItem deletes a specific variant item from a wishlist.
func (r *wishlistRepository) RemoveWishlistItem(ctx context.Context, wishlistID uuid.UUID, variantID uuid.UUID) error {
	return r.db.WithContext(ctx).
		Where("wishlist_id = ? AND variant_id = ?", wishlistID, variantID).
		Delete(&models.WishlistItem{}).
		Error
}

// RemoveProductFromAllWishlists deletes items from all wishlists belonging to a user that match a specific product ID.
func (r *wishlistRepository) RemoveProductFromAllWishlists(ctx context.Context, userID uuid.UUID, productID uuid.UUID) error {
	return r.db.WithContext(ctx).
		Table("wishlist_items wi").
		Joins("JOIN wishlists w ON w.id = wi.wishlist_id").
		Joins("JOIN product_variants pv ON pv.id = wi.variant_id").
		Where("w.user_id = ?", userID).
		Where("pv.product_id = ?", productID).
		Delete(nil).
		Error
}