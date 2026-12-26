package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type AddressType string

const (
	AddressHome  AddressType = "home"
	AddressWork  AddressType = "work"
	AddressOther AddressType = "other"
)

type Address struct {
	ID           uuid.UUID   `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	UserID       uuid.UUID   `gorm:"type:uuid;not null;index"`
	FullName     string      `gorm:"type:varchar(100);not null"`
	Phone        string      `gorm:"type:varchar(20);not null"`
	AltPhone     string      `gorm:"type:varchar(20)"`
	AddressLine1 string      `gorm:"type:varchar(255);not null"`
	AddressLine2 string      `gorm:"type:varchar(255)"`
	Landmark     string      `gorm:"type:varchar(150)"`
	City         string      `gorm:"type:varchar(100);not null"`
	State        string      `gorm:"type:varchar(100);not null"`
	Country      string      `gorm:"type:varchar(100);not null;default:'India'"`
	Pincode      string      `gorm:"type:varchar(15);not null;index"` // Crucial for Shiprocket serviceability check
	AddressType  AddressType `gorm:"type:varchar(20);not null;default:'home'"`
	Latitude     *float64    `gorm:"type:numeric(10,7)"`
	Longitude    *float64    `gorm:"type:numeric(10,7)"`
	IsDefault    bool        `gorm:"default:false;index"`

	CreatedAt time.Time      `gorm:"autoCreateTime"`
	UpdatedAt time.Time      `gorm:"autoUpdateTime"`
	DeletedAt gorm.DeletedAt `gorm:"index"`

	User User `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE"`
}