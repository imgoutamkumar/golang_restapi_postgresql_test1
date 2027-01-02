package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrCartNotFound     = errors.New("cart not found")
	ErrCartItemNotFound = errors.New("cart item not found")
)

type CartRepository interface {
	GetCartByUserID(ctx context.Context, userID uuid.UUID) (*models.Cart, error)
	GetOrCreateCart(ctx context.Context, userID uuid.UUID) (*models.Cart, error)
	CreateCart(ctx context.Context, userID uuid.UUID) error
	AddOrUpdateCartItem(ctx context.Context, userID uuid.UUID, variantID uuid.UUID, qtyDelta int) (*models.CartItem, error)
	SetCartItemQuantity(ctx context.Context, cartID, variantID uuid.UUID, qty int) error
	CreateCartItem(ctx context.Context, cartItem *models.CartItem) error
	UpdateCartItem(ctx context.Context, cartItem *models.CartItem) error
	GetCartItem(ctx context.Context, cartID, variantID uuid.UUID) (*models.CartItem, error)
	GetCartItems(ctx context.Context, cartID uuid.UUID) ([]models.CartItem, error)
	RemoveCartItem(ctx context.Context, cartID, variantID uuid.UUID) error
	ClearCart(ctx context.Context, userID uuid.UUID) error
	DeleteCartByUserID(ctx context.Context, userID uuid.UUID) error
}

type cartRepository struct {
	db *gorm.DB
}

func NewCartRepository(db *gorm.DB) CartRepository {
	return &cartRepository{db: db}
}

func (r *cartRepository) GetCartByUserID(ctx context.Context, userID uuid.UUID) (*models.Cart, error) {
	var cart models.Cart
	err := r.db.WithContext(ctx).
		Preload("CartItems").
		Where("user_id = ?", userID).
		First(&cart).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrCartNotFound
		}
		return nil, err
	}
	return &cart, nil
}

// GetOrCreateCart is race-safe under concurrent first-add requests thanks to ON CONFLICT DO NOTHING.
func (r *cartRepository) GetOrCreateCart(ctx context.Context, userID uuid.UUID) (*models.Cart, error) {
	var cart models.Cart
	err := r.db.WithContext(ctx).Where("user_id = ?", userID).First(&cart).Error
	if err == nil {
		return &cart, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	newCart := models.Cart{UserID: userID}
	if err := r.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}},
			DoNothing: true,
		}).
		Create(&newCart).Error; err != nil {
		return nil, fmt.Errorf("create cart: %w", err)
	}

	if err := r.db.WithContext(ctx).Where("user_id = ?", userID).First(&cart).Error; err != nil {
		return nil, err
	}
	return &cart, nil
}

func (r *cartRepository) CreateCart(ctx context.Context, userID uuid.UUID) error {
	_, err := r.GetOrCreateCart(ctx, userID)
	return err
}

// AddOrUpdateCartItem atomically upserts a variant in the user's cart and validates stock inside one transaction.
func (r *cartRepository) AddOrUpdateCartItem(ctx context.Context, userID, variantID uuid.UUID, qtyDelta int) (*models.CartItem, error) {
	if qtyDelta <= 0 {
		return nil, errors.New("quantity must be greater than zero")
	}

	var result models.CartItem
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 1. Verify variant exists, is active, and check stock
		var variant models.ProductVariant
		if err := tx.Select("id, stock, status").
			Where("id = ? AND deleted_at IS NULL", variantID).
			First(&variant).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrVariantNotFound
			}
			return err
		}
		if variant.Status != models.ProductActive {
			return errors.New("product variant is currently unavailable")
		}

		// 2. Get or create cart safely (matches partial unique index ux_carts_user_active)
		var cart models.Cart
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("user_id = ?", userID).
			First(&cart).Error; err != nil {
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}

			cart = models.Cart{UserID: userID}
			if err := tx.Clauses(clause.OnConflict{
				Columns: []clause.Column{{Name: "user_id"}},
				TargetWhere: clause.Where{
					Exprs: []clause.Expression{
						clause.Expr{SQL: "deleted_at IS NULL"},
					},
				},
				DoNothing: true,
			}).Create(&cart).Error; err != nil {
				return err
			}

			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("user_id = ?", userID).
				First(&cart).Error; err != nil {
				return err
			}
		}

		// 3. Check existing item quantity against stock
		var existing models.CartItem
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("cart_id = ? AND variant_id = ?", cart.ID, variantID).
			First(&existing).Error

		if err == nil {
			nextQty := existing.Quantity + qtyDelta
			if variant.Stock < nextQty {
				return ErrInsufficientStock
			}
			existing.Quantity = nextQty
			existing.UpdatedAt = time.Now()
			if err := tx.Model(&models.CartItem{}).
				Where("id = ?", existing.ID).
				Updates(map[string]any{"quantity": nextQty, "updated_at": existing.UpdatedAt}).Error; err != nil {
				return err
			}
			result = existing
			return nil
		}

		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}

		if variant.Stock < qtyDelta {
			return ErrInsufficientStock
		}

		result = models.CartItem{
			CartID:    cart.ID,
			VariantID: variantID,
			Quantity:  qtyDelta,
		}
		return tx.Create(&result).Error
	})

	if err != nil {
		return nil, err
	}
	return &result, nil
}

func (r *cartRepository) SetCartItemQuantity(ctx context.Context, cartID, variantID uuid.UUID, qty int) error {
	if qty <= 0 {
		return r.RemoveCartItem(ctx, cartID, variantID)
	}

	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var variant models.ProductVariant
		if err := tx.Select("id, stock, status").Where("id = ? AND deleted_at IS NULL", variantID).First(&variant).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrVariantNotFound
			}
			return err
		}
		if variant.Stock < qty {
			return ErrInsufficientStock
		}

		res := tx.Model(&models.CartItem{}).
			Where("cart_id = ? AND variant_id = ?", cartID, variantID).
			Updates(map[string]any{"quantity": qty, "updated_at": time.Now()})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrCartItemNotFound
		}
		return nil
	})
}

func (r *cartRepository) CreateCartItem(ctx context.Context, cartItem *models.CartItem) error {
	return r.db.WithContext(ctx).Create(cartItem).Error
}

func (r *cartRepository) UpdateCartItem(ctx context.Context, cartItem *models.CartItem) error {
	return r.db.WithContext(ctx).
		Model(&models.CartItem{}).
		Where("id = ?", cartItem.ID).
		Updates(map[string]any{
			"quantity":   cartItem.Quantity,
			"updated_at": time.Now(),
		}).Error
}

func (r *cartRepository) GetCartItem(ctx context.Context, cartID, variantID uuid.UUID) (*models.CartItem, error) {
	var cartItem models.CartItem
	err := r.db.WithContext(ctx).
		Where("cart_id = ? AND variant_id = ?", cartID, variantID).
		First(&cartItem).Error
	if err != nil {
		return nil, err
	}
	return &cartItem, nil
}

// GetCartItems fixes the old Preload("ProductVariant") crash and hydrates full product, brand, image, and attribute data.
func (r *cartRepository) GetCartItems(ctx context.Context, cartID uuid.UUID) ([]models.CartItem, error) {
	var items []models.CartItem
	err := r.db.WithContext(ctx).
		Where("cart_id = ?", cartID).
		Preload("Variant").
		Preload("Variant.Product").
		Preload("Variant.Product.Brand").
		Preload("Variant.Images", func(db *gorm.DB) *gorm.DB {
			return db.Where("deleted_at IS NULL").Order("is_primary DESC, sort_order ASC")
		}).
		Preload("Variant.VariantAttributes.AttributeValue.AttributeType").
		Order("created_at DESC").
		Find(&items).Error
	return items, err
}

func (r *cartRepository) RemoveCartItem(ctx context.Context, cartID, variantID uuid.UUID) error {
	return r.db.WithContext(ctx).
		Unscoped().
		Where("cart_id = ? AND variant_id = ?", cartID, variantID).
		Delete(&models.CartItem{}).Error
}

func (r *cartRepository) ClearCart(ctx context.Context, userID uuid.UUID) error {
	return r.db.WithContext(ctx).
		Where("cart_id IN (SELECT id FROM carts WHERE user_id = ? AND deleted_at IS NULL)", userID).
		Delete(&models.CartItem{}).Error
}

func (r *cartRepository) DeleteCartByUserID(ctx context.Context, userID uuid.UUID) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var cart models.Cart
		if err := tx.Select("id").Where("user_id = ?", userID).First(&cart).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrCartNotFound
			}
			return err
		}
		if err := tx.Where("cart_id = ?", cart.ID).Delete(&models.CartItem{}).Error; err != nil {
			return err
		}
		return tx.Delete(&cart).Error
	})
}
