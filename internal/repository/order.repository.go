package repository

import (
	"context"
	"errors"

	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"gorm.io/gorm"
)

// OrderRepository defines the interface for order database operations.
type OrderRepository interface {
	CreateOrder(ctx context.Context, order *models.Order) (*models.Order, error)
	ConfirmPaymentTransaction(ctx context.Context, razorpayOrderID, razorpayPaymentID string) (*models.Order, error)
}

type orderRepository struct {
	db *gorm.DB
}

// NewOrderRepository creates a new instance of OrderRepository.
func NewOrderRepository(db *gorm.DB) OrderRepository {
	return &orderRepository{
		db: db,
	}
}

// CreateOrder saves a new pending order and its items to the database.
func (r *orderRepository) CreateOrder(ctx context.Context, order *models.Order) (*models.Order, error) {
	if err := r.db.WithContext(ctx).Create(order).Error; err != nil {
		return nil, err
	}
	return order, nil
}

// ConfirmPaymentTransaction handles the multi-table ACID transaction safely when payment succeeds.
// It locks rows, checks stock, deducts stock, marks the order as paid, logs the payment, and clears the cart.
func (r *orderRepository) ConfirmPaymentTransaction(ctx context.Context, razorpayOrderID, razorpayPaymentID string) (*models.Order, error) {
	var order models.Order

	// Start GORM Transaction (Automatically rolls back on error, commits on nil)
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 1. Fetch Order and its items
		if err := tx.Preload("OrderItems").Where("razorpay_order_id = ?", razorpayOrderID).First(&order).Error; err != nil {
			return errors.New("order not found")
		}

		if order.Status == models.OrderPaid {
			return errors.New("order is already paid")
		}

		// 2. Deduct Stock safely using row locks (FOR UPDATE) to prevent race conditions
		for _, item := range order.OrderItems {
			var variant models.ProductVariant
			if err := tx.Raw("SELECT stock FROM product_variants WHERE id = ? FOR UPDATE", item.VariantID).Scan(&variant).Error; err != nil {
				return errors.New("failed to lock product variant for stock verification")
			}

			if variant.Stock < (item.Quantity) {
				return errors.New("insufficient stock available for one or more items")
			}

			// Atomic stock deduction
			if err := tx.Model(&models.ProductVariant{}).Where("id = ?", item.VariantID).
				Update("stock", gorm.Expr("stock - ?", item.Quantity)).Error; err != nil {
				return err
			}
		}

		// 3. Update Order Status to Paid
		if err := tx.Model(&order).Update("status", models.OrderPaid).Error; err != nil {
			return err
		}

		// 4. Save Payment Record
		payment := models.Payment{
			UserID:            order.UserID,
			OrderID:           order.ID,
			RazorpayOrderID:   razorpayOrderID,
			RazorpayPaymentID: razorpayPaymentID,
			Amount:            order.TotalAmount,
			Status:            "success",
		}
		if err := tx.Create(&payment).Error; err != nil {
			return err
		}

		// 5. Clear the User's Cart post-checkout
		if err := tx.Where("user_id = ?", order.UserID).Delete(&models.Cart{}).Error; err != nil {
			return err
		}

		return nil
	})

	if err != nil {
		return nil, err
	}

	return &order, nil
}
