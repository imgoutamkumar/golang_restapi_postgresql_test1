package handlers

import (
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/utils"
	"gorm.io/gorm"
)

var (
	indianPinRegex   = regexp.MustCompile(`^[1-9]\d{5}$`)
	indianMobRegex   = regexp.MustCompile(`^[6-9]\d{9}$`)
)

type AddressHandler struct {
	db *gorm.DB
}

func NewAddressHandler(db *gorm.DB) *AddressHandler {
	return &AddressHandler{db: db}
}

type UpsertAddressRequest struct {
	FullName     string             `json:"full_name" binding:"required,min=2,max=100"`
	Phone        string             `json:"phone" binding:"required"`
	AltPhone     string             `json:"alt_phone"`
	AddressLine1 string             `json:"address_line1" binding:"required,min=5,max=255"`
	AddressLine2 string             `json:"address_line2" binding:"max=255"`
	Landmark     string             `json:"landmark" binding:"max=150"`
	City         string             `json:"city" binding:"required,min=2,max=100"`
	State        string             `json:"state" binding:"required,min=2,max=100"`
	Country      string             `json:"country"`
	Pincode      string             `json:"pincode" binding:"required"`
	AddressType  models.AddressType `json:"address_type" binding:"omitempty,oneof=home work other"`
	Latitude     *float64           `json:"latitude"`
	Longitude    *float64           `json:"longitude"`
	IsDefault    bool               `json:"is_default"`
}

func (h *AddressHandler) ListMyAddresses(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	var addresses []models.Address
	if err := h.db.WithContext(c.Request.Context()).
		Where("user_id = ?", *userID).
		Order("is_default DESC, updated_at DESC").
		Find(&addresses).Error; err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch addresses", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Addresses fetched", addresses)
}

func (h *AddressHandler) CreateAddress(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	var req UpsertAddressRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid address details", err.Error())
		return
	}

	phone, pin, err := validateIndianContact(req.Phone, req.Pincode)
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, err.Error(), nil)
		return
	}

	addrType := req.AddressType
	if addrType == "" {
		addrType = models.AddressHome
	}
	country := strings.TrimSpace(req.Country)
	if country == "" {
		country = "India"
	}

	var created models.Address
	err = h.db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var count int64
		_ = tx.Model(&models.Address{}).Where("user_id = ?", *userID).Count(&count).Error

		isDefault := req.IsDefault || count == 0
		if isDefault {
			if err := tx.Model(&models.Address{}).Where("user_id = ?", *userID).Update("is_default", false).Error; err != nil {
				return err
			}
		}

		created = models.Address{
			UserID:       *userID,
			FullName:     strings.TrimSpace(req.FullName),
			Phone:        phone,
			AltPhone:     strings.TrimSpace(req.AltPhone),
			AddressLine1: strings.TrimSpace(req.AddressLine1),
			AddressLine2: strings.TrimSpace(req.AddressLine2),
			Landmark:     strings.TrimSpace(req.Landmark),
			City:         strings.TrimSpace(req.City),
			State:        strings.TrimSpace(req.State),
			Country:      country,
			Pincode:      pin,
			AddressType:  addrType,
			Latitude:     req.Latitude,
			Longitude:    req.Longitude,
			IsDefault:    isDefault,
		}
		return tx.Create(&created).Error
	})
	if err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to save address", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusCreated, "Address saved", created)
}

func (h *AddressHandler) UpdateAddress(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	addrID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid address ID", nil)
		return
	}

	var req UpsertAddressRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid address details", err.Error())
		return
	}

	phone, pin, err := validateIndianContact(req.Phone, req.Pincode)
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, err.Error(), nil)
		return
	}

	err = h.db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var existing models.Address
		if err := tx.Where("id = ? AND user_id = ?", addrID, *userID).First(&existing).Error; err != nil {
			return err
		}

		if req.IsDefault {
			if err := tx.Model(&models.Address{}).Where("user_id = ? AND id <> ?", *userID, addrID).Update("is_default", false).Error; err != nil {
				return err
			}
		}

		updates := map[string]any{
			"full_name":     strings.TrimSpace(req.FullName),
			"phone":         phone,
			"alt_phone":     strings.TrimSpace(req.AltPhone),
			"address_line1": strings.TrimSpace(req.AddressLine1),
			"address_line2": strings.TrimSpace(req.AddressLine2),
			"landmark":      strings.TrimSpace(req.Landmark),
			"city":          strings.TrimSpace(req.City),
			"state":         strings.TrimSpace(req.State),
			"pincode":       pin,
			"latitude":      req.Latitude,
			"longitude":     req.Longitude,
			"is_default":    req.IsDefault || existing.IsDefault,
		}
		if req.AddressType != "" {
			updates["address_type"] = req.AddressType
		}
		if strings.TrimSpace(req.Country) != "" {
			updates["country"] = strings.TrimSpace(req.Country)
		}
		return tx.Model(&existing).Updates(updates).Error
	})

	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			utils.ResponseError(c, http.StatusNotFound, "Address not found", nil)
			return
		}
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to update address", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Address updated", nil)
}

func (h *AddressHandler) SetDefaultAddress(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	addrID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid address ID", nil)
		return
	}

	err = h.db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&models.Address{}).Where("id = ? AND user_id = ?", addrID, *userID).Update("is_default", true)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return tx.Model(&models.Address{}).Where("user_id = ? AND id <> ?", *userID, addrID).Update("is_default", false).Error
	})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			utils.ResponseError(c, http.StatusNotFound, "Address not found", nil)
			return
		}
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to set default address", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Default address updated", nil)
}

func (h *AddressHandler) DeleteAddress(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil || userID == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	addrID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid address ID", nil)
		return
	}

	err = h.db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var addr models.Address
		if err := tx.Where("id = ? AND user_id = ?", addrID, *userID).First(&addr).Error; err != nil {
			return err
		}
		if err := tx.Delete(&addr).Error; err != nil {
			return err
		}
		// Promote the newest remaining address if the default was deleted
		if addr.IsDefault {
			var next models.Address
			if err := tx.Where("user_id = ?", *userID).Order("updated_at DESC").First(&next).Error; err == nil {
				_ = tx.Model(&next).Update("is_default", true).Error
			}
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			utils.ResponseError(c, http.StatusNotFound, "Address not found", nil)
			return
		}
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to delete address", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Address deleted", nil)
}

func validateIndianContact(rawPhone, rawPin string) (string, string, error) {
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, rawPhone)
	if len(digits) == 12 && strings.HasPrefix(digits, "91") {
		digits = digits[2:]
	} else if len(digits) == 11 && strings.HasPrefix(digits, "0") {
		digits = digits[1:]
	}
	if !indianMobRegex.MatchString(digits) {
		return "", "", errors.New("enter a valid 10-digit Indian mobile number")
	}

	pin := strings.TrimSpace(rawPin)
	if !indianPinRegex.MatchString(pin) {
		return "", "", errors.New("enter a valid 6-digit Indian pincode")
	}
	return digits, pin, nil
}