package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
)

func (s *Store) ListAdminChallenges(ctx context.Context, tenantID, sessionID string) ([]domain.Challenge, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return nil, err
	}
	rows, err := s.Queries.ListAdminChallenges(ctx, database.ListAdminChallengesParams{TenantID: tenant, SessionID: session})
	if err != nil {
		return nil, err
	}
	result := make([]domain.Challenge, 0, len(rows))
	for _, row := range rows {
		result = append(result, challengeFromRow(row))
	}
	return result, nil
}

func (s *Store) ListParticipantChallenges(ctx context.Context, tenantID, sessionID, participantID string) ([]domain.ParticipantChallenge, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return nil, err
	}
	participant, err := sessionUUID(participantID)
	if err != nil {
		return nil, err
	}
	rows, err := s.Queries.ListParticipantChallenges(ctx, database.ListParticipantChallengesParams{
		TenantID: tenant, SessionID: session, ParticipantID: participant,
	})
	if err != nil {
		return nil, err
	}
	result := make([]domain.ParticipantChallenge, 0, len(rows))
	for _, row := range rows {
		result = append(result, domain.ParticipantChallenge{
			ID: row.ID.String(), Title: row.Title, Description: row.Description,
			RewardAmount: row.RewardAmount, EvidenceType: domain.EvidenceType(row.EvidenceType),
			RepeatPolicy: domain.RepeatPolicy(row.RepeatPolicy), Completed: row.Completed,
		})
	}
	return result, nil
}

func (s *Store) ListParticipantCompletionHistory(ctx context.Context, tenantID, sessionID, participantID string) ([]domain.ChallengeCompletionHistory, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return nil, err
	}
	participant, err := sessionUUID(participantID)
	if err != nil {
		return nil, err
	}
	rows, err := s.Queries.ListParticipantCompletionHistory(ctx, database.ListParticipantCompletionHistoryParams{
		TenantID: tenant, SessionID: session, ParticipantID: participant,
	})
	if err != nil {
		return nil, err
	}
	result := make([]domain.ChallengeCompletionHistory, 0, len(rows))
	for _, row := range rows {
		var photoAssetID *string
		if row.PhotoAssetID.Valid {
			id := row.PhotoAssetID.String()
			photoAssetID = &id
		}
		result = append(result, domain.ChallengeCompletionHistory{
			ID: row.ID.String(), ChallengeID: row.ChallengeID.String(),
			ChallengeTitle: row.ChallengeTitle, CompletedAt: row.CompletedAt.Time.UTC(),
			EarnedAmount: row.EarnedAmount, PhotoAssetID: photoAssetID,
		})
	}
	return result, nil
}

func (s *Store) CreateChallenge(ctx context.Context, tenantID, sessionID string, challenge domain.Challenge) (domain.Challenge, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return domain.Challenge{}, err
	}
	row, err := s.Queries.CreateChallenge(ctx, database.CreateChallengeParams{
		TenantID: tenant, SessionID: session, Title: challenge.Title,
		Description: challenge.Description, RewardAmount: challenge.RewardAmount,
		EvidenceType: string(challenge.EvidenceType), RepeatPolicy: string(challenge.RepeatPolicy),
		SortOrder: challenge.SortOrder, IsActive: challenge.IsActive,
	})
	return challengeFromRow(row), challengeStoreError(err)
}

func (s *Store) GetChallenge(ctx context.Context, tenantID, sessionID, challengeID string) (domain.Challenge, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return domain.Challenge{}, err
	}
	id, err := sessionUUID(challengeID)
	if err != nil {
		return domain.Challenge{}, err
	}
	row, err := s.Queries.GetChallenge(ctx, database.GetChallengeParams{TenantID: tenant, SessionID: session, ID: id})
	return challengeFromRow(row), challengeStoreError(err)
}

func (s *Store) UpdateChallenge(ctx context.Context, tenantID, sessionID, challengeID string, changes domain.ChallengeChanges) (domain.Challenge, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return domain.Challenge{}, err
	}
	id, err := sessionUUID(challengeID)
	if err != nil {
		return domain.Challenge{}, err
	}
	row, err := s.Queries.UpdateChallenge(ctx, database.UpdateChallengeParams{
		TenantID: tenant, SessionID: session, ID: id,
		Title: challengeText(changes.Title), Description: challengeText(changes.Description),
		RewardAmount: challengeInt(changes.RewardAmount), EvidenceType: challengeEvidence(changes.EvidenceType),
		RepeatPolicy: challengeRepeat(changes.RepeatPolicy), SortOrder: challengeInt(changes.SortOrder),
		IsActive: challengeBool(changes.IsActive),
	})
	return challengeFromRow(row), challengeStoreError(err)
}

// DeleteChallenge removes unused setup data and preserves any completion history.
// A concurrent completion can make the DELETE fail its FK check; deactivation
// is the safe result in that case too.
func (s *Store) DeleteChallenge(ctx context.Context, tenantID, sessionID, challengeID string) (*domain.Challenge, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return nil, err
	}
	id, err := sessionUUID(challengeID)
	if err != nil {
		return nil, err
	}
	deleted, err := s.Queries.DeleteUnusedChallenge(ctx, database.DeleteUnusedChallengeParams{TenantID: tenant, SessionID: session, ID: id})
	if err != nil {
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23503" || pgErr.ConstraintName != "challenge_completions_challenge_owner_fkey" {
			return nil, err
		}
	}
	if deleted > 0 {
		return nil, nil
	}
	row, err := s.Queries.MarkChallengeDeleted(ctx, database.MarkChallengeDeletedParams{TenantID: tenant, SessionID: session, ID: id})
	if err != nil {
		return nil, challengeStoreError(err)
	}
	challenge := challengeFromRow(row)
	return &challenge, nil
}

func challengeStoreError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func challengeFromRow(row database.Challenge) domain.Challenge {
	return domain.Challenge{
		ID: row.ID.String(), Title: row.Title, Description: row.Description,
		RewardAmount: row.RewardAmount, EvidenceType: domain.EvidenceType(row.EvidenceType),
		RepeatPolicy: domain.RepeatPolicy(row.RepeatPolicy), SortOrder: row.SortOrder,
		IsActive: row.IsActive, CreatedAt: row.CreatedAt.Time.UTC(), UpdatedAt: row.UpdatedAt.Time.UTC(),
	}
}

func challengeText(value *string) pgtype.Text {
	if value == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *value, Valid: true}
}

func challengeEvidence(value *domain.EvidenceType) pgtype.Text {
	if value == nil {
		return pgtype.Text{}
	}
	return challengeText((*string)(value))
}

func challengeRepeat(value *domain.RepeatPolicy) pgtype.Text {
	if value == nil {
		return pgtype.Text{}
	}
	return challengeText((*string)(value))
}

func challengeInt(value *int32) pgtype.Int4 {
	if value == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: *value, Valid: true}
}

func challengeBool(value *bool) pgtype.Bool {
	if value == nil {
		return pgtype.Bool{}
	}
	return pgtype.Bool{Bool: *value, Valid: true}
}
