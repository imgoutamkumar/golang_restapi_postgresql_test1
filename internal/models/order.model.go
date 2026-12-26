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
)

type Order struct {
	ID     uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	UserID uuid.UUID `gorm:"type:uuid;not null;index"`

	// Payment Tracking
	OrderNumber     string      `gorm:"type:varchar(30);not null;uniqueIndex"`
	RazorpayOrderID string      `gorm:"type:varchar(100);index"`                     // Added to link pending order to Razorpay
	Status          OrderStatus `gorm:"type:varchar(20);not null;default:'pending'"` // Avoid custom postgres ENUMs unless necessary, varchar is safer

	// Financials (Stored in Paise - int64)
	Subtotal        int64          `gorm:"not null"`
	DiscountAmount  int64          `gorm:"default:0"`
	TaxAmount       int64          `gorm:"default:0"`
	ShippingAmount  int64          `gorm:"default:0"`
	TotalAmount     int64          `gorm:"not null"` // Final amount sent to Razorpay
	PaymentMethod   string         `gorm:"type:varchar(20);not null;default:'prepaid'"`
	PaymentStatus   string         `gorm:"type:varchar(20);not null;default:'pending'"`
	CouponCode      string         `gorm:"type:varchar(50)"`
	ShippingAddress datatypes.JSON `gorm:"type:jsonb"`
	BillingAddress  datatypes.JSON `gorm:"type:jsonb"`
	// Logistics (You need to know where to ship it!)
	// AddressID uuid.UUID `gorm:"type:uuid"`

	CreatedAt time.Time      `gorm:"not null;default:now()"`
	UpdatedAt time.Time      `gorm:"not null;default:now()"`
	DeletedAt gorm.DeletedAt `gorm:"index"`

	OrderItems []OrderItem `gorm:"foreignKey:OrderID;references:ID;constraint:OnDelete:CASCADE"` // Deleting an order CAN delete its items
	User       User        `gorm:"foreignKey:UserID;references:ID;constraint:OnDelete:RESTRICT"`
}

type OrderItem struct {
	ID        uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	OrderID   uuid.UUID `gorm:"type:uuid;not null;index"`
	VariantID uuid.UUID `gorm:"type:uuid;not null;index"`

	// Snapshots at purchase time
	ProductName       string    `gorm:"type:varchar(150);not null"`
	SKU               string    `gorm:"type:varchar(100);not null"`  // Add SKU snapshot!
	ProductPrice      int64     `gorm:"not null"`                    // Paise
	DiscountPercent   float64   `gorm:"type:numeric(5,2);default:0"` // Percentages can remain floats
	Quantity          int       `gorm:"not null;check:quantity > 0"`
	TotalPrice        int64     `gorm:"not null"` // Paise
	TaxAmount         int64     `gorm:"default:0"`
	HSNCode           string    `gorm:"type:varchar(20)"`
	FulfillmentStatus string    `gorm:"type:varchar(20);default:'unfulfilled'"`
	CreatedAt         time.Time `gorm:"type:timestamptz;not null;default:now()"`

	// Relations
	Order   Order          `gorm:"foreignKey:OrderID;constraint:OnDelete:CASCADE"`
	Variant ProductVariant `gorm:"foreignKey:VariantID;constraint:OnDelete:RESTRICT"` // IMPORTANT: RESTRICT! Never delete items people bought.
}

type Payment struct {
	ID      uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	UserID  uuid.UUID `gorm:"type:uuid;not null;index"`
	OrderID uuid.UUID `gorm:"type:uuid;not null;index"` // Added OrderID to link payment to the exact order

	RazorpayOrderID   string         `gorm:"type:varchar(100);not null;index"`
	RazorpayPaymentID string         `gorm:"type:varchar(100);not null;uniqueIndex"`
	Amount            int64          `gorm:"not null"` // Paise
	Status            string         `gorm:"type:varchar(20);not null"`
	PaymentMethod     string         `gorm:"type:varchar(20);not null"`
	GatewayPayload    datatypes.JSON `gorm:"type:jsonb"`
	Order             Order          `gorm:"foreignKey:OrderID;constraint:OnDelete:RESTRICT"`
	CreatedAt         time.Time      `gorm:"type:timestamptz;not null;default:now()"` // Payments need timestamps
}
