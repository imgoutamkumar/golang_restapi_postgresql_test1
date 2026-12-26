package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrOrderNotFound     = errors.New("order not found")
	ErrOrderAlreadyPaid  = errors.New("order is already paid")
	ErrOrderUnauthorized = errors.New("order does not belong to user")
)

type OrderRepository interface {
	GetAddressByIDForUser(ctx context.Context, addressID, userID uuid.UUID) (*models.Address, error)
	CreateOrderWithReservation(
		ctx context.Context,
		order *models.Order,
		destAddress models.Address,
		allocator *InventoryAllocationService,
		clearCartImmediately bool,
	) (*models.Order, error)
	AttachRazorpayOrderID(ctx context.Context, orderID uuid.UUID, razorpayOrderID string) error
	CancelPendingOrderAndRelease(
		ctx context.Context,
		orderID uuid.UUID,
		reason string,
		allocator *InventoryAllocationService,
	) error
	ConfirmPaymentTransaction(
		ctx context.Context,
		userID uuid.UUID,
		razorpayOrderID, razorpayPaymentID string,
	) (*models.Order, error)
}

type orderRepository struct {
	db *gorm.DB
}

func NewOrderRepository(db *gorm.DB) OrderRepository {
	return &orderRepository{db: db}
}

func (r *orderRepository) GetAddressByIDForUser(ctx context.Context, addressID, userID uuid.UUID) (*models.Address, error) {
	var addr models.Address
	if err := r.db.WithContext(ctx).
		Where("id = ? AND user_id = ?", addressID, userID).
		First(&addr).Error; err != nil {
		return nil, err
	}
	return &addr, nil
}

// CreateOrderWithReservation atomically:
// 1. Saves Order + OrderItems
// 2. Allocates nearest warehouse(s) & reserves WarehouseInventory (with ledger entries)
// 3. Creates pending Shipment + ShipmentItem rows
// 4. Syncs aggregate ProductVariant.Stock cache
func (r *orderRepository) CreateOrderWithReservation(
	ctx context.Context,
	order *models.Order,
	destAddress models.Address,
	allocator *InventoryAllocationService,
	clearCartImmediately bool,
) (*models.Order, error) {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 1. Create Order & OrderItems
		if err := tx.Create(order).Error; err != nil {
			return fmt.Errorf("create order: %w", err)
		}

		// 2. Prepare items for nearest-warehouse allocation
		allocItems := make([]AllocationRequestItem, 0, len(order.OrderItems))
		orderItemByID := make(map[uuid.UUID]models.OrderItem, len(order.OrderItems))
		for _, oi := range order.OrderItems {
			orderItemByID[oi.ID] = oi
			allocItems = append(allocItems, AllocationRequestItem{
				OrderItemID: oi.ID,
				VariantID:   oi.VariantID,
				Quantity:    oi.Quantity,
			})
		}

		allocations, err := allocator.AllocateAndReserveTx(tx, order.ID, destAddress, allocItems)
		if err != nil {
			return err
		}

		// 3. Pre-create pending Shipment & ShipmentItem rows per allocated warehouse
		variantIDs := make([]uuid.UUID, 0, len(order.OrderItems))
		for _, oi := range order.OrderItems {
			variantIDs = append(variantIDs, oi.VariantID)
		}
		var variants []models.ProductVariant
		if err := tx.Where("id IN ?", variantIDs).Find(&variants).Error; err != nil {
			return fmt.Errorf("load variants: %w", err)
		}
		variantByID := make(map[uuid.UUID]models.ProductVariant, len(variants))
		for _, v := range variants {
			variantByID[v.ID] = v
		}

		for _, alloc := range allocations {
			var weightG int
			var maxL, maxB, sumH float64
			var codPaise int64

			for _, ai := range alloc.Items {
				v := variantByID[ai.VariantID]
				w := v.WeightGrams
				if w <= 0 {
					w = 250
				}
				weightG += w * ai.Quantity
				if v.LengthCm > maxL {
					maxL = v.LengthCm
				}
				if v.BreadthCm > maxB {
					maxB = v.BreadthCm
				}
				h := v.HeightCm
				if h <= 0 {
					h = 5
				}
				sumH += h * float64(ai.Quantity)

				if order.PaymentMethod == "cod" {
					oi := orderItemByID[ai.OrderItemID]
					codPaise += (oi.TotalPrice / int64(oi.Quantity)) * int64(ai.Quantity)
				}
			}
			if maxL <= 0 {
				maxL = 20
			}
			if maxB <= 0 {
				maxB = 15
			}

			shipment := models.Shipment{
				OrderID:     order.ID,
				WarehouseID: alloc.Warehouse.ID,
				Provider:    "shiprocket",
				WeightGrams: weightG,
				LengthCm:    maxL,
				BreadthCm:   maxB,
				HeightCm:    sumH,
				CODAmount:   codPaise,
				Status:      models.ShipmentPending,
			}
			if err := tx.Create(&shipment).Error; err != nil {
				return fmt.Errorf("create pending shipment: %w", err)
			}

			for _, ai := range alloc.Items {
				si := models.ShipmentItem{
					ShipmentID:  shipment.ID,
					OrderItemID: ai.OrderItemID,
					Quantity:    ai.Quantity,
				}
				if err := tx.Create(&si).Error; err != nil {
					return fmt.Errorf("create shipment item: %w", err)
				}
			}
		}

		// 4. Sync aggregate ProductVariant.Stock cache
		for _, vID := range variantIDs {
			if err := syncVariantAggregateStockTx(tx, vID); err != nil {
				return err
			}
		}

		// 5. For COD orders, clear cart items immediately
		if clearCartImmediately {
			if err := clearUserCartItemsTx(tx, order.UserID); err != nil {
				return err
			}
		}

		return nil
	})

	if err != nil {
		return nil, err
	}
	return order, nil
}

func (r *orderRepository) AttachRazorpayOrderID(ctx context.Context, orderID uuid.UUID, razorpayOrderID string) error {
	return r.db.WithContext(ctx).
		Model(&models.Order{}).
		Where("id = ?", orderID).
		Update("razorpay_order_id", razorpayOrderID).Error
}

func (r *orderRepository) CancelPendingOrderAndRelease(
	ctx context.Context,
	orderID uuid.UUID,
	reason string,
	allocator *InventoryAllocationService,
) error {
	var shipments []models.Shipment
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var order models.Order
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&order, "id = ?", orderID).Error; err != nil {
			return err
		}
		if order.Status != models.OrderPending {
			return nil
		}

		if err := tx.Preload("Items.OrderItem").
			Where("order_id = ? AND status = ?", orderID, models.ShipmentPending).
			Find(&shipments).Error; err != nil {
			return err
		}

		if err := tx.Model(&order).Update("status", models.OrderCancelled).Error; err != nil {
			return err
		}
		return tx.Model(&models.Shipment{}).
			Where("order_id = ? AND status = ?", orderID, models.ShipmentPending).
			Update("status", models.ShipmentCancelled).Error
	})
	if err != nil {
		return err
	}

	for _, sh := range shipments {
		for _, si := range sh.Items {
			_ = allocator.ReleaseReservation(ctx, orderID, sh.WarehouseID, si.OrderItem.VariantID, si.Quantity, reason)
			_ = syncVariantAggregateStockTx(r.db.WithContext(ctx), si.OrderItem.VariantID)
		}
	}
	return nil
}

func (r *orderRepository) ConfirmPaymentTransaction(
	ctx context.Context,
	userID uuid.UUID,
	razorpayOrderID, razorpayPaymentID string,
) (*models.Order, error) {
	var order models.Order

	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Preload("OrderItems").
			Where("razorpay_order_id = ?", razorpayOrderID).
			First(&order).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrOrderNotFound
			}
			return err
		}

		if order.UserID != userID {
			return ErrOrderUnauthorized
		}

		if order.Status == models.OrderPaid {
			return ErrOrderAlreadyPaid
		}

		if order.Status != models.OrderPending {
			return fmt.Errorf("cannot confirm payment for order in status %s", order.Status)
		}

		if err := tx.Model(&order).Update("status", models.OrderPaid).Error; err != nil {
			return err
		}
		order.Status = models.OrderPaid

		payment := models.Payment{
			UserID:            order.UserID,
			OrderID:           order.ID,
			RazorpayOrderID:   razorpayOrderID,
			RazorpayPaymentID: razorpayPaymentID,
			Amount:            order.TotalAmount,
			Status:            "captured",
		}
		if err := tx.Create(&payment).Error; err != nil {
			return err
		}

		return clearUserCartItemsTx(tx, order.UserID)
	})

	if err != nil {
		return nil, err
	}
	return &order, nil
}

// --- Helpers ---

func clearUserCartItemsTx(tx *gorm.DB, userID uuid.UUID) error {
	var cart models.Cart
	if err := tx.Select("id").Where("user_id = ?", userID).First(&cart).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	return tx.Where("cart_id = ?", cart.ID).Delete(&models.CartItem{}).Error
}

func syncVariantAggregateStockTx(tx *gorm.DB, variantID uuid.UUID) error {
	var available int64
	if err := tx.Model(&models.WarehouseInventory{}).
		Select("COALESCE(SUM(stock_on_hand - reserved_stock), 0)").
		Where("variant_id = ?", variantID).
		Scan(&available).Error; err != nil {
		return err
	}
	return tx.Model(&models.ProductVariant{}).
		Where("id = ?", variantID).
		Update("stock", available).Error
}