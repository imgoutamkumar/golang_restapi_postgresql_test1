package repository

import (
	"time"

	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/config"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"gorm.io/gorm"
)

// CreateOTP atomically invalidates any earlier unverified OTP for the same target+purpose and inserts a fresh row.
func CreateOTP(otp *models.OTPVerification) error {
	return config.DB.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		if err := tx.Model(&models.OTPVerification{}).
			Where("target_hash = ? AND purpose = ? AND verified_at IS NULL AND expires_at > ?", otp.TargetHash, otp.Purpose, now).
			Update("expires_at", now).Error; err != nil {
			return err
		}
		return tx.Create(otp).Error
	})
}

// GetLatestOTP fetches the newest OTP record for cooldown enforcement and verification.
func GetLatestOTP(targetHash string, purpose models.OTPPurpose) (*models.OTPVerification, error) {
	var record models.OTPVerification
	err := config.DB.
		Where("target_hash = ? AND purpose = ?", targetHash, purpose).
		Order("created_at DESC").
		Take(&record).Error
	if err != nil {
		return nil, err
	}
	return &record, nil
}

// IncrementOTPAttempt atomically increments attempt_count and locks the OTP if max attempts are reached.
func IncrementOTPAttempt(id uuid.UUID, maxAttempts int) error {
	return config.DB.Model(&models.OTPVerification{}).
		Where("id = ?", id).
		Updates(map[string]any{
			"attempt_count": gorm.Expr("attempt_count + 1"),
			"locked_at":     gorm.Expr("CASE WHEN attempt_count + 1 >= ? THEN NOW() ELSE locked_at END", maxAttempts),
		}).Error
}

func MarkOTPVerified(tx *gorm.DB, id uuid.UUID) error {
	db := tx
	if db == nil {
		db = config.DB
	}
	now := time.Now()
	return db.Model(&models.OTPVerification{}).
		Where("id = ? AND verified_at IS NULL", id).
		Update("verified_at", &now).Error
}

// CleanupExpiredOTPs purges stale OTP rows older than retention window (call via background ticker).
func CleanupExpiredOTPs(olderThan time.Duration) (int64, error) {
	cutoff := time.Now().Add(-olderThan)
	res := config.DB.Where("expires_at < ?", cutoff).Delete(&models.OTPVerification{})
	return res.RowsAffected, res.Error
}