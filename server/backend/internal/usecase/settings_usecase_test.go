package usecase

import (
	"context"
	"testing"

	"attendance-backend/internal/entity"
)

type settingsRepositoryStub struct {
	updated *entity.SystemSettings
}

func (s *settingsRepositoryStub) GetSettings(context.Context) (*entity.SystemSettings, error) {
	return &entity.SystemSettings{}, nil
}

func (s *settingsRepositoryStub) UpdateSettings(_ context.Context, settings *entity.SystemSettings) error {
	s.updated = settings
	return nil
}

func TestSettingsUseCaseUpdateAcceptsKioskDefaults(t *testing.T) {
	repo := &settingsRepositoryStub{}
	uc := NewSettingsUseCase(repo)
	settings := &entity.SystemSettings{
		WorkStartTime:        "08:30",
		WorkEndTime:          "17:30",
		MinWorkHours:         8,
		DebounceSeconds:      5,
		RecognitionThreshold: 0.52,
	}

	if err := uc.Update(context.Background(), "admin-1", settings); err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if repo.updated != settings {
		t.Fatal("expected settings to be saved")
	}
}

func TestSettingsUseCaseUpdateRejectsValuesKioskCannotApply(t *testing.T) {
	tests := []struct {
		name                 string
		debounceSeconds      int
		recognitionThreshold float64
	}{
		{name: "debounce below supported range", debounceSeconds: minDebounceSeconds - 1, recognitionThreshold: 0.52},
		{name: "debounce above supported range", debounceSeconds: maxDebounceSeconds + 1, recognitionThreshold: 0.52},
		{name: "threshold below supported range", debounceSeconds: minDebounceSeconds, recognitionThreshold: minRecognitionThreshold - 0.01},
		{name: "threshold above supported range", debounceSeconds: minDebounceSeconds, recognitionThreshold: maxRecognitionThreshold + 0.01},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &settingsRepositoryStub{}
			uc := NewSettingsUseCase(repo)
			err := uc.Update(context.Background(), "admin-1", &entity.SystemSettings{
				WorkStartTime:        "08:30",
				WorkEndTime:          "17:30",
				MinWorkHours:         8,
				DebounceSeconds:      tt.debounceSeconds,
				RecognitionThreshold: tt.recognitionThreshold,
			})
			if err == nil {
				t.Fatal("expected invalid recognition settings to be rejected")
			}
			if repo.updated != nil {
				t.Fatal("invalid recognition settings must not be saved")
			}
		})
	}
}
