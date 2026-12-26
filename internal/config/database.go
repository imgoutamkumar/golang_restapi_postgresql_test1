package config

import (
	"log"
	"time"

	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

var DB *gorm.DB
var DefaultUserRoleID uuid.UUID

// Connect establishes a connection to the PostgreSQL database with built-in retry logic.
func Connect(dsn string) (*gorm.DB, error) {
	var db *gorm.DB
	var err error

	// Retry logic for containerized environments (Docker/Kubernetes startup synchronization)
	maxAttempts := 10
	for attempts := 1; attempts <= maxAttempts; attempts++ {
		db, err = gorm.Open(postgres.Open(dsn), &gorm.Config{})
		if err == nil {
			break
		}
		
		log.Printf("[DB Warning] Connection attempt %d/%d failed: %v", attempts, maxAttempts, err)
		time.Sleep(2 * time.Second)
	}

	if err != nil {
		return nil, err
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}

	// Production Connection Pool Settings
	sqlDB.SetMaxOpenConns(25)                 // Max concurrent open connections to the DB
	sqlDB.SetMaxIdleConns(10)                 // Max idle connections kept alive in the pool
	sqlDB.SetConnMaxLifetime(5 * time.Minute) // Max amount of time a connection may be reused

	// Verify connection health
	if err := sqlDB.Ping(); err != nil {
		return nil, err
	}

	DB = db
	log.Println("✅ Database connected and connection pool configured successfully")

	return DB, nil
}

// LoadDefaultRoles queries and caches foundational system roles upon application startup.
func LoadDefaultRoles() {
	if DB == nil {
		log.Fatal("Database instance is not initialized. Cannot load default roles.")
	}

	var role models.Role
	err := DB.Where("name = ?", "user").First(&role).Error
	if err != nil {
		log.Fatalf("Failed to load default 'user' role from database: %v", err)
	}

	DefaultUserRoleID = role.ID
	if DefaultUserRoleID == uuid.Nil {
		log.Fatal("Critical Error: 'user' role found, but its UUID is empty/nil")
	}

	log.Printf("Default user role loaded successfully (ID: %s)", DefaultUserRoleID)
}