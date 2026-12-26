package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
)

type ReturnType string
type ReturnStatus string
type RefundStatus string

const (
	ReturnTypeRefund   ReturnType = "refund"
	ReturnTypeExchange ReturnType = "exchange"

	ReturnRequested      ReturnStatus = "requested"
	ReturnApproved       ReturnStatus = "approved"
	ReturnRejected       ReturnStatus = "rejected"
	ReturnPickupAssigned ReturnStatus = "pickup_assigned"
	ReturnInTransit      ReturnStatus = "in_transit"
	ReturnReceivedAtHub  ReturnStatus = "received_at_hub"
	ReturnQCPassed       ReturnStatus = "qc_passed"
	ReturnQCFailed       ReturnStatus = "qc_failed"
	ReturnCompleted      ReturnStatus = "completed"

	RefundInitiated RefundStatus = "initiated"
	RefundProcessed RefundStatus = "processed"
	RefundFailed    RefundStatus = "failed"
)

type ReturnRequest struct {
	ID                uuid.UUID    `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	OrderID           uuid.UUID    `gorm:"type:uuid;not null;index"`
	OrderItemID       uuid.UUID    `gorm:"type:uuid;not null;index"`
	UserID            uuid.UUID    `gorm:"type:uuid;not null;index"`
	ReturnWarehouseID *uuid.UUID   `gorm:"type:uuid;index"`
	ReverseShipmentID *uuid.UUID   `gorm:"type:uuid;index"` // Links to Shipment with IsReverse=true
	Type              ReturnType   `gorm:"type:varchar(20);not null"`
	Quantity          int          `gorm:"not null;check:quantity > 0"`
	Reason            string       `gorm:"type:varchar(100);not null"`
	Comments          string       `gorm:"type:text"`
	ProofImages       datatypes.JSON `gorm:"type:jsonb;default:'[]'"` // Customer uploaded defect photos
	Status            ReturnStatus `gorm:"type:varchar(30);not null;default:'requested';index"`
	QCNotes           string       `gorm:"type:text"`

	// If Type == "exchange", optionally track replacement variant
	ExchangeVariantID *uuid.UUID `gorm:"type:uuid"`

	CreatedAt time.Time `gorm:"autoCreateTime"`
	UpdatedAt time.Time `gorm:"autoUpdateTime"`

	Order     Order     `gorm:"foreignKey:OrderID;constraint:OnDelete:RESTRICT"`
	OrderItem OrderItem `gorm:"foreignKey:OrderItemID;constraint:OnDelete:RESTRICT"`
	User      User      `gorm:"foreignKey:UserID;constraint:OnDelete:RESTRICT"`
}

type Refund struct {
	ID               uuid.UUID    `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	OrderID          uuid.UUID    `gorm:"type:uuid;not null;index"`
	PaymentID        *uuid.UUID   `gorm:"type:uuid;index"` // Nullable for COD bank/UPI refunds
	ReturnRequestID  *uuid.UUID   `gorm:"type:uuid;index"`
	RazorpayRefundID string       `gorm:"type:varchar(100);uniqueIndex"`
	Amount           int64        `gorm:"not null;check:amount > 0"` // Paise
	Method           string       `gorm:"type:varchar(30);not null"` // "original_source", "store_credit", "upi"
	Status           RefundStatus `gorm:"type:varchar(20);not null;default:'initiated';index"`
	FailureReason    string       `gorm:"type:text"`
	ProcessedAt      *time.Time

	CreatedAt time.Time `gorm:"autoCreateTime"`
	UpdatedAt time.Time `gorm:"autoUpdateTime"`

	Order Order `gorm:"foreignKey:OrderID;constraint:OnDelete:RESTRICT"`
}