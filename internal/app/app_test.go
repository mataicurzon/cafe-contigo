package app

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var errTestPool = errors.New("test pool error")

type testPool struct {
	pingErr error
	closed  bool
}

func (p *testPool) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}

func (p *testPool) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, nil
}

func (p *testPool) QueryRow(context.Context, string, ...any) pgx.Row {
	return nil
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
			name:       "pool opens",
			wantClosed: true,
			wantStore:  true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			pool := &testPool{pingErr: test.pingErr}
			app := App{
				Config: Config{DatabaseURL: "postgres://database.example/application"},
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

			app.Close()
			if pool.closed != test.wantClosed {
				t.Fatalf("pool closed = %t, want %t", pool.closed, test.wantClosed)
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
		Config: Config{DatabaseURL: "postgres://%"},
	}

	err := app.Open(context.Background())
	if err == nil {
		t.Fatal("Open() error = nil, want an invalid URL error")
	}
}
