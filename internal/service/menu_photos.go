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

type MenuPhotoRepository interface {
	GetMenuItem(context.Context, string, string, string) (domain.MenuItem, error)
	SetMenuPhoto(context.Context, string, string, string, *store.CreateAssetInput) (domain.MenuItem, *string, error)
}

type MenuPhotoSupport struct {
	Repository MenuPhotoRepository
	Assets     *AssetService
	Storage    assetstorage.Store
	Logger     *slog.Logger
}

type MenuPhotoResult struct {
	Asset struct {
		ID          string `json:"id"`
		ContentType string `json:"contentType"`
		ByteSize    int64  `json:"byteSize"`
	} `json:"asset"`
	MenuItem domain.MenuItem `json:"menuItem"`
}

func (s *MenuService) PreparePhoto(ctx context.Context, in PhotoInput) (*PreparedPhoto, error) {
	if s == nil || s.photos == nil || s.photos.Assets == nil {
		return nil, errors.New("menu photo service is not configured")
	}
	return s.photos.Assets.PreparePhoto(ctx, in)
}

func (s *MenuService) UploadMenuPhoto(ctx context.Context, tenantID, sessionID, itemID string, photo *PreparedPhoto) (MenuPhotoResult, error) {
	var result MenuPhotoResult
	if err := validateMenuIDs(sessionID, itemID); err != nil {
		return result, err
	}
	if s == nil || s.photos == nil || s.photos.Repository == nil || s.photos.Storage == nil || photo == nil {
		return result, errors.New("menu photo service is not configured")
	}
	if _, err := s.photos.Repository.GetMenuItem(ctx, tenantID, sessionID, itemID); err != nil {
		return result, menuError(err)
	}
	assetID, err := assetstorage.NewAssetID()
	if err != nil {
		return result, err
	}
	keys, err := assetstorage.KeysForAsset(tenantID, sessionID, assetID)
	if err != nil {
		return result, err
	}
	cleanup := true
	defer func() {
		if cleanup {
			s.cleanupMenuPhoto(assetID, keys)
		}
	}()
	original, err := s.photos.Storage.Put(ctx, keys.Original, photo.Original, photo.OriginalInfo.Size)
	if err != nil {
		return result, fmt.Errorf("store menu photo original: %w", err)
	}
	if original != photo.OriginalInfo {
		return result, errors.New("stored menu photo original integrity mismatch")
	}
	preview, err := s.photos.Storage.Put(ctx, keys.Preview, photo.Preview, photo.PreviewInfo.Size)
	if err != nil {
		return result, fmt.Errorf("store menu photo preview: %w", err)
	}
	if preview != photo.PreviewInfo {
		return result, errors.New("stored menu photo preview integrity mismatch")
	}
	item, oldID, err := s.photos.Repository.SetMenuPhoto(ctx, tenantID, sessionID, itemID, &store.CreateAssetInput{
		ID: assetID, Purpose: domain.AssetPurposeMenuPhoto,
		OriginalStorageKey: keys.Original, PreviewStorageKey: keys.Preview,
		OriginalFilename: photo.OriginalFilename, ContentType: photo.ContentType,
		ByteSize: original.Size, ContentSHA256: original.SHA256[:],
		PreviewContentType: photo.PreviewType, PreviewByteSize: preview.Size, PreviewSHA256: preview.SHA256[:],
	})
	if errors.Is(err, store.ErrMenuPhotoCommitUncertain) {
		checkCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		current, checkErr := s.photos.Repository.GetMenuItem(checkCtx, tenantID, sessionID, itemID)
		if checkErr == nil && current.PhotoAssetID != nil && *current.PhotoAssetID == assetID {
			cleanup = false
			item, err = current, nil
		} else if checkErr != nil {
			cleanup = false
			s.menuPhotoLogger().Error("menu photo commit unresolved; objects retained for reconciliation", "assetID", assetID, "error", checkErr)
		}
	}
	if err != nil {
		return result, menuError(err)
	}
	cleanup = false
	if oldID != nil {
		s.cleanupOldMenuPhoto(tenantID, sessionID, *oldID)
	}
	result.Asset.ID, result.Asset.ContentType, result.Asset.ByteSize = assetID, photo.ContentType, original.Size
	result.MenuItem = item
	return result, nil
}

func (s *MenuService) RemoveMenuPhoto(ctx context.Context, tenantID, sessionID, itemID string) (domain.MenuItem, error) {
	if err := validateMenuIDs(sessionID, itemID); err != nil {
		return domain.MenuItem{}, err
	}
	if s == nil || s.photos == nil || s.photos.Repository == nil {
		return domain.MenuItem{}, errors.New("menu photo service is not configured")
	}
	item, oldID, err := s.photos.Repository.SetMenuPhoto(ctx, tenantID, sessionID, itemID, nil)
	if err != nil {
		return domain.MenuItem{}, menuError(err)
	}
	if oldID != nil {
		s.cleanupOldMenuPhoto(tenantID, sessionID, *oldID)
	}
	return item, nil
}

func (s *MenuService) cleanupOldMenuPhoto(tenantID, sessionID, assetID string) {
	keys, err := assetstorage.KeysForAsset(tenantID, sessionID, assetID)
	if err != nil {
		s.menuPhotoLogger().Error("invalid previous menu photo key", "assetID", assetID, "error", err)
		return
	}
	s.cleanupMenuPhoto(assetID, keys)
}

func (s *MenuService) cleanupMenuPhoto(assetID string, keys assetstorage.AssetKeys) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := errors.Join(s.photos.Storage.Delete(ctx, keys.Original), s.photos.Storage.Delete(ctx, keys.Preview))
	if err != nil {
		s.menuPhotoLogger().Error("menu photo cleanup failed; reconciliation required", "assetID", assetID, "error", err)
	}
}

func (s *MenuService) menuPhotoLogger() *slog.Logger {
	if s.photos != nil && s.photos.Logger != nil {
		return s.photos.Logger
	}
	return slog.Default()
}
