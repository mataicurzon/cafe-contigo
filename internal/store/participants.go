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
	ErrParticipantNameConflict  = errors.New("participant name is already in use in this session")
	ErrParticipantStateConflict = errors.New("participant is already in the requested state")
)

type ParticipantSession struct {
	ID       string
	TenantID string
	Name     string
	State    domain.SessionState
}

func (s *Store) GetParticipantJoinSession(ctx context.Context, publicSlug string) (ParticipantSession, error) {
	row, err := s.Queries.GetParticipantJoinSession(ctx, publicSlug)
	if errors.Is(err, pgx.ErrNoRows) {
		return ParticipantSession{}, ErrNotFound
	}
	if err != nil {
		return ParticipantSession{}, err
	}
	return ParticipantSession{
		ID: row.ID.String(), TenantID: row.TenantID.String(), Name: row.Name,
		State: domain.SessionState(row.State),
	}, nil
}

func (s *Store) GetParticipantSessionByID(ctx context.Context, sessionID string) (ParticipantSession, error) {
	id, err := sessionUUID(sessionID)
	if err != nil {
		return ParticipantSession{}, err
	}
	row, err := s.Queries.GetParticipantSessionByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ParticipantSession{}, ErrNotFound
	}
	if err != nil {
		return ParticipantSession{}, err
	}
	return ParticipantSession{
		ID: row.ID.String(), TenantID: row.TenantID.String(), Name: row.Name,
		State: domain.SessionState(row.State),
	}, nil
}

// Participant omits the persisted token hash so callers cannot expose it by
// serializing a database row.
type Participant struct {
	ID                    string
	TenantID              string
	SessionID             string
	DisplayName           string
	NormalizedDisplayName string
	IsActive              bool
	JoinedAt              time.Time
	LastSeenAt            time.Time
}

type CreateParticipantInput struct {
	DisplayName           string
	NormalizedDisplayName string
	TokenHash             string
}

func (s *Store) CreateParticipant(ctx context.Context, tenantID, sessionID string, in CreateParticipantInput) (Participant, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return Participant{}, err
	}
	row, err := s.Queries.CreateParticipant(ctx, database.CreateParticipantParams{
		TenantID: tenant, SessionID: session,
		DisplayName: in.DisplayName, NormalizedDisplayName: in.NormalizedDisplayName,
		BrowserTokenHash: participantTokenHash(in.TokenHash),
	})
	return participantFromRow(row), participantStoreError(err)
}

func (s *Store) GetParticipantByName(ctx context.Context, tenantID, sessionID, normalizedName string) (Participant, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return Participant{}, err
	}
	row, err := s.Queries.GetParticipantByName(ctx, database.GetParticipantByNameParams{
		TenantID: tenant, SessionID: session, NormalizedDisplayName: normalizedName,
	})
	return participantFromRow(row), participantStoreError(err)
}

func (s *Store) GetParticipantByTokenHash(ctx context.Context, tenantID, sessionID, tokenHash string) (Participant, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return Participant{}, err
	}
	if tokenHash == "" {
		return Participant{}, ErrNotFound
	}
	row, err := s.Queries.GetParticipantByTokenHash(ctx, database.GetParticipantByTokenHashParams{
		TenantID: tenant, SessionID: session, BrowserTokenHash: participantTokenHash(tokenHash),
	})
	return participantFromRow(row), participantStoreError(err)
}

func (s *Store) GetParticipantByID(ctx context.Context, tenantID, sessionID, participantID string) (Participant, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return Participant{}, err
	}
	id, err := sessionUUID(participantID)
	if err != nil {
		return Participant{}, err
	}
	row, err := s.Queries.GetParticipantByID(ctx, database.GetParticipantByIDParams{
		TenantID: tenant, SessionID: session, ID: id,
	})
	return participantFromRow(row), participantStoreError(err)
}

func (s *Store) RenameParticipant(ctx context.Context, tenantID, sessionID, participantID, displayName, normalizedName string) (Participant, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return Participant{}, err
	}
	id, err := sessionUUID(participantID)
	if err != nil {
		return Participant{}, err
	}
	row, err := s.Queries.RenameParticipant(ctx, database.RenameParticipantParams{
		TenantID: tenant, SessionID: session, ID: id,
		DisplayName: displayName, NormalizedDisplayName: normalizedName,
	})
	return participantFromRow(row), participantStoreError(err)
}

func (s *Store) SetParticipantActive(ctx context.Context, tenantID, sessionID, participantID string, active bool) (Participant, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return Participant{}, err
	}
	id, err := sessionUUID(participantID)
	if err != nil {
		return Participant{}, err
	}
	row, err := s.Queries.SetParticipantActive(ctx, database.SetParticipantActiveParams{
		TenantID: tenant, SessionID: session, ID: id, IsActive: active,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		if _, lookupErr := s.GetParticipantByID(ctx, tenantID, sessionID, participantID); lookupErr == nil {
			return Participant{}, ErrParticipantStateConflict
		} else if !errors.Is(lookupErr, ErrNotFound) {
			return Participant{}, lookupErr
		}
	}
	return participantFromRow(row), participantStoreError(err)
}

func (s *Store) RotateParticipantToken(ctx context.Context, tenantID, sessionID, participantID, normalizedName, tokenHash string) (Participant, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return Participant{}, err
	}
	id, err := sessionUUID(participantID)
	if err != nil {
		return Participant{}, err
	}
	row, err := s.Queries.RotateParticipantToken(ctx, database.RotateParticipantTokenParams{
		TenantID: tenant, SessionID: session, ID: id, BrowserTokenHash: participantTokenHash(tokenHash),
		NormalizedDisplayName: normalizedName,
	})
	return participantFromRow(row), participantStoreError(err)
}

func (s *Store) GetParticipantBalance(ctx context.Context, tenantID, sessionID, participantID string) (int64, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return 0, err
	}
	id, err := sessionUUID(participantID)
	if err != nil {
		return 0, err
	}
	return s.Queries.GetParticipantBalance(ctx, database.GetParticipantBalanceParams{
		TenantID: tenant, SessionID: session, ParticipantID: id,
	})
}

func (s *Store) ListAdminParticipants(ctx context.Context, tenantID, sessionID string) ([]domain.ParticipantSummary, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return nil, err
	}
	rows, err := s.Queries.ListAdminParticipants(ctx, database.ListAdminParticipantsParams{
		TenantID: tenant, SessionID: session,
	})
	if err != nil {
		return nil, err
	}
	result := make([]domain.ParticipantSummary, 0, len(rows))
	for _, row := range rows {
		result = append(result, domain.ParticipantSummary{
			ID: row.ID.String(), DisplayName: row.DisplayName,
			IsActive: row.IsActive,
			Balance:  row.Balance, ChallengeCompletionCount: row.ChallengeCompletionCount,
			OrderCount: row.OrderCount, JoinedAt: row.JoinedAt.Time.UTC(),
			LastSeenAt: row.LastSeenAt.Time.UTC(),
		})
	}
	return result, nil
}

func participantTokenHash(hash string) pgtype.Text {
	return pgtype.Text{String: hash, Valid: hash != ""}
}

func participantStoreError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" &&
		pgErr.ConstraintName == "participants_session_id_normalized_display_name_key" {
		return ErrParticipantNameConflict
	}
	return err
}

func participantFromRow(row database.Participant) Participant {
	return Participant{
		ID: row.ID.String(), TenantID: row.TenantID.String(), SessionID: row.SessionID.String(),
		DisplayName: row.DisplayName, NormalizedDisplayName: row.NormalizedDisplayName,
		IsActive: row.IsActive,
		JoinedAt: row.JoinedAt.Time.UTC(), LastSeenAt: row.LastSeenAt.Time.UTC(),
	}
}
