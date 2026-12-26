package models

import (
    "time"

    "github.com/google/uuid"
    "gorm.io/gorm"
)

type Role struct {
    ID   uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
    Name string    `gorm:"type:varchar(50);uniqueIndex;not null"` // Must be unique (e.g., only one 'admin' role)
}

type User struct {
    ID        uuid.UUID      `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
    Fullname  string         `gorm:"type:varchar(50);not null"`
    Username  string         `gorm:"type:varchar(50);uniqueIndex;not null"`
    Gender    string         `gorm:"type:varchar(20);not null"`
    
    // Auth & Contact
    Email     string         `gorm:"type:varchar(100);uniqueIndex;not null"`
    Phone     string         `gorm:"type:varchar(20);uniqueIndex"` // Added: Crucial for India/Razorpay/Shipping
    Password  string         `gorm:"type:varchar(255);not null" json:"-"`
    
    // RBAC (Role-Based Access Control)
    RoleID    uuid.UUID      `gorm:"type:uuid;not null;index"`
    
    CreatedAt time.Time      `gorm:"autoCreateTime"`
    UpdatedAt time.Time      `gorm:"autoUpdateTime"`
    DeletedAt gorm.DeletedAt `gorm:"index"`

    // CRITICAL: RESTRICT deletion. You cannot delete a Role if users are assigned to it.
    Role   Role    `gorm:"foreignKey:RoleID;constraint:OnDelete:RESTRICT"`
    
    // CRITICAL: RESTRICT deletion. If a user deletes their account, 
    // you must KEEP their financial orders for tax and accounting purposes.
    Orders []Order `gorm:"foreignKey:UserID;constraint:OnDelete:RESTRICT"`
}

type PasswordReset struct {
    // FIX: Changed from string to uuid.UUID to prevent Go compilation/GORM panics
    ID           uuid.UUID  `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
    UserID       uuid.UUID  `gorm:"type:uuid;not null;index"` 
    
    OTPHash      string     `gorm:"type:varchar(255);not null"`
    AttemptCount int        `gorm:"not null;default:0"`
    
    // Security & Timeouts
    ExpiresAt    time.Time  `gorm:"not null;index"` // Indexed so you can run cron jobs to delete expired rows
    LockedAt     *time.Time // FIX: Must be a pointer (*time.Time) so it can be NULL in the database when not locked
    CreatedAt    time.Time  `gorm:"autoCreateTime"`

    // Relation: If a user is completely hard-deleted, wipe their OTPs
    User User `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE"`
}