package handlers

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/repository"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/services"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/utils"
	"gorm.io/gorm"
)

type OrderHandler struct {
	db                 *gorm.DB
	orderRepo          repository.OrderRepository
	allocator          *repository.InventoryAllocationService
	fulfillmentService *services.FulfillmentService
}

func NewOrderHandler(
	db *gorm.DB,
	orderRepo repository.OrderRepository,
	allocator *repository.InventoryAllocationService,
	fulfillmentService *services.FulfillmentService,
) *OrderHandler {
	return &OrderHandler{
		db:                 db,
		orderRepo:          orderRepo,
		allocator:          allocator,
		fulfillmentService: fulfillmentService,
	}
}

// ==================== PUBLIC / USER SERVICEABILITY ====================

func (h *OrderHandler) CheckServiceability(c *gin.Context) {
	pincode := strings.TrimSpace(c.Query("pincode"))
	if len(pincode) != 6 {
		utils.ResponseError(c, http.StatusBadRequest, "Enter a valid 6-digit Indian pincode", nil)
		return
	}
	weightKg, _ := strconv.ParseFloat(c.DefaultQuery("weight", "0.3"), 64)
	cod := strings.EqualFold(c.DefaultQuery("cod", "true"), "true")
	state := c.Query("state")

	res, err := h.fulfillmentService.CheckPincodeServiceability(c.Request.Context(), pincode, state, weightKg, cod)
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, err.Error(), nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Serviceability checked", res)
}

// ==================== USER ORDER ENDPOINTS ====================

func (h *OrderHandler) GetMyOrders(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "10"))

	orders, total, err := h.orderRepo.GetOrdersByUserID(c.Request.Context(), *userID, repository.OrderQueryFilter{
		Status: c.Query("status"),
		Page:   page,
		Limit:  limit,
	})
	if err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch orders", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Orders fetched successfully", gin.H{
		"orders": orders,
		"total":  total,
		"page":   page,
		"limit":  limit,
	})
}

func (h *OrderHandler) GetOrderDetails(c *gin.Context) {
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

	ctx := c.Request.Context()
	order, err := h.orderRepo.GetOrderByID(ctx, orderID)
	if err != nil {
		utils.ResponseError(c, http.StatusNotFound, "Order not found", nil)
		return
	}
	if !isAdminFromContext(c) && order.UserID != *userID {
		utils.ResponseError(c, http.StatusForbidden, "Not authorized to view this order", nil)
		return
	}

	var shipments []models.Shipment
	_ = h.db.WithContext(ctx).
		Preload("Warehouse").
		Preload("TrackingEvents", func(db *gorm.DB) *gorm.DB {
			return db.Order("event_time DESC")
		}).
		Where("order_id = ?", orderID).
		Find(&shipments).Error

	history, _ := h.orderRepo.GetOrderStatusHistory(ctx, orderID)

	utils.ResponseSuccess(c, http.StatusOK, "Order details fetched", gin.H{
		"order":     order,
		"shipments": shipments,
		"history":   history,
	})
}

func (h *OrderHandler) CancelOrder(c *gin.Context) {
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

	var body struct {
		Reason string `json:"reason"`
	}
	_ = c.ShouldBindJSON(&body)
	if strings.TrimSpace(body.Reason) == "" {
		body.Reason = "Cancelled by user"
	}

	ctx := c.Request.Context()
	order, err := h.orderRepo.GetOrderByID(ctx, orderID)
	if err != nil {
		utils.ResponseError(c, http.StatusNotFound, "Order not found", nil)
		return
	}
	if !isAdminFromContext(c) && order.UserID != *userID {
		utils.ResponseError(c, http.StatusForbidden, "Not authorized to cancel this order", nil)
		return
	}

	if err := h.fulfillmentService.CancelOrderShipments(ctx, orderID, body.Reason); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, err.Error(), nil)
		return
	}

	source := models.StatusSourceUser
	if isAdminFromContext(c) {
		source = models.StatusSourceAdmin
	}
	_ = h.orderRepo.UpdateOrderStatus(ctx, orderID, models.OrderCancelled, userID, source, body.Reason)

	utils.ResponseSuccess(c, http.StatusOK, "Order cancelled successfully", nil)
}

// ==================== ADMIN FULFILLMENT & DISPATCH ====================

func (h *OrderHandler) GetAllOrdersForAdmin(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))

	orders, total, err := h.orderRepo.GetAllOrdersForAdmin(c.Request.Context(), repository.OrderQueryFilter{
		Status: c.Query("status"),
		Search: c.Query("q"),
		Page:   page,
		Limit:  limit,
	})
	if err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch orders", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Orders fetched", gin.H{
		"orders": orders,
		"total":  total,
		"page":   page,
		"limit":  limit,
	})
}

// PackAndSchedulePickup is called when Admin finishes boxing an order and clicks "Pack & Request Pickup".
// Calls Shiprocket CreateOrder -> AssignAWB -> GenerateLabel -> RequestPickup and returns the printable Label URL.
func (h *OrderHandler) PackAndSchedulePickup(c *gin.Context) {
	adminID, err := getUserIDFromContext(c)
	if err != nil || adminID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	orderID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid order ID", nil)
		return
	}

	ctx := c.Request.Context()
	order, err := h.orderRepo.GetOrderByID(ctx, orderID)
	if err != nil {
		utils.ResponseError(c, http.StatusNotFound, "Order not found", nil)
		return
	}
	if order.Status == models.OrderCancelled || order.Status == models.OrderDelivered {
		utils.ResponseError(c, http.StatusBadRequest, "Order cannot be dispatched in its current state", nil)
		return
	}

	var destAddr models.Address
	if err := h.db.WithContext(ctx).First(&destAddr, "id = ?", order.AddressID).Error; err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Order shipping address not found", nil)
		return
	}

	shipments, err := h.fulfillmentService.FulfillOrder(ctx, orderID, destAddr)
	if err != nil {
		log.Printf("[ADMIN-DISPATCH] FulfillOrder failed for %s: %v", orderID, err)
		utils.ResponseError(c, http.StatusBadGateway, err.Error(), nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Pickup scheduled & shipping label generated", gin.H{
		"order_id":  orderID,
		"shipments": shipments,
	})
}

// SyncShipmentTracking lets Admin manually refresh live courier status for any shipment.
func (h *OrderHandler) SyncShipmentTracking(c *gin.Context) {
	shipmentID, err := uuid.Parse(c.Param("shipmentId"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid shipment ID", nil)
		return
	}

	track, err := h.fulfillmentService.SyncShipmentTracking(c.Request.Context(), shipmentID)
	if err != nil {
		utils.ResponseError(c, http.StatusBadGateway, err.Error(), nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Shipment tracking synced", track)
}

// ==================== RETURNS & REVERSE PICKUP ====================

func (h *OrderHandler) RequestReturn(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	var req struct {
		OrderID uuid.UUID `json:"order_id" binding:"required"`
		Reason  string    `json:"reason" binding:"required,min=3"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "order_id and reason are required", err.Error())
		return
	}

	ctx := c.Request.Context()
	order, err := h.orderRepo.GetOrderByID(ctx, req.OrderID)
	if err != nil {
		if errors.Is(err, repository.ErrOrderNotFound) {
			utils.ResponseError(c, http.StatusNotFound, "Order not found", nil)
			return
		}
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to load order", nil)
		return
	}
	if order.UserID != *userID {
		utils.ResponseError(c, http.StatusForbidden, "Not authorized", nil)
		return
	}
	if order.Status != models.OrderDelivered {
		utils.ResponseError(c, http.StatusBadRequest, "Only delivered orders are eligible for return", nil)
		return
	}

	ret := models.ReturnRequest{
		OrderID: order.ID,
		UserID:  *userID,
		Reason:  strings.TrimSpace(req.Reason),
		Status:  "requested",
	}
	if err := h.db.WithContext(ctx).Create(&ret).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to create return request", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusCreated, "Return request submitted", ret)
}

func (h *OrderHandler) ApproveReturnAndSchedulePickup(c *gin.Context) {
	returnID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid return ID", nil)
		return
	}

	ctx := c.Request.Context()
	var ret models.ReturnRequest
	if err := h.db.WithContext(ctx).First(&ret, "id = ?", returnID).Error; err != nil {
		utils.ResponseError(c, http.StatusNotFound, "Return request not found", nil)
		return
	}

	order, err := h.orderRepo.GetOrderByID(ctx, ret.OrderID)
	if err != nil {
		utils.ResponseError(c, http.StatusNotFound, "Linked order not found", nil)
		return
	}

	var customerAddr models.Address
	if err := h.db.WithContext(ctx).First(&customerAddr, "id = ?", order.AddressID).Error; err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Customer address not found", nil)
		return
	}

	revShipment, err := h.fulfillmentService.CreateReversePickup(ctx, order.ID, customerAddr, ret.ID.String()[:8])
	if err != nil {
		utils.ResponseError(c, http.StatusBadGateway, err.Error(), nil)
		return
	}

	_ = h.db.WithContext(ctx).Model(&ret).Update("status", "pickup_assigned").Error

	utils.ResponseSuccess(c, http.StatusOK, "Reverse pickup scheduled", gin.H{
		"return_id":        ret.ID,
		"reverse_shipment": revShipment,
	})
}

func (h *OrderHandler) GetMyReturns(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	var returns []models.ReturnRequest
	if err := h.db.WithContext(c.Request.Context()).
		Preload("Order.OrderItems.Variant.Product").
		Preload("Order.OrderItems.Variant.Images", func(db *gorm.DB) *gorm.DB {
			return db.Where("deleted_at IS NULL").Order("is_primary DESC, sort_order ASC")
		}).
		Where("user_id = ?", *userID).
		Order("created_at DESC").
		Find(&returns).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch returns", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Returns fetched", returns)
}

func (h *OrderHandler) CancelMyReturn(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	returnID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid return ID", nil)
		return
	}

	res := h.db.WithContext(c.Request.Context()).Model(&models.ReturnRequest{}).
		Where("id = ? AND user_id = ? AND status IN ?", returnID, *userID, []string{"requested", "pickup_assigned"}).
		Update("status", "cancelled")
	if res.Error != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to cancel return", nil)
		return
	}
	if res.RowsAffected == 0 {
		utils.ResponseError(c, http.StatusBadRequest, "Return cannot be cancelled at this stage", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Return cancelled", nil)
}