package config

import (
	"reflect"
	"strings"
	"testing"
)

func clearConfigEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"ENV",
		"GIN_MODE",
		"JWT_SECRET",
		"DB_HOST",
		"DB_PORT",
		"DB_USER",
		"DB_PASSWORD",
		"DB_NAME",
		"DATABASE_URL",
		"DB_SSLMODE",
		"CORS_ALLOWED_ORIGINS",
		"TRUSTED_PROXIES",
		"UPLOAD_DIR",
		"PORT",
	} {
		t.Setenv(key, "")
	}
}

func TestLoadRequiresExplicitSettingsEvenInDevelopment(t *testing.T) {
	cases := []struct {
		name    string
		env     map[string]string
		wantErr string
	}{
		{
			name:    "missing JWT_SECRET",
			env:     map[string]string{},
			wantErr: "JWT_SECRET",
		},
		{
			name: "missing DB_HOST",
			env: map[string]string{
				"JWT_SECRET": "dev-jwt-secret",
			},
			wantErr: "DB_HOST",
		},
		{
			name: "missing DB_USER",
			env: map[string]string{
				"JWT_SECRET": "dev-jwt-secret",
				"DB_HOST":    "localhost",
			},
			wantErr: "DB_USER",
		},
		{
			name: "missing DB_PASSWORD",
			env: map[string]string{
				"JWT_SECRET": "dev-jwt-secret",
				"DB_HOST":    "localhost",
				"DB_USER":    "attendance_app",
			},
			wantErr: "DB_PASSWORD",
		},
		{
			name: "missing DB_NAME",
			env: map[string]string{
				"JWT_SECRET":  "dev-jwt-secret",
				"DB_HOST":     "localhost",
				"DB_USER":     "attendance_app",
				"DB_PASSWORD": "dev-db-password",
			},
			wantErr: "DB_NAME",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearConfigEnv(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			_, err := load()
			if err == nil {
				t.Fatalf("expected error mentioning %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error mentioning %q, got: %v", tc.wantErr, err)
			}
		})
	}
}

func TestLoadValidConfigDefaultsAndOverrides(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("JWT_SECRET", "dev-jwt-secret")
	t.Setenv("DB_HOST", "localhost")
	t.Setenv("DB_USER", "attendance_app")
	t.Setenv("DB_PASSWORD", "dev-db-password")
	t.Setenv("DB_NAME", "attendance")

	cfg, err := load()
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if cfg.IsProd {
		t.Fatalf("expected IsProd=false when ENV/GIN_MODE unset")
	}
	if cfg.Port != "8443" {
		t.Fatalf("expected default port 8443, got %q", cfg.Port)
	}
	if cfg.UploadDir != "data/enrollment_images" {
		t.Fatalf("expected default uploadDir, got %q", cfg.UploadDir)
	}
	expectedDB := "postgres://attendance_app:dev-db-password@localhost:5432/attendance?sslmode=disable"
	if cfg.DatabaseURL != expectedDB {
		t.Fatalf("expected DatabaseURL %q, got %q", expectedDB, cfg.DatabaseURL)
	}
	if len(cfg.CORSAllowedOrigins) != 0 {
		t.Fatalf("expected empty CORSAllowedOrigins by default, got %v", cfg.CORSAllowedOrigins)
	}
	if !reflect.DeepEqual(cfg.TrustedProxies, DefaultTrustedProxies) {
		t.Fatalf("expected DefaultTrustedProxies %v, got %v", DefaultTrustedProxies, cfg.TrustedProxies)
	}
	for _, cidr := range cfg.TrustedProxies {
		if cidr == "10.0.0.0/8" {
			t.Fatalf("DefaultTrustedProxies must not include broad 10.0.0.0/8")
		}
	}
}

func TestLoadProductionAndDatabaseURL(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("ENV", "production")
	t.Setenv("JWT_SECRET", "super-secret-jwt")
	t.Setenv("DATABASE_URL", "postgres://user:pass@db.internal:5432/attendance?sslmode=require")
	t.Setenv("CORS_ALLOWED_ORIGINS", "https://dash.example.com, https://admin.example.com")
	t.Setenv("TRUSTED_PROXIES", "none")

	cfg, err := load()
	if err != nil {
		t.Fatalf("expected no error with DATABASE_URL, got: %v", err)
	}
	if !cfg.IsProd {
		t.Fatalf("expected IsProd=true")
	}
	if cfg.DatabaseURL != "postgres://user:pass@db.internal:5432/attendance?sslmode=require" {
		t.Fatalf("unexpected DatabaseURL: %q", cfg.DatabaseURL)
	}
	wantOrigins := []string{"https://dash.example.com", "https://admin.example.com"}
	if !reflect.DeepEqual(cfg.CORSAllowedOrigins, wantOrigins) {
		t.Fatalf("expected CORSAllowedOrigins %v, got %v", wantOrigins, cfg.CORSAllowedOrigins)
	}
	if cfg.TrustedProxies != nil {
		t.Fatalf("expected nil TrustedProxies when TRUSTED_PROXIES=none, got %v", cfg.TrustedProxies)
	}

	t.Setenv("DATABASE_URL", "")
	t.Setenv("DB_HOST", "postgres")
	t.Setenv("DB_USER", "attendance_app")
	t.Setenv("DB_PASSWORD", "strong-db-password")
	t.Setenv("DB_NAME", "attendance")
	t.Setenv("DB_SSLMODE", "require")
	t.Setenv("TRUSTED_PROXIES", "172.18.0.10/32")

	cfg, err = load()
	if err != nil {
		t.Fatalf("expected no error with DB_* + DB_SSLMODE, got: %v", err)
	}
	if !strings.HasSuffix(cfg.DatabaseURL, "?sslmode=require") {
		t.Fatalf("expected sslmode=require, got %q", cfg.DatabaseURL)
	}
	if !reflect.DeepEqual(cfg.TrustedProxies, []string{"172.18.0.10/32"}) {
		t.Fatalf("unexpected TrustedProxies: %v", cfg.TrustedProxies)
	}
}
