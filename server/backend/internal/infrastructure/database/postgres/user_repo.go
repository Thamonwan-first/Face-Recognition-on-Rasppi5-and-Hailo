package postgres

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"attendance-backend/internal/entity"
	"attendance-backend/internal/repository"
)

type userRepo struct {
	db *sql.DB
}

func NewUserRepository(db *sql.DB) repository.UserRepository {
	return &userRepo{db: db}
}

func (r *userRepo) GetByID(ctx context.Context, id string) (*entity.User, error) {
	query := `
	SELECT u.id, u.employee_id, u.title, u.first_name, u.last_name, u.name, u.department,
	       u.status,
	       u.start_date::text, u.end_date::text, u.version, u.deleted_at, u.created_at, u.updated_at,
	       (SELECT COUNT(*) FROM user_embeddings e WHERE e.user_id = u.id) > 0 as has_embedding,
	       COALESCE(u.photo_url, '') as photo_url
	FROM users u
	WHERE u.id = $1
	`
	row := r.db.QueryRowContext(ctx, query, id)
	return scanUser(row)
}

func (r *userRepo) GetByEmployeeID(ctx context.Context, employeeID string) (*entity.User, error) {
	query := `
	SELECT u.id, u.employee_id, u.title, u.first_name, u.last_name, u.name, u.department,
	       u.status,
	       u.start_date::text, u.end_date::text, u.version, u.deleted_at, u.created_at, u.updated_at,
	       (SELECT COUNT(*) FROM user_embeddings e WHERE e.user_id = u.id) > 0 as has_embedding,
	       COALESCE(u.photo_url, '') as photo_url
	FROM users u
	WHERE u.employee_id = $1
	`
	row := r.db.QueryRowContext(ctx, query, employeeID)
	return scanUser(row)
}

func (r *userRepo) List(ctx context.Context, unenrolledOnly bool) ([]*entity.User, error) {
	// Automatically mark any users whose contract ended as inactive
	_, _ = r.db.ExecContext(ctx, "UPDATE users SET status = 'inactive', version = version + 1, updated_at = NOW() WHERE end_date IS NOT NULL AND end_date < CURRENT_DATE AND status != 'inactive'")

	query := `
	SELECT u.id, u.employee_id, u.title, u.first_name, u.last_name, u.name, u.department,
	       u.status,
	       u.start_date::text, u.end_date::text, u.version, u.deleted_at, u.created_at, u.updated_at,
	       (SELECT COUNT(*) FROM user_embeddings e WHERE e.user_id = u.id) > 0 as has_embedding,
	       COALESCE(u.photo_url, '') as photo_url
	FROM users u
	WHERE u.deleted_at IS NULL
	`
	if unenrolledOnly {
		query += " AND (SELECT COUNT(*) FROM user_embeddings e WHERE e.user_id = u.id) = 0"
	}
	query += " ORDER BY u.created_at DESC"

	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []*entity.User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, nil
}

func (r *userRepo) Create(ctx context.Context, u *entity.User) error {
	var empID sql.NullString
	if strings.TrimSpace(u.EmployeeID) != "" {
		empID = sql.NullString{String: strings.TrimSpace(u.EmployeeID), Valid: true}
	}
	var title, fName, lName, dept, photoURL sql.NullString
	if strings.TrimSpace(u.Title) != "" {
		title = sql.NullString{String: strings.TrimSpace(u.Title), Valid: true}
	}
	if strings.TrimSpace(u.FirstName) != "" {
		fName = sql.NullString{String: strings.TrimSpace(u.FirstName), Valid: true}
	}
	if strings.TrimSpace(u.LastName) != "" {
		lName = sql.NullString{String: strings.TrimSpace(u.LastName), Valid: true}
	}
	if strings.TrimSpace(u.Department) != "" {
		dept = sql.NullString{String: strings.TrimSpace(u.Department), Valid: true}
	}
	if strings.TrimSpace(u.PhotoURL) != "" {
		photoURL = sql.NullString{String: strings.TrimSpace(u.PhotoURL), Valid: true}
	}
	var startDate, endDate sql.NullString
	if u.StartDate != nil && strings.TrimSpace(*u.StartDate) != "" {
		startDate = sql.NullString{String: strings.TrimSpace(*u.StartDate), Valid: true}
	}
	if u.EndDate != nil && strings.TrimSpace(*u.EndDate) != "" {
		endDate = sql.NullString{String: strings.TrimSpace(*u.EndDate), Valid: true}
	}

	query := `
	INSERT INTO users (id, employee_id, title, first_name, last_name, name, department, status, start_date, end_date, photo_url, version, created_at, updated_at)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, nextval('user_version_seq'), $12, $13)
	RETURNING version
	`
	err := r.db.QueryRowContext(ctx, query,
		u.ID, empID, title, fName, lName, u.Name, dept, u.Status, startDate, endDate, photoURL, u.CreatedAt, u.UpdatedAt).Scan(&u.Version)
	return err
}

func (r *userRepo) Update(ctx context.Context, u *entity.User) error {
	var empID sql.NullString
	if strings.TrimSpace(u.EmployeeID) != "" {
		empID = sql.NullString{String: strings.TrimSpace(u.EmployeeID), Valid: true}
	}
	var title, fName, lName, dept, photoURL sql.NullString
	if strings.TrimSpace(u.Title) != "" {
		title = sql.NullString{String: strings.TrimSpace(u.Title), Valid: true}
	}
	if strings.TrimSpace(u.FirstName) != "" {
		fName = sql.NullString{String: strings.TrimSpace(u.FirstName), Valid: true}
	}
	if strings.TrimSpace(u.LastName) != "" {
		lName = sql.NullString{String: strings.TrimSpace(u.LastName), Valid: true}
	}
	if strings.TrimSpace(u.Department) != "" {
		dept = sql.NullString{String: strings.TrimSpace(u.Department), Valid: true}
	}
	if strings.TrimSpace(u.PhotoURL) != "" {
		photoURL = sql.NullString{String: strings.TrimSpace(u.PhotoURL), Valid: true}
	}
	var startDate, endDate sql.NullString
	if u.StartDate != nil && strings.TrimSpace(*u.StartDate) != "" {
		startDate = sql.NullString{String: strings.TrimSpace(*u.StartDate), Valid: true}
	}
	if u.EndDate != nil && strings.TrimSpace(*u.EndDate) != "" {
		endDate = sql.NullString{String: strings.TrimSpace(*u.EndDate), Valid: true}
	}

	query := `
	UPDATE users SET
		employee_id = $1, title = $2, first_name = $3, last_name = $4, name = $5, department = $6, status = $7,
		start_date = $8, end_date = $9, photo_url = $10,
		version = nextval('user_version_seq'),
		updated_at = $11
	WHERE id = $12
	RETURNING version
	`
	err := r.db.QueryRowContext(ctx, query,
		empID, title, fName, lName, u.Name, dept, u.Status, startDate, endDate, photoURL, u.UpdatedAt, u.ID).Scan(&u.Version)
	return err
}

func (r *userRepo) Delete(ctx context.Context, id string) error {
	query := `
	UPDATE users SET
		deleted_at = CURRENT_TIMESTAMP,
		status = 'inactive',
		version = nextval('user_version_seq')
	WHERE id = $1
	`
	if _, err := r.db.ExecContext(ctx, query, id); err != nil {
		return err
	}
	// PDPA: Purge biometric facial vector upon user deletion
	_, _ = r.db.ExecContext(ctx, "DELETE FROM user_embeddings WHERE user_id = $1", id)
	return nil
}

func (r *userRepo) GetLatestVersion(ctx context.Context) (int, error) {
	var maxV sql.NullInt64
	err := r.db.QueryRowContext(ctx, "SELECT MAX(version) FROM users").Scan(&maxV)
	if err != nil || !maxV.Valid {
		return 0, nil
	}
	return int(maxV.Int64), nil
}

func (r *userRepo) ListUpdatedSince(ctx context.Context, sinceVersion int) ([]*entity.User, error) {
	// Automatically mark any users whose contract ended as inactive
	_, _ = r.db.ExecContext(ctx, "UPDATE users SET status = 'inactive', version = version + 1, updated_at = NOW() WHERE end_date IS NOT NULL AND end_date < CURRENT_DATE AND status != 'inactive'")

	query := `
	SELECT u.id, u.employee_id, u.title, u.first_name, u.last_name, u.name, u.department,
	       u.status,
	       u.start_date::text, u.end_date::text, u.version, u.deleted_at, u.created_at, u.updated_at,
	       (e.id IS NOT NULL) as has_embedding,
	       COALESCE(u.photo_url, '') as photo_url,
	       e.embedding
	FROM users u
	LEFT JOIN user_embeddings e ON u.id = e.user_id
	WHERE u.version > $1
	ORDER BY u.version ASC
	`
	rows, err := r.db.QueryContext(ctx, query, sinceVersion)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []*entity.User
	for rows.Next() {
		var u entity.User
		var empID, title, fName, lName, dept, startDate, endDate, photoURL sql.NullString
		var deletedAt sql.NullTime
		var rawEmb []byte

		if err := rows.Scan(
			&u.ID, &empID, &title, &fName, &lName, &u.Name, &dept, &u.Status,
			&startDate, &endDate, &u.Version, &deletedAt, &u.CreatedAt, &u.UpdatedAt, &u.HasEmbedding, &photoURL, &rawEmb,
		); err != nil {
			return nil, err
		}

		u.EmployeeID = empID.String
		u.Title = title.String
		u.FirstName = fName.String
		u.LastName = lName.String
		u.Department = dept.String
		u.PhotoURL = photoURL.String
		if startDate.Valid {
			u.StartDate = &startDate.String
		}
		if endDate.Valid {
			u.EndDate = &endDate.String
			if endDate.String != "" && endDate.String < time.Now().Format("2006-01-02") {
				u.Status = "inactive"
			}
		}
		if deletedAt.Valid {
			u.DeletedAt = &deletedAt.Time
		}
		u.RawEmbedding = rawEmb

		users = append(users, &u)
	}
	return users, nil
}

func (r *userRepo) SaveEmbedding(ctx context.Context, emb *entity.UserEmbedding) error {
	query := `
	INSERT INTO user_embeddings (id, user_id, embedding, model_version, source, device_id, quality_score, created_at)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	ON CONFLICT (user_id) DO UPDATE SET
		id = EXCLUDED.id,
		embedding = EXCLUDED.embedding,
		model_version = EXCLUDED.model_version,
		source = EXCLUDED.source,
		device_id = EXCLUDED.device_id,
		quality_score = EXCLUDED.quality_score,
		created_at = EXCLUDED.created_at
	`
	_, err := r.db.ExecContext(ctx, query,
		emb.ID, emb.UserID, emb.Embedding, emb.ModelVersion, emb.Source, emb.DeviceID, emb.QualityScore, emb.CreatedAt)
	return err
}

func (r *userRepo) GetEmbedding(ctx context.Context, userID string) (*entity.UserEmbedding, error) {
	query := `
	SELECT id, user_id, embedding, model_version, source, device_id, quality_score, created_at
	FROM user_embeddings WHERE user_id = $1
	ORDER BY created_at DESC LIMIT 1
	`
	row := r.db.QueryRowContext(ctx, query, userID)
	var e entity.UserEmbedding
	var deviceID sql.NullString
	if err := row.Scan(&e.ID, &e.UserID, &e.Embedding, &e.ModelVersion, &e.Source, &deviceID, &e.QualityScore, &e.CreatedAt); err != nil {
		if err == sql.ErrNoRows {
			return nil, entity.ErrNotFound
		}
		return nil, err
	}
	e.DeviceID = deviceID.String
	return &e, nil
}

func (r *userRepo) DeleteEmbedding(ctx context.Context, userID string) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM user_embeddings WHERE user_id = $1", userID)
	return err
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanUser(scanner rowScanner) (*entity.User, error) {
	var u entity.User
	var empID, title, fName, lName, dept, startDate, endDate, photoURL sql.NullString
	var deletedAt sql.NullTime

	if err := scanner.Scan(
		&u.ID, &empID, &title, &fName, &lName, &u.Name, &dept, &u.Status,
		&startDate, &endDate, &u.Version, &deletedAt, &u.CreatedAt, &u.UpdatedAt, &u.HasEmbedding, &photoURL,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, entity.ErrNotFound
		}
		return nil, err
	}

	u.EmployeeID = empID.String
	u.Title = title.String
	u.FirstName = fName.String
	u.LastName = lName.String
	u.Department = dept.String
	u.PhotoURL = photoURL.String
	if startDate.Valid {
		u.StartDate = &startDate.String
	}
	if endDate.Valid {
		u.EndDate = &endDate.String
		if endDate.String != "" && endDate.String < time.Now().Format("2006-01-02") {
			u.Status = "inactive"
		}
	}
	if deletedAt.Valid {
		u.DeletedAt = &deletedAt.Time
	}
	return &u, nil
}
