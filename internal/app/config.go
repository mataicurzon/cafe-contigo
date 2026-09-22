package app

import "os"

// Config contains process-level runtime configuration.
type Config struct {
	HTTPAddr    string
	DatabaseURL string
}

// LoadConfig reads configuration from the environment and applies local defaults.
func LoadConfig() Config {
	return Config{
		HTTPAddr:    envOrDefault("HTTP_ADDR", ":3000"),
		DatabaseURL: envOrDefault("DATABASE_URL", "postgres://cafe_contigo:cafe_contigo@localhost:5432/cafe_contigo?sslmode=disable"),
	}
}

func envOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
