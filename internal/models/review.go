package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

type ProductReview struct {
	ID                 uuid.UUID      `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	ProductID          uuid.UUID      `gorm:"type:uuid;not null;uniqueIndex:idx_user_product_review"`
	UserID             uuid.UUID      `gorm:"type:uuid;not null;uniqueIndex:idx_user_product_review"`
	OrderItemID        *uuid.UUID     `gorm:"type:uuid;index"` // Non-null proves Verified Purchase
	Rating             int            `gorm:"not null;check:rating >= 1 AND rating <= 5;index"`
	Title              string         `gorm:"type:varchar(150)"`
	Comment            string         `gorm:"type:text"`
	Images             datatypes.JSON `gorm:"type:jsonb;default:'[]'"`
	IsVerifiedPurchase bool           `gorm:"default:false"`
	IsApproved         bool           `gorm:"default:true;index"` // Moderation switch
	HelpfulCount       int            `gorm:"default:0"`

	CreatedAt time.Time      `gorm:"autoCreateTime;index"`
	UpdatedAt time.Time      `gorm:"autoUpdateTime"`
	DeletedAt gorm.DeletedAt `gorm:"index"`

	Product Product `gorm:"foreignKey:ProductID;constraint:OnDelete:CASCADE"`
	User    User    `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE"`
}