package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"attendance-backend/internal/entity"
	"attendance-backend/internal/repository"
)

const (
	minDebounceSeconds      = 5
	maxDebounceSeconds      = 600
	minRecognitionThreshold = 0.30
	maxRecognitionThreshold = 0.95
)

type SettingsUseCase struct {
	settingsRepo repository.SettingsRepository
	auditRepo    repository.AuditRepository
}

func NewSettingsUseCase(settingsRepo repository.SettingsRepository, auditRepo ...repository.AuditRepository) *SettingsUseCase {
	var aRepo repository.AuditRepository
	if len(auditRepo) > 0 {
		aRepo = auditRepo[0]
	}
	return &SettingsUseCase{
		settingsRepo: settingsRepo,
		auditRepo:    aRepo,
	}
}

func (uc *SettingsUseCase) Get(ctx context.Context) (*entity.SystemSettings, error) {
	return uc.settingsRepo.GetSettings(ctx)
}

func (uc *SettingsUseCase) Update(ctx context.Context, adminID string, s *entity.SystemSettings) error {
	if s.WorkStartTime == "" {
		return errors.New("work_start_time is required (e.g. 08:30)")
	}
	if s.WorkEndTime == "" {
		return errors.New("work_end_time is required (e.g. 17:30)")
	}
	if s.MinWorkHours <= 0 {
		s.MinWorkHours = 8.0
	}
	if s.DebounceSeconds < minDebounceSeconds || s.DebounceSeconds > maxDebounceSeconds {
		return errors.New("debounce_seconds must be between 5 and 600")
	}
	if s.RecognitionThreshold < minRecognitionThreshold || s.RecognitionThreshold > maxRecognitionThreshold {
		return errors.New("recognition_threshold must be between 0.30 and 0.95")
	}

	if err := uc.settingsRepo.UpdateSettings(ctx, s); err != nil {
		return err
	}

	if uc.auditRepo != nil {
		detailBytes, _ := json.Marshal(s)
		var aID *string
		if adminID != "" {
			aID = &adminID
		}
		_ = uc.auditRepo.Log(ctx, &entity.AuditLog{
			AdminID:    aID,
			Action:     "settings:update",
			TargetType: "system_settings",
			TargetID:   "global",
			Detail:     string(detailBytes),
			CreatedAt:  time.Now().UTC(),
		})
	}

	return nil
}
