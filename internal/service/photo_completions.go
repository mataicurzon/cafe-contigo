package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/mataicurzon/cafe-contigo/internal/assetstorage"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

type PhotoChallengeRepository interface {
	FindPhotoCompletionByKey(context.Context, string, string, string, string) (store.PhotoCompletionRecord, error)
	CompletePhotoChallenge(context.Context, store.CompletePhotoChallengeInput) (store.CompletedChallenge, error)
}

type PhotoChallengeSupport struct {
	Repository PhotoChallengeRepository
	Assets     *AssetService
	Storage    assetstorage.Store
	Logger     *slog.Logger
}

type CompletePhotoChallengeInput struct {
	Identity       AuthenticatedParticipant
	ChallengeID    string
	Response       []byte
	IdempotencyKey string
	Photo          *PreparedPhoto
}

func ValidPhotoIdempotencyKey(key string) bool {
	if len(key) < 1 || len(key) > 128 {
		return false
	}
	for i := range len(key) {
		if key[i] < '!' || key[i] > '~' {
			return false
		}
	}
	return true
}

func (s *ChallengeService) PreparePhoto(ctx context.Context, in PhotoInput) (*PreparedPhoto, error) {
	if s == nil || s.photo == nil || s.photo.Assets == nil {
		return nil, errors.New("photo completion is not configured")
	}
	return s.photo.Assets.PreparePhoto(ctx, in)
}

func (s *ChallengeService) CompletePhotoChallenge(ctx context.Context, in CompletePhotoChallengeInput) (ChallengeCompletionResult, error) {
	if s == nil || s.photo == nil || s.photo.Repository == nil || s.photo.Storage == nil || in.Photo == nil {
		return ChallengeCompletionResult{}, errors.New("photo completion is not configured")
	}
	if err := validateChallengeIDs(in.Identity.SessionID, in.ChallengeID); err != nil {
		return ChallengeCompletionResult{}, err
	}
	if !ValidPhotoIdempotencyKey(in.IdempotencyKey) {
		return ChallengeCompletionResult{}, invalidInput("Idempotency-Key is required and must be printable ASCII up to 128 bytes")
	}
	canonical, err := store.NormalizeChallengeResponse(domain.EvidenceTypeNone, in.Response)
	if err != nil {
		return ChallengeCompletionResult{}, invalidInput(err.Error())
	}
	digest := photoRequestDigest(in.ChallengeID, canonical, in.Photo.OriginalInfo.SHA256)
	lookup := func(ctx context.Context) (store.PhotoCompletionRecord, error) {
		return s.photo.Repository.FindPhotoCompletionByKey(ctx, in.Identity.TenantID, in.Identity.SessionID, in.Identity.ParticipantID, in.IdempotencyKey)
	}
	prior, err := lookup(ctx)
	if err == nil {
		if !bytes.Equal(prior.RequestDigest, digest[:]) {
			return ChallengeCompletionResult{}, fmt.Errorf("%w: idempotency key reused with different request", ErrConflict)
		}
		return challengeResult(prior.CompletedChallenge), nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return ChallengeCompletionResult{}, err
	}
	// This avoids object writes for ordinary rejected requests. The transaction
	// repeats all mutable checks while holding the session/participant locks.
	session, err := s.repository.GetSession(ctx, in.Identity.TenantID, in.Identity.SessionID)
	if err != nil {
		return ChallengeCompletionResult{}, challengeError(err)
	}
	if session.State != domain.SessionStateOpen {
		return ChallengeCompletionResult{}, fmt.Errorf("%w: session is not open", ErrConflict)
	}
	challenge, err := s.repository.GetChallenge(ctx, in.Identity.TenantID, in.Identity.SessionID, in.ChallengeID)
	if err != nil {
		return ChallengeCompletionResult{}, challengeError(err)
	}
	if !challenge.IsActive || challenge.EvidenceType != domain.EvidenceTypePhoto && challenge.EvidenceType != domain.EvidenceTypeTextAndPhoto {
		return ChallengeCompletionResult{}, fmt.Errorf("%w: challenge does not accept photo evidence", ErrRuleViolation)
	}
	if _, err := store.NormalizeChallengeResponse(challenge.EvidenceType, canonical); err != nil {
		return ChallengeCompletionResult{}, invalidInput(err.Error())
	}
	assetID, err := assetstorage.NewAssetID()
	if err != nil {
		return ChallengeCompletionResult{}, err
	}
	keys, err := assetstorage.KeysForAsset(in.Identity.TenantID, in.Identity.SessionID, assetID)
	if err != nil {
		return ChallengeCompletionResult{}, err
	}
	deletionNeeded := true
	defer func() {
		if deletionNeeded {
			s.cleanupStagedPhoto(assetID, keys)
		}
	}()
	originalInfo, err := s.photo.Storage.Put(ctx, keys.Original, in.Photo.Original, in.Photo.OriginalInfo.Size)
	if err != nil {
		return ChallengeCompletionResult{}, fmt.Errorf("store original photo: %w", err)
	}
	if originalInfo != in.Photo.OriginalInfo {
		return ChallengeCompletionResult{}, errors.New("stored original photo integrity mismatch")
	}
	previewInfo, err := s.photo.Storage.Put(ctx, keys.Preview, in.Photo.Preview, in.Photo.PreviewInfo.Size)
	if err != nil {
		return ChallengeCompletionResult{}, fmt.Errorf("store photo preview: %w", err)
	}
	if previewInfo != in.Photo.PreviewInfo {
		return ChallengeCompletionResult{}, errors.New("stored photo preview integrity mismatch")
	}
	participantID := in.Identity.ParticipantID
	completed, err := s.photo.Repository.CompletePhotoChallenge(ctx, store.CompletePhotoChallengeInput{
		TenantID: in.Identity.TenantID, SessionID: in.Identity.SessionID,
		ChallengeID: in.ChallengeID, ParticipantID: participantID,
		Response: canonical, IdempotencyKey: in.IdempotencyKey, RequestDigest: digest[:],
		Asset: store.CreateAssetInput{
			ID: assetID, ParticipantID: &participantID, Purpose: domain.AssetPurposeChallengeEvidence,
			OriginalStorageKey: keys.Original, PreviewStorageKey: keys.Preview,
			OriginalFilename: in.Photo.OriginalFilename,
			ContentType:      in.Photo.ContentType, ByteSize: originalInfo.Size, ContentSHA256: originalInfo.SHA256[:],
			PreviewContentType: in.Photo.PreviewType, PreviewByteSize: previewInfo.Size, PreviewSHA256: previewInfo.SHA256[:],
		},
	})
	if errors.Is(err, store.ErrPhotoCommitUncertain) {
		checkCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		committed, checkErr := lookup(checkCtx)
		if checkErr == nil {
			if !bytes.Equal(committed.RequestDigest, digest[:]) {
				return ChallengeCompletionResult{}, fmt.Errorf("%w: idempotency key reused with different request", ErrConflict)
			}
			if committed.PhotoAssetID == assetID {
				deletionNeeded = false
			}
			return challengeResult(committed.CompletedChallenge), nil
		}
		if !errors.Is(checkErr, store.ErrNotFound) {
			deletionNeeded = false
			s.photoLogger().Error("photo commit outcome unresolved; objects retained for reconciliation", "assetID", assetID, "originalKey", keys.Original, "previewKey", keys.Preview, "error", checkErr)
			return ChallengeCompletionResult{}, err
		}
	}
	if err != nil {
		return ChallengeCompletionResult{}, mapPhotoCompletionError(err)
	}
	if completed.Replayed {
		return challengeResult(completed), nil
	}
	deletionNeeded = false
	return challengeResult(completed), nil
}

func photoRequestDigest(challengeID string, response []byte, photoHash [sha256.Size]byte) [sha256.Size]byte {
	h := sha256.New()
	h.Write([]byte(challengeID))
	h.Write([]byte{0})
	h.Write(response)
	h.Write([]byte{0})
	h.Write(photoHash[:])
	return [sha256.Size]byte(h.Sum(nil))
}

func challengeResult(completed store.CompletedChallenge) ChallengeCompletionResult {
	result := ChallengeCompletionResult{Balance: completed.Balance}
	result.Completion.ID, result.Completion.CompletedAt = completed.ID, completed.CompletedAt
	if completed.PhotoAssetID != "" {
		result.Completion.PhotoAssetID = &completed.PhotoAssetID
	}
	if completed.LedgerID != "" {
		result.LedgerEntry = &RewardSummary{ID: completed.LedgerID, Amount: completed.RewardAmount}
	}
	return result
}

func mapPhotoCompletionError(err error) error {
	switch {
	case errors.Is(err, store.ErrPhotoIdempotencyConflict):
		return fmt.Errorf("%w: idempotency key reused with different request", ErrConflict)
	case errors.Is(err, store.ErrNotFound):
		return ErrNotFound
	case errors.Is(err, store.ErrSessionNotOpen):
		return fmt.Errorf("%w: session is not open", ErrConflict)
	case errors.Is(err, store.ErrChallengeRule):
		return fmt.Errorf("%w: %s", ErrRuleViolation, err.Error())
	case errors.Is(err, store.ErrInvalidChallengeResponse):
		return invalidInput(err.Error())
	default:
		return err
	}
}

func (s *ChallengeService) photoLogger() *slog.Logger {
	if s.photo != nil && s.photo.Logger != nil {
		return s.photo.Logger
	}
	return slog.Default()
}

func (s *ChallengeService) cleanupStagedPhoto(assetID string, keys assetstorage.AssetKeys) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	originalErr := s.photo.Storage.Delete(ctx, keys.Original)
	previewErr := s.photo.Storage.Delete(ctx, keys.Preview)
	if err := errors.Join(originalErr, previewErr); err != nil {
		s.photoLogger().Error("photo object cleanup failed; orphan reconciliation required", "assetID", assetID, "originalKey", keys.Original, "previewKey", keys.Preview, "error", err)
	}
}
