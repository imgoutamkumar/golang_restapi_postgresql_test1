package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type PlatformService struct {
	db          *gorm.DB
	notifier    *NotificationService
	fulfillment *FulfillmentService
}

func NewPlatformService(db *gorm.DB, notifier *NotificationService, fulfillment *FulfillmentService) *PlatformService {
	return &PlatformService{
		db:          db,
		notifier:    notifier,
		fulfillment: fulfillment,
	}
}

// ==========================================
// 1. INDIAN GST INVOICE GENERATOR (CGST+SGST vs IGST)
// ==========================================

func (s *PlatformService) GenerateGSTInvoice(ctx context.Context, orderID uuid.UUID, customerGSTIN string) (*models.Invoice, error) {
	// Idempotent: return existing invoice if already issued
	var existing models.Invoice
	if err := s.db.WithContext(ctx).Where("order_id = ?", orderID).First(&existing).Error; err == nil {
		return &existing, nil
	}

	var order models.Order
	if err := s.db.WithContext(ctx).
		Preload("OrderItems.Variant").
		First(&order, "id = ?", orderID).Error; err != nil {
		return nil, err
	}

	var destAddr models.Address
	_ = s.db.WithContext(ctx).First(&destAddr, "id = ?", order.AddressID).Error

	// Determine dispatch warehouse state for Intra-state (CGST+SGST) vs Inter-state (IGST)
	sellerState := strings.TrimSpace(os.Getenv("SELLER_STATE"))
	if sellerState == "" {
		sellerState = "Jharkhand"
	}
	var shipment models.Shipment
	if err := s.db.WithContext(ctx).Preload("Warehouse").
		Where("order_id = ? AND is_reverse = ?", orderID, false).
		First(&shipment).Error; err == nil && shipment.Warehouse.State != "" {
		sellerState = shipment.Warehouse.State
	}

	var totalTaxable, totalTax int64
	for _, item := range order.OrderItems {
		rate := item.Variant.TaxRatePercent
		if rate <= 0 {
			// Indian apparel GST slab default: 5% up to ₹1,000/unit, 12% above ₹1,000/unit
			if item.ProductPrice <= 100000 {
				rate = 5.0
			} else {
				rate = 12.0
			}
		}
		taxable := int64(math.Round(float64(item.TotalPrice) * 100.0 / (100.0 + rate)))
		totalTaxable += taxable
		totalTax += item.TotalPrice - taxable
	}

	// Reconcile any shipping/discount delta against order.TotalAmount
	if totalTaxable+totalTax != order.TotalAmount {
		totalTaxable = order.TotalAmount - totalTax
		if totalTaxable < 0 {
			totalTaxable = order.TotalAmount
			totalTax = 0
		}
	}

	var cgst, sgst, igst int64
	if strings.EqualFold(strings.TrimSpace(sellerState), strings.TrimSpace(destAddr.State)) {
		cgst = totalTax / 2
		sgst = totalTax - cgst
	} else {
		igst = totalTax
	}

	invoice := &models.Invoice{
		InvoiceNumber: buildIndianFYInvoiceNumber(),
		OrderID:       order.ID,
		SellerGSTIN:   strings.TrimSpace(os.Getenv("SELLER_GSTIN")),
		CustomerGSTIN: strings.TrimSpace(customerGSTIN),
		TaxableAmount: totalTaxable,
		CGSTAmount:    cgst,
		SGSTAmount:    sgst,
		IGSTAmount:    igst,
		TotalAmount:   order.TotalAmount,
	}

	if err := s.db.WithContext(ctx).
		Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "order_id"}}, DoNothing: true}).
		Create(invoice).Error; err != nil {
		return nil, err
	}

	if err := s.db.WithContext(ctx).Where("order_id = ?", orderID).First(&existing).Error; err != nil {
		return invoice, nil
	}
	return &existing, nil
}

func buildIndianFYInvoiceNumber() string {
	now := time.Now().In(istLocation)
	fyStart := now.Year()
	if now.Month() < time.April {
		fyStart--
	}
	fyEnd := (fyStart + 1) % 100
	return fmt.Sprintf("INV/%d-%02d/%s", fyStart, fyEnd, strings.ToUpper(uuid.NewString()[:6]))
}

// ==========================================
// 2. DB-CACHED SERVICEABLE PINCODE CHECK
// ==========================================

func (s *PlatformService) CheckServiceabilityCached(ctx context.Context, pincode, state string, weightKg float64, cod bool) (*ServiceabilityResult, error) {
	cleanPin := strings.TrimSpace(pincode)
	var cached models.ServiceablePincode
	err := s.db.WithContext(ctx).
		Where("pincode = ? AND provider = ? AND expires_at > ?", cleanPin, "shiprocket", time.Now()).
		First(&cached).Error

	if err == nil {
		estDays := "3-5"
		if cached.EstimatedDaysMin != nil && cached.EstimatedDaysMax != nil {
			estDays = fmt.Sprintf("%d-%d", *cached.EstimatedDaysMin, *cached.EstimatedDaysMax)
		}
		return &ServiceabilityResult{
			Serviceable:     cached.IsPrepaidAvailable || cached.IsCodAvailable,
			CODAvailable:    cached.IsCodAvailable,
			EstimatedDays:   estDays,
			DeliveryPincode: cleanPin,
		}, nil
	}

	live, err := s.fulfillment.CheckPincodeServiceability(ctx, cleanPin, state, weightKg, cod)
	if err != nil {
		return nil, err
	}

	// Cache result in PostgreSQL for 7 days to cut Shiprocket API latency & rate limits
	minDay, maxDay := parseEstDaysRange(live.EstimatedDays)
	var statePtr *string
	if strings.TrimSpace(state) != "" {
		st := strings.TrimSpace(state)
		statePtr = &st
	}

	record := models.ServiceablePincode{
		Pincode:            cleanPin,
		Provider:           "shiprocket",
		State:              statePtr,
		IsPrepaidAvailable: live.Serviceable,
		IsCodAvailable:     live.CODAvailable,
		EstimatedDaysMin:   minDay,
		EstimatedDaysMax:   maxDay,
		CachedAt:           time.Now(),
		ExpiresAt:          time.Now().Add(7 * 24 * time.Hour),
	}
	_ = s.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "pincode"}, {Name: "provider"}},
			UpdateAll: true,
		}).
		Create(&record).Error

	return live, nil
}

func parseEstDaysRange(raw string) (*int16, *int16) {
	parts := strings.Split(strings.TrimSpace(raw), "-")
	if len(parts) == 0 {
		return nil, nil
	}
	v1, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil || v1 <= 0 {
		return nil, nil
	}
	minV := int16(v1)
	maxV := minV
	if len(parts) > 1 {
		if v2, err := strconv.Atoi(strings.TrimSpace(parts[1])); err == nil && v2 >= v1 {
			maxV = int16(v2)
		}
	}
	return &minV, &maxV
}

// ==========================================
// 3. TRANSACTIONAL OUTBOX + NOTIFICATION WORKER
// ==========================================

func (s *PlatformService) EnqueueOutbox(
	ctx context.Context,
	tx *gorm.DB,
	aggregateType string,
	aggregateID uuid.UUID,
	eventType string,
	payload []byte,
) error {
	db := s.db.WithContext(ctx)
	if tx != nil {
		db = tx.WithContext(ctx)
	}
	return db.Create(&models.OutboxEvent{
		AggregateType: aggregateType,
		AggregateID:   aggregateID,
		EventType:     eventType,
		Payload:       datatypes.JSON(payload),
		Status:        models.OutboxPending,
		NextRetryAt:   time.Now(),
	}).Error
}

// StartOutboxWorker runs a safe background poller using PostgreSQL FOR UPDATE SKIP LOCKED.
func (s *PlatformService) StartOutboxWorker(ctx context.Context, pollInterval time.Duration) {
	if pollInterval <= 0 {
		pollInterval = 5 * time.Second
	}
	go func() {
		ticker := time.NewTicker(pollInterval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.processOutboxBatch(ctx, 20)
			}
		}
	}()
}

func (s *PlatformService) processOutboxBatch(ctx context.Context, batchSize int) {
	var claimed []models.OutboxEvent

	// Claim pending/failed events atomically so multiple Go replicas never process the same event twice
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		if err := tx.
			Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("status IN ? AND next_retry_at <= ?", []models.OutboxStatus{models.OutboxPending, models.OutboxFailed}, now).
			Order("created_at ASC").
			Limit(batchSize).
			Find(&claimed).Error; err != nil {
			return err
		}
		if len(claimed) == 0 {
			return nil
		}

		ids := make([]uuid.UUID, len(claimed))
		for i, ev := range claimed {
			ids[i] = ev.ID
		}
		return tx.Model(&models.OutboxEvent{}).
			Where("id IN ?", ids).
			Updates(map[string]any{
				"status":    models.OutboxProcessing,
				"locked_at": &now,
				"attempts":  gorm.Expr("attempts + 1"),
			}).Error
	})
	if err != nil || len(claimed) == 0 {
		return
	}

	for _, ev := range claimed {
		if err := s.dispatchOutboxEvent(ctx, ev); err != nil {
			msg := err.Error()
			nextStatus := models.OutboxFailed
			if ev.Attempts+1 >= ev.MaxAttempts {
				nextStatus = models.OutboxDead
			}
			backoff := time.Duration(1<<minIntLocal(ev.Attempts, 5)) * 15 * time.Second
			_ = s.db.WithContext(ctx).Model(&models.OutboxEvent{}).
				Where("id = ?", ev.ID).
				Updates(map[string]any{
					"status":        nextStatus,
					"last_error":    &msg,
					"next_retry_at": time.Now().Add(backoff),
				}).Error
			log.Printf("[OUTBOX] event %s (%s) failed: %v", ev.ID, ev.EventType, err)
			continue
		}

		now := time.Now()
		_ = s.db.WithContext(ctx).Model(&models.OutboxEvent{}).
			Where("id = ?", ev.ID).
			Updates(map[string]any{
				"status":  models.OutboxSent,
				"sent_at": &now,
			}).Error
	}
}

func (s *PlatformService) dispatchOutboxEvent(ctx context.Context, ev models.OutboxEvent) error {
	var data map[string]any
	if err := json.Unmarshal(ev.Payload, &data); err != nil {
		return err
	}

	rawUserID, _ := data["user_id"].(string)
	userID, err := uuid.Parse(rawUserID)
	if err != nil {
		return errors.New("outbox payload missing valid user_id")
	}

	orderNumber, _ := data["order_number"].(string)
	var title, message, emailSubject string

	switch ev.EventType {
	case "order.confirmed":
		title = fmt.Sprintf("Order %s Confirmed", orderNumber)
		message = fmt.Sprintf("Your payment for order %s is confirmed. Our warehouse team is preparing your parcel!", orderNumber)
		emailSubject = fmt.Sprintf("PikaPika Order Confirmed — %s", orderNumber)
	case "shipment.status_updated":
		statusStr, _ := data["status"].(string)
		courier, _ := data["courier"].(string)
		title = fmt.Sprintf("Order %s · %s", orderNumber, strings.ReplaceAll(strings.Title(strings.ReplaceAll(statusStr, "_", " ")), " ", " "))
		message = fmt.Sprintf("Your parcel via %s is now %s.", firstNonEmpty(courier, "courier partner"), strings.ReplaceAll(statusStr, "_", " "))
		emailSubject = fmt.Sprintf("Shipping Update for %s", orderNumber)
	default:
		title = "PikaPika Account Update"
		message = "There is a new update on your account."
	}

	now := time.Now()
	evType := ev.EventType
	notif := models.Notification{
		UserID:    userID,
		Channel:   models.NotifyInApp,
		EventType: &evType,
		Title:     &title,
		Message:   message,
		Metadata:  ev.Payload,
		Status:    models.NotificationSent,
		SentAt:    &now,
	}
	if err := s.db.WithContext(ctx).Create(&notif).Error; err != nil {
		return err
	}

	// Also queue a transactional Gmail update if NotificationService is available
	if s.notifier != nil && emailSubject != "" {
		var user models.User
		if err := s.db.WithContext(ctx).Select("email, fullname").First(&user, "id = ?", userID).Error; err == nil && user.Email != "" {
			s.notifier.EnqueueEmail(EmailJob{
				To:      user.Email,
				Subject: emailSubject,
				HTML: fmt.Sprintf(
					`<div style="font-family:Segoe UI,Arial,sans-serif;padding:20px;background:#F7D9E4;color:#3E2329;">
					  <div style="max-width:480px;margin:0 auto;background:#FFF6F9;border:1px solid #E6B2C3;border-radius:16px;padding:24px;">
					    <h2 style="margin:0 0 10px;color:#842B4B;">%s</h2>
					    <p style="margin:0;font-size:14px;line-height:1.6;">Hi %s,<br/><br/>%s</p>
					  </div>
					</div>`,
					title, user.Fullname, message,
				),
			})
		}
	}
	return nil
}

// ==========================================
// 4. AUDIT LOG WRITER
// ==========================================

func (s *PlatformService) RecordAuditLog(
	ctx context.Context,
	actorID *uuid.UUID,
	actorRole, action, entityType string,
	entityID *uuid.UUID,
	oldState, newState any,
	ipAddress, userAgent string,
) {
	var oldJSON, newJSON datatypes.JSON
	if oldState != nil {
		if b, err := json.Marshal(oldState); err == nil {
			oldJSON = datatypes.JSON(b)
		}
	}
	if newState != nil {
		if b, err := json.Marshal(newState); err == nil {
			newJSON = datatypes.JSON(b)
		}
	}

	var rolePtr, ipPtr, uaPtr *string
	if actorRole != "" {
		rolePtr = &actorRole
	}
	if net.ParseIP(strings.TrimSpace(ipAddress)) != nil {
		ip := strings.TrimSpace(ipAddress)
		ipPtr = &ip
	}
	if userAgent != "" {
		uaPtr = &userAgent
	}

	_ = s.db.WithContext(ctx).Create(&models.AuditLog{
		ActorID:    actorID,
		ActorRole:  rolePtr,
		Action:     action,
		EntityType: entityType,
		EntityID:   entityID,
		OldState:   oldJSON,
		NewState:   newJSON,
		IPAddress:  ipPtr,
		UserAgent:  uaPtr,
	}).Error
}

func minIntLocal(a, b int) int {
	if a < b {
		return a
	}
	return b
}