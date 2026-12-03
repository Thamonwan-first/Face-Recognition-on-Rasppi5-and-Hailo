package usecase

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"attendance-backend/internal/entity"
)

type expiredEnrollmentRepo struct {
	jobs       []*entity.EnrollmentJob
	expiredIDs []string
}

func (r *expiredEnrollmentRepo) CreateJob(context.Context, *entity.EnrollmentJob) error {
	return nil
}

func (r *expiredEnrollmentRepo) ClaimPendingJob(context.Context, string) (*entity.EnrollmentJob, error) {
	return nil, nil
}

func (r *expiredEnrollmentRepo) GetPendingJobs(context.Context) ([]*entity.EnrollmentJob, error) {
	return nil, nil
}

func (r *expiredEnrollmentRepo) GetExpiredJobs(context.Context) ([]*entity.EnrollmentJob, error) {
	return r.jobs, nil
}

func (r *expiredEnrollmentRepo) GetJobByID(context.Context, string) (*entity.EnrollmentJob, error) {
	return nil, entity.ErrNotFound
}

func (r *expiredEnrollmentRepo) UpdateJobStatus(context.Context, string, string) error {
	return nil
}

func (r *expiredEnrollmentRepo) ExpireJob(_ context.Context, id string) error {
	r.expiredIDs = append(r.expiredIDs, id)
	return nil
}

func TestCleanupExpiredJobsRemovesSourceImages(t *testing.T) {
	imagePath := filepath.Join(t.TempDir(), "enrollment.jpg")
	if err := os.WriteFile(imagePath, []byte("image"), 0600); err != nil {
		t.Fatal(err)
	}

	repo := &expiredEnrollmentRepo{
		jobs: []*entity.EnrollmentJob{{
			ID:        "expired-job",
			ImagePath: imagePath + ", " + filepath.Join(t.TempDir(), "already-removed.jpg"),
		}},
	}
	uc := NewEnrollmentUseCase(repo, nil, t.TempDir())

	if err := uc.CleanupExpiredJobs(context.Background()); err != nil {
		t.Fatalf("CleanupExpiredJobs() error = %v", err)
	}
	if _, err := os.Stat(imagePath); !os.IsNotExist(err) {
		t.Fatalf("expected source image to be removed, stat error = %v", err)
	}
	if len(repo.expiredIDs) != 1 || repo.expiredIDs[0] != "expired-job" {
		t.Fatalf("expected expired job status update, got %v", repo.expiredIDs)
	}
}

func TestCleanupExpiredJobsDoesNotExpireJobWhenImageRemovalFails(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}

	repo := &expiredEnrollmentRepo{
		jobs: []*entity.EnrollmentJob{{ID: "expired-job", ImagePath: dir}},
	}
	uc := NewEnrollmentUseCase(repo, nil, t.TempDir())

	if err := uc.CleanupExpiredJobs(context.Background()); err == nil {
		t.Fatal("expected image removal error")
	}
	if len(repo.expiredIDs) != 0 {
		t.Fatalf("job must not be marked expired after removal failure, got %v", repo.expiredIDs)
	}
}
