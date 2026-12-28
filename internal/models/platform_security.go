package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
)

type OutboxStatus string

const (
	OutboxPending    OutboxStatus = "pending"
	OutboxProcessing OutboxStatus = "processing"
	OutboxSent       OutboxStatus = "sent"
	OutboxFailed     OutboxStatus = "failed"
	OutboxDead       OutboxStatus = "dead"
)

type NotificationChannel string

const (
	NotifyInApp    NotificationChannel = "in_app"
	NotifyEmail    NotificationChannel = "email"
	NotifySMS      NotificationChannel = "sms"
	NotifyWhatsApp NotificationChannel = "whatsapp"
	NotifyPush     NotificationChannel = "push"
)

type NotificationStatus string

const (
	NotificationQueued NotificationStatus = "queued"
	NotificationSent   NotificationStatus = "sent"
	NotificationFailed NotificationStatus = "failed"
	NotificationRead   NotificationStatus = "read"
)

type OutboxEvent struct {
	ID            uuid.UUID      `gorm:"column:id;type:uuid;default:gen_random_uuid();primaryKey"`
	AggregateType string         `gorm:"column:aggregate_type;type:varchar(50);not null"`
	AggregateID   uuid.UUID      `gorm:"column:aggregate_id;type:uuid;not null"`
	EventType     string         `gorm:"column:event_type;type:varchar(100);not null"`
	Payload       datatypes.JSON `gorm:"column:payload;type:jsonb;not null"`
	Status        OutboxStatus   `gorm:"column:status;type:varchar(20);not null;default:'pending'"`
	Attempts      int            `gorm:"column:attempts;not null;default:0"`
	MaxAttempts   int            `gorm:"column:max_attempts;not null;default:5"`
	NextRetryAt   time.Time      `gorm:"column:next_retry_at;type:timestamptz;not null;default:now()"`
	LockedAt      *time.Time     `gorm:"column:locked_at;type:timestamptz"`
	LastError     *string        `gorm:"column:last_error;type:text"`
	SentAt        *time.Time     `gorm:"column:sent_at;type:timestamptz"`
	CreatedAt     time.Time      `gorm:"column:created_at;type:timestamptz;not null;default:now()"`
}

type IdempotencyKey struct {
	ID             uuid.UUID      `gorm:"column:id;type:uuid;default:gen_random_uuid();primaryKey"`
	IdempotencyKey string         `gorm:"column:idempotency_key;type:varchar(120);not null"`
	UserID         *uuid.UUID     `gorm:"column:user_id;type:uuid"`
	Method         string         `gorm:"column:method;type:varchar(10);not null"`
	Path           string         `gorm:"column:path;type:varchar(255);not null"`
	RequestHash    string         `gorm:"column:request_hash;type:varchar(64);not null"`
	StatusCode     *int           `gorm:"column:status_code"`
	ResponseBody   datatypes.JSON `gorm:"column:response_body;type:jsonb"`
	LockedUntil    *time.Time     `gorm:"column:locked_until;type:timestamptz"`
	ExpiresAt      time.Time      `gorm:"column:expires_at;type:timestamptz;not null;index"`
	CreatedAt      time.Time      `gorm:"column:created_at;type:timestamptz;not null;default:now()"`

	User *User `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE"`
}

type AuditLog struct {
	ID         uuid.UUID      `gorm:"column:id;type:uuid;default:gen_random_uuid();primaryKey"`
	ActorID    *uuid.UUID     `gorm:"column:actor_id;type:uuid"`
	ActorRole  *string        `gorm:"column:actor_role;type:varchar(50)"`
	Action     string         `gorm:"column:action;type:varchar(100);not null"`
	EntityType string         `gorm:"column:entity_type;type:varchar(50);not null"`
	EntityID   *uuid.UUID     `gorm:"column:entity_id;type:uuid"`
	OldState   datatypes.JSON `gorm:"column:old_state;type:jsonb"`
	NewState   datatypes.JSON `gorm:"column:new_state;type:jsonb"`
	IPAddress  *string        `gorm:"column:ip_address;type:inet"`
	UserAgent  *string        `gorm:"column:user_agent;type:text"`
	RequestID  *string        `gorm:"column:request_id;type:varchar(100)"`
	CreatedAt  time.Time      `gorm:"column:created_at;type:timestamptz;not null;default:now()"`

	Actor *User `gorm:"foreignKey:ActorID;constraint:OnDelete:SET NULL"`
}

type Notification struct {
	ID        uuid.UUID           `gorm:"column:id;type:uuid;default:gen_random_uuid();primaryKey"`
	UserID    uuid.UUID           `gorm:"column:user_id;type:uuid;not null"`
	Channel   NotificationChannel `gorm:"column:channel;type:varchar(20);not null;default:'in_app'"`
	EventType *string             `gorm:"column:event_type;type:varchar(80)"`
	Title     *string             `gorm:"column:title;type:varchar(255)"`
	Message   string              `gorm:"column:message;type:text;not null"`
	Metadata  datatypes.JSON      `gorm:"column:metadata;type:jsonb;not null;default:'{}'"`
	Status    NotificationStatus  `gorm:"column:status;type:varchar(20);not null;default:'queued'"`
	IsRead    bool                `gorm:"column:is_read;not null;default:false"`
	SentAt    *time.Time          `gorm:"column:sent_at;type:timestamptz"`
	ReadAt    *time.Time          `gorm:"column:read_at;type:timestamptz"`
	CreatedAt time.Time           `gorm:"column:created_at;type:timestamptz;not null;default:now()"`

	User User `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE"`
}

type AppConfig struct {
	Key         string         `gorm:"column:key;type:varchar(100);primaryKey"`
	Value       datatypes.JSON `gorm:"column:value;type:jsonb;not null"`
	Description *string        `gorm:"column:description;type:text"`
	UpdatedBy   *uuid.UUID     `gorm:"column:updated_by;type:uuid"`
	UpdatedAt   time.Time      `gorm:"column:updated_at;type:timestamptz;not null;default:now()"`

	UpdatedByUser *User `gorm:"foreignKey:UpdatedBy;constraint:OnDelete:SET NULL"`
}