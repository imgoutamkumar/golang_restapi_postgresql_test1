package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Role struct {
	ID        uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	Name      string    `gorm:"type:varchar(50);uniqueIndex;not null"`
	CreatedAt time.Time `gorm:"autoCreateTime"`
}

type User struct {
	ID          uuid.UUID  `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	Fullname    string     `gorm:"type:varchar(100);not null"`
	Username    string     `gorm:"type:varchar(50);not null"`
	Gender      string     `gorm:"type:varchar(20);not null"`
	DateOfBirth *time.Time `gorm:"type:date"`

	// Auth & Contact
	Email           string     `gorm:"type:varchar(100);not null"`
	Phone           *string    `gorm:"type:varchar(20)"`
	Password        string     `gorm:"type:varchar(255);not null" json:"-"`
	AvatarURL       *string    `gorm:"type:text"`
	EmailVerified   bool       `gorm:"not null;default:false"`
	EmailVerifiedAt *time.Time `gorm:"type:timestamptz"`
	PhoneVerified   bool       `gorm:"not null;default:false"`
	PhoneVerifiedAt *time.Time `gorm:"type:timestamptz"`

	// Security & Session Control
	IsActive     bool       `gorm:"not null;default:true"`
	TokenVersion int        `gorm:"not null;default:1"`
	LastLogin    *time.Time `gorm:"type:timestamptz"`

	// RBAC
	RoleID uuid.UUID `gorm:"type:uuid;not null;index"`

	CreatedAt time.Time      `gorm:"autoCreateTime"`
	UpdatedAt time.Time      `gorm:"autoUpdateTime"`
	DeletedAt gorm.DeletedAt `gorm:"index"`

	Role   Role    `gorm:"foreignKey:RoleID;constraint:OnDelete:RESTRICT"`
	Orders []Order `gorm:"foreignKey:UserID;constraint:OnDelete:RESTRICT"`
}

type PasswordReset struct {
	ID           uuid.UUID  `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	UserID       uuid.UUID  `gorm:"type:uuid;not null;index"`
	OTPHash      string     `gorm:"type:varchar(255);not null"`
	AttemptCount int        `gorm:"not null;default:0"`
	ExpiresAt    time.Time  `gorm:"not null;index"`
	LockedAt     *time.Time `gorm:"type:timestamptz"`
	CreatedAt    time.Time  `gorm:"autoCreateTime"`

	User User `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE"`
}
