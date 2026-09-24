package app

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
)

var tenantSlugPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// Config contains process-level runtime configuration.
type Config struct {
	AppEnv          string
	HTTPAddr        string
	DatabaseURL     string
	AdminTenantSlug string
	AdminTenantName string
	AdminPasscode   string
}

// LoadConfig reads configuration from the environment and applies local defaults.
func LoadConfig() (Config, error) {
	config := Config{
		AppEnv:          envOrDefault("APP_ENV", "production"),
		HTTPAddr:        envOrDefault("HTTP_ADDR", ":3000"),
		DatabaseURL:     envOrDefault("DATABASE_URL", "postgres://cafe_contigo:cafe_contigo@localhost:5432/cafe_contigo?sslmode=disable"),
		AdminTenantSlug: os.Getenv("ADMIN_TENANT_SLUG"),
		AdminTenantName: os.Getenv("ADMIN_TENANT_NAME"),
		AdminPasscode:   os.Getenv("ADMIN_PASSCODE"),
	}

	if err := config.Validate(); err != nil {
		return Config{}, err
	}

	return config, nil
}

// SecureCookies allows HTTP cookies only in explicitly selected development mode.
func (c Config) SecureCookies() bool {
	return c.AppEnv != "development"
}

// Validate checks configuration required before process startup.
func (c Config) Validate() error {
	var validationErrors []error

	if c.HTTPAddr == "" {
		validationErrors = append(validationErrors, errors.New("HTTP_ADDR must not be empty"))
	}
	if c.DatabaseURL == "" {
		validationErrors = append(validationErrors, errors.New("DATABASE_URL must not be empty"))
	}
	if !tenantSlugPattern.MatchString(c.AdminTenantSlug) {
		validationErrors = append(validationErrors, errors.New("ADMIN_TENANT_SLUG must contain lowercase letters or digits separated by single hyphens"))
	}
	if strings.TrimSpace(c.AdminTenantName) == "" {
		validationErrors = append(validationErrors, errors.New("ADMIN_TENANT_NAME must not be blank"))
	}
	if strings.TrimSpace(c.AdminPasscode) == "" {
		validationErrors = append(validationErrors, errors.New("ADMIN_PASSCODE must not be blank"))
	} else if len([]byte(c.AdminPasscode)) > 72 {
		validationErrors = append(validationErrors, errors.New("ADMIN_PASSCODE must not exceed 72 bytes"))
	}

	if err := errors.Join(validationErrors...); err != nil {
		return fmt.Errorf("invalid configuration: %w", err)
	}

	return nil
}

func envOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
