package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
)

var (
	ErrSessionSlugConflict  = errors.New("session public slug is already in use")
	ErrSessionStateConflict = errors.New("session state changed")
	ErrSessionNotOpen       = errors.New("session is not open")
	ErrSessionTimeOrder     = errors.New("session planned end precedes start")
)

func (s *Store) ListSessions(ctx context.Context, tenantID string) ([]domain.Session, error) {
	tenant, err := sessionUUID(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := s.Queries.ListSessions(ctx, tenant)
	if err != nil {
		return nil, err
	}
	sessions := make([]domain.Session, 0, len(rows))
	for _, row := range rows {
		sessions = append(sessions, sessionFromRow(row))
	}
	return sessions, nil
}

func (s *Store) CreateSession(ctx context.Context, tenantID string, in domain.Session) (domain.Session, error) {
	tenant, err := sessionUUID(tenantID)
	if err != nil {
		return domain.Session{}, err
	}
	row, err := s.Queries.CreateSession(ctx, database.CreateSessionParams{
		TenantID: tenant, Name: in.Name, Description: in.Description, PublicSlug: in.PublicSlug,
		StartsAt: sessionTimestamp(in.StartsAt), EndsAt: sessionTimestamp(in.EndsAt),
	})
	return sessionFromRow(row), sessionStoreError(err)
}

func (s *Store) GetSession(ctx context.Context, tenantID, sessionID string) (domain.Session, error) {
	tenant, id, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return domain.Session{}, err
	}
	row, err := s.Queries.GetSession(ctx, database.GetSessionParams{TenantID: tenant, ID: id})
	return sessionFromRow(row), sessionStoreError(err)
}

func (s *Store) GetPublicSession(ctx context.Context, publicSlug string) (domain.PublicSession, error) {
	row, err := s.Queries.GetPublicSession(ctx, publicSlug)
	if err != nil {
		return domain.PublicSession{}, sessionStoreError(err)
	}
	return domain.PublicSession{
		ID:          row.ID.String(),
		PublicSlug:  row.PublicSlug,
		Name:        row.Name,
		Description: row.Description,
		State:       domain.SessionState(row.State),
	}, nil
}

func (s *Store) UpdateSession(ctx context.Context, tenantID, sessionID string, in domain.SessionChanges) (domain.Session, error) {
	tenant, id, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return domain.Session{}, err
	}
	row, err := s.Queries.UpdateSession(ctx, database.UpdateSessionParams{
		TenantID: tenant, ID: id, Name: sessionText(in.Name), Description: sessionText(in.Description), PublicSlug: sessionText(in.PublicSlug),
		SetStartsAt: in.SetStartsAt, StartsAt: sessionTimestamp(in.StartsAt), SetEndsAt: in.SetEndsAt, EndsAt: sessionTimestamp(in.EndsAt),
	})
	return sessionFromRow(row), sessionStoreError(err)
}

func (s *Store) TransitionSession(ctx context.Context, tenantID, sessionID string, from, to domain.SessionState) (domain.Session, error) {
	tenant, id, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return domain.Session{}, err
	}
	row, err := s.Queries.TransitionSession(ctx, database.TransitionSessionParams{
		TenantID: tenant, ID: id, ExpectedState: string(from), NextState: string(to),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// Distinguish an owned resource with a concurrent state change from a missing
		// or foreign resource without ever looking it up outside the tenant scope.
		if _, lookupErr := s.GetSession(ctx, tenantID, sessionID); lookupErr != nil {
			return domain.Session{}, lookupErr
		}
		return domain.Session{}, ErrSessionStateConflict
	}
	return sessionFromRow(row), sessionStoreError(err)
}

func sessionStoreError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		if pgErr.Code == "23505" && pgErr.ConstraintName == "sessions_public_slug_key" {
			return ErrSessionSlugConflict
		}
		if pgErr.Code == "23514" && pgErr.ConstraintName == "sessions_time_order" {
			return ErrSessionTimeOrder
		}
	}
	return err
}

func sessionUUID(value string) (pgtype.UUID, error) {
	var id pgtype.UUID
	err := id.Scan(value)
	return id, err
}

func sessionIDs(tenantID, sessionID string) (pgtype.UUID, pgtype.UUID, error) {
	tenant, err := sessionUUID(tenantID)
	if err != nil {
		return tenant, pgtype.UUID{}, err
	}
	id, err := sessionUUID(sessionID)
	return tenant, id, err
}

func sessionTimestamp(value *time.Time) pgtype.Timestamptz {
	if value == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *value, Valid: true}
}

func sessionText(value *string) pgtype.Text {
	if value == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *value, Valid: true}
}

func nullableTime(value pgtype.Timestamptz) *time.Time {
	if !value.Valid {
		return nil
	}
	result := value.Time.UTC()
	return &result
}

func sessionFromRow(row database.Session) domain.Session {
	return domain.Session{
		ID: row.ID.String(), Name: row.Name, Description: row.Description, PublicSlug: row.PublicSlug, State: domain.SessionState(row.State),
		StartsAt: nullableTime(row.StartsAt), EndsAt: nullableTime(row.EndsAt), OpenedAt: nullableTime(row.OpenedAt), ClosedAt: nullableTime(row.ClosedAt),
		CreatedAt: row.CreatedAt.Time.UTC(), UpdatedAt: row.UpdatedAt.Time.UTC(),
	}
}
