package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

const shiprocketBaseURL = "https://apiv2.shiprocket.in/v1/external"

type ShiprocketClient struct {
	email      string
	password   string
	httpClient *http.Client

	mu          sync.RWMutex
	token       string
	tokenExpiry time.Time
}

func NewShiprocketClient(email, password string) *ShiprocketClient {
	return &ShiprocketClient{
		email:    email,
		password: password,
		httpClient: &http.Client{
			Timeout: 20 * time.Second,
		},
	}
}

func (c *ShiprocketClient) IsConfigured() bool {
	return c.email != "" && c.password != ""
}

// --- Request / Response DTOs ---

type ShiprocketOrderItem struct {
	Name         string  `json:"name"`
	SKU          string  `json:"sku"`
	Units        int     `json:"units"`
	SellingPrice float64 `json:"selling_price"` // INR
	Discount     float64 `json:"discount,omitempty"`
	Tax          float64 `json:"tax,omitempty"`
	HSN          string  `json:"hsn,omitempty"`
}

type ShiprocketCreateOrderReq struct {
	OrderID             string                `json:"order_id"`
	OrderDate           string                `json:"order_date"` // "YYYY-MM-DD HH:MM" IST
	PickupLocation      string                `json:"pickup_location"`
	BillingCustomerName string                `json:"billing_customer_name"`
	BillingLastName     string                `json:"billing_last_name"`
	BillingAddress      string                `json:"billing_address"`
	BillingAddress2     string                `json:"billing_address_2,omitempty"`
	BillingCity         string                `json:"billing_city"`
	BillingPincode      string                `json:"billing_pincode"`
	BillingState        string                `json:"billing_state"`
	BillingCountry      string                `json:"billing_country"`
	BillingEmail        string                `json:"billing_email"`
	BillingPhone        string                `json:"billing_phone"`
	ShippingIsBilling   bool                  `json:"shipping_is_billing"`
	OrderItems          []ShiprocketOrderItem `json:"order_items"`
	PaymentMethod       string                `json:"payment_method"` // "Prepaid" or "COD"
	SubTotal            float64               `json:"sub_total"`      // INR
	Length              float64               `json:"length"`         // cm
	Breadth             float64               `json:"breadth"`        // cm
	Height              float64               `json:"height"`         // cm
	Weight              float64               `json:"weight"`         // kg (min 0.05)
}

type ShiprocketReturnOrderReq struct {
	OrderID              string                `json:"order_id"`
	OrderDate            string                `json:"order_date"`
	PickupCustomerName   string                `json:"pickup_customer_name"`
	PickupLastName       string                `json:"pickup_last_name"`
	PickupAddress        string                `json:"pickup_address"`
	PickupAddress2       string                `json:"pickup_address_2,omitempty"`
	PickupCity           string                `json:"pickup_city"`
	PickupState          string                `json:"pickup_state"`
	PickupCountry        string                `json:"pickup_country"`
	PickupPincode        string                `json:"pickup_pincode"`
	PickupEmail          string                `json:"pickup_email"`
	PickupPhone          string                `json:"pickup_phone"`
	ShippingCustomerName string                `json:"shipping_customer_name"`
	ShippingAddress      string                `json:"shipping_address"`
	ShippingCity         string                `json:"shipping_city"`
	ShippingCountry      string                `json:"shipping_country"`
	ShippingPincode      string                `json:"shipping_pincode"`
	ShippingState        string                `json:"shipping_state"`
	ShippingEmail        string                `json:"shipping_email"`
	ShippingPhone        string                `json:"shipping_phone"`
	OrderItems           []ShiprocketOrderItem `json:"order_items"`
	PaymentMethod        string                `json:"payment_method"` // "Prepaid"
	SubTotal             float64               `json:"sub_total"`
	Length               float64               `json:"length"`
	Breadth              float64               `json:"breadth"`
	Height               float64               `json:"height"`
	Weight               float64               `json:"weight"`
}

type ShiprocketCreateOrderResp struct {
	OrderID    int64  `json:"order_id"`
	ShipmentID int64  `json:"shipment_id"`
	Status     string `json:"status"`
	StatusCode int    `json:"status_code"`
}

type ShiprocketAssignAWBResp struct {
	AWBAssignStatus int `json:"awb_assign_status"`
	Response        struct {
		Data struct {
			CourierCompanyID int    `json:"courier_company_id"`
			AWBCode          string `json:"awb_code"`
			CourierName      string `json:"courier_name"`
			RoutingCode      string `json:"routing_code"`
		} `json:"data"`
	} `json:"response"`
}

type ShiprocketLabelResp struct {
	LabelCreated int    `json:"label_created"`
	LabelURL     string `json:"label_url"`
	Response     string `json:"response"`
}

type ShiprocketTrackingActivity struct {
	Date          string `json:"date"`
	Status        string `json:"status"`
	Activity      string `json:"activity"`
	Location      string `json:"location"`
	SrStatus      string `json:"sr-status"`
	SrStatusLabel string `json:"sr-status-label"`
}

type ShiprocketTrackResp struct {
	TrackingData struct {
		TrackStatus   int `json:"track_status"`
		ShipmentTrack []struct {
			AWBCode       string `json:"awb_code"`
			CurrentStatus string `json:"current_status"`
			CourierName   string `json:"courier_name"`
			EDD           string `json:"edd"`
			DeliveredDate string `json:"delivered_date"`
		} `json:"shipment_track"`
		ShipmentTrackActivities []ShiprocketTrackingActivity `json:"shipment_track_activities"`
		TrackURL                string                       `json:"track_url"`
	} `json:"tracking_data"`
}

type ServiceabilityResult struct {
	Serviceable    bool    `json:"serviceable"`
	CODAvailable   bool    `json:"cod_available"`
	EstimatedDays  string  `json:"estimated_days"`
	CheapestRate   float64 `json:"cheapest_rate"`
	BestCourier    string  `json:"best_courier"`
	DeliveryPincode string `json:"delivery_pincode"`
}

// --- Auth Token Management ---

func (c *ShiprocketClient) getToken(ctx context.Context, forceRefresh bool) (string, error) {
	if !c.IsConfigured() {
		return "", errors.New("shiprocket credentials are not configured")
	}

	c.mu.RLock()
	if !forceRefresh && c.token != "" && time.Now().Before(c.tokenExpiry) {
		tok := c.token
		c.mu.RUnlock()
		return tok, nil
	}
	c.mu.RUnlock()

	c.mu.Lock()
	defer c.mu.Unlock()

	if !forceRefresh && c.token != "" && time.Now().Before(c.tokenExpiry) {
		return c.token, nil
	}

	payload, _ := json.Marshal(map[string]string{
		"email":    c.email,
		"password": c.password,
	})

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, shiprocketBaseURL+"/auth/login", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("shiprocket login request failed: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("shiprocket login failed (%d): %s", resp.StatusCode, string(body))
	}

	var parsed struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || parsed.Token == "" {
		return "", fmt.Errorf("invalid shiprocket login response: %s", string(body))
	}

	c.token = parsed.Token
	c.tokenExpiry = time.Now().Add(9 * 24 * time.Hour)
	return c.token, nil
}

func (c *ShiprocketClient) doJSON(ctx context.Context, method, path string, reqBody any, out any) ([]byte, error) {
	var rawReq []byte
	if reqBody != nil {
		var err error
		rawReq, err = json.Marshal(reqBody)
		if err != nil {
			return nil, err
		}
	}

	for attempt := 0; attempt < 2; attempt++ {
		token, err := c.getToken(ctx, attempt == 1)
		if err != nil {
			return nil, err
		}

		var bodyReader io.Reader
		if len(rawReq) > 0 {
			bodyReader = bytes.NewReader(rawReq)
		}

		req, err := http.NewRequestWithContext(ctx, method, shiprocketBaseURL+path, bodyReader)
		if err != nil {
			return nil, err
		}
		if len(rawReq) > 0 {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("Authorization", "Bearer "+token)

		resp, err := c.httpClient.Do(req)
		if err != nil {
			return nil, err
		}

		rawResp, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}

		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return rawResp, fmt.Errorf("shiprocket %s %s failed (%d): %s", method, path, resp.StatusCode, string(rawResp))
		}

		if out != nil {
			if err := json.Unmarshal(rawResp, out); err != nil {
				return rawResp, fmt.Errorf("decode shiprocket response: %w", err)
			}
		}
		return rawResp, nil
	}

	return nil, errors.New("shiprocket authentication failed after retry")
}

// --- Core Shipping Operations ---

func (c *ShiprocketClient) CreateAdhocOrder(ctx context.Context, req ShiprocketCreateOrderReq) (*ShiprocketCreateOrderResp, []byte, error) {
	var resp ShiprocketCreateOrderResp
	raw, err := c.doJSON(ctx, http.MethodPost, "/orders/create/adhoc", req, &resp)
	if err != nil {
		return nil, raw, err
	}
	if resp.ShipmentID == 0 {
		return nil, raw, fmt.Errorf("shiprocket returned empty shipment_id: %s", string(raw))
	}
	return &resp, raw, nil
}

func (c *ShiprocketClient) CreateReverseOrder(ctx context.Context, req ShiprocketReturnOrderReq) (*ShiprocketCreateOrderResp, []byte, error) {
	var resp ShiprocketCreateOrderResp
	raw, err := c.doJSON(ctx, http.MethodPost, "/orders/create/return", req, &resp)
	if err != nil {
		return nil, raw, err
	}
	if resp.ShipmentID == 0 {
		return nil, raw, fmt.Errorf("shiprocket reverse order returned empty shipment_id: %s", string(raw))
	}
	return &resp, raw, nil
}

func (c *ShiprocketClient) AssignAWB(ctx context.Context, shipmentID int64, courierID int) (*ShiprocketAssignAWBResp, []byte, error) {
	payload := map[string]any{"shipment_id": shipmentID}
	if courierID > 0 {
		payload["courier_id"] = courierID
	}

	var resp ShiprocketAssignAWBResp
	raw, err := c.doJSON(ctx, http.MethodPost, "/courier/assign/awb", payload, &resp)
	if err != nil {
		return nil, raw, err
	}
	if resp.AWBAssignStatus != 1 || resp.Response.Data.AWBCode == "" {
		return nil, raw, fmt.Errorf("shiprocket AWB assignment unsuccessful: %s", string(raw))
	}
	return &resp, raw, nil
}

func (c *ShiprocketClient) GenerateLabel(ctx context.Context, shipmentID int64) (*ShiprocketLabelResp, error) {
	var resp ShiprocketLabelResp
	if _, err := c.doJSON(ctx, http.MethodPost, "/courier/generate/label", map[string]any{
		"shipment_id": []int64{shipmentID},
	}, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *ShiprocketClient) RequestPickup(ctx context.Context, shipmentID int64) error {
	_, err := c.doJSON(ctx, http.MethodPost, "/courier/generate/pickup", map[string]any{
		"shipment_id": []int64{shipmentID},
	}, nil)
	return err
}

// CancelOrder cancels one or more Shiprocket orders prior to courier pickup.
func (c *ShiprocketClient) CancelOrder(ctx context.Context, srOrderIDs []int64) error {
	if len(srOrderIDs) == 0 {
		return nil
	}
	_, err := c.doJSON(ctx, http.MethodPost, "/orders/cancel", map[string]any{
		"ids": srOrderIDs,
	}, nil)
	return err
}

// TrackByAWB fetches live scan history (used for fallback polling & Admin "Sync Status").
func (c *ShiprocketClient) TrackByAWB(ctx context.Context, awb string) (*ShiprocketTrackResp, []byte, error) {
	var resp ShiprocketTrackResp
	raw, err := c.doJSON(ctx, http.MethodGet, "/courier/track/awb/"+url.PathEscape(awb), nil, &resp)
	if err != nil {
		return nil, raw, err
	}
	return &resp, raw, nil
}

// CheckServiceability checks pincode delivery availability, COD support, and ETA for Checkout/Product Details.
func (c *ShiprocketClient) CheckServiceability(ctx context.Context, pickupPin, deliveryPin string, weightKg float64, cod bool) (*ServiceabilityResult, error) {
	if weightKg < 0.05 {
		weightKg = 0.25
	}
	codFlag := "0"
	if cod {
		codFlag = "1"
	}

	q := url.Values{}
	q.Set("pickup_postcode", pickupPin)
	q.Set("delivery_postcode", deliveryPin)
	q.Set("weight", strconv.FormatFloat(weightKg, 'f', 2, 64))
	q.Set("cod", codFlag)

	var rawResp struct {
		Status int `json:"status"`
		Data   struct {
			AvailableCourierCompanies []struct {
				CourierName           string  `json:"courier_name"`
				Rate                  float64 `json:"rate"`
				EstimatedDeliveryDays string  `json:"estimated_delivery_days"`
				COD                   int     `json:"cod"`
			} `json:"available_courier_companies"`
		} `json:"data"`
	}

	if _, err := c.doJSON(ctx, http.MethodGet, "/courier/serviceability/?"+q.Encode(), nil, &rawResp); err != nil {
		return nil, err
	}

	couriers := rawResp.Data.AvailableCourierCompanies
	if len(couriers) == 0 {
		return &ServiceabilityResult{
			Serviceable:     false,
			DeliveryPincode: deliveryPin,
		}, nil
	}

	best := couriers[0]
	codOK := false
	for _, co := range couriers {
		if co.COD == 1 {
			codOK = true
		}
		if co.Rate > 0 && (best.Rate == 0 || co.Rate < best.Rate) {
			best = co
		}
	}

	return &ServiceabilityResult{
		Serviceable:     true,
		CODAvailable:    codOK,
		EstimatedDays:   best.EstimatedDeliveryDays,
		CheapestRate:    best.Rate,
		BestCourier:     best.CourierName,
		DeliveryPincode: deliveryPin,
	}, nil
}