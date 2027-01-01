package repository

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	// ErrInsufficientStock is declared in product_repository.go (same package)
	ErrNoActiveWarehouse = errors.New("no active warehouses available")
	ErrInvalidQuantity   = errors.New("quantity must be greater than zero")
)

const unpaidReservationTTL = 15 * time.Minute

type AllocationRequestItem struct {
	OrderItemID uuid.UUID
	VariantID   uuid.UUID
	Quantity    int
}

type WarehouseAllocation struct {
	Warehouse models.Warehouse
	Items     []AllocationRequestItem
}

type InventoryAllocationService struct {
	db *gorm.DB
}

func NewInventoryAllocationService(db *gorm.DB) *InventoryAllocationService {
	return &InventoryAllocationService{db: db}
}

func (s *InventoryAllocationService) AllocateAndReserve(
	ctx context.Context,
	orderID uuid.UUID,
	destAddress models.Address,
	items []AllocationRequestItem,
) ([]WarehouseAllocation, error) {
	var allocations []WarehouseAllocation
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var txErr error
		allocations, txErr = s.AllocateAndReserveTx(tx, orderID, destAddress, items)
		return txErr
	})
	if err != nil {
		return nil, err
	}
	return allocations, nil
}

func (s *InventoryAllocationService) AllocateAndReserveTx(
	tx *gorm.DB,
	orderID uuid.UUID,
	destAddress models.Address,
	items []AllocationRequestItem,
) ([]WarehouseAllocation, error) {
	if len(items) == 0 {
		return nil, errors.New("no items provided for allocation")
	}

	requiredByVariant := make(map[uuid.UUID]int, len(items))
	variantIDs := make([]uuid.UUID, 0, len(items))
	for _, item := range items {
		if item.Quantity <= 0 {
			return nil, fmt.Errorf("%w: variant %s", ErrInvalidQuantity, item.VariantID)
		}
		if _, exists := requiredByVariant[item.VariantID]; !exists {
			variantIDs = append(variantIDs, item.VariantID)
		}
		requiredByVariant[item.VariantID] += item.Quantity
	}

	var warehouses []models.Warehouse
	if err := tx.Where("is_active = ?", true).Find(&warehouses).Error; err != nil {
		return nil, fmt.Errorf("fetch warehouses: %w", err)
	}
	if len(warehouses) == 0 {
		return nil, ErrNoActiveWarehouse
	}

	sortWarehousesByProximity(warehouses, destAddress)

	activeWarehouseIDs := make([]uuid.UUID, 0, len(warehouses))
	whByID := make(map[uuid.UUID]models.Warehouse, len(warehouses))
	for _, wh := range warehouses {
		activeWarehouseIDs = append(activeWarehouseIDs, wh.ID)
		whByID[wh.ID] = wh
	}

	// Deterministic row locking order prevents PostgreSQL deadlocks
	var inventories []models.WarehouseInventory
	if err := tx.
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("warehouse_id IN ? AND variant_id IN ?", activeWarehouseIDs, variantIDs).
		Order("warehouse_id ASC, variant_id ASC").
		Find(&inventories).Error; err != nil {
		return nil, fmt.Errorf("lock warehouse inventory: %w", err)
	}

	invMap := make(map[uuid.UUID]map[uuid.UUID]*models.WarehouseInventory, len(warehouses))
	for i := range inventories {
		inv := &inventories[i]
		if invMap[inv.WarehouseID] == nil {
			invMap[inv.WarehouseID] = make(map[uuid.UUID]*models.WarehouseInventory)
		}
		invMap[inv.WarehouseID][inv.VariantID] = inv
	}

	var allocations []WarehouseAllocation

	// Strategy A: Single nearest warehouse capable of fulfilling all items
	var chosenSingle *models.Warehouse
	for i := range warehouses {
		wh := warehouses[i]
		canFulfillAll := true
		for variantID, totalQty := range requiredByVariant {
			inv := invMap[wh.ID][variantID]
			if inv == nil || (inv.StockOnHand-inv.ReservedStock) < totalQty {
				canFulfillAll = false
				break
			}
		}
		if canFulfillAll {
			chosenSingle = &wh
			break
		}
	}

	if chosenSingle != nil {
		copied := make([]AllocationRequestItem, len(items))
		copy(copied, items)
		allocations = []WarehouseAllocation{{Warehouse: *chosenSingle, Items: copied}}
	} else {
		// Strategy B: Split-fulfillment across nearest warehouses
		allocByWh := make(map[uuid.UUID][]AllocationRequestItem)
		tentativeReserved := make(map[uuid.UUID]int)

		for _, req := range items {
			remaining := req.Quantity
			for _, wh := range warehouses {
				if remaining == 0 {
					break
				}
				inv := invMap[wh.ID][req.VariantID]
				if inv == nil {
					continue
				}
				avail := inv.StockOnHand - inv.ReservedStock - tentativeReserved[inv.ID]
				if avail <= 0 {
					continue
				}
				take := minInt(avail, remaining)
				tentativeReserved[inv.ID] += take
				remaining -= take

				allocByWh[wh.ID] = append(allocByWh[wh.ID], AllocationRequestItem{
					OrderItemID: req.OrderItemID,
					VariantID:   req.VariantID,
					Quantity:    take,
				})
			}
			if remaining > 0 {
				return nil, fmt.Errorf("%w: variant %s short by %d", ErrInsufficientStock, req.VariantID, remaining)
			}
		}

		for _, wh := range warehouses {
			if allocItems, ok := allocByWh[wh.ID]; ok {
				allocations = append(allocations, WarehouseAllocation{
					Warehouse: whByID[wh.ID],
					Items:     allocItems,
				})
			}
		}
	}

	expiresAt := time.Now().Add(unpaidReservationTTL)

	// Persist reservations + InventoryReservation rows + immutable InventoryLedger
	for _, alloc := range allocations {
		for _, item := range alloc.Items {
			inv := invMap[alloc.Warehouse.ID][item.VariantID]

			res := tx.Model(&models.WarehouseInventory{}).
				Where("id = ? AND version = ? AND (stock_on_hand - reserved_stock) >= ?",
					inv.ID, inv.Version, item.Quantity).
				Updates(map[string]any{
					"reserved_stock": gorm.Expr("reserved_stock + ?", item.Quantity),
					"version":        gorm.Expr("version + 1"),
				})

			if res.Error != nil {
				return nil, fmt.Errorf("reserve stock: %w", res.Error)
			}
			if res.RowsAffected == 0 {
				return nil, fmt.Errorf("%w: concurrent modification on variant %s", ErrInsufficientStock, item.VariantID)
			}

			inv.ReservedStock += item.Quantity
			inv.Version++
			availAfter := inv.StockOnHand - inv.ReservedStock

			reservation := models.InventoryReservation{
				OrderID:     orderID,
				OrderItemID: item.OrderItemID,
				WarehouseID: alloc.Warehouse.ID,
				VariantID:   item.VariantID,
				Quantity:    item.Quantity,
				Status:      models.ReservationReserved,
				ExpiresAt:   &expiresAt,
			}
			if err := tx.Create(&reservation).Error; err != nil {
				return nil, fmt.Errorf("create inventory reservation: %w", err)
			}

			ledger := models.InventoryLedger{
				WarehouseID:   alloc.Warehouse.ID,
				VariantID:     item.VariantID,
				MovementType:  models.StockReserve,
				QuantityDelta: -item.Quantity,
				BalanceAfter:  availAfter,
				ReferenceType: "order",
				ReferenceID:   &orderID,
				Note:          fmt.Sprintf("Reserved for order %s", orderID),
			}
			if err := tx.Create(&ledger).Error; err != nil {
				return nil, fmt.Errorf("create inventory ledger: %w", err)
			}
		}
	}

	return allocations, nil
}

// ClearReservationExpiry removes the 15-min timeout once payment succeeds or COD is confirmed.
func (s *InventoryAllocationService) ClearReservationExpiryTx(tx *gorm.DB, orderID uuid.UUID) error {
	return tx.Model(&models.InventoryReservation{}).
		Where("order_id = ? AND status = ?", orderID, models.ReservationReserved).
		Update("expires_at", nil).Error
}

// ReleaseReservation releases reserved stock if payment fails or an order is cancelled before dispatch.
func (s *InventoryAllocationService) ReleaseReservation(
	ctx context.Context,
	orderID, warehouseID, variantID uuid.UUID,
	qty int,
	reason string,
) error {
	if qty <= 0 {
		return ErrInvalidQuantity
	}

	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		// Idempotency guard: only release if reservation is still in 'reserved' state
		resUpdate := tx.Model(&models.InventoryReservation{}).
			Where("order_id = ? AND warehouse_id = ? AND variant_id = ? AND status = ?",
				orderID, warehouseID, variantID, models.ReservationReserved).
			Updates(map[string]any{
				"status":      models.ReservationReleased,
				"released_at": &now,
			})
		if resUpdate.Error != nil {
			return resUpdate.Error
		}
		if resUpdate.RowsAffected == 0 {
			return nil // Already released or committed
		}

		var inv models.WarehouseInventory
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("warehouse_id = ? AND variant_id = ?", warehouseID, variantID).
			First(&inv).Error; err != nil {
			return err
		}

		releaseQty := minInt(qty, inv.ReservedStock)
		if releaseQty <= 0 {
			return nil
		}

		res := tx.Model(&models.WarehouseInventory{}).
			Where("id = ? AND version = ? AND reserved_stock >= ?", inv.ID, inv.Version, releaseQty).
			Updates(map[string]any{
				"reserved_stock": gorm.Expr("reserved_stock - ?", releaseQty),
				"version":        gorm.Expr("version + 1"),
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errors.New("release reservation failed: concurrent modification")
		}

		ledger := models.InventoryLedger{
			WarehouseID:   warehouseID,
			VariantID:     variantID,
			MovementType:  models.StockRelease,
			QuantityDelta: releaseQty,
			BalanceAfter:  inv.StockOnHand - (inv.ReservedStock - releaseQty),
			ReferenceType: "order",
			ReferenceID:   &orderID,
			Note:          reason,
		}
		if err := tx.Create(&ledger).Error; err != nil {
			return err
		}
		return syncVariantAggregateStockTx(tx, variantID)
	})
}

// ConfirmDispatch atomically commits reserved stock -> physical stock deduction once courier picks up the parcel.
// Safe against duplicate Shiprocket webhooks (idempotent via InventoryReservation status).
func (s *InventoryAllocationService) ConfirmDispatch(
	ctx context.Context,
	orderID, shipmentID, warehouseID, variantID uuid.UUID,
	qty int,
) error {
	if qty <= 0 {
		return ErrInvalidQuantity
	}

	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Transition reservation reserved -> committed exactly once
		resCommit := tx.Model(&models.InventoryReservation{}).
			Where("order_id = ? AND warehouse_id = ? AND variant_id = ? AND status = ?",
				orderID, warehouseID, variantID, models.ReservationReserved).
			Update("status", models.ReservationCommitted)
		if resCommit.Error != nil {
			return resCommit.Error
		}
		if resCommit.RowsAffected == 0 {
			return nil // Already dispatched/committed on an earlier webhook scan
		}

		var inv models.WarehouseInventory
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("warehouse_id = ? AND variant_id = ?", warehouseID, variantID).
			First(&inv).Error; err != nil {
			return err
		}

		res := tx.Model(&models.WarehouseInventory{}).
			Where("id = ? AND version = ? AND stock_on_hand >= ? AND reserved_stock >= ?",
				inv.ID, inv.Version, qty, qty).
			Updates(map[string]any{
				"stock_on_hand":  gorm.Expr("stock_on_hand - ?", qty),
				"reserved_stock": gorm.Expr("reserved_stock - ?", qty),
				"version":        gorm.Expr("version + 1"),
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errors.New("dispatch mismatch: insufficient reserved or on-hand stock")
		}

		ledger := models.InventoryLedger{
			WarehouseID:   warehouseID,
			VariantID:     variantID,
			MovementType:  models.StockDispatch,
			QuantityDelta: -qty,
			BalanceAfter:  inv.StockOnHand - qty,
			ReferenceType: "shipment",
			ReferenceID:   &shipmentID,
			Note:          "Physically dispatched via 3PL courier",
		}
		if err := tx.Create(&ledger).Error; err != nil {
			return err
		}
		return syncVariantAggregateStockTx(tx, variantID)
	})
}

// RestockInventory adds returned/RTO items back into warehouse sellable stock + writes ledger.
func (s *InventoryAllocationService) RestockInventory(
	ctx context.Context,
	warehouseID, variantID uuid.UUID,
	qty int,
	refType string,
	refID uuid.UUID,
	note string,
) error {
	if qty <= 0 {
		return ErrInvalidQuantity
	}

	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var inv models.WarehouseInventory
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("warehouse_id = ? AND variant_id = ?", warehouseID, variantID).
			First(&inv).Error; err != nil {
			return err
		}

		if err := tx.Model(&models.WarehouseInventory{}).
			Where("id = ? AND version = ?", inv.ID, inv.Version).
			Updates(map[string]any{
				"stock_on_hand": gorm.Expr("stock_on_hand + ?", qty),
				"version":       gorm.Expr("version + 1"),
			}).Error; err != nil {
			return err
		}

		ledger := models.InventoryLedger{
			WarehouseID:   warehouseID,
			VariantID:     variantID,
			MovementType:  models.StockRelease,
			QuantityDelta: qty,
			BalanceAfter:  (inv.StockOnHand + qty) - inv.ReservedStock,
			ReferenceType: refType,
			ReferenceID:   &refID,
			Note:          note,
		}
		if err := tx.Create(&ledger).Error; err != nil {
			return err
		}
		return syncVariantAggregateStockTx(tx, variantID)
	})
}

// ReleaseExpiredReservations cancels unpaid pending orders whose 15-min payment window expired.
func (s *InventoryAllocationService) ReleaseExpiredReservations(ctx context.Context, orderRepo OrderRepository) (int, error) {
	var expiredOrderIDs []uuid.UUID
	err := s.db.WithContext(ctx).
		Table("inventory_reservations ir").
		Select("DISTINCT ir.order_id").
		Joins("JOIN orders o ON o.id = ir.order_id").
		Where("ir.status = ? AND ir.expires_at IS NOT NULL AND ir.expires_at < ? AND o.status = ?",
			models.ReservationReserved, time.Now(), models.OrderPending).
		Limit(50).
		Scan(&expiredOrderIDs).Error
	if err != nil || len(expiredOrderIDs) == 0 {
		return 0, err
	}

	released := 0
	for _, orderID := range expiredOrderIDs {
		if err := orderRepo.CancelPendingOrderAndRelease(ctx, orderID, "Unpaid checkout expired after 15m", s); err == nil {
			released++
		}
	}
	return released, nil
}

// GetNearestWarehouseForPincode helps Checkout & Product Details pick the closest active warehouse for serviceability checks.
func (s *InventoryAllocationService) GetNearestWarehouseForPincode(ctx context.Context, pincode, state string) (*models.Warehouse, error) {
	var warehouses []models.Warehouse
	if err := s.db.WithContext(ctx).Where("is_active = ?", true).Find(&warehouses).Error; err != nil {
		return nil, err
	}
	if len(warehouses) == 0 {
		return nil, ErrNoActiveWarehouse
	}
	sortWarehousesByProximity(warehouses, models.Address{Pincode: pincode, State: state})
	return &warehouses[0], nil
}

// --- Proximity Scoring Helpers ---

func sortWarehousesByProximity(warehouses []models.Warehouse, dest models.Address) {
	scores := make(map[uuid.UUID]float64, len(warehouses))
	for _, wh := range warehouses {
		scores[wh.ID] = warehouseScore(wh, dest)
	}
	sort.SliceStable(warehouses, func(i, j int) bool {
		si := scores[warehouses[i].ID]
		sj := scores[warehouses[j].ID]
		if si != sj {
			return si < sj
		}
		return warehouses[i].Priority < warehouses[j].Priority
	})
}

func warehouseScore(wh models.Warehouse, dest models.Address) float64 {
	if wh.Latitude != nil && wh.Longitude != nil && dest.Latitude != nil && dest.Longitude != nil {
		return haversineKm(*wh.Latitude, *wh.Longitude, *dest.Latitude, *dest.Longitude)
	}

	whPin := strings.TrimSpace(wh.Pincode)
	destPin := strings.TrimSpace(dest.Pincode)
	if len(whPin) >= 3 && len(destPin) >= 3 {
		if whPin[:3] == destPin[:3] {
			return 50.0
		}
		if whPin[:2] == destPin[:2] {
			return 250.0
		}
	}

	whState := strings.TrimSpace(wh.State)
	destState := strings.TrimSpace(dest.State)
	if whState != "" && strings.EqualFold(whState, destState) {
		return 400.0
	}
	if len(whPin) >= 1 && len(destPin) >= 1 && whPin[:1] == destPin[:1] {
		return 600.0
	}
	return 10000.0 + float64(wh.Priority)
}

func haversineKm(lat1, lon1, lat2, lon2 float64) float64 {
	const earthRadiusKm = 6371.0
	dLat := (lat2 - lat1) * math.Pi / 180.0
	dLon := (lon2 - lon1) * math.Pi / 180.0
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*math.Pi/180.0)*math.Cos(lat2*math.Pi/180.0)*
			math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * earthRadiusKm * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}