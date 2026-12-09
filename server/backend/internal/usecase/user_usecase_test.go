package usecase

import (
	"context"
	"errors"
	"testing"

	"attendance-backend/internal/entity"
)

type stubUserRepo struct {
	user *entity.User
}

func (s *stubUserRepo) List(context.Context, bool) ([]*entity.User, error) { return nil, nil }
func (s *stubUserRepo) GetByID(_ context.Context, id string) (*entity.User, error) {
	if s.user != nil && s.user.ID == id {
		cp := *s.user
		return &cp, nil
	}
	return nil, entity.ErrNotFound
}
func (s *stubUserRepo) GetByEmployeeID(context.Context, string) (*entity.User, error) {
	return nil, entity.ErrNotFound
}
func (s *stubUserRepo) Create(_ context.Context, u *entity.User) error {
	cp := *u
	s.user = &cp
	return nil
}
func (s *stubUserRepo) Update(_ context.Context, u *entity.User) error {
	cp := *u
	s.user = &cp
	return nil
}
func (s *stubUserRepo) Delete(context.Context, string) error                       { return nil }
func (s *stubUserRepo) GetLatestVersion(context.Context) (int, error)              { return 1, nil }
func (s *stubUserRepo) ListUpdatedSince(context.Context, int) ([]*entity.User, error) { return nil, nil }
func (s *stubUserRepo) SaveEmbedding(context.Context, *entity.UserEmbedding) error { return nil }
func (s *stubUserRepo) GetEmbedding(context.Context, string) (*entity.UserEmbedding, error) {
	return nil, entity.ErrNotFound
}
func (s *stubUserRepo) DeleteEmbedding(context.Context, string) error { return nil }

type noopAuditRepo struct{}

func (noopAuditRepo) Log(context.Context, *entity.AuditLog) error       { return nil }
func (noopAuditRepo) List(context.Context, int) ([]*entity.AuditLog, error) { return nil, nil }

func TestUserUseCaseRequiresEmployeeID(t *testing.T) {
	repo := &stubUserRepo{}
	uc := NewUserUseCase(repo, noopAuditRepo{})

	for _, emptyID := range []string{"", "   "} {
		_, err := uc.Create(context.Background(), "admin-1", &UserDTO{
			EmployeeID: emptyID,
			FirstName:  "สมชาย",
		})
		if !errors.Is(err, entity.ErrInvalidInput) {
			t.Fatalf("Create with employee_id=%q: expected ErrInvalidInput, got %v", emptyID, err)
		}
	}

	created, err := uc.Create(context.Background(), "admin-1", &UserDTO{
		EmployeeID: " 1001 ",
		FirstName:  "สมชาย",
	})
	if err != nil {
		t.Fatalf("expected Create to succeed, got %v", err)
	}
	if created.EmployeeID != "1001" {
		t.Fatalf("expected trimmed EmployeeID 1001, got %q", created.EmployeeID)
	}

	_, err = uc.Update(context.Background(), "admin-1", created.ID, &UserDTO{
		EmployeeID: "   ",
		FirstName:  "สมชาย",
	})
	if !errors.Is(err, entity.ErrInvalidInput) {
		t.Fatalf("Update with blank employee_id: expected ErrInvalidInput, got %v", err)
	}
}
