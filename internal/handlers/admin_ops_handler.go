package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/dto"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/services"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/utils"
)

type AdminOpsHandler struct {
	db              *gorm.DB
	platformService *services.PlatformService
}

func NewAdminOpsHandler(db *gorm.DB, platformService *services.PlatformService) *AdminOpsHandler {
	return &AdminOpsHandler{
		db:              db,
		platformService: platformService,
	}
}

// ==========================================
// 1. COUPONS CRUD (ADMIN) + ACTIVE COUPONS (USER)
// ==========================================

type CreateCouponRequest struct {
	Code            string                    `json:"code" binding:"required,min=3,max=50"`
	DiscountType    models.CouponDiscountType `json:"discount_type" binding:"required,oneof=percent flat"`
	DiscountPercent float64                   `json:"discount_percent" binding:"gte=0,lte=90"`
	DiscountAmount  float64                   `json:"discount_amount_inr" binding:"gte=0"`
	MinOrderValue   float64                   `json:"min_order_inr" binding:"gte=0"`
	MaxDiscount     *float64                  `json:"max_discount_inr"`
	UsageLimit      *int                      `json:"usage_limit"`
	PerUserLimit    int                       `json:"per_user_limit"`
	StartsAt        *time.Time                `json:"starts_at"`
	ExpiresAt       *time.Time                `json:"expires_at"`
}

func (h *AdminOpsHandler) ListActiveCoupons(c *gin.Context) {
	now := time.Now()
	var coupons []models.Coupon
	if err := h.db.WithContext(c.Request.Context()).
		Where("is_active = ? AND (starts_at IS NULL OR starts_at <= ?) AND (expires_at IS NULL OR expires_at >= ?)", true, now, now).
		Order("created_at DESC").
		Find(&coupons).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch coupons", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Active coupons fetched", coupons)
}

func (h *AdminOpsHandler) AdminListCoupons(c *gin.Context) {
	var coupons []models.Coupon
	if err := h.db.WithContext(c.Request.Context()).Order("created_at DESC").Find(&coupons).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch coupons", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Coupons fetched", coupons)
}

func (h *AdminOpsHandler) AdminCreateCoupon(c *gin.Context) {
	adminID, _ := getUserIDFromContext(c)
	var req CreateCouponRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid coupon payload", err.Error())
		return
	}
	perUser := req.PerUserLimit
	if perUser <= 0 {
		perUser = 1
	}

	var maxDiscPaise *int64
	if req.MaxDiscount != nil && *req.MaxDiscount > 0 {
		v := dto.RupeesToMinorUnits(*req.MaxDiscount)
		maxDiscPaise = &v
	}

	coupon := models.Coupon{
		Code:            strings.ToUpper(strings.TrimSpace(req.Code)),
		DiscountType:    req.DiscountType,
		DiscountPercent: req.DiscountPercent,
		DiscountAmount:  dto.RupeesToMinorUnits(req.DiscountAmount),
		MinOrderValue:   dto.RupeesToMinorUnits(req.MinOrderValue),
		MaxDiscount:     maxDiscPaise,
		UsageLimit:      req.UsageLimit,
		PerUserLimit:    perUser,
		IsActive:        true,
		StartsAt:        req.StartsAt,
		ExpiresAt:       req.ExpiresAt,
	}

	if err := h.db.WithContext(c.Request.Context()).Create(&coupon).Error; err != nil {
		if msg, ok := utils.ParsePostgresError(err); ok {
			utils.ResponseError(c, http.StatusConflict, msg, nil)
			return
		}
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to create coupon", nil)
		return
	}

	h.platformService.RecordAuditLog(c.Request.Context(), adminID, "admin", "coupon.created", "coupon", &coupon.ID, nil, coupon, c.ClientIP(), c.Request.UserAgent())
	utils.ResponseSuccess(c, http.StatusCreated, "Coupon created", coupon)
}

func (h *AdminOpsHandler) AdminToggleCoupon(c *gin.Context) {
	adminID, _ := getUserIDFromContext(c)
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid coupon ID", nil)
		return
	}

	var coupon models.Coupon
	if err := h.db.WithContext(c.Request.Context()).First(&coupon, "id = ?", id).Error; err != nil {
		utils.ResponseError(c, http.StatusNotFound, "Coupon not found", nil)
		return
	}

	next := !coupon.IsActive
	if err := h.db.WithContext(c.Request.Context()).Model(&coupon).Update("is_active", next).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to update coupon", nil)
		return
	}
	h.platformService.RecordAuditLog(c.Request.Context(), adminID, "admin", "coupon.toggled", "coupon", &id, map[string]bool{"is_active": coupon.IsActive}, map[string]bool{"is_active": next}, c.ClientIP(), c.Request.UserAgent())
	utils.ResponseSuccess(c, http.StatusOK, "Coupon status updated", gin.H{"is_active": next})
}

func (h *AdminOpsHandler) AdminDeleteCoupon(c *gin.Context) {
	adminID, _ := getUserIDFromContext(c)
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid coupon ID", nil)
		return
	}

	res := h.db.WithContext(c.Request.Context()).Delete(&models.Coupon{}, "id = ?", id)
	if res.Error != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to delete coupon", nil)
		return
	}
	if res.RowsAffected == 0 {
		utils.ResponseError(c, http.StatusNotFound, "Coupon not found", nil)
		return
	}
	h.platformService.RecordAuditLog(c.Request.Context(), adminID, "admin", "coupon.deleted", "coupon", &id, nil, nil, c.ClientIP(), c.Request.UserAgent())
	utils.ResponseSuccess(c, http.StatusOK, "Coupon deleted", nil)
}

// ==========================================
// 2. WAREHOUSE HUBS & INTER-WAREHOUSE STOCK TRANSFERS
// ==========================================

func (h *AdminOpsHandler) AdminListWarehouses(c *gin.Context) {
	var warehouses []models.Warehouse
	if err := h.db.WithContext(c.Request.Context()).Order("priority ASC, name ASC").Find(&warehouses).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch warehouses", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Warehouses fetched", warehouses)
}

func (h *AdminOpsHandler) AdminCreateStockTransfer(c *gin.Context) {
	adminID, err := getUserIDFromContext(c)
	if err != nil || adminID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	var req struct {
		SourceWarehouseID uuid.UUID `json:"source_warehouse_id" binding:"required"`
		DestWarehouseID   uuid.UUID `json:"dest_warehouse_id" binding:"required"`
		Notes             *string   `json:"notes"`
		Items             []struct {
			VariantID    uuid.UUID `json:"variant_id" binding:"required"`
			QuantitySent int       `json:"quantity_sent" binding:"required,gt=0"`
		} `json:"items" binding:"required,min=1,dive"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid transfer request", err.Error())
		return
	}
	if req.SourceWarehouseID == req.DestWarehouseID {
		utils.ResponseError(c, http.StatusBadRequest, "Source and destination warehouses must be different", nil)
		return
	}

	items := make([]models.StockTransferItem, len(req.Items))
	for i, it := range req.Items {
		items[i] = models.StockTransferItem{
			VariantID:    it.VariantID,
			QuantitySent: it.QuantitySent,
		}
	}

	transfer := models.StockTransfer{
		TransferNumber:    fmt.Sprintf("TRF-%s-%s", time.Now().Format("060102"), strings.ToUpper(uuid.NewString()[:5])),
		SourceWarehouseID: req.SourceWarehouseID,
		DestWarehouseID:   req.DestWarehouseID,
		Status:            models.StockTransferDraft,
		Notes:             req.Notes,
		CreatedBy:         *adminID,
		Items:             items,
	}

	if err := h.db.WithContext(c.Request.Context()).Create(&transfer).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to create stock transfer", err.Error())
		return
	}
	utils.ResponseSuccess(c, http.StatusCreated, "Stock transfer draft created", transfer)
}

// AdminDispatchStockTransfer deducts physical stock from SourceWarehouse atomically.
func (h *AdminOpsHandler) AdminDispatchStockTransfer(c *gin.Context) {
	adminID, _ := getUserIDFromContext(c)
	transferID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid transfer ID", nil)
		return
	}

	ctx := c.Request.Context()
	err = h.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var trf models.StockTransfer
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Preload("Items").
			First(&trf, "id = ?", transferID).Error; err != nil {
			return err
		}
		if trf.Status != models.StockTransferDraft {
			return errors.New("only draft transfers can be dispatched")
		}

		for _, item := range trf.Items {
			var inv models.WarehouseInventory
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("warehouse_id = ? AND variant_id = ?", trf.SourceWarehouseID, item.VariantID).
				First(&inv).Error; err != nil {
				return fmt.Errorf("source stock missing for variant %s", item.VariantID)
			}
			if inv.StockOnHand-inv.ReservedStock < item.QuantitySent {
				return fmt.Errorf("insufficient available stock in source warehouse for variant %s", item.VariantID)
			}

			if err := tx.Model(&models.WarehouseInventory{}).
				Where("id = ? AND version = ?", inv.ID, inv.Version).
				Updates(map[string]any{
					"stock_on_hand": gorm.Expr("stock_on_hand - ?", item.QuantitySent),
					"version":       gorm.Expr("version + 1"),
				}).Error; err != nil {
				return err
			}

			_ = tx.Create(&models.InventoryLedger{
				WarehouseID:   trf.SourceWarehouseID,
				VariantID:     item.VariantID,
				MovementType:  models.StockDispatch,
				QuantityDelta: -item.QuantitySent,
				BalanceAfter:  (inv.StockOnHand - item.QuantitySent) - inv.ReservedStock,
				ReferenceType: "stock_transfer",
				ReferenceID:   &trf.ID,
				Note:          fmt.Sprintf("Dispatched transfer %s", trf.TransferNumber),
			}).Error

			// Keep aggregate ProductVariant.Stock accurate while stock is in transit
			if err := syncVariantStockInline(tx, item.VariantID); err != nil {
				return err
			}
		}

		now := time.Now()
		return tx.Model(&trf).Updates(map[string]any{
			"status":        models.StockTransferDispatched,
			"dispatched_at": &now,
		}).Error
	})

	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, err.Error(), nil)
		return
	}
	h.platformService.RecordAuditLog(ctx, adminID, "admin", "stock_transfer.dispatched", "stock_transfer", &transferID, nil, nil, c.ClientIP(), c.Request.UserAgent())
	utils.ResponseSuccess(c, http.StatusOK, "Stock transfer dispatched", nil)
}

// AdminReceiveStockTransfer credits received stock into DestWarehouse and syncs aggregate ProductVariant.Stock.
func (h *AdminOpsHandler) AdminReceiveStockTransfer(c *gin.Context) {
	adminID, err := getUserIDFromContext(c)
	if err != nil || adminID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	transferID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid transfer ID", nil)
		return
	}

	ctx := c.Request.Context()
	err = h.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var trf models.StockTransfer
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Preload("Items").
			First(&trf, "id = ?", transferID).Error; err != nil {
			return err
		}
		if trf.Status != models.StockTransferDispatched && trf.Status != models.StockTransferInTransit {
			return errors.New("only dispatched or in-transit transfers can be received")
		}

		for _, item := range trf.Items {
			qty := item.QuantitySent
			var destInv models.WarehouseInventory
			err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("warehouse_id = ? AND variant_id = ?", trf.DestWarehouseID, item.VariantID).
				First(&destInv).Error

			var balanceAfter int
			if errors.Is(err, gorm.ErrRecordNotFound) {
				destInv = models.WarehouseInventory{
					WarehouseID: trf.DestWarehouseID,
					VariantID:   item.VariantID,
					StockOnHand: qty,
				}
				if err := tx.Create(&destInv).Error; err != nil {
					return err
				}
				balanceAfter = qty
			} else if err != nil {
				return err
			} else {
				if err := tx.Model(&models.WarehouseInventory{}).
					Where("id = ? AND version = ?", destInv.ID, destInv.Version).
					Updates(map[string]any{
						"stock_on_hand": gorm.Expr("stock_on_hand + ?", qty),
						"version":       gorm.Expr("version + 1"),
					}).Error; err != nil {
					return err
				}
				balanceAfter = (destInv.StockOnHand + qty) - destInv.ReservedStock
			}

			_ = tx.Model(&models.StockTransferItem{}).
				Where("id = ?", item.ID).
				Update("quantity_received", qty).Error

			_ = tx.Create(&models.InventoryLedger{
				WarehouseID:   trf.DestWarehouseID,
				VariantID:     item.VariantID,
				MovementType:  models.StockRelease,
				QuantityDelta: qty,
				BalanceAfter:  balanceAfter,
				ReferenceType: "stock_transfer",
				ReferenceID:   &trf.ID,
				Note:          fmt.Sprintf("Received transfer %s", trf.TransferNumber),
			}).Error

			if err := syncVariantStockInline(tx, item.VariantID); err != nil {
				return err
			}
		}

		now := time.Now()
		return tx.Model(&trf).Updates(map[string]any{
			"status":      models.StockTransferReceived,
			"received_by": adminID,
			"received_at": &now,
		}).Error
	})

	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, err.Error(), nil)
		return
	}
	h.platformService.RecordAuditLog(ctx, adminID, "admin", "stock_transfer.received", "stock_transfer", &transferID, nil, nil, c.ClientIP(), c.Request.UserAgent())
	utils.ResponseSuccess(c, http.StatusOK, "Stock transfer received & inventory updated", nil)
}

// ==========================================
// 3. GST INVOICE, NOTIFICATIONS, APP CONFIG & AUDIT LOGS
// ==========================================

func (h *AdminOpsHandler) GetOrderInvoice(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}
	orderID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid order ID", nil)
		return
	}

	var order models.Order
	if err := h.db.WithContext(c.Request.Context()).Select("id, user_id").First(&order, "id = ?", orderID).Error; err != nil {
		utils.ResponseError(c, http.StatusNotFound, "Order not found", nil)
		return
	}
	if !isAdminFromContext(c) && order.UserID != *userID {
		utils.ResponseError(c, http.StatusForbidden, "Not authorized", nil)
		return
	}

	invoice, err := h.platformService.GenerateGSTInvoice(c.Request.Context(), orderID, c.Query("customer_gstin"))
	if err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to generate invoice", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Invoice fetched", invoice)
}

func (h *AdminOpsHandler) GetMyNotifications(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	var items []models.Notification
	if err := h.db.WithContext(c.Request.Context()).
		Where("user_id = ? AND channel = ?", *userID, models.NotifyInApp).
		Order("created_at DESC").
		Limit(30).
		Find(&items).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch notifications", nil)
		return
	}

	var unread int64
	_ = h.db.WithContext(c.Request.Context()).Model(&models.Notification{}).
		Where("user_id = ? AND channel = ? AND is_read = ?", *userID, models.NotifyInApp, false).
		Count(&unread).Error

	utils.ResponseSuccess(c, http.StatusOK, "Notifications fetched", gin.H{
		"notifications": items,
		"unread_count":  unread,
	})
}

func (h *AdminOpsHandler) MarkNotificationsRead(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	now := time.Now()
	query := h.db.WithContext(c.Request.Context()).Model(&models.Notification{}).
		Where("user_id = ? AND is_read = ?", *userID, false)
	if idParam := c.Param("id"); idParam != "" {
		if notifID, err := uuid.Parse(idParam); err == nil {
			query = query.Where("id = ?", notifID)
		}
	}

	_ = query.Updates(map[string]any{
		"is_read": true,
		"status":  models.NotificationRead,
		"read_at": &now,
	}).Error
	utils.ResponseSuccess(c, http.StatusOK, "Notifications marked as read", nil)
}

// AdminGetAppConfigs powers AdminSettings.tsx.
func (h *AdminOpsHandler) AdminGetAppConfigs(c *gin.Context) {
	var configs []models.AppConfig
	if err := h.db.WithContext(c.Request.Context()).Order("key ASC").Find(&configs).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch settings", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Settings fetched", configs)
}

func (h *AdminOpsHandler) AdminUpsertAppConfig(c *gin.Context) {
	adminID, _ := getUserIDFromContext(c)
	var req struct {
		Key         string          `json:"key" binding:"required,min=2,max=100"`
		Value       json.RawMessage `json:"value" binding:"required"`
		Description *string         `json:"description"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid config payload", err.Error())
		return
	}

	cfg := models.AppConfig{
		Key:         strings.TrimSpace(req.Key),
		Value:       datatypes.JSON(req.Value),
		Description: req.Description,
		UpdatedBy:   adminID,
		UpdatedAt:   time.Now(),
	}
	if err := h.db.WithContext(c.Request.Context()).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "key"}},
			UpdateAll: true,
		}).
		Create(&cfg).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to save setting", nil)
		return
	}
	h.platformService.RecordAuditLog(c.Request.Context(), adminID, "admin", "app_config.updated", "app_config", nil, nil, cfg, c.ClientIP(), c.Request.UserAgent())
	utils.ResponseSuccess(c, http.StatusOK, "Setting saved", cfg)
}

func (h *AdminOpsHandler) AdminListAuditLogs(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	if page < 1 {
		page = 1
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "30"))
	if limit < 1 || limit > 100 {
		limit = 30
	}

	query := h.db.WithContext(c.Request.Context()).Model(&models.AuditLog{})
	if entity := strings.TrimSpace(c.Query("entity_type")); entity != "" {
		query = query.Where("entity_type = ?", entity)
	}
	if action := strings.TrimSpace(c.Query("action")); action != "" {
		query = query.Where("action ILIKE ?", "%"+action+"%")
	}

	var total int64
	_ = query.Count(&total).Error

	var logs []models.AuditLog
	if err := query.Order("created_at DESC").Limit(limit).Offset((page - 1) * limit).Find(&logs).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch audit logs", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Audit logs fetched", gin.H{
		"logs":  logs,
		"total": total,
		"page":  page,
		"limit": limit,
	})
}

func syncVariantStockInline(tx *gorm.DB, variantID uuid.UUID) error {
	var avail int64
	if err := tx.Model(&models.WarehouseInventory{}).
		Select("COALESCE(SUM(stock_on_hand - reserved_stock), 0)").
		Where("variant_id = ?", variantID).
		Scan(&avail).Error; err != nil {
		return err
	}
	if avail < 0 {
		avail = 0
	}
	return tx.Model(&models.ProductVariant{}).Where("id = ?", variantID).Update("stock", avail).Error
}