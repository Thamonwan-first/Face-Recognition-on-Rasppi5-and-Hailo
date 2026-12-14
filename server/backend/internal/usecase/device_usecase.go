package usecase

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"attendance-backend/internal/entity"
	"attendance-backend/internal/repository"
	"attendance-backend/internal/infrastructure/auth/hasher"
)

type DeviceUseCase struct {
	deviceRepo repository.DeviceRepository
	auditRepo  repository.AuditRepository
}

func NewDeviceUseCase(deviceRepo repository.DeviceRepository, auditRepo repository.AuditRepository) *DeviceUseCase {
	return &DeviceUseCase{
		deviceRepo: deviceRepo,
		auditRepo:  auditRepo,
	}
}

type DeviceDTO struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Location  string `json:"location"`
	Direction string `json:"direction"`
	IPAddress string `json:"ip_address"`
}

type RegisterDeviceResponse struct {
	Device *entity.Device `json:"device"`
	APIKey string         `json:"api_key"`
}

func (uc *DeviceUseCase) List(ctx context.Context) ([]*entity.Device, error) {
	devices, err := uc.deviceRepo.List(ctx)
	if err != nil {
		return nil, err
	}

	threshold := 10 * time.Second
	if secStr := os.Getenv("DEVICE_OFFLINE_THRESHOLD_SECONDS"); secStr != "" {
		if sec, err := strconv.Atoi(secStr); err == nil && sec > 0 {
			threshold = time.Duration(sec) * time.Second
		}
	}

	now := time.Now().UTC()
	for _, d := range devices {
		if d.RevokedAt != nil {
			d.Status = "revoked"
		} else if d.LastSeen != nil && now.Sub(d.LastSeen.UTC()) <= threshold {
			d.Status = "online"
		} else {
			d.Status = "offline"
		}

		if d.State != nil {
			d.CPUTemp = d.State.CPUTemp
			d.FPS = d.State.FPS
			d.OutboxPending = d.State.OutboxPending
		}
	}

	return devices, nil
}

func (uc *DeviceUseCase) Register(ctx context.Context, adminID string, dto *DeviceDTO) (*RegisterDeviceResponse, error) {
	if dto.ID == "" {
		return nil, fmt.Errorf("%w: device id is required", entity.ErrInvalidInput)
	}
	if dto.Name == "" {
		dto.Name = dto.ID
	}
	if dto.Direction == "" {
		dto.Direction = "AUTO"
	}

	rawBytes := make([]byte, 32)
	_, _ = rand.Read(rawBytes)
	apiKey := hex.EncodeToString(rawBytes)

	hash := hasher.HashAPIKey(apiKey)

	now := time.Now().UTC()
	device := &entity.Device{
		ID:         dto.ID,
		Name:       dto.Name,
		Location:   dto.Location,
		Direction:  dto.Direction,
		IPAddress:  dto.IPAddress,
		ApiKeyHash: hash,
		Status:     "offline",
		CreatedAt:  now,
	}

	if err := uc.deviceRepo.Create(ctx, device); err != nil {
		return nil, err
	}

	_ = uc.auditRepo.Log(ctx, &entity.AuditLog{
		AdminID:    &adminID,
		Action:     "device.register",
		TargetType: "device",
		TargetID:   device.ID,
		CreatedAt:  now,
	})

	return &RegisterDeviceResponse{
		Device: device,
		APIKey: apiKey,
	}, nil
}

func (uc *DeviceUseCase) AuthenticateDevice(ctx context.Context, apiKey string) (*entity.Device, error) {
	if apiKey == "" {
		return nil, entity.ErrUnauthorized
	}

	hash := hasher.HashAPIKey(apiKey)
	device, err := uc.deviceRepo.GetByApiKeyHash(ctx, hash)
	if err == nil && device != nil {
		return device, nil
	}

	// Backward compatibility fallback: only test devices that actually contain a legacy bcrypt hash ($2a$/$2b$)
	devices, err := uc.deviceRepo.List(ctx)
	if err != nil {
		return nil, entity.ErrUnauthorized
	}

	for _, dev := range devices {
		if dev.Status != "revoked" && (strings.HasPrefix(dev.ApiKeyHash, "$2a$") || strings.HasPrefix(dev.ApiKeyHash, "$2b$")) {
			if hasher.CheckPassword(apiKey, dev.ApiKeyHash) {
				return dev, nil
			}
		}
	}
	return nil, entity.ErrUnauthorized
}

func (uc *DeviceUseCase) Delete(ctx context.Context, adminID, id string) error {
	now := time.Now().UTC()
	if err := uc.deviceRepo.Delete(ctx, id); err != nil {
		return err
	}

	_ = uc.auditRepo.Log(ctx, &entity.AuditLog{
		AdminID:    &adminID,
		Action:     "device.delete",
		TargetType: "device",
		TargetID:   id,
		CreatedAt:  now,
	})
	return nil
}

type UpdateDeviceDTO struct {
	Name      string `json:"name"`
	Location  string `json:"location"`
	Direction string `json:"direction"`
	Mode      string `json:"mode"`
}

func (uc *DeviceUseCase) Update(ctx context.Context, adminID, id string, dto *UpdateDeviceDTO) (*entity.Device, error) {
	device, err := uc.deviceRepo.GetByID(ctx, id)
	if err != nil || device == nil {
		return nil, fmt.Errorf("device not found: %s", id)
	}

	trimmedName := strings.TrimSpace(dto.Name)
	if trimmedName != "" {
		device.Name = trimmedName
	}
	device.Location = strings.TrimSpace(dto.Location)

	if dto.Direction != "" {
		dir := strings.ToUpper(strings.TrimSpace(dto.Direction))
		if dir == "IN" || dir == "OUT" || dir == "AUTO" {
			device.Direction = dir
		}
	}

	if dto.Mode != "" {
		mode := strings.ToLower(strings.TrimSpace(dto.Mode))
		if mode != "attendance" && mode != "meeting" {
			mode = "attendance"
		}
		device.Mode = mode
	}

	if err := uc.deviceRepo.Update(ctx, device); err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	if uc.auditRepo != nil {
		_ = uc.auditRepo.Log(ctx, &entity.AuditLog{
			AdminID:    &adminID,
			Action:     "device.update",
			TargetType: "device",
			TargetID:   id,
			Detail:     fmt.Sprintf("แก้ไขข้อมูลอุปกรณ์: %s (โหมด: %s)", device.Name, device.Mode),
			CreatedAt:  now,
		})
	}

	return device, nil
}

func (uc *DeviceUseCase) UpdateIP(ctx context.Context, id, ip string) error {
	if id == "" || ip == "" {
		return nil
	}
	return uc.deviceRepo.UpdateIPAddress(ctx, id, ip)
}

func (uc *DeviceUseCase) UpdateMode(ctx context.Context, adminID, id, mode string) error {
	if mode != "attendance" && mode != "meeting" {
		mode = "attendance"
	}
	if err := uc.deviceRepo.UpdateMode(ctx, id, mode); err != nil {
		return err
	}
	now := time.Now().UTC()
	_ = uc.auditRepo.Log(ctx, &entity.AuditLog{
		AdminID:    &adminID,
		Action:     "device.update_mode",
		TargetType: "device",
		TargetID:   id,
		Detail:     fmt.Sprintf("เปลี่ยนโหมดเครื่องเป็น %s", mode),
		CreatedAt:  now,
	})
	return nil
}

type DeviceMetricsSummary struct {
	Count         int      `json:"count"`
	LatestCPUTemp *float64 `json:"latest_cpu_temp"`
	AvgCPUTemp    *float64 `json:"avg_cpu_temp"`
	MaxCPUTemp    *float64 `json:"max_cpu_temp"`
	LatestFPS     *float64 `json:"latest_fps"`
	AvgFPS        *float64 `json:"avg_fps"`
	MinFPS        *float64 `json:"min_fps"`
}

type DeviceMetricsResponse struct {
	DeviceID string                      `json:"device_id"`
	Hours    int                         `json:"hours"`
	Date     string                      `json:"date,omitempty"`
	Days     int                         `json:"days,omitempty"`
	Points   []*entity.DeviceMetricPoint `json:"points"`
	Daily    []*entity.DeviceDailyMetric `json:"daily,omitempty"`
	Summary  DeviceMetricsSummary        `json:"summary"`
}

var metricsBangkokLoc = time.FixedZone("Asia/Bangkok", 7*3600)

// GetMetrics returns sampled CPU temperature and FPS history plus summary statistics for a device.
func (uc *DeviceUseCase) GetMetrics(ctx context.Context, id string, hours int, live ...bool) (*DeviceMetricsResponse, error) {
	if _, err := uc.deviceRepo.GetByID(ctx, id); err != nil {
		return nil, err
	}
	if hours <= 0 {
		hours = 24
	} else if hours > 720 {
		hours = 720
	}

	isLive := len(live) > 0 && live[0]
	var (
		points []*entity.DeviceMetricPoint
		err    error
	)
	if isLive {
		points, err = uc.deviceRepo.ListLiveMetrics(ctx, id)
	} else {
		since := time.Now().UTC().Add(-time.Duration(hours) * time.Hour)
		points, err = uc.deviceRepo.ListMetrics(ctx, id, since, 10080)
		if err == nil {
			if livePoints, liveErr := uc.deviceRepo.ListLiveMetrics(ctx, id); liveErr == nil && len(livePoints) > 0 {
				points = mergeMetricPoints(points, livePoints, since, nil)
			}
		}
	}
	if err != nil {
		return nil, err
	}

	summary := summarizeDeviceMetrics(points)
	chartPoints := downsampleMetricPoints(points, 240)

	return &DeviceMetricsResponse{
		DeviceID: id,
		Hours:    hours,
		Points:   chartPoints,
		Summary:  summary,
	}, nil
}

// GetMetricsForDate returns sampled CPU temperature and FPS history for a specific YYYY-MM-DD date (Asia/Bangkok).
func (uc *DeviceUseCase) GetMetricsForDate(ctx context.Context, id string, dateStr string) (*DeviceMetricsResponse, error) {
	if _, err := uc.deviceRepo.GetByID(ctx, id); err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(dateStr)
	dayStartLocal, err := time.ParseInLocation("2006-01-02", trimmed, metricsBangkokLoc)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid date (expected YYYY-MM-DD)", entity.ErrInvalidInput)
	}

	from := dayStartLocal.UTC()
	to := from.Add(24 * time.Hour)
	points, err := uc.deviceRepo.ListMetricsBetween(ctx, id, from, to, 2000)
	if err != nil {
		return nil, err
	}
	if time.Now().UTC().Before(to) {
		if livePoints, liveErr := uc.deviceRepo.ListLiveMetrics(ctx, id); liveErr == nil && len(livePoints) > 0 {
			points = mergeMetricPoints(points, livePoints, from, &to)
		}
	}

	return &DeviceMetricsResponse{
		DeviceID: id,
		Hours:    24,
		Date:     trimmed,
		Points:   downsampleMetricPoints(points, 240),
		Summary:  summarizeDeviceMetrics(points),
	}, nil
}

// GetDailyMetrics returns daily aggregated CPU temperature and FPS statistics for the last N days.
func (uc *DeviceUseCase) GetDailyMetrics(ctx context.Context, id string, days int) (*DeviceMetricsResponse, error) {
	if _, err := uc.deviceRepo.GetByID(ctx, id); err != nil {
		return nil, err
	}
	if days <= 0 {
		days = 7
	} else if days > 30 {
		days = 30
	}

	nowLocal := time.Now().In(metricsBangkokLoc)
	todayStartLocal := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, metricsBangkokLoc)
	since := todayStartLocal.AddDate(0, 0, -(days - 1)).UTC()

	daily, err := uc.deviceRepo.ListDailyMetrics(ctx, id, since)
	if err != nil {
		return nil, err
	}

	return &DeviceMetricsResponse{
		DeviceID: id,
		Hours:    days * 24,
		Days:     days,
		Points:   []*entity.DeviceMetricPoint{},
		Daily:    daily,
		Summary:  summarizeDailyMetrics(daily),
	}, nil
}

// PruneOldMetrics removes device metrics samples older than retention.
func (uc *DeviceUseCase) PruneOldMetrics(ctx context.Context, retention time.Duration) error {
	if retention <= 0 {
		return nil
	}
	return uc.deviceRepo.PruneMetricsBefore(ctx, time.Now().UTC().Add(-retention))
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

func summarizeDeviceMetrics(points []*entity.DeviceMetricPoint) DeviceMetricsSummary {
	summary := DeviceMetricsSummary{Count: len(points)}
	var tempSum, fpsSum float64
	var tempCount, fpsCount int

	for _, p := range points {
		if p.CPUTemp != nil {
			v := *p.CPUTemp
			tempSum += v
			tempCount++
			latest := round1(v)
			summary.LatestCPUTemp = &latest
			if summary.MaxCPUTemp == nil || v > *summary.MaxCPUTemp {
				maxVal := round1(v)
				summary.MaxCPUTemp = &maxVal
			}
		}
		if p.FPS != nil {
			v := *p.FPS
			fpsSum += v
			fpsCount++
			latest := round1(v)
			summary.LatestFPS = &latest
			if summary.MinFPS == nil || v < *summary.MinFPS {
				minVal := round1(v)
				summary.MinFPS = &minVal
			}
		}
	}

	if tempCount > 0 {
		avg := round1(tempSum / float64(tempCount))
		summary.AvgCPUTemp = &avg
	}
	if fpsCount > 0 {
		avg := round1(fpsSum / float64(fpsCount))
		summary.AvgFPS = &avg
	}
	return summary
}

func summarizeDailyMetrics(daily []*entity.DeviceDailyMetric) DeviceMetricsSummary {
	var summary DeviceMetricsSummary
	var tempWeightedSum, fpsWeightedSum float64
	var tempWeight, fpsWeight int

	for _, d := range daily {
		if d == nil || d.Count <= 0 {
			continue
		}
		summary.Count += d.Count
		if d.AvgCPUTemp != nil {
			tempWeightedSum += *d.AvgCPUTemp * float64(d.Count)
			tempWeight += d.Count
		}
		if d.MaxCPUTemp != nil && (summary.MaxCPUTemp == nil || *d.MaxCPUTemp > *summary.MaxCPUTemp) {
			v := round1(*d.MaxCPUTemp)
			summary.MaxCPUTemp = &v
		}
		if d.AvgFPS != nil {
			fpsWeightedSum += *d.AvgFPS * float64(d.Count)
			fpsWeight += d.Count
		}
		if d.MinFPS != nil && (summary.MinFPS == nil || *d.MinFPS < *summary.MinFPS) {
			v := round1(*d.MinFPS)
			summary.MinFPS = &v
		}
	}
	if tempWeight > 0 {
		avg := round1(tempWeightedSum / float64(tempWeight))
		summary.AvgCPUTemp = &avg
	}
	if fpsWeight > 0 {
		avg := round1(fpsWeightedSum / float64(fpsWeight))
		summary.AvgFPS = &avg
	}
	return summary
}

func mergeMetricPoints(dbPoints, livePoints []*entity.DeviceMetricPoint, since time.Time, until *time.Time) []*entity.DeviceMetricPoint {
	merged := make([]*entity.DeviceMetricPoint, 0, len(dbPoints)+len(livePoints))
	merged = append(merged, dbPoints...)

	var lastDBTime time.Time
	if n := len(dbPoints); n > 0 {
		lastDBTime = dbPoints[n-1].RecordedAt
	}

	for _, lp := range livePoints {
		if lp == nil || lp.RecordedAt.Before(since) {
			continue
		}
		if until != nil && !lp.RecordedAt.Before(*until) {
			continue
		}
		if !lastDBTime.IsZero() && !lp.RecordedAt.After(lastDBTime) {
			continue
		}
		merged = append(merged, lp)
	}
	return merged
}

func downsampleMetricPoints(points []*entity.DeviceMetricPoint, maxPoints int) []*entity.DeviceMetricPoint {
	if len(points) <= maxPoints || maxPoints <= 0 {
		return points
	}
	bucketSize := int(math.Ceil(float64(len(points)) / float64(maxPoints)))
	out := make([]*entity.DeviceMetricPoint, 0, maxPoints)
	for start := 0; start < len(points); start += bucketSize {
		end := start + bucketSize
		if end > len(points) {
			end = len(points)
		}
		chunk := points[start:end]
		var tempSum, fpsSum float64
		var tempCount, fpsCount int
		last := chunk[len(chunk)-1]
		for _, p := range chunk {
			if p.CPUTemp != nil {
				tempSum += *p.CPUTemp
				tempCount++
			}
			if p.FPS != nil {
				fpsSum += *p.FPS
				fpsCount++
			}
		}
		pt := &entity.DeviceMetricPoint{
			OutboxPending: last.OutboxPending,
			RecordedAt:    last.RecordedAt,
		}
		if tempCount > 0 {
			avg := round1(tempSum / float64(tempCount))
			pt.CPUTemp = &avg
		}
		if fpsCount > 0 {
			avg := round1(fpsSum / float64(fpsCount))
			pt.FPS = &avg
		}
		out = append(out, pt)
	}
	return out
}
