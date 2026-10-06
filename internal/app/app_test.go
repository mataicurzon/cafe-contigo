package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/mataicurzon/cafe-contigo/internal/assetstorage"
	"github.com/mataicurzon/cafe-contigo/internal/auth"
)

var errTestPool = errors.New("test pool error")

type testPool struct {
	pingErr   error
	execErr   error
	closed    bool
	execSQL   string
	execArgs  []any
	tenant    *testTenant
	execCount int
}

type testTenant struct {
	slug              string
	name              string
	adminPasscodeHash string
}

func (p *testPool) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	p.execSQL = sql
	p.execArgs = args
	p.execCount++
	if p.execErr != nil {
		return pgconn.CommandTag{}, p.execErr
	}
	if p.tenant == nil && strings.Contains(sql, "INSERT INTO tenants") {
		p.tenant = &testTenant{
			slug:              args[0].(string),
			name:              args[1].(string),
			adminPasscodeHash: args[2].(string),
		}
	}

	return pgconn.NewCommandTag("INSERT 0 1"), nil
}

func (p *testPool) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, nil
}

func (p *testPool) QueryRow(context.Context, string, ...any) pgx.Row {
	return nil
}

func (p *testPool) Begin(context.Context) (pgx.Tx, error) {
	return nil, errTestPool
}

func (p *testPool) Ping(context.Context) error {
	return p.pingErr
}

func (p *testPool) Close() {
	p.closed = true
}

func TestAppOpen(t *testing.T) {
	tests := []struct {
		name       string
		openErr    error
		pingErr    error
		execErr    error
		wantErr    error
		wantClosed bool
		wantStore  bool
	}{
		{
			name:    "pool open fails",
			openErr: errTestPool,
			wantErr: errTestPool,
		},
		{
			name:       "pool ping fails",
			pingErr:    errTestPool,
			wantErr:    errTestPool,
			wantClosed: true,
		},
		{
			name:       "tenant bootstrap fails",
			execErr:    errTestPool,
			wantErr:    errTestPool,
			wantClosed: true,
		},
		{
			name:       "pool opens",
			wantClosed: true,
			wantStore:  true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			pool := &testPool{pingErr: test.pingErr, execErr: test.execErr}
			app := App{
				Config: validTestConfig(t),
			}
			opener := func(_ context.Context, databaseURL string) (databasePool, error) {
				if databaseURL != app.Config.DatabaseURL {
					t.Fatalf("databaseURL = %q, want %q", databaseURL, app.Config.DatabaseURL)
				}
				return pool, test.openErr
			}

			err := app.open(context.Background(), opener)
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("open() error = %v, want %v", err, test.wantErr)
			}
			if (app.Store != nil) != test.wantStore {
				t.Fatalf("Store initialized = %t, want %t", app.Store != nil, test.wantStore)
			}
			if test.wantStore {
				if app.AssetStorage == nil {
					t.Fatal("asset storage was not initialized")
				}
				if app.Sessions == nil {
					t.Fatal("session service was not initialized")
				}
				if app.AdminAuth == nil {
					t.Fatal("admin authentication service was not initialized")
				}
				if !strings.Contains(pool.execSQL, "ON CONFLICT (slug) DO NOTHING") {
					t.Fatalf("bootstrap query = %q, want idempotent conflict handling", pool.execSQL)
				}
				if len(pool.execArgs) != 3 {
					t.Fatalf("bootstrap argument count = %d, want 3", len(pool.execArgs))
				}
				if got := pool.execArgs[0]; got != app.Config.AdminTenantSlug {
					t.Fatalf("bootstrap slug = %v, want %q", got, app.Config.AdminTenantSlug)
				}
				if got := pool.execArgs[1]; got != app.Config.AdminTenantName {
					t.Fatalf("bootstrap name = %v, want %q", got, app.Config.AdminTenantName)
				}
				hash, ok := pool.execArgs[2].(string)
				if !ok {
					t.Fatalf("bootstrap passcode hash has type %T, want string", pool.execArgs[2])
				}
				if hash == app.Config.AdminPasscode {
					t.Fatal("bootstrap stored the plaintext admin passcode")
				}
				if err := auth.ComparePasscode(hash, app.Config.AdminPasscode); err != nil {
					t.Fatalf("stored hash does not match configured passcode: %v", err)
				}
			}

			app.Close()
			if pool.closed != test.wantClosed {
				t.Fatalf("pool closed = %t, want %t", pool.closed, test.wantClosed)
			}
		})
	}
}

func TestAppOpenRejectsUnavailableAssetStorage(t *testing.T) {
	for _, test := range []struct {
		name, backend, path, want string
	}{
		{"s3 not configured", "s3", "", "ASSET_S3_BUCKET"},
		{"path is a file", "local", "file", "asset storage"},
	} {
		t.Run(test.name, func(t *testing.T) {
			config := validTestConfig(t)
			config.AssetBackend = test.backend
			if test.path == "file" {
				path := t.TempDir() + "/file"
				if err := os.WriteFile(path, []byte("not a directory"), 0600); err != nil {
					t.Fatal(err)
				}
				config.AssetLocalDir = path
			}
			pool := &testPool{}
			application := App{Config: config}
			err := application.open(context.Background(), func(context.Context, string) (databasePool, error) { return pool, nil })
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("Open error = %v, want %q", err, test.want)
			}
			if test.path == "file" && strings.Contains(err.Error(), config.AssetLocalDir) {
				t.Fatalf("storage error exposed local path: %v", err)
			}
			if test.backend == "local" && !pool.closed {
				t.Fatal("failed startup left database pool open")
			}
		})
	}
}

func TestAppOpenS3(t *testing.T) {
	t.Setenv("AWS_ACCESS_KEY_ID", "test-access")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test-secret")
	t.Setenv("AWS_SESSION_TOKEN", "")
	for _, status := range []int{200, 403} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "HEAD" || r.URL.Path != "/test-bucket" {
					t.Errorf("unexpected startup request: %s %s", r.Method, r.URL.Path)
				}
				w.WriteHeader(status)
			}))
			defer server.Close()
			cfg := validTestConfig(t)
			cfg.AssetBackend = "s3"
			cfg.AssetS3 = assetstorage.S3Config{Bucket: "test-bucket", Region: "test-region", Endpoint: server.URL, UsePathStyle: true}
			pool := &testPool{}
			application := App{Config: cfg}
			err := application.open(context.Background(), func(context.Context, string) (databasePool, error) { return pool, nil })
			if status == 200 {
				if err != nil {
					t.Fatal(err)
				}
				if _, ok := application.AssetStorage.(*assetstorage.S3); !ok {
					t.Fatalf("storage = %T", application.AssetStorage)
				}
				if application.Assets == nil || application.Menu == nil || application.Challenges == nil || application.PhotoDownloads == nil {
					t.Fatal("photo dependencies not wired")
				}
				application.Close()
			} else if err == nil || !strings.Contains(err.Error(), "S3 bucket access") || strings.Contains(err.Error(), server.URL) {
				t.Fatalf("bucket access error = %v", err)
			}
			if !pool.closed {
				t.Fatal("database pool left open")
			}
		})
	}
}

func TestOpenPool(t *testing.T) {
	tests := []struct {
		name        string
		databaseURL string
		wantErr     bool
	}{
		{
			name:        "invalid database URL",
			databaseURL: "postgres://%",
			wantErr:     true,
		},
		{
			name:        "valid database URL",
			databaseURL: "postgres://database.example/application",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			pool, err := openPool(context.Background(), test.databaseURL)
			if (err != nil) != test.wantErr {
				t.Fatalf("openPool() error = %v, want error %t", err, test.wantErr)
			}
			if pool != nil {
				pool.Close()
			}
		})
	}
}

func TestAppOpenRejectsInvalidDatabaseURL(t *testing.T) {
	app := App{
		Config: validTestConfig(t),
	}
	app.Config.DatabaseURL = "postgres://%"

	err := app.Open(context.Background())
	if err == nil {
		t.Fatal("Open() error = nil, want an invalid URL error")
	}
}

func TestAppOpenRejectsInvalidConfigurationBeforeOpeningPool(t *testing.T) {
	app := App{Config: Config{DatabaseURL: "postgres://database.example/application"}}
	opened := false

	err := app.open(context.Background(), func(context.Context, string) (databasePool, error) {
		opened = true
		return &testPool{}, nil
	})
	if err == nil {
		t.Fatal("open() error = nil")
	}
	if opened {
		t.Fatal("open() opened the database for invalid configuration")
	}
}

func TestAppOpenDoesNotReplaceExistingTenant(t *testing.T) {
	pool := &testPool{}
	opener := func(context.Context, string) (databasePool, error) {
		return pool, nil
	}

	first := App{Config: validTestConfig(t)}
	if err := first.open(context.Background(), opener); err != nil {
		t.Fatalf("first open() error = %v", err)
	}
	first.Close()
	firstHash := pool.tenant.adminPasscodeHash

	secondConfig := validTestConfig(t)
	secondConfig.AdminTenantName = "Changed Name"
	secondConfig.AdminPasscode = "changed-passcode"
	second := App{Config: secondConfig}
	if err := second.open(context.Background(), opener); err != nil {
		t.Fatalf("second open() error = %v", err)
	}
	second.Close()

	if pool.execCount != 2 {
		t.Fatalf("bootstrap query count = %d, want 2", pool.execCount)
	}
	if pool.tenant.name != "Home Cafe" {
		t.Fatalf("persisted tenant name = %q, want original name", pool.tenant.name)
	}
	if pool.tenant.adminPasscodeHash != firstHash {
		t.Fatal("repeat bootstrap replaced the stored passcode hash")
	}
	if err := auth.ComparePasscode(pool.tenant.adminPasscodeHash, first.Config.AdminPasscode); err != nil {
		t.Fatalf("persisted hash no longer matches original passcode: %v", err)
	}
	if err := auth.ComparePasscode(pool.tenant.adminPasscodeHash, second.Config.AdminPasscode); err == nil {
		t.Fatal("persisted hash unexpectedly matches replacement passcode")
	}
}

func validTestConfig(t *testing.T) Config {
	t.Helper()
	return Config{
		HTTPAddr:        ":3000",
		DatabaseURL:     "postgres://database.example/application",
		AdminTenantSlug: "home",
		AdminTenantName: "Home Cafe",
		AdminPasscode:   "coffee-with-friends",
		AssetBackend:    "local",
		AssetLocalDir:   t.TempDir(),
		MaxUploadBytes:  DefaultMaxUploadBytes,
	}
}
