package models

import (
	"time"

	"github.com/google/uuid"
)

type RefundItem struct {
	ID          uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	RefundID    uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:uq_refund_order_item"`
	OrderItemID uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:uq_refund_order_item"`
	Quantity    int       `gorm:"not null;check:quantity > 0"`
	Amount      int64     `gorm:"not null;check:amount > 0"`             // Paise
	TaxAmount   int64     `gorm:"not null;default:0;check:tax_amount >= 0"` // Paise
	CreatedAt   time.Time `gorm:"type:timestamptz;not null;default:now()"`

	Refund    Refund    `gorm:"foreignKey:RefundID;constraint:OnDelete:CASCADE"`
	OrderItem OrderItem `gorm:"foreignKey:OrderItemID;constraint:OnDelete:RESTRICT"`
}