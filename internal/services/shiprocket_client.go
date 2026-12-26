package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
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
	OrderID               string                `json:"order_id"`
	OrderDate             string                `json:"order_date"` // "YYYY-MM-DD HH:MM" IST
	PickupLocation        string                `json:"pickup_location"`
	BillingCustomerName   string                `json:"billing_customer_name"`
	BillingLastName       string                `json:"billing_last_name"`
	BillingAddress        string                `json:"billing_address"`
	BillingAddress2       string                `json:"billing_address_2,omitempty"`
	BillingCity           string                `json:"billing_city"`
	BillingPincode        string                `json:"billing_pincode"`
	BillingState          string                `json:"billing_state"`
	BillingCountry        string                `json:"billing_country"`
	BillingEmail          string                `json:"billing_email"`
	BillingPhone          string                `json:"billing_phone"`
	ShippingIsBilling     bool                  `json:"shipping_is_billing"`
	OrderItems            []ShiprocketOrderItem `json:"order_items"`
	PaymentMethod         string                `json:"payment_method"` // "Prepaid" or "COD"
	SubTotal              float64               `json:"sub_total"`      // INR
	Length                float64               `json:"length"`         // cm
	Breadth               float64               `json:"breadth"`        // cm
	Height                float64               `json:"height"`         // cm
	Weight                float64               `json:"weight"`         // kg (min 0.05)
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

// --- Auth Token Management ---

func (c *ShiprocketClient) getToken(ctx context.Context, forceRefresh bool) (string, error) {
	c.mu.RLock()
	if !forceRefresh && c.token != "" && time.Now().Before(c.tokenExpiry) {
		tok := c.token
		c.mu.RUnlock()
		return tok, nil
	}
	c.mu.RUnlock()

	c.mu.Lock()
	defer c.mu.Unlock()

	// Double-check after acquiring write lock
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
	// Shiprocket tokens last 10 days; refresh proactively after 9 days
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

	// Retry once on 401 with a freshly rotated token
	for attempt := 0; attempt < 2; attempt++ {
		token, err := c.getToken(ctx, attempt == 1)
		if err != nil {
			return nil, err
		}

		req, err := http.NewRequestWithContext(ctx, method, shiprocketBaseURL+path, bytes.NewReader(rawReq))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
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

	return nil, fmt.Errorf("shiprocket authentication failed after retry")
}

// --- Core Shipping Operations ---

// CreateAdhocOrder calls POST /orders/create/adhoc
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

// AssignAWB calls POST /courier/assign/awb (leave courierID = 0 to let Shiprocket auto-select best courier)
func (c *ShiprocketClient) AssignAWB(ctx context.Context, shipmentID int64, courierID int) (*ShiprocketAssignAWBResp, []byte, error) {
	payload := map[string]any{
		"shipment_id": shipmentID,
	}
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

// GenerateLabel calls POST /courier/generate/label
func (c *ShiprocketClient) GenerateLabel(ctx context.Context, shipmentID int64) (*ShiprocketLabelResp, error) {
	payload := map[string]any{
		"shipment_id": []int64{shipmentID},
	}
	var resp ShiprocketLabelResp
	if _, err := c.doJSON(ctx, http.MethodPost, "/courier/generate/label", payload, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// RequestPickup calls POST /courier/generate/pickup
func (c *ShiprocketClient) RequestPickup(ctx context.Context, shipmentID int64) error {
	payload := map[string]any{
		"shipment_id": []int64{shipmentID},
	}
	_, err := c.doJSON(ctx, http.MethodPost, "/courier/generate/pickup", payload, nil)
	return err
}