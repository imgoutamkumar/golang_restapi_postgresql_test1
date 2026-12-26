package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/datatypes"

	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/config"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/repository"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/utils"
)

type CheckoutRequest struct {
	AddressID     string `json:"address_id" binding:"required,uuid"`
	PaymentMethod string `json:"payment_method" binding:"omitempty,oneof=prepaid cod"`
}

// Checkout validates cart & address, reserves stock in the nearest warehouse(s),
// saves a PENDING order, and initializes Razorpay (prepaid) or Shiprocket (COD).
func (h *CartHandler) Checkout(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	var req CheckoutRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid checkout request", err.Error())
		return
	}

	paymentMethod := strings.ToLower(req.PaymentMethod)
	if paymentMethod == "" {
		paymentMethod = "prepaid"
	}

	addressID, err := uuid.Parse(req.AddressID)
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid address_id", nil)
		return
	}

	ctx := c.Request.Context()

	// 1. Verify Shipping Address belongs to the authenticated user
	destAddress, err := h.orderRepo.GetAddressByIDForUser(ctx, addressID, *userID)
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Shipping address not found", nil)
		return
	}

	// 2. Fetch Cart
	cart, err := h.cartRepo.GetCartByUserID(ctx, *userID)
	if err != nil || cart == nil || len(cart.CartItems) == 0 {
		utils.ResponseError(c, http.StatusBadRequest, "Cart is empty or does not exist", nil)
		return
	}

	// 3. Build OrderItems & Calculate Totals in Paise
	var subtotalPaise int64
	var discountPaise int64
	orderItems := make([]models.OrderItem, 0, len(cart.CartItems))

	for _, item := range cart.CartItems {
		variant, err := h.productRepo.GetVariantByVariantID(ctx, item.VariantID)
		if err != nil {
			utils.ResponseError(c, http.StatusBadRequest, "Product variant does not exist", nil)
			return
		}

		if paymentMethod == "cod" && variant.Product.ID != uuid.Nil && !variant.Product.IsCodAvailable {
			utils.ResponseError(c, http.StatusBadRequest, fmt.Sprintf("COD is not available for %s", variant.Sku), nil)
			return
		}

		grossLine := variant.Price * int64(item.Quantity)
		lineDiscount := int64(math.Round(float64(grossLine) * (variant.DiscountPercent / 100.0)))
		netLine := grossLine - lineDiscount

		subtotalPaise += grossLine
		discountPaise += lineDiscount

		productName := variant.Product.Name
		if productName == "" {
			productName = variant.Sku
		}

		orderItems = append(orderItems, models.OrderItem{
			ID:              uuid.New(),
			VariantID:       item.VariantID,
			ProductName:     productName,
			SKU:             variant.Sku,
			ProductPrice:    variant.Price,
			DiscountPercent: variant.DiscountPercent,
			Quantity:        item.Quantity,
			TotalPrice:      netLine,
			HSNCode:         variant.HSNCode,
		})
	}

	totalAmountPaise := subtotalPaise - discountPaise
	if totalAmountPaise <= 0 {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid order total", nil)
		return
	}

	addressSnapshot, err := json.Marshal(destAddress)
	if err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to process shipping address", nil)
		return
	}

	// 19 chars — safely fits Order.OrderNumber varchar(30)
	orderNumber := fmt.Sprintf("ORD-%s-%s",
		time.Now().Format("20060102"),
		strings.ToUpper(uuid.New().String()[:6]),
	)

	order := models.Order{
		ID:              uuid.New(),
		UserID:          *userID,
		OrderNumber:     orderNumber,
		Status:          models.OrderPending,
		PaymentMethod:   paymentMethod,
		Subtotal:        subtotalPaise,
		DiscountAmount:  discountPaise,
		TotalAmount:     totalAmountPaise,
		ShippingAddress: datatypes.JSON(addressSnapshot),
		OrderItems:      orderItems,
	}

	// 4. Atomically Save Order + Reserve Nearest-Warehouse Stock + Create Pending Shipments
	isCOD := paymentMethod == "cod"
	if !isCOD && config.RazorpayClient == nil {
		utils.ResponseError(c, http.StatusServiceUnavailable, "Payment gateway is not configured", nil)
		return
	}

	createdOrder, err := h.orderRepo.CreateOrderWithReservation(ctx, &order, *destAddress, h.allocator, isCOD)
	if err != nil {
		if errors.Is(err, repository.ErrInsufficientStock) || errors.Is(err, repository.ErrNoActiveWarehouse) {
			utils.ResponseError(c, http.StatusConflict, "One or more products are out of stock", nil)
			return
		}
		log.Printf("Failed to reserve stock / save order: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to create order", nil)
		return
	}

	// 5A. COD Flow: Clear Redis cart cache and start Shiprocket fulfillment asynchronously
	if isCOD {
		h.invalidateCartCacheByID(ctx, cart.ID)
		go h.executePostPaymentTasks(*createdOrder, *destAddress)
		utils.ResponseSuccess(c, http.StatusCreated, "COD order placed successfully", gin.H{
			"order": createdOrder,
		})
		return
	}

	// 5B. Prepaid Flow: Create Razorpay Order OUTSIDE the DB transaction
	rzpData := map[string]interface{}{
		"amount":   totalAmountPaise, // Razorpay expects paise
		"currency": "INR",
		"receipt":  orderNumber,
	}

	body, err := config.RazorpayClient.Order.Create(rzpData, nil)
	if err != nil {
		log.Printf("Razorpay Order Creation Failed: %v", err)
		_ = h.orderRepo.CancelPendingOrderAndRelease(context.Background(), createdOrder.ID, "Razorpay init failed", h.allocator)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to initialize payment gateway", nil)
		return
	}

	razorpayOrderID, ok := body["id"].(string)
	if !ok || razorpayOrderID == "" {
		log.Printf("Unexpected Razorpay response missing id: %v", body)
		_ = h.orderRepo.CancelPendingOrderAndRelease(context.Background(), createdOrder.ID, "Invalid Razorpay response", h.allocator)
		utils.ResponseError(c, http.StatusInternalServerError, "Invalid payment gateway response", nil)
		return
	}

	if err := h.orderRepo.AttachRazorpayOrderID(ctx, createdOrder.ID, razorpayOrderID); err != nil {
		log.Printf("Failed to attach Razorpay order ID %s: %v", razorpayOrderID, err)
		_ = h.orderRepo.CancelPendingOrderAndRelease(context.Background(), createdOrder.ID, "Failed to save Razorpay order ID", h.allocator)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to save payment session", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Payment session created", gin.H{
		"order_id":       createdOrder.ID,
		"order_number":   createdOrder.OrderNumber,
		"razorpay_order": body,
	})
}

// VerifyPayment verifies the Razorpay signature, commits payment in PostgreSQL,
// invalidates Redis cart cache, and dispatches Shiprocket + notifications asynchronously.
func (h *CartHandler) VerifyPayment(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	var req struct {
		RazorpayOrderID   string `json:"razorpay_order_id" binding:"required"`
		RazorpayPaymentID string `json:"razorpay_payment_id" binding:"required"`
		RazorpaySignature string `json:"razorpay_signature" binding:"required"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid payload", err.Error())
		return
	}

	// 1. Verify HMAC Signature
	signatureBody := req.RazorpayOrderID + "|" + req.RazorpayPaymentID
	if !utils.VerifySignature(signatureBody, req.RazorpaySignature) {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid payment signature", nil)
		return
	}

	// 2. Confirm Payment Atomically
	ctx := c.Request.Context()
	order, err := h.orderRepo.ConfirmPaymentTransaction(ctx, *userID, req.RazorpayOrderID, req.RazorpayPaymentID)
	if err != nil {
		switch {
		case errors.Is(err, repository.ErrOrderUnauthorized):
			utils.ResponseError(c, http.StatusForbidden, "Not authorized for this order", nil)
		case errors.Is(err, repository.ErrOrderAlreadyPaid):
			utils.ResponseError(c, http.StatusConflict, "Order is already paid", nil)
		case errors.Is(err, repository.ErrOrderNotFound):
			utils.ResponseError(c, http.StatusNotFound, "Order not found", nil)
		default:
			log.Printf("Payment Transaction Failed: %v", err)
			utils.ResponseError(c, http.StatusBadRequest, "Failed to process payment", nil)
		}
		return
	}

	// 3. Invalidate Redis Cart Cache so GET /cart/items stays fresh
	h.invalidateUserCartCache(ctx, *userID)

	// 4. Parse snapshotted shipping address for Shiprocket fulfillment
	var destAddress models.Address
	if err := json.Unmarshal(order.ShippingAddress, &destAddress); err != nil {
		log.Printf("Warning: Failed to unmarshal shipping address for order %s: %v", order.OrderNumber, err)
	}

	// 5. Trigger Shiprocket + Notifications concurrently
	go h.executePostPaymentTasks(*order, destAddress)

	utils.ResponseSuccess(c, http.StatusOK, "Payment successful", order)
}

// executePostPaymentTasks runs Shiprocket fulfillment and notifications using an independent timeout context.
func (h *CartHandler) executePostPaymentTasks(order models.Order, destAddress models.Address) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("Recovered panic in post-payment tasks for Order %s: %v", order.OrderNumber, r)
		}
	}()

	bgCtx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	var wg sync.WaitGroup
	wg.Add(4)

	// Task 1: Sync Shipment(s) with Shiprocket (Order -> AWB -> Label -> Pickup)
	go func() {
		defer wg.Done()
		if h.fulfillmentService == nil {
			log.Printf("Warning: fulfillmentService is nil; skipping Shiprocket sync for Order %s", order.OrderNumber)
			return
		}
		shipments, err := h.fulfillmentService.FulfillOrder(bgCtx, order.ID, destAddress)
		if err != nil {
			log.Printf("Shiprocket sync failed for Order %s (safe to retry): %v", order.OrderNumber, err)
			return
		}
		log.Printf("Shiprocket synced %d shipment(s) for Order %s", len(shipments), order.OrderNumber)
	}()

	// Task 2: Email Confirmation
	go func() {
		defer wg.Done()
		log.Printf("Sending Email Confirmation for Order: %s", order.OrderNumber)
	}()

	// Task 3: WhatsApp Notification
	go func() {
		defer wg.Done()
		log.Printf("Sending WhatsApp Notification for Order: %s", order.OrderNumber)
	}()

	// Task 4: Analytics
	go func() {
		defer wg.Done()
		log.Printf("Pushing Order %s (₹%.2f) to Analytics Service", order.OrderNumber, float64(order.TotalAmount)/100.0)
	}()

	wg.Wait()
	log.Printf("All post-payment tasks completed for Order: %s", order.OrderNumber)
}

// --- Redis Cache Helpers ---

func (h *CartHandler) invalidateCartCacheByID(ctx context.Context, cartID uuid.UUID) {
	if h.redisClient == nil {
		return
	}
	cacheKey := fmt.Sprintf("cart:items:%s", cartID.String())
	if err := h.redisClient.Del(ctx, cacheKey).Err(); err != nil {
		log.Printf("Warning: Failed to clear cart cache for key %s: %v", cacheKey, err)
	}
}

func (h *CartHandler) invalidateUserCartCache(ctx context.Context, userID uuid.UUID) {
	if h.redisClient == nil {
		return
	}
	cart, err := h.cartRepo.GetCartByUserID(ctx, userID)
	if err != nil || cart == nil {
		return
	}
	h.invalidateCartCacheByID(ctx, cart.ID)
}