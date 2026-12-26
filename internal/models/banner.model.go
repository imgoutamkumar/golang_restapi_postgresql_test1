package models

import (
    "time"

    "github.com/google/uuid"
    "gorm.io/gorm"
)

type Banner struct {
    ID        uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
    Name      string     `gorm:"type:varchar(255);not null"`
    Type      string     `gorm:"type:varchar(50);not null;index"` // e.g., 'hero', 'sale'. Indexed because you query by type often.
    IsActive  bool       `gorm:"default:true;index"`              // Indexed to quickly filter out inactive banners
    
    // Scheduling (Indexed for fast date-range queries)
    StartDate *time.Time `gorm:"index"`
    EndDate   *time.Time `gorm:"index"`

    // Audit Trail (Consistent with your Product model)
    CreatedBy uuid.UUID  `gorm:"type:uuid;not null"` 

    Images    []BannerImage `gorm:"foreignKey:BannerID;constraint:OnDelete:CASCADE"`

    CreatedAt time.Time      `gorm:"autoCreateTime"`
    UpdatedAt time.Time      `gorm:"autoUpdateTime"`
    DeletedAt gorm.DeletedAt `gorm:"index"` // Added soft-delete so you don't lose old campaign history
}

type BannerImage struct {
    ID       uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
    BannerID uuid.UUID `gorm:"type:uuid;not null;index"` // Crucial index: Images are always fetched by BannerID

    ImageURL string `gorm:"type:text;not null"`
    PublicID string `gorm:"type:varchar(255);not null"` // Cloudinary/S3 ID

    LinkURL     string `gorm:"type:text"`
    Title       string `gorm:"type:varchar(255)"`
    Description string `gorm:"type:text"`

    IsActive  bool `gorm:"default:true"`
    SortOrder int  `gorm:"default:0;index"` // Indexed: Banners are usually ordered by this field

    CreatedBy uuid.UUID `gorm:"type:uuid;not null"`

    CreatedAt time.Time      `gorm:"autoCreateTime"`
    UpdatedAt time.Time      `gorm:"autoUpdateTime"`
    DeletedAt gorm.DeletedAt `gorm:"index"`

    Banner Banner `gorm:"foreignKey:BannerID"`
}