package handlers

import (
	"errors"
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

// ==================== 1. ADMIN CUSTOMERS ====================

type AdminCustomerRow struct {
	ID            uuid.UUID `json:"id"`
	Fullname      string    `json:"fullname"`
	Email         string    `json:"email"`
	Phone         string    `json:"phone"`
	City          string    `json:"city"`
	OrdersCount   int64     `json:"orders_count"`
	TotalSpent    int64     `json:"total_spent"` // Paise
	PhoneVerified bool      `json:"phone_verified"`
	IsBlocked     bool      `json:"is_blocked"`
	CreatedAt     time.Time `json:"created_at"`
}

// Note: Assumes models.User has a boolean `is_blocked` column.
// If your User model uses `is_active` instead, invert the column name below.
func (h *AdminOpsHandler) AdminListCustomers(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	if page < 1 {
		page = 1
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if limit < 1 || limit > 100 {
		limit = 20
	}
	search := strings.TrimSpace(c.Query("q"))
	filter := strings.ToLower(strings.TrimSpace(c.Query("filter")))

	base := h.db.WithContext(c.Request.Context()).Table("users u").Where("u.deleted_at IS NULL")
	if filter == "verified" {
		base = base.Where("u.phone_verified = ?", true)
	} else if filter == "blocked" {
		base = base.Where("COALESCE(u.is_blocked, false) = ?", true)
	}
	if search != "" {
		pattern := "%" + search + "%"
		base = base.Where("u.fullname ILIKE ? OR u.email ILIKE ? OR COALESCE(u.phone, '') ILIKE ?", pattern, pattern, pattern)
	}

	var total int64
	if err := base.Count(&total).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to count customers", nil)
		return
	}

	var rows []AdminCustomerRow
	err := base.
		Select(`
			u.id, u.fullname, u.email, COALESCE(u.phone, '') AS phone,
			COALESCE((SELECT a.city FROM addresses a WHERE a.user_id = u.id AND a.deleted_at IS NULL ORDER BY a.is_default DESC, a.updated_at DESC LIMIT 1), '') AS city,
			COUNT(o.id) AS orders_count,
			COALESCE(SUM(CASE WHEN o.status <> 'cancelled' THEN o.total_amount ELSE 0 END), 0) AS total_spent,
			COALESCE(u.phone_verified, false) AS phone_verified,
			COALESCE(u.is_blocked, false) AS is_blocked,
			u.created_at
		`).
		Joins("LEFT JOIN orders o ON o.user_id = u.id").
		Group("u.id").
		Order("u.created_at DESC").
		Limit(limit).
		Offset((page - 1) * limit).
		Scan(&rows).Error
	if err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch customers", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Customers fetched", gin.H{
		"customers": rows,
		"total":     total,
		"page":      page,
		"limit":     limit,
	})
}

func (h *AdminOpsHandler) AdminToggleCustomerBlock(c *gin.Context) {
	adminID, _ := getUserIDFromContext(c)
	targetID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid user ID", nil)
		return
	}
	if adminID != nil && *adminID == targetID {
		utils.ResponseError(c, http.StatusBadRequest, "You cannot block your own admin account", nil)
		return
	}

	var row struct{ IsBlocked bool }
	if err := h.db.WithContext(c.Request.Context()).Table("users").
		Select("COALESCE(is_blocked, false) AS is_blocked").
		Where("id = ?", targetID).Take(&row).Error; err != nil {
		utils.ResponseError(c, http.StatusNotFound, "Customer not found", nil)
		return
	}

	next := !row.IsBlocked
	if err := h.db.WithContext(c.Request.Context()).Table("users").
		Where("id = ?", targetID).Update("is_blocked", next).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to update customer access", nil)
		return
	}

	h.platformService.RecordAuditLog(c.Request.Context(), adminID, "admin", "customer.block_toggled", "user", &targetID,
		map[string]bool{"is_blocked": row.IsBlocked}, map[string]bool{"is_blocked": next}, c.ClientIP(), c.Request.UserAgent())
	utils.ResponseSuccess(c, http.StatusOK, "Customer access updated", gin.H{"is_blocked": next})
}

// ==================== 2. ADMIN WAREHOUSE CREATE / TOGGLE ====================

func (h *AdminOpsHandler) AdminCreateWarehouse(c *gin.Context) {
	adminID, _ := getUserIDFromContext(c)
	var req struct {
		Name                     string `json:"name" binding:"required,min=2,max=120"`
		Code                     string `json:"code" binding:"required,min=2,max=30"`
		AddressLine1             string `json:"address_line1" binding:"required"`
		City                     string `json:"city" binding:"required"`
		State                    string `json:"state" binding:"required"`
		Pincode                  string `json:"pincode" binding:"required,len=6"`
		ContactPhone             string `json:"contact_phone"`
		ShiprocketPickupLocation string `json:"shiprocket_pickup_location"`
		Priority                 int    `json:"priority"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid warehouse details", err.Error())
		return
	}

	wh := models.Warehouse{
		Name:                     strings.TrimSpace(req.Name),
		Code:                     strings.ToUpper(strings.TrimSpace(req.Code)),
		AddressLine1:             strings.TrimSpace(req.AddressLine1),
		City:                     strings.TrimSpace(req.City),
		State:                    strings.TrimSpace(req.State),
		Pincode:                  strings.TrimSpace(req.Pincode),
		ContactPhone:             strings.TrimSpace(req.ContactPhone),
		ShiprocketPickupLocation: strings.TrimSpace(req.ShiprocketPickupLocation),
		Priority:                 req.Priority,
		IsActive:                 true,
	}
	if err := h.db.WithContext(c.Request.Context()).Create(&wh).Error; err != nil {
		if msg, ok := utils.ParsePostgresError(err); ok {
			utils.ResponseError(c, http.StatusConflict, msg, nil)
			return
		}
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to create warehouse", nil)
		return
	}
	h.platformService.RecordAuditLog(c.Request.Context(), adminID, "admin", "warehouse.created", "warehouse", &wh.ID, nil, wh, c.ClientIP(), c.Request.UserAgent())
	utils.ResponseSuccess(c, http.StatusCreated, "Warehouse hub registered", wh)
}

func (h *AdminOpsHandler) AdminToggleWarehouse(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid warehouse ID", nil)
		return
	}
	var wh models.Warehouse
	if err := h.db.WithContext(c.Request.Context()).First(&wh, "id = ?", id).Error; err != nil {
		utils.ResponseError(c, http.StatusNotFound, "Warehouse not found", nil)
		return
	}
	next := !wh.IsActive
	if err := h.db.WithContext(c.Request.Context()).Model(&wh).Update("is_active", next).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to toggle warehouse", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Warehouse status updated", gin.H{"is_active": next})
}

// ==================== 3. ADMIN RETURNS LIST & STATUS UPDATE ====================

func (h *OrderHandler) AdminListReturns(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	if page < 1 {
		page = 1
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "25"))
	if limit < 1 || limit > 100 {
		limit = 25
	}

	query := h.db.WithContext(c.Request.Context()).Model(&models.ReturnRequest{})
	if st := strings.TrimSpace(c.Query("status")); st != "" && !strings.EqualFold(st, "All") {
		query = query.Where("return_requests.status = ?", strings.ToLower(st))
	}
	if q := strings.TrimSpace(c.Query("q")); q != "" {
		pattern := "%" + q + "%"
		query = query.
			Joins("LEFT JOIN orders o ON o.id = return_requests.order_id").
			Joins("LEFT JOIN users u ON u.id = return_requests.user_id").
			Where("CAST(return_requests.id AS TEXT) ILIKE ? OR o.order_number ILIKE ? OR u.fullname ILIKE ? OR return_requests.reason ILIKE ?", pattern, pattern, pattern, pattern)
	}

	var total int64
	_ = query.Count(&total).Error

	var returns []models.ReturnRequest
	if err := query.
		Preload("User").
		Preload("Order.OrderItems").
		Order("return_requests.created_at DESC").
		Limit(limit).
		Offset((page - 1) * limit).
		Find(&returns).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch return requests", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Return requests fetched", gin.H{
		"returns": returns,
		"total":   total,
		"page":    page,
		"limit":   limit,
	})
}

func (h *OrderHandler) AdminUpdateReturnStatus(c *gin.Context) {
	returnID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid return ID", nil)
		return
	}
	var req struct {
		Status string `json:"status" binding:"required,oneof=requested pickup_assigned qc_pending refunded rejected cancelled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid status", err.Error())
		return
	}
	res := h.db.WithContext(c.Request.Context()).Model(&models.ReturnRequest{}).
		Where("id = ?", returnID).
		Update("status", strings.ToLower(req.Status))
	if res.Error != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to update return status", nil)
		return
	}
	if res.RowsAffected == 0 {
		utils.ResponseError(c, http.StatusNotFound, "Return request not found", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Return status updated", gin.H{"status": req.Status})
}

// ==================== 4. SUPPORT TICKETS (ADD models.SupportTicket / SupportMessage) ====================

func (h *AdminOpsHandler) AdminListSupportTickets(c *gin.Context) {
	query := h.db.WithContext(c.Request.Context()).
		Preload("Messages", func(db *gorm.DB) *gorm.DB { return db.Order("created_at ASC") })
	if st := strings.TrimSpace(c.Query("status")); st != "" && !strings.EqualFold(st, "All") {
		query = query.Where("status = ?", st)
	}
	var tickets []models.SupportTicket
	if err := query.Order("updated_at DESC").Find(&tickets).Error; err != nil {
		if errors.Is(err, gorm.ErrMissingWhereClause) {
			utils.ResponseError(c, http.StatusInternalServerError, "Query error", nil)
			return
		}
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch tickets", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Tickets fetched", tickets)
}

func (h *AdminOpsHandler) AdminReplySupportTicket(c *gin.Context) {
	ticketID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid ticket ID", nil)
		return
	}
	var req struct {
		Text string `json:"text" binding:"required,min=1,max=2000"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Reply text is required", err.Error())
		return
	}
	err = h.db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		msg := models.SupportMessage{
			TicketID: ticketID,
			Sender:   "support",
			Text:     strings.TrimSpace(req.Text),
		}
		if err := tx.Create(&msg).Error; err != nil {
			return err
		}
		return tx.Model(&models.SupportTicket{}).Where("id = ?", ticketID).
			Updates(map[string]any{"status": "In Progress", "updated_at": time.Now()}).Error
	})
	if err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to send reply", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Reply sent", nil)
}

func (h *AdminOpsHandler) AdminResolveSupportTicket(c *gin.Context) {
	ticketID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid ticket ID", nil)
		return
	}
	if err := h.db.WithContext(c.Request.Context()).Model(&models.SupportTicket{}).
		Where("id = ?", ticketID).
		Updates(map[string]any{"status": "Resolved", "updated_at": time.Now()}).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to resolve ticket", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Ticket resolved", nil)
}