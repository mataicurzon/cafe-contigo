package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/mataicurzon/cafe-contigo/internal/database"
)

type testDB struct {
	row      pgx.Row
	execErr  error
	execSQL  string
	execArgs []any
}

func (d *testDB) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	d.execSQL = sql
	d.execArgs = args
	return pgconn.NewCommandTag("INSERT 0 1"), d.execErr
}

func (d *testDB) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, nil
}

func (d *testDB) QueryRow(context.Context, string, ...any) pgx.Row {
	return d.row
}

type testRow struct {
	value int32
	err   error
}

func (r testRow) Scan(destinations ...any) error {
	if r.err != nil {
		return r.err
	}

	value, ok := destinations[0].(*int32)
	if !ok {
		return errors.New("destination is not an int32 pointer")
	}
	*value = r.value
	return nil
}

func TestStorePing(t *testing.T) {
	errQuery := errors.New("query failed")
	tests := []struct {
		name    string
		row     pgx.Row
		wantErr error
	}{
		{
			name: "database responds",
			row:  testRow{value: 1},
		},
		{
			name:    "database query fails",
			row:     testRow{err: errQuery},
			wantErr: errQuery,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			databaseConnection := testDB{row: test.row}
			queries := database.New(&databaseConnection)
			store := Store{Queries: queries}

			err := store.Ping(context.Background())
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("Ping() error = %v, want %v", err, test.wantErr)
			}
		})
	}
}

func TestStoreBootstrapTenant(t *testing.T) {
	databaseConnection := &testDB{}
	queries := database.New(databaseConnection)
	store := Store{Queries: queries}

	err := store.BootstrapTenant(context.Background(), BootstrapTenantInput{
		Slug:              "home",
		Name:              "Home Cafe",
		AdminPasscodeHash: "$2a$10$hash",
	})
	if err != nil {
		t.Fatalf("BootstrapTenant() error = %v", err)
	}
	if !strings.Contains(databaseConnection.execSQL, "ON CONFLICT (slug) DO NOTHING") {
		t.Fatalf("BootstrapTenant() SQL = %q, want conflict-safe insert", databaseConnection.execSQL)
	}
	wantArgs := []any{"home", "Home Cafe", "$2a$10$hash"}
	if len(databaseConnection.execArgs) != len(wantArgs) {
		t.Fatalf("BootstrapTenant() argument count = %d, want %d", len(databaseConnection.execArgs), len(wantArgs))
	}
	for index, want := range wantArgs {
		if got := databaseConnection.execArgs[index]; got != want {
			t.Fatalf("BootstrapTenant() argument %d = %v, want %v", index, got, want)
		}
	}
}

func TestStoreBootstrapTenantReturnsDatabaseError(t *testing.T) {
	wantErr := errors.New("bootstrap failed")
	databaseConnection := &testDB{execErr: wantErr}
	queries := database.New(databaseConnection)
	store := Store{Queries: queries}

	err := store.BootstrapTenant(context.Background(), BootstrapTenantInput{
		Slug:              "home",
		Name:              "Home Cafe",
		AdminPasscodeHash: "$2a$10$hash",
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("BootstrapTenant() error = %v, want %v", err, wantErr)
	}
}
