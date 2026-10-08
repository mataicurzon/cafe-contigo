package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/mataicurzon/cafe-contigo/internal/database"
)

const maxOrderSummaryCharacters = 160

type DrinkLeader struct {
	ParticipantID string
	DisplayName   string
	DrinkCount    int64
}

type ComplicatedOrderLeader struct {
	OrderID                string
	ParticipantID          string
	ParticipantDisplayName string
	Score                  int64
	Summary                string
}

type SessionOrderMetrics struct {
	AverageDrinkMakeSeconds *float64
	DrinksMade              int64
	BiggestDrinker          *DrinkLeader
	MostComplicatedOrder    *ComplicatedOrderLeader
}

// GetSessionOrderMetrics reads completed drink quantities and the most
// complicated ready order. Session existence and authorization are checked by
// the service layer; a session with no ready items has zero and nil winners.
func (s *Store) GetSessionOrderMetrics(ctx context.Context, tenantID, sessionID string) (SessionOrderMetrics, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return SessionOrderMetrics{}, err
	}
	var metrics SessionOrderMetrics
	timing, err := s.Queries.GetReadyDrinkTimingMetric(ctx, database.GetReadyDrinkTimingMetricParams{
		TenantID: tenant, SessionID: session,
	})
	if err != nil {
		return SessionOrderMetrics{}, err
	}
	if timing.TimedDrinkCount > 0 {
		average := timing.TotalDrinkSeconds / float64(timing.TimedDrinkCount)
		metrics.AverageDrinkMakeSeconds = &average
	}

	metrics.DrinksMade, err = s.Queries.CountReadyDrinkUnits(ctx, database.CountReadyDrinkUnitsParams{
		TenantID: tenant, SessionID: session,
	})
	if err != nil {
		return SessionOrderMetrics{}, err
	}

	biggest, err := s.Queries.GetBiggestDrinkerMetric(ctx, database.GetBiggestDrinkerMetricParams{
		TenantID: tenant, SessionID: session,
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return SessionOrderMetrics{}, err
	}
	if err == nil {
		metrics.BiggestDrinker = &DrinkLeader{
			ParticipantID: biggest.ID.String(), DisplayName: biggest.DisplayName, DrinkCount: biggest.DrinkCount,
		}
	}

	mostComplicated, err := s.Queries.GetMostComplicatedOrderMetric(ctx, database.GetMostComplicatedOrderMetricParams{
		TenantID: tenant, SessionID: session,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return metrics, nil
	}
	if err != nil {
		return SessionOrderMetrics{}, err
	}
	items, err := s.Queries.ListComplicatedOrderSummaryItems(ctx, database.ListComplicatedOrderSummaryItemsParams{
		TenantID: tenant, SessionID: session, OrderID: mostComplicated.ID,
	})
	if err != nil {
		return SessionOrderMetrics{}, err
	}
	if len(items) == 0 {
		return SessionOrderMetrics{}, fmt.Errorf("winning order %s has no summary items", mostComplicated.ID.String())
	}
	metrics.MostComplicatedOrder = &ComplicatedOrderLeader{
		OrderID: mostComplicated.ID.String(), ParticipantID: mostComplicated.ParticipantID.String(),
		ParticipantDisplayName: mostComplicated.ParticipantDisplayName, Score: mostComplicated.Score,
		Summary: buildOrderSummary(items, mostComplicated.ChoiceCount, mostComplicated.HasNote),
	}
	return metrics, nil
}

func buildOrderSummary(items []database.ListComplicatedOrderSummaryItemsRow, choiceCount int64, hasNote bool) string {
	parts := make([]string, 0, len(items))
	for _, item := range items {
		name := strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return ' '
			}
			return r
		}, item.MenuItemName)
		name = strings.Join(strings.Fields(name), " ")
		if name == "" {
			name = "Item"
		}
		parts = append(parts, fmt.Sprintf("%d× %s", item.Quantity, name))
	}
	itemText := strings.Join(parts, ", ")
	suffix := ""
	if choiceCount == 1 {
		suffix = " · 1 choice"
	} else if choiceCount > 1 {
		suffix = fmt.Sprintf(" · %d choices", choiceCount)
	}
	if hasNote {
		suffix += " · special note"
	}
	if len([]rune(itemText+suffix)) <= maxOrderSummaryCharacters {
		return itemText + suffix
	}
	budget := maxOrderSummaryCharacters - len([]rune(suffix)) - 1
	if budget < 0 {
		budget = 0
	}
	itemRunes := []rune(itemText)
	truncated := strings.TrimRight(string(itemRunes[:budget]), " ,·")
	return truncated + "…" + suffix
}
