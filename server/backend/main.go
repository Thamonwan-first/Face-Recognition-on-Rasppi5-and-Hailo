package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"attendance-backend/internal/config"
	deliveryhttp "attendance-backend/internal/delivery/http"
	"attendance-backend/internal/infrastructure/auth/token"
	"attendance-backend/internal/infrastructure/database/postgres"
	"attendance-backend/internal/infrastructure/util/broker"
	"attendance-backend/internal/infrastructure/util/ratelimit"
	"attendance-backend/internal/usecase"
	"github.com/gin-gonic/gin"
)

func main() {
	if err := run(); err != nil {
		log.Printf("Backend stopped with error: %v", err)
		os.Exit(1)
	}
}

func run() error {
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
		return fmt.Errorf("initialize PostgreSQL database: %w", err)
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
	handlers := &deliveryhttp.Handlers{
		Auth:       deliveryhttp.NewAuthHandler(authUC),
		User:       deliveryhttp.NewUserHandler(userUC),
		Attendance: deliveryhttp.NewAttendanceHandler(attendanceUC, eventBroker),
		Meeting:    deliveryhttp.NewMeetingHandler(meetingUC, eventBroker),
		Device:     deliveryhttp.NewDeviceHandler(deviceUC, eventBroker),
		Sync:       deliveryhttp.NewSyncHandler(syncUC, eventBroker),
		Enrollment: deliveryhttp.NewEnrollmentHandler(enrollmentUC, eventBroker, auditRepo, userRepo),
		Audit:      deliveryhttp.NewAuditHandler(auditUC),
		Realtime:   deliveryhttp.NewRealtimeHandler(eventBroker),
		Settings:   deliveryhttp.NewSettingsHandler(settingsUC, eventBroker),
	}

	// 6. Infrastructure: In-Memory Token Bucket Rate Limiter
	// 20 requests/sec with burst capacity of 40 tokens, 10 min TTL
	rateLimiter := ratelimit.NewTokenBucketLimiter(20.0, 40, 10*time.Minute)
	defer rateLimiter.Close()

	// 7. Router Setup
	if cfg.IsProd {
		gin.SetMode(gin.ReleaseMode)
	}
	router := deliveryhttp.SetupRouterWithOptions(handlers, tokenMaker, deviceUC, deliveryhttp.RouterOptions{
		Limiter:        rateLimiter,
		AllowedOrigins: cfg.CORSAllowedOrigins,
		TrustedProxies: cfg.TrustedProxies,
	})

	signalCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	workerCtx, cancelWorkers := context.WithCancel(context.Background())
	var workers sync.WaitGroup

	// 8. Background Watcher: Instant Device Offline Detection (runs every 2s)
	workers.Add(1)
	go func() {
		defer workers.Done()
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-workerCtx.Done():
				return
			case <-ticker.C:
			}

			ctx, cancel := context.WithTimeout(workerCtx, 2*time.Second)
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
	workers.Add(1)
	go func() {
		defer workers.Done()
		// Run initial check on startup
		initCtx, initCancel := context.WithTimeout(workerCtx, 5*time.Second)
		if changed, err := meetingUC.AutoSyncStatuses(initCtx); err == nil && changed > 0 {
			eventBroker.Publish(broker.Event{
				Type:    "meeting",
				Payload: map[string]interface{}{"action": "status_auto_updated", "changed_count": changed},
			})
		}
		initCancel()

		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-workerCtx.Done():
				return
			case <-ticker.C:
				ctx, cancel := context.WithTimeout(workerCtx, 5*time.Second)
				changed, err := meetingUC.AutoSyncStatuses(ctx)
				cancel()
				if err == nil && changed > 0 {
					eventBroker.Publish(broker.Event{
						Type:    "meeting",
						Payload: map[string]interface{}{"action": "status_auto_updated", "changed_count": changed},
					})
				}
			}
		}
	}()

	// 10. Background Cleanup: Remove source images from expired enrollment jobs and old device metrics.
	workers.Add(1)
	go func() {
		runCleanup := func() {
			ctx, cancel := context.WithTimeout(workerCtx, 30*time.Second)
			defer cancel()
			if err := enrollmentUC.CleanupExpiredJobs(ctx); err != nil {
				log.Printf("Failed cleaning expired enrollment images: %v", err)
			}
			if err := deviceUC.PruneOldMetrics(ctx, 30*24*time.Hour); err != nil {
				log.Printf("Failed pruning old device metrics: %v", err)
			}
		}

		runCleanup()
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-workerCtx.Done():
				return
			case <-ticker.C:
				runCleanup()
			}
		}
	}()

	log.Printf("Server listening on :%s", cfg.Port)
	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	serverErrors := make(chan error, 1)
	go func() {
		err := server.ListenAndServe()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErrors <- err
			return
		}
		serverErrors <- nil
	}()

	var serverErr error
	select {
	case <-signalCtx.Done():
		log.Println("Shutdown signal received.")
	case serverErr = <-serverErrors:
	}

	cancelWorkers()

	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("Graceful HTTP shutdown failed; forcing close: %v", err)
		if closeErr := server.Close(); closeErr != nil {
			log.Printf("Force-closing HTTP server failed: %v", closeErr)
		}
	}

	workers.Wait()
	if serverErr != nil {
		return fmt.Errorf("HTTP server failed: %w", serverErr)
	}
	log.Println("Backend shutdown complete.")
	return nil
}
