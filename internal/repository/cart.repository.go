package repository

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"gorm.io/gorm"
)

// ErrNotImplemented is a temporary error for placeholder functions.
var ErrNotImplemented = errors.New("method not implemented yet")

// CartRepository defines the interface for cart database operations.
type CartRepository interface {
	GetCartByUserID(ctx context.Context, userID uuid.UUID) (*models.Cart, error)
	CreateCart(ctx context.Context, userID uuid.UUID) error
	AddOrUpdateCartItem(ctx context.Context, userID uuid.UUID, productID uuid.UUID, qty int) error
	CreateCartItem(ctx context.Context, cartItem *models.CartItem) error
	UpdateCartItem(ctx context.Context, cartItem *models.CartItem) error
	GetCartItem(ctx context.Context, cartID uuid.UUID, variantID uuid.UUID) (*models.CartItem, error)
	GetCartItems(ctx context.Context, cartID uuid.UUID) ([]models.CartItem, error)
	RemoveCartItem(ctx context.Context, cartID uuid.UUID, variantID uuid.UUID) error
	ClearCart(ctx context.Context, userID uuid.UUID) error
}

type cartRepository struct {
	db *gorm.DB
}

// NewCartRepository creates a new instance of CartRepository.
func NewCartRepository(db *gorm.DB) CartRepository {
	return &cartRepository{
		db: db,
	}
}

func (r *cartRepository) GetCartByUserID(ctx context.Context, userID uuid.UUID) (*models.Cart, error) {
	var cart models.Cart
	err := r.db.WithContext(ctx).
		Preload("CartItems").
		Where("user_id = ?", userID).
		First(&cart).
		Error

	return &cart, err
}

func (r *cartRepository) CreateCart(ctx context.Context, userID uuid.UUID) error {
	cart := models.Cart{
		UserID: userID,
	}
	return r.db.WithContext(ctx).Create(&cart).Error
}

func (r *cartRepository) CreateCartItem(ctx context.Context, cartItem *models.CartItem) error {
	return r.db.WithContext(ctx).Create(cartItem).Error
}

func (r *cartRepository) UpdateCartItem(ctx context.Context, cartItem *models.CartItem) error {
	return r.db.WithContext(ctx).
		Model(&models.CartItem{}).
		Where("id = ?", cartItem.ID).
		Updates(map[string]interface{}{
			"quantity":   cartItem.Quantity,
			"updated_at": time.Now(),
		}).Error
}

func (r *cartRepository) GetCartItem(ctx context.Context, cartID uuid.UUID, variantID uuid.UUID) (*models.CartItem, error) {
	var cartItem models.CartItem

	err := r.db.WithContext(ctx).
		Where("cart_id = ? AND variant_id = ?", cartID, variantID).
		First(&cartItem).
		Error

	return &cartItem, err
}

func (r *cartRepository) GetCartItems(ctx context.Context, cartID uuid.UUID) ([]models.CartItem, error) {
	var items []models.CartItem
	err := r.db.WithContext(ctx).
		Where("cart_id = ?", cartID).
		Preload("ProductVariant").
		Find(&items).
		Error

	return items, err
}

func (r *cartRepository) RemoveCartItem(ctx context.Context, cartID uuid.UUID, variantID uuid.UUID) error {
	return r.db.WithContext(ctx).
		Unscoped().
		Where("cart_id = ? AND variant_id = ?", cartID, variantID).
		Delete(&models.CartItem{}).
		Error
}

// ==========================================
// Placeholders to be implemented
// ==========================================

func (r *cartRepository) AddOrUpdateCartItem(ctx context.Context, userID uuid.UUID, productID uuid.UUID, qty int) error {
	// TODO: Implement Upsert logic (Check if item exists in cart -> update qty, else -> create new cart item)
	return ErrNotImplemented
}

func (r *cartRepository) ClearCart(ctx context.Context, userID uuid.UUID) error {
	// TODO: Delete all cart items belonging to the user's cart ID
	return ErrNotImplemented
}
