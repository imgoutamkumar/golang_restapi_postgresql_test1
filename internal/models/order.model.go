package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

type OrderStatus string

const (
	OrderPending   OrderStatus = "pending"
	OrderPaid      OrderStatus = "paid"
	OrderShipped   OrderStatus = "shipped"
	OrderCancelled OrderStatus = "cancelled"
	OrderDelivered OrderStatus = "delivered"
	OrderReturned  OrderStatus = "returned"
)

type Order struct {
	ID     uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	UserID uuid.UUID `gorm:"type:uuid;not null;index"`

	// Payment & Order Tracking
	OrderNumber     string      `gorm:"type:varchar(30);not null;uniqueIndex"`
	RazorpayOrderID string      `gorm:"type:varchar(100);index"`
	Status          OrderStatus `gorm:"type:varchar(20);not null;default:'pending';index"`
	Currency        string      `gorm:"type:char(3);not null;default:'INR'"`

	// Financials (Stored in Paise - int64)
	Subtotal        int64          `gorm:"not null"`
	DiscountAmount  int64          `gorm:"not null;default:0"`
	TaxAmount       int64          `gorm:"not null;default:0"`
	ShippingAmount  int64          `gorm:"not null;default:0"`
	TotalAmount     int64          `gorm:"not null"`
	PaymentMethod   string         `gorm:"type:varchar(20);not null;default:'prepaid'"`
	PaymentStatus   string         `gorm:"type:varchar(20);not null;default:'pending';index"`
	CouponCode      string         `gorm:"type:varchar(50)"`
	ShippingAddress datatypes.JSON `gorm:"type:jsonb"`
	BillingAddress  datatypes.JSON `gorm:"type:jsonb"`

	// Logistics & Lifecycle
	AddressID          *uuid.UUID `gorm:"type:uuid;index"`
	ExpiresAt          *time.Time `gorm:"type:timestamptz"`
	CancellationReason *string    `gorm:"type:text"`
	CancelledAt        *time.Time `gorm:"type:timestamptz"`

	CreatedAt time.Time      `gorm:"type:timestamptz;not null;default:now()"`
	UpdatedAt time.Time      `gorm:"type:timestamptz;not null;default:now()"`
	DeletedAt gorm.DeletedAt `gorm:"index"`

	// Relations
	OrderItems []OrderItem `gorm:"foreignKey:OrderID;references:ID;constraint:OnDelete:RESTRICT"`
	Shipments  []Shipment  `gorm:"foreignKey:OrderID;references:ID;constraint:OnDelete:RESTRICT"`
	Address    *Address    `gorm:"foreignKey:AddressID;references:ID;constraint:OnDelete:SET NULL"`
	User       User        `gorm:"foreignKey:UserID;references:ID;constraint:OnDelete:RESTRICT"`
}

type OrderItem struct {
	ID        uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	OrderID   uuid.UUID `gorm:"type:uuid;not null;index"`
	VariantID uuid.UUID `gorm:"type:uuid;not null;index"`

	// Snapshots at purchase time
	ProductName       string    `gorm:"type:varchar(150);not null"`
	SKU               string    `gorm:"type:varchar(100);not null"`
	ProductPrice      int64     `gorm:"not null"`                    // Paise
	DiscountPercent   float64   `gorm:"type:numeric(5,2);default:0"` // Percentage
	Quantity          int       `gorm:"not null;check:quantity > 0"`
	TotalPrice        int64     `gorm:"not null"` // Paise
	TaxAmount         int64     `gorm:"not null;default:0"`
	HSNCode           string    `gorm:"type:varchar(20)"`
	FulfillmentStatus string    `gorm:"type:varchar(20);not null;default:'unfulfilled'"`
	CreatedAt         time.Time `gorm:"type:timestamptz;not null;default:now()"`

	// Relations
	Order   Order          `gorm:"foreignKey:OrderID;constraint:OnDelete:RESTRICT"`
	Variant ProductVariant `gorm:"foreignKey:VariantID;constraint:OnDelete:RESTRICT"`
}

type Payment struct {
	ID      uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	UserID  uuid.UUID `gorm:"type:uuid;not null;index"`
	OrderID uuid.UUID `gorm:"type:uuid;not null;index"`

	Provider          string         `gorm:"type:varchar(50);not null;default:'razorpay'"`
	Currency          string         `gorm:"type:char(3);not null;default:'INR'"`
	RazorpayOrderID   string         `gorm:"type:varchar(100);not null;index"`
	RazorpayPaymentID string         `gorm:"type:varchar(100);not null;uniqueIndex"`
	Amount            int64          `gorm:"not null"` // Paise
	Status            string         `gorm:"type:varchar(20);not null"`
	PaymentMethod     string         `gorm:"type:varchar(20);not null"`
	GatewayPayload    datatypes.JSON `gorm:"type:jsonb"`
	PaidAt            *time.Time     `gorm:"type:timestamptz"`
	CreatedAt         time.Time      `gorm:"type:timestamptz;not null;default:now()"`

	Order Order `gorm:"foreignKey:OrderID;constraint:OnDelete:RESTRICT"`
}
