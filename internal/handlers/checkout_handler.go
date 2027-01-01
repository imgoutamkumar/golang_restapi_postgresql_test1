package handlers

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/config"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/dto"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/repository"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/utils"
)

const (
	codMaxOrderPaise  int64 = 5000 * 100 // ₹5,000 COD cap
	codFeePaise       int64 = 29 * 100   // ₹29 COD handling fee
	expressFeePaise   int64 = 99 * 100   // ₹99 Express delivery fee
	standardShipPaise int64 = 79 * 100   // ₹79 Standard delivery below ₹1,499
	freeShipMinPaise  int64 = 1499 * 100 // ₹1,499 Free standard shipping
)

type CheckoutRequest struct {
	AddressID     uuid.UUID `json:"address_id" binding:"required"`
	PaymentMethod string    `json:"payment_method" binding:"required,oneof=cod upi card prepaid razorpay"`
	DeliverySpeed string    `json:"delivery_speed" binding:"omitempty,oneof=standard express"`
	CouponCode    string    `json:"coupon_code"`
}

type VerifyPaymentRequest struct {
	RazorpayOrderID   string `json:"razorpay_order_id" binding:"required"`
	RazorpayPaymentID string `json:"razorpay_payment_id" binding:"required"`
	RazorpaySignature string `json:"razorpay_signature" binding:"required"`
}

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

	ctx := c.Request.Context()

	// 1. Verify Shipping Address belongs to the user
	destAddr, err := h.orderRepo.GetAddressByIDForUser(ctx, req.AddressID, *userID)
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Selected delivery address not found", nil)
		return
	}

	// 2. Load User Cart & Items
	cart, err := h.cartRepo.GetCartByUserID(ctx, *userID)
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Your shopping bag is empty", nil)
		return
	}
	cartItems, err := h.cartRepo.GetCartItems(ctx, cart.ID)
	if err != nil || len(cartItems) == 0 {
		utils.ResponseError(c, http.StatusBadRequest, "Your shopping bag is empty", nil)
		return
	}

	// 3. Build OrderItems & calculate authoritative server-side totals in Paise
	isCOD := strings.EqualFold(req.PaymentMethod, "cod")
	orderItems := make([]models.OrderItem, 0, len(cartItems))
	var subTotalPaise int64

	for _, ci := range cartItems {
		v := ci.Variant
		if v.ID == uuid.Nil || v.Status != models.ProductActive {
			utils.ResponseError(c, http.StatusBadRequest, fmt.Sprintf("Item %s is no longer available", v.Sku), nil)
			return
		}
		if v.Stock < ci.Quantity {
			utils.ResponseError(c, http.StatusBadRequest, fmt.Sprintf("Insufficient stock for %s", v.Product.Name), nil)
			return
		}
		if isCOD && !v.Product.IsCodAvailable {
			utils.ResponseError(c, http.StatusBadRequest, fmt.Sprintf("COD is not available for %s", v.Product.Name), nil)
			return
		}

		unitPaise := v.Price
		if v.DiscountPercent > 0 {
			unitPaise = int64(math.Round(float64(v.Price) * (100.0 - v.DiscountPercent) / 100.0))
		}
		linePaise := unitPaise * int64(ci.Quantity)
		subTotalPaise += linePaise

		orderItems = append(orderItems, models.OrderItem{
			ID:           uuid.New(),
			VariantID:    v.ID,
			ProductName:  v.Product.Name,
			SKU:          v.Sku,
			HSNCode:      v.HSNCode,
			ProductPrice: unitPaise,
			Quantity:     ci.Quantity,
			TotalPrice:   linePaise,
		})
	}

	if isCOD && subTotalPaise > codMaxOrderPaise {
		utils.ResponseError(c, http.StatusBadRequest, "Cash on Delivery is available only for orders up to ₹5,000", nil)
		return
	}

	// 4. Optional Coupon Discount
	var discountPaise int64
	if strings.TrimSpace(req.CouponCode) != "" {
		_, disc, err := h.orderRepo.ValidateCouponForUser(ctx, *userID, req.CouponCode, subTotalPaise)
		if err != nil {
			utils.ResponseError(c, http.StatusBadRequest, err.Error(), nil)
			return
		}
		discountPaise = disc
	}

	// 5. Shipping & COD Fees
	var shippingPaise int64
	if subTotalPaise < freeShipMinPaise {
		shippingPaise = standardShipPaise
	}
	if strings.EqualFold(req.DeliverySpeed, "express") {
		shippingPaise += expressFeePaise
	}
	var codChargePaise int64
	if isCOD {
		codChargePaise = codFeePaise
	}

	finalTotalPaise := subTotalPaise - discountPaise + shippingPaise + codChargePaise
	if finalTotalPaise < 0 {
		finalTotalPaise = 0
	}

	// 6. Atomically create Order + nearest-warehouse reservation + pending Shipments
	// Notice: For COD, status starts as confirmed/paid-on-delivery and cart clears immediately;
	// Admin will pack the order and click "Pack & Request Pickup" to dispatch the Shiprocket rider.
	initialStatus := models.OrderPending
	paymentMethodNormalized := "prepaid"
	if isCOD {
		paymentMethodNormalized = "cod"
	}
	addrID := destAddr.ID
	order := &models.Order{
		ID:            uuid.New(),
		OrderNumber:   fmt.Sprintf("PK-%s-%s", time.Now().Format("060102"), strings.ToUpper(uuid.NewString()[:6])),
		UserID:        *userID,
		AddressID:     &addrID,
		TotalAmount:   finalTotalPaise,
		PaymentMethod: paymentMethodNormalized,
		Status:        initialStatus,
		OrderItems:    orderItems,
	}

	createdOrder, err := h.orderRepo.CreateOrderWithReservation(ctx, order, *destAddr, h.allocator, isCOD)
	if err != nil {
		if errors.Is(err, repository.ErrInsufficientStock) {
			utils.ResponseError(c, http.StatusConflict, err.Error(), nil)
			return
		}
		log.Printf("[CHECKOUT] order creation failed: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to place order", nil)
		return
	}

	// COD Path: invalidate cart cache and return immediately (ready for Admin packing)
	if isCOD {
		invalidateUserCartCache(ctx, h.redisClient, *userID)
		utils.ResponseSuccess(c, http.StatusCreated, "COD order placed successfully", gin.H{
			"order_id":       createdOrder.ID,
			"order_number":   createdOrder.OrderNumber,
			"payment_method": "cod",
			"amount_inr":     dto.MinorUnitsToRupees(createdOrder.TotalAmount),
			"status":         createdOrder.Status,
		})
		return
	}

	// Prepaid Path: create Razorpay Order
	rpPayload := map[string]any{
		"amount":   createdOrder.TotalAmount, // Paise
		"currency": "INR",
		"receipt":  createdOrder.OrderNumber,
	}
	rpOrder, err := config.RazorpayClient.Order.Create(rpPayload, nil)
	if err != nil {
		_ = h.orderRepo.CancelPendingOrderAndRelease(ctx, createdOrder.ID, "Razorpay order initialization failed", h.allocator)
		log.Printf("[CHECKOUT] Razorpay create failed: %v", err)
		utils.ResponseError(c, http.StatusBadGateway, "Unable to initialize payment gateway. Please retry.", nil)
		return
	}

	rpOrderID, _ := rpOrder["id"].(string)
	if err := h.orderRepo.AttachRazorpayOrderID(ctx, createdOrder.ID, rpOrderID); err != nil {
		_ = h.orderRepo.CancelPendingOrderAndRelease(ctx, createdOrder.ID, "Failed saving payment reference", h.allocator)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to link payment session", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusCreated, "Payment session initialized", gin.H{
		"order_id":          createdOrder.ID,
		"order_number":      createdOrder.OrderNumber,
		"razorpay_order_id": rpOrderID,
		"razorpay_key_id":   os.Getenv("RAZORPAY_KEY_ID"),
		"amount_paise":      createdOrder.TotalAmount,
		"amount_inr":        dto.MinorUnitsToRupees(createdOrder.TotalAmount),
		"currency":          "INR",
	})
}

func (h *CartHandler) VerifyPayment(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	var req VerifyPaymentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid payment verification payload", err.Error())
		return
	}

	// 1. Verify Razorpay HMAC-SHA256 signature
	if !verifyRazorpaySignature(req.RazorpayOrderID, req.RazorpayPaymentID, req.RazorpaySignature, os.Getenv("RAZORPAY_KEY_SECRET")) {
		utils.ResponseError(c, http.StatusBadRequest, "Payment signature verification failed", nil)
		return
	}

	ctx := c.Request.Context()
	order, err := h.orderRepo.ConfirmPaymentTransaction(ctx, *userID, req.RazorpayOrderID, req.RazorpayPaymentID)
	if err != nil {
		switch {
		case errors.Is(err, repository.ErrOrderNotFound):
			utils.ResponseError(c, http.StatusNotFound, "Order not found", nil)
		case errors.Is(err, repository.ErrOrderUnauthorized):
			utils.ResponseError(c, http.StatusForbidden, "Not authorized for this order", nil)
		case errors.Is(err, repository.ErrOrderAlreadyPaid):
			utils.ResponseSuccess(c, http.StatusOK, "Payment already confirmed", gin.H{"razorpay_order_id": req.RazorpayOrderID})
		default:
			utils.ResponseError(c, http.StatusBadRequest, err.Error(), nil)
		}
		return
	}

	// Clear Redis cart cache immediately after payment confirmation
	invalidateUserCartCache(ctx, h.redisClient, *userID)

	utils.ResponseSuccess(c, http.StatusOK, "Payment verified and order confirmed", gin.H{
		"order_id":     order.ID,
		"order_number": order.OrderNumber,
		"status":       order.Status,
	})
}

func verifyRazorpaySignature(orderID, paymentID, signature, secret string) bool {
	if secret == "" || signature == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(orderID + "|" + paymentID))
	expected := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(expected), []byte(signature))
}
