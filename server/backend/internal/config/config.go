package config

import (
	"fmt"
	"log"
	"os"
	"strings"
)

// DefaultTrustedProxies lists loopback and Docker container bridge networks used by Caddy.
var DefaultTrustedProxies = []string{"127.0.0.1/32", "::1/128", "172.16.0.0/12"}

// Config holds runtime application and database configuration loaded from environment variables.
type Config struct {
	Port               string
	IsProd             bool
	JWTSecret          string
	UploadDir          string
	DatabaseURL        string
	CORSAllowedOrigins []string
	TrustedProxies     []string
}

// Load reads environment variables, applies non-secret defaults, and validates required settings.
func Load() *Config {
	cfg, err := load()
	if err != nil {
		log.Fatalf("%v", err)
	}
	return cfg
}

func load() (*Config, error) {
	isProd := os.Getenv("ENV") == "production" || os.Getenv("GIN_MODE") == "release"

	jwtSecret, err := requireEnv("JWT_SECRET")
	if err != nil {
		return nil, err
	}

	uploadDir := getEnv("UPLOAD_DIR", "data/enrollment_images")
	port := getEnv("PORT", "8443")

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		host, err := requireEnv("DB_HOST")
		if err != nil {
			return nil, err
		}
		user, err := requireEnv("DB_USER")
		if err != nil {
			return nil, err
		}
		pass, err := requireEnv("DB_PASSWORD")
		if err != nil {
			return nil, err
		}
		dbName, err := requireEnv("DB_NAME")
		if err != nil {
			return nil, err
		}
		dbPort := getEnv("DB_PORT", "5432")
		sslMode := getEnv("DB_SSLMODE", "disable")
		databaseURL = fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=%s", user, pass, host, dbPort, dbName, sslMode)
	}

	corsOrigins := parseCSVEnv("CORS_ALLOWED_ORIGINS")
	trustedProxies := parseTrustedProxies(os.Getenv("TRUSTED_PROXIES"))

	return &Config{
		Port:               port,
		IsProd:             isProd,
		JWTSecret:          jwtSecret,
		UploadDir:          uploadDir,
		DatabaseURL:        databaseURL,
		CORSAllowedOrigins: corsOrigins,
		TrustedProxies:     trustedProxies,
	}, nil
}

func parseCSVEnv(key string) []string {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func parseTrustedProxies(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		out := make([]string, len(DefaultTrustedProxies))
		copy(out, DefaultTrustedProxies)
		return out
	}
	if strings.EqualFold(trimmed, "none") {
		return nil
	}
	return parseCSVEnv("TRUSTED_PROXIES")
}

func requireEnv(name string) (string, error) {
	if val := strings.TrimSpace(os.Getenv(name)); val != "" {
		return val, nil
	}
	return "", fmt.Errorf("FATAL: %s environment variable is required.", name)
}

func getEnv(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}
