package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/repository"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/services"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/utils"
)

// CartHandler holds the dependencies for cart operations.
type CartHandler struct {
	cartRepo           repository.CartRepository
	productRepo        repository.ProductRepository
	orderRepo          repository.OrderRepository
	redisClient        *redis.Client
	allocator          *repository.InventoryAllocationService
	fulfillmentService *services.FulfillmentService
}

// NewCartHandler initializes a new CartHandler.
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

type AddCartItemRequest struct {
	ProductID uuid.UUID `json:"product_id" binding:"required"`
	VariantID uuid.UUID `json:"variant_id" binding:"required"`
	Quantity  int       `json:"quantity" binding:"required,min=1"`
}

// ==========================================
// Cart Handlers
// ==========================================

func (h *CartHandler) CreateCart(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	ctx := c.Request.Context()
	cart, err := h.cartRepo.GetCartByUserID(ctx, *userID)

	// Cart already exists
	if err == nil && cart != nil {
		utils.ResponseSuccess(c, http.StatusOK, "Cart already exists", cart)
		return
	}

	// Real DB error (not 'record not found')
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		log.Printf("Error fetching cart for user %s: %v", userID, err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch cart", nil)
		return
	}

	// Create cart
	if err := h.cartRepo.CreateCart(ctx, *userID); err != nil {
		log.Printf("Error creating cart for user %s: %v", userID, err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to create cart", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusCreated, "Cart created successfully", nil)
}

func (h *CartHandler) AddOrUpdateCartItem(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	var req AddCartItemRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid request body", err.Error())
		return
	}

	ctx := c.Request.Context()

	// 1. Get or Create Cart
	cart, err := h.cartRepo.GetCartByUserID(ctx, *userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if createErr := h.cartRepo.CreateCart(ctx, *userID); createErr != nil {
				log.Printf("Error creating cart for user %s: %v", userID, createErr)
				utils.ResponseError(c, http.StatusInternalServerError, "Failed to create cart", nil)
				return
			}
			// Fetch the newly created cart
			cart, err = h.cartRepo.GetCartByUserID(ctx, *userID)
			if err != nil {
				utils.ResponseError(c, http.StatusInternalServerError, "Failed to retrieve newly created cart", nil)
				return
			}
		} else {
			log.Printf("Error fetching cart: %v", err)
			utils.ResponseError(c, http.StatusInternalServerError, "Internal server error", nil)
			return
		}
	}

	// 2. Validate Variant & Stock
	productVariant, err := h.productRepo.GetVariantByVariantID(ctx, req.VariantID)
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Product variant does not exist", nil)
		return
	}

	// 3. Upsert Cart Item
	cartItem, err := h.cartRepo.GetCartItem(ctx, cart.ID, req.VariantID)
	currentQtyInCart := 0

	if err == nil {
		// Item exists -> Update quantity
		currentQtyInCart = cartItem.Quantity
		newQty := currentQtyInCart + req.Quantity

		if int(productVariant.Stock) < newQty {
			utils.ResponseError(c, http.StatusBadRequest, "Product out of stock", nil)
			return
		}

		cartItem.Quantity = newQty
		if err := h.cartRepo.UpdateCartItem(ctx, cartItem); err != nil {
			log.Printf("Error updating cart item: %v", err)
			utils.ResponseError(c, http.StatusInternalServerError, "Failed to update cart item", nil)
			return
		}

	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		// Item does not exist -> Create new
		if int(productVariant.Stock) < req.Quantity {
			utils.ResponseError(c, http.StatusBadRequest, "Product out of stock", nil)
			return
		}

		newItem := &models.CartItem{
			CartID:    cart.ID,
			VariantID: req.VariantID,
			Quantity:  req.Quantity,
		}
		if err := h.cartRepo.CreateCartItem(ctx, newItem); err != nil {
			log.Printf("Error creating cart item: %v", err)
			utils.ResponseError(c, http.StatusInternalServerError, "Failed to add cart item", nil)
			return
		}
	} else {
		log.Printf("Error fetching cart item: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to process cart item", nil)
		return
	}

	// 4. Invalidate Cache
	cacheKey := fmt.Sprintf("cart:items:%s", cart.ID.String())
	if err := h.redisClient.Del(ctx, cacheKey).Err(); err != nil {
		log.Printf("Warning: Failed to clear cart cache for key %s: %v", cacheKey, err)
	}

	utils.ResponseSuccess(c, http.StatusOK, "Cart updated successfully", nil)
}

func (h *CartHandler) GetAllCartItems(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	ctx := c.Request.Context()
	cart, err := h.cartRepo.GetCartByUserID(ctx, *userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			utils.ResponseError(c, http.StatusNotFound, "Cart does not exist", nil)
			return
		}
		log.Printf("Error fetching cart: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch cart", nil)
		return
	}

	cacheKey := fmt.Sprintf("cart:items:%s", cart.ID.String())
	cachedData, err := h.redisClient.Get(ctx, cacheKey).Result()

	// Cache Miss
	if err == redis.Nil {
		cartItems, err := h.cartRepo.GetCartItems(ctx, cart.ID)
		if err != nil {
			log.Printf("Error fetching cart items from DB: %v", err)
			utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch cart items", nil)
			return
		}

		jsonData, _ := json.Marshal(cartItems)
		if err := h.redisClient.Set(ctx, cacheKey, jsonData, 24*time.Hour).Err(); err != nil {
			log.Printf("Warning: Failed to set cache for key %s: %v", cacheKey, err)
		}

		utils.ResponseSuccess(c, http.StatusOK, "Data fetched successfully from DB", cartItems)
		return
	} else if err != nil {
		// Redis Error (Fallback to DB)
		log.Printf("Redis Error: %v. Falling back to DB.", err)
		cartItems, err := h.cartRepo.GetCartItems(ctx, cart.ID)
		if err != nil {
			utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch cart items", nil)
			return
		}
		utils.ResponseSuccess(c, http.StatusOK, "Data fetched from DB (Redis unavailable)", cartItems)
		return
	}

	// Cache Hit
	var cartItems []models.CartItem
	if err := json.Unmarshal([]byte(cachedData), &cartItems); err != nil {
		log.Printf("Error unmarshalling cached cart items: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to parse cache", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Data fetched from Redis", cartItems)
}

func (h *CartHandler) RemoveCartItemFromCart(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	variantIDStr := c.Param("variant_id") // Adjusted to expect variant_id to match eCommerce standards
	variantID, err := uuid.Parse(variantIDStr)
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid variant ID", err.Error())
		return
	}

	ctx := c.Request.Context()
	cart, err := h.cartRepo.GetCartByUserID(ctx, *userID)
	if err != nil {
		utils.ResponseError(c, http.StatusNotFound, "Cart not found", err.Error())
		return
	}

	if err := h.cartRepo.RemoveCartItem(ctx, cart.ID, variantID); err != nil {
		log.Printf("Error removing item %s from cart %s: %v", variantID, cart.ID, err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to remove cart item", nil)
		return
	}

	// Correctly invalidate the cart items cache
	cacheKey := fmt.Sprintf("cart:items:%s", cart.ID.String())
	if err := h.redisClient.Del(ctx, cacheKey).Err(); err != nil {
		log.Printf("Warning: Failed to clear cart cache for key %s: %v", cacheKey, err)
	}

	utils.ResponseSuccess(c, http.StatusOK, "Cart item removed successfully", nil)
}

// ==========================================
// Placeholders
// ==========================================

func (h *CartHandler) GetCart(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusNotImplemented, gin.H{"message": "Not implemented yet"})
}

func (h *CartHandler) DeleteCart(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusNotImplemented, gin.H{"message": "Not implemented yet"})
}

// func (h *CartHandler) Checkout(c *gin.Context) {
// 	c.AbortWithStatusJSON(http.StatusNotImplemented, gin.H{"message": "Not implemented yet"})
// }

// func (h *CartHandler) VerifyPayment(c *gin.Context) {
// 	c.AbortWithStatusJSON(http.StatusNotImplemented, gin.H{"message": "Not implemented yet"})
// }
