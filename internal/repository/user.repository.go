package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/config"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/dto"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"gorm.io/gorm"
)

func Register(user *models.User) (*models.User, error) {
	if err := config.DB.Create(user).Error; err != nil {
		return nil, err
	}
	// Preload Role so ToUserResponse returns the actual role name
	if err := config.DB.Preload("Role").First(user, "id = ?", user.ID).Error; err != nil {
		return user, nil
	}
	return user, nil
}

func GetUserByUUID(id uuid.UUID) (*models.User, error) {
	var user models.User
	if err := config.DB.Preload("Role").First(&user, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

func GetUserByEmail(email string) (*models.User, error) {
	var user models.User
	err := config.DB.
		Preload("Role").
		Where("LOWER(email) = LOWER(?)", email).
		Take(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func IsPhoneTakenByOtherUser(phone string, excludeUserID uuid.UUID) (bool, error) {
	var count int64
	query := config.DB.Model(&models.User{}).Where("phone = ?", phone)
	if excludeUserID != uuid.Nil {
		query = query.Where("id <> ?", excludeUserID)
	}
	if err := query.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func UpdateUserProfile(ctx context.Context, userID uuid.UUID, updates map[string]any) error {
	return config.DB.WithContext(ctx).
		Model(&models.User{}).
		Where("id = ?", userID).
		Updates(updates).Error
}

func UpdateLastLogin(userID uuid.UUID) error {
	now := time.Now()
	return config.DB.
		Model(&models.User{}).
		Where("id = ?", userID).
		Update("last_login", &now).Error
}

func GetAllUsers() ([]models.User, error) {
	var users []models.User
	result := config.DB.
		Select("id", "username", "email", "created_at").
		Find(&users)
	return users, result.Error
}

func FilterAndSearchUsers(params dto.UserFilterParams) (*[]models.User, int64, error) {
	var users []models.User
	var total int64

	if params.Page < 1 {
		params.Page = 1
	}
	if params.Limit <= 0 {
		params.Limit = 20
	}
	offset := (params.Page - 1) * params.Limit

	query := config.DB.Model(&models.User{})
	if params.FullName != "" {
		query = query.Where("users.fullname ILIKE ?", "%"+params.FullName+"%")
	}

	if params.ProductName != "" {
		query = query.
			Joins("JOIN orders ON orders.user_id = users.id AND orders.deleted_at IS NULL").
			Joins("JOIN order_items ON order_items.order_id = orders.id").
			Joins("JOIN product_variants ON order_items.variant_id = product_variants.id AND product_variants.deleted_at IS NULL").
			Joins("JOIN products ON product_variants.product_id = products.id AND products.deleted_at IS NULL").
			Where("products.name ILIKE ?", "%"+params.ProductName+"%").
			Group("users.id")
	}

	if err := config.DB.Table("(?) as sub", query).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	err := query.
		Limit(params.Limit).
		Offset(offset).
		Preload("Orders.OrderItems.Variant.Product").
		Find(&users).Error

	return &users, total, err
}

func CreatePasswordReset(resetPassword *models.PasswordReset) error {
	reset := &models.PasswordReset{
		UserID:    resetPassword.UserID,
		OTPHash:   resetPassword.OTPHash,
		ExpiresAt: resetPassword.ExpiresAt,
	}
	return config.DB.Create(reset).Error
}

func UpdatePasswordReset(reset *models.PasswordReset) error {
	return config.DB.Save(reset).Error
}

func UpdateUserPassword(userID uuid.UUID, hashedPassword string) error {
	return UpdateUserPasswordTx(nil, userID, hashedPassword)
}

func UpdateUserPasswordTx(tx *gorm.DB, userID uuid.UUID, hashedPassword string) error {
	db := tx
	if db == nil {
		db = config.DB
	}
	return db.Model(&models.User{}).
		Where("id = ?", userID).
		Updates(map[string]any{
			"password":      hashedPassword,
			"token_version": gorm.Expr("token_version + 1"),
		}).Error
}

func DeletePasswordResetByUserID(userID string) error {
	return config.DB.
		Where("user_id = ?", userID).
		Delete(&models.PasswordReset{}).Error
}

func GetPasswordResetByUserID(userID string) (*models.PasswordReset, error) {
	var reset models.PasswordReset
	err := config.DB.
		Where("user_id = ?", userID).
		Order("created_at DESC").
		First(&reset).Error
	return &reset, err
}

func DeletePasswordReset(id uuid.UUID) error {
	return config.DB.
		Where("id = ?", id).
		Delete(&models.PasswordReset{}).Error
}

func MarkEmailVerified(tx *gorm.DB, userID uuid.UUID) error {
	db := tx
	if db == nil {
		db = config.DB
	}
	now := time.Now()
	return db.Model(&models.User{}).
		Where("id = ?", userID).
		Updates(map[string]any{
			"email_verified":    true,
			"email_verified_at": &now,
		}).Error
}

func MarkPhoneVerified(tx *gorm.DB, userID uuid.UUID, phone string) error {
	db := tx
	if db == nil {
		db = config.DB
	}
	now := time.Now()
	return db.Model(&models.User{}).
		Where("id = ?", userID).
		Updates(map[string]any{
			"phone":             phone,
			"phone_verified":    true,
			"phone_verified_at": &now,
		}).Error
}