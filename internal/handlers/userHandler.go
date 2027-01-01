package handlers

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/dto"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/repository"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/services"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/utils"
)

type UserHandler struct {
	authService *services.AuthService
}

func NewUserHandler(authService *services.AuthService) *UserHandler {
	return &UserHandler{authService: authService}
}

type RegisterRequest struct {
	Fullname string  `json:"fullname" binding:"required,min=2,max=100"`
	Username string  `json:"username" binding:"required,min=3,max=30"`
	Gender   string  `json:"gender" binding:"required,oneof=male female other others"`
	Email    string  `json:"email" binding:"required,email"`
	Phone    *string `json:"phone,omitempty"` // Optional
	Password string  `json:"password" binding:"required,min=6"`
}

type LoginRequest struct {
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required,min=6"`
}

type EmailOnlyRequest struct {
	Email string `json:"email" binding:"required,email"`
}

type VerifyEmailOTPRequest struct {
	Email string `json:"email" binding:"required,email"`
	OTP   string `json:"otp" binding:"required,len=6"`
}

type SendPhoneOTPRequest struct {
	Phone string `json:"phone" binding:"required"`
}

type VerifyPhoneOTPRequest struct {
	Phone string `json:"phone" binding:"required"`
	OTP   string `json:"otp" binding:"required,len=6"`
}

type ResetPasswordWithOTPRequest struct {
	Email       string `json:"email" binding:"required,email"`
	OTP         string `json:"otp" binding:"required,len=6"`
	NewPassword string `json:"new_password" binding:"required,min=6"`
}

type NewPasswordRequest struct {
	ResetToken  string `json:"reset_token" binding:"required"`
	NewPassword string `json:"new_password" binding:"required,min=6"`
}

// ==================== AUTH FLOWS ====================

func (h *UserHandler) Register(c *gin.Context) {
	var req RegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid request body", err.Error())
		return
	}

	userData, err := h.authService.Register(services.RegisterInput{
		Fullname: req.Fullname,
		Username: req.Username,
		Gender:   req.Gender,
		Email:    req.Email,
		Phone:    req.Phone,
		Password: req.Password,
		ClientIP: c.ClientIP(),
	})
	if err != nil {
		if errors.Is(err, services.ErrInvalidPhone) {
			utils.ResponseError(c, http.StatusBadRequest, err.Error(), nil)
			return
		}
		if errors.Is(err, services.ErrPhoneAlreadyInUse) {
			utils.ResponseError(c, http.StatusConflict, err.Error(), nil)
			return
		}
		if msg, ok := utils.ParsePostgresError(err); ok {
			utils.ResponseError(c, http.StatusConflict, msg, nil)
			return
		}
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to register user", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusCreated, "Account created. Please verify the OTP sent to your email.", gin.H{
		"user":                  utils.ToUserResponse(userData),
		"requires_verification": true,
	})
}

func (h *UserHandler) Login(c *gin.Context) {
	var req LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid request body", nil)
		return
	}

	result, err := h.authService.Login(req.Email, req.Password, c.ClientIP())
	if err != nil {
		if errors.Is(err, services.ErrAccountDisabled) {
			utils.ResponseError(c, http.StatusForbidden, err.Error(), nil)
			return
		}
		if errors.Is(err, services.ErrEmailNotVerified) {
			otpSent := result != nil && result.OTPSent
			msg := "Your email is not verified yet. Please enter the 6-digit OTP already sent to your inbox."
			if otpSent {
				msg = "Your email is not verified yet. A fresh 6-digit OTP has been sent to your inbox."
			}
			c.JSON(http.StatusForbidden, gin.H{
				"success":               false,
				"code":                  "EMAIL_NOT_VERIFIED",
				"email_verified":        false,
				"requires_verification": true,
				"otp_sent":              otpSent,
				"message":               msg,
			})
			return
		}
		if errors.Is(err, services.ErrInvalidCredentials) {
			utils.ResponseError(c, http.StatusUnauthorized, "Invalid email or password", nil)
			return
		}
		utils.ResponseError(c, http.StatusInternalServerError, "Could not complete login", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Logged in successfully", gin.H{
		"user":  utils.ToUserResponse(result.User),
		"token": result.Token,
	})
}

func (h *UserHandler) Logout(c *gin.Context) {
	// Stateless JWT logout; clear auth cookie if one is in use
	c.SetCookie("token", "", -1, "/", "", false, true)
	utils.ResponseSuccess(c, http.StatusOK, "Logged out successfully", nil)
}

func (h *UserHandler) VerifyEmailOTP(c *gin.Context) {
	var req VerifyEmailOTPRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid email or 6-digit OTP", nil)
		return
	}

	if err := h.authService.VerifyEmailOTP(req.Email, req.OTP); err != nil {
		respondOTPError(c, err)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Email verified successfully", gin.H{
		"email_verified": true,
	})
}

func (h *UserHandler) ResendEmailOTP(c *gin.Context) {
	var req EmailOnlyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Valid email is required", nil)
		return
	}

	if err := h.authService.ResendEmailOTP(req.Email, c.ClientIP()); err != nil {
		respondOTPError(c, err)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "If your email is registered and unverified, a fresh OTP has been sent.", nil)
}

// ==================== OPTIONAL MOBILE OTP (AUTHENTICATED) ====================

func (h *UserHandler) SendPhoneOTP(c *gin.Context) {
	userID, ok := extractAuthUserID(c)
	if !ok {
		return
	}

	var req SendPhoneOTPRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Mobile number is required", nil)
		return
	}

	if err := h.authService.SendPhoneOTP(userID, req.Phone, c.ClientIP()); err != nil {
		respondOTPError(c, err)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Verification OTP sent via SMS", nil)
}

func (h *UserHandler) VerifyPhoneOTP(c *gin.Context) {
	userID, ok := extractAuthUserID(c)
	if !ok {
		return
	}

	var req VerifyPhoneOTPRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Mobile number and 6-digit OTP are required", nil)
		return
	}

	if err := h.authService.VerifyPhoneOTP(userID, req.Phone, req.OTP); err != nil {
		respondOTPError(c, err)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Mobile number verified successfully", gin.H{
		"phone_verified": true,
	})
}

// ==================== FORGOT / RESET PASSWORD (EMAIL OTP) ====================

func (h *UserHandler) ForgotPassword(c *gin.Context) {
	var req EmailOnlyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Valid email is required", nil)
		return
	}

	if err := h.authService.SendPasswordResetOTP(req.Email, c.ClientIP()); err != nil {
		respondOTPError(c, err)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "If your email is registered, a 6-digit reset OTP has been sent.", nil)
}

func (h *UserHandler) ResetPasswordWithOTP(c *gin.Context) {
	var req ResetPasswordWithOTPRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Email, 6-digit OTP, and new password are required", nil)
		return
	}

	if err := h.authService.ResetPasswordWithOTP(req.Email, req.OTP, req.NewPassword); err != nil {
		respondOTPError(c, err)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Password has been reset successfully", nil)
}

// Legacy aliases kept compatible with existing routes
func (h *UserHandler) SendOtpRequest(c *gin.Context)   { h.ForgotPassword(c) }
func (h *UserHandler) ResendOtpRequest(c *gin.Context) { h.ForgotPassword(c) }

func (h *UserHandler) VerifyOtpRequest(c *gin.Context) {
	var req dto.VerifyOtpRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid request body", nil)
		return
	}

	resetToken, err := h.authService.VerifyPasswordResetOTP(req.Email, req.Otp)
	if err != nil {
		respondOTPError(c, err)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "OTP verified successfully", gin.H{
		"reset_token": resetToken,
	})
}

func (h *UserHandler) PasswordReset(c *gin.Context) {
	var req NewPasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid request body", nil)
		return
	}

	claims, err := utils.VerifyPasswordResetToken(req.ResetToken)
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid or expired reset token", nil)
		return
	}

	userID, err := uuid.Parse(claims.UserID)
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid token identity payload", nil)
		return
	}

	hashedPassword, err := utils.HashPassword(req.NewPassword)
	if err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to process password update", nil)
		return
	}

	if err := repository.UpdateUserPassword(userID, hashedPassword); err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to update password", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Password has been reset successfully", nil)
}

// ==================== USER QUERIES & PROFILE ====================

func (h *UserHandler) GetAllUsers(c *gin.Context) {
	users, err := repository.GetAllUsers()
	if err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch users", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Data fetched successfully", users)
}

func (h *UserHandler) GetUser(c *gin.Context) {
	userID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid user ID format", nil)
		return
	}

	user, err := repository.GetUserByUUID(userID)
	if err != nil {
		utils.ResponseError(c, http.StatusNotFound, "User not found", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Data fetched successfully", utils.ToUserResponse(user))
}

func (h *UserHandler) GetUserByEmail(c *gin.Context) {
	email := strings.TrimSpace(c.Query("email"))
	if email == "" {
		utils.ResponseError(c, http.StatusBadRequest, "Email query parameter is required", nil)
		return
	}

	user, err := repository.GetUserByEmail(strings.ToLower(email))
	if err != nil {
		utils.ResponseError(c, http.StatusNotFound, "User not found", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Data fetched successfully", utils.ToUserResponse(user))
}

func (h *UserHandler) GetUserProfile(c *gin.Context) {
	userID, ok := extractAuthUserID(c)
	if !ok {
		return
	}

	user, err := repository.GetUserByUUID(userID)
	if err != nil {
		utils.ResponseError(c, http.StatusNotFound, "Profile not found", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Data fetched successfully", utils.ToUserResponse(user))
}

func (h *UserHandler) UpdateUserProfile(c *gin.Context) {
	userID, ok := extractAuthUserID(c)
	if !ok {
		return
	}

	var req struct {
		Fullname string `json:"fullname" binding:"required,min=2,max=100"`
		Gender   string `json:"gender" binding:"omitempty,oneof=male female other others"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid profile details", err.Error())
		return
	}

	gender := strings.ToLower(strings.TrimSpace(req.Gender))
	if gender == "others" {
		gender = "other"
	}

	updates := map[string]any{
		"fullname": strings.TrimSpace(req.Fullname),
	}
	if gender != "" {
		updates["gender"] = gender
	}

	if err := repository.UpdateUserProfile(c.Request.Context(), userID, updates); err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to update profile", nil)
		return
	}

	user, err := repository.GetUserByUUID(userID)
	if err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to load updated profile", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Profile updated", utils.ToUserResponse(user))
}

func (h *UserHandler) GetFilterAndSearchUsers(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	if page < 1 {
		page = 1
	}

	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "10"))
	if limit < 1 || limit > 100 {
		limit = 10
	}

	params := dto.UserFilterParams{
		ProductName: c.Query("productName"),
		FullName:    c.Query("fullname"),
		Page:        page,
		Limit:       limit,
	}

	users, total, err := repository.FilterAndSearchUsers(params)
	if err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to query filter parameters", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Data fetched successfully", gin.H{
		"users": users,
		"meta": gin.H{
			"page":  page,
			"limit": limit,
			"total": total,
		},
	})
}

// ==================== HANDLER HELPERS ====================

func extractAuthUserID(c *gin.Context) (uuid.UUID, bool) {
	val, ok := c.Get("userId")
	if !ok {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized session", nil)
		return uuid.Nil, false
	}
	userIdStr, ok := val.(string)
	if !ok {
		utils.ResponseError(c, http.StatusInternalServerError, "Invalid session payload format", nil)
		return uuid.Nil, false
	}
	userID, err := uuid.Parse(userIdStr)
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Malformed token identity", nil)
		return uuid.Nil, false
	}
	return userID, true
}

func respondOTPError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, services.ErrOTPCooldown), errors.Is(err, services.ErrOTPLocked):
		utils.ResponseError(c, http.StatusTooManyRequests, err.Error(), nil)
	case errors.Is(err, services.ErrPhoneAlreadyInUse):
		utils.ResponseError(c, http.StatusConflict, err.Error(), nil)
	case errors.Is(err, services.ErrOTPNotFound),
		errors.Is(err, services.ErrOTPAlreadyUsed),
		errors.Is(err, services.ErrOTPExpired),
		errors.Is(err, services.ErrOTPInvalid),
		errors.Is(err, services.ErrInvalidPhone):
		utils.ResponseError(c, http.StatusBadRequest, err.Error(), nil)
	default:
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to process OTP request", nil)
	}
}
