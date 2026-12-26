package repository

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrInsufficientStock = errors.New("insufficient stock across active warehouses")
	ErrNoActiveWarehouse = errors.New("no active warehouses available")
	ErrInvalidQuantity   = errors.New("quantity must be greater than zero")
)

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

// AllocateAndReserve runs warehouse allocation and stock reservation in its own transaction.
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

// AllocateAndReserveTx runs inside an existing GORM transaction (ideal for atomic checkout).
func (s *InventoryAllocationService) AllocateAndReserveTx(
	tx *gorm.DB,
	orderID uuid.UUID,
	destAddress models.Address,
	items []AllocationRequestItem,
) ([]WarehouseAllocation, error) {
	if len(items) == 0 {
		return nil, errors.New("no items provided for allocation")
	}

	// Aggregate total required quantity per variant & validate quantities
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

	// 1. Fetch active warehouses
	var warehouses []models.Warehouse
	if err := tx.Where("is_active = ?", true).Find(&warehouses).Error; err != nil {
		return nil, fmt.Errorf("fetch warehouses: %w", err)
	}
	if len(warehouses) == 0 {
		return nil, ErrNoActiveWarehouse
	}

	// 2. Sort active warehouses by proximity
	sortWarehousesByProximity(warehouses, destAddress)

	activeWarehouseIDs := make([]uuid.UUID, 0, len(warehouses))
	whByID := make(map[uuid.UUID]models.Warehouse, len(warehouses))
	for _, wh := range warehouses {
		activeWarehouseIDs = append(activeWarehouseIDs, wh.ID)
		whByID[wh.ID] = wh
	}

	// 3. Lock ONLY active warehouses' candidate inventory rows in deterministic order (prevents deadlocks)
	var inventories []models.WarehouseInventory
	if err := tx.
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("warehouse_id IN ? AND variant_id IN ?", activeWarehouseIDs, variantIDs).
		Order("warehouse_id ASC, variant_id ASC").
		Find(&inventories).Error; err != nil {
		return nil, fmt.Errorf("lock warehouse inventory: %w", err)
	}

	// Index available stock: invMap[warehouseID][variantID] = *WarehouseInventory
	invMap := make(map[uuid.UUID]map[uuid.UUID]*models.WarehouseInventory, len(warehouses))
	for i := range inventories {
		inv := &inventories[i]
		if invMap[inv.WarehouseID] == nil {
			invMap[inv.WarehouseID] = make(map[uuid.UUID]*models.WarehouseInventory)
		}
		invMap[inv.WarehouseID][inv.VariantID] = inv
	}

	var allocations []WarehouseAllocation

	// 4. Strategy A: Prefer a single nearest warehouse that can fulfill ALL aggregated variant quantities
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
		copiedItems := make([]AllocationRequestItem, len(items))
		copy(copiedItems, items)
		allocations = []WarehouseAllocation{{
			Warehouse: *chosenSingle,
			Items:     copiedItems,
		}}
	} else {
		// 5. Strategy B: Split-fulfillment across nearest warehouses
		allocByWh := make(map[uuid.UUID][]AllocationRequestItem)
		tentativeReserved := make(map[uuid.UUID]int) // keyed by WarehouseInventory.ID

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

		// Preserve proximity order
		for _, wh := range warehouses {
			if allocItems, ok := allocByWh[wh.ID]; ok {
				allocations = append(allocations, WarehouseAllocation{
					Warehouse: whByID[wh.ID],
					Items:     allocItems,
				})
			}
		}
	}

	// 6. Persist reservations with optimistic version check + write immutable InventoryLedger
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
		return tx.Create(&ledger).Error
	})
}

// ConfirmDispatch deducts both StockOnHand and ReservedStock once the courier picks up the parcel.
func (s *InventoryAllocationService) ConfirmDispatch(
	ctx context.Context,
	shipmentID, warehouseID, variantID uuid.UUID,
	qty int,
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
			BalanceAfter:  inv.StockOnHand - qty, // Physical on-hand balance remaining in warehouse
			ReferenceType: "shipment",
			ReferenceID:   &shipmentID,
			Note:          "Physically dispatched via 3PL courier",
		}
		return tx.Create(&ledger).Error
	})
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

// Lower score = closer / preferred warehouse.
func warehouseScore(wh models.Warehouse, dest models.Address) float64 {
	// 1. Exact Haversine distance in km if both coordinates exist
	if wh.Latitude != nil && wh.Longitude != nil && dest.Latitude != nil && dest.Longitude != nil {
		return haversineKm(*wh.Latitude, *wh.Longitude, *dest.Latitude, *dest.Longitude)
	}

	// 2. Fallback: Indian Pincode prefix & State heuristic
	whPin := strings.TrimSpace(wh.Pincode)
	destPin := strings.TrimSpace(dest.Pincode)

	if len(whPin) >= 3 && len(destPin) >= 3 {
		if whPin[:3] == destPin[:3] {
			return 50.0 // Same sorting district
		}
		if whPin[:2] == destPin[:2] {
			return 250.0 // Same postal sub-region
		}
	}

	whState := strings.TrimSpace(wh.State)
	destState := strings.TrimSpace(dest.State)
	if whState != "" && strings.EqualFold(whState, destState) {
		return 400.0 // Same state (checked BEFORE 1-digit postal zone)
	}

	if len(whPin) >= 1 && len(destPin) >= 1 && whPin[:1] == destPin[:1] {
		return 600.0 // Same broad postal zone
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