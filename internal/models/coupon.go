package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type CouponDiscountType string

const (
	CouponDiscountPercent CouponDiscountType = "percent"
	CouponDiscountFlat    CouponDiscountType = "flat"
)

type Coupon struct {
	ID              uuid.UUID          `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	Code            string             `gorm:"type:varchar(50);not null"`
	DiscountType    CouponDiscountType `gorm:"type:varchar(20);not null"`
	DiscountPercent float64            `gorm:"type:numeric(5,2);not null;default:0"`
	DiscountAmount  int64              `gorm:"not null;default:0"` // Paise (when flat)
	MinOrderValue   int64              `gorm:"not null;default:0"` // Paise
	MaxDiscount     *int64             `gorm:"type:bigint"`          // Paise cap (when percent)
	UsageLimit      *int
	PerUserLimit    int            `gorm:"not null;default:1;check:per_user_limit > 0"`
	UsedCount       int            `gorm:"not null;default:0;check:used_count >= 0"`
	IsActive        bool           `gorm:"not null;default:true"`
	StartsAt        *time.Time     `gorm:"type:timestamptz"`
	ExpiresAt       *time.Time     `gorm:"type:timestamptz"`
	CreatedAt       time.Time      `gorm:"type:timestamptz;not null;default:now()"`
	UpdatedAt       time.Time      `gorm:"type:timestamptz;not null;default:now()"`
	DeletedAt       gorm.DeletedAt `gorm:"index"`
}

type CouponUsage struct {
	ID              uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	CouponID        uuid.UUID `gorm:"type:uuid;not null;index"`
	UserID          uuid.UUID `gorm:"type:uuid;not null;index"`
	OrderID         uuid.UUID `gorm:"type:uuid;not null"`
	DiscountApplied int64     `gorm:"not null;check:discount_applied >= 0"` // Paise
	UsedAt          time.Time `gorm:"type:timestamptz;not null;default:now()"`

	Coupon Coupon `gorm:"foreignKey:CouponID;constraint:OnDelete:RESTRICT"`
	User   User   `gorm:"foreignKey:UserID;constraint:OnDelete:RESTRICT"`
	Order  Order  `gorm:"foreignKey:OrderID;constraint:OnDelete:RESTRICT"`
}