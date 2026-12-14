package http

import (
	"log"
	"net/http"
	"time"

	"attendance-backend/internal/config"
	"attendance-backend/internal/infrastructure/auth/token"
	"attendance-backend/internal/infrastructure/util/ratelimit"
	"attendance-backend/internal/repository"
	"attendance-backend/internal/usecase"
	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

type Handlers struct {
	Auth       *AuthHandler
	User       *UserHandler
	Attendance *AttendanceHandler
	Meeting    *MeetingHandler
	Device     *DeviceHandler
	Sync       *SyncHandler
	Enrollment *EnrollmentHandler
	Audit      *AuditHandler
	Realtime   *RealtimeHandler
	Settings   *SettingsHandler
}

// RouterOptions configures middleware, CORS, trusted proxies, and upload serving for the HTTP router.
type RouterOptions struct {
	Limiter        *ratelimit.TokenBucketLimiter
	AllowedOrigins []string
	TrustedProxies []string
	UploadDir      string
}

func SetupRouter(handlers *Handlers, tokenMaker *token.TokenMaker, deviceUC *usecase.DeviceUseCase, limiters ...*ratelimit.TokenBucketLimiter) *gin.Engine {
	var limiter *ratelimit.TokenBucketLimiter
	if len(limiters) > 0 {
		limiter = limiters[0]
	}
	return SetupRouterWithOptions(handlers, tokenMaker, deviceUC, RouterOptions{
		Limiter:        limiter,
		TrustedProxies: config.DefaultTrustedProxies,
	})
}

func SetupRouterWithOptions(handlers *Handlers, tokenMaker *token.TokenMaker, deviceUC *usecase.DeviceUseCase, opts RouterOptions) *gin.Engine {
	r := gin.Default()
	r.MaxMultipartMemory = 16 << 20 // 16 MiB multipart buffer limit

	if err := r.SetTrustedProxies(opts.TrustedProxies); err != nil {
		log.Printf("⚠️ Invalid trusted proxies configuration (%v): disabling trusted proxies", err)
		_ = r.SetTrustedProxies(nil)
	}

	// Rate Limiting Middleware (In-memory token bucket)
	if opts.Limiter != nil {
		r.Use(RateLimitMiddleware(opts.Limiter))
	}

	// CORS Setup (omitted when AllowedOrigins is empty to enforce same-origin in production)
	if len(opts.AllowedOrigins) > 0 {
		r.Use(cors.New(cors.Config{
			AllowOrigins:  opts.AllowedOrigins,
			AllowMethods:  []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"},
			AllowHeaders:  []string{"Origin", "Content-Length", "Content-Type", "Authorization", "X-API-Key"},
			ExposeHeaders: []string{"Content-Length"},
			MaxAge:        12 * time.Hour,
		}))
	}

	// Health check
	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "service": "attendance-backend-go", "architecture": "clean-architecture"})
	})

	var authUC *usecase.AuthUseCase
	var sessionRepo repository.AuthSessionRepository
	if handlers.Auth != nil && handlers.Auth.authUC != nil {
		authUC = handlers.Auth.authUC
		sessionRepo = authUC.SessionRepository()
	}

	uploadDir := opts.UploadDir
	if uploadDir == "" {
		uploadDir = "data/uploads"
	}

	// Protected static file serving for uploads (avatars & snapshots)
	uploadAuth := UploadAuthMiddleware(tokenMaker, authUC)
	apiUploads := r.Group("/api/uploads")
	apiUploads.Use(uploadAuth)
	apiUploads.Static("/", uploadDir)

	uploads := r.Group("/uploads")
	uploads.Use(uploadAuth)
	uploads.Static("/", uploadDir)

	// Public Auth endpoints
	authGroup := r.Group("/auth")
	{
		authGroup.POST("/login", handlers.Auth.Login)
		authGroup.POST("/refresh", handlers.Auth.Refresh)
		authGroup.POST("/logout", handlers.Auth.Logout)
	}
	r.POST("/api/auth/login", handlers.Auth.Login)
	r.POST("/api/auth/refresh", handlers.Auth.Refresh)
	r.POST("/api/auth/logout", handlers.Auth.Logout)

	// Protected Admin Routes (/api)
	adminAuth := AuthMiddleware(tokenMaker, sessionRepo)
	api := r.Group("/api")
	{
		// Real-time Event Stream (Server-Sent Events)
		if handlers.Realtime != nil {
			api.GET("/realtime/stream", adminAuth, handlers.Realtime.Stream)
		}

		// Auth profile & password change
		api.GET("/auth/me", adminAuth, handlers.Auth.Me)
		api.POST("/auth/change-password", adminAuth, handlers.Auth.ChangePassword)
		api.POST("/auth/activity", adminAuth, handlers.Auth.Activity)

		// Users
		users := api.Group("/users")
		users.Use(adminAuth)
		{
			users.GET("", RequirePermission("users", "enrollment"), handlers.User.List)
			users.POST("", RequirePermission("users"), handlers.User.Create)
			users.GET("/:id", RequirePermission("users", "enrollment"), handlers.User.Get)
			users.PUT("/:id", RequirePermission("users"), handlers.User.Update)
			users.DELETE("/:id", RequirePermission("users"), handlers.User.Delete)
		}

		// Attendance
		attendance := api.Group("/attendance")
		attendance.Use(adminAuth, RequirePermission("attendance"))
		{
			attendance.GET("/pairs", handlers.Attendance.ListPairs)
			attendance.GET("/summary", handlers.Attendance.ListPairs)
			attendance.GET("/events", handlers.Attendance.ListEvents)
			attendance.POST("/manual", handlers.Attendance.ManualAdd)
			attendance.PUT("/pairs/:id", handlers.Attendance.ManualEdit)
			attendance.GET("/unrecognized", handlers.Attendance.ListUnrecognized)
			attendance.POST("/unrecognized/:id/resolve", handlers.Attendance.ResolveUnrecognized)
			attendance.POST("/unrecognized/:id/create-user", handlers.Attendance.CreateUserFromUnrecognized)
			attendance.DELETE("/unrecognized/:id", handlers.Attendance.DeleteUnrecognized)
		}

		// Devices
		devices := api.Group("/devices")
		devices.Use(adminAuth, RequirePermission("devices"))
		{
			devices.GET("", handlers.Device.List)
			devices.GET("/status", handlers.Device.List)
			devices.GET("/:id/metrics", handlers.Device.Metrics)
			devices.POST("", handlers.Device.Register)
			devices.PUT("/:id", handlers.Device.Update)
			devices.PUT("/:id/mode", handlers.Device.UpdateMode)
			devices.DELETE("/:id", handlers.Device.Delete)
		}

		// Meetings
		if handlers.Meeting != nil {
			meetings := api.Group("/meetings")
			meetings.Use(adminAuth)
			{
				meetings.GET("", handlers.Meeting.List)
				meetings.POST("", handlers.Meeting.Create)
				meetings.GET("/:id", handlers.Meeting.Get)
				meetings.PUT("/:id", handlers.Meeting.Update)
				meetings.DELETE("/:id", handlers.Meeting.Delete)
				meetings.GET("/:id/attendees", handlers.Meeting.ListAttendees)
			}
		}

		// Enrollment (Dashboard admin upload)
		enrollment := api.Group("/enrollment")
		enrollment.Use(adminAuth, RequirePermission("enrollment"))
		{
			enrollment.GET("/pending", handlers.Enrollment.Pending)
			enrollment.POST("", handlers.Enrollment.Create)
		}

		// Audit Log
		audit := api.Group("/audit")
		audit.Use(adminAuth, RequirePermission("audit"))
		{
			audit.GET("", handlers.Audit.List)
		}

		// Admins (Dashboard Accounts Management)
		admins := api.Group("/admins")
		admins.Use(adminAuth, RequirePermission("admins"))
		{
			admins.GET("", handlers.Auth.ListAdmins)
			admins.POST("", handlers.Auth.CreateAdmin)
			admins.PUT("/:id", handlers.Auth.UpdateAdmin)
			admins.DELETE("/:id", handlers.Auth.DeleteAdmin)
		}

		// System Settings
		if handlers.Settings != nil {
			settingsGroup := api.Group("/settings")
			settingsGroup.Use(adminAuth)
			{
				settingsGroup.GET("", RequirePermission("settings"), handlers.Settings.Get)
				settingsGroup.PUT("", RequirePermission("settings"), handlers.Settings.Update)
			}
		}
	}

	// Device Sync Endpoints (Protected by Device X-API-Key)
	deviceAuth := DeviceAuthMiddleware(deviceUC)

	registerSyncRoutes := func(g *gin.RouterGroup) {
		g.Use(deviceAuth)
		g.POST("/events", handlers.Sync.SyncEvents)
		g.POST("/heartbeat", handlers.Sync.Heartbeat)
		g.GET("/users", handlers.Sync.SyncUsers)
		g.POST("/enrollment", handlers.Sync.KioskEnrollment)
		g.GET("/enrollment/claim", handlers.Enrollment.Claim)
		g.POST("/enrollment/result", handlers.Enrollment.Result)
		g.POST("/unrecognized", handlers.Sync.SyncUnrecognized)
	}

	// Mount on /sync and /api/sync for Kiosk compatibility
	syncGroup := r.Group("/sync")
	registerSyncRoutes(syncGroup)

	apiSyncGroup := r.Group("/api/sync")
	registerSyncRoutes(apiSyncGroup)

	return r
}
