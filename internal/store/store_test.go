package store

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/mataicurzon/cafe-contigo/internal/database"
)

type testDB struct {
	row pgx.Row
}

func (d *testDB) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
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
