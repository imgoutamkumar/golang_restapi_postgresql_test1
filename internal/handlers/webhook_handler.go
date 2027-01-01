package handlers

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/repository"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/services"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/utils"
)

type WebhookHandler struct {
	db                 *gorm.DB
	orderRepo          repository.OrderRepository
	allocator          *repository.InventoryAllocationService
	fulfillmentService *services.FulfillmentService
	platformService    *services.PlatformService
	redisClient        *redis.Client
}

func NewWebhookHandler(
	db *gorm.DB,
	orderRepo repository.OrderRepository,
	allocator *repository.InventoryAllocationService,
	fulfillmentService *services.FulfillmentService,
	platformService *services.PlatformService,
	redisClient *redis.Client,
) *WebhookHandler {
	return &WebhookHandler{
		db:                 db,
		orderRepo:          orderRepo,
		allocator:          allocator,
		fulfillmentService: fulfillmentService,
		platformService:    platformService,
		redisClient:        redisClient,
	}
}

// ==========================================
// 1. SHIPROCKET TRACKING WEBHOOK
// ==========================================

func (h *WebhookHandler) HandleShiprocketWebhook(c *gin.Context) {
	expectedSecret := strings.TrimSpace(os.Getenv("SHIPROCKET_WEBHOOK_TOKEN"))
	if expectedSecret != "" {
		provided := strings.TrimSpace(c.GetHeader("x-api-key"))
		if subtle.ConstantTimeCompare([]byte(provided), []byte(expectedSecret)) != 1 {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid webhook token"})
			return
		}
	}

	rawBody, err := io.ReadAll(io.LimitReader(c.Request.Body, 2<<20))
	if err != nil || len(rawBody) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "empty payload"})
		return
	}

	var payload services.ShiprocketWebhookPayload
	if err := json.Unmarshal(rawBody, &payload); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "malformed json"})
		return
	}

	// Deterministic event key prevents duplicate scan processing even under concurrent retries
	sum := sha256.Sum256(rawBody)
	eventID := "sr_" + hex.EncodeToString(sum[:16])
	eventType := strings.TrimSpace(payload.CurrentStatus)
	if eventType == "" {
		eventType = strings.TrimSpace(payload.ShipmentStatus)
	}
	if eventType == "" {
		eventType = "shipment.scan"
	}

	ctx := c.Request.Context()
	evt, isNew, err := h.recordWebhookEvent(ctx, "shiprocket", eventID, eventType, rawBody)
	if err != nil {
		log.Printf("[WEBHOOK-SR] db persist failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to record webhook"})
		return
	}
	if !isNew {
		c.JSON(http.StatusOK, gin.H{"status": "duplicate_ignored"})
		return
	}

	if err := h.processShiprocketEvent(ctx, payload, rawBody); err != nil {
		h.markWebhookResult(ctx, evt.ID, "failed", err.Error())
		log.Printf("[WEBHOOK-SR] processing failed AWB=%s: %v", payload.AWB, err)
		// Return 200 so Shiprocket does not disable the webhook endpoint on unknown test AWBs
		c.JSON(http.StatusOK, gin.H{"status": "failed_logged"})
		return
	}

	h.markWebhookResult(ctx, evt.ID, "processed", "")
	c.JSON(http.StatusOK, gin.H{"status": "processed"})
}

func (h *WebhookHandler) processShiprocketEvent(ctx context.Context, payload services.ShiprocketWebhookPayload, rawBody []byte) error {
	if err := h.fulfillmentService.ProcessShiprocketWebhook(ctx, payload, rawBody); err != nil {
		return err
	}

	// Enqueue customer notification via OutboxEvent so customer gets live in-app + Gmail status updates
	var shipment models.Shipment
	if err := h.db.WithContext(ctx).Preload("Order").Where("awb_code = ?", strings.TrimSpace(payload.AWB)).First(&shipment).Error; err == nil {
		outboxPayload, _ := json.Marshal(map[string]any{
			"user_id":      shipment.Order.UserID.String(),
			"order_id":     shipment.OrderID.String(),
			"order_number": shipment.Order.OrderNumber,
			"awb_code":     shipment.AWBCode,
			"status":       string(shipment.Status),
			"courier":      shipment.CourierName,
			"tracking_url": shipment.TrackingURL,
		})
		_ = h.platformService.EnqueueOutbox(ctx, nil, "shipment", shipment.ID, "shipment.status_updated", outboxPayload)
	}
	return nil
}

// ==========================================
// 2. RAZORPAY PAYMENT & REFUND WEBHOOK
// ==========================================

type razorpayWebhookEnvelope struct {
	Event   string `json:"event"`
	Payload struct {
		Payment struct {
			Entity struct {
				ID               string `json:"id"`
				OrderID          string `json:"order_id"`
				Status           string `json:"status"`
				Amount           int64  `json:"amount"`
				ErrorDescription string `json:"error_description"`
			} `json:"entity"`
		} `json:"payment"`
		Refund struct {
			Entity struct {
				ID        string `json:"id"`
				PaymentID string `json:"payment_id"`
				Amount    int64  `json:"amount"`
				Status    string `json:"status"`
			} `json:"entity"`
		} `json:"refund"`
	} `json:"payload"`
}

func (h *WebhookHandler) HandleRazorpayWebhook(c *gin.Context) {
	rawBody, err := io.ReadAll(io.LimitReader(c.Request.Body, 2<<20))
	if err != nil || len(rawBody) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "empty payload"})
		return
	}

	webhookSecret := strings.TrimSpace(os.Getenv("RAZORPAY_WEBHOOK_SECRET"))
	if webhookSecret != "" {
		sig := strings.TrimSpace(c.GetHeader("X-Razorpay-Signature"))
		mac := hmac.New(sha256.New, []byte(webhookSecret))
		mac.Write(rawBody)
		expected := hex.EncodeToString(mac.Sum(nil))
		if !hmac.Equal([]byte(expected), []byte(sig)) {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid signature"})
			return
		}
	}

	var envelope razorpayWebhookEnvelope
	if err := json.Unmarshal(rawBody, &envelope); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "malformed json"})
		return
	}

	// Prefer Razorpay's official X-Razorpay-Event-Id header for idempotency
	eventID := strings.TrimSpace(c.GetHeader("X-Razorpay-Event-Id"))
	if eventID == "" {
		sum := sha256.Sum256(rawBody)
		eventID = "rzp_" + hex.EncodeToString(sum[:16])
	}

	ctx := c.Request.Context()
	evt, isNew, err := h.recordWebhookEvent(ctx, "razorpay", eventID, envelope.Event, rawBody)
	if err != nil {
		log.Printf("[WEBHOOK-RZP] db persist failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to record webhook"})
		return
	}
	if !isNew {
		c.JSON(http.StatusOK, gin.H{"status": "duplicate_ignored"})
		return
	}

	if err := h.processRazorpayEvent(ctx, envelope); err != nil {
		h.markWebhookResult(ctx, evt.ID, "failed", err.Error())
		log.Printf("[WEBHOOK-RZP] processing failed event=%s: %v", envelope.Event, err)
		c.JSON(http.StatusOK, gin.H{"status": "failed_logged"})
		return
	}

	h.markWebhookResult(ctx, evt.ID, "processed", "")
	c.JSON(http.StatusOK, gin.H{"status": "processed"})
}

func (h *WebhookHandler) processRazorpayEvent(ctx context.Context, envelope razorpayWebhookEnvelope) error {
	switch envelope.Event {
	case "payment.captured", "order.paid":
		rpOrderID := envelope.Payload.Payment.Entity.OrderID
		rpPaymentID := envelope.Payload.Payment.Entity.ID
		if rpOrderID == "" {
			return fmt.Errorf("missing razorpay order_id")
		}

		var order models.Order
		if err := h.db.WithContext(ctx).Select("id, user_id, order_number, total_amount").Where("razorpay_order_id = ?", rpOrderID).First(&order).Error; err != nil {
			return fmt.Errorf("order not found for razorpay_order_id %s: %w", rpOrderID, err)
		}

		_, err := h.orderRepo.ConfirmPaymentTransaction(ctx, order.UserID, rpOrderID, rpPaymentID)
		if err != nil && err != repository.ErrOrderAlreadyPaid {
			return err
		}

		// Clear user's Redis cart cache & Reservation expiry
		invalidateUserCartCache(ctx, h.redisClient, order.UserID)
		_ = h.allocator.ClearReservationExpiryTx(h.db.WithContext(ctx), order.ID)

		// Generate Indian GST Invoice idempotently
		if _, invErr := h.platformService.GenerateGSTInvoice(ctx, order.ID, ""); invErr != nil {
			log.Printf("[INVOICE] auto-generate warning for order %s: %v", order.ID, invErr)
		}

		// Enqueue order confirmed notification
		outboxPayload, _ := json.Marshal(map[string]any{
			"user_id":      order.UserID.String(),
			"order_id":     order.ID.String(),
			"order_number": order.OrderNumber,
			"amount_paise": order.TotalAmount,
		})
		_ = h.platformService.EnqueueOutbox(ctx, nil, "order", order.ID, "order.confirmed", outboxPayload)
		return nil

	case "payment.failed":
		rpOrderID := envelope.Payload.Payment.Entity.OrderID
		if rpOrderID == "" {
			return nil
		}
		var order models.Order
		if err := h.db.WithContext(ctx).Select("id, status").Where("razorpay_order_id = ?", rpOrderID).First(&order).Error; err != nil {
			return nil
		}
		if order.Status == models.OrderPending {
			reason := envelope.Payload.Payment.Entity.ErrorDescription
			if reason == "" {
				reason = "Razorpay payment failed"
			}
			return h.orderRepo.CancelPendingOrderAndRelease(ctx, order.ID, reason, h.allocator)
		}
		return nil

	case "refund.processed":
		rpRefundID := envelope.Payload.Refund.Entity.ID
		rpPaymentID := envelope.Payload.Refund.Entity.PaymentID
		if rpPaymentID == "" {
			return nil
		}
		now := time.Now()
		_ = h.db.WithContext(ctx).Model(&models.Refund{}).
			Where("gateway_refund_id = ? OR payment_id IN (SELECT id FROM payments WHERE razorpay_payment_id = ?)", rpRefundID, rpPaymentID).
			Updates(map[string]any{
				"status":       "processed",
				"processed_at": &now,
			}).Error
		return nil

	default:
		// Acknowledge unhandled events cleanly
		return nil
	}
}

// ==========================================
// 3. ADMIN WEBHOOK INSPECTION & REPLAY
// ==========================================

func (h *WebhookHandler) ListWebhookEvents(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	if page < 1 {
		page = 1
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "25"))
	if limit < 1 || limit > 100 {
		limit = 25
	}

	query := h.db.WithContext(c.Request.Context()).Model(&models.WebhookEvent{})
	if provider := strings.TrimSpace(c.Query("provider")); provider != "" {
		query = query.Where("provider = ?", strings.ToLower(provider))
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		query = query.Where("status = ?", strings.ToLower(status))
	}

	var total int64
	_ = query.Count(&total).Error

	var events []models.WebhookEvent
	if err := query.Order("created_at DESC").Limit(limit).Offset((page - 1) * limit).Find(&events).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch webhook events", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Webhook events fetched", gin.H{
		"events": events,
		"total":  total,
		"page":   page,
		"limit":  limit,
	})
}

func (h *WebhookHandler) RetryWebhookEvent(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid webhook event ID", nil)
		return
	}

	ctx := c.Request.Context()
	var evt models.WebhookEvent
	if err := h.db.WithContext(ctx).First(&evt, "id = ?", id).Error; err != nil {
		utils.ResponseError(c, http.StatusNotFound, "Webhook event not found", nil)
		return
	}

	var retryErr error
	switch evt.Provider {
	case "shiprocket":
		var payload services.ShiprocketWebhookPayload
		if err := json.Unmarshal(evt.Payload, &payload); err != nil {
			retryErr = err
		} else {
			retryErr = h.processShiprocketEvent(ctx, payload, evt.Payload)
		}
	case "razorpay":
		var env razorpayWebhookEnvelope
		if err := json.Unmarshal(evt.Payload, &env); err != nil {
			retryErr = err
		} else {
			retryErr = h.processRazorpayEvent(ctx, env)
		}
	default:
		utils.ResponseError(c, http.StatusBadRequest, "Unsupported webhook provider", nil)
		return
	}

	if retryErr != nil {
		h.markWebhookResult(ctx, evt.ID, "failed", retryErr.Error())
		utils.ResponseError(c, http.StatusBadGateway, "Webhook replay failed", retryErr.Error())
		return
	}

	h.markWebhookResult(ctx, evt.ID, "processed", "")
	utils.ResponseSuccess(c, http.StatusOK, "Webhook replayed successfully", nil)
}

// --- Atomic Deduplication Helpers ---

func (h *WebhookHandler) recordWebhookEvent(
	ctx context.Context,
	provider, eventID, eventType string,
	rawBody []byte,
) (*models.WebhookEvent, bool, error) {
	evt := &models.WebhookEvent{
		Provider:  provider,
		EventID:   eventID,
		EventType: eventType,
		Payload:   datatypes.JSON(rawBody),
		Status:    "received",
	}

	res := h.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "provider"}, {Name: "event_id"}},
			DoNothing: true,
		}).
		Create(evt)
	if res.Error != nil {
		return nil, false, res.Error
	}
	return evt, res.RowsAffected > 0, nil
}

func (h *WebhookHandler) markWebhookResult(ctx context.Context, id uuid.UUID, status, errMsg string) {
	now := time.Now()
	updates := map[string]any{
		"status":        status,
		"error_message": errMsg,
	}
	if status == "processed" {
		updates["processed_at"] = &now
	}
	_ = h.db.WithContext(ctx).Model(&models.WebhookEvent{}).Where("id = ?", id).Updates(updates).Error
}
