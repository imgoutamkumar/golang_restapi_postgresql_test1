package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type SupportTicket struct {
	ID       uuid.UUID  `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	UserID   uuid.UUID  `gorm:"type:uuid;not null;index"`
	OrderID  *uuid.UUID `gorm:"type:uuid;index"`
	Subject  string     `gorm:"type:varchar(200);not null"`
	Category string     `gorm:"type:varchar(50);not null;default:'Order'"`
	Status   string     `gorm:"type:varchar(30);not null;default:'Open';index"`

	CreatedAt time.Time      `gorm:"type:timestamptz;not null;default:now()"`
	UpdatedAt time.Time      `gorm:"type:timestamptz;not null;default:now()"`
	DeletedAt gorm.DeletedAt `gorm:"index"`

	User     User             `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE"`
	Messages []SupportMessage `gorm:"foreignKey:TicketID;constraint:OnDelete:CASCADE"`
}

type SupportMessage struct {
	ID        uuid.UUID  `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	TicketID  uuid.UUID  `gorm:"type:uuid;not null;index"`
	SenderID  *uuid.UUID `gorm:"type:uuid"`
	Sender    string     `gorm:"type:varchar(20);not null"` // "user" or "support"
	Text      string     `gorm:"type:text;not null"`
	CreatedAt time.Time  `gorm:"type:timestamptz;not null;default:now()"`
}