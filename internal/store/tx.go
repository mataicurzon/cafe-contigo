package store

import "context"

// InTx is the future transaction boundary helper for service methods that need
// atomic domain operations, such as challenge completion and order placement.
func (s *Store) InTx(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}
