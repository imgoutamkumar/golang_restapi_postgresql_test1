package repository

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrOrderNotFound     = errors.New("order not found")
	ErrOrderAlreadyPaid  = errors.New("order is already paid")
	ErrOrderUnauthorized = errors.New("order does not belong to user")
	ErrCouponInvalid     = errors.New("coupon code is invalid or expired")
)

type OrderQueryFilter struct {
	Status string
	Search string
	Page   int
	Limit  int
}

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

	// User & Admin Order Queries + Lifecycle
	GetOrdersByUserID(ctx context.Context, userID uuid.UUID, filter OrderQueryFilter) ([]models.Order, int64, error)
	GetOrderByID(ctx context.Context, orderID uuid.UUID) (*models.Order, error)
	GetAllOrdersForAdmin(ctx context.Context, filter OrderQueryFilter) ([]models.Order, int64, error)
	UpdateOrderStatus(
		ctx context.Context,
		orderID uuid.UUID,
		nextStatus models.OrderStatus,
		actorID *uuid.UUID,
		source models.OrderStatusSource,
		reason string,
	) error
	GetOrderStatusHistory(ctx context.Context, orderID uuid.UUID) ([]models.OrderStatusHistory, error)

	// Coupon Validation & Recording
	ValidateCouponForUser(ctx context.Context, userID uuid.UUID, code string, orderTotalPaise int64) (*models.Coupon, int64, error)
	RecordCouponUsageTx(tx *gorm.DB, couponID, userID, orderID uuid.UUID, discountPaise int64) error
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

		// 2. Record initial OrderStatusHistory
		if err := appendOrderHistoryTx(tx, order.ID, nil, string(order.Status), &order.UserID, models.StatusSourceUser, "Order placed"); err != nil {
			return err
		}

		// 3. Allocate nearest warehouse(s) & reserve WarehouseInventory
		allocItems := make([]AllocationRequestItem, 0, len(order.OrderItems))
		orderItemByID := make(map[uuid.UUID]models.OrderItem, len(order.OrderItems))
		variantIDs := make([]uuid.UUID, 0, len(order.OrderItems))
		for _, oi := range order.OrderItems {
			orderItemByID[oi.ID] = oi
			variantIDs = append(variantIDs, oi.VariantID)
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

		// 4. Pre-create pending Shipment & ShipmentItem rows per allocated warehouse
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
				if err := tx.Create(&models.ShipmentItem{
					ShipmentID:  shipment.ID,
					OrderItemID: ai.OrderItemID,
					Quantity:    ai.Quantity,
				}).Error; err != nil {
					return fmt.Errorf("create shipment item: %w", err)
				}
			}
		}

		// 5. Sync aggregate ProductVariant.Stock cache
		for _, vID := range variantIDs {
			if err := syncVariantAggregateStockTx(tx, vID); err != nil {
				return err
			}
		}

		// 6. Clear cart immediately for COD orders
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

		fromStatus := string(order.Status)
		if err := tx.Model(&order).Update("status", models.OrderCancelled).Error; err != nil {
			return err
		}
		if err := tx.Model(&models.Shipment{}).
			Where("order_id = ? AND status = ?", orderID, models.ShipmentPending).
			Update("status", models.ShipmentCancelled).Error; err != nil {
			return err
		}

		return appendOrderHistoryTx(tx, order.ID, &fromStatus, string(models.OrderCancelled), nil, models.StatusSourceSystem, reason)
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

		fromStatus := string(order.Status)
		if err := tx.Model(&order).Update("status", models.OrderPaid).Error; err != nil {
			return err
		}
		order.Status = models.OrderPaid

		if err := appendOrderHistoryTx(tx, order.ID, &fromStatus, string(models.OrderPaid), &userID, models.StatusSourceUser, "Razorpay payment captured"); err != nil {
			return err
		}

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

// ==========================================
// USER & ADMIN ORDER QUERIES + AUDIT TRAIL
// ==========================================

func (r *orderRepository) GetOrdersByUserID(ctx context.Context, userID uuid.UUID, filter OrderQueryFilter) ([]models.Order, int64, error) {
	page, limit := normalizeOrderPagination(filter.Page, filter.Limit)
	query := r.db.WithContext(ctx).Model(&models.Order{}).Where("user_id = ?", userID)

	if st := strings.TrimSpace(filter.Status); st != "" && !strings.EqualFold(st, "all") {
		query = query.Where("status = ?", strings.ToLower(st))
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []models.Order{}, 0, nil
	}

	var orders []models.Order
	err := query.
		Preload("OrderItems.Variant.Product").
		Preload("OrderItems.Variant.Images", func(db *gorm.DB) *gorm.DB {
			return db.Where("deleted_at IS NULL").Order("is_primary DESC, sort_order ASC")
		}).
		Order("created_at DESC").
		Limit(limit).
		Offset((page - 1) * limit).
		Find(&orders).Error

	return orders, total, err
}

func (r *orderRepository) GetOrderByID(ctx context.Context, orderID uuid.UUID) (*models.Order, error) {
	var order models.Order
	err := r.db.WithContext(ctx).
		Preload("OrderItems.Variant.Product").
		Preload("OrderItems.Variant.Images", func(db *gorm.DB) *gorm.DB {
			return db.Where("deleted_at IS NULL").Order("is_primary DESC, sort_order ASC")
		}).
		First(&order, "id = ?", orderID).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrOrderNotFound
		}
		return nil, err
	}
	return &order, nil
}

func (r *orderRepository) GetAllOrdersForAdmin(ctx context.Context, filter OrderQueryFilter) ([]models.Order, int64, error) {
	page, limit := normalizeOrderPagination(filter.Page, filter.Limit)
	query := r.db.WithContext(ctx).Model(&models.Order{})

	if st := strings.TrimSpace(filter.Status); st != "" && !strings.EqualFold(st, "all") {
		query = query.Where("orders.status = ?", strings.ToLower(st))
	}
	if s := strings.TrimSpace(filter.Search); s != "" {
		pattern := "%" + s + "%"
		query = query.
			Joins("LEFT JOIN users u ON u.id = orders.user_id").
			Where("CAST(orders.id AS TEXT) ILIKE ? OR u.fullname ILIKE ? OR u.email ILIKE ?", pattern, pattern, pattern)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []models.Order{}, 0, nil
	}

	var orders []models.Order
	err := query.
		Preload("OrderItems.Variant.Product").
		Order("orders.created_at DESC").
		Limit(limit).
		Offset((page - 1) * limit).
		Find(&orders).Error

	return orders, total, err
}

func (r *orderRepository) UpdateOrderStatus(
	ctx context.Context,
	orderID uuid.UUID,
	nextStatus models.OrderStatus,
	actorID *uuid.UUID,
	source models.OrderStatusSource,
	reason string,
) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var order models.Order
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&order, "id = ?", orderID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrOrderNotFound
			}
			return err
		}

		fromStatus := string(order.Status)
		if fromStatus == string(nextStatus) {
			return nil
		}

		if err := tx.Model(&order).Update("status", nextStatus).Error; err != nil {
			return err
		}
		return appendOrderHistoryTx(tx, order.ID, &fromStatus, string(nextStatus), actorID, source, reason)
	})
}

func (r *orderRepository) GetOrderStatusHistory(ctx context.Context, orderID uuid.UUID) ([]models.OrderStatusHistory, error) {
	var history []models.OrderStatusHistory
	err := r.db.WithContext(ctx).
		Where("order_id = ?", orderID).
		Order("created_at ASC").
		Find(&history).Error
	return history, err
}

// ==========================================
// COUPON VALIDATION & USAGE TRACKING
// ==========================================

func (r *orderRepository) ValidateCouponForUser(ctx context.Context, userID uuid.UUID, code string, orderTotalPaise int64) (*models.Coupon, int64, error) {
	cleanCode := strings.ToUpper(strings.TrimSpace(code))
	var coupon models.Coupon
	if err := r.db.WithContext(ctx).
		Where("UPPER(code) = ? AND is_active = ? AND deleted_at IS NULL", cleanCode, true).
		First(&coupon).Error; err != nil {
		return nil, 0, ErrCouponInvalid
	}

	now := time.Now()
	if coupon.StartsAt != nil && now.Before(*coupon.StartsAt) {
		return nil, 0, errors.New("this coupon is not active yet")
	}
	if coupon.ExpiresAt != nil && now.After(*coupon.ExpiresAt) {
		return nil, 0, errors.New("this coupon has expired")
	}
	if coupon.UsageLimit != nil && coupon.UsedCount >= *coupon.UsageLimit {
		return nil, 0, errors.New("coupon usage limit has been reached")
	}
	if orderTotalPaise < coupon.MinOrderValue {
		return nil, 0, fmt.Errorf("minimum order value of ₹%.0f required", float64(coupon.MinOrderValue)/100.0)
	}

	var userUses int64
	if err := r.db.WithContext(ctx).Model(&models.CouponUsage{}).
		Where("coupon_id = ? AND user_id = ?", coupon.ID, userID).
		Count(&userUses).Error; err != nil {
		return nil, 0, err
	}
	if int(userUses) >= coupon.PerUserLimit {
		return nil, 0, errors.New("you have already used this coupon")
	}

	var discountPaise int64
	switch coupon.DiscountType {
	case models.CouponDiscountPercent:
		discountPaise = int64(math.Round(float64(orderTotalPaise) * coupon.DiscountPercent / 100.0))
		if coupon.MaxDiscount != nil && discountPaise > *coupon.MaxDiscount {
			discountPaise = *coupon.MaxDiscount
		}
	case models.CouponDiscountFlat:
		discountPaise = coupon.DiscountAmount
	}

	if discountPaise > orderTotalPaise {
		discountPaise = orderTotalPaise
	}
	return &coupon, discountPaise, nil
}

func (r *orderRepository) RecordCouponUsageTx(tx *gorm.DB, couponID, userID, orderID uuid.UUID, discountPaise int64) error {
	res := tx.Model(&models.Coupon{}).
		Where("id = ? AND (usage_limit IS NULL OR used_count < usage_limit)", couponID).
		Update("used_count", gorm.Expr("used_count + 1"))
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errors.New("coupon usage limit exceeded")
	}

	return tx.Create(&models.CouponUsage{
		CouponID:        couponID,
		UserID:          userID,
		OrderID:         orderID,
		DiscountApplied: discountPaise,
	}).Error
}

// --- Helpers ---

func appendOrderHistoryTx(
	tx *gorm.DB,
	orderID uuid.UUID,
	fromStatus *string,
	toStatus string,
	actorID *uuid.UUID,
	source models.OrderStatusSource,
	reason string,
) error {
	var reasonPtr *string
	if strings.TrimSpace(reason) != "" {
		r := strings.TrimSpace(reason)
		reasonPtr = &r
	}
	return tx.Create(&models.OrderStatusHistory{
		OrderID:    orderID,
		FromStatus: fromStatus,
		ToStatus:   toStatus,
		ChangedBy:  actorID,
		Source:     source,
		Reason:     reasonPtr,
	}).Error
}

func normalizeOrderPagination(page, limit int) (int, int) {
	if page <= 0 {
		page = 1
	}
	if limit <= 0 {
		limit = 12
	}
	if limit > 100 {
		limit = 100
	}
	return page, limit
}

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
	if available < 0 {
		available = 0
	}
	return tx.Model(&models.ProductVariant{}).
		Where("id = ?", variantID).
		Update("stock", available).Error
}
