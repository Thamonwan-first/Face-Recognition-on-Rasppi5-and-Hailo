package main

import (
	"context"
	"log"
	"os"
	"time"

	"attendance-backend/internal/config"
	"attendance-backend/internal/delivery/http"
	"attendance-backend/internal/infrastructure/auth/token"
	"attendance-backend/internal/infrastructure/database/postgres"
	"attendance-backend/internal/infrastructure/util/broker"
	"attendance-backend/internal/infrastructure/util/ratelimit"
	"attendance-backend/internal/usecase"
)

func main() {
	log.Println("==================================================")
	log.Println("🚀 Starting Face Recognition Backend (PostgreSQL)")
	log.Println("==================================================")

	cfg := config.Load()

	_ = os.MkdirAll(cfg.UploadDir, 0755)
	_ = os.MkdirAll("data/uploads/avatars", 0755)
	_ = os.MkdirAll("data/uploads/snapshots/unrecognized", 0755)

	// 1. Infrastructure: PostgreSQL Database Initialization
	pgDB, err := postgres.NewPostgresDB(cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("Failed to initialize PostgreSQL database: %v", err)
	}
	defer pgDB.Close()
	log.Println("🐘 PostgreSQL database connected and schema ready.")

	adminRepo := postgres.NewAdminRepository(pgDB)
	sessionRepo := postgres.NewAuthSessionRepository(pgDB)
	deviceRepo := postgres.NewDeviceRepository(pgDB)
	userRepo := postgres.NewUserRepository(pgDB)
	attendanceRepo := postgres.NewAttendanceRepository(pgDB)
	enrollmentRepo := postgres.NewEnrollmentRepository(pgDB)
	auditRepo := postgres.NewAuditRepository(pgDB)
	settingsRepo := postgres.NewSettingsRepository(pgDB)
	meetingRepo := postgres.NewMeetingRepository(pgDB)

	// 2. Infrastructure: Security Token Maker
	tokenMaker := token.NewTokenMaker(cfg.JWTSecret)

	// 3. Core: Use Cases
	authUC := usecase.NewAuthUseCase(adminRepo, auditRepo, tokenMaker, sessionRepo)
	deviceUC := usecase.NewDeviceUseCase(deviceRepo, auditRepo)
	userUC := usecase.NewUserUseCase(userRepo, auditRepo)
	meetingUC := usecase.NewMeetingUseCase(meetingRepo, deviceRepo, userRepo, auditRepo)
	enrollmentUC := usecase.NewEnrollmentUseCase(enrollmentRepo, userRepo, cfg.UploadDir, auditRepo, deviceRepo)
	attendanceUC := usecase.NewAttendanceUseCase(attendanceRepo, auditRepo, userRepo, settingsRepo, deviceRepo, meetingUC, enrollmentUC)
	syncUC := usecase.NewSyncUseCase(deviceRepo, userRepo, attendanceUC, enrollmentRepo)
	syncUC.SetMeetingRepo(meetingRepo)
	syncUC.SetSettingsRepo(settingsRepo)
	auditUC := usecase.NewAuditUseCase(auditRepo)
	settingsUC := usecase.NewSettingsUseCase(settingsRepo, auditRepo)

	// 4. Infrastructure: Real-time Event Broker (SSE)
	eventBroker := broker.NewEventBroker()

	// 5. Adapters: HTTP Handlers
	handlers := &http.Handlers{
		Auth:       http.NewAuthHandler(authUC),
		User:       http.NewUserHandler(userUC),
		Attendance: http.NewAttendanceHandler(attendanceUC, eventBroker),
		Meeting:    http.NewMeetingHandler(meetingUC, eventBroker),
		Device:     http.NewDeviceHandler(deviceUC, eventBroker),
		Sync:       http.NewSyncHandler(syncUC, eventBroker),
		Enrollment: http.NewEnrollmentHandler(enrollmentUC, eventBroker, auditRepo, userRepo),
		Audit:      http.NewAuditHandler(auditUC),
		Realtime:   http.NewRealtimeHandler(eventBroker),
		Settings:   http.NewSettingsHandler(settingsUC, eventBroker),
	}

	// 6. Infrastructure: In-Memory Token Bucket Rate Limiter
	// 20 requests/sec with burst capacity of 40 tokens, 10 min TTL
	rateLimiter := ratelimit.NewTokenBucketLimiter(20.0, 40, 10*time.Minute)
	defer rateLimiter.Close()

	// 7. Router Setup
	router := http.SetupRouter(handlers, tokenMaker, deviceUC, rateLimiter)

	// 8. Background Watcher: Instant Device Offline Detection (runs every 2s)
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			res, err := pgDB.ExecContext(ctx, `
				UPDATE devices 
				SET status = 'offline' 
				WHERE status = 'online' 
				  AND last_seen IS NOT NULL 
				  AND last_seen < NOW() - INTERVAL '10 seconds'
			`)
			cancel()
			if err == nil {
				if rows, _ := res.RowsAffected(); rows > 0 {
					eventBroker.Publish(broker.Event{
						Type:    "device",
						Payload: map[string]interface{}{"status": "offline", "count": rows},
					})
				}
			}
		}
	}()

	// 9. Background Watcher: Automatic Meeting Status Transitions (runs every 10s)
	go func() {
		// Run initial check on startup
		initCtx, initCancel := context.WithTimeout(context.Background(), 5*time.Second)
		if changed, err := meetingUC.AutoSyncStatuses(initCtx); err == nil && changed > 0 {
			eventBroker.Publish(broker.Event{
				Type:    "meeting",
				Payload: map[string]interface{}{"action": "status_auto_updated", "changed_count": changed},
			})
		}
		initCancel()

		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			changed, err := meetingUC.AutoSyncStatuses(ctx)
			cancel()
			if err == nil && changed > 0 {
				eventBroker.Publish(broker.Event{
					Type:    "meeting",
					Payload: map[string]interface{}{"action": "status_auto_updated", "changed_count": changed},
				})
			}
		}
	}()

	// 10. Background Cleanup: Remove source images from expired enrollment jobs.
	go func() {
		cleanupExpiredJobs := func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := enrollmentUC.CleanupExpiredJobs(ctx); err != nil {
				log.Printf("Failed cleaning expired enrollment images: %v", err)
			}
		}

		cleanupExpiredJobs()
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			cleanupExpiredJobs()
		}
	}()

	log.Printf("Server listening on :%s", cfg.Port)
	if err := router.Run(":" + cfg.Port); err != nil {
		log.Fatalf("Server failed to run: %v", err)
	}
}
