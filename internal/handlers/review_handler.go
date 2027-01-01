package handlers

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/utils"
)

type ReviewHandler struct {
	db *gorm.DB
}

func NewReviewHandler(db *gorm.DB) *ReviewHandler {
	return &ReviewHandler{db: db}
}

type SubmitReviewRequest struct {
	ProductID uuid.UUID `json:"product_id" binding:"required"`
	Rating    int       `json:"rating" binding:"required,min=1,max=5"`
	Title     string    `json:"title" binding:"max=150"`
	Comment   string    `json:"comment" binding:"required,min=5,max=2000"`
}

type ReviewSummary struct {
	AverageRating float64        `json:"average_rating"`
	TotalReviews  int64          `json:"total_reviews"`
	Breakdown     map[int]int64  `json:"breakdown"` // 5 -> count, 4 -> count...
}

type ReviewItemDTO struct {
	ID                 string    `json:"id"`
	ProductID          string    `json:"product_id"`
	ProductName        string    `json:"product_name,omitempty"`
	UserID             string    `json:"user_id"`
	UserName           string    `json:"user_name"`
	Rating             int       `json:"rating"`
	Title              string    `json:"title,omitempty"`
	Comment            string    `json:"comment"`
	IsVerifiedPurchase bool      `json:"is_verified_purchase"`
	CreatedAt          time.Time `json:"created_at"`
}

// ==========================================
// PUBLIC PRODUCT REVIEWS + STAR BREAKDOWN
// ==========================================

func (h *ReviewHandler) GetProductReviews(c *gin.Context) {
	productID, err := uuid.Parse(c.Param("productId"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid product ID", nil)
		return
	}

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	if page < 1 {
		page = 1
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "10"))
	if limit < 1 || limit > 50 {
		limit = 10
	}

	ctx := c.Request.Context()

	// 1. Aggregate star distribution in a single GROUP BY query
	type starRow struct {
		Rating int
		Count  int64
	}
	var rows []starRow
	_ = h.db.WithContext(ctx).
		Model(&models.ProductReview{}).
		Select("rating, COUNT(*) AS count").
		Where("product_id = ?", productID).
		Group("rating").
		Scan(&rows).Error

	breakdown := map[int]int64{1: 0, 2: 0, 3: 0, 4: 0, 5: 0}
	var totalReviews int64
	var weightedSum int64
	for _, r := range rows {
		breakdown[r.Rating] = r.Count
		totalReviews += r.Count
		weightedSum += int64(r.Rating) * r.Count
	}
	avgRating := 0.0
	if totalReviews > 0 {
		avgRating = math.Round((float64(weightedSum)/float64(totalReviews))*10) / 10
	}

	// 2. Fetch paginated reviews with author name
	query := h.db.WithContext(ctx).
		Table("product_reviews pr").
		Select("pr.id, pr.product_id, pr.user_id, COALESCE(u.fullname, 'Verified Shopper') AS user_name, pr.rating, pr.title, pr.comment, pr.is_verified_purchase, pr.created_at").
		Joins("LEFT JOIN users u ON u.id = pr.user_id").
		Where("pr.product_id = ? AND pr.deleted_at IS NULL", productID)

	if starFilter, err := strconv.Atoi(c.Query("rating")); err == nil && starFilter >= 1 && starFilter <= 5 {
		query = query.Where("pr.rating = ?", starFilter)
	}

	sortOrder := "pr.created_at DESC"
	switch strings.ToLower(c.Query("sort")) {
	case "highest":
		sortOrder = "pr.rating DESC, pr.created_at DESC"
	case "lowest":
		sortOrder = "pr.rating ASC, pr.created_at DESC"
	}

	var reviews []ReviewItemDTO
	if err := query.Order(sortOrder).Limit(limit).Offset((page - 1) * limit).Scan(&reviews).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch reviews", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Reviews fetched", gin.H{
		"summary": ReviewSummary{
			AverageRating: avgRating,
			TotalReviews:  totalReviews,
			Breakdown:     breakdown,
		},
		"reviews": reviews,
		"page":    page,
		"limit":   limit,
	})
}

// ==========================================
// USER REVIEW CRUD (VERIFIED PURCHASE CHECK)
// ==========================================

func (h *ReviewHandler) SubmitReview(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	var req SubmitReviewRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Valid product_id, rating (1-5), and comment are required", err.Error())
		return
	}

	ctx := c.Request.Context()

	// Ensure product exists
	var prodCount int64
	if err := h.db.WithContext(ctx).Model(&models.Product{}).Where("id = ?", req.ProductID).Count(&prodCount).Error; err != nil || prodCount == 0 {
		utils.ResponseError(c, http.StatusNotFound, "Product not found", nil)
		return
	}

	verified := h.hasDeliveredPurchase(ctx, *userID, req.ProductID)

	// Upsert: 1 review per (user_id, product_id)
	var existing models.ProductReview
	err = h.db.WithContext(ctx).
		Where("user_id = ? AND product_id = ?", *userID, req.ProductID).
		First(&existing).Error

	if err == nil {
		if err := h.db.WithContext(ctx).Model(&existing).Updates(map[string]any{
			"rating":               req.Rating,
			"title":                strings.TrimSpace(req.Title),
			"comment":              strings.TrimSpace(req.Comment),
			"is_verified_purchase": verified || existing.IsVerifiedPurchase,
		}).Error; err != nil {
			utils.ResponseError(c, http.StatusInternalServerError, "Failed to update review", nil)
			return
		}
		utils.ResponseSuccess(c, http.StatusOK, "Review updated", existing)
		return
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to submit review", nil)
		return
	}

	review := models.ProductReview{
		ProductID:          req.ProductID,
		UserID:             *userID,
		Rating:             req.Rating,
		Title:              strings.TrimSpace(req.Title),
		Comment:            strings.TrimSpace(req.Comment),
		IsVerifiedPurchase: verified,
	}
	if err := h.db.WithContext(ctx).Create(&review).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to create review", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusCreated, "Review submitted", review)
}

func (h *ReviewHandler) GetMyReviews(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	var reviews []ReviewItemDTO
	if err := h.db.WithContext(c.Request.Context()).
		Table("product_reviews pr").
		Select("pr.id, pr.product_id, p.name AS product_name, pr.user_id, pr.rating, pr.title, pr.comment, pr.is_verified_purchase, pr.created_at").
		Joins("JOIN products p ON p.id = pr.product_id").
		Where("pr.user_id = ? AND pr.deleted_at IS NULL", *userID).
		Order("pr.created_at DESC").
		Scan(&reviews).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch your reviews", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Reviews fetched", reviews)
}

func (h *ReviewHandler) DeleteReview(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	reviewID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid review ID", nil)
		return
	}

	ctx := c.Request.Context()
	var review models.ProductReview
	if err := h.db.WithContext(ctx).First(&review, "id = ?", reviewID).Error; err != nil {
		utils.ResponseError(c, http.StatusNotFound, "Review not found", nil)
		return
	}

	if !isAdminFromContext(c) && review.UserID != *userID {
		utils.ResponseError(c, http.StatusForbidden, "Not authorized to delete this review", nil)
		return
	}

	if err := h.db.WithContext(ctx).Delete(&review).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to delete review", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Review deleted", nil)
}

// AdminListReviews lets Admin review & moderate all customer feedback.
func (h *ReviewHandler) AdminListReviews(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	if page < 1 {
		page = 1
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if limit < 1 || limit > 100 {
		limit = 20
	}

	query := h.db.WithContext(c.Request.Context()).
		Table("product_reviews pr").
		Joins("LEFT JOIN users u ON u.id = pr.user_id").
		Joins("LEFT JOIN products p ON p.id = pr.product_id").
		Where("pr.deleted_at IS NULL")

	if star, err := strconv.Atoi(c.Query("rating")); err == nil && star >= 1 && star <= 5 {
		query = query.Where("pr.rating = ?", star)
	}

	var total int64
	_ = query.Count(&total).Error

	var reviews []ReviewItemDTO
	if err := query.
		Select("pr.id, pr.product_id, p.name AS product_name, pr.user_id, COALESCE(u.fullname, 'Customer') AS user_name, pr.rating, pr.title, pr.comment, pr.is_verified_purchase, pr.created_at").
		Order("pr.created_at DESC").
		Limit(limit).
		Offset((page - 1) * limit).
		Scan(&reviews).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch reviews", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Reviews fetched", gin.H{
		"reviews": reviews,
		"total":   total,
		"page":    page,
		"limit":   limit,
	})
}

func (h *ReviewHandler) hasDeliveredPurchase(ctx context.Context, userID, productID uuid.UUID) bool {
	var count int64
	_ = h.db.WithContext(ctx).
		Table("orders o").
		Joins("JOIN order_items oi ON oi.order_id = o.id").
		Joins("JOIN product_variants pv ON pv.id = oi.variant_id").
		Where("o.user_id = ? AND pv.product_id = ? AND o.status = ?", userID, productID, models.OrderDelivered).
		Limit(1).
		Count(&count).Error
	return count > 0
}