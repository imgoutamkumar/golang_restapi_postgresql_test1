package models

import (
    "time"

    "github.com/google/uuid"
)

type Wishlist struct {
    ID        uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
    
    // FIX 1: Changed from 'string' to 'uuid.UUID'
    // FIX 2: Changed from 'uniqueIndex' to 'index'. Amazon allows users to create multiple wishlists (e.g., "Birthday", "Wedding").
    UserID    uuid.UUID `gorm:"type:uuid;not null;index"` 
    
    Name      string    `gorm:"type:varchar(100);not null;default:'My Wishlist'"`
    
    // FIX 3: Must be PascalCase (IsPublic). Unexported lowercase variables (is_public) are ignored by GORM.
    IsPublic  bool      `gorm:"default:false"` 

    // Audit Timestamps
    CreatedAt time.Time `gorm:"autoCreateTime"`
    UpdatedAt time.Time `gorm:"autoUpdateTime"`

    // Relations
    User  User           `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE"`
    Items []WishlistItem `gorm:"foreignKey:WishlistID;constraint:OnDelete:CASCADE"`
}

type WishlistItem struct {
    ID         uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
    
    // CRITICAL: Composite unique index. A user cannot add the exact same variant to the same wishlist twice.
    WishlistID uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:idx_wishlist_variant"`
    VariantID  uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:idx_wishlist_variant"`

    // Added: Wishlists are almost ALWAYS sorted by "Date Added" on the frontend.
    CreatedAt  time.Time `gorm:"autoCreateTime;index"` 

    // Relations
    Wishlist   Wishlist       `gorm:"constraint:OnDelete:CASCADE"`
    Variant    ProductVariant `gorm:"foreignKey:VariantID;constraint:OnDelete:CASCADE"`
}