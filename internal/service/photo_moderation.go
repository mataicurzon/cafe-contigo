package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/mataicurzon/cafe-contigo/internal/assetstorage"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

type PhotoModerationRepository interface {
	GetAsset(context.Context, string, string, string) (domain.Asset, error)
	IsChallengePhotoLinked(context.Context, string, string, string) (bool, error)
	SetChallengePhotoHidden(context.Context, string, string, string, bool) (domain.Asset, error)
	SoftDeleteChallengePhoto(context.Context, string, string, string) (domain.Asset, error)
}

type PhotoModerationService struct {
	repository PhotoModerationRepository
	storage    assetstorage.Store
	logger     *slog.Logger
}

func NewPhotoModerationService(repository PhotoModerationRepository, storage assetstorage.Store, logger *slog.Logger) *PhotoModerationService {
	if logger == nil {
		logger = slog.Default()
	}
	return &PhotoModerationService{repository: repository, storage: storage, logger: logger}
}

type PhotoModerationResult struct {
	AssetID string `json:"assetID"`
	Hidden  bool   `json:"hidden"`
}

type PhotoDeletionResult struct {
	AssetID        string `json:"assetID"`
	Deleted        bool   `json:"deleted"`
	CleanupPending bool   `json:"cleanupPending"`
}

func (s *PhotoModerationService) SetPhotoHidden(ctx context.Context, tenantID, sessionID, assetID string, hidden bool) (PhotoModerationResult, error) {
	var result PhotoModerationResult
	if _, err := s.challengePhoto(ctx, tenantID, sessionID, assetID); err != nil {
		return result, err
	}
	asset, err := s.repository.SetChallengePhotoHidden(ctx, tenantID, sessionID, assetID, hidden)
	if errors.Is(err, store.ErrNotFound) {
		return result, ErrNotFound
	}
	if err != nil {
		return result, fmt.Errorf("update photo visibility: %w", err)
	}
	return PhotoModerationResult{AssetID: asset.ID, Hidden: asset.HiddenAt != nil}, nil
}

// DeletePhoto revokes access in metadata before removing bytes. Repeating the
// request retries an incomplete object cleanup without reviving the photo.
func (s *PhotoModerationService) DeletePhoto(ctx context.Context, tenantID, sessionID, assetID string) (PhotoDeletionResult, error) {
	var result PhotoDeletionResult
	asset, err := s.challengePhoto(ctx, tenantID, sessionID, assetID)
	if err != nil {
		return result, err
	}
	keys, err := assetstorage.KeysForAsset(tenantID, sessionID, assetID)
	if err != nil || asset.OriginalStorageKey != keys.Original || asset.PreviewStorageKey != keys.Preview {
		return result, errors.New("photo storage identity is invalid")
	}
	if asset.DeletedAt == nil {
		asset, err = s.repository.SoftDeleteChallengePhoto(ctx, tenantID, sessionID, assetID)
		if errors.Is(err, store.ErrNotFound) {
			// A concurrent delete may have committed first. Check before cleanup.
			asset, err = s.challengePhoto(ctx, tenantID, sessionID, assetID)
			if err == nil && asset.DeletedAt == nil {
				return result, errors.New("photo deletion state changed")
			}
		}
		if err != nil {
			return result, fmt.Errorf("mark photo deleted: %w", err)
		}
	}
	cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cleanupErr := errors.Join(s.storage.Delete(cleanupCtx, keys.Original), s.storage.Delete(cleanupCtx, keys.Preview))
	if cleanupErr != nil {
		s.logger.Error("photo deleted but object cleanup is pending", "assetID", assetID, "error", cleanupErr)
	}
	return PhotoDeletionResult{AssetID: assetID, Deleted: true, CleanupPending: cleanupErr != nil}, nil
}

func (s *PhotoModerationService) challengePhoto(ctx context.Context, tenantID, sessionID, assetID string) (domain.Asset, error) {
	if s == nil || s.repository == nil || s.storage == nil {
		return domain.Asset{}, errors.New("photo moderation is not configured")
	}
	if err := validateSessionID(sessionID); err != nil {
		return domain.Asset{}, err
	}
	if err := validateSessionID(assetID); err != nil {
		return domain.Asset{}, invalidInput("assetID must be a UUID")
	}
	asset, err := s.repository.GetAsset(ctx, tenantID, sessionID, assetID)
	if errors.Is(err, store.ErrNotFound) {
		return domain.Asset{}, ErrNotFound
	}
	if err != nil {
		return domain.Asset{}, fmt.Errorf("load photo metadata: %w", err)
	}
	if asset.Purpose != domain.AssetPurposeChallengeEvidence {
		return domain.Asset{}, ErrNotFound
	}
	linked, err := s.repository.IsChallengePhotoLinked(ctx, tenantID, sessionID, assetID)
	if err != nil {
		return domain.Asset{}, fmt.Errorf("check challenge photo link: %w", err)
	}
	if !linked {
		return domain.Asset{}, ErrNotFound
	}
	return asset, nil
}
