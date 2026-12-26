package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
)

type ShipmentStatus string

const (
	ShipmentPending        ShipmentStatus = "pending"
	ShipmentLabelGenerated ShipmentStatus = "label_generated"
	ShipmentPickupAssigned ShipmentStatus = "pickup_scheduled"
	ShipmentPickedUp       ShipmentStatus = "picked_up"
	ShipmentInTransit      ShipmentStatus = "in_transit"
	ShipmentOutForDelivery ShipmentStatus = "out_for_delivery"
	ShipmentDelivered      ShipmentStatus = "delivered"
	ShipmentNDR            ShipmentStatus = "ndr" // Non-Delivery Report (failed attempt)
	ShipmentRTOInitiated   ShipmentStatus = "rto_initiated"
	ShipmentRTODelivered   ShipmentStatus = "rto_delivered"
	ShipmentCancelled      ShipmentStatus = "cancelled"
)

type Shipment struct {
	ID          uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	OrderID     uuid.UUID `gorm:"type:uuid;not null;index"`
	WarehouseID uuid.UUID `gorm:"type:uuid;not null;index"`

	// 3PL Aggregator / Courier Info
	Provider           string `gorm:"type:varchar(50);not null;index"` // "shiprocket", "delhivery", "self"
	CourierCompanyID   string `gorm:"type:varchar(50)"`                // Shiprocket courier_company_id
	CourierName        string `gorm:"type:varchar(100)"`               // "BlueDart", "Delhivery Surface"
	ExternalOrderID    string `gorm:"type:varchar(100);index"`         // Shiprocket order_id
	ExternalShipmentID string `gorm:"type:varchar(100);index"`         // Shiprocket shipment_id
	AWBCode            string `gorm:"type:varchar(100);uniqueIndex"`   // Air Waybill tracking number
	TrackingURL        string `gorm:"type:text"`
	LabelURL           string `gorm:"type:text"`
	ManifestURL        string `gorm:"type:text"`

	// Physical Package Dimensions (Required by Shiprocket & courier volumetric weight billing)
	WeightGrams int     `gorm:"not null"`
	LengthCm    float64 `gorm:"type:numeric(8,2);not null"`
	BreadthCm   float64 `gorm:"type:numeric(8,2);not null"`
	HeightCm    float64 `gorm:"type:numeric(8,2);not null"`

	// Financials (in Paise)
	ShippingCost int64 `gorm:"default:0"` // Actual cost charged by courier
	CODAmount    int64 `gorm:"default:0"` // > 0 if Cash on Delivery

	Status            ShipmentStatus `gorm:"type:varchar(30);not null;default:'pending';index"`
	IsReverse         bool           `gorm:"default:false;index"` // True for return pickups
	EstimatedDelivery *time.Time
	PickedUpAt        *time.Time
	DeliveredAt       *time.Time

	// Store raw API response for debugging 3PL issues without schema changes
	ProviderMetadata datatypes.JSON `gorm:"type:jsonb;default:'{}'"`

	CreatedAt time.Time `gorm:"autoCreateTime"`
	UpdatedAt time.Time `gorm:"autoUpdateTime"`

	Order          Order                   `gorm:"foreignKey:OrderID;constraint:OnDelete:RESTRICT"`
	Warehouse      Warehouse               `gorm:"foreignKey:WarehouseID;constraint:OnDelete:RESTRICT"`
	Items          []ShipmentItem          `gorm:"foreignKey:ShipmentID;constraint:OnDelete:CASCADE"`
	TrackingEvents []ShipmentTrackingEvent `gorm:"foreignKey:ShipmentID;constraint:OnDelete:CASCADE"`
}

// Supports partial/split shipments of an order
type ShipmentItem struct {
	ID          uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	ShipmentID  uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:idx_ship_orderitem"`
	OrderItemID uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:idx_ship_orderitem"`
	Quantity    int       `gorm:"not null;check:quantity > 0"`

	Shipment  Shipment  `gorm:"foreignKey:ShipmentID;constraint:OnDelete:CASCADE"`
	OrderItem OrderItem `gorm:"foreignKey:OrderItemID;constraint:OnDelete:RESTRICT"`
}

// Timeline events populated by Shiprocket/Delhivery webhooks
type ShipmentTrackingEvent struct {
	ID         uuid.UUID      `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	ShipmentID uuid.UUID      `gorm:"type:uuid;not null;index"`
	Status     string         `gorm:"type:varchar(100);not null"`
	Activity   string         `gorm:"type:text;not null"` // e.g., "Reached Hub - Mumbai"
	Location   string         `gorm:"type:varchar(150)"`
	EventTime  time.Time      `gorm:"not null;index"`
	RawPayload datatypes.JSON `gorm:"type:jsonb;default:'{}'"`
	CreatedAt  time.Time      `gorm:"autoCreateTime"`
}