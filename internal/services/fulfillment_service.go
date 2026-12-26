package services

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/repository"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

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

// FulfillOrder allocates nearest warehouse stock (if not already reserved at checkout),
// persists local Shipment rows, and dispatches Shiprocket order + AWB + label creation outside the DB transaction.
func (s *FulfillmentService) FulfillOrder(
	ctx context.Context,
	orderID uuid.UUID,
	destAddress models.Address,
) ([]models.Shipment, error) {
	// 1. Load order with items, variants, and buyer info
	var order models.Order
	if err := s.db.WithContext(ctx).
		Preload("User").
		Preload("OrderItems.Variant").
		First(&order, "id = ?", orderID).Error; err != nil {
		return nil, fmt.Errorf("load order: %w", err)
	}

	// Idempotency guard: if pending shipments were already created at checkout, reuse them
	var existing []models.Shipment
	if err := s.db.WithContext(ctx).
		Preload("Warehouse").
		Preload("Items.OrderItem.Variant").
		Where("order_id = ? AND is_reverse = ?", order.ID, false).
		Find(&existing).Error; err != nil {
		return nil, err
	}

	if len(existing) == 0 {
		// 2. Fallback: Reserve stock from nearest warehouse(s) if shipments were not pre-created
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

		// 3. Persist one pending Shipment per allocated warehouse inside a short DB transaction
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
					si := models.ShipmentItem{
						ShipmentID:  shipment.ID,
						OrderItemID: ai.OrderItemID,
						Quantity:    ai.Quantity,
					}
					if err := tx.Create(&si).Error; err != nil {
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

	// 4. Sync each shipment to Shiprocket OUTSIDE any DB transaction
	for i := range existing {
		if err := s.syncShipmentWithShiprocket(ctx, &order, destAddress, &existing[i], i+1); err != nil {
			return existing, fmt.Errorf("shiprocket sync failed for shipment %s: %w", existing[i].ID, err)
		}
	}

	return existing, nil
}

func (s *FulfillmentService) syncShipmentWithShiprocket(
	ctx context.Context,
	order *models.Order,
	dest models.Address,
	shipment *models.Shipment,
	splitSeq int,
) error {
	var srShipmentID int64

	// Step A: Create Shiprocket Order (skip if already created on an earlier attempt)
	if shipment.ExternalShipmentID == "" {
		if shipment.Warehouse.ShiprocketPickupLocation == "" {
			return fmt.Errorf("warehouse %s is missing ShiprocketPickupLocation", shipment.Warehouse.Code)
		}

		srOrderCode := fmt.Sprintf("%s-%d", order.OrderNumber, splitSeq)

		ist, _ := time.LoadLocation("Asia/Kolkata")
		orderDateIST := order.CreatedAt.In(ist).Format("2006-01-02 15:04")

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

		weightKg := math.Max(float64(shipment.WeightGrams)/1000.0, 0.05)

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
			BillingCountry:      dest.Country,
			BillingEmail:        order.User.Email,
			BillingPhone:        dest.Phone,
			ShippingIsBilling:   true,
			OrderItems:          srItems,
			PaymentMethod:       paymentMethod,
			SubTotal:            math.Round(subTotalINR*100) / 100,
			Length:              shipment.LengthCm,
			Breadth:             shipment.BreadthCm,
			Height:              shipment.HeightCm,
			Weight:              weightKg,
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

	// Step B: Assign Courier & Generate AWB (skip if AWB already exists)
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

	// Step C: Generate Printable Label PDF (skip if already generated)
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

	// Step D: Schedule Courier Pickup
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

// --- Helpers ---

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