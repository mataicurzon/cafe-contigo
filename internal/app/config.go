package app

import (
	"errors"
	"fmt"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/mataicurzon/cafe-contigo/internal/assetstorage"
)

var tenantSlugPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

const DefaultMaxUploadBytes int64 = 40_000_000

// Config contains process-level runtime configuration.
type Config struct {
	AppEnv          string
	HTTPAddr        string
	DatabaseURL     string
	AdminTenantSlug string
	AdminTenantName string
	AdminPasscode   string
	AssetBackend    string
	AssetLocalDir   string
	AssetS3         assetstorage.S3Config
	MaxUploadBytes  int64
}

// LoadConfig reads configuration from the environment and applies local defaults.
func LoadConfig() (Config, error) {
	maxUploadBytes := DefaultMaxUploadBytes
	if value, set := os.LookupEnv("MAX_UPLOAD_BYTES"); set {
		parsed, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return Config{}, fmt.Errorf("invalid configuration: MAX_UPLOAD_BYTES must be a positive integer: %w", err)
		}
		maxUploadBytes = parsed
	}
	assetBackend := "local"
	if value, set := os.LookupEnv("ASSET_BACKEND"); set {
		assetBackend = value
	}
	assetLocalDir := ".data/assets"
	if value, set := os.LookupEnv("ASSET_LOCAL_DIR"); set {
		assetLocalDir = value
	}
	var usePathStyle bool
	if value, set := os.LookupEnv("ASSET_S3_USE_PATH_STYLE"); set && assetBackend == "s3" {
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			return Config{}, errors.New("invalid configuration: ASSET_S3_USE_PATH_STYLE must be a boolean")
		}
		usePathStyle = parsed
	}
	config := Config{
		AppEnv:          envOrDefault("APP_ENV", "production"),
		HTTPAddr:        envOrDefault("HTTP_ADDR", ":3000"),
		DatabaseURL:     envOrDefault("DATABASE_URL", "postgres://cafe_contigo:cafe_contigo@localhost:5432/cafe_contigo?sslmode=disable"),
		AdminTenantSlug: os.Getenv("ADMIN_TENANT_SLUG"),
		AdminTenantName: os.Getenv("ADMIN_TENANT_NAME"),
		AdminPasscode:   os.Getenv("ADMIN_PASSCODE"),
		AssetBackend:    assetBackend,
		AssetLocalDir:   assetLocalDir,
		AssetS3: assetstorage.S3Config{
			Bucket: os.Getenv("ASSET_S3_BUCKET"), Region: os.Getenv("ASSET_S3_REGION"),
			Endpoint: os.Getenv("ASSET_S3_ENDPOINT"), UsePathStyle: usePathStyle,
		},
		MaxUploadBytes: maxUploadBytes,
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
	if c.AssetBackend != "local" && c.AssetBackend != "s3" {
		validationErrors = append(validationErrors, errors.New("ASSET_BACKEND must be local or s3"))
	}
	if c.AssetBackend == "local" && strings.TrimSpace(c.AssetLocalDir) == "" {
		validationErrors = append(validationErrors, errors.New("ASSET_LOCAL_DIR must not be empty for local storage"))
	}
	if c.AssetBackend == "s3" {
		validationErrors = append(validationErrors, c.AssetS3.Validate())
	}
	if c.MaxUploadBytes < 1 || c.MaxUploadBytes == math.MaxInt64 {
		validationErrors = append(validationErrors, errors.New("MAX_UPLOAD_BYTES must be between 1 and 9223372036854775806"))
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
