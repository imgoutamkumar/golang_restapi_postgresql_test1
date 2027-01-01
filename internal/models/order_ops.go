package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
)

type ReservationStatus string

const (
	ReservationReserved  ReservationStatus = "reserved"
	ReservationCommitted ReservationStatus = "committed"
	ReservationReleased  ReservationStatus = "released"
	ReservationExpired   ReservationStatus = "expired"
)

type OrderStatusSource string

const (
	StatusSourceUser      OrderStatusSource = "user"
	StatusSourceAdmin     OrderStatusSource = "admin"
	StatusSourceWarehouse OrderStatusSource = "warehouse"
	StatusSourceWebhook   OrderStatusSource = "webhook"
	StatusSourceWorker    OrderStatusSource = "worker"
	StatusSourceSystem    OrderStatusSource = "system"
)

type InventoryReservation struct {
	ID          uuid.UUID         `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	OrderID     uuid.UUID         `gorm:"type:uuid;not null;index"`
	OrderItemID uuid.UUID         `gorm:"type:uuid;not null"`
	WarehouseID uuid.UUID         `gorm:"type:uuid;not null"`
	VariantID   uuid.UUID         `gorm:"type:uuid;not null"`
	Quantity    int               `gorm:"not null;check:quantity > 0"`
	Status      ReservationStatus `gorm:"type:varchar(20);not null;default:'reserved'"`
	ExpiresAt   *time.Time        `gorm:"type:timestamptz"`
	ReleasedAt  *time.Time        `gorm:"type:timestamptz"`
	CreatedAt   time.Time         `gorm:"type:timestamptz;not null;default:now()"`
	UpdatedAt   time.Time         `gorm:"type:timestamptz;not null;default:now()"`

	Order     Order          `gorm:"foreignKey:OrderID;constraint:OnDelete:RESTRICT"`
	OrderItem OrderItem      `gorm:"foreignKey:OrderItemID;constraint:OnDelete:RESTRICT"`
	Warehouse Warehouse      `gorm:"foreignKey:WarehouseID;constraint:OnDelete:RESTRICT"`
	Variant   ProductVariant `gorm:"foreignKey:VariantID;constraint:OnDelete:RESTRICT"`
}

type OrderStatusHistory struct {
	ID         uuid.UUID         `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	OrderID    uuid.UUID         `gorm:"type:uuid;not null"`
	FromStatus *string           `gorm:"type:varchar(30)"`
	ToStatus   string            `gorm:"type:varchar(30);not null"`
	ChangedBy  *uuid.UUID        `gorm:"type:uuid"`
	Source     OrderStatusSource `gorm:"type:varchar(30);not null"`
	Reason     *string           `gorm:"type:text"`
	Metadata   datatypes.JSON    `gorm:"type:jsonb;not null;default:'{}'"`
	CreatedAt  time.Time         `gorm:"type:timestamptz;not null;default:now()"`

	Order         Order `gorm:"foreignKey:OrderID;constraint:OnDelete:RESTRICT"`
	ChangedByUser *User `gorm:"foreignKey:ChangedBy;constraint:OnDelete:SET NULL"`
}

func (OrderStatusHistory) TableName() string { return "order_status_history" }

