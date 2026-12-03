package postgres

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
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

	if err := createSchema(db); err != nil {
		return nil, fmt.Errorf("failed to create postgres schema: %w", err)
	}

	if err := seedDefaults(db); err != nil {
		return nil, fmt.Errorf("failed to seed postgres defaults: %w", err)
	}

	return db, nil
}

func createSchema(db *sql.DB) error {
	schema := `
	CREATE TABLE IF NOT EXISTS admins (
		id VARCHAR(64) PRIMARY KEY,
		username VARCHAR(128) UNIQUE NOT NULL,
		password_hash VARCHAR(255) NOT NULL,
		role VARCHAR(32) DEFAULT 'admin',
		permissions TEXT DEFAULT '["*"]',
		created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		last_login TIMESTAMPTZ
	);

	-- Migration: ensure permissions column exists on admins table
	ALTER TABLE admins ADD COLUMN IF NOT EXISTS permissions TEXT DEFAULT '["*"]';

	CREATE TABLE IF NOT EXISTS auth_sessions (
		id VARCHAR(64) PRIMARY KEY,
		admin_id VARCHAR(64) NOT NULL REFERENCES admins(id) ON DELETE CASCADE,
		refresh_token_hash CHAR(64) UNIQUE NOT NULL,
		last_activity_at TIMESTAMPTZ NOT NULL,
		expires_at TIMESTAMPTZ NOT NULL,
		revoked_at TIMESTAMPTZ,
		created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
	);

	CREATE INDEX IF NOT EXISTS idx_auth_sessions_admin_id ON auth_sessions(admin_id);

	CREATE TABLE IF NOT EXISTS devices (
		id VARCHAR(64) PRIMARY KEY,
		name VARCHAR(128) NOT NULL,
		location VARCHAR(255),
		direction VARCHAR(32) DEFAULT 'AUTO',
		api_key_hash VARCHAR(255) NOT NULL,
		status VARCHAR(32) DEFAULT 'offline',
		ip_address VARCHAR(64),
		last_seen TIMESTAMPTZ,
		created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		revoked_at TIMESTAMPTZ
	);

	-- Migration: ensure ip_address column exists on devices table
	ALTER TABLE devices ADD COLUMN IF NOT EXISTS ip_address VARCHAR(64);

	CREATE TABLE IF NOT EXISTS device_state (
		device_id VARCHAR(64) PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
		applied_version INTEGER DEFAULT 0,
		model_version VARCHAR(128),
		sw_version VARCHAR(128),
		cpu_temp DOUBLE PRECISION,
		fps DOUBLE PRECISION,
		outbox_pending INTEGER DEFAULT 0,
		updated_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS users (
		id VARCHAR(64) PRIMARY KEY,
		employee_id VARCHAR(128) UNIQUE,
		title VARCHAR(64),
		first_name VARCHAR(128),
		last_name VARCHAR(128),
		name VARCHAR(255) NOT NULL,
		department VARCHAR(128),
		status VARCHAR(32) DEFAULT 'active',
		start_date DATE,
		end_date DATE,
		version INTEGER DEFAULT 1,
		deleted_at TIMESTAMPTZ,
		created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		updated_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);

	-- Migration: ensure start_date and end_date columns exist if table was previously created
	ALTER TABLE users ADD COLUMN IF NOT EXISTS start_date DATE;
	ALTER TABLE users ADD COLUMN IF NOT EXISTS end_date DATE;
	ALTER TABLE users ADD COLUMN IF NOT EXISTS photo_url VARCHAR(255);

	-- Sequence for monotonic atomic user versioning across concurrent writes
	CREATE SEQUENCE IF NOT EXISTS user_version_seq;
	SELECT setval('user_version_seq', GREATEST(COALESCE((SELECT MAX(version) FROM users), 0) + 1, 1), false);

	CREATE TABLE IF NOT EXISTS user_embeddings (
		id VARCHAR(64) PRIMARY KEY,
		user_id VARCHAR(64) NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		embedding BYTEA NOT NULL,
		model_version VARCHAR(128) DEFAULT 'arcface_mobilefacenet_v1',
		source VARCHAR(64) DEFAULT 'kiosk',
		device_id VARCHAR(64),
		quality_score DOUBLE PRECISION DEFAULT 1.0,
		created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		CONSTRAINT uq_user_embeddings_user_id UNIQUE (user_id)
	);

	CREATE TABLE IF NOT EXISTS attendance_events (
		event_id VARCHAR(64) PRIMARY KEY,
		user_id VARCHAR(64) NOT NULL,
		device_id VARCHAR(64) NOT NULL,
		direction VARCHAR(32) DEFAULT 'AUTO',
		confidence DOUBLE PRECISION NOT NULL,
		clock_synced BOOLEAN DEFAULT FALSE,
		snapshot_url VARCHAR(255),
		created_at TIMESTAMPTZ NOT NULL,
		synced_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);

	-- Migration: ensure snapshot_url and notes exist on attendance_events
	ALTER TABLE attendance_events ADD COLUMN IF NOT EXISTS snapshot_url VARCHAR(255);
	ALTER TABLE attendance_events ADD COLUMN IF NOT EXISTS notes TEXT;

	CREATE TABLE IF NOT EXISTS attendance_pairs (
		id SERIAL PRIMARY KEY,
		user_id VARCHAR(64) NOT NULL,
		check_in_event_id VARCHAR(64),
		check_out_event_id VARCHAR(64),
		check_in_snapshot VARCHAR(255),
		check_out_snapshot VARCHAR(255),
		work_date DATE NOT NULL,
		hours_worked DOUBLE PRECISION,
		status VARCHAR(32) DEFAULT 'open',
		is_manual BOOLEAN DEFAULT FALSE,
		adjustment_reason TEXT DEFAULT '',
		created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		updated_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);

	-- Migration: ensure is_manual, adjustment_reason and snapshot columns exist
	ALTER TABLE attendance_pairs ADD COLUMN IF NOT EXISTS is_manual BOOLEAN DEFAULT FALSE;
	ALTER TABLE attendance_pairs ADD COLUMN IF NOT EXISTS adjustment_reason TEXT DEFAULT '';
	ALTER TABLE attendance_pairs ADD COLUMN IF NOT EXISTS check_in_snapshot VARCHAR(255);
	ALTER TABLE attendance_pairs ADD COLUMN IF NOT EXISTS check_out_snapshot VARCHAR(255);

	CREATE TABLE IF NOT EXISTS unrecognized_scans (
		id VARCHAR(64) PRIMARY KEY,
		device_id VARCHAR(64) NOT NULL,
		snapshot_url VARCHAR(255) NOT NULL,
		confidence DOUBLE PRECISION DEFAULT 0.0,
		status VARCHAR(32) DEFAULT 'pending',
		resolved_user_id VARCHAR(64),
		resolved_at TIMESTAMPTZ,
		created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS enrollment_jobs (
		id VARCHAR(64) PRIMARY KEY,
		user_id VARCHAR(64) NOT NULL,
		image_path VARCHAR(512),
		status VARCHAR(32) DEFAULT 'pending',
		assigned_device_id VARCHAR(64),
		created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		processed_at TIMESTAMPTZ,
		expires_at TIMESTAMPTZ
	);

	CREATE TABLE IF NOT EXISTS audit_log (
		id SERIAL PRIMARY KEY,
		admin_id VARCHAR(64),
		action VARCHAR(128) NOT NULL,
		target_type VARCHAR(64),
		target_id VARCHAR(64),
		detail TEXT,
		created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS system_settings (
		key VARCHAR(64) PRIMARY KEY,
		value TEXT NOT NULL,
		updated_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);

	-- Migration: add mode to devices
	ALTER TABLE devices ADD COLUMN IF NOT EXISTS mode VARCHAR(32) DEFAULT 'attendance';

	-- Meetings and Attendees tables
	CREATE TABLE IF NOT EXISTS meetings (
		id VARCHAR(64) PRIMARY KEY,
		title VARCHAR(255) NOT NULL,
		description TEXT DEFAULT '',
		location VARCHAR(128) DEFAULT '',
		device_id VARCHAR(64) REFERENCES devices(id) ON DELETE SET NULL,
		meeting_date DATE NOT NULL,
		start_time VARCHAR(8) NOT NULL,
		end_time VARCHAR(8) NOT NULL,
		late_threshold_minutes INT DEFAULT 15,
		status VARCHAR(32) DEFAULT 'scheduled',
		created_by VARCHAR(64) DEFAULT '',
		created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		updated_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS meeting_attendees (
		id SERIAL PRIMARY KEY,
		meeting_id VARCHAR(64) NOT NULL REFERENCES meetings(id) ON DELETE CASCADE,
		user_id VARCHAR(64) NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		event_id VARCHAR(64),
		scanned_at TIMESTAMPTZ NOT NULL,
		snapshot_url VARCHAR(255) DEFAULT '',
		status VARCHAR(32) DEFAULT 'on_time',
		minutes_late INT DEFAULT 0,
		notes TEXT DEFAULT '',
		created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		UNIQUE(meeting_id, user_id)
	);

	-- Performance Indexes for O(1) and O(log N) lookups
	CREATE INDEX IF NOT EXISTS idx_pg_devices_api_key_hash ON devices(api_key_hash);
	CREATE INDEX IF NOT EXISTS idx_pg_users_version ON users(version);
	CREATE INDEX IF NOT EXISTS idx_pg_user_embeddings_user_id ON user_embeddings(user_id);
	CREATE INDEX IF NOT EXISTS idx_pg_pairs_user_workdate_status ON attendance_pairs(user_id, work_date, status);
	CREATE INDEX IF NOT EXISTS idx_pg_pairs_workdate ON attendance_pairs(work_date);
	CREATE INDEX IF NOT EXISTS idx_pg_attendance_events_user_created ON attendance_events(user_id, created_at);
	CREATE INDEX IF NOT EXISTS idx_pg_unrecognized_created ON unrecognized_scans(created_at);
	CREATE INDEX IF NOT EXISTS idx_pg_unrecognized_status ON unrecognized_scans(status);
	CREATE INDEX IF NOT EXISTS idx_pg_meetings_device_date ON meetings(device_id, meeting_date);
	CREATE INDEX IF NOT EXISTS idx_pg_meeting_attendees_meeting_user ON meeting_attendees(meeting_id, user_id);
	`
	_, err := db.Exec(schema)
	return err
}

func seedDefaults(db *sql.DB) error {
	isProd := os.Getenv("ENV") == "production" || os.Getenv("GIN_MODE") == "release"

	// 1. Seed Admin
	var count int
	_ = db.QueryRow("SELECT COUNT(*) FROM admins WHERE username = 'admin'").Scan(&count)
	if count == 0 {
		defaultPass := os.Getenv("ADMIN_DEFAULT_PASSWORD")
		if defaultPass == "" {
			if isProd {
				return fmt.Errorf("ADMIN_DEFAULT_PASSWORD environment variable is required in production mode")
			}
			defaultPass = "admin1234"
			fmt.Println("⚠️ NOTICE: Created default admin 'admin' with initial password 'admin1234'. Change this immediately.")
		}
		hash, _ := hasher.HashPassword(defaultPass)
		_, _ = db.Exec(
			"INSERT INTO admins (id, username, password_hash, role, permissions, created_at) VALUES ($1, $2, $3, $4, $5, CURRENT_TIMESTAMP)",
			"admin-default-uuid", "admin", hash, "admin", `["*"]`,
		)
	} else {
		// Ensure default admin has full permissions
		_, _ = db.Exec("UPDATE admins SET permissions = '[\"*\"]' WHERE username = 'admin' AND (permissions IS NULL OR permissions = '' OR permissions = '[]')")
	}

	// 2. Seed Default System Settings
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
