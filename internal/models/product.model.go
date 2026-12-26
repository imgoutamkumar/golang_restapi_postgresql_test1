package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

type ProductStatus string

const (
	ProductDraft    ProductStatus = "draft"
	ProductActive   ProductStatus = "active"
	ProductInactive ProductStatus = "inactive"
	ProductArchived ProductStatus = "archived"
)

type Brand struct {
	ID        uuid.UUID      `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	Name      string         `gorm:"type:varchar(100);not null;uniqueIndex"`
	CreatedAt time.Time      `gorm:"autoCreateTime"`
	UpdatedAt time.Time      `gorm:"autoUpdateTime"`
	DeletedAt gorm.DeletedAt `gorm:"index"` // Soft delete ensures order history isn't broken
}

type Category struct {
	ID        uuid.UUID      `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	Name      string         `gorm:"type:varchar(100);not null"`
	ParentID  *uuid.UUID     `gorm:"type:uuid;index"`
	Parent    *Category      `gorm:"foreignKey:ParentID;constraint:OnDelete:CASCADE"`
	Children  []Category     `gorm:"foreignKey:ParentID"`
	CreatedAt time.Time      `gorm:"autoCreateTime"`
	UpdatedAt time.Time      `gorm:"autoUpdateTime"`
	DeletedAt gorm.DeletedAt `gorm:"index"` // Un-commented: Categories must be soft-deletable
}

type AttributeType struct {
	ID        uuid.UUID        `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	Name      string           `gorm:"type:varchar(50);uniqueIndex;not null"`
	Values    []AttributeValue `gorm:"foreignKey:AttributeTypeID;constraint:OnDelete:CASCADE"`
	CreatedAt time.Time        `gorm:"autoCreateTime"`
}

type AttributeValue struct {
	ID              uuid.UUID     `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	AttributeTypeID uuid.UUID     `gorm:"type:uuid;not null;uniqueIndex:idx_type_value"`
	Value           string        `gorm:"type:varchar(100);not null;uniqueIndex:idx_type_value"`
	MetaInfo        string        `gorm:"type:varchar(100)"` // e.g., "#FF0000" for Red
	AttributeType   AttributeType `gorm:"foreignKey:AttributeTypeID"`
	CreatedAt       time.Time     `gorm:"autoCreateTime"`
}

type Product struct {
	ID               uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	Name             string    `gorm:"type:varchar(150);not null;index"`
	BrandID          uuid.UUID `gorm:"type:uuid;not null;index"`
	CategoryID       uuid.UUID `gorm:"type:uuid;not null;index"`
	Description      string    `gorm:"type:text"`
	ShortDescription string    `gorm:"type:varchar(500)"`

	// CRITICAL: BasePrice is now int64 (Paise/Cents).
	// Numeric/Float is strictly banned for money in production.
	BasePrice int64  `gorm:"not null"`
	Currency  string `gorm:"type:char(3);default:'INR'"`

	Status         ProductStatus  `gorm:"type:varchar(20);default:'draft';index"`
	IsReturnable   bool           `gorm:"default:true"`
	IsCodAvailable bool           `gorm:"default:true"`
	CreatedBy      uuid.UUID      `gorm:"type:uuid;not null"`
	Details        datatypes.JSON `gorm:"type:jsonb;default:'{}'"`
	Slug           string         `gorm:"type:varchar(160);uniqueIndex"`

	CreatedAt time.Time      `gorm:"autoCreateTime"`
	UpdatedAt time.Time      `gorm:"autoUpdateTime"`
	DeletedAt gorm.DeletedAt `gorm:"index"` // Product Soft Delete

	Brand    Brand            `gorm:"foreignKey:BrandID;constraint:OnDelete:RESTRICT"`
	Category Category         `gorm:"foreignKey:CategoryID;constraint:OnDelete:RESTRICT"`
	Variants []ProductVariant `gorm:"foreignKey:ProductID;constraint:OnDelete:CASCADE"`
}

type ProductVariant struct {
	ID        uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	ProductID uuid.UUID `gorm:"type:uuid;not null;index"`

	Sku string `gorm:"type:varchar(100);uniqueIndex;not null"`

	// CRITICAL: Price is now int64 (Paise/Cents).
	Price           int64         `gorm:"not null"`
	DiscountPercent float64       `gorm:"type:numeric(5,2);default:0;check:discount_percent >= 0 AND discount_percent <= 100"`
	IsDefault       bool          `gorm:"default:false"`
	Stock           int           `gorm:"not null;default:0;check:stock >= 0"`
	Status          ProductStatus `gorm:"type:varchar(20);default:'active';index"`
	WeightGrams     int           `gorm:"default:0;check:weight_grams >= 0"`
	LengthCm        float64       `gorm:"default:0;check:length_cm >= 0"`
	BreadthCm       float64       `gorm:"default:0;check:breadth_cm >= 0"`
	HeightCm        float64       `gorm:"default:0;check:height_cm >= 0"`
	HSNCode         string        `gorm:"type:varchar(20)"`
	TaxRatePercent  float64       `gorm:"type:numeric(5,2);default:0;check:tax_rate_percent >= 0 AND tax_rate_percent <= 100"`
	Slug            string        `gorm:"type:varchar(120);uniqueIndex"`

	CreatedAt time.Time      `gorm:"autoCreateTime"`
	UpdatedAt time.Time      `gorm:"autoUpdateTime"`
	DeletedAt gorm.DeletedAt `gorm:"index"` // Variants MUST have soft deletes for Order history safety

	Product           Product            `gorm:"constraint:OnDelete:CASCADE;"`
	Images            []ProductImage     `gorm:"foreignKey:VariantID;constraint:OnDelete:CASCADE"`
	VariantAttributes []VariantAttribute `gorm:"foreignKey:VariantID;constraint:OnDelete:CASCADE"`
}

type ProductImage struct {
	ID        uuid.UUID      `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	VariantID uuid.UUID      `gorm:"type:uuid;not null;index"`
	ImageURL  string         `gorm:"type:text;not null"`
	PublicID  string         `gorm:"type:varchar(255);not null"`
	IsPrimary bool           `gorm:"default:false"`
	SortOrder int            `gorm:"default:0"`
	CreatedAt time.Time      `gorm:"autoCreateTime"`
	UpdatedAt time.Time      `gorm:"autoUpdateTime"`
	DeletedAt gorm.DeletedAt `gorm:"index"`
}

type VariantAttribute struct {
	ID uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	// Added a composite unique index so a single variant cannot have the same attribute twice
	VariantID        uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:idx_variant_attr"`
	AttributeValueID uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:idx_variant_attr"`

	Variant        ProductVariant `gorm:"constraint:OnDelete:CASCADE"`
	AttributeValue AttributeValue `gorm:"constraint:OnDelete:RESTRICT"`
}
