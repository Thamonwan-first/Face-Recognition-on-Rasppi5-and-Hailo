package postgres

import "testing"

func TestNewPostgresDBRequiresDatabaseURL(t *testing.T) {
	db, err := NewPostgresDB("")
	if err == nil {
		if db != nil {
			_ = db.Close()
		}
		t.Fatal("expected an error when the database URL is empty")
	}
	if db != nil {
		_ = db.Close()
		t.Fatal("expected no database handle when the database URL is empty")
	}
}

func TestResolveDefaultAdminPasswordRequiresEnv(t *testing.T) {
	t.Setenv("ADMIN_DEFAULT_PASSWORD", "")
	if _, err := resolveDefaultAdminPassword(); err == nil {
		t.Fatal("expected error when ADMIN_DEFAULT_PASSWORD is empty")
	}

	t.Setenv("ADMIN_DEFAULT_PASSWORD", "   ")
	if _, err := resolveDefaultAdminPassword(); err == nil {
		t.Fatal("expected error when ADMIN_DEFAULT_PASSWORD is whitespace")
	}

	t.Setenv("ADMIN_DEFAULT_PASSWORD", "strong-initial-password")
	got, err := resolveDefaultAdminPassword()
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if got != "strong-initial-password" {
		t.Fatalf("unexpected password returned: %q", got)
	}
}
