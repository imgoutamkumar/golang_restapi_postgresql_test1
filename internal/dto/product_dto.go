package dto

import (
	"math"
	"time"

	"github.com/google/uuid"
)

// PriceScale converts frontend Rupees <-> DB int64 Paise.
// Set to 1 if your existing DB rows store whole Rupees instead of Paise.
const PriceScale float64 = 100

func RupeesToMinorUnits(rupees float64) int64 {
	return int64(math.Round(rupees * PriceScale))
}

func MinorUnitsToRupees(minor int64) float64 {
	return math.Round((float64(minor)/PriceScale)*100) / 100
}

// ==========================================
// REQUEST DTOs
// ==========================================

// CreateProductRequest accepts multipart/form-data from NewProduct.tsx.
type CreateProductRequest struct {
	Name             string `form:"name" binding:"required,min=3,max=150"`
	BrandID          string `form:"brand_id" binding:"required,uuid"`
	CategoryID       string `form:"category_id" binding:"required,uuid"`
	ShortDescription string `form:"short_description" binding:"max=500"`
	Description      string `form:"description"`
	Currency         string `form:"currency"`
	Status           string `form:"status" binding:"omitempty,oneof=active published inactive draft archived"`
	IsReturnable     *bool  `form:"is_returnable"`
	IsCodAvailable   *bool  `form:"is_cod_available"`
	VariantsJSON     string `form:"variants" binding:"required"`
}

// CreateVariantInput matches the JSON array inside multipart field "variants".
type CreateVariantInput struct {
	SKU               string   `json:"sku"`
	Price             float64  `json:"price"`
	Stock             int      `json:"stock"`
	DiscountPercent   float64  `json:"discount_percent"`
	IsDefault         bool     `json:"is_default"`
	Status            string   `json:"status"`
	WeightGrams       int      `json:"weight_grams"`
	LengthCm          float64  `json:"length_cm"`
	BreadthCm         float64  `json:"breadth_cm"`
	HeightCm          float64  `json:"height_cm"`
	HSNCode           string   `json:"hsn_code"`
	TaxRatePercent    float64  `json:"tax_rate_percent"`
	PrimaryIndex      int      `json:"primary_index"`
	AttributeValueIDs []string `json:"attribute_value_ids"`
}

// UpdateProductRequest prevents mass-assignment of protected columns (ID, CreatedBy, DeletedAt).
type UpdateProductRequest struct {
	Name             *string `json:"name,omitempty" binding:"omitempty,min=3,max=150"`
	BrandID          *string `json:"brand_id,omitempty" binding:"omitempty,uuid"`
	CategoryID       *string `json:"category_id,omitempty" binding:"omitempty,uuid"`
	ShortDescription *string `json:"short_description,omitempty" binding:"omitempty,max=500"`
	Description      *string `json:"description,omitempty"`
	Currency         *string `json:"currency,omitempty" binding:"omitempty,len=3"`
	Status           *string `json:"status,omitempty" binding:"omitempty,oneof=active published inactive draft archived"`
	IsReturnable     *bool   `json:"is_returnable,omitempty"`
	IsCodAvailable   *bool   `json:"is_cod_available,omitempty"`
}

type UpdateProductStatusRequest struct {
	Status string `json:"status" binding:"required,oneof=active published inactive draft archived"`
}

type UpdateVariantRequest struct {
	SKU             *string  `json:"sku,omitempty"`
	Price           *float64 `json:"price,omitempty" binding:"omitempty,gt=0"`
	Stock           *int     `json:"stock,omitempty" binding:"omitempty,gte=0"`
	DiscountPercent *float64 `json:"discount_percent,omitempty" binding:"omitempty,gte=0,lte=95"`
	IsDefault       *bool    `json:"is_default,omitempty"`
	Status          *string  `json:"status,omitempty" binding:"omitempty,oneof=active inactive"`
	WeightGrams     *int     `json:"weight_grams,omitempty" binding:"omitempty,gte=0"`
	HSNCode         *string  `json:"hsn_code,omitempty"`
	TaxRatePercent  *float64 `json:"tax_rate_percent,omitempty" binding:"omitempty,gte=0,lte=100"`
}

type AdjustStockRequest struct {
	Delta    *int `json:"delta,omitempty"`     // e.g. +10 or -2
	NewStock *int `json:"new_stock,omitempty"` // or absolute override
}

type CreateBrandRequest struct {
	Name string `json:"name" binding:"required,min=2,max=100"`
}

type UpdateBrandRequest struct {
	Name string `json:"name" binding:"required,min=2,max=100"`
}

type CreateCategoryRequest struct {
	Name     string     `json:"name" binding:"required,min=2,max=100"`
	ParentID *uuid.UUID `json:"parent_id,omitempty"`
}

type UpdateCategoryRequest struct {
	Name     *string    `json:"name,omitempty" binding:"omitempty,min=2,max=100"`
	ParentID *uuid.UUID `json:"parent_id,omitempty"`
}

type CreateAttributeRequest struct {
	Name string `json:"name" binding:"required,min=2,max=50"`
}

type CreateAttributeValueRequest struct {
	Value    string `json:"value" binding:"required,min=1,max=100"`
	MetaInfo string `json:"meta_info,omitempty" binding:"max=100"`
}

type ReorderProductImagesRequest struct {
	ProductID string           `json:"product_id" binding:"required,uuid"`
	Images    []ImageSortOrder `json:"images" binding:"required,min=1,dive"`
}

type ImageSortOrder struct {
	ID        string `json:"id" binding:"required,uuid"`
	SortOrder int    `json:"sort_order" binding:"gte=0"`
	IsPrimary *bool  `json:"is_primary,omitempty"`
}

// ==========================================
// RESPONSE DTOs
// ==========================================

type ProductResponse struct {
	ID             string                              `json:"id"`
	Slug           string                              `json:"slug,omitempty"`
	Name           string                              `json:"name"`
	ShortDesc      string                              `json:"short_description,omitempty"`
	Description    string                              `json:"description,omitempty"`
	BasePrice      float64                             `json:"base_price,omitempty"`
	Currency       string                              `json:"currency"`
	Status         string                              `json:"status,omitempty"`
	IsReturnable   bool                                `json:"is_returnable"`
	IsCodAvailable bool                                `json:"is_cod_available"`
	Brand          BrandResponse                       `json:"brand"`
	Category       *CategoryResponse                   `json:"category,omitempty"`
	CreatedBy      string                              `json:"created_by,omitempty"`
	CreatedAt      time.Time                           `json:"created_at"`
	IsWishlisted   bool                                `json:"is_wishlisted"`
	TotalStock     int                                 `json:"total_stock,omitempty"`
	Variants       []ProductVariantResponse            `json:"variants,omitempty"`
	AttrGroupMap   map[string][]AttributeValueResponse `json:"attributes,omitempty"`
	AllAttribute   []map[string]AttributeValueResponse `json:"allAttributes,omitempty"`
}

type ProductVariantResponse struct {
	ID              string                 `json:"id"`
	SKU             string                 `json:"sku"`
	Slug            string                 `json:"slug,omitempty"`
	Price           float64                `json:"price"`
	OriginalPrice   float64                `json:"original_price,omitempty"`
	DiscountPercent float64                `json:"discount_percent"`
	FinalPrice      float64                `json:"final_price"`
	Stock           int                    `json:"stock"`
	IsDefault       bool                   `json:"is_default"`
	Status          string                 `json:"status,omitempty"`
	AttributeGroup  []AttributeGroup       `json:"attribute_groups,omitempty"`
	Images          []ProductImageResponse `json:"images,omitempty"`
}

type ProductImageResponse struct {
	ID        string `json:"id"`
	VariantID string `json:"variant_id,omitempty"`
	URL       string `json:"url"`
	IsPrimary bool   `json:"is_primary"`
	SortOrder int    `json:"sort_order"`
	PublicID  string `json:"public_id,omitempty"`
}

type LowStockVariantResponse struct {
	VariantID   string  `json:"variant_id"`
	ProductID   string  `json:"product_id"`
	ProductName string  `json:"product_name"`
	SKU         string  `json:"sku"`
	Stock       int     `json:"stock"`
	Price       float64 `json:"price"`
	ImageURL    string  `json:"image_url,omitempty"`
}

type BrandResponse struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type CategoryResponse struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	ParentID *string `json:"parent_id,omitempty"`
}

type AttributeTypeResponse struct {
	ID     string                   `json:"id"`
	Name   string                   `json:"name"`
	Values []AttributeValueResponse `json:"values,omitempty"`
}

type AttributeValueResponse struct {
	ID              string `json:"id"`
	AttributeTypeID string `json:"attribute_type_id,omitempty"`
	AttributeName   string `json:"attribute_name,omitempty"`
	Value           string `json:"value"`
	MetaInfo        string `json:"meta_info,omitempty"`
	VariantID       string `json:"variant_id,omitempty"`
}

type AttributeGroup struct {
	Name   string                   `json:"name"`
	Values []AttributeValueResponse `json:"values"`
}

type PriceRangeResponse struct {
	Min float64 `json:"min"`
	Max float64 `json:"max"`
}

type FiltersResponse struct {
	Brands     []BrandResponse         `json:"brands"`
	Categories []CategoryResponse      `json:"categories"`
	Attributes []AttributeTypeResponse `json:"attributes"`
	PriceRange PriceRangeResponse      `json:"price_range"`
}