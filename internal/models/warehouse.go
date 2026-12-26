package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type StockMovementType string

const (
	StockInbound    StockMovementType = "inbound"    // Restock / PO received
	StockReserve    StockMovementType = "reserve"    // Held during checkout/order
	StockRelease    StockMovementType = "release"    // Released on payment fail/cancel
	StockDispatch   StockMovementType = "dispatch"   // Physically shipped out
	StockReturn     StockMovementType = "return"     // Restocked from customer return
	StockDamage     StockMovementType = "damage"     // Written off as damaged
	StockAdjustment StockMovementType = "adjustment" // Manual audit correction
)

type Warehouse struct {
	ID   uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	Code string    `gorm:"type:varchar(30);uniqueIndex;not null"` // e.g., "BLR-FC-01"
	Name string    `gorm:"type:varchar(150);not null"`

	// CRITICAL FOR SHIPROCKET: Must match the exact Pickup Location nickname registered in Shiprocket
	ShiprocketPickupLocation string `gorm:"type:varchar(100);uniqueIndex"`

	ContactName  string   `gorm:"type:varchar(100);not null"`
	ContactPhone string   `gorm:"type:varchar(20);not null"`
	ContactEmail string   `gorm:"type:varchar(100)"`
	AddressLine1 string   `gorm:"type:varchar(255);not null"`
	AddressLine2 string   `gorm:"type:varchar(255)"`
	City         string   `gorm:"type:varchar(100);not null"`
	State        string   `gorm:"type:varchar(100);not null"`
	Country      string   `gorm:"type:varchar(100);not null;default:'India'"`
	Pincode      string   `gorm:"type:varchar(15);not null;index"`
	Latitude     *float64 `gorm:"type:numeric(10,7)"`
	Longitude    *float64 `gorm:"type:numeric(10,7)"`

	Priority int  `gorm:"default:1;index"` // Tie-breaker when multiple hubs can fulfill
	IsActive bool `gorm:"default:true;index"`

	// Optional: Link if you expand to a multi-seller marketplace later
	SellerID *uuid.UUID `gorm:"type:uuid;index"`

	CreatedAt time.Time      `gorm:"autoCreateTime"`
	UpdatedAt time.Time      `gorm:"autoUpdateTime"`
	DeletedAt gorm.DeletedAt `gorm:"index"`

	Inventories []WarehouseInventory `gorm:"foreignKey:WarehouseID;constraint:OnDelete:RESTRICT"`
}

// Per-warehouse stock with reservation support & optimistic concurrency control
type WarehouseInventory struct {
	ID          uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	WarehouseID uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:idx_wh_variant"`
	VariantID   uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:idx_wh_variant"`

	// Available to sell = StockOnHand - ReservedStock
	StockOnHand   int    `gorm:"not null;default:0;check:stock_on_hand >= 0"`
	ReservedStock int    `gorm:"not null;default:0;check:reserved_stock >= 0 AND reserved_stock <= stock_on_hand"`
	DamagedStock  int    `gorm:"not null;default:0;check:damaged_stock >= 0"`
	ReorderLevel  int    `gorm:"not null;default:5"`
	BinLocation   string `gorm:"type:varchar(50)"` // Warehouse shelf/rack e.g., "A04-R2-B1"

	// Optimistic locking to prevent race conditions during flash sales
	Version int64 `gorm:"not null;default:1"`

	UpdatedAt time.Time `gorm:"autoUpdateTime"`

	Warehouse Warehouse      `gorm:"foreignKey:WarehouseID;constraint:OnDelete:RESTRICT"`
	Variant   ProductVariant `gorm:"foreignKey:VariantID;constraint:OnDelete:RESTRICT"`
}

// Immutable audit log of every stock change (never update/delete rows)
type InventoryLedger struct {
	ID            uuid.UUID         `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	WarehouseID   uuid.UUID         `gorm:"type:uuid;not null;index"`
	VariantID     uuid.UUID         `gorm:"type:uuid;not null;index"`
	MovementType  StockMovementType `gorm:"type:varchar(30);not null;index"`
	QuantityDelta int               `gorm:"not null"` // +10 or -2
	BalanceAfter  int               `gorm:"not null"`
	ReferenceType string            `gorm:"type:varchar(50);index"` // "order", "shipment", "return", "po"
	ReferenceID   *uuid.UUID        `gorm:"type:uuid;index"`
	Note          string            `gorm:"type:text"`
	CreatedBy     *uuid.UUID        `gorm:"type:uuid"`
	CreatedAt     time.Time         `gorm:"autoCreateTime;index"`
}