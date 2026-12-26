package handlers

import (
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/dto"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/repository"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/services"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/utils"
)

// WishlistHandler holds the dependencies for wishlist HTTP handlers.
type WishlistHandler struct {
	wishlistRepo repository.WishlistRepository
	wishlistService services.WishlistService
}

// NewWishlistHandler creates a new instance of WishlistHandler.
func NewWishlistHandler(wishlistRepo repository.WishlistRepository, wishlistService services.WishlistService) *WishlistHandler {
	return &WishlistHandler{
		wishlistRepo:    wishlistRepo,
		wishlistService: wishlistService,
	}
}

// AddItemToWishlist handles adding a variant item to a user's default wishlist.
func (h *WishlistHandler) AddItemToWishlist(c *gin.Context) {
	var req dto.AddToWishlistRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid Request", err.Error())
		return
	}

	val, ok := c.Get("userId")
	if !ok {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	userID, err := uuid.Parse(val.(string))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid User ID format", err.Error())
		return
	}

	ctx := c.Request.Context()

	// 1. Fetch or auto-create default wishlist
	wishlist, err := h.wishlistRepo.GetDefaultWishlistByUserID(ctx, userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			wishlist, err = h.wishlistRepo.CreateWishlist(ctx, &models.Wishlist{
				UserID: userID,
				Name:   "My Wishlist",
			})
			if err != nil {
				log.Printf("Error creating wishlist for user %s: %v", userID, err)
				utils.ResponseError(c, http.StatusInternalServerError, "Failed to create wishlist", err.Error())
				return
			}
		} else {
			log.Printf("Error fetching wishlist for user %s: %v", userID, err)
			utils.ResponseError(c, http.StatusInternalServerError, "Internal server error", nil)
			return
		}
	}

	// 2. Check if item already exists using the service layer
	isExist, err := h.wishlistService.IsItemExists(ctx, wishlist.ID, req.VariantID)
	if err != nil {
		log.Printf("Error checking wishlist item existence: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to check wishlist", err.Error())
		return
	}
	if isExist {
		utils.ResponseError(c, http.StatusConflict, "Item already exists in wishlist", nil)
		return
	}

	// 3. Add new wishlist item
	wishlistItem := models.WishlistItem{
		WishlistID: wishlist.ID,
		VariantID:  req.VariantID,
	}

	if err := h.wishlistRepo.AddNewWishlistItem(ctx, &wishlistItem); err != nil {
		// Handle database race condition on unique constraints gracefully
		if strings.Contains(err.Error(), "duplicate") || strings.Contains(err.Error(), "violates unique constraint") {
			utils.ResponseError(c, http.StatusConflict, "Item already exists in wishlist", nil)
			return
		}
		log.Printf("Error adding wishlist item: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to add item to wishlist", err.Error())
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Wishlist Item Added", nil)
}

// RemoveItemFromWishlist handles removing an item from the user's wishlist.
func (h *WishlistHandler) RemoveItemFromWishlist(c *gin.Context) {
	var req dto.RemoveFromWishlistRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid Request", err.Error())
		return
	}

	val, ok := c.Get("userId")
	if !ok {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	userID, err := uuid.Parse(val.(string))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid User ID format", err.Error())
		return
	}

	ctx := c.Request.Context()

	wishlist, err := h.wishlistRepo.GetWishlistByUserID(ctx, userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			utils.ResponseError(c, http.StatusNotFound, "Wishlist not found", nil)
			return
		}
		log.Printf("Error fetching wishlist for user %s: %v", userID, err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to get wishlist", err.Error())
		return
	}

	if err := h.wishlistRepo.RemoveWishlistItem(ctx, wishlist.ID, req.VariantID); err != nil {
		log.Printf("Error removing wishlist item: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to remove item from wishlist", err.Error())
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Wishlist Item Removed", nil)
}