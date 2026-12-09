package postgres

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"attendance-backend/internal/infrastructure/auth/hasher"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func NewPostgresDB(databaseURL string) (*sql.DB, error) {
	if databaseURL == "" {
		return nil, errors.New("database URL is required")
	}

	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return nil, fmt.Errorf("failed to open postgres database: %w", err)
	}

	// Configure connection pool to prevent unbounded growth and connection exhaustion
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(10)
	db.SetConnMaxLifetime(5 * time.Minute)

	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("failed to ping postgres database: %w", err)
	}

	if err := runMigrations(db); err != nil {
		return nil, fmt.Errorf("failed to run postgres migrations: %w", err)
	}

	if err := seedDefaults(db); err != nil {
		return nil, fmt.Errorf("failed to seed postgres defaults: %w", err)
	}

	return db, nil
}

func resolveDefaultAdminPassword() (string, error) {
	defaultPass := strings.TrimSpace(os.Getenv("ADMIN_DEFAULT_PASSWORD"))
	if defaultPass == "" {
		return "", fmt.Errorf("ADMIN_DEFAULT_PASSWORD environment variable is required to initialize the default admin account")
	}
	return defaultPass, nil
}

func seedDefaults(db *sql.DB) error {
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM admins WHERE username = 'admin'").Scan(&count); err != nil {
		return fmt.Errorf("failed to check existing admin account: %w", err)
	}
	if count == 0 {
		defaultPass, err := resolveDefaultAdminPassword()
		if err != nil {
			return err
		}
		hash, err := hasher.HashPassword(defaultPass)
		if err != nil {
			return fmt.Errorf("failed to hash default admin password: %w", err)
		}
		if _, err := db.Exec(
			"INSERT INTO admins (id, username, password_hash, role, permissions, created_at) VALUES ($1, $2, $3, $4, $5, CURRENT_TIMESTAMP)",
			"admin-default-uuid", "admin", hash, "admin", `["*"]`,
		); err != nil {
			return fmt.Errorf("failed to create default admin account: %w", err)
		}
	} else {
		_, _ = db.Exec("UPDATE admins SET permissions = '[\"*\"]' WHERE username = 'admin' AND (permissions IS NULL OR permissions = '' OR permissions = '[]')")
	}

	defaultSettings := map[string]string{
		"work_start_time":       "08:30",
		"work_end_time":         "17:30",
		"min_work_hours":        "8.0",
		"debounce_seconds":      "5",
		"recognition_threshold": "0.52",
	}
	for k, v := range defaultSettings {
		_, _ = db.Exec("INSERT INTO system_settings (key, value, updated_at) VALUES ($1, $2, CURRENT_TIMESTAMP) ON CONFLICT (key) DO NOTHING", k, v)
	}

	_, err := db.Exec(`
		UPDATE system_settings
		SET value = CASE key
			WHEN 'debounce_seconds' THEN '5'
			WHEN 'recognition_threshold' THEN '0.52'
		END,
		updated_at = CURRENT_TIMESTAMP
		WHERE key IN ('debounce_seconds', 'recognition_threshold')
		  AND (SELECT value FROM system_settings WHERE key = 'debounce_seconds') = '60'
		  AND (SELECT value FROM system_settings WHERE key = 'recognition_threshold') = '0.65'
	`)
	if err != nil {
		return fmt.Errorf("failed to migrate default kiosk recognition settings: %w", err)
	}

	return nil
}
