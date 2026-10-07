package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

type MetricRepository interface {
	GetSession(context.Context, string, string) (domain.Session, error)
	GetSessionPeopleMetrics(context.Context, string, string) (store.SessionPeopleMetrics, error)
	GetSessionOrderMetrics(context.Context, string, string) (store.SessionOrderMetrics, error)
}

type MetricService struct{ repository MetricRepository }

func NewMetricService(repository MetricRepository) *MetricService {
	return &MetricService{repository: repository}
}

type BalanceMetric struct {
	DisplayName string `json:"displayName"`
	Balance     int64  `json:"balance"`
}

type ChallengeMetric struct {
	DisplayName string `json:"displayName"`
	Count       int64  `json:"count"`
}

type ArrivalMetric struct {
	DisplayName string    `json:"displayName"`
	JoinedAt    time.Time `json:"joinedAt"`
}

type DrinkMetric struct {
	DisplayName string `json:"displayName"`
	DrinkCount  int64  `json:"drinkCount"`
}

type ComplicatedOrderMetric struct {
	ParticipantDisplayName string `json:"participantDisplayName"`
	Score                  int64  `json:"score"`
	Summary                string `json:"summary"`
}

type SessionMetrics struct {
	TotalCreditsSpent       int64                   `json:"totalCreditsSpent"`
	AverageDrinkMakeSeconds *float64                `json:"averageDrinkMakeSeconds"`
	RichestParticipant      *BalanceMetric          `json:"richestParticipant"`
	PoorestParticipant      *BalanceMetric          `json:"poorestParticipant"`
	TopChallengeCompleter   *ChallengeMetric        `json:"topChallengeCompleter"`
	DrinksMade              int64                   `json:"drinksMade"`
	EarliestParticipant     *ArrivalMetric          `json:"earliestParticipant"`
	LatestParticipant       *ArrivalMetric          `json:"latestParticipant"`
	BiggestDrinker          *DrinkMetric            `json:"biggestDrinker"`
	MostComplicatedOrder    *ComplicatedOrderMetric `json:"mostComplicatedOrder"`
}

// GetMetrics confirms tenant ownership before composing the persisted metric
// aggregates. Authorization of the caller is handled by HTTP middleware.
func (s *MetricService) GetMetrics(ctx context.Context, tenantID, sessionID string) (SessionMetrics, error) {
	if err := validateSessionID(sessionID); err != nil {
		return SessionMetrics{}, err
	}
	if _, err := s.repository.GetSession(ctx, tenantID, sessionID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return SessionMetrics{}, ErrNotFound
		}
		return SessionMetrics{}, fmt.Errorf("get metrics session: %w", err)
	}
	people, err := s.repository.GetSessionPeopleMetrics(ctx, tenantID, sessionID)
	if err != nil {
		return SessionMetrics{}, fmt.Errorf("get participant metrics: %w", err)
	}
	orders, err := s.repository.GetSessionOrderMetrics(ctx, tenantID, sessionID)
	if err != nil {
		return SessionMetrics{}, fmt.Errorf("get order metrics: %w", err)
	}
	result := SessionMetrics{
		DrinksMade:              orders.DrinksMade,
		TotalCreditsSpent:       people.TotalCreditsSpent,
		AverageDrinkMakeSeconds: orders.AverageDrinkMakeSeconds,
	}
	if people.Richest != nil {
		result.RichestParticipant = &BalanceMetric{DisplayName: people.Richest.DisplayName, Balance: people.Richest.Balance}
	}
	if people.Poorest != nil {
		result.PoorestParticipant = &BalanceMetric{DisplayName: people.Poorest.DisplayName, Balance: people.Poorest.Balance}
	}
	if people.TopChallengeCompleter != nil {
		result.TopChallengeCompleter = &ChallengeMetric{DisplayName: people.TopChallengeCompleter.DisplayName, Count: people.TopChallengeCompleter.Count}
	}
	if people.Earliest != nil {
		result.EarliestParticipant = &ArrivalMetric{DisplayName: people.Earliest.DisplayName, JoinedAt: people.Earliest.JoinedAt}
	}
	if people.Latest != nil {
		result.LatestParticipant = &ArrivalMetric{DisplayName: people.Latest.DisplayName, JoinedAt: people.Latest.JoinedAt}
	}
	if orders.BiggestDrinker != nil {
		result.BiggestDrinker = &DrinkMetric{DisplayName: orders.BiggestDrinker.DisplayName, DrinkCount: orders.BiggestDrinker.DrinkCount}
	}
	if orders.MostComplicatedOrder != nil {
		result.MostComplicatedOrder = &ComplicatedOrderMetric{
			ParticipantDisplayName: orders.MostComplicatedOrder.ParticipantDisplayName,
			Score:                  orders.MostComplicatedOrder.Score, Summary: orders.MostComplicatedOrder.Summary,
		}
	}
	return result, nil
}
