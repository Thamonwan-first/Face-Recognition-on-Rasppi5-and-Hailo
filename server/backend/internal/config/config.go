package config

import (
	"fmt"
	"log"
	"os"
)

// Config holds runtime application and database configuration loaded from environment variables.
type Config struct {
	Port        string
	IsProd      bool
	JWTSecret   string
	UploadDir   string
	DatabaseURL string
}

// Load reads environment variables, applies development defaults, and validates required production secrets.
func Load() *Config {
	isProd := os.Getenv("ENV") == "production" || os.Getenv("GIN_MODE") == "release"

	jwtSecret := os.Getenv("JWT_SECRET")
	if jwtSecret == "" {
		if isProd {
			log.Fatalf("FATAL: JWT_SECRET environment variable is required in production mode.")
		}
		log.Println("⚠️ WARNING: JWT_SECRET is not set. Using fallback development key. DO NOT USE IN PRODUCTION.")
		jwtSecret = "attendance-dev-fallback-secret-key-change-in-prod"
	}

	uploadDir := os.Getenv("UPLOAD_DIR")
	if uploadDir == "" {
		uploadDir = "data/enrollment_images"
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8443"
	}

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		host := getEnv("DB_HOST", "localhost")
		dbPort := getEnv("DB_PORT", "5432")
		user := getEnv("DB_USER", "attendance_app")
		pass := getEnv("DB_PASSWORD", "changeme")
		dbName := getEnv("DB_NAME", "attendance")
		databaseURL = fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=disable", user, pass, host, dbPort, dbName)
	}

	return &Config{
		Port:        port,
		IsProd:      isProd,
		JWTSecret:   jwtSecret,
		UploadDir:   uploadDir,
		DatabaseURL: databaseURL,
	}
}

func getEnv(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}
