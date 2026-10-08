package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mataicurzon/cafe-contigo/internal/database"
)

type BalanceLeader struct {
	ParticipantID string
	DisplayName   string
	Balance       int64
}

type ChallengeCompletionLeader struct {
	ParticipantID string
	DisplayName   string
	Count         int64
}

type ArrivalLeader struct {
	ParticipantID string
	DisplayName   string
	JoinedAt      time.Time
}

type SessionPeopleMetrics struct {
	TotalCreditsSpent     int64
	Richest               *BalanceLeader
	Poorest               *BalanceLeader
	TopChallengeCompleter *ChallengeCompletionLeader
	Earliest              *ArrivalLeader
	Latest                *ArrivalLeader
}

// GetSessionPeopleMetrics reads the participant-side aggregates for a single
// tenant and session. Session existence and caller authorization are checked by
// the service layer; a session without qualifying rows has nil winners.
func (s *Store) GetSessionPeopleMetrics(ctx context.Context, tenantID, sessionID string) (SessionPeopleMetrics, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return SessionPeopleMetrics{}, err
	}
	var metrics SessionPeopleMetrics
	metrics.TotalCreditsSpent, err = s.Queries.GetTotalCreditsSpentMetric(ctx, database.GetTotalCreditsSpentMetricParams{
		TenantID: tenant, SessionID: session,
	})
	if err != nil {
		return SessionPeopleMetrics{}, err
	}

	richest, err := s.Queries.GetRichestParticipantMetric(ctx, database.GetRichestParticipantMetricParams{
		TenantID: tenant, SessionID: session,
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return SessionPeopleMetrics{}, err
	}
	if err == nil {
		metrics.Richest = &BalanceLeader{
			ParticipantID: richest.ID.String(), DisplayName: richest.DisplayName, Balance: richest.Balance,
		}
	}

	poorest, err := s.Queries.GetPoorestParticipantMetric(ctx, database.GetPoorestParticipantMetricParams{
		TenantID: tenant, SessionID: session,
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return SessionPeopleMetrics{}, err
	}
	if err == nil {
		metrics.Poorest = &BalanceLeader{
			ParticipantID: poorest.ID.String(), DisplayName: poorest.DisplayName, Balance: poorest.Balance,
		}
	}

	top, err := s.Queries.GetTopChallengeCompleterMetric(ctx, database.GetTopChallengeCompleterMetricParams{
		TenantID: tenant, SessionID: session,
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return SessionPeopleMetrics{}, err
	}
	if err == nil {
		metrics.TopChallengeCompleter = &ChallengeCompletionLeader{
			ParticipantID: top.ID.String(), DisplayName: top.DisplayName, Count: top.CompletionCount,
		}
	}

	earliest, err := s.Queries.GetEarliestParticipantMetric(ctx, database.GetEarliestParticipantMetricParams{
		TenantID: tenant, SessionID: session,
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return SessionPeopleMetrics{}, err
	}
	if err == nil {
		metrics.Earliest = &ArrivalLeader{
			ParticipantID: earliest.ID.String(), DisplayName: earliest.DisplayName, JoinedAt: earliest.JoinedAt.Time.UTC(),
		}
	}

	latest, err := s.Queries.GetLatestParticipantMetric(ctx, database.GetLatestParticipantMetricParams{
		TenantID: tenant, SessionID: session,
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return SessionPeopleMetrics{}, err
	}
	if err == nil {
		metrics.Latest = &ArrivalLeader{
			ParticipantID: latest.ID.String(), DisplayName: latest.DisplayName, JoinedAt: latest.JoinedAt.Time.UTC(),
		}
	}

	return metrics, nil
}
