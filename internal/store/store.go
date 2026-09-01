package store

import "context"

// Store will own database-backed repositories once pgx/sqlc are wired in.
type Store struct{}

func New() *Store { return &Store{} }

func (s *Store) Ping(ctx context.Context) error {
	return nil
}
