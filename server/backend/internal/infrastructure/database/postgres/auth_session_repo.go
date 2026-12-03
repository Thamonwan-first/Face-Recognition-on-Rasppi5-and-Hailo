package postgres

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"attendance-backend/internal/entity"
	"attendance-backend/internal/repository"
)

type authSessionRepo struct {
	db *sql.DB
}

func NewAuthSessionRepository(db *sql.DB) repository.AuthSessionRepository {
	return &authSessionRepo{db: db}
}

func (r *authSessionRepo) Create(ctx context.Context, session *entity.AuthSession) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO auth_sessions (id, admin_id, refresh_token_hash, last_activity_at, expires_at)
		VALUES ($1, $2, $3, $4, $5)`,
		session.ID, session.AdminID, session.RefreshTokenHash, session.LastActivityAt, session.ExpiresAt)
	return err
}

func (r *authSessionRepo) FindActiveByRefreshTokenHash(ctx context.Context, hash string, now time.Time, idleTimeout time.Duration) (*entity.AuthSession, error) {
	session := &entity.AuthSession{}
	err := r.db.QueryRowContext(ctx, `
		SELECT id, admin_id, refresh_token_hash, last_activity_at, expires_at
		FROM auth_sessions
		WHERE refresh_token_hash = $1 AND revoked_at IS NULL
			AND expires_at > $2 AND last_activity_at > $3`,
		hash, now, now.Add(-idleTimeout)).Scan(
		&session.ID, &session.AdminID, &session.RefreshTokenHash, &session.LastActivityAt, &session.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, entity.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return session, nil
}

func (r *authSessionRepo) RotateRefreshToken(ctx context.Context, currentHash, newHash string, now time.Time, idleTimeout time.Duration) (*entity.AuthSession, error) {
	session := &entity.AuthSession{}
	err := r.db.QueryRowContext(ctx, `
		UPDATE auth_sessions
		SET refresh_token_hash = $1
		WHERE refresh_token_hash = $2 AND revoked_at IS NULL
			AND expires_at > $3 AND last_activity_at > $4
		RETURNING id, admin_id, last_activity_at, expires_at`,
		newHash, currentHash, now, now.Add(-idleTimeout)).Scan(
		&session.ID, &session.AdminID, &session.LastActivityAt, &session.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, entity.ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	return session, nil
}

func (r *authSessionRepo) IsActive(ctx context.Context, sessionID string, now time.Time, idleTimeout time.Duration) (bool, error) {
	var active bool
	err := r.db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM auth_sessions
			WHERE id = $1 AND revoked_at IS NULL
				AND expires_at > $2 AND last_activity_at > $3
		)`,
		sessionID, now, now.Add(-idleTimeout)).Scan(&active)
	return active, err
}

func (r *authSessionRepo) Touch(ctx context.Context, sessionID string, now time.Time, idleTimeout time.Duration) (bool, error) {
	result, err := r.db.ExecContext(ctx, `
		UPDATE auth_sessions SET last_activity_at = $1
		WHERE id = $2 AND revoked_at IS NULL
			AND expires_at > $1 AND last_activity_at > $3`,
		now, sessionID, now.Add(-idleTimeout))
	if err != nil {
		return false, err
	}
	rows, err := result.RowsAffected()
	return rows == 1, err
}

func (r *authSessionRepo) Revoke(ctx context.Context, sessionID string, now time.Time) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE auth_sessions SET revoked_at = $1
		WHERE id = $2 AND revoked_at IS NULL`, now, sessionID)
	return err
}

func (r *authSessionRepo) RevokeByRefreshTokenHash(ctx context.Context, hash string, now time.Time) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE auth_sessions SET revoked_at = $1
		WHERE refresh_token_hash = $2 AND revoked_at IS NULL`, now, hash)
	return err
}
