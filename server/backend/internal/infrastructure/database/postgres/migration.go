package postgres

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strconv"
	"strings"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

const migrationAdvisoryLockID int64 = 746293510

type schemaMigration struct {
	version  int64
	name     string
	sql      string
	checksum string
}

func loadSchemaMigrations() ([]schemaMigration, error) {
	files, err := fs.ReadDir(migrationFiles, "migrations")
	if err != nil {
		return nil, fmt.Errorf("read embedded migrations: %w", err)
	}

	migrations := make([]schemaMigration, 0, len(files))
	seenVersions := make(map[int64]struct{}, len(files))
	for _, file := range files {
		if file.IsDir() || !strings.HasSuffix(file.Name(), ".sql") {
			continue
		}

		base := strings.TrimSuffix(path.Base(file.Name()), ".sql")
		versionText, name, ok := strings.Cut(base, "_")
		if !ok || name == "" {
			return nil, fmt.Errorf("invalid migration filename %q: expected <version>_<name>.sql", file.Name())
		}
		version, err := strconv.ParseInt(versionText, 10, 64)
		if err != nil || version < 1 {
			return nil, fmt.Errorf("invalid migration version in filename %q", file.Name())
		}
		if _, exists := seenVersions[version]; exists {
			return nil, fmt.Errorf("duplicate migration version %d", version)
		}
		seenVersions[version] = struct{}{}

		contents, err := migrationFiles.ReadFile("migrations/" + file.Name())
		if err != nil {
			return nil, fmt.Errorf("read migration %q: %w", file.Name(), err)
		}
		checksum := fmt.Sprintf("%x", sha256.Sum256(contents))
		migrations = append(migrations, schemaMigration{
			version:  version,
			name:     name,
			sql:      string(contents),
			checksum: checksum,
		})
	}

	sort.Slice(migrations, func(i, j int) bool {
		return migrations[i].version < migrations[j].version
	})
	return migrations, nil
}

func runMigrations(db *sql.DB) error {
	migrations, err := loadSchemaMigrations()
	if err != nil {
		return err
	}
	if _, err := db.ExecContext(context.Background(), `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version BIGINT PRIMARY KEY,
			name TEXT NOT NULL,
			checksum CHAR(64) NOT NULL,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`); err != nil {
		return fmt.Errorf("create schema migration tracking table: %w", err)
	}

	ctx := context.Background()
	for _, migration := range migrations {
		if err := applyMigration(ctx, db, migration); err != nil {
			return fmt.Errorf("apply migration %04d_%s: %w", migration.version, migration.name, err)
		}
	}
	return nil
}

func applyMigration(ctx context.Context, db *sql.DB, migration schemaMigration) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", migrationAdvisoryLockID); err != nil {
		return fmt.Errorf("acquire migration lock: %w", err)
	}

	var name, checksum string
	err = tx.QueryRowContext(ctx,
		"SELECT name, checksum FROM schema_migrations WHERE version = $1",
		migration.version,
	).Scan(&name, &checksum)
	switch {
	case err == nil:
		if name != migration.name || strings.TrimSpace(checksum) != migration.checksum {
			return fmt.Errorf("applied migration %04d_%s does not match the embedded migration", migration.version, migration.name)
		}
		return tx.Commit()
	case err != sql.ErrNoRows:
		return fmt.Errorf("check migration version: %w", err)
	}

	if _, err := tx.ExecContext(ctx, migration.sql); err != nil {
		return fmt.Errorf("execute migration SQL: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO schema_migrations (version, name, checksum) VALUES ($1, $2, $3)",
		migration.version, migration.name, migration.checksum,
	); err != nil {
		return fmt.Errorf("record migration: %w", err)
	}
	return tx.Commit()
}
