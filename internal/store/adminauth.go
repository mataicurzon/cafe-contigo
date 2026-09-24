package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
)

var ErrNotFound = errors.New("resource not found")

type AdminCredentials struct {
	Tenant       domain.Tenant
	PasscodeHash string
}

type AdminSession struct {
	Tenant    domain.Tenant
	ExpiresAt time.Time
}

func (s *Store) GetAdminCredentials(ctx context.Context, slug string) (AdminCredentials, error) {
	row, err := s.Queries.GetAdminCredentials(ctx, slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return AdminCredentials{}, ErrNotFound
	}
	if err != nil {
		return AdminCredentials{}, err
	}
	return AdminCredentials{
		Tenant:       domain.Tenant{ID: row.ID.String(), Slug: row.Slug, Name: row.Name},
		PasscodeHash: row.AdminPasscodeHash,
	}, nil
}

func (s *Store) CreateAdminSession(ctx context.Context, tenantID, tokenHash string, expiresAt time.Time) error {
	var id pgtype.UUID
	if err := id.Scan(tenantID); err != nil {
		return err
	}
	return s.Queries.CreateAdminSession(ctx, database.CreateAdminSessionParams{
		TenantID: id, TokenHash: tokenHash,
		ExpiresAt: pgtype.Timestamptz{Time: expiresAt, Valid: true},
	})
}

func (s *Store) GetAdminSession(ctx context.Context, tokenHash string) (AdminSession, error) {
	row, err := s.Queries.GetAdminSession(ctx, tokenHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return AdminSession{}, ErrNotFound
	}
	if err != nil {
		return AdminSession{}, err
	}
	return AdminSession{
		Tenant:    domain.Tenant{ID: row.ID.String(), Slug: row.Slug, Name: row.Name},
		ExpiresAt: row.ExpiresAt.Time,
	}, nil
}

func (s *Store) DeleteAdminSession(ctx context.Context, tokenHash string) error {
	return s.Queries.DeleteAdminSession(ctx, tokenHash)
}
