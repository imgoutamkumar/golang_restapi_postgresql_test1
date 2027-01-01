package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/repository"
	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var istLocation = loadISTLocation()

func loadISTLocation() *time.Location {
	loc, err := time.LoadLocation("Asia/Kolkata")
	if err != nil || loc == nil {
		return time.FixedZone("IST", 5*3600+30*60)
	}
	return loc
}

type ShiprocketWebhookPayload struct {
	AWB             string                       `json:"awb"`
	CourierName     string                       `json:"courier_name"`
	CurrentStatus   string                       `json:"current_status"`
	CurrentStatusID int                          `json:"current_status_id"`
	ShipmentStatus  string                       `json:"shipment_status"`
	OrderID         string                       `json:"order_id"`
	SrOrderID       int64                        `json:"sr_order_id"`
	EDD             string                       `json:"etd"`
	Scans           []ShiprocketTrackingActivity `json:"scans"`
}

type FulfillmentService struct {
	db         *gorm.DB
	allocator  *repository.InventoryAllocationService
	shiprocket *ShiprocketClient
}

func NewFulfillmentService(
	db *gorm.DB,
	allocator *repository.InventoryAllocationService,
	shiprocket *ShiprocketClient,
) *FulfillmentService {
	return &FulfillmentService{
		db:         db,
		allocator:  allocator,
		shiprocket: shiprocket,
	}
}

// CheckPincodeServiceability checks delivery availability & COD support from the nearest active warehouse.
func (s *FulfillmentService) CheckPincodeServiceability(ctx context.Context, deliveryPincode, state string, weightKg float64, cod bool) (*ServiceabilityResult, error) {
	wh, err := s.allocator.GetNearestWarehouseForPincode(ctx, deliveryPincode, state)
	if err != nil {
		return nil, err
	}
	if !s.shiprocket.IsConfigured() {
		// Graceful local fallback when Shiprocket keys aren't configured in dev
		return &ServiceabilityResult{
			Serviceable:     true,
			CODAvailable:    true,
			EstimatedDays:   "3-5",
			CheapestRate:    79,
			BestCourier:     "Standard Courier",
			DeliveryPincode: deliveryPincode,
		}, nil
	}
	return s.shiprocket.CheckServiceability(ctx, wh.Pincode, deliveryPincode, weightKg, cod)
}

// FulfillOrder is triggered by Admin once an order is packed (or auto-triggered if desired).
// Creates Shiprocket order + AWB + Label PDF + Pickup Request outside DB transactions.
func (s *FulfillmentService) FulfillOrder(
	ctx context.Context,
	orderID uuid.UUID,
	destAddress models.Address,
) ([]models.Shipment, error) {
	var order models.Order
	if err := s.db.WithContext(ctx).
		Preload("User").
		Preload("OrderItems.Variant").
		First(&order, "id = ?", orderID).Error; err != nil {
		return nil, fmt.Errorf("load order: %w", err)
	}

	var existing []models.Shipment
	if err := s.db.WithContext(ctx).
		Preload("Warehouse").
		Preload("Items.OrderItem.Variant").
		Where("order_id = ? AND is_reverse = ?", order.ID, false).
		Find(&existing).Error; err != nil {
		return nil, err
	}

	if len(existing) == 0 {
		reqItems := make([]repository.AllocationRequestItem, 0, len(order.OrderItems))
		orderItemByID := make(map[uuid.UUID]models.OrderItem, len(order.OrderItems))
		for _, oi := range order.OrderItems {
			orderItemByID[oi.ID] = oi
			reqItems = append(reqItems, repository.AllocationRequestItem{
				OrderItemID: oi.ID,
				VariantID:   oi.VariantID,
				Quantity:    oi.Quantity,
			})
		}

		allocations, err := s.allocator.AllocateAndReserve(ctx, order.ID, destAddress, reqItems)
		if err != nil {
			return nil, fmt.Errorf("warehouse allocation failed: %w", err)
		}

		err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			for _, alloc := range allocations {
				weightG, l, b, h := calculatePackageDimensions(alloc.Items, orderItemByID)

				var codPaise int64
				if strings.EqualFold(order.PaymentMethod, "cod") {
					for _, ai := range alloc.Items {
						oi := orderItemByID[ai.OrderItemID]
						codPaise += (oi.TotalPrice / int64(oi.Quantity)) * int64(ai.Quantity)
					}
				}

				shipment := models.Shipment{
					OrderID:     order.ID,
					WarehouseID: alloc.Warehouse.ID,
					Provider:    "shiprocket",
					WeightGrams: weightG,
					LengthCm:    l,
					BreadthCm:   b,
					HeightCm:    h,
					CODAmount:   codPaise,
					Status:      models.ShipmentPending,
				}
				if err := tx.Create(&shipment).Error; err != nil {
					return err
				}

				for _, ai := range alloc.Items {
					if err := tx.Create(&models.ShipmentItem{
						ShipmentID:  shipment.ID,
						OrderItemID: ai.OrderItemID,
						Quantity:    ai.Quantity,
					}).Error; err != nil {
						return err
					}
				}
			}
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("create local shipments: %w", err)
		}

		if err := s.db.WithContext(ctx).
			Preload("Warehouse").
			Preload("Items.OrderItem.Variant").
			Where("order_id = ? AND is_reverse = ?", order.ID, false).
			Find(&existing).Error; err != nil {
			return nil, err
		}
	}

	// Clear 15-min reservation expiry once fulfillment begins
	_ = s.allocator.ClearReservationExpiryTx(s.db.WithContext(ctx), order.ID)

	for i := range existing {
		if existing[i].Status == models.ShipmentCancelled {
			continue
		}
		if err := s.syncShipmentWithShiprocket(ctx, &order, destAddress, &existing[i], i+1); err != nil {
			return existing, fmt.Errorf("shiprocket sync failed for shipment %s: %w", existing[i].ID, err)
		}
	}

	return existing, nil
}

// CancelOrderShipments cancels Shiprocket shipments before pickup and releases reserved warehouse stock.
func (s *FulfillmentService) CancelOrderShipments(ctx context.Context, orderID uuid.UUID, reason string) error {
	var shipments []models.Shipment
	if err := s.db.WithContext(ctx).
		Preload("Items.OrderItem").
		Where("order_id = ? AND is_reverse = ?", orderID, false).
		Find(&shipments).Error; err != nil {
		return err
	}

	var srOrderIDs []int64
	for _, sh := range shipments {
		if sh.Status == models.ShipmentInTransit || sh.Status == models.ShipmentOutForDelivery || sh.Status == models.ShipmentDelivered {
			return errors.New("order has already been picked up and cannot be cancelled")
		}
		if sh.ExternalOrderID != "" {
			if id, err := strconv.ParseInt(sh.ExternalOrderID, 10, 64); err == nil {
				srOrderIDs = append(srOrderIDs, id)
			}
		}
	}

	if len(srOrderIDs) > 0 && s.shiprocket.IsConfigured() {
		if err := s.shiprocket.CancelOrder(ctx, srOrderIDs); err != nil {
			return fmt.Errorf("shiprocket cancel failed: %w", err)
		}
	}

	for _, sh := range shipments {
		_ = s.db.WithContext(ctx).Model(&models.Shipment{}).
			Where("id = ?", sh.ID).
			Update("status", models.ShipmentCancelled).Error

		for _, si := range sh.Items {
			_ = s.allocator.ReleaseReservation(ctx, orderID, sh.WarehouseID, si.OrderItem.VariantID, si.Quantity, reason)
		}
	}
	return nil
}

// CreateReversePickup creates a reverse Shiprocket shipment when Admin approves a customer return.
func (s *FulfillmentService) CreateReversePickup(ctx context.Context, orderID uuid.UUID, customerAddr models.Address, returnRef string) (*models.Shipment, error) {
	var order models.Order
	if err := s.db.WithContext(ctx).
		Preload("User").
		Preload("OrderItems.Variant").
		First(&order, "id = ?", orderID).Error; err != nil {
		return nil, err
	}

	// Return back to the original dispatch warehouse (or nearest active warehouse)
	var forward models.Shipment
	var targetWh models.Warehouse
	if err := s.db.WithContext(ctx).Preload("Warehouse").
		Where("order_id = ? AND is_reverse = ?", orderID, false).
		First(&forward).Error; err == nil {
		targetWh = forward.Warehouse
	} else {
		wh, err := s.allocator.GetNearestWarehouseForPincode(ctx, customerAddr.Pincode, customerAddr.State)
		if err != nil {
			return nil, err
		}
		targetWh = *wh
	}

	firstName, lastName := splitFullName(customerAddr.FullName)
	srItems := make([]ShiprocketOrderItem, 0, len(order.OrderItems))
	var subTotalINR float64
	for _, oi := range order.OrderItems {
		unitINR := float64(oi.ProductPrice) / 100.0
		subTotalINR += unitINR * float64(oi.Quantity)
		srItems = append(srItems, ShiprocketOrderItem{
			Name:         oi.ProductName,
			SKU:          oi.SKU,
			Units:        oi.Quantity,
			SellingPrice: unitINR,
			HSN:          oi.HSNCode,
		})
	}

	revShipment := models.Shipment{
		OrderID:     order.ID,
		WarehouseID: targetWh.ID,
		Provider:    "shiprocket",
		IsReverse:   true,
		WeightGrams: maxInt(forward.WeightGrams, 300),
		LengthCm:    maxFloat(forward.LengthCm, 20),
		BreadthCm:   maxFloat(forward.BreadthCm, 15),
		HeightCm:    maxFloat(forward.HeightCm, 6),
		Status:      models.ShipmentPending,
	}

	if s.shiprocket.IsConfigured() {
		req := ShiprocketReturnOrderReq{
			OrderID:              fmt.Sprintf("RET-%s", returnRef),
			OrderDate:            time.Now().In(istLocation).Format("2006-01-02 15:04"),
			PickupCustomerName:   firstName,
			PickupLastName:       lastName,
			PickupAddress:        customerAddr.AddressLine1,
			PickupAddress2:       customerAddr.AddressLine2,
			PickupCity:           customerAddr.City,
			PickupState:          customerAddr.State,
			PickupCountry:        defaultCountry(customerAddr.Country),
			PickupPincode:        customerAddr.Pincode,
			PickupEmail:          order.User.Email,
			PickupPhone:          cleanShiprocketPhone(customerAddr.Phone),
			ShippingCustomerName: targetWh.Name,
			ShippingAddress:      targetWh.AddressLine1,
			ShippingCity:         targetWh.City,
			ShippingCountry:      "India",
			ShippingPincode:      targetWh.Pincode,
			ShippingState:        targetWh.State,
			ShippingEmail:        "warehouse@pikapika.in",
			ShippingPhone:        cleanShiprocketPhone(targetWh.ContactPhone),
			OrderItems:           srItems,
			PaymentMethod:        "Prepaid",
			SubTotal:             math.Round(subTotalINR*100) / 100,
			Length:               revShipment.LengthCm,
			Breadth:              revShipment.BreadthCm,
			Height:               revShipment.HeightCm,
			Weight:               math.Max(float64(revShipment.WeightGrams)/1000.0, 0.05),
		}

		resp, raw, err := s.shiprocket.CreateReverseOrder(ctx, req)
		if err != nil {
			return nil, err
		}
		revShipment.ExternalOrderID = strconv.FormatInt(resp.OrderID, 10)
		revShipment.ExternalShipmentID = strconv.FormatInt(resp.ShipmentID, 10)
		revShipment.ProviderMetadata = mergeJSON(nil, "create_reverse", raw)

		if awbResp, rawAWB, err := s.shiprocket.AssignAWB(ctx, resp.ShipmentID, 0); err == nil {
			revShipment.AWBCode = awbResp.Response.Data.AWBCode
			revShipment.CourierName = awbResp.Response.Data.CourierName
			revShipment.TrackingURL = fmt.Sprintf("https://shiprocket.co/tracking/%s", revShipment.AWBCode)
			revShipment.ProviderMetadata = mergeJSON(revShipment.ProviderMetadata, "assign_awb", rawAWB)
			revShipment.Status = models.ShipmentPickupAssigned
		}
	}

	if err := s.db.WithContext(ctx).Create(&revShipment).Error; err != nil {
		return nil, err
	}
	return &revShipment, nil
}

// ProcessShiprocketWebhook updates Shipment, ShipmentTrackingEvent, Order, OrderStatusHistory,
// commits physical stock on pickup, and restocks warehouse on RTO delivery.
func (s *FulfillmentService) ProcessShiprocketWebhook(ctx context.Context, payload ShiprocketWebhookPayload, rawBody []byte) error {
	awb := strings.TrimSpace(payload.AWB)
	if awb == "" {
		return errors.New("webhook missing awb")
	}

	var shipment models.Shipment
	if err := s.db.WithContext(ctx).
		Preload("Items.OrderItem").
		Where("awb_code = ?", awb).
		First(&shipment).Error; err != nil {
		return fmt.Errorf("shipment not found for awb %s: %w", awb, err)
	}

	rawStatus := payload.CurrentStatus
	if rawStatus == "" {
		rawStatus = payload.ShipmentStatus
	}
	mappedShipmentStatus, mappedOrderStatus := mapShiprocketStatus(rawStatus, payload.CurrentStatusID)

	// Extract latest scan info if provided
	var scanLocation, scanActivity string
	if len(payload.Scans) > 0 {
		latest := payload.Scans[len(payload.Scans)-1]
		scanLocation = latest.Location
		scanActivity = latest.Activity
	}

	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 1. Lock shipment row to avoid out-of-order concurrent webhooks
		var locked models.Shipment
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&locked, "id = ?", shipment.ID).Error; err != nil {
			return err
		}

		updates := map[string]any{
			"status":            mappedShipmentStatus,
			"provider_metadata": mergeJSON(locked.ProviderMetadata, "last_webhook", rawBody),
		}
		if payload.CourierName != "" {
			updates["courier_name"] = payload.CourierName
		}
		if err := tx.Model(&locked).Updates(updates).Error; err != nil {
			return err
		}

		// 2. Append ShipmentTrackingEvent row
		event := models.ShipmentTrackingEvent{
			ShipmentID:  shipment.ID,
			Status:      string(mappedShipmentStatus),
			Location:    scanLocation,
			Activity: firstNonEmpty(scanActivity, rawStatus),
			EventTime:   time.Now(),
		}
		if err := tx.Create(&event).Error; err != nil {
			return err
		}

		// 3. Sync parent Order status (only for forward shipments)
		if !shipment.IsReverse && mappedOrderStatus != "" {
			var order models.Order
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				First(&order, "id = ?", shipment.OrderID).Error; err == nil {
				fromStatus := string(order.Status)
				if fromStatus != string(mappedOrderStatus) {
					if err := tx.Model(&order).Update("status", mappedOrderStatus).Error; err != nil {
						return err
					}
					reason := fmt.Sprintf("Shiprocket webhook: %s (%s)", rawStatus, awb)
					_ = tx.Create(&models.OrderStatusHistory{
						OrderID:    order.ID,
						FromStatus: &fromStatus,
						ToStatus:   string(mappedOrderStatus),
						Source:     models.StatusSourceWebhook,
						Reason:     &reason,
					}).Error
				}
			}
		}

		return nil
	})
	if err != nil {
		return err
	}

	// 4. Side effects (idempotent): commit physical stock on pickup, or restock on RTO Delivered
	if !shipment.IsReverse {
		switch mappedShipmentStatus {
		case models.ShipmentPickedUp, models.ShipmentInTransit, models.ShipmentOutForDelivery, models.ShipmentDelivered:
			for _, si := range shipment.Items {
				if err := s.allocator.ConfirmDispatch(ctx, shipment.OrderID, shipment.ID, shipment.WarehouseID, si.OrderItem.VariantID, si.Quantity); err != nil {
					log.Printf("[FULFILLMENT] ConfirmDispatch warning for shipment %s: %v", shipment.ID, err)
				}
			}
		case models.ShipmentRTODelivered:
			for _, si := range shipment.Items {
				if err := s.allocator.RestockInventory(ctx, shipment.WarehouseID, si.OrderItem.VariantID, si.Quantity, "rto_shipment", shipment.ID, "RTO parcel returned to warehouse"); err != nil {
					log.Printf("[FULFILLMENT] RTO restock warning for shipment %s: %v", shipment.ID, err)
				}
			}
		}
	}

	return nil
}

// SyncShipmentTracking polls Shiprocket by AWB (used for Admin manual Sync button & fallback cron).
func (s *FulfillmentService) SyncShipmentTracking(ctx context.Context, shipmentID uuid.UUID) (*ShiprocketTrackResp, error) {
	var shipment models.Shipment
	if err := s.db.WithContext(ctx).First(&shipment, "id = ?", shipmentID).Error; err != nil {
		return nil, err
	}
	if shipment.AWBCode == "" {
		return nil, errors.New("shipment does not have an AWB assigned yet")
	}

	trackResp, raw, err := s.shiprocket.TrackByAWB(ctx, shipment.AWBCode)
	if err != nil {
		return nil, err
	}

	if len(trackResp.TrackingData.ShipmentTrack) > 0 {
		t := trackResp.TrackingData.ShipmentTrack[0]
		_ = s.ProcessShiprocketWebhook(ctx, ShiprocketWebhookPayload{
			AWB:           shipment.AWBCode,
			CourierName:   t.CourierName,
			CurrentStatus: t.CurrentStatus,
			Scans:         trackResp.TrackingData.ShipmentTrackActivities,
		}, raw)
	}
	return trackResp, nil
}

// --- Internal Sync & Helpers ---

func (s *FulfillmentService) syncShipmentWithShiprocket(
	ctx context.Context,
	order *models.Order,
	dest models.Address,
	shipment *models.Shipment,
	splitSeq int,
) error {
	var srShipmentID int64

	if shipment.ExternalShipmentID == "" {
		if shipment.Warehouse.ShiprocketPickupLocation == "" {
			return fmt.Errorf("warehouse %s is missing ShiprocketPickupLocation", shipment.Warehouse.Code)
		}

		srOrderCode := fmt.Sprintf("%s-%d", order.OrderNumber, splitSeq)
		orderDateIST := order.CreatedAt.In(istLocation).Format("2006-01-02 15:04")
		firstName, lastName := splitFullName(dest.FullName)

		srItems := make([]ShiprocketOrderItem, 0, len(shipment.Items))
		var subTotalINR float64
		for _, si := range shipment.Items {
			unitPriceINR := float64(si.OrderItem.ProductPrice) / 100.0
			subTotalINR += unitPriceINR * float64(si.Quantity)
			srItems = append(srItems, ShiprocketOrderItem{
				Name:         si.OrderItem.ProductName,
				SKU:          si.OrderItem.SKU,
				Units:        si.Quantity,
				SellingPrice: unitPriceINR,
				HSN:          si.OrderItem.HSNCode,
			})
		}

		paymentMethod := "Prepaid"
		if shipment.CODAmount > 0 {
			paymentMethod = "COD"
		}

		createReq := ShiprocketCreateOrderReq{
			OrderID:             srOrderCode,
			OrderDate:           orderDateIST,
			PickupLocation:      shipment.Warehouse.ShiprocketPickupLocation,
			BillingCustomerName: firstName,
			BillingLastName:     lastName,
			BillingAddress:      dest.AddressLine1,
			BillingAddress2:     dest.AddressLine2,
			BillingCity:         dest.City,
			BillingPincode:      dest.Pincode,
			BillingState:        dest.State,
			BillingCountry:      defaultCountry(dest.Country),
			BillingEmail:        order.User.Email,
			BillingPhone:        cleanShiprocketPhone(dest.Phone),
			ShippingIsBilling:   true,
			OrderItems:          srItems,
			PaymentMethod:       paymentMethod,
			SubTotal:            math.Round(subTotalINR*100) / 100,
			Length:              shipment.LengthCm,
			Breadth:             shipment.BreadthCm,
			Height:              shipment.HeightCm,
			Weight:              math.Max(float64(shipment.WeightGrams)/1000.0, 0.05),
		}

		createResp, rawCreate, err := s.shiprocket.CreateAdhocOrder(ctx, createReq)
		if err != nil {
			return err
		}

		srShipmentID = createResp.ShipmentID
		shipment.ExternalOrderID = strconv.FormatInt(createResp.OrderID, 10)
		shipment.ExternalShipmentID = strconv.FormatInt(createResp.ShipmentID, 10)
		shipment.ProviderMetadata = mergeJSON(shipment.ProviderMetadata, "create_order", rawCreate)

		if err := s.db.WithContext(ctx).Model(shipment).Updates(map[string]any{
			"external_order_id":    shipment.ExternalOrderID,
			"external_shipment_id": shipment.ExternalShipmentID,
			"provider_metadata":    shipment.ProviderMetadata,
		}).Error; err != nil {
			return err
		}
	} else {
		var err error
		srShipmentID, err = strconv.ParseInt(shipment.ExternalShipmentID, 10, 64)
		if err != nil {
			return fmt.Errorf("invalid stored external_shipment_id: %w", err)
		}
	}

	if shipment.AWBCode == "" {
		awbResp, rawAWB, err := s.shiprocket.AssignAWB(ctx, srShipmentID, 0)
		if err != nil {
			return err
		}

		data := awbResp.Response.Data
		shipment.AWBCode = data.AWBCode
		shipment.CourierCompanyID = strconv.Itoa(data.CourierCompanyID)
		shipment.CourierName = data.CourierName
		shipment.TrackingURL = fmt.Sprintf("https://shiprocket.co/tracking/%s", data.AWBCode)
		shipment.ProviderMetadata = mergeJSON(shipment.ProviderMetadata, "assign_awb", rawAWB)

		if err := s.db.WithContext(ctx).Model(shipment).Updates(map[string]any{
			"awb_code":           shipment.AWBCode,
			"courier_company_id": shipment.CourierCompanyID,
			"courier_name":       shipment.CourierName,
			"tracking_url":       shipment.TrackingURL,
			"provider_metadata":  shipment.ProviderMetadata,
		}).Error; err != nil {
			return err
		}
	}

	if shipment.LabelURL == "" {
		labelResp, err := s.shiprocket.GenerateLabel(ctx, srShipmentID)
		if err != nil {
			return err
		}
		shipment.LabelURL = labelResp.LabelURL
		shipment.Status = models.ShipmentLabelGenerated

		if err := s.db.WithContext(ctx).Model(shipment).Updates(map[string]any{
			"label_url": shipment.LabelURL,
			"status":    shipment.Status,
		}).Error; err != nil {
			return err
		}
	}

	if shipment.Status == models.ShipmentLabelGenerated {
		if err := s.shiprocket.RequestPickup(ctx, srShipmentID); err != nil {
			return err
		}
		shipment.Status = models.ShipmentPickupAssigned
		if err := s.db.WithContext(ctx).Model(shipment).Update("status", shipment.Status).Error; err != nil {
			return err
		}
	}

	return nil
}

// mapShiprocketStatus normalizes Shiprocket status strings/codes to your internal ShipmentStatus & OrderStatus.
func mapShiprocketStatus(raw string, statusID int) (models.ShipmentStatus, models.OrderStatus) {
	upper := strings.ToUpper(strings.TrimSpace(raw))
	switch {
	case statusID == 7 || strings.Contains(upper, "DELIVERED") && !strings.Contains(upper, "RTO") && !strings.Contains(upper, "UNDELIVERED"):
		return models.ShipmentDelivered, models.OrderDelivered
	case statusID == 17 || strings.Contains(upper, "OUT FOR DELIVERY"):
		return models.ShipmentOutForDelivery, models.OrderShipped
	case statusID == 6 || statusID == 18 || strings.Contains(upper, "IN TRANSIT") || strings.Contains(upper, "SHIPPED"):
		return models.ShipmentInTransit, models.OrderShipped
	case statusID == 42 || strings.Contains(upper, "PICKED UP"):
		return models.ShipmentPickedUp, models.OrderShipped
	case strings.Contains(upper, "RTO DELIVERED"):
		return models.ShipmentRTODelivered, models.OrderReturned
	case strings.Contains(upper, "RTO"):
		return models.ShipmentRTOInitiated, models.OrderShipped
	case statusID == 8 || strings.Contains(upper, "CANCEL"):
		return models.ShipmentCancelled, models.OrderCancelled
	default:
		return models.ShipmentPickupAssigned, ""
	}
}

func calculatePackageDimensions(
	items []repository.AllocationRequestItem,
	orderItemByID map[uuid.UUID]models.OrderItem,
) (weightGrams int, lengthCm, breadthCm, heightCm float64) {
	for _, ai := range items {
		v := orderItemByID[ai.OrderItemID].Variant
		w := v.WeightGrams
		if w <= 0 {
			w = 250
		}
		weightGrams += w * ai.Quantity
		lengthCm = math.Max(lengthCm, maxFloat(v.LengthCm, 20))
		breadthCm = math.Max(breadthCm, maxFloat(v.BreadthCm, 15))
		heightCm += maxFloat(v.HeightCm, 5) * float64(ai.Quantity)
	}
	return weightGrams, lengthCm, breadthCm, heightCm
}

func cleanShiprocketPhone(raw string) string {
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, raw)
	if len(digits) > 10 {
		return digits[len(digits)-10:]
	}
	return digits
}

func defaultCountry(country string) string {
	if strings.TrimSpace(country) == "" {
		return "India"
	}
	return strings.TrimSpace(country)
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func maxFloat(v, fallback float64) float64 {
	if v > 0 {
		return v
	}
	return fallback
}

func splitFullName(full string) (string, string) {
	parts := strings.Fields(strings.TrimSpace(full))
	if len(parts) == 0 {
		return "Customer", ""
	}
	if len(parts) == 1 {
		return parts[0], ""
	}
	return parts[0], strings.Join(parts[1:], " ")
}

func mergeJSON(existing datatypes.JSON, key string, rawVal []byte) datatypes.JSON {
	m := make(map[string]json.RawMessage)
	if len(existing) > 0 {
		_ = json.Unmarshal(existing, &m)
	}
	m[key] = json.RawMessage(rawVal)
	out, _ := json.Marshal(m)
	return datatypes.JSON(out)
}
