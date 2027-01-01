package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/utils"
)

const (
	bannerCachePrefix = "banners:active:"
	bannerCacheTTL    = 15 * time.Minute
)

type BannerHandler struct {
	db          *gorm.DB
	redisClient *redis.Client
}

func NewBannerHandler(db *gorm.DB, redisClient *redis.Client) *BannerHandler {
	return &BannerHandler{
		db:          db,
		redisClient: redisClient,
	}
}

type CreateBannerRequest struct {
	Name      string     `json:"name" binding:"required,min=2,max=255"`
	Type      string     `json:"type" binding:"required,min=2,max=50"` // e.g. hero, mid_strip, promo
	IsActive  *bool      `json:"is_active"`
	StartDate *time.Time `json:"start_date"`
	EndDate   *time.Time `json:"end_date"`
}

type UpdateBannerRequest struct {
	Name      *string    `json:"name,omitempty" binding:"omitempty,min=2,max=255"`
	Type      *string    `json:"type,omitempty" binding:"omitempty,min=2,max=50"`
	IsActive  *bool      `json:"is_active,omitempty"`
	StartDate *time.Time `json:"start_date,omitempty"`
	EndDate   *time.Time `json:"end_date,omitempty"`
}

type ReorderBannerImagesRequest struct {
	Images []struct {
		ID        uuid.UUID `json:"id" binding:"required"`
		SortOrder int       `json:"sort_order" binding:"gte=0"`
	} `json:"images" binding:"required,min=1,dive"`
}

// ==========================================
// PUBLIC STOREFRONT BANNERS (REDIS CACHED)
// ==========================================

func (h *BannerHandler) GetActiveBanners(c *gin.Context) {
	bannerType := strings.ToLower(strings.TrimSpace(c.Query("type")))
	cacheKey := bannerCachePrefix + "all"
	if bannerType != "" {
		cacheKey = bannerCachePrefix + bannerType
	}

	ctx := c.Request.Context()
	if h.redisClient != nil {
		if raw, err := h.redisClient.Get(ctx, cacheKey).Bytes(); err == nil && len(raw) > 0 {
			var cached []models.Banner
			if err := json.Unmarshal(raw, &cached); err == nil {
				utils.ResponseSuccess(c, http.StatusOK, "Banners fetched", cached)
				return
			}
		}
	}

	now := time.Now()
	query := h.db.WithContext(ctx).
		Preload("Images", func(db *gorm.DB) *gorm.DB {
			return db.Where("is_active = ? AND deleted_at IS NULL", true).Order("sort_order ASC, created_at ASC")
		}).
		Where("is_active = ?", true).
		Where("(start_date IS NULL OR start_date <= ?)", now).
		Where("(end_date IS NULL OR end_date >= ?)", now)

	if bannerType != "" {
		query = query.Where("LOWER(type) = ?", bannerType)
	}

	var banners []models.Banner
	if err := query.Order("created_at DESC").Find(&banners).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch banners", nil)
		return
	}

	if h.redisClient != nil {
		if bytes, err := json.Marshal(banners); err == nil {
			_ = h.redisClient.Set(ctx, cacheKey, bytes, bannerCacheTTL).Err()
		}
	}

	utils.ResponseSuccess(c, http.StatusOK, "Banners fetched", banners)
}

// ==========================================
// ADMIN BANNER MANAGEMENT
// ==========================================

func (h *BannerHandler) AdminListBanners(c *gin.Context) {
	var banners []models.Banner
	query := h.db.WithContext(c.Request.Context()).
		Preload("Images", func(db *gorm.DB) *gorm.DB {
			return db.Where("deleted_at IS NULL").Order("sort_order ASC, created_at ASC")
		})

	if bType := strings.TrimSpace(c.Query("type")); bType != "" {
		query = query.Where("LOWER(type) = ?", strings.ToLower(bType))
	}

	if err := query.Order("created_at DESC").Find(&banners).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch banners", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Banners fetched", banners)
}

func (h *BannerHandler) CreateBanner(c *gin.Context) {
	adminID, err := getUserIDFromContext(c)
	if err != nil || adminID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	var req CreateBannerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid banner payload", err.Error())
		return
	}

	if req.StartDate != nil && req.EndDate != nil && req.EndDate.Before(*req.StartDate) {
		utils.ResponseError(c, http.StatusBadRequest, "end_date must be after start_date", nil)
		return
	}

	isActive := true
	if req.IsActive != nil {
		isActive = *req.IsActive
	}

	banner := models.Banner{
		Name:      strings.TrimSpace(req.Name),
		Type:      strings.ToLower(strings.TrimSpace(req.Type)),
		IsActive:  isActive,
		StartDate: req.StartDate,
		EndDate:   req.EndDate,
		CreatedBy: *adminID,
	}

	if err := h.db.WithContext(c.Request.Context()).Create(&banner).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to create banner", nil)
		return
	}

	h.invalidateBannerCache(c.Request.Context(), banner.Type)
	utils.ResponseSuccess(c, http.StatusCreated, "Banner created", banner)
}

// AddBannerImage accepts multipart/form-data (`image` file + optional `title`, `description`, `link_url`, `sort_order`).
func (h *BannerHandler) AddBannerImage(c *gin.Context) {
	adminID, err := getUserIDFromContext(c)
	if err != nil || adminID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	bannerID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid banner ID", nil)
		return
	}

	ctx := c.Request.Context()
	var banner models.Banner
	if err := h.db.WithContext(ctx).First(&banner, "id = ?", bannerID).Error; err != nil {
		utils.ResponseError(c, http.StatusNotFound, "Banner not found", nil)
		return
	}

	fileHeader, err := c.FormFile("image")
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Banner image file is required", nil)
		return
	}

	file, err := fileHeader.Open()
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Could not read image file", nil)
		return
	}
	defer file.Close()

	uploadRes, err := utils.UploadFileToCloudinaryWithContext(c.Request.Context(), fileHeader, "banners")
	if err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to upload banner image", err.Error())
		return
	}
	imageURL := uploadRes.ImageUrl
	publicID := uploadRes.Public_Id

	var maxSort int
	_ = h.db.WithContext(ctx).Model(&models.BannerImage{}).
		Select("COALESCE(MAX(sort_order), -1)").
		Where("banner_id = ?", bannerID).
		Scan(&maxSort).Error

	img := models.BannerImage{
		BannerID:    bannerID,
		ImageURL:    imageURL,
		PublicID:    publicID,
		LinkURL:     strings.TrimSpace(c.PostForm("link_url")),
		Title:       strings.TrimSpace(c.PostForm("title")),
		Description: strings.TrimSpace(c.PostForm("description")),
		IsActive:    true,
		SortOrder:   maxSort + 1,
		CreatedBy:   *adminID,
	}

	if err := h.db.WithContext(ctx).Create(&img).Error; err != nil {
		if publicID != "" {
			go func(pid string) {
				cleanupCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				if delErr := utils.DeleteFileFromCloudinaryWithContext(cleanupCtx, pid); delErr != nil {
					log.Printf("[BANNER ROLLBACK] failed to delete Cloudinary asset %s: %v", pid, delErr)
				}
			}(publicID)
		}
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to save banner image", nil)
		return
	}

	h.invalidateBannerCache(ctx, banner.Type)
	utils.ResponseSuccess(c, http.StatusCreated, "Banner image added", img)
}

func (h *BannerHandler) UpdateBanner(c *gin.Context) {
	bannerID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid banner ID", nil)
		return
	}

	var req UpdateBannerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid update payload", err.Error())
		return
	}

	ctx := c.Request.Context()
	var banner models.Banner
	if err := h.db.WithContext(ctx).First(&banner, "id = ?", bannerID).Error; err != nil {
		utils.ResponseError(c, http.StatusNotFound, "Banner not found", nil)
		return
	}

	updates := make(map[string]any)
	oldType := banner.Type
	if req.Name != nil {
		updates["name"] = strings.TrimSpace(*req.Name)
	}
	if req.Type != nil {
		updates["type"] = strings.ToLower(strings.TrimSpace(*req.Type))
	}
	if req.IsActive != nil {
		updates["is_active"] = *req.IsActive
	}
	if req.StartDate != nil {
		updates["start_date"] = req.StartDate
	}
	if req.EndDate != nil {
		updates["end_date"] = req.EndDate
	}

	if len(updates) > 0 {
		if err := h.db.WithContext(ctx).Model(&banner).Updates(updates).Error; err != nil {
			utils.ResponseError(c, http.StatusInternalServerError, "Failed to update banner", nil)
			return
		}
		h.invalidateBannerCache(ctx, oldType)
		if req.Type != nil {
			h.invalidateBannerCache(ctx, strings.ToLower(strings.TrimSpace(*req.Type)))
		}
	}

	utils.ResponseSuccess(c, http.StatusOK, "Banner updated", nil)
}

func (h *BannerHandler) ToggleBannerActive(c *gin.Context) {
	bannerID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid banner ID", nil)
		return
	}

	ctx := c.Request.Context()
	var banner models.Banner
	if err := h.db.WithContext(ctx).First(&banner, "id = ?", bannerID).Error; err != nil {
		utils.ResponseError(c, http.StatusNotFound, "Banner not found", nil)
		return
	}

	next := !banner.IsActive
	if err := h.db.WithContext(ctx).Model(&banner).Update("is_active", next).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to toggle banner", nil)
		return
	}

	h.invalidateBannerCache(ctx, banner.Type)
	utils.ResponseSuccess(c, http.StatusOK, "Banner status updated", gin.H{"is_active": next})
}

func (h *BannerHandler) ReorderBannerImages(c *gin.Context) {
	bannerID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid banner ID", nil)
		return
	}

	var req ReorderBannerImagesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid reorder payload", err.Error())
		return
	}

	ctx := c.Request.Context()
	var banner models.Banner
	if err := h.db.WithContext(ctx).Select("id, type").First(&banner, "id = ?", bannerID).Error; err != nil {
		utils.ResponseError(c, http.StatusNotFound, "Banner not found", nil)
		return
	}

	err = h.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, item := range req.Images {
			if err := tx.Model(&models.BannerImage{}).
				Where("id = ? AND banner_id = ?", item.ID, bannerID).
				Update("sort_order", item.SortOrder).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to reorder banner images", nil)
		return
	}

	h.invalidateBannerCache(ctx, banner.Type)
	utils.ResponseSuccess(c, http.StatusOK, "Banner images reordered", nil)
}

func (h *BannerHandler) DeleteBannerImage(c *gin.Context) {
	imageID, err := uuid.Parse(c.Param("imageId"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid image ID", nil)
		return
	}

	ctx := c.Request.Context()
	var img models.BannerImage
	if err := h.db.WithContext(ctx).Preload("Banner").First(&img, "id = ?", imageID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			utils.ResponseError(c, http.StatusNotFound, "Banner image not found", nil)
			return
		}
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to load banner image", nil)
		return
	}

	if err := h.db.WithContext(ctx).Delete(&img).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to delete banner image", nil)
		return
	}

	h.invalidateBannerCache(ctx, img.Banner.Type)
	if img.PublicID != "" {
		go func(pid string) {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			if delErr := utils.DeleteFileFromCloudinaryWithContext(cleanupCtx, pid); delErr != nil {
				log.Printf("[BANNER CLEANUP] failed to delete Cloudinary asset %s: %v", pid, delErr)
			}
		}(img.PublicID)
	}

	utils.ResponseSuccess(c, http.StatusOK, "Banner image deleted", nil)
}

func (h *BannerHandler) DeleteBanner(c *gin.Context) {
	bannerID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid banner ID", nil)
		return
	}

	ctx := c.Request.Context()
	var banner models.Banner
	if err := h.db.WithContext(ctx).Preload("Images").First(&banner, "id = ?", bannerID).Error; err != nil {
		utils.ResponseError(c, http.StatusNotFound, "Banner not found", nil)
		return
	}

	publicIDs := make([]string, 0, len(banner.Images))
	for _, img := range banner.Images {
		if img.PublicID != "" {
			publicIDs = append(publicIDs, img.PublicID)
		}
	}

	if err := h.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("banner_id = ?", bannerID).Delete(&models.BannerImage{}).Error; err != nil {
			return err
		}
		return tx.Delete(&banner).Error
	}); err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to delete banner", nil)
		return
	}

	h.invalidateBannerCache(ctx, banner.Type)
	if len(publicIDs) > 0 {
		go func(ids []string) {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			for _, pid := range ids {
				if pid == "" {
					continue
				}
				if err := utils.DeleteFileFromCloudinaryWithContext(cleanupCtx, pid); err != nil {
					log.Printf("[BANNER CLEANUP] failed to delete Cloudinary asset %s: %v", pid, err)
				}
			}
		}(publicIDs)
	}

	utils.ResponseSuccess(c, http.StatusOK, "Banner deleted", nil)
}

func (h *BannerHandler) invalidateBannerCache(ctx context.Context, bannerType string) {
	if h.redisClient == nil {
		return
	}
	keys := []string{bannerCachePrefix + "all"}
	if bannerType != "" {
		keys = append(keys, bannerCachePrefix+strings.ToLower(bannerType))
	}
	_ = h.redisClient.Del(ctx, keys...).Err()
}
