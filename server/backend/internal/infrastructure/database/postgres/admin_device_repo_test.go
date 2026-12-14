package postgres

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	"attendance-backend/internal/entity"
)

func TestDeviceRepo_MetricsPersistenceAgainstPostgres(t *testing.T) {
	databaseURL := os.Getenv("POSTGRES_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set POSTGRES_TEST_DATABASE_URL to a disposable PostgreSQL database to run this integration test")
	}

	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		t.Fatalf("open PostgreSQL test database: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	if err := db.Ping(); err != nil {
		t.Fatalf("connect to PostgreSQL test database: %v", err)
	}

	var databaseName string
	if err := db.QueryRow("SELECT current_database()").Scan(&databaseName); err != nil {
		t.Fatalf("identify PostgreSQL test database: %v", err)
	}
	if !strings.HasSuffix(strings.ToLower(databaseName), "_test") {
		t.Fatalf("PostgreSQL integration test requires a disposable database ending in _test, got %q", databaseName)
	}

	const testSchema = "metrics_repo_test"
	if _, err := db.Exec("DROP SCHEMA IF EXISTS " + testSchema + " CASCADE; CREATE SCHEMA " + testSchema + "; SET search_path TO " + testSchema); err != nil {
		t.Fatalf("setup isolated test schema: %v", err)
	}
	defer func() {
		_, _ = db.Exec("SET search_path TO public; DROP SCHEMA IF EXISTS " + testSchema + " CASCADE")
	}()

	if err := runMigrations(db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	ctx := context.Background()
	repo := NewDeviceRepository(db)

	now := time.Now().UTC().Truncate(time.Microsecond)
	err = repo.Create(ctx, &entity.Device{
		ID:         "kiosk-pg-test",
		Name:       "PG Test Kiosk",
		Direction:  "AUTO",
		Mode:       "attendance",
		ApiKeyHash: "hash-pg-test",
		Status:     "online",
		CreatedAt:  now,
	})
	if err != nil {
		t.Fatalf("create device: %v", err)
	}

	temp1 := 56.4
	fps1 := 24.2
	t1 := now.Add(-3 * time.Minute)
	inserted, err := repo.RecordMetricSample(ctx, "kiosk-pg-test", &entity.DeviceMetricPoint{
		CPUTemp:       &temp1,
		FPS:           &fps1,
		OutboxPending: 1,
		RecordedAt:    t1,
	}, time.Minute)
	if err != nil {
		t.Fatalf("RecordMetricSample first sample failed: %v", err)
	}
	if !inserted {
		t.Fatal("expected first sample to be inserted into device_metrics_history")
	}

	// Sample within minInterval should go to live buffer but not duplicate DB row
	temp2 := 57.1
	fps2 := 24.5
	insertedWithinInterval, err := repo.RecordMetricSample(ctx, "kiosk-pg-test", &entity.DeviceMetricPoint{
		CPUTemp:       &temp2,
		FPS:           &fps2,
		OutboxPending: 0,
		RecordedAt:    t1.Add(15 * time.Second),
	}, time.Minute)
	if err != nil {
		t.Fatalf("RecordMetricSample within interval failed: %v", err)
	}
	if insertedWithinInterval {
		t.Fatal("expected sample within minInterval to skip DB insert")
	}

	// Sample with nil CPUTemp after minInterval should still insert cleanly
	fps3 := 23.8
	t3 := t1.Add(2 * time.Minute)
	insertedAfterInterval, err := repo.RecordMetricSample(ctx, "kiosk-pg-test", &entity.DeviceMetricPoint{
		CPUTemp:       nil,
		FPS:           &fps3,
		OutboxPending: 2,
		RecordedAt:    t3,
	}, time.Minute)
	if err != nil {
		t.Fatalf("RecordMetricSample after interval with nil cpu_temp failed: %v", err)
	}
	if !insertedAfterInterval {
		t.Fatal("expected sample after minInterval to be inserted into device_metrics_history")
	}

	dbPoints, err := repo.ListMetrics(ctx, "kiosk-pg-test", now.Add(-1*time.Hour), 100)
	if err != nil {
		t.Fatalf("ListMetrics failed: %v", err)
	}
	if len(dbPoints) != 2 {
		t.Fatalf("expected 2 persisted DB points, got %d", len(dbPoints))
	}

	livePoints, err := repo.ListLiveMetrics(ctx, "kiosk-pg-test")
	if err != nil {
		t.Fatalf("ListLiveMetrics failed: %v", err)
	}
	if len(livePoints) != 3 {
		t.Fatalf("expected 3 merged live points, got %d", len(livePoints))
	}

	// Fresh repo (simulating backend restart with empty in-memory liveBuffer) still reads persisted history
	restartedRepo := NewDeviceRepository(db)
	afterRestartPoints, err := restartedRepo.ListLiveMetrics(ctx, "kiosk-pg-test")
	if err != nil {
		t.Fatalf("ListLiveMetrics after restart failed: %v", err)
	}
	if len(afterRestartPoints) != 2 {
		t.Fatalf("expected 2 persisted points after restart, got %d", len(afterRestartPoints))
	}

	// Range query & daily aggregation in Asia/Bangkok
	rangePoints, err := restartedRepo.ListMetricsBetween(ctx, "kiosk-pg-test", t1, t3, 100)
	if err != nil {
		t.Fatalf("ListMetricsBetween failed: %v", err)
	}
	if len(rangePoints) != 1 {
		t.Fatalf("expected 1 point in half-open [t1, t3) range, got %d", len(rangePoints))
	}

	daily, err := restartedRepo.ListDailyMetrics(ctx, "kiosk-pg-test", now.Add(-24*time.Hour))
	if err != nil {
		t.Fatalf("ListDailyMetrics failed: %v", err)
	}
	if len(daily) == 0 {
		t.Fatal("expected at least 1 daily aggregated row")
	}
}
