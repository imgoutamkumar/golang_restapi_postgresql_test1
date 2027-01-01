package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"math"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/dto"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/repository"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/services"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/utils"
)

const (
	cartCacheTTL           = 6 * time.Hour
	freeShippingThreshold  = 1499.0 // INR
	standardShippingFeeINR = 79.0   // INR
)

type CartHandler struct {
	cartRepo           repository.CartRepository
	productRepo        repository.ProductRepository
	orderRepo          repository.OrderRepository
	redisClient        *redis.Client
	allocator          *repository.InventoryAllocationService
	fulfillmentService *services.FulfillmentService
}

func NewCartHandler(
	cartRepo repository.CartRepository,
	productRepo repository.ProductRepository,
	orderRepo repository.OrderRepository,
	redisClient *redis.Client,
	allocator *repository.InventoryAllocationService,
	fulfillmentService *services.FulfillmentService,
) *CartHandler {
	return &CartHandler{
		cartRepo:           cartRepo,
		productRepo:        productRepo,
		orderRepo:          orderRepo,
		redisClient:        redisClient,
		allocator:          allocator,
		fulfillmentService: fulfillmentService,
	}
}

func cartCacheKey(userID uuid.UUID) string {
	return "cart:user:" + userID.String()
}

func invalidateUserCartCache(ctx context.Context, rdb *redis.Client, userID uuid.UUID) {
	if rdb == nil || userID == uuid.Nil {
		return
	}
	if err := rdb.Del(ctx, cartCacheKey(userID)).Err(); err != nil {
		log.Printf("[CART-CACHE] failed to invalidate key for user %s: %v", userID, err)
	}
}

// ==========================================
// USER CART HANDLERS
// ==========================================

func (h *CartHandler) GetAllCartItems(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	resp, err := h.loadUserCartResponse(c.Request.Context(), *userID)
	if err != nil {
		log.Printf("Error fetching cart for user %s: %v", userID, err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch cart", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Cart fetched successfully", resp)
}

func (h *CartHandler) AddOrUpdateCartItem(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	var req dto.AddCartItemRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.VariantID == uuid.Nil {
		utils.ResponseError(c, http.StatusBadRequest, "Valid variant_id and quantity (>=1) are required", nil)
		return
	}

	ctx := c.Request.Context()
	if _, err := h.cartRepo.AddOrUpdateCartItem(ctx, *userID, req.VariantID, req.Quantity); err != nil {
		switch {
		case errors.Is(err, repository.ErrVariantNotFound):
			utils.ResponseError(c, http.StatusNotFound, "Product variant does not exist", nil)
		case errors.Is(err, repository.ErrInsufficientStock):
			utils.ResponseError(c, http.StatusBadRequest, "Requested quantity exceeds available stock", nil)
		default:
			utils.ResponseError(c, http.StatusBadRequest, err.Error(), nil)
		}
		return
	}

	invalidateUserCartCache(ctx, h.redisClient, *userID)

	resp, err := h.loadUserCartResponse(ctx, *userID)
	if err != nil {
		utils.ResponseSuccess(c, http.StatusOK, "Cart updated successfully", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Cart updated successfully", resp)
}

func (h *CartHandler) UpdateCartItemQuantity(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	variantID, err := uuid.Parse(c.Param("variantId"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid variant ID", nil)
		return
	}

	var req dto.UpdateCartItemQtyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Valid quantity (0-20) is required", err.Error())
		return
	}

	ctx := c.Request.Context()
	cart, err := h.cartRepo.GetCartByUserID(ctx, *userID)
	if err != nil {
		if errors.Is(err, repository.ErrCartNotFound) {
			utils.ResponseError(c, http.StatusNotFound, "Cart not found", nil)
			return
		}
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to access cart", nil)
		return
	}

	if err := h.cartRepo.SetCartItemQuantity(ctx, cart.ID, variantID, req.Quantity); err != nil {
		switch {
		case errors.Is(err, repository.ErrCartItemNotFound):
			utils.ResponseError(c, http.StatusNotFound, "Item not in cart", nil)
		case errors.Is(err, repository.ErrInsufficientStock):
			utils.ResponseError(c, http.StatusBadRequest, "Requested quantity exceeds available stock", nil)
		default:
			utils.ResponseError(c, http.StatusInternalServerError, "Failed to update quantity", nil)
		}
		return
	}

	invalidateUserCartCache(ctx, h.redisClient, *userID)

	resp, _ := h.loadUserCartResponse(ctx, *userID)
	utils.ResponseSuccess(c, http.StatusOK, "Cart quantity updated", resp)
}

func (h *CartHandler) RemoveCartItemFromCart(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	variantID, err := uuid.Parse(c.Param("variantId"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid variant ID", nil)
		return
	}

	ctx := c.Request.Context()
	cart, err := h.cartRepo.GetCartByUserID(ctx, *userID)
	if err != nil {
		if errors.Is(err, repository.ErrCartNotFound) {
			utils.ResponseSuccess(c, http.StatusOK, "Cart item removed", nil)
			return
		}
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to access cart", nil)
		return
	}

	if err := h.cartRepo.RemoveCartItem(ctx, cart.ID, variantID); err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to remove item", nil)
		return
	}

	invalidateUserCartCache(ctx, h.redisClient, *userID)

	resp, _ := h.loadUserCartResponse(ctx, *userID)
	utils.ResponseSuccess(c, http.StatusOK, "Cart item removed successfully", resp)
}

func (h *CartHandler) ClearCart(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	ctx := c.Request.Context()
	if err := h.cartRepo.ClearCart(ctx, *userID); err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to clear cart", nil)
		return
	}

	invalidateUserCartCache(ctx, h.redisClient, *userID)
	utils.ResponseSuccess(c, http.StatusOK, "Cart cleared", emptyCartResponse(""))
}

func (h *CartHandler) ValidateCoupon(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	var req dto.ValidateCouponRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Valid coupon code and order_total are required", err.Error())
		return
	}

	coupon, discountPaise, err := h.orderRepo.ValidateCouponForUser(
		c.Request.Context(),
		*userID,
		req.Code,
		dto.RupeesToMinorUnits(req.OrderTotalINR),
	)
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, err.Error(), nil)
		return
	}

	discountINR := dto.MinorUnitsToRupees(discountPaise)
	finalPayable := math.Max(0, math.Round((req.OrderTotalINR-discountINR)*100)/100)

	utils.ResponseSuccess(c, http.StatusOK, "Coupon applied", dto.ValidateCouponResponse{
		Code:            coupon.Code,
		DiscountType:    string(coupon.DiscountType),
		DiscountApplied: discountINR,
		FinalPayable:    finalPayable,
	})
}

// ==========================================
// ADMIN CART HANDLERS
// ==========================================

func (h *CartHandler) GetCart(c *gin.Context) {
	targetUserID, err := uuid.Parse(c.Param("userId"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid user ID", nil)
		return
	}

	resp, err := h.loadUserCartResponse(c.Request.Context(), targetUserID)
	if err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch user cart", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "User cart fetched", resp)
}

func (h *CartHandler) DeleteCart(c *gin.Context) {
	targetUserID, err := uuid.Parse(c.Param("userId"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid user ID", nil)
		return
	}

	ctx := c.Request.Context()
	if err := h.cartRepo.DeleteCartByUserID(ctx, targetUserID); err != nil {
		if errors.Is(err, repository.ErrCartNotFound) {
			utils.ResponseError(c, http.StatusNotFound, "Cart not found for user", nil)
			return
		}
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to delete cart", nil)
		return
	}

	invalidateUserCartCache(ctx, h.redisClient, targetUserID)
	utils.ResponseSuccess(c, http.StatusOK, "User cart deleted", nil)
}

// ==========================================
// INTERNAL CART LOADER & TOTALS BUILDER
// ==========================================

func (h *CartHandler) loadUserCartResponse(ctx context.Context, userID uuid.UUID) (*dto.CartResponse, error) {
	if h.redisClient != nil {
		if raw, err := h.redisClient.Get(ctx, cartCacheKey(userID)).Bytes(); err == nil && len(raw) > 0 {
			var cached dto.CartResponse
			if err := json.Unmarshal(raw, &cached); err == nil {
				return &cached, nil
			}
		}
	}

	cart, err := h.cartRepo.GetCartByUserID(ctx, userID)
	if err != nil {
		if errors.Is(err, repository.ErrCartNotFound) {
			return emptyCartResponse(""), nil
		}
		return nil, err
	}

	items, err := h.cartRepo.GetCartItems(ctx, cart.ID)
	if err != nil {
		return nil, err
	}

	resp := buildCartResponse(cart.ID.String(), items)

	if h.redisClient != nil {
		if bytes, err := json.Marshal(resp); err == nil {
			_ = h.redisClient.Set(ctx, cartCacheKey(userID), bytes, cartCacheTTL).Err()
		}
	}
	return resp, nil
}

func emptyCartResponse(cartID string) *dto.CartResponse {
	return &dto.CartResponse{
		CartID: cartID,
		Items:  []dto.CartItemResponse{},
		Summary: dto.CartSummaryResponse{
			FreeShipAbove: freeShippingThreshold,
		},
	}
}

func buildCartResponse(cartID string, items []models.CartItem) *dto.CartResponse {
	respItems := make([]dto.CartItemResponse, 0, len(items))
	var summary dto.CartSummaryResponse
	summary.FreeShipAbove = freeShippingThreshold

	for _, ci := range items {
		v := ci.Variant
		if v.ID == uuid.Nil {
			continue
		}

		imgURL := ""
		if len(v.Images) > 0 {
			imgURL = v.Images[0].ImageURL
		}

		attrs := make(map[string]string, len(v.VariantAttributes))
		for _, va := range v.VariantAttributes {
			if va.AttributeValue.AttributeType.Name != "" {
				attrs[va.AttributeValue.AttributeType.Name] = va.AttributeValue.Value
			}
		}

		mrp := dto.MinorUnitsToRupees(v.Price)
		finalPrice := mrp
		if v.DiscountPercent > 0 {
			finalPrice = math.Round((mrp-(mrp*v.DiscountPercent/100.0))*100) / 100
		}
		lineTotal := math.Round(finalPrice*float64(ci.Quantity)*100) / 100
		inStock := v.Status == models.ProductActive && v.Stock >= ci.Quantity

		summary.TotalItems += ci.Quantity
		if inStock {
			summary.InStockItems += ci.Quantity
			summary.MRPTotal += mrp * float64(ci.Quantity)
			summary.SellingTotal += lineTotal
		}

		respItems = append(respItems, dto.CartItemResponse{
			ID:              ci.ID.String(),
			VariantID:       v.ID.String(),
			ProductID:       v.ProductID.String(),
			ProductName:     v.Product.Name,
			ProductSlug:     v.Product.Slug,
			BrandName:       v.Product.Brand.Name,
			SKU:             v.Sku,
			ImageURL:        imgURL,
			Attributes:      attrs,
			Price:           mrp,
			DiscountPercent: v.DiscountPercent,
			FinalPrice:      finalPrice,
			LineTotal:       lineTotal,
			Quantity:        ci.Quantity,
			AvailableStock:  v.Stock,
			InStock:         inStock,
			IsCodAvailable:  v.Product.IsCodAvailable,
			IsReturnable:    v.Product.IsReturnable,
		})
	}

	summary.MRPTotal = math.Round(summary.MRPTotal*100) / 100
	summary.SellingTotal = math.Round(summary.SellingTotal*100) / 100
	summary.ProductDiscount = math.Round((summary.MRPTotal-summary.SellingTotal)*100) / 100

	if summary.SellingTotal > 0 && summary.SellingTotal < freeShippingThreshold {
		summary.ShippingFee = standardShippingFeeINR
	}
	summary.PayableTotal = math.Round((summary.SellingTotal+summary.ShippingFee)*100) / 100

	return &dto.CartResponse{
		CartID:  cartID,
		Items:   respItems,
		Summary: summary,
	}
}
