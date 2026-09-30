package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
)

var (
	ErrChallengeRule            = errors.New("challenge completion rule violated")
	ErrInvalidChallengeResponse = errors.New("invalid challenge response")
)

type CompleteChallengeInput struct {
	TenantID      string
	SessionID     string
	ChallengeID   string
	ParticipantID string
	Response      json.RawMessage
}

type CompletedChallenge struct {
	ID           string
	CompletedAt  time.Time
	LedgerID     string
	RewardAmount int32
	Balance      int64
	PhotoAssetID string
	Replayed     bool
}

// CompleteChallenge locks the session and challenge before checking repeat
// policy. Completion, reward, and returned balance share one transaction.
func (s *Store) CompleteChallenge(ctx context.Context, in CompleteChallengeInput) (CompletedChallenge, error) {
	tenant, session, err := sessionIDs(in.TenantID, in.SessionID)
	if err != nil {
		return CompletedChallenge{}, err
	}
	challengeID, err := sessionUUID(in.ChallengeID)
	if err != nil {
		return CompletedChallenge{}, err
	}
	participantID, err := sessionUUID(in.ParticipantID)
	if err != nil {
		return CompletedChallenge{}, err
	}
	if s.Beginner == nil {
		return CompletedChallenge{}, errors.New("challenge transaction pool is not configured")
	}
	tx, err := s.Beginner.Begin(ctx)
	if err != nil {
		return CompletedChallenge{}, err
	}
	defer tx.Rollback(ctx)
	queries := s.Queries.WithTx(tx)
	challenge, err := queries.LockChallengeForCompletion(ctx, database.LockChallengeForCompletionParams{
		TenantID: tenant, SessionID: session, ID: challengeID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return CompletedChallenge{}, ErrNotFound
	}
	if err != nil {
		return CompletedChallenge{}, err
	}
	if challenge.SessionState != string(domain.SessionStateOpen) {
		return CompletedChallenge{}, fmt.Errorf("%w: %w", ErrChallengeRule, ErrSessionNotOpen)
	}
	if !challenge.IsActive {
		return CompletedChallenge{}, fmt.Errorf("%w: challenge is inactive", ErrChallengeRule)
	}
	// Authentication can precede deactivation. Holding the participant lock
	// makes completion and deactivation serialize before any reward is written.
	var participantActive bool
	err = tx.QueryRow(ctx, `SELECT is_active FROM participants
		WHERE tenant_id = $1 AND session_id = $2 AND id = $3 FOR UPDATE`,
		tenant, session, participantID).Scan(&participantActive)
	if errors.Is(err, pgx.ErrNoRows) {
		return CompletedChallenge{}, ErrNotFound
	}
	if err != nil {
		return CompletedChallenge{}, err
	}
	if !participantActive {
		return CompletedChallenge{}, fmt.Errorf("%w: participant is inactive", ErrChallengeRule)
	}
	if domain.EvidenceType(challenge.EvidenceType) == domain.EvidenceTypePhoto || domain.EvidenceType(challenge.EvidenceType) == domain.EvidenceTypeTextAndPhoto {
		return CompletedChallenge{}, fmt.Errorf("%w: photo evidence requires multipart upload", ErrChallengeRule)
	}
	response, err := NormalizeChallengeResponse(domain.EvidenceType(challenge.EvidenceType), in.Response)
	if err != nil {
		return CompletedChallenge{}, err
	}
	if challenge.RepeatPolicy == string(domain.RepeatPolicyOncePerParticipant) {
		completed, err := queries.HasAcceptedChallengeCompletion(ctx, database.HasAcceptedChallengeCompletionParams{
			ChallengeID: challengeID, ParticipantID: participantID,
		})
		if err != nil {
			return CompletedChallenge{}, err
		}
		if completed {
			return CompletedChallenge{}, fmt.Errorf("%w: one-shot challenge already completed", ErrChallengeRule)
		}
	}
	completion, err := queries.InsertChallengeCompletion(ctx, database.InsertChallengeCompletionParams{
		TenantID: tenant, SessionID: session, ChallengeID: challengeID,
		ParticipantID: participantID, Response: response,
	})
	if err != nil {
		return CompletedChallenge{}, err
	}
	result := CompletedChallenge{ID: completion.ID.String(), CompletedAt: completion.CompletedAt.Time.UTC()}
	if challenge.RewardAmount > 0 {
		ledger, err := queries.InsertChallengeReward(ctx, database.InsertChallengeRewardParams{
			TenantID: tenant, SessionID: session, ParticipantID: participantID,
			Amount: challenge.RewardAmount, ChallengeCompletionID: completion.ID,
		})
		if err != nil {
			return CompletedChallenge{}, err
		}
		result.LedgerID = ledger.ID.String()
		result.RewardAmount = ledger.Amount
	}
	result.Balance, err = queries.GetParticipantBalance(ctx, database.GetParticipantBalanceParams{
		TenantID: tenant, SessionID: session, ParticipantID: participantID,
	})
	if err != nil {
		return CompletedChallenge{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return CompletedChallenge{}, err
	}
	return result, nil
}

func NormalizeChallengeResponse(evidence domain.EvidenceType, raw json.RawMessage) ([]byte, error) {
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	var response map[string]json.RawMessage
	if err := json.Unmarshal(raw, &response); err != nil || response == nil {
		return nil, fmt.Errorf("%w: response must be a JSON object", ErrInvalidChallengeResponse)
	}
	if evidence != domain.EvidenceTypeNone && evidence != domain.EvidenceTypeText && evidence != domain.EvidenceTypePhoto && evidence != domain.EvidenceTypeTextAndPhoto {
		return nil, fmt.Errorf("%w: unsupported evidence type", ErrChallengeRule)
	}
	text, hasText := response["text"]
	if evidence == domain.EvidenceTypePhoto && hasText {
		return nil, fmt.Errorf("%w: PHOTO response must not include text", ErrInvalidChallengeResponse)
	}
	if hasText {
		var value string
		if err := json.Unmarshal(text, &value); err != nil || strings.ContainsRune(value, 0) {
			return nil, fmt.Errorf("%w: response.text must be a valid string", ErrInvalidChallengeResponse)
		}
		value = strings.TrimSpace(value)
		if value == "" && (evidence == domain.EvidenceTypeText || evidence == domain.EvidenceTypeTextAndPhoto) {
			return nil, fmt.Errorf("%w: response.text is required", ErrInvalidChallengeResponse)
		}
		if value == "" {
			delete(response, "text")
		} else {
			response["text"], _ = json.Marshal(value)
		}
	} else if evidence == domain.EvidenceTypeText || evidence == domain.EvidenceTypeTextAndPhoto {
		return nil, fmt.Errorf("%w: response.text is required", ErrInvalidChallengeResponse)
	}
	return json.Marshal(response)
}
