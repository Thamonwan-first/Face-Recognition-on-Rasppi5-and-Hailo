package http

import (
	"net/http"
	"strings"

	"attendance-backend/internal/infrastructure/util/ratelimit"
	"github.com/gin-gonic/gin"
)

// RateLimitMiddleware applies in-memory token bucket rate limiting per client IP
func RateLimitMiddleware(limiter *ratelimit.TokenBucketLimiter) gin.HandlerFunc {
	return func(c *gin.Context) {
		// Device sync endpoints with valid API key bypass general dashboard rate limit
		if c.GetHeader("X-API-Key") != "" {
			c.Next()
			return
		}

		// Static upload files (avatars & snapshots) bypass rate limit so dashboard pages with many images load cleanly
		path := c.Request.URL.Path
		if strings.HasPrefix(path, "/api/uploads/") || strings.HasPrefix(path, "/uploads/") {
			c.Next()
			return
		}

		clientIP := c.ClientIP()
		if !limiter.Allow(clientIP) {
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"error":   "Too Many Requests",
				"message": "คำขอถี่เกินไป กรุณารอสักครู่แล้วลองใหม่อีกครั้ง",
			})
			return
		}

		c.Next()
	}
}
