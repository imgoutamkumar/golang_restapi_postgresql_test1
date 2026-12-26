package models

import (
    "time"

    "github.com/google/uuid"
    "gorm.io/gorm"
)

type Cart struct {
    ID        uuid.UUID      `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
    UserID    uuid.UUID      `gorm:"type:uuid;not null;uniqueIndex"` // uniqueIndex: 1 User = 1 Active Cart
    
    CreatedAt time.Time      `gorm:"autoCreateTime"` // Standardized naming
    UpdatedAt time.Time      `gorm:"autoUpdateTime"`
    DeletedAt gorm.DeletedAt `gorm:"index"`

    CartItems []CartItem     `gorm:"foreignKey:CartID;constraint:OnDelete:CASCADE"`
    User      User           `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE"` // If a user deletes their account, their cart should be wiped.
}

// Notice the struct name is singular (CartItem), which is the Go/GORM standard convention
type CartItem struct {
    ID        uuid.UUID      `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
    
    // CRITICAL: Composite unique index. A cart cannot have two separate rows for the exact same variant.
    CartID    uuid.UUID      `gorm:"type:uuid;not null;uniqueIndex:idx_cart_variant"`
    VariantID uuid.UUID      `gorm:"type:uuid;not null;uniqueIndex:idx_cart_variant"`
    
    // CRITICAL: Database-level protection against malicious negative quantities
    Quantity  int            `gorm:"not null;default:1;check:quantity > 0"`
    
    CreatedAt time.Time      `gorm:"autoCreateTime"`
    UpdatedAt time.Time      `gorm:"autoUpdateTime"`
    
    // Cart items usually don't need soft-deletes. If a user removes an item from their cart, 
    // you hard-delete the row to save database space. Carts get huge fast.
    // DeletedAt gorm.DeletedAt `gorm:"index"` 

    Cart    Cart           `gorm:"constraint:OnDelete:CASCADE"`
    Variant ProductVariant `gorm:"constraint:OnDelete:CASCADE"` 
}