package store

import (
	"context"

	"github.com/mataicurzon/cafe-contigo/internal/database"
)

// Store owns the generated database queries used by repositories.
type Store struct {
	Queries *database.Queries
}

type BootstrapTenantInput struct {
	Slug              string
	Name              string
	AdminPasscodeHash string
}

func (s *Store) BootstrapTenant(ctx context.Context, in BootstrapTenantInput) error {
	return s.Queries.BootstrapTenant(ctx, database.BootstrapTenantParams{
		Slug:              in.Slug,
		Name:              in.Name,
		AdminPasscodeHash: in.AdminPasscodeHash,
	})
}

func (s *Store) Ping(ctx context.Context) error {
	_, err := s.Queries.Ping(ctx)
	return err
}
