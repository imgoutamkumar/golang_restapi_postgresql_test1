package services

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net"
	"regexp"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/config"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/repository"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/utils"
	"gorm.io/gorm"
)

const (
	otpExpiryMinutes = 10
	otpResendWindow  = 45 * time.Second
	otpMaxAttempts   = 5
)

var (
	ErrInvalidCredentials = errors.New("invalid email or password")
	ErrAccountDisabled    = errors.New("your account has been suspended. Please contact support")
	ErrEmailNotVerified   = errors.New("please verify your email before logging in")
	ErrPhoneAlreadyInUse  = errors.New("this mobile number is already linked to another account")
	ErrOTPNotFound        = errors.New("no active OTP request found")
	ErrOTPAlreadyUsed     = errors.New("OTP has already been used")
	ErrOTPExpired         = errors.New("OTP has expired, please request a new one")
	ErrOTPInvalid         = errors.New("invalid OTP code")
	ErrOTPLocked          = errors.New("too many wrong attempts, please request a new OTP")
	ErrOTPCooldown        = errors.New("please wait 45 seconds before requesting another OTP")
	ErrInvalidPhone       = errors.New("enter a valid 10-digit Indian mobile number")
)

var indianPhoneRegex = regexp.MustCompile(`^\+91[6-9]\d{9}$`)

type AuthService struct {
	notifier *NotificationService
}

func NewAuthService(notifier *NotificationService) *AuthService {
	return &AuthService{notifier: notifier}
}

type RegisterInput struct {
	Fullname string
	Username string
	Gender   string
	Email    string
	Phone    *string // Optional
	Password string
	ClientIP string
}

type LoginResult struct {
	User    *models.User
	Token   string
	OTPSent bool
}

// ==================== REGISTER + AUTO EMAIL OTP ====================

func (s *AuthService) Register(input RegisterInput) (*models.User, error) {
	if config.DefaultUserRoleID == uuid.Nil {
		return nil, errors.New("default user role is not initialized")
	}

	email := strings.ToLower(strings.TrimSpace(input.Email))
	username := strings.ToLower(strings.TrimSpace(input.Username))
	gender := strings.ToLower(strings.TrimSpace(input.Gender))
	if gender == "others" {
		gender = "other"
	}

	// Optional phone: treat blank string as nil; normalize & check uniqueness if provided
	var normalizedPhone *string
	if input.Phone != nil && strings.TrimSpace(*input.Phone) != "" {
		phone, err := normalizeIndianPhone(*input.Phone)
		if err != nil {
			return nil, err
		}
		taken, err := repository.IsPhoneTakenByOtherUser(phone, uuid.Nil)
		if err != nil {
			return nil, err
		}
		if taken {
			return nil, ErrPhoneAlreadyInUse
		}
		normalizedPhone = &phone
	}

	hashedPassword, err := utils.HashPassword(input.Password)
	if err != nil {
		return nil, err
	}

	user := models.User{
		Fullname:      strings.TrimSpace(input.Fullname),
		Username:      username,
		Email:         email,
		Phone:         normalizedPhone,
		Gender:        gender,
		Password:      hashedPassword,
		RoleID:        config.DefaultUserRoleID,
		IsActive:      true,
		EmailVerified: false,
		PhoneVerified: false,
	}

	createdUser, err := repository.Register(&user)
	if err != nil {
		return nil, err
	}

	// Send verification OTP to email asynchronously
	_ = s.issueEmailOTP(&createdUser.ID, createdUser.Email, models.OTPPurposeEmailVerify, input.ClientIP, false)
	return createdUser, nil
}

// ==================== LOGIN + BLOCKED & EMAIL VERIFICATION CHECKS ====================

func (s *AuthService) Login(emailRaw, password, clientIP string) (*LoginResult, error) {
	email := strings.ToLower(strings.TrimSpace(emailRaw))

	user, err := repository.GetUserByEmail(email)
	if err != nil {
		return nil, ErrInvalidCredentials
	}

	isValid, err := utils.CheckPassword(user.Password, password)
	if err != nil || !isValid {
		return nil, ErrInvalidCredentials
	}

	if !user.IsActive {
		return nil, ErrAccountDisabled
	}

	// Password is valid — enforce email verification (auto-sends fresh OTP if outside cooldown)
	if !user.EmailVerified {
		otpErr := s.issueEmailOTP(&user.ID, user.Email, models.OTPPurposeEmailVerify, clientIP, true)
		return &LoginResult{
			User:    user,
			OTPSent: otpErr == nil,
		}, ErrEmailNotVerified
	}

	claims := utils.JWTClaims{
		UserID: user.ID.String(),
		Role:   user.Role.Name,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(24 * time.Hour)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			Issuer:    "e-commerce-app",
		},
	}

	token, err := utils.CreateToken(claims)
	if err != nil {
		return nil, err
	}

	_ = repository.UpdateLastLogin(user.ID)

	return &LoginResult{
		User:  user,
		Token: token,
	}, nil
}

// ==================== EMAIL VERIFICATION OTP ====================

func (s *AuthService) VerifyEmailOTP(emailRaw, otpCode string) error {
	email := strings.ToLower(strings.TrimSpace(emailRaw))
	user, err := repository.GetUserByEmail(email)
	if err != nil {
		return ErrOTPInvalid
	}
	if user.EmailVerified {
		return nil
	}

	record, err := s.validateOTP(email, models.OTPPurposeEmailVerify, otpCode)
	if err != nil {
		return err
	}

	return config.DB.Transaction(func(tx *gorm.DB) error {
		if err := repository.MarkOTPVerified(tx, record.ID); err != nil {
			return err
		}
		return repository.MarkEmailVerified(tx, user.ID)
	})
}

func (s *AuthService) ResendEmailOTP(emailRaw, clientIP string) error {
	email := strings.ToLower(strings.TrimSpace(emailRaw))
	user, err := repository.GetUserByEmail(email)
	if err != nil || user.EmailVerified {
		// Silent success prevents email enumeration
		return nil
	}
	return s.issueEmailOTP(&user.ID, user.Email, models.OTPPurposeEmailVerify, clientIP, true)
}

// ==================== OPTIONAL MOBILE PHONE OTP ====================

func (s *AuthService) SendPhoneOTP(userID uuid.UUID, rawPhone, clientIP string) error {
	phone, err := normalizeIndianPhone(rawPhone)
	if err != nil {
		return err
	}

	taken, err := repository.IsPhoneTakenByOtherUser(phone, userID)
	if err != nil {
		return err
	}
	if taken {
		return ErrPhoneAlreadyInUse
	}

	targetHash := hashTarget(phone)
	if err := enforceCooldown(targetHash, models.OTPPurposePhoneVerify); err != nil {
		return err
	}

	otpCode, err := generateSecureOTP(6)
	if err != nil {
		return err
	}
	otpHash, err := utils.HashOtp(otpCode)
	if err != nil {
		return err
	}

	record := &models.OTPVerification{
		UserID:       &userID,
		Channel:      models.OTPChannelSMS,
		Purpose:      models.OTPPurposePhoneVerify,
		TargetHash:   targetHash,
		TargetMasked: maskPhone(phone),
		OTPHash:      otpHash,
		MaxAttempts:  otpMaxAttempts,
		ExpiresAt:    time.Now().Add(otpExpiryMinutes * time.Minute),
		IPAddress:    parseValidIP(clientIP),
	}

	if err := repository.CreateOTP(record); err != nil {
		return err
	}

	if s.notifier != nil {
		s.notifier.EnqueueSMS(SMSJob{
			Phone:   phone,
			Message: fmt.Sprintf("Your PikaPika verification OTP is %s. Valid for %d mins.", otpCode, otpExpiryMinutes),
		})
	}
	return nil
}

func (s *AuthService) VerifyPhoneOTP(userID uuid.UUID, rawPhone, otpCode string) error {
	phone, err := normalizeIndianPhone(rawPhone)
	if err != nil {
		return err
	}

	taken, err := repository.IsPhoneTakenByOtherUser(phone, userID)
	if err != nil {
		return err
	}
	if taken {
		return ErrPhoneAlreadyInUse
	}

	record, err := s.validateOTP(phone, models.OTPPurposePhoneVerify, otpCode)
	if err != nil {
		return err
	}

	return config.DB.Transaction(func(tx *gorm.DB) error {
		if err := repository.MarkOTPVerified(tx, record.ID); err != nil {
			return err
		}
		return repository.MarkPhoneVerified(tx, userID, phone)
	})
}

// ==================== FORGOT & RESET PASSWORD (EMAIL OTP) ====================

func (s *AuthService) SendPasswordResetOTP(emailRaw, clientIP string) error {
	email := strings.ToLower(strings.TrimSpace(emailRaw))
	user, err := repository.GetUserByEmail(email)
	if err != nil || !user.IsActive {
		// Prevent email enumeration
		return nil
	}
	return s.issueEmailOTP(&user.ID, user.Email, models.OTPPurposePasswordReset, clientIP, true)
}

func (s *AuthService) VerifyPasswordResetOTP(emailRaw, otpCode string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(emailRaw))
	user, err := repository.GetUserByEmail(email)
	if err != nil {
		return "", ErrOTPInvalid
	}

	record, err := s.validateOTP(email, models.OTPPurposePasswordReset, otpCode)
	if err != nil {
		return "", err
	}

	claims := utils.JWTClaims{
		UserID: user.ID.String(),
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(10 * time.Minute)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			Issuer:    "e-commerce-app",
		},
	}
	resetToken, err := utils.PasswordResetToken(claims)
	if err != nil {
		return "", err
	}

	if err := repository.MarkOTPVerified(nil, record.ID); err != nil {
		return "", err
	}
	return resetToken, nil
}

func (s *AuthService) ResetPasswordWithOTP(emailRaw, otpCode, newPassword string) error {
	email := strings.ToLower(strings.TrimSpace(emailRaw))
	user, err := repository.GetUserByEmail(email)
	if err != nil {
		return ErrOTPInvalid
	}

	record, err := s.validateOTP(email, models.OTPPurposePasswordReset, otpCode)
	if err != nil {
		return err
	}

	hashedPassword, err := utils.HashPassword(newPassword)
	if err != nil {
		return err
	}

	return config.DB.Transaction(func(tx *gorm.DB) error {
		if err := repository.MarkOTPVerified(tx, record.ID); err != nil {
			return err
		}
		if err := repository.UpdateUserPasswordTx(tx, user.ID, hashedPassword); err != nil {
			return err
		}
		// Proving inbox ownership also verifies the email if it wasn't verified yet
		if !user.EmailVerified {
			return repository.MarkEmailVerified(tx, user.ID)
		}
		return nil
	})
}

// ==================== INTERNAL HELPERS ====================

func (s *AuthService) issueEmailOTP(
	userID *uuid.UUID,
	email string,
	purpose models.OTPPurpose,
	clientIP string,
	checkCooldown bool,
) error {
	targetHash := hashTarget(email)
	if checkCooldown {
		if err := enforceCooldown(targetHash, purpose); err != nil {
			return err
		}
	}

	otpCode, err := generateSecureOTP(6)
	if err != nil {
		return err
	}
	otpHash, err := utils.HashOtp(otpCode)
	if err != nil {
		return err
	}

	record := &models.OTPVerification{
		UserID:       userID,
		Channel:      models.OTPChannelEmail,
		Purpose:      purpose,
		TargetHash:   targetHash,
		TargetMasked: maskEmail(email),
		OTPHash:      otpHash,
		MaxAttempts:  otpMaxAttempts,
		ExpiresAt:    time.Now().Add(otpExpiryMinutes * time.Minute),
		IPAddress:    parseValidIP(clientIP),
	}

	if err := repository.CreateOTP(record); err != nil {
		return err
	}

	subject := "Verify your PikaPika account"
	heading := "Email Verification"
	intro := "Welcome to PikaPika Atelier! Enter the 6-digit code below to verify your email address and activate your account."

	if purpose == models.OTPPurposePasswordReset {
		subject = "Reset your PikaPika password"
		heading = "Password Reset Request"
		intro = "We received a request to reset your password. Enter this 6-digit code on the reset screen to choose a new password."
	}

	if s.notifier != nil {
		s.notifier.EnqueueEmail(EmailJob{
			To:      email,
			Subject: subject,
			HTML:    BuildOTPEmailHTML(heading, intro, otpCode, otpExpiryMinutes),
		})
	}
	return nil
}

func (s *AuthService) validateOTP(target string, purpose models.OTPPurpose, otpCode string) (*models.OTPVerification, error) {
	record, err := repository.GetLatestOTP(hashTarget(target), purpose)
	if err != nil {
		return nil, ErrOTPNotFound
	}
	if record.VerifiedAt != nil {
		return nil, ErrOTPAlreadyUsed
	}
	if record.LockedAt != nil || record.AttemptCount >= record.MaxAttempts {
		return nil, ErrOTPLocked
	}
	if time.Now().After(record.ExpiresAt) {
		return nil, ErrOTPExpired
	}

	valid, err := utils.CheckOtpHash(record.OTPHash, strings.TrimSpace(otpCode))
	if err != nil || !valid {
		_ = repository.IncrementOTPAttempt(record.ID, record.MaxAttempts)
		return nil, ErrOTPInvalid
	}
	return record, nil
}

func enforceCooldown(targetHash string, purpose models.OTPPurpose) error {
	latest, err := repository.GetLatestOTP(targetHash, purpose)
	if err != nil {
		return nil
	}
	if latest.VerifiedAt == nil && time.Since(latest.CreatedAt) < otpResendWindow {
		return ErrOTPCooldown
	}
	return nil
}

func generateSecureOTP(digits int) (string, error) {
	max := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(digits)), nil)
	n, err := rand.Int(rand.Reader, max)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%0*d", digits, n.Int64()), nil
}

func hashTarget(target string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(target))))
	return hex.EncodeToString(sum[:])
}

func normalizeIndianPhone(raw string) (string, error) {
	cleaned := strings.TrimSpace(raw)
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, cleaned)

	if len(digits) == 12 && strings.HasPrefix(digits, "91") {
		digits = digits[2:]
	} else if len(digits) == 11 && strings.HasPrefix(digits, "0") {
		digits = digits[1:]
	}

	formatted := "+91" + digits
	if !indianPhoneRegex.MatchString(formatted) {
		return "", ErrInvalidPhone
	}
	return formatted, nil
}

func maskEmail(email string) string {
	parts := strings.Split(email, "@")
	if len(parts) != 2 || len(parts[0]) <= 2 {
		return email
	}
	return parts[0][:2] + "***@" + parts[1]
}

func maskPhone(phone string) string {
	if len(phone) < 4 {
		return phone
	}
	return "+91 ••••••" + phone[len(phone)-4:]
}

func parseValidIP(raw string) *string {
	trimmed := strings.TrimSpace(raw)
	if net.ParseIP(trimmed) == nil {
		return nil
	}
	return &trimmed
}
