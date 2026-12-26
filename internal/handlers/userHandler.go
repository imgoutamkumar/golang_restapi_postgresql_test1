package handlers

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/config"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/dto"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/repository"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/utils"
)

type UserHandler struct{}

func NewUserHandler() *UserHandler {
	return &UserHandler{}
}

type RegisterRequest struct {
	Fullname string  `json:"fullname" binding:"required,min=2,max=100"`
	Username string  `json:"username" binding:"required,min=3,max=30"`
	Gender   string  `json:"gender" binding:"required,oneof=male female other"`
	Email    string  `json:"email" binding:"required,email"`
	Phone    *string `json:"phone,omitempty"`
	Password string  `json:"password" binding:"required,min=8"`
}

type LoginRequest struct {
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required,min=8"`
}

type NewPasswordRequest struct {
	ResetToken  string `json:"reset_token" binding:"required"`
	NewPassword string `json:"new_password" binding:"required,min=8"`
}

func (h *UserHandler) Register(c *gin.Context) {
	var req RegisterRequest
	defaultRoleId := config.DefaultUserRoleID

	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid request body", err.Error())
		return
	}

	hashedPassword, err := utils.HashPassword(req.Password)
	if err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Internal server error", nil)
		return
	}

	user := models.User{
		Fullname: req.Fullname,
		Username: strings.ToLower(req.Username),
		Email:    strings.ToLower(req.Email),
		Phone:    req.Phone,
		Gender:   req.Gender,
		Password: hashedPassword,
		RoleID:   defaultRoleId,
	}

	userData, err := repository.Register(&user)
	if err != nil {
		if msg, ok := utils.ParsePostgresError(err); ok {
			utils.ResponseError(c, http.StatusConflict, msg, nil)
			return
		}
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to register user", nil)
		return
	}

	userResponse := utils.ToUserResponse(userData)
	utils.ResponseSuccess(c, http.StatusCreated, "User registered successfully", userResponse)
}

func (h *UserHandler) Login(c *gin.Context) {
	var req LoginRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid request body", nil)
		return
	}

	user, err := repository.GetUserByEmail(strings.ToLower(req.Email))
	if err != nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Invalid email or password", nil)
		return
	}

	isPasswordValid, err := utils.CheckPassword(user.Password, req.Password)
	if err != nil || !isPasswordValid {
		utils.ResponseError(c, http.StatusUnauthorized, "Invalid email or password", nil)
		return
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
		utils.ResponseError(c, http.StatusInternalServerError, "Could not generate authentication token", nil)
		return
	}

	userResponse := utils.ToUserResponse(user)
	utils.ResponseSuccess(c, http.StatusOK, "Logged in successfully", gin.H{
		"user":  userResponse,
		"token": token,
	})
}

func (h *UserHandler) GetAllUsers(c *gin.Context) {
	users, err := repository.GetAllUsers()
	if err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch users", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Data fetched successfully", users)
}

func (h *UserHandler) GetUser(c *gin.Context) {
	id := c.Param("id")
	userID, err := uuid.Parse(id)
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid user ID format", nil)
		return
	}

	user, err := repository.GetUserByUUID(userID)
	if err != nil {
		utils.ResponseError(c, http.StatusNotFound, "User not found", nil)
		return
	}

	userResponse := utils.ToUserResponse(user)
	utils.ResponseSuccess(c, http.StatusOK, "Data fetched successfully", userResponse)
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

	userResponse := utils.ToUserResponse(user)
	utils.ResponseSuccess(c, http.StatusOK, "Data fetched successfully", userResponse)
}

func (h *UserHandler) GetUserProfile(c *gin.Context) {
	val, ok := c.Get("userId")
	if !ok {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized session", nil)
		return
	}

	userIdStr, ok := val.(string)
	if !ok {
		utils.ResponseError(c, http.StatusInternalServerError, "Invalid session payload format", nil)
		return
	}

	userID, err := uuid.Parse(userIdStr)
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Malformed token identity", nil)
		return
	}

	user, err := repository.GetUserByUUID(userID)
	if err != nil {
		utils.ResponseError(c, http.StatusNotFound, "Profile not found", nil)
		return
	}

	userResponse := utils.ToUserResponse(user)
	utils.ResponseSuccess(c, http.StatusOK, "Data fetched successfully", userResponse)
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

func (h *UserHandler) SendOtpRequest(c *gin.Context) {
	var req dto.PasswordResetRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid request body", nil)
		return
	}

	user, err := repository.GetUserByEmail(strings.ToLower(req.Email))
	if err != nil {
		utils.ResponseSuccess(c, http.StatusOK, "If your email is registered, an OTP has been sent.", nil)
		return
	}

	randomOtp := utils.GenerateOtp()
	otpHash, err := utils.HashOtp(randomOtp)
	if err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Something went wrong", nil)
		return
	}

	// Clear previous OTP sessions for this user to avoid stale rows
	_ = repository.DeletePasswordResetByUserID(user.ID.String())

	resetPassword := models.PasswordReset{
		UserID:       user.ID,
		OTPHash:      otpHash,
		AttemptCount: 0,
		ExpiresAt:    time.Now().Add(15 * time.Minute),
	}

	if err := repository.CreatePasswordReset(&resetPassword); err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to initialize password reset session", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "OTP sent successfully", gin.H{
		"otp_debug": randomOtp, // REMOVE in production
	})
}

func (h *UserHandler) VerifyOtpRequest(c *gin.Context) {
	var req dto.VerifyOtpRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid request body", nil)
		return
	}

	user, err := repository.GetUserByEmail(strings.ToLower(req.Email))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid request details", nil)
		return
	}

	resetRecord, err := repository.GetPasswordResetByUserID(user.ID.String())
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "No active OTP request found", nil)
		return
	}

	if resetRecord.OTPHash == "" {
		utils.ResponseError(c, http.StatusBadRequest, "OTP has already been used", nil)
		return
	}

	if resetRecord.AttemptCount >= 5 {
		utils.ResponseError(c, http.StatusTooManyRequests, "Too many wrong attempts. Try later.", nil)
		return
	}

	if time.Now().After(resetRecord.ExpiresAt) {
		utils.ResponseError(c, http.StatusBadRequest, "OTP has expired", nil)
		return
	}

	isValidOtp, err := utils.CheckOtpHash(req.Otp, resetRecord.OTPHash)
	if err != nil || !isValidOtp {
		resetRecord.AttemptCount += 1
		_ = repository.UpdatePasswordReset(resetRecord)
		utils.ResponseError(c, http.StatusBadRequest, "Invalid OTP code", nil)
		return
	}

	resetTokenClaim := utils.JWTClaims{
		UserID: user.ID.String(),
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(10 * time.Minute)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			Issuer:    "e-commerce-app",
		},
	}
	resetToken, err := utils.PasswordResetToken(resetTokenClaim)
	if err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to create reset token", nil)
		return
	}

	// Mark OTP as consumed while keeping the row active for the PasswordReset step
	resetRecord.OTPHash = ""
	resetRecord.AttemptCount = 0
	if err := repository.UpdatePasswordReset(resetRecord); err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Internal server error", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "OTP verified successfully", gin.H{
		"reset_token": resetToken,
	})
}

func (h *UserHandler) ResendOtpRequest(c *gin.Context) {
	var req dto.PasswordResetRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid request body", nil)
		return
	}

	user, err := repository.GetUserByEmail(strings.ToLower(req.Email))
	if err != nil {
		utils.ResponseSuccess(c, http.StatusOK, "If your email is registered, an OTP has been resent.", nil)
		return
	}

	randomOtp := utils.GenerateOtp()
	otpHash, err := utils.HashOtp(randomOtp)
	if err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Internal server error", nil)
		return
	}

	resetRecord, err := repository.GetPasswordResetByUserID(user.ID.String())
	if err != nil {
		newRecord := &models.PasswordReset{
			UserID:       user.ID,
			OTPHash:      otpHash,
			AttemptCount: 0,
			ExpiresAt:    time.Now().Add(15 * time.Minute),
		}
		if err := repository.CreatePasswordReset(newRecord); err != nil {
			utils.ResponseError(c, http.StatusInternalServerError, "Failed to resend OTP", nil)
			return
		}
	} else {
		resetRecord.OTPHash = otpHash
		resetRecord.AttemptCount = 0
		resetRecord.ExpiresAt = time.Now().Add(15 * time.Minute)
		if err := repository.UpdatePasswordReset(resetRecord); err != nil {
			utils.ResponseError(c, http.StatusInternalServerError, "Failed to resend OTP", nil)
			return
		}
	}

	utils.ResponseSuccess(c, http.StatusOK, "OTP resent successfully", gin.H{
		"otp_debug": randomOtp, // REMOVE in production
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

	resetRecord, err := repository.GetPasswordResetByUserID(userID.String())
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Reset token has already been used or expired", nil)
		return
	}

	user, err := repository.GetUserByUUID(userID)
	if err != nil {
		utils.ResponseError(c, http.StatusNotFound, "User not found", nil)
		return
	}

	hashedPassword, err := utils.HashPassword(req.NewPassword)
	if err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to process password update", nil)
		return
	}

	if err := repository.UpdateUserPassword(user.ID, hashedPassword); err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to update password", nil)
		return
	}

	_ = repository.DeletePasswordReset(resetRecord.ID)

	utils.ResponseSuccess(c, http.StatusOK, "Password has been reset successfully", nil)
}