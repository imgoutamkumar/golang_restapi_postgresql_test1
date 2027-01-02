package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Cart struct {
	ID     uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey" json:"id"`
	UserID uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:ux_carts_user_active,where:deleted_at IS NULL" json:"user_id"`

	CreatedAt time.Time      `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt time.Time      `gorm:"autoUpdateTime" json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"deleted_at,omitempty"`

	CartItems []CartItem `gorm:"foreignKey:CartID;constraint:OnDelete:CASCADE" json:"cart_items,omitempty"`
	User      User       `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE" json:"user,omitempty"`
}

type CartItem struct {
	ID uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey" json:"id"`

	CartID    uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:uq_cart_variant" json:"cart_id"`
	VariantID uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:uq_cart_variant" json:"variant_id"`

	Quantity int `gorm:"not null;default:1;check:quantity > 0" json:"quantity"`

	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"updated_at"`

	Cart    Cart           `gorm:"constraint:OnDelete:CASCADE" json:"-"`
	Variant ProductVariant `gorm:"constraint:OnDelete:CASCADE" json:"variant,omitempty"`
}
