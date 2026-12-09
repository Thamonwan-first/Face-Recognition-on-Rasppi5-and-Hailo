package http

import (
	"log"
	"net/http"
	"strings"
	"time"

	"attendance-backend/internal/infrastructure/auth/token"
	"attendance-backend/internal/repository"
	"attendance-backend/internal/usecase"
	"github.com/gin-gonic/gin"
)

const (
	ContextAdminKey  = "admin_claims"
	ContextDeviceKey = "authenticated_device"
)

func respondInternalError(c *gin.Context, err error) {
	log.Printf("HTTP %s %s internal error: %v", c.Request.Method, c.Request.URL.Path, err)
	c.JSON(http.StatusInternalServerError, gin.H{"error": "Internal server error"})
}

func authenticateBearer(c *gin.Context, tokenMaker *token.TokenMaker, sessionRepo repository.AuthSessionRepository) (*token.Claims, int, string) {
	authHeader := c.GetHeader("Authorization")
	if authHeader == "" {
		return nil, http.StatusUnauthorized, "Authorization header required"
	}

	fields := strings.Fields(authHeader)
	if len(fields) != 2 || strings.ToLower(fields[0]) != "bearer" {
		return nil, http.StatusUnauthorized, "Invalid authorization header format"
	}

	claims, err := tokenMaker.VerifyToken(fields[1])
	if err != nil {
		return nil, http.StatusUnauthorized, "Invalid or expired token"
	}
	if sessionRepo == nil || claims.SessionID == "" {
		return nil, http.StatusUnauthorized, "Session is no longer valid"
	}
	active, err := sessionRepo.IsActive(c.Request.Context(), claims.SessionID, time.Now().UTC(), usecase.SessionIdleTTL)
	if err != nil {
		return nil, http.StatusInternalServerError, "Unable to validate session"
	}
	if !active {
		return nil, http.StatusUnauthorized, "Session expired"
	}
	return claims, 0, ""
}

func AuthMiddleware(tokenMaker *token.TokenMaker, sessionRepo repository.AuthSessionRepository) gin.HandlerFunc {
	return func(c *gin.Context) {
		claims, status, errMsg := authenticateBearer(c, tokenMaker, sessionRepo)
		if errMsg != "" {
			c.AbortWithStatusJSON(status, gin.H{"error": errMsg})
			return
		}

		c.Set(ContextAdminKey, claims)
		c.Next()
	}
}

// UploadAuthMiddleware protects uploaded images via either a Bearer access token or an active HttpOnly refresh_token session cookie.
func UploadAuthMiddleware(tokenMaker *token.TokenMaker, authUC *usecase.AuthUseCase) gin.HandlerFunc {
	return func(c *gin.Context) {
		var sessionRepo repository.AuthSessionRepository
		if authUC != nil {
			sessionRepo = authUC.SessionRepository()
		}

		if c.GetHeader("Authorization") != "" {
			claims, status, errMsg := authenticateBearer(c, tokenMaker, sessionRepo)
			if errMsg != "" {
				c.AbortWithStatusJSON(status, gin.H{"error": errMsg})
				return
			}
			c.Set(ContextAdminKey, claims)
			c.Header("Cache-Control", "private, no-store")
			c.Next()
			return
		}

		if authUC != nil {
			if refreshToken, err := c.Cookie(refreshCookieName); err == nil && refreshToken != "" {
				active, checkErr := authUC.ValidateRefreshSession(c.Request.Context(), refreshToken)
				if checkErr != nil {
					c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "Unable to validate session"})
					return
				}
				if active {
					c.Header("Cache-Control", "private, no-store")
					c.Next()
					return
				}
			}
		}

		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "Authentication required"})
	}
}

func RequirePermission(perms ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		claimsVal, exists := c.Get(ContextAdminKey)
		if !exists {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
			return
		}
		claims := claimsVal.(*token.Claims)

		// Super Admin passes all
		if claims.Role == "admin" {
			c.Next()
			return
		}

		// Check if user has '*' or any of the required permissions
		for _, userPerm := range claims.Permissions {
			if userPerm == "*" {
				c.Next()
				return
			}
			for _, requiredPerm := range perms {
				if userPerm == requiredPerm {
					c.Next()
					return
				}
			}
		}

		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "ไม่มีสิทธิ์เข้าถึงส่วนนี้"})
	}
}

func DeviceAuthMiddleware(deviceUC *usecase.DeviceUseCase) gin.HandlerFunc {
	return func(c *gin.Context) {
		apiKey := c.GetHeader("X-API-Key")
		if apiKey == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "X-API-Key header required"})
			return
		}

		device, err := deviceUC.AuthenticateDevice(c.Request.Context(), apiKey)
		if err != nil || device == nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "Invalid or revoked device API key"})
			return
		}

		c.Set(ContextDeviceKey, device)
		if clientIP := c.ClientIP(); clientIP != "" && device.IPAddress != clientIP {
			device.IPAddress = clientIP
			_ = deviceUC.UpdateIP(c.Request.Context(), device.ID, clientIP)
		}
		c.Next()
	}
}
