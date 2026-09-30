package app

import (
	"strings"
	"testing"
)

func TestLoadConfig(t *testing.T) {
	tests := []struct {
		name            string
		httpAddr        string
		databaseURL     string
		wantHTTPAddr    string
		wantDatabaseURL string
	}{
		{
			name:            "local defaults",
			wantHTTPAddr:    ":3000",
			wantDatabaseURL: "postgres://cafe_contigo:cafe_contigo@localhost:5432/cafe_contigo?sslmode=disable",
		},
		{
			name:            "environment overrides",
			httpAddr:        ":8080",
			databaseURL:     "postgres://application:secret@database:5432/application",
			wantHTTPAddr:    ":8080",
			wantDatabaseURL: "postgres://application:secret@database:5432/application",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("HTTP_ADDR", test.httpAddr)
			t.Setenv("DATABASE_URL", test.databaseURL)
			t.Setenv("ADMIN_TENANT_SLUG", "home-cafe")
			t.Setenv("ADMIN_TENANT_NAME", "Home Cafe")
			t.Setenv("ADMIN_PASSCODE", "coffee-with-friends")

			config, err := LoadConfig()
			if err != nil {
				t.Fatalf("LoadConfig() error = %v", err)
			}
			if config.HTTPAddr != test.wantHTTPAddr {
				t.Fatalf("HTTPAddr = %q, want %q", config.HTTPAddr, test.wantHTTPAddr)
			}
			if config.DatabaseURL != test.wantDatabaseURL {
				t.Fatalf("DatabaseURL = %q, want %q", config.DatabaseURL, test.wantDatabaseURL)
			}
			if config.AdminTenantSlug != "home-cafe" {
				t.Fatalf("AdminTenantSlug = %q, want %q", config.AdminTenantSlug, "home-cafe")
			}
			if config.AdminTenantName != "Home Cafe" {
				t.Fatalf("AdminTenantName = %q, want %q", config.AdminTenantName, "Home Cafe")
			}
			if config.AdminPasscode != "coffee-with-friends" {
				t.Fatalf("AdminPasscode = %q, want configured passcode", config.AdminPasscode)
			}
			if config.AssetBackend != "local" || config.AssetLocalDir != ".data/assets" || config.MaxUploadBytes != DefaultMaxUploadBytes {
				t.Fatalf("asset defaults = %q, %q, %d", config.AssetBackend, config.AssetLocalDir, config.MaxUploadBytes)
			}
		})
	}
}

func TestLoadAssetConfig(t *testing.T) {
	t.Setenv("ADMIN_TENANT_SLUG", "home")
	t.Setenv("ADMIN_TENANT_NAME", "Home Cafe")
	t.Setenv("ADMIN_PASSCODE", "test-passcode")
	t.Setenv("ASSET_BACKEND", "local")
	t.Setenv("ASSET_LOCAL_DIR", t.TempDir())
	t.Setenv("MAX_UPLOAD_BYTES", "123456")
	config, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if config.MaxUploadBytes != 123456 || config.AssetLocalDir == "" {
		t.Fatalf("asset overrides = %+v", config)
	}
	for _, value := range []string{"", "0", "-1", "bad", "9223372036854775807", "9223372036854775808"} {
		t.Run(value, func(t *testing.T) {
			t.Setenv("MAX_UPLOAD_BYTES", value)
			if _, err := LoadConfig(); err == nil || !strings.Contains(err.Error(), "MAX_UPLOAD_BYTES") {
				t.Fatalf("MAX_UPLOAD_BYTES=%q error = %v", value, err)
			}
		})
	}
	t.Run("empty backend", func(t *testing.T) {
		t.Setenv("ASSET_BACKEND", "")
		if _, err := LoadConfig(); err == nil || !strings.Contains(err.Error(), "ASSET_BACKEND") {
			t.Fatalf("empty backend error = %v", err)
		}
	})
	t.Run("empty local directory", func(t *testing.T) {
		t.Setenv("ASSET_LOCAL_DIR", "")
		if _, err := LoadConfig(); err == nil || !strings.Contains(err.Error(), "ASSET_LOCAL_DIR") {
			t.Fatalf("empty local directory error = %v", err)
		}
	})
	config.AssetBackend = "ftp"
	if err := config.Validate(); err == nil || !strings.Contains(err.Error(), "ASSET_BACKEND") {
		t.Fatalf("unsupported asset backend error = %v", err)
	}
	config.AssetBackend = "local"
	config.AssetLocalDir = " "
	if err := config.Validate(); err == nil || !strings.Contains(err.Error(), "ASSET_LOCAL_DIR") {
		t.Fatalf("blank asset dir error = %v", err)
	}
}

func TestLoadConfigRejectsInvalidAdminBootstrap(t *testing.T) {
	tests := []struct {
		name        string
		slug        string
		tenantName  string
		passcode    string
		wantMessage string
	}{
		{
			name:        "missing slug",
			tenantName:  "Home Cafe",
			passcode:    "coffee-with-friends",
			wantMessage: "ADMIN_TENANT_SLUG",
		},
		{
			name:        "invalid slug",
			slug:        "Home Cafe",
			tenantName:  "Home Cafe",
			passcode:    "coffee-with-friends",
			wantMessage: "ADMIN_TENANT_SLUG",
		},
		{
			name:        "blank tenant name",
			slug:        "home",
			tenantName:  "   ",
			passcode:    "coffee-with-friends",
			wantMessage: "ADMIN_TENANT_NAME",
		},
		{
			name:        "blank passcode",
			slug:        "home",
			tenantName:  "Home Cafe",
			passcode:    "   ",
			wantMessage: "ADMIN_PASSCODE",
		},
		{
			name:        "passcode exceeds bcrypt limit",
			slug:        "home",
			tenantName:  "Home Cafe",
			passcode:    strings.Repeat("a", 73),
			wantMessage: "72 bytes",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("ADMIN_TENANT_SLUG", test.slug)
			t.Setenv("ADMIN_TENANT_NAME", test.tenantName)
			t.Setenv("ADMIN_PASSCODE", test.passcode)

			_, err := LoadConfig()
			if err == nil {
				t.Fatal("LoadConfig() error = nil")
			}
			if !strings.Contains(err.Error(), test.wantMessage) {
				t.Fatalf("LoadConfig() error = %q, want it to mention %q", err, test.wantMessage)
			}
		})
	}
}

func TestSecureCookies(t *testing.T) {
	for _, environment := range []string{"", "production", "staging", "development"} {
		t.Run(environment, func(t *testing.T) {
			config := validTestConfig(t)
			config.AppEnv = environment
			if got, want := config.SecureCookies(), environment != "development"; got != want {
				t.Fatalf("SecureCookies() = %t, want %t", got, want)
			}
		})
	}
}

func TestLoadConfigAppEnvironment(t *testing.T) {
	t.Setenv("ADMIN_TENANT_SLUG", "home")
	t.Setenv("ADMIN_TENANT_NAME", "Home Cafe")
	t.Setenv("ADMIN_PASSCODE", "local-test-passcode")
	for _, environment := range []string{"", "development", "production"} {
		t.Setenv("APP_ENV", environment)
		config, err := LoadConfig()
		if err != nil {
			t.Fatal(err)
		}
		want := environment
		if want == "" {
			want = "production"
		}
		if config.AppEnv != want {
			t.Fatalf("AppEnv = %q, want %q", config.AppEnv, want)
		}
	}
}
