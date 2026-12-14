package usecase_test

import (
	"context"
	"testing"
	"time"

	"attendance-backend/internal/entity"
	"attendance-backend/internal/usecase"
)

func TestDeviceUseCase_Update(t *testing.T) {
	ctx := context.Background()

	initialDevice := &entity.Device{
		ID:        "kiosk-01",
		Name:      "เครื่องหน้าประตู",
		Location:  "อาคาร 1 ชั้น 1",
		Direction: "AUTO",
		Mode:      "attendance",
		CreatedAt: time.Now().UTC(),
	}

	devRepo := &mockDeviceRepo{
		devices: []*entity.Device{initialDevice},
	}

	deviceUC := usecase.NewDeviceUseCase(devRepo, nil)

	t.Run("success update with all valid fields", func(t *testing.T) {
		dto := &usecase.UpdateDeviceDTO{
			Name:      "ตู้หน้าห้องประชุม 1",
			Location:  "อาคาร 2 ชั้น 3",
			Direction: "in",
			Mode:      "meeting",
		}
		updated, err := deviceUC.Update(ctx, "admin-01", "kiosk-01", dto)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if updated.Name != "ตู้หน้าห้องประชุม 1" {
			t.Errorf("expected name 'ตู้หน้าห้องประชุม 1', got '%s'", updated.Name)
		}
		if updated.Location != "อาคาร 2 ชั้น 3" {
			t.Errorf("expected location 'อาคาร 2 ชั้น 3', got '%s'", updated.Location)
		}
		if updated.Direction != "IN" {
			t.Errorf("expected direction normalized to 'IN', got '%s'", updated.Direction)
		}
		if updated.Mode != "meeting" {
			t.Errorf("expected mode 'meeting', got '%s'", updated.Mode)
		}
	})

	t.Run("clear location with empty string", func(t *testing.T) {
		dto := &usecase.UpdateDeviceDTO{
			Name:     "ตู้หน้าห้องประชุม 1",
			Location: "",
		}
		updated, err := deviceUC.Update(ctx, "admin-01", "kiosk-01", dto)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if updated.Location != "" {
			t.Errorf("expected location to be cleared, got '%s'", updated.Location)
		}
	})

	t.Run("invalid direction is ignored", func(t *testing.T) {
		dto := &usecase.UpdateDeviceDTO{
			Direction: "INVALID_DIR",
		}
		updated, err := deviceUC.Update(ctx, "admin-01", "kiosk-01", dto)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if updated.Direction != "IN" { // retained previous valid direction
			t.Errorf("expected direction to remain 'IN', got '%s'", updated.Direction)
		}
	})

	t.Run("invalid mode falls back to attendance", func(t *testing.T) {
		dto := &usecase.UpdateDeviceDTO{
			Mode: "unknown_mode",
		}
		updated, err := deviceUC.Update(ctx, "admin-01", "kiosk-01", dto)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if updated.Mode != "attendance" {
			t.Errorf("expected mode fallback to 'attendance', got '%s'", updated.Mode)
		}
	})

	t.Run("device not found returns error", func(t *testing.T) {
		dto := &usecase.UpdateDeviceDTO{Name: "Non-existent"}
		_, err := deviceUC.Update(ctx, "admin-01", "unknown-device", dto)
		if err == nil {
			t.Error("expected error for non-existent device, got nil")
		}
	})
}

func TestDeviceUseCase_GetMetricsSummaryAndDownsampling(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()

	samples := make([]*entity.DeviceMetricPoint, 0, 300)
	for i := 0; i < 300; i++ {
		temp := 50.0 + float64(i%20)
		fps := 20.0 + float64(i%5)
		samples = append(samples, &entity.DeviceMetricPoint{
			CPUTemp:    &temp,
			FPS:        &fps,
			RecordedAt: now.Add(-time.Duration(300-i) * time.Minute),
		})
	}

	devRepo := &mockDeviceRepo{
		devices: []*entity.Device{{ID: "kiosk-01", Name: "Front"}},
		metrics: samples,
	}
	deviceUC := usecase.NewDeviceUseCase(devRepo, nil)

	resp, err := deviceUC.GetMetrics(ctx, "kiosk-01", 9999)
	if err != nil {
		t.Fatalf("GetMetrics failed: %v", err)
	}
	if resp.Hours != 720 {
		t.Fatalf("expected hours clamped to 720, got %d", resp.Hours)
	}
	if resp.Summary.Count != 300 {
		t.Fatalf("expected exact summary count 300, got %d", resp.Summary.Count)
	}
	if resp.Summary.MaxCPUTemp == nil || *resp.Summary.MaxCPUTemp != 69.0 {
		t.Fatalf("expected max_cpu_temp 69.0, got %v", resp.Summary.MaxCPUTemp)
	}
	if resp.Summary.MinFPS == nil || *resp.Summary.MinFPS != 20.0 {
		t.Fatalf("expected min_fps 20.0, got %v", resp.Summary.MinFPS)
	}
	if len(resp.Points) > 240 {
		t.Fatalf("expected downsampled points <= 240, got %d", len(resp.Points))
	}
}

func TestDeviceUseCase_GetMetricsMergesLiveBufferIntoRange(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	tempDB := 50.0
	fpsDB := 20.0
	tempLive1 := 52.0
	fpsLive1 := 24.0
	tempLive2 := 53.0
	fpsLive2 := 25.0

	devRepo := &mockDeviceRepo{
		devices: []*entity.Device{{ID: "kiosk-01", Name: "Front"}},
		metrics: []*entity.DeviceMetricPoint{
			{CPUTemp: &tempDB, FPS: &fpsDB, RecordedAt: now.Add(-2 * time.Minute)},
		},
		liveMetrics: []*entity.DeviceMetricPoint{
			{CPUTemp: &tempDB, FPS: &fpsDB, RecordedAt: now.Add(-2 * time.Minute)},
			{CPUTemp: &tempLive1, FPS: &fpsLive1, RecordedAt: now.Add(-10 * time.Second)},
			{CPUTemp: &tempLive2, FPS: &fpsLive2, RecordedAt: now.Add(-5 * time.Second)},
		},
	}
	deviceUC := usecase.NewDeviceUseCase(devRepo, nil)

	resp, err := deviceUC.GetMetrics(ctx, "kiosk-01", 24)
	if err != nil {
		t.Fatalf("GetMetrics failed: %v", err)
	}
	if len(resp.Points) != 3 || resp.Summary.Count != 3 {
		t.Fatalf("expected 3 merged points in 24h range, got points=%d count=%d", len(resp.Points), resp.Summary.Count)
	}
	if resp.Summary.LatestCPUTemp == nil || *resp.Summary.LatestCPUTemp != 53.0 {
		t.Fatalf("expected latest_cpu_temp 53.0, got %v", resp.Summary.LatestCPUTemp)
	}
}

func TestDeviceUseCase_GetMetricsForDate(t *testing.T) {
	ctx := context.Background()
	bangkok := time.FixedZone("Asia/Bangkok", 7*3600)
	targetDayStart := time.Date(2026, 12, 10, 0, 0, 0, 0, bangkok).UTC()

	tempPrev := 48.0
	tempDay := 55.5
	fpsDay := 24.0
	tempNext := 61.0

	devRepo := &mockDeviceRepo{
		devices: []*entity.Device{{ID: "kiosk-01", Name: "Front"}},
		metrics: []*entity.DeviceMetricPoint{
			{CPUTemp: &tempPrev, RecordedAt: targetDayStart.Add(-1 * time.Minute)},
			{CPUTemp: &tempDay, FPS: &fpsDay, RecordedAt: targetDayStart.Add(9 * time.Hour)},
			{CPUTemp: &tempNext, RecordedAt: targetDayStart.Add(24 * time.Hour)},
		},
	}
	deviceUC := usecase.NewDeviceUseCase(devRepo, nil)

	resp, err := deviceUC.GetMetricsForDate(ctx, "kiosk-01", "2026-12-10")
	if err != nil {
		t.Fatalf("GetMetricsForDate failed: %v", err)
	}
	if resp.Date != "2026-12-10" {
		t.Fatalf("expected date 2026-12-10, got %q", resp.Date)
	}
	if len(resp.Points) != 1 || resp.Summary.Count != 1 {
		t.Fatalf("expected 1 point on 2026-12-10, got points=%d count=%d", len(resp.Points), resp.Summary.Count)
	}
	if resp.Summary.LatestCPUTemp == nil || *resp.Summary.LatestCPUTemp != 55.5 {
		t.Fatalf("expected latest_cpu_temp 55.5, got %v", resp.Summary.LatestCPUTemp)
	}

	if _, err := deviceUC.GetMetricsForDate(ctx, "kiosk-01", "invalid-date"); err == nil {
		t.Fatal("expected error for invalid date")
	}
}

func TestDeviceUseCase_GetDailyMetrics(t *testing.T) {
	ctx := context.Background()
	avg1, max1, fps1, minFps1 := 50.0, 58.0, 25.0, 22.0
	avg2, max2, fps2, minFps2 := 60.0, 66.0, 23.0, 19.5

	devRepo := &mockDeviceRepo{
		devices: []*entity.Device{{ID: "kiosk-01", Name: "Front"}},
		dailyMetrics: []*entity.DeviceDailyMetric{
			{Date: "2026-12-10", Count: 10, AvgCPUTemp: &avg1, MaxCPUTemp: &max1, AvgFPS: &fps1, MinFPS: &minFps1},
			{Date: "2026-12-11", Count: 30, AvgCPUTemp: &avg2, MaxCPUTemp: &max2, AvgFPS: &fps2, MinFPS: &minFps2},
		},
	}
	deviceUC := usecase.NewDeviceUseCase(devRepo, nil)

	resp, err := deviceUC.GetDailyMetrics(ctx, "kiosk-01", 99)
	if err != nil {
		t.Fatalf("GetDailyMetrics failed: %v", err)
	}
	if resp.Days != 30 {
		t.Fatalf("expected days clamped to 30, got %d", resp.Days)
	}
	if len(resp.Daily) != 2 || resp.Summary.Count != 40 {
		t.Fatalf("expected 2 daily rows with total count 40, got daily=%d count=%d", len(resp.Daily), resp.Summary.Count)
	}
	if resp.Summary.AvgCPUTemp == nil || *resp.Summary.AvgCPUTemp != 57.5 {
		t.Fatalf("expected weighted avg_cpu_temp 57.5, got %v", resp.Summary.AvgCPUTemp)
	}
	if resp.Summary.MaxCPUTemp == nil || *resp.Summary.MaxCPUTemp != 66.0 {
		t.Fatalf("expected max_cpu_temp 66.0, got %v", resp.Summary.MaxCPUTemp)
	}
	if resp.Summary.MinFPS == nil || *resp.Summary.MinFPS != 19.5 {
		t.Fatalf("expected min_fps 19.5, got %v", resp.Summary.MinFPS)
	}
}
