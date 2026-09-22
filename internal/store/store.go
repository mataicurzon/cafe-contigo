package store

import (
	"context"

	"github.com/mataicurzon/cafe-contigo/internal/database"
)

// Store owns the generated database queries used by repositories.
type Store struct {
	Queries *database.Queries
}

func (s *Store) Ping(ctx context.Context) error {
	_, err := s.Queries.Ping(ctx)
	return err
}
