package handlers

import (
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/dto"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/repository"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/services"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/utils"
)

type WishlistHandler struct {
	wishlistRepo    repository.WishlistRepository
	wishlistService services.WishlistService
	cartRepo        repository.CartRepository
	redisClient     *redis.Client
}

func NewWishlistHandler(
	wishlistRepo repository.WishlistRepository,
	wishlistService services.WishlistService,
	cartRepo repository.CartRepository,
	redisClient *redis.Client,
) *WishlistHandler {
	return &WishlistHandler{
		wishlistRepo:    wishlistRepo,
		wishlistService: wishlistService,
		cartRepo:        cartRepo,
		redisClient:     redisClient,
	}
}

func (h *WishlistHandler) GetWishlist(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	res, err := h.wishlistService.GetUserWishlist(c.Request.Context(), *userID)
	if err != nil {
		log.Printf("Error fetching wishlist for user %s: %v", userID, err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch wishlist", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Wishlist fetched successfully", res)
}

func (h *WishlistHandler) ToggleWishlistItem(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	var req dto.AddToWishlistRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.VariantID == uuid.Nil {
		utils.ResponseError(c, http.StatusBadRequest, "Valid variant_id is required", nil)
		return
	}

	added, err := h.wishlistService.ToggleItem(c.Request.Context(), *userID, req.VariantID)
	if err != nil {
		if errors.Is(err, repository.ErrVariantNotFound) {
			utils.ResponseError(c, http.StatusNotFound, "Product variant not found", nil)
			return
		}
		log.Printf("Error toggling wishlist item: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to update wishlist", nil)
		return
	}

	msg := "Removed from wishlist"
	if added {
		msg = "Added to wishlist"
	}
	utils.ResponseSuccess(c, http.StatusOK, msg, gin.H{"wishlisted": added})
}

func (h *WishlistHandler) AddItemToWishlist(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	var req dto.AddToWishlistRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.VariantID == uuid.Nil {
		utils.ResponseError(c, http.StatusBadRequest, "Valid variant_id is required", nil)
		return
	}

	ctx := c.Request.Context()
	wishlist, err := h.wishlistRepo.GetOrCreateDefaultWishlist(ctx, *userID)
	if err != nil {
		log.Printf("Error getting wishlist for user %s: %v", userID, err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to access wishlist", nil)
		return
	}

	if err := h.wishlistRepo.AddNewWishlistItem(ctx, &models.WishlistItem{
		WishlistID: wishlist.ID,
		VariantID:  req.VariantID,
	}); err != nil {
		log.Printf("Error adding wishlist item: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to add item to wishlist", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Wishlist item added", nil)
}

func (h *WishlistHandler) RemoveItemFromWishlist(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	// Support both DELETE /wishlist/:variantId and DELETE /wishlist with JSON body
	var variantID uuid.UUID
	if paramID := c.Param("variantId"); paramID != "" {
		parsed, err := uuid.Parse(paramID)
		if err != nil {
			utils.ResponseError(c, http.StatusBadRequest, "Invalid variant ID", nil)
			return
		}
		variantID = parsed
	} else {
		var req dto.RemoveFromWishlistRequest
		if err := c.ShouldBindJSON(&req); err != nil || req.VariantID == uuid.Nil {
			utils.ResponseError(c, http.StatusBadRequest, "Valid variant_id is required", nil)
			return
		}
		variantID = req.VariantID
	}

	ctx := c.Request.Context()
	wishlist, err := h.wishlistRepo.GetWishlistByUserID(ctx, *userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			utils.ResponseSuccess(c, http.StatusOK, "Wishlist item removed", nil)
			return
		}
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to access wishlist", nil)
		return
	}

	if err := h.wishlistRepo.RemoveWishlistItem(ctx, wishlist.ID, variantID); err != nil {
		log.Printf("Error removing wishlist item: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to remove item from wishlist", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Wishlist item removed", nil)
}

// MoveWishlistItemToCart moves a saved variant directly into the shopping bag and invalidates the cart cache.
func (h *WishlistHandler) MoveWishlistItemToCart(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	var req dto.MoveWishlistToCartRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.VariantID == uuid.Nil {
		utils.ResponseError(c, http.StatusBadRequest, "Valid variant_id is required", nil)
		return
	}
	qty := req.Quantity
	if qty <= 0 {
		qty = 1
	}

	ctx := c.Request.Context()
	if _, err := h.cartRepo.AddOrUpdateCartItem(ctx, *userID, req.VariantID, qty); err != nil {
		switch {
		case errors.Is(err, repository.ErrVariantNotFound):
			utils.ResponseError(c, http.StatusNotFound, "Product variant no longer exists", nil)
		case errors.Is(err, repository.ErrInsufficientStock):
			utils.ResponseError(c, http.StatusBadRequest, "Item is currently out of stock", nil)
		default:
			utils.ResponseError(c, http.StatusBadRequest, err.Error(), nil)
		}
		return
	}

	if wishlist, err := h.wishlistRepo.GetWishlistByUserID(ctx, *userID); err == nil {
		_ = h.wishlistRepo.RemoveWishlistItem(ctx, wishlist.ID, req.VariantID)
	}

	invalidateUserCartCache(ctx, h.redisClient, *userID)
	utils.ResponseSuccess(c, http.StatusOK, "Moved to shopping bag", nil)
}
