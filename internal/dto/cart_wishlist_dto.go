package dto

import (
	"time"

	"github.com/google/uuid"
)

// ==========================================
// CART REQUEST & RESPONSE DTOs
// ==========================================

type AddCartItemRequest struct {
	VariantID uuid.UUID `json:"variant_id" binding:"required"`
	Quantity  int       `json:"quantity" binding:"required,min=1,max=20"`
}

type UpdateCartItemQtyRequest struct {
	Quantity int `json:"quantity" binding:"min=0,max=20"` // 0 removes the item
}

type CartItemResponse struct {
	ID              string            `json:"id"`
	VariantID       string            `json:"variant_id"`
	ProductID       string            `json:"product_id"`
	ProductName     string            `json:"product_name"`
	ProductSlug     string            `json:"product_slug,omitempty"`
	BrandName       string            `json:"brand_name"`
	SKU             string            `json:"sku"`
	ImageURL        string            `json:"image_url"`
	Attributes      map[string]string `json:"attributes,omitempty"`
	Price           float64           `json:"price"`            // MRP per unit (INR)
	DiscountPercent float64           `json:"discount_percent"`
	FinalPrice      float64           `json:"final_price"`      // Selling price per unit (INR)
	LineTotal       float64           `json:"line_total"`       // FinalPrice * Quantity
	Quantity        int               `json:"quantity"`
	AvailableStock  int               `json:"available_stock"`
	InStock         bool              `json:"in_stock"`
	IsCodAvailable  bool              `json:"is_cod_available"`
	IsReturnable    bool              `json:"is_returnable"`
}

type CartSummaryResponse struct {
	TotalItems      int     `json:"total_items"`
	InStockItems    int     `json:"in_stock_items"`
	MRPTotal        float64 `json:"mrp_total"`
	ProductDiscount float64 `json:"product_discount"`
	SellingTotal    float64 `json:"selling_total"`
	ShippingFee     float64 `json:"shipping_fee"`
	FreeShipAbove   float64 `json:"free_ship_above"`
	PayableTotal    float64 `json:"payable_total"`
}

type CartResponse struct {
	CartID  string              `json:"cart_id,omitempty"`
	Items   []CartItemResponse  `json:"items"`
	Summary CartSummaryResponse `json:"summary"`
}

// ==========================================
// WISHLIST REQUEST & RESPONSE DTOs
// ==========================================

type AddToWishlistRequest struct {
	VariantID uuid.UUID `json:"variant_id" binding:"required"`
}

type RemoveFromWishlistRequest struct {
	VariantID uuid.UUID `json:"variant_id" binding:"required"`
}

type MoveWishlistToCartRequest struct {
	VariantID uuid.UUID `json:"variant_id" binding:"required"`
	Quantity  int       `json:"quantity" binding:"omitempty,min=1,max=10"`
}

type WishlistItemResponse struct {
	ID              string            `json:"id"`
	VariantID       string            `json:"variant_id"`
	ProductID       string            `json:"product_id"`
	ProductName     string            `json:"product_name"`
	BrandName       string            `json:"brand_name"`
	SKU             string            `json:"sku"`
	ImageURL        string            `json:"image_url"`
	Attributes      map[string]string `json:"attributes,omitempty"`
	Price           float64           `json:"price"`
	DiscountPercent float64           `json:"discount_percent"`
	FinalPrice      float64           `json:"final_price"`
	Stock           int               `json:"stock"`
	InStock         bool              `json:"in_stock"`
	AddedAt         time.Time         `json:"added_at"`
}

type WishlistResponse struct {
	WishlistID string                 `json:"wishlist_id,omitempty"`
	Name       string                 `json:"name"`
	Total      int                    `json:"total"`
	Items      []WishlistItemResponse `json:"items"`
}

// ==========================================
// COUPON PREVIEW DTO
// ==========================================

type ValidateCouponRequest struct {
	Code            string  `json:"code" binding:"required,min=2,max=50"`
	OrderTotalINR   float64 `json:"order_total" binding:"required,gt=0"`
}

type ValidateCouponResponse struct {
	Code            string  `json:"code"`
	DiscountType    string  `json:"discount_type"`
	DiscountApplied float64 `json:"discount_applied"` // INR
	FinalPayable    float64 `json:"final_payable"`    // INR
}