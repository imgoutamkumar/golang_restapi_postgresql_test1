package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
)

type OTPChannel string

const (
	OTPChannelSMS      OTPChannel = "sms"
	OTPChannelWhatsApp OTPChannel = "whatsapp"
	OTPChannelEmail    OTPChannel = "email"
)

type OTPPurpose string

const (
	OTPPurposePhoneSignup       OTPPurpose = "phone_signup"
	OTPPurposePhoneLogin        OTPPurpose = "phone_login"
	OTPPurposePhoneVerify       OTPPurpose = "phone_verify"
	OTPPurposeEmailVerify       OTPPurpose = "email_verify"
	OTPPurposeCODConfirm        OTPPurpose = "cod_confirm"
	OTPPurposeDeliveryPOD       OTPPurpose = "delivery_pod"
	OTPPurposeWarehouseHandover OTPPurpose = "warehouse_handover"
	OTPPurposePasswordReset     OTPPurpose = "password_reset"
)

type MFAMethod string

const (
	MFAMethodTOTP MFAMethod = "totp"
)

type OTPVerification struct {
	ID            uuid.UUID  `gorm:"column:id;type:uuid;default:gen_random_uuid();primaryKey"`
	UserID        *uuid.UUID `gorm:"column:user_id;type:uuid"`
	Channel       OTPChannel `gorm:"column:channel;type:varchar(20);not null"`
	Purpose       OTPPurpose `gorm:"column:purpose;type:varchar(40);not null"`
	TargetHash    string     `gorm:"column:target_hash;type:varchar(64);not null"`
	TargetMasked  string     `gorm:"column:target_masked;type:varchar(100);not null"`
	OTPHash       string     `gorm:"column:otp_hash;type:varchar(255);not null" json:"-"`
	ReferenceType *string    `gorm:"column:reference_type;type:varchar(40)"`
	ReferenceID   *uuid.UUID `gorm:"column:reference_id;type:uuid"`
	AttemptCount  int        `gorm:"column:attempt_count;not null;default:0"`
	MaxAttempts   int        `gorm:"column:max_attempts;not null;default:5"`
	ExpiresAt     time.Time  `gorm:"column:expires_at;type:timestamptz;not null;index"`
	VerifiedAt    *time.Time `gorm:"column:verified_at;type:timestamptz"`
	LockedAt      *time.Time `gorm:"column:locked_at;type:timestamptz"`
	IPAddress     *string    `gorm:"column:ip_address;type:inet"`
	CreatedAt     time.Time  `gorm:"column:created_at;type:timestamptz;not null;default:now()"`

	User *User `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE"`
}

func (OTPVerification) TableName() string { return "otp_verifications" }

type UserSession struct {
	ID               uuid.UUID  `gorm:"column:id;type:uuid;default:gen_random_uuid();primaryKey"`
	UserID           uuid.UUID  `gorm:"column:user_id;type:uuid;not null;index"`
	RefreshTokenHash string     `gorm:"column:refresh_token_hash;type:varchar(64);uniqueIndex;not null" json:"-"`
	DeviceID         *string    `gorm:"column:device_id;type:varchar(100)"`
	DeviceName       *string    `gorm:"column:device_name;type:varchar(150)"`
	UserAgent        *string    `gorm:"column:user_agent;type:text"`
	IPAddress        *string    `gorm:"column:ip_address;type:inet"`
	ExpiresAt        time.Time  `gorm:"column:expires_at;type:timestamptz;not null;index"`
	RevokedAt        *time.Time `gorm:"column:revoked_at;type:timestamptz"`
	ReplacedByID     *uuid.UUID `gorm:"column:replaced_by_id;type:uuid"`
	LastUsedAt       *time.Time `gorm:"column:last_used_at;type:timestamptz"`
	CreatedAt        time.Time  `gorm:"column:created_at;type:timestamptz;not null;default:now()"`

	User       User         `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE"`
	ReplacedBy *UserSession `gorm:"foreignKey:ReplacedByID;constraint:OnDelete:SET NULL"`
}

type UserMFADevice struct {
	ID                  uuid.UUID      `gorm:"column:id;type:uuid;default:gen_random_uuid();primaryKey"`
	UserID              uuid.UUID      `gorm:"column:user_id;type:uuid;not null"`
	Method              MFAMethod      `gorm:"column:method;type:varchar(20);not null;default:'totp'"`
	SecretEncrypted     string         `gorm:"column:secret_encrypted;type:text;not null" json:"-"`
	RecoveryCodesHashes datatypes.JSON `gorm:"column:recovery_codes_hashes;type:jsonb;not null;default:'[]'" json:"-"`
	IsEnabled           bool           `gorm:"column:is_enabled;not null;default:false"`
	VerifiedAt          *time.Time     `gorm:"column:verified_at;type:timestamptz"`
	CreatedAt           time.Time      `gorm:"column:created_at;type:timestamptz;not null;default:now()"`
	UpdatedAt           time.Time      `gorm:"column:updated_at;type:timestamptz;not null;default:now()"`

	User User `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE"`
}

func (UserMFADevice) TableName() string { return "user_mfa_devices" }