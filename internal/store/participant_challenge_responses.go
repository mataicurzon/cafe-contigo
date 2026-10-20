package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
)

func (s *Store) ListAdminParticipantChallengeResponses(ctx context.Context, tenantID, sessionID, participantID string) ([]domain.ParticipantChallengeResponses, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return nil, err
	}
	participant, err := sessionUUID(participantID)
	if err != nil {
		return nil, err
	}
	rows, err := s.Queries.ListAdminParticipantChallengeResponses(ctx, database.ListAdminParticipantChallengeResponsesParams{
		TenantID: tenant, SessionID: session, ParticipantID: participant,
	})
	if err != nil {
		return nil, err
	}
	result := make([]domain.ParticipantChallengeResponses, 0, len(rows))
	for _, row := range rows {
		item := domain.ParticipantChallengeResponses{
			ChallengeID: row.ChallengeID.String(), ChallengeTitle: row.ChallengeTitle,
			EvidenceType: domain.EvidenceType(row.EvidenceType), CompletionCount: row.CompletionCount,
		}
		if err := json.Unmarshal(row.Responses, &item.Responses); err != nil {
			return nil, fmt.Errorf("decode challenge responses: %w", err)
		}
		result = append(result, item)
	}
	return result, nil
}
