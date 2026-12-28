package models

import (
	"time"

	"github.com/google/uuid"
)

type StockTransferStatus string

const (
	StockTransferDraft      StockTransferStatus = "draft"
	StockTransferDispatched StockTransferStatus = "dispatched"
	StockTransferInTransit  StockTransferStatus = "in_transit"
	StockTransferReceived   StockTransferStatus = "received"
	StockTransferCancelled  StockTransferStatus = "cancelled"
)

type ServiceablePincode struct {
	Pincode            string    `gorm:"type:varchar(15);primaryKey;not null"`
	Provider           string    `gorm:"type:varchar(50);primaryKey;not null;default:'shiprocket'"`
	City               *string   `gorm:"type:varchar(100)"`
	State              *string   `gorm:"type:varchar(100)"`
	IsPrepaidAvailable bool      `gorm:"not null;default:true"`
	IsCodAvailable     bool      `gorm:"not null;default:true"`
	EstimatedDaysMin   *int16    `gorm:"type:smallint"`
	EstimatedDaysMax   *int16    `gorm:"type:smallint"`
	CachedAt           time.Time `gorm:"type:timestamptz;not null;default:now()"`
	ExpiresAt          time.Time `gorm:"type:timestamptz;not null;index"`
}

type StockTransfer struct {
	ID                uuid.UUID           `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	TransferNumber    string              `gorm:"type:varchar(40);uniqueIndex;not null"`
	SourceWarehouseID uuid.UUID           `gorm:"type:uuid;not null"`
	DestWarehouseID   uuid.UUID           `gorm:"type:uuid;not null"`
	Status            StockTransferStatus `gorm:"type:varchar(25);not null;default:'draft'"`
	Notes             *string             `gorm:"type:text"`
	CreatedBy         uuid.UUID           `gorm:"type:uuid;not null"`
	ReceivedBy        *uuid.UUID          `gorm:"type:uuid"`
	DispatchedAt      *time.Time          `gorm:"type:timestamptz"`
	ReceivedAt        *time.Time          `gorm:"type:timestamptz"`
	CreatedAt         time.Time           `gorm:"type:timestamptz;not null;default:now()"`
	UpdatedAt         time.Time           `gorm:"type:timestamptz;not null;default:now()"`

	SourceWarehouse Warehouse           `gorm:"foreignKey:SourceWarehouseID;constraint:OnDelete:RESTRICT"`
	DestWarehouse   Warehouse           `gorm:"foreignKey:DestWarehouseID;constraint:OnDelete:RESTRICT"`
	CreatedByUser   User                `gorm:"foreignKey:CreatedBy;constraint:OnDelete:RESTRICT"`
	ReceivedByUser  *User               `gorm:"foreignKey:ReceivedBy;constraint:OnDelete:RESTRICT"`
	Items           []StockTransferItem `gorm:"foreignKey:TransferID;constraint:OnDelete:CASCADE"`
}

type StockTransferItem struct {
	ID               uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	TransferID       uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:uq_transfer_variant"`
	VariantID        uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:uq_transfer_variant"`
	QuantitySent     int       `gorm:"not null;check:quantity_sent > 0"`
	QuantityReceived int       `gorm:"not null;default:0;check:quantity_received >= 0"`

	Transfer StockTransfer  `gorm:"foreignKey:TransferID;constraint:OnDelete:CASCADE"`
	Variant  ProductVariant `gorm:"foreignKey:VariantID;constraint:OnDelete:RESTRICT"`
}