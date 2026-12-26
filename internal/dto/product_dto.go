package dto

import (
	"mime/multipart"
	"time"

	"github.com/google/uuid"
)

// ==========================================
// REQUEST DTOs
// ==========================================

// CreateProductRequest represents the payload for creating a new product.
// Note: VariantsJSON is used to accept complex nested variants via multipart/form-data.
type CreateProductRequest struct {
	Name             string  `form:"name" validate:"required,min=3"`
	BrandID          string  `form:"brand_id" validate:"required,uuid"`
	CategoryID       string  `form:"category_id" validate:"required,uuid"`
	ShortDescription string  `form:"short_description"`
	Description      string  `form:"description"`
	Currency         string  `form:"currency"`
	Status           string  `form:"status" validate:"required,oneof=active inactive draft"`
	IsReturnable     *bool   `form:"is_returnable"`
	IsCodAvailable   *bool   `form:"is_cod_available"`
	VariantsJSON     string  `form:"variants" validate:"required"` // Parsed separately due to multipart limits
}

// CreateVariantRequest represents the payload for creating a specific product variant.
type CreateVariantRequest struct {
	SKU               string   `form:"sku" validate:"required"`
	Price             float64  `form:"price" validate:"required,gt=0"`
	Stock             int      `form:"stock" validate:"gte=0"`
	DiscountPercent   float64  `form:"discount_percent" validate:"gte=0,lte=100"`
	IsDefault         *bool    `form:"is_default"`
	Status            string   `form:"status" validate:"required,oneof=active inactive"`
	AttributeValueIDs []string `form:"attribute_value_ids" validate:"required,dive,uuid"`

	// Image Uploads
	ImageFiles   []*multipart.FileHeader `form:"images" validate:"required"`
	PrimaryIndex int                     `form:"primary_index" validate:"gte=0"` // Index of the primary image in ImageFiles
}

// CreateImageRequest represents internal data for saving image metadata.
type CreateImageRequest struct {
	ImageURL  string
	PublicID  string
	IsPrimary bool
	SortOrder int
}

// CreateBrandRequest payload to create a new brand.
type CreateBrandRequest struct {
	Name string `json:"name" validate:"required,min=2"`
}

// CreateCategoryRequest payload to create a new category.
type CreateCategoryRequest struct {
	Name     string     `json:"name" validate:"required,min=2"`
	ParentID *uuid.UUID `json:"parent_id,omitempty" validate:"omitempty,uuid"`
}

// CreateAttributeRequest payload to create a new attribute type.
type CreateAttributeRequest struct {
	Name string `json:"name" validate:"required,min=2"`
}

// CreateAttributeValueRequest payload to create an attribute value.
type CreateAttributeValueRequest struct {
	Value    string `json:"value" validate:"required,min=2"`
	MetaInfo string `json:"meta_info,omitempty"`
}

// ReorderProductImagesRequest payload to reorder images of a product.
type ReorderProductImagesRequest struct {
	ProductID string           `json:"product_id" validate:"required,uuid"`
	Images    []ImageSortOrder `json:"images" validate:"required,min=1,dive"`
}

// ImageSortOrder represents a single image's new sort order.
type ImageSortOrder struct {
	ID        string `json:"id" validate:"required,uuid"`
	SortOrder int    `json:"sort_order" validate:"gte=0"`
}

// ==========================================
// RESPONSE DTOs
// ==========================================

// ProductResponse represents the complete product details returned to the client.
type ProductResponse struct {
	ID           string                                `json:"id"`
	Name         string                                `json:"name"`
	ShortDesc    string                                `json:"short_description,omitempty"`
	BasePrice    float64                               `json:"base_price,omitempty"`
	Currency     string                                `json:"currency"`
	Brand        BrandResponse                         `json:"brand"`
	CreatedBy    string                                `json:"created_by,omitempty"`
	CreatedAt    time.Time                             `json:"created_at"`
	IsWishlisted bool                                  `json:"is_wishlisted"`
	Variants     []ProductVariantResponse              `json:"variants,omitempty"`
	AttrGroupMap map[string][]AttributeValueResponse   `json:"attributes,omitempty"`
	AllAttribute []map[string]AttributeValueResponse   `json:"allAttributes,omitempty"`
}

// ProductVariantResponse details a specific variant of a product.
type ProductVariantResponse struct {
	ID              string                 `json:"id"`
	SKU             string                 `json:"sku"`
	Price           float64                `json:"price"`
	OriginalPrice   float64                `json:"original_price,omitempty"`
	DiscountPercent float64                `json:"discount_percent"`
	FinalPrice      float64                `json:"final_price"`
	Stock           int                    `json:"stock"`
	Status          string                 `json:"status,omitempty"` 
	AttributeGroup  []AttributeGroup       `json:"attribute_groups,omitempty"`
	Images          []ProductImageResponse `json:"images,omitempty"`
}

// ProductImageResponse returns basic image data.
type ProductImageResponse struct {
	ID        string `json:"id"`
	URL       string `json:"url"`
	IsPrimary bool   `json:"is_primary"`
	PublicID  string `json:"public_id,omitempty"`
}

// BrandResponse represents a brand entity.
type BrandResponse struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// AttributeTypeResponse represents the type/category of an attribute (e.g., "Color").
type AttributeTypeResponse struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// AttributeValueResponse represents a specific value (e.g., "Red").
type AttributeValueResponse struct {
	ID        string `json:"id"`
	Value     string `json:"value"`
	MetaInfo  string `json:"meta_info,omitempty"`
	VariantID string `json:"variant_id,omitempty"`
}

// AttributeGroup groups attribute values by their type name.
type AttributeGroup struct {
	Name   string                   `json:"name"`
	Values []AttributeValueResponse `json:"values"`
}

// FiltersResponse aggregates available filters for the UI.
type FiltersResponse struct {
	Brands []BrandResponse `json:"brands"`
}