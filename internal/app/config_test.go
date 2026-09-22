package app

import "testing"

func TestLoadConfig(t *testing.T) {
	tests := []struct {
		name            string
		httpAddr        string
		databaseURL     string
		wantHTTPAddr    string
		wantDatabaseURL string
	}{
		{
			name:            "defaults",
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

			config := LoadConfig()
			if config.HTTPAddr != test.wantHTTPAddr {
				t.Fatalf("HTTPAddr = %q, want %q", config.HTTPAddr, test.wantHTTPAddr)
			}
			if config.DatabaseURL != test.wantDatabaseURL {
				t.Fatalf("DatabaseURL = %q, want %q", config.DatabaseURL, test.wantDatabaseURL)
			}
		})
	}
}
