package middleware

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

type bodyCaptureWriter struct {
	gin.ResponseWriter
	body bytes.Buffer
}

func (w *bodyCaptureWriter) Write(b []byte) (int, error) {
	w.body.Write(b)
	return w.ResponseWriter.Write(b)
}

// IdempotencyMiddleware enforces safe replay when clients send an `Idempotency-Key` header.
func IdempotencyMiddleware(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		key := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
		if key == "" || (c.Request.Method != http.MethodPost && c.Request.Method != http.MethodPut && c.Request.Method != http.MethodPatch) {
			c.Next()
			return
		}
		if len(key) > 120 {
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "Idempotency-Key exceeds 120 characters"})
			return
		}

		// Read and restore body to compute request hash
		rawBody, _ := io.ReadAll(io.LimitReader(c.Request.Body, 2<<20))
		c.Request.Body = io.NopCloser(bytes.NewBuffer(rawBody))
		hashSum := sha256.Sum256(rawBody)
		reqHash := hex.EncodeToString(hashSum[:])

		var userIDPtr *uuid.UUID
		if val, ok := c.Get("userId"); ok {
			if s, ok := val.(string); ok {
				if parsed, err := uuid.Parse(s); err == nil {
					userIDPtr = &parsed
				}
			}
		}

		ctx := c.Request.Context()
		var existing models.IdempotencyKey
		query := db.WithContext(ctx).Where("idempotency_key = ? AND method = ? AND path = ? AND expires_at > ?",
			key, c.Request.Method, c.FullPath(), time.Now())
		if userIDPtr != nil {
			query = query.Where("user_id = ?", *userIDPtr)
		}

		if err := query.First(&existing).Error; err == nil {
			if existing.RequestHash != reqHash {
				c.AbortWithStatusJSON(http.StatusConflict, gin.H{"error": "Idempotency-Key reused with different request body"})
				return
			}
			if existing.StatusCode != nil && len(existing.ResponseBody) > 0 {
				c.Header("X-Idempotency-Replayed", "true")
				c.Data(*existing.StatusCode, "application/json; charset=utf-8", existing.ResponseBody)
				c.Abort()
				return
			}
			if existing.LockedUntil != nil && time.Now().Before(*existing.LockedUntil) {
				c.AbortWithStatusJSON(http.StatusConflict, gin.H{"error": "Request is already being processed"})
				return
			}
		}

		lockUntil := time.Now().Add(30 * time.Second)
		record := models.IdempotencyKey{
			IdempotencyKey: key,
			UserID:         userIDPtr,
			Method:         c.Request.Method,
			Path:           c.FullPath(),
			RequestHash:    reqHash,
			LockedUntil:    &lockUntil,
			ExpiresAt:      time.Now().Add(24 * time.Hour),
		}
		if err := db.WithContext(ctx).Create(&record).Error; err != nil {
			c.AbortWithStatusJSON(http.StatusConflict, gin.H{"error": "Concurrent duplicate request detected"})
			return
		}

		capture := &bodyCaptureWriter{ResponseWriter: c.Writer}
		c.Writer = capture
		c.Next()

		statusCode := capture.Status()
		if statusCode >= 500 {
			// Allow client to retry server failures
			_ = db.WithContext(ctx).Delete(&record).Error
			return
		}

		var bodyJSON datatypes.JSON
		if len(capture.body.Bytes()) > 0 {
			bodyJSON = datatypes.JSON(capture.body.Bytes())
		}
		_ = db.WithContext(ctx).Model(&record).Updates(map[string]any{
			"status_code":   &statusCode,
			"response_body": bodyJSON,
			"locked_until":  nil,
		}).Error
	}
}