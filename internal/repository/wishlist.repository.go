package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const defaultWishlistName = "My Wishlist"

type WishlistRepository interface {
	CreateWishlist(ctx context.Context, wishlist *models.Wishlist) (*models.Wishlist, error)
	GetOrCreateDefaultWishlist(ctx context.Context, userID uuid.UUID) (*models.Wishlist, error)
	GetDefaultWishlistByUserID(ctx context.Context, userID uuid.UUID) (*models.Wishlist, error)
	GetWishlistByUserID(ctx context.Context, userID uuid.UUID) (*models.Wishlist, error)
	GetWishlistWithDetails(ctx context.Context, userID uuid.UUID) (*models.Wishlist, error)
	AddNewWishlistItem(ctx context.Context, wishlistItem *models.WishlistItem) error
	GetWishlistItemByVariantID(ctx context.Context, wishlistID, variantID uuid.UUID) (*models.WishlistItem, error)
	RemoveWishlistItem(ctx context.Context, wishlistID, variantID uuid.UUID) error
	RemoveProductFromAllWishlists(ctx context.Context, userID, productID uuid.UUID) error
}

type wishlistRepository struct {
	db *gorm.DB
}

func NewWishlistRepository(db *gorm.DB) WishlistRepository {
	return &wishlistRepository{db: db}
}

func (r *wishlistRepository) CreateWishlist(ctx context.Context, wishlist *models.Wishlist) (*models.Wishlist, error) {
	if err := r.db.WithContext(ctx).Create(wishlist).Error; err != nil {
		return nil, err
	}
	return wishlist, nil
}

func (r *wishlistRepository) GetOrCreateDefaultWishlist(ctx context.Context, userID uuid.UUID) (*models.Wishlist, error) {
	wishlist, err := r.GetDefaultWishlistByUserID(ctx, userID)
	if err == nil {
		return wishlist, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	return r.CreateWishlist(ctx, &models.Wishlist{
		UserID: userID,
		Name:   defaultWishlistName,
	})
}

func (r *wishlistRepository) GetDefaultWishlistByUserID(ctx context.Context, userID uuid.UUID) (*models.Wishlist, error) {
	var wishlist models.Wishlist
	err := r.db.WithContext(ctx).
		Where("user_id = ? AND name = ?", userID, defaultWishlistName).
		First(&wishlist).Error
	if err != nil {
		return nil, err
	}
	return &wishlist, nil
}

func (r *wishlistRepository) GetWishlistByUserID(ctx context.Context, userID uuid.UUID) (*models.Wishlist, error) {
	var wishlist models.Wishlist
	err := r.db.WithContext(ctx).
		Preload("Items", func(db *gorm.DB) *gorm.DB {
			return db.Order("created_at DESC")
		}).
		Where("user_id = ?", userID).
		First(&wishlist).Error
	if err != nil {
		return nil, err
	}
	return &wishlist, nil
}

// GetWishlistWithDetails loads all variant, product, brand, image, and attribute info in clean batched queries.
func (r *wishlistRepository) GetWishlistWithDetails(ctx context.Context, userID uuid.UUID) (*models.Wishlist, error) {
	var wishlist models.Wishlist
	err := r.db.WithContext(ctx).
		Preload("Items", func(db *gorm.DB) *gorm.DB {
			return db.Order("created_at DESC")
		}).
		Preload("Items.Variant").
		Preload("Items.Variant.Product").
		Preload("Items.Variant.Product.Brand").
		Preload("Items.Variant.Images", func(db *gorm.DB) *gorm.DB {
			return db.Where("deleted_at IS NULL").Order("is_primary DESC, sort_order ASC")
		}).
		Preload("Items.Variant.VariantAttributes.AttributeValue.AttributeType").
		Where("user_id = ?", userID).
		First(&wishlist).Error
	if err != nil {
		return nil, err
	}
	return &wishlist, nil
}

func (r *wishlistRepository) AddNewWishlistItem(ctx context.Context, wishlistItem *models.WishlistItem) error {
	return r.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "wishlist_id"}, {Name: "variant_id"}},
			DoNothing: true,
		}).
		Create(wishlistItem).Error
}

func (r *wishlistRepository) GetWishlistItemByVariantID(ctx context.Context, wishlistID, variantID uuid.UUID) (*models.WishlistItem, error) {
	var item models.WishlistItem
	err := r.db.WithContext(ctx).
		Where("wishlist_id = ? AND variant_id = ?", wishlistID, variantID).
		First(&item).Error
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (r *wishlistRepository) RemoveWishlistItem(ctx context.Context, wishlistID, variantID uuid.UUID) error {
	return r.db.WithContext(ctx).
		Where("wishlist_id = ? AND variant_id = ?", wishlistID, variantID).
		Delete(&models.WishlistItem{}).Error
}

// RemoveProductFromAllWishlists uses a PostgreSQL-valid subquery instead of invalid DELETE...JOIN syntax.
func (r *wishlistRepository) RemoveProductFromAllWishlists(ctx context.Context, userID, productID uuid.UUID) error {
	subQuery := r.db.WithContext(ctx).
		Table("wishlist_items wi").
		Select("wi.id").
		Joins("JOIN wishlists w ON w.id = wi.wishlist_id").
		Joins("JOIN product_variants pv ON pv.id = wi.variant_id").
		Where("w.user_id = ? AND pv.product_id = ?", userID, productID)

	return r.db.WithContext(ctx).
		Where("id IN (?)", subQuery).
		Delete(&models.WishlistItem{}).Error
}
