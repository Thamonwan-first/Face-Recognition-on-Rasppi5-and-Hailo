package postgres

import (
	"database/sql"
	"os"
	"strings"
	"testing"
)

func TestInitialSchemaMigrationPreservesExistingData(t *testing.T) {
	migrations, err := loadSchemaMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if len(migrations) == 0 {
		t.Fatal("expected at least one schema migration")
	}

	initial := migrations[0]
	if initial.version != 1 || initial.name != "initial_schema" {
		t.Fatalf("first migration = %04d_%s, want 0001_initial_schema", initial.version, initial.name)
	}

	sql := strings.ToUpper(initial.sql)
	for _, destructiveStatement := range []string{"DROP TABLE", "DROP COLUMN", "TRUNCATE", "DELETE FROM"} {
		if strings.Contains(sql, destructiveStatement) {
			t.Errorf("initial schema migration contains destructive statement %q", destructiveStatement)
		}
	}
	if !strings.Contains(sql, "CREATE TABLE IF NOT EXISTS") {
		t.Error("initial schema migration should create missing tables without replacing existing ones")
	}

	if len(migrations) < 2 || migrations[1].version != 2 || migrations[1].name != "device_metrics_history" {
		t.Fatalf("expected second migration 0002_device_metrics_history, got %+v", migrations)
	}
	metricsSQL := strings.ToUpper(migrations[1].sql)
	if !strings.Contains(metricsSQL, "CREATE TABLE IF NOT EXISTS DEVICE_METRICS_HISTORY") {
		t.Error("second migration should create device_metrics_history safely")
	}
}

func TestLoadSchemaMigrationsReturnsOrderedVersions(t *testing.T) {
	migrations, err := loadSchemaMigrations()
	if err != nil {
		t.Fatal(err)
	}

	for i := 1; i < len(migrations); i++ {
		if migrations[i-1].version >= migrations[i].version {
			t.Fatalf("migration versions are not strictly increasing: %d then %d", migrations[i-1].version, migrations[i].version)
		}
	}
}

func TestRunMigrationsAgainstPostgres(t *testing.T) {
	databaseURL := os.Getenv("POSTGRES_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set POSTGRES_TEST_DATABASE_URL to an empty, disposable PostgreSQL database to run the integration test")
	}

	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		t.Fatalf("open PostgreSQL test database: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	if err := db.Ping(); err != nil {
		t.Fatalf("connect to PostgreSQL test database: %v", err)
	}

	var databaseName string
	if err := db.QueryRow("SELECT current_database()").Scan(&databaseName); err != nil {
		t.Fatalf("identify PostgreSQL test database: %v", err)
	}
	if !strings.HasSuffix(strings.ToLower(databaseName), "_test") {
		t.Fatalf("PostgreSQL integration test requires a disposable database with a name ending in _test, got %q", databaseName)
	}

	var hasTables bool
	if err := db.QueryRow(`
		SELECT EXISTS (
			SELECT 1
			FROM pg_tables
			WHERE schemaname = current_schema()
		)
	`).Scan(&hasTables); err != nil {
		t.Fatalf("check PostgreSQL test database is empty: %v", err)
	}
	if hasTables {
		t.Fatal("PostgreSQL integration test requires an empty, disposable database")
	}

	_, err = db.Exec(`
		CREATE TABLE admins (
			id VARCHAR(64) PRIMARY KEY,
			username VARCHAR(128) UNIQUE NOT NULL,
			password_hash VARCHAR(255) NOT NULL,
			role VARCHAR(32) DEFAULT 'admin',
			created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
			last_login TIMESTAMPTZ
		)
	`)
	if err != nil {
		t.Fatalf("create legacy admin table: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO admins (id, username, password_hash)
		VALUES ('migration-test-admin', 'migration-test-admin', 'existing-hash')
	`); err != nil {
		t.Fatalf("create legacy admin record: %v", err)
	}

	if err := runMigrations(db); err != nil {
		t.Fatalf("apply schema migrations: %v", err)
	}
	if err := runMigrations(db); err != nil {
		t.Fatalf("rerun schema migrations: %v", err)
	}

	var passwordHash, permissions string
	if err := db.QueryRow(`
		SELECT password_hash, permissions
		FROM admins
		WHERE id = 'migration-test-admin'
	`).Scan(&passwordHash, &permissions); err != nil {
		t.Fatalf("read preserved admin record: %v", err)
	}
	if passwordHash != "existing-hash" {
		t.Errorf("existing admin password hash = %q, want it to remain unchanged", passwordHash)
	}
	if permissions != `["*"]` {
		t.Errorf("new permissions column default = %q, want %q", permissions, `["*"]`)
	}

	migrations, err := loadSchemaMigrations()
	if err != nil {
		t.Fatalf("load schema migrations: %v", err)
	}
	var appliedMigrations int
	if err := db.QueryRow("SELECT COUNT(*) FROM schema_migrations").Scan(&appliedMigrations); err != nil {
		t.Fatalf("count applied migrations: %v", err)
	}
	if appliedMigrations != len(migrations) {
		t.Errorf("recorded migrations = %d, want %d after rerunning migrations", appliedMigrations, len(migrations))
	}
}
