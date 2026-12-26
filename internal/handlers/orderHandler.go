package handlers

import (
	"log"
	"net/http"
	"sync"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/config"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/utils"
)

// Checkout initiates the Razorpay order and saves a PENDING order to the database.
func (h *CartHandler) Checkout(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	ctx := c.Request.Context()

	// 1. Fetch Cart
	cart, err := h.cartRepo.GetCartByUserID(ctx, *userID)
	if err != nil || cart == nil || len(cart.CartItems) == 0 {
		utils.ResponseError(c, http.StatusBadRequest, "Cart is empty or does not exist", nil)
		return
	}

	var totalAmount int64
	var orderItems []models.OrderItem

	// 2. Validate Stock & Calculate Totals
	for _, item := range cart.CartItems {
		productVariant, err := h.productRepo.GetVariantByVariantID(ctx, item.VariantID)
		if err != nil {
			utils.ResponseError(c, http.StatusBadRequest, "Product variant does not exist", nil)
			return
		}

		if productVariant.Stock < (item.Quantity) {
			utils.ResponseError(c, http.StatusBadRequest, "One or more products are out of stock", nil)
			return
		}

		itemTotal := productVariant.Price * int64(item.Quantity)
		totalAmount += itemTotal

		orderItems = append(orderItems, models.OrderItem{
			VariantID:    item.VariantID,
			Quantity:     item.Quantity,
			ProductPrice: productVariant.Price,
			ProductName:  productVariant.Sku, // Update this if you have a joined product name
			SKU:          productVariant.Sku,
			TotalPrice:   itemTotal,
		})
	}

	// 3. Generate Razorpay Order
	// Note: In a strict architecture, this logic lives in a PaymentService.
	data := map[string]interface{}{
		"amount":   totalAmount, // Razorpay expects paise
		"currency": "INR",
		"receipt":  uuid.New().String(),
	}

	body, err := config.RazorpayClient.Order.Create(data, nil)
	if err != nil {
		log.Printf("Razorpay Order Creation Failed: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to initialize payment gateway", nil)
		return
	}

	razorpayOrderID := body["id"].(string)

	// 4. Save Pending Order to DB
	order := models.Order{
		ID:              uuid.New(),
		UserID:          *userID,
		OrderNumber:     data["receipt"].(string),
		Status:          models.OrderPending,
		TotalAmount:     totalAmount,
		RazorpayOrderID: razorpayOrderID,
		OrderItems:      orderItems,
	}

	// FIX: Capture both values (the created order pointer and the error)
	_, err = h.orderRepo.CreateOrder(ctx, &order)
	if err != nil {
		log.Printf("Failed to save pending order: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to save order", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Payment session created", body)
}

// VerifyPayment handles the Razorpay webhook/callback, processes the DB transaction,
// and triggers concurrent post-payment tasks.
func (h *CartHandler) VerifyPayment(c *gin.Context) {
	var req struct {
		RazorpayOrderID   string `json:"razorpay_order_id" binding:"required"`
		RazorpayPaymentID string `json:"razorpay_payment_id" binding:"required"`
		RazorpaySignature string `json:"razorpay_signature" binding:"required"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid payload", err.Error())
		return
	}

	// 1. Verify Signature
	signatureBody := req.RazorpayOrderID + "|" + req.RazorpayPaymentID
	if !utils.VerifySignature(signatureBody, req.RazorpaySignature) {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid payment signature", nil)
		return
	}

	// 2. Delegate the massive Database Transaction to the Repository layer
	ctx := c.Request.Context()
	order, err := h.orderRepo.ConfirmPaymentTransaction(ctx, req.RazorpayOrderID, req.RazorpayPaymentID)
	if err != nil {
		log.Printf("Payment Transaction Failed: %v", err)
		utils.ResponseError(c, http.StatusBadRequest, "Failed to process payment: "+err.Error(), nil)
		return
	}

	// 3. Concurrency: Handle Post-Payment Side Effects
	// We run this in a background goroutine so the HTTP response returns immediately to the user.
	go h.executePostPaymentTasks(*order)

	utils.ResponseSuccess(c, http.StatusOK, "Payment successful", order)
}

// executePostPaymentTasks handles side-effects concurrently to avoid blocking the API response.
func (h *CartHandler) executePostPaymentTasks(order models.Order) {
	var wg sync.WaitGroup

	// We have 3 tasks to run concurrently
	wg.Add(3)

	// Task 1: Email Confirmation
	go func() {
		defer wg.Done()
		log.Printf("Sending Email Confirmation for Order: %s", order.OrderNumber)
		// e.g., utils.SendOrderEmail(order.UserID, order)
	}()

	// Task 2: WhatsApp Notification
	go func() {
		defer wg.Done()
		log.Printf("Sending WhatsApp Notification for Order: %s", order.OrderNumber)
		// e.g., utils.SendWhatsAppMessage(order.UserID, "Your order is confirmed!")
	}()

	// Task 3: Update Analytics Dashboard
	go func() {
		defer wg.Done()
		log.Printf("Pushing Order %s data to Analytics Service", order.OrderNumber)
		// e.g., analyticsClient.PushRevenueEvent(order.TotalAmount)
	}()

	// Wait for all side-effects to finish (optional, but good practice if you need to log overall completion)
	wg.Wait()
	log.Printf("All post-payment tasks completed for Order: %s", order.OrderNumber)
}
