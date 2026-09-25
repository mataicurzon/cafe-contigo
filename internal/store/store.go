package store

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/mataicurzon/cafe-contigo/internal/database"
)

type TxBeginner interface {
	Begin(context.Context) (pgx.Tx, error)
}

// Store owns the generated database queries used by repositories.
type Store struct {
	Queries  *database.Queries
	Beginner TxBeginner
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
