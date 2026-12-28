package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
)

type PickupManifestStatus string

const (
	ManifestDraft        PickupManifestStatus = "draft"
	ManifestScheduled    PickupManifestStatus = "scheduled"
	ManifestRiderArrived PickupManifestStatus = "rider_arrived"
	ManifestHandedOver   PickupManifestStatus = "handed_over"
	ManifestCancelled    PickupManifestStatus = "cancelled"
)

type NDRAction string

const (
	NDRActionPending        NDRAction = "pending"
	NDRActionReattempt      NDRAction = "reattempt"
	NDRActionAddressUpdated NDRAction = "address_updated"
	NDRActionPhoneUpdated   NDRAction = "phone_updated"
	NDRActionRTOApproved    NDRAction = "rto_approved"
)

type CODRemittanceStatus string

const (
	CODRemittancePending  CODRemittanceStatus = "pending"
	CODRemittanceRemitted CODRemittanceStatus = "remitted"
	CODRemittanceDisputed CODRemittanceStatus = "disputed"
)

type PickupManifest struct {
	ID                  uuid.UUID            `gorm:"column:id;type:uuid;default:gen_random_uuid();primaryKey"`
	WarehouseID         uuid.UUID            `gorm:"column:warehouse_id;type:uuid;not null"`
	ManifestNumber      string               `gorm:"column:manifest_number;type:varchar(50);uniqueIndex;not null"`
	Provider            string               `gorm:"column:provider;type:varchar(50);not null;default:'shiprocket'"`
	ProviderManifestID  *string              `gorm:"column:provider_manifest_id;type:varchar(100)"`
	CourierCompanyID    *string              `gorm:"column:courier_company_id;type:varchar(50)"`
	CourierName         *string              `gorm:"column:courier_name;type:varchar(100)"`
	ScheduledDate       time.Time            `gorm:"column:scheduled_date;type:date;not null"`
	PickupSlot          *string              `gorm:"column:pickup_slot;type:varchar(50)"`
	Status              PickupManifestStatus `gorm:"column:status;type:varchar(25);not null;default:'draft';index"`
	ParcelCount         int                  `gorm:"column:parcel_count;not null;default:0;check:parcel_count >= 0"`
	TotalWeightGrams    int                  `gorm:"column:total_weight_grams;not null;default:0;check:total_weight_grams >= 0"`
	RiderName           *string              `gorm:"column:rider_name;type:varchar(100)"`
	RiderPhoneMasked    *string              `gorm:"column:rider_phone_masked;type:varchar(30)"`
	RiderPhoneEncrypted *string              `gorm:"column:rider_phone_encrypted;type:text" json:"-"`
	HandoverOTPHash     *string              `gorm:"column:handover_otp_hash;type:varchar(255)" json:"-"`
	ManifestURL         *string              `gorm:"column:manifest_url;type:text"`
	SignedManifestURL   *string              `gorm:"column:signed_manifest_url;type:text"`
	HandedOverBy        *uuid.UUID           `gorm:"column:handed_over_by;type:uuid"`
	HandedOverAt        *time.Time           `gorm:"column:handed_over_at;type:timestamptz"`
	Notes               *string              `gorm:"column:notes;type:text"`
	CreatedAt           time.Time            `gorm:"column:created_at;type:timestamptz;not null;default:now()"`
	UpdatedAt           time.Time            `gorm:"column:updated_at;type:timestamptz;not null;default:now()"`

	Warehouse        Warehouse `gorm:"foreignKey:WarehouseID;constraint:OnDelete:RESTRICT"`
	HandedOverByUser *User     `gorm:"foreignKey:HandedOverBy;constraint:OnDelete:RESTRICT"`
}

type NDRCase struct {
	ID                uuid.UUID      `gorm:"column:id;type:uuid;default:gen_random_uuid();primaryKey"`
	ShipmentID        uuid.UUID      `gorm:"column:shipment_id;type:uuid;not null;index"`
	AttemptNumber     int16          `gorm:"column:attempt_number;type:smallint;not null;check:attempt_number > 0"`
	ReasonCode        *string        `gorm:"column:reason_code;type:varchar(50)"`
	ReasonDescription string         `gorm:"column:reason_description;type:text;not null"`
	ActionTaken       NDRAction      `gorm:"column:action_taken;type:varchar(30);not null;default:'pending'"`
	RescheduledDate   *time.Time     `gorm:"column:rescheduled_date;type:date"`
	CustomerResponse  *string        `gorm:"column:customer_response;type:text"`
	RawPayload        datatypes.JSON `gorm:"column:raw_payload;type:jsonb;not null;default:'{}'"`
	ResolvedAt        *time.Time     `gorm:"column:resolved_at;type:timestamptz"`
	CreatedAt         time.Time      `gorm:"column:created_at;type:timestamptz;not null;default:now()"`
	UpdatedAt         time.Time      `gorm:"column:updated_at;type:timestamptz;not null;default:now()"`

	Shipment Shipment `gorm:"foreignKey:ShipmentID;constraint:OnDelete:RESTRICT"`
}

func (NDRCase) TableName() string { return "ndr_cases" }

type CODRemittance struct {
	ID            uuid.UUID           `gorm:"column:id;type:uuid;default:gen_random_uuid();primaryKey"`
	Provider      string              `gorm:"column:provider;type:varchar(50);not null;default:'shiprocket'"`
	RemittanceRef string              `gorm:"column:remittance_ref;type:varchar(100);uniqueIndex;not null"`
	ShipmentID    uuid.UUID           `gorm:"column:shipment_id;type:uuid;not null"`
	OrderID       uuid.UUID           `gorm:"column:order_id;type:uuid;not null;index"`
	CODCollected  int64               `gorm:"column:cod_collected;not null;check:cod_collected >= 0"` // Paise
	CourierFee    int64               `gorm:"column:courier_fee;not null;default:0;check:courier_fee >= 0"`
	NetRemitted   int64               `gorm:"column:net_remitted;not null;check:net_remitted >= 0"`
	Status        CODRemittanceStatus `gorm:"column:status;type:varchar(20);not null;default:'pending';index"`
	RemittedAt    *time.Time          `gorm:"column:remitted_at;type:timestamptz"`
	CreatedAt     time.Time           `gorm:"column:created_at;type:timestamptz;not null;default:now()"`

	Shipment Shipment `gorm:"foreignKey:ShipmentID;constraint:OnDelete:RESTRICT"`
	Order    Order    `gorm:"foreignKey:OrderID;constraint:OnDelete:RESTRICT"`
}

func (CODRemittance) TableName() string { return "cod_remittances" }