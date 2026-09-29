package store

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
)

var (
	ErrAdjustmentAmount       = errors.New("adjustment amount must be non-zero")
	ErrAdjustmentSessionState = errors.New("session does not allow adjustments")
	ErrBalanceOverflow        = errors.New("participant balance would overflow")
)

type LedgerAdjustmentInput struct {
	TenantID      string
	SessionID     string
	ParticipantID string
	Amount        int32
	Note          string
}

type LedgerAdjustment struct {
	ID        string
	Amount    int32
	Reason    domain.LedgerReason
	Note      string
	CreatedAt time.Time
	Balance   int64
}

type LedgerHistoryEntry struct {
	ID        string
	Amount    int32
	Reason    domain.LedgerReason
	Note      string
	CreatedAt time.Time
}

func (s *Store) ListParticipantLedgerEntries(ctx context.Context, tenantID, sessionID, participantID string) ([]LedgerHistoryEntry, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return nil, err
	}
	participant, err := sessionUUID(participantID)
	if err != nil {
		return nil, err
	}
	rows, err := s.Queries.ListParticipantLedgerEntries(ctx, database.ListParticipantLedgerEntriesParams{
		TenantID: tenant, SessionID: session, ParticipantID: participant,
	})
	if err != nil {
		return nil, err
	}
	entries := make([]LedgerHistoryEntry, 0, len(rows))
	for _, row := range rows {
		entries = append(entries, LedgerHistoryEntry{
			ID: row.ID.String(), Amount: row.Amount, Reason: domain.LedgerReason(row.Reason),
			Note: row.AdminNote, CreatedAt: row.CreatedAt.Time.UTC(),
		})
	}
	return entries, nil
}

// AdjustParticipantCurrency shares the participant row lock used by order
// spending and challenge rewards. The balance check, ledger insert, and
// returned balance all happen before the same transaction commits.
func (s *Store) AdjustParticipantCurrency(ctx context.Context, in LedgerAdjustmentInput) (LedgerAdjustment, error) {
	if in.Amount == 0 {
		return LedgerAdjustment{}, ErrAdjustmentAmount
	}
	tenant, session, err := sessionIDs(in.TenantID, in.SessionID)
	if err != nil {
		return LedgerAdjustment{}, err
	}
	participant, err := sessionUUID(in.ParticipantID)
	if err != nil {
		return LedgerAdjustment{}, err
	}
	if s.Beginner == nil {
		return LedgerAdjustment{}, errors.New("ledger adjustment transaction pool is not configured")
	}
	tx, err := s.Beginner.Begin(ctx)
	if err != nil {
		return LedgerAdjustment{}, err
	}
	defer tx.Rollback(ctx)
	queries := s.Queries.WithTx(tx)
	var state string
	err = tx.QueryRow(ctx, `SELECT state FROM sessions WHERE tenant_id = $1 AND id = $2 FOR UPDATE`, tenant, session).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) {
		return LedgerAdjustment{}, ErrNotFound
	}
	if err != nil {
		return LedgerAdjustment{}, err
	}
	if state != string(domain.SessionStateOpen) && state != string(domain.SessionStateClosed) {
		return LedgerAdjustment{}, fmt.Errorf("%w: session is not open or closed", ErrAdjustmentSessionState)
	}
	var locked int
	err = tx.QueryRow(ctx, `SELECT 1 FROM participants
		WHERE tenant_id = $1 AND session_id = $2 AND id = $3 FOR UPDATE`,
		tenant, session, participant).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return LedgerAdjustment{}, ErrNotFound
	}
	if err != nil {
		return LedgerAdjustment{}, err
	}
	balance, err := queries.GetParticipantBalance(ctx, database.GetParticipantBalanceParams{
		TenantID: tenant, SessionID: session, ParticipantID: participant,
	})
	if err != nil {
		return LedgerAdjustment{}, err
	}
	amount := int64(in.Amount)
	if amount > 0 && balance > math.MaxInt64-amount || amount < 0 && balance < math.MinInt64-amount {
		return LedgerAdjustment{}, ErrBalanceOverflow
	}
	if balance+amount < 0 {
		return LedgerAdjustment{}, ErrInsufficientBalance
	}
	row, err := queries.InsertAdminLedgerAdjustment(ctx, database.InsertAdminLedgerAdjustmentParams{
		TenantID: tenant, SessionID: session, ParticipantID: participant,
		Amount: in.Amount, AdminNote: in.Note,
	})
	if err != nil {
		return LedgerAdjustment{}, err
	}
	result := LedgerAdjustment{
		ID: row.ID.String(), Amount: row.Amount, Reason: domain.LedgerReason(row.Reason),
		Note: row.AdminNote, CreatedAt: row.CreatedAt.Time.UTC(),
	}
	result.Balance, err = queries.GetParticipantBalance(ctx, database.GetParticipantBalanceParams{
		TenantID: tenant, SessionID: session, ParticipantID: participant,
	})
	if err != nil {
		return LedgerAdjustment{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return LedgerAdjustment{}, err
	}
	return result, nil
}
