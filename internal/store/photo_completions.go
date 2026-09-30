package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
)

var (
	ErrPhotoIdempotencyConflict = errors.New("idempotency key was used for a different photo completion")
	ErrPhotoCommitUncertain     = errors.New("photo completion commit outcome is uncertain")
)

type PhotoCompletionRecord struct {
	CompletedChallenge
	RequestDigest []byte
}

type CompletePhotoChallengeInput struct {
	TenantID, SessionID, ChallengeID, ParticipantID string
	Response                                        json.RawMessage
	IdempotencyKey                                  string
	RequestDigest                                   []byte
	Asset                                           CreateAssetInput
}

func (s *Store) FindPhotoCompletionByKey(ctx context.Context, tenantID, sessionID, participantID, key string) (PhotoCompletionRecord, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return PhotoCompletionRecord{}, err
	}
	participant, err := sessionUUID(participantID)
	if err != nil {
		return PhotoCompletionRecord{}, err
	}
	row, err := s.Queries.GetPhotoCompletionByKey(ctx, database.GetPhotoCompletionByKeyParams{
		TenantID: tenant, SessionID: session, ParticipantID: participant,
		IdempotencyKey: pgtype.Text{String: key, Valid: true},
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return PhotoCompletionRecord{}, ErrNotFound
	}
	if err != nil {
		return PhotoCompletionRecord{}, err
	}
	return photoCompletionFromRow(row)
}

func photoCompletionFromRow(row database.GetPhotoCompletionByKeyRow) (PhotoCompletionRecord, error) {
	if !row.PhotoAssetID.Valid || !row.ResultBalance.Valid || len(row.RequestDigest) != 32 {
		return PhotoCompletionRecord{}, errors.New("photo completion replay record is incomplete")
	}
	result := PhotoCompletionRecord{
		CompletedChallenge: CompletedChallenge{
			ID: row.ID.String(), CompletedAt: row.CompletedAt.Time.UTC(),
			PhotoAssetID: row.PhotoAssetID.String(), Balance: row.ResultBalance.Int64,
			RewardAmount: row.RewardAmount, Replayed: true,
		},
		RequestDigest: row.RequestDigest,
	}
	if row.LedgerID.Valid {
		result.LedgerID = row.LedgerID.String()
	}
	return result, nil
}

// CompletePhotoChallenge shares the lock order and reward transaction used by
// JSON completions. External objects have already been staged by the service.
func (s *Store) CompletePhotoChallenge(ctx context.Context, in CompletePhotoChallengeInput) (CompletedChallenge, error) {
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
	assetID, err := sessionUUID(in.Asset.ID)
	if err != nil {
		return CompletedChallenge{}, err
	}
	if len(in.RequestDigest) != 32 || in.IdempotencyKey == "" {
		return CompletedChallenge{}, ErrInvalidChallengeResponse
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
	var participantActive bool
	err = tx.QueryRow(ctx, `SELECT is_active FROM participants
		WHERE tenant_id = $1 AND session_id = $2 AND id = $3 FOR UPDATE`, tenant, session, participantID).Scan(&participantActive)
	if errors.Is(err, pgx.ErrNoRows) {
		return CompletedChallenge{}, ErrNotFound
	}
	if err != nil {
		return CompletedChallenge{}, err
	}
	prior, err := queries.GetPhotoCompletionByKey(ctx, database.GetPhotoCompletionByKeyParams{
		TenantID: tenant, SessionID: session, ParticipantID: participantID,
		IdempotencyKey: pgtype.Text{String: in.IdempotencyKey, Valid: true},
	})
	if err == nil {
		stored, err := photoCompletionFromRow(prior)
		if err != nil {
			return CompletedChallenge{}, err
		}
		if !bytes.Equal(stored.RequestDigest, in.RequestDigest) {
			return CompletedChallenge{}, ErrPhotoIdempotencyConflict
		}
		return stored.CompletedChallenge, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return CompletedChallenge{}, err
	}
	if challenge.SessionState != string(domain.SessionStateOpen) {
		return CompletedChallenge{}, fmt.Errorf("%w: %w", ErrChallengeRule, ErrSessionNotOpen)
	}
	if !participantActive {
		return CompletedChallenge{}, fmt.Errorf("%w: participant is inactive", ErrChallengeRule)
	}
	if !challenge.IsActive {
		return CompletedChallenge{}, fmt.Errorf("%w: challenge is inactive", ErrChallengeRule)
	}
	evidence := domain.EvidenceType(challenge.EvidenceType)
	if evidence != domain.EvidenceTypePhoto && evidence != domain.EvidenceTypeTextAndPhoto {
		return CompletedChallenge{}, fmt.Errorf("%w: challenge does not accept photo evidence", ErrChallengeRule)
	}
	response, err := NormalizeChallengeResponse(evidence, in.Response)
	if err != nil {
		return CompletedChallenge{}, err
	}
	if !bytes.Equal(response, in.Response) {
		return CompletedChallenge{}, ErrInvalidChallengeResponse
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
	currentBalance, err := queries.GetParticipantBalance(ctx, database.GetParticipantBalanceParams{
		TenantID: tenant, SessionID: session, ParticipantID: participantID,
	})
	if err != nil {
		return CompletedChallenge{}, err
	}
	if currentBalance > math.MaxInt64-int64(challenge.RewardAmount) {
		return CompletedChallenge{}, errors.New("reward balance overflow")
	}
	resultBalance := currentBalance + int64(challenge.RewardAmount)
	assetParticipant := pgtype.UUID{Bytes: participantID.Bytes, Valid: true}
	_, err = queries.CreateAsset(ctx, database.CreateAssetParams{
		ID: assetID, TenantID: tenant, SessionID: session, ParticipantID: assetParticipant,
		Purpose:            string(domain.AssetPurposeChallengeEvidence),
		OriginalStorageKey: in.Asset.OriginalStorageKey, PreviewStorageKey: in.Asset.PreviewStorageKey,
		OriginalFilename: in.Asset.OriginalFilename, ContentType: in.Asset.ContentType,
		ByteSize: in.Asset.ByteSize, ContentSha256: in.Asset.ContentSHA256,
		PreviewContentType: in.Asset.PreviewContentType, PreviewByteSize: in.Asset.PreviewByteSize,
		PreviewSha256: in.Asset.PreviewSHA256,
	})
	if err != nil {
		return CompletedChallenge{}, err
	}
	completion, err := queries.InsertPhotoChallengeCompletion(ctx, database.InsertPhotoChallengeCompletionParams{
		TenantID: tenant, SessionID: session, ChallengeID: challengeID,
		ParticipantID: participantID, Response: response, PhotoAssetID: assetID,
		IdempotencyKey: pgtype.Text{String: in.IdempotencyKey, Valid: true},
		RequestDigest:  in.RequestDigest, ResultBalance: pgtype.Int8{Int64: resultBalance, Valid: true},
	})
	if err != nil {
		return CompletedChallenge{}, err
	}
	result := CompletedChallenge{ID: completion.ID.String(), CompletedAt: completion.CompletedAt.Time.UTC(), PhotoAssetID: in.Asset.ID, Balance: resultBalance}
	if challenge.RewardAmount > 0 {
		ledger, err := queries.InsertChallengeReward(ctx, database.InsertChallengeRewardParams{
			TenantID: tenant, SessionID: session, ParticipantID: participantID,
			Amount: challenge.RewardAmount, ChallengeCompletionID: completion.ID,
		})
		if err != nil {
			return CompletedChallenge{}, err
		}
		result.LedgerID, result.RewardAmount = ledger.ID.String(), ledger.Amount
	}
	actualBalance, err := queries.GetParticipantBalance(ctx, database.GetParticipantBalanceParams{
		TenantID: tenant, SessionID: session, ParticipantID: participantID,
	})
	if err != nil {
		return CompletedChallenge{}, err
	}
	if actualBalance != resultBalance {
		return CompletedChallenge{}, errors.New("photo reward balance changed during transaction")
	}
	if err := tx.Commit(ctx); err != nil {
		return CompletedChallenge{}, fmt.Errorf("%w: %v", ErrPhotoCommitUncertain, err)
	}
	return result, nil
}
