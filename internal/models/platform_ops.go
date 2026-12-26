package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

// Indian GST Invoice record
type Invoice struct {
	ID            uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	InvoiceNumber string    `gorm:"type:varchar(50);uniqueIndex;not null"` // e.g., "INV/2026-27/000142"
	OrderID       uuid.UUID `gorm:"type:uuid;not null;uniqueIndex"`
	SellerGSTIN   string    `gorm:"type:varchar(20)"`
	CustomerGSTIN string    `gorm:"type:varchar(20)"` // For B2B buyers

	// Tax breakdown in Paise
	TaxableAmount int64 `gorm:"not null"`
	CGSTAmount    int64 `gorm:"default:0"` // Intra-state
	SGSTAmount    int64 `gorm:"default:0"` // Intra-state
	IGSTAmount    int64 `gorm:"default:0"` // Inter-state
	TotalAmount   int64 `gorm:"not null"`

	PDFURL    string    `gorm:"type:text"`
	IssuedAt  time.Time `gorm:"autoCreateTime"`

	Order Order `gorm:"foreignKey:OrderID;constraint:OnDelete:RESTRICT"`
}

// Prevents duplicate processing of Razorpay / Shiprocket webhook retries
type WebhookEvent struct {
	ID             uuid.UUID      `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	Provider       string         `gorm:"type:varchar(50);not null;uniqueIndex:idx_provider_event"` // "razorpay", "shiprocket"
	EventID        string         `gorm:"type:varchar(150);not null;uniqueIndex:idx_provider_event"`
	EventType      string         `gorm:"type:varchar(100);not null;index"`
	Payload        datatypes.JSON `gorm:"type:jsonb;not null"`
	Status         string         `gorm:"type:varchar(20);not null;default:'received'"` // received, processed, failed
	ErrorMessage   string         `gorm:"type:text"`
	ProcessedAt    *time.Time
	CreatedAt      time.Time      `gorm:"autoCreateTime;index"`
}

// Marketplace Seller model (attach SellerID to Product & Warehouse when scaling to multi-vendor)
type Seller struct {
	ID             uuid.UUID      `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	UserID         uuid.UUID      `gorm:"type:uuid;not null;uniqueIndex"`
	StoreName      string         `gorm:"type:varchar(150);not null;uniqueIndex"`
	Slug           string         `gorm:"type:varchar(160);not null;uniqueIndex"`
	GSTIN          string         `gorm:"type:varchar(20);uniqueIndex"`
	PAN            string         `gorm:"type:varchar(20)"`
	CommissionRate float64        `gorm:"type:numeric(5,2);default:10.00"` // Platform fee %
	IsVerified     bool           `gorm:"default:false;index"`
	IsActive       bool           `gorm:"default:true;index"`
	CreatedAt      time.Time      `gorm:"autoCreateTime"`
	UpdatedAt      time.Time      `gorm:"autoUpdateTime"`
	DeletedAt      gorm.DeletedAt `gorm:"index"`

	User User `gorm:"foreignKey:UserID;constraint:OnDelete:RESTRICT"`
}