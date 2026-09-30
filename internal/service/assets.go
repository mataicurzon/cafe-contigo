package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"

	"github.com/mataicurzon/cafe-contigo/internal/assetstorage"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

// AssetRepository resolves private metadata and the current links that grant
// participant access. Both lookups must be scoped to a tenant and session.
type AssetRepository interface {
	GetAsset(context.Context, string, string, string) (domain.Asset, error)
	IsChallengePhotoLinked(context.Context, string, string, string) (bool, error)
	IsCurrentMenuPhotoVisible(context.Context, string, string, string) (bool, error)
}

type AssetService struct {
	repository     AssetRepository
	storage        assetstorage.Store
	maxUploadBytes int64
}

func NewAssetService(repository AssetRepository, storage assetstorage.Store, maxUploadBytes int64) *AssetService {
	return &AssetService{repository: repository, storage: storage, maxUploadBytes: maxUploadBytes}
}

type AssetRead struct {
	Body        io.ReadCloser
	ContentType string
	Filename    string
	Size        int64
	SHA256      []byte
}

type AssetViewer struct {
	TenantID, SessionID, ParticipantID string
	Admin                              bool
}

// OpenAsset authorizes before opening private storage. The HTTP middleware
// establishes the viewer's role and scope before passing it here.
func (s *AssetService) OpenAsset(ctx context.Context, viewer AssetViewer, assetID string, preview bool) (AssetRead, error) {
	return s.openAsset(ctx, viewer, assetID, preview, false, true)
}

// OpenGalleryAsset excludes hidden participant evidence even for its uploader.
// The preflight verifies bytes before an archive response is committed.
func (s *AssetService) OpenGalleryAsset(ctx context.Context, viewer AssetViewer, assetID string) (AssetRead, error) {
	return s.openAsset(ctx, viewer, assetID, false, true, true)
}

// OpenGalleryAssetForStream rechecks authorization and streams bytes that the
// archive writer validates as it copies them. Preflight has already verified
// object availability, so this avoids a third complete object read.
func (s *AssetService) OpenGalleryAssetForStream(ctx context.Context, viewer AssetViewer, assetID string) (AssetRead, error) {
	return s.openAsset(ctx, viewer, assetID, false, true, false)
}

func (s *AssetService) openAsset(ctx context.Context, viewer AssetViewer, assetID string, preview, galleryOnly, verify bool) (AssetRead, error) {
	if s == nil || s.repository == nil || s.storage == nil {
		return AssetRead{}, errors.New("asset service is not configured")
	}
	if viewer.Admin == (viewer.ParticipantID != "") {
		return AssetRead{}, ErrNotFound
	}
	expectedKeys, err := assetstorage.KeysForAsset(viewer.TenantID, viewer.SessionID, assetID)
	if err != nil {
		return AssetRead{}, ErrNotFound
	}
	asset, err := s.repository.GetAsset(ctx, viewer.TenantID, viewer.SessionID, assetID)
	if errors.Is(err, store.ErrNotFound) {
		return AssetRead{}, ErrNotFound
	}
	if err != nil {
		return AssetRead{}, fmt.Errorf("load asset metadata: %w", err)
	}
	if asset.DeletedAt != nil {
		return AssetRead{}, ErrNotFound
	}
	if asset.OriginalStorageKey != expectedKeys.Original || asset.PreviewStorageKey != expectedKeys.Preview {
		return AssetRead{}, errors.New("asset storage keys do not match asset identity")
	}
	switch asset.Purpose {
	case domain.AssetPurposeChallengeEvidence:
		linked, err := s.repository.IsChallengePhotoLinked(ctx, viewer.TenantID, viewer.SessionID, assetID)
		if err != nil {
			return AssetRead{}, fmt.Errorf("check challenge photo link: %w", err)
		}
		if !linked || (!viewer.Admin && asset.HiddenAt != nil && (galleryOnly || asset.ParticipantID == nil || *asset.ParticipantID != viewer.ParticipantID)) {
			return AssetRead{}, ErrNotFound
		}
	case domain.AssetPurposeMenuPhoto:
		if galleryOnly {
			return AssetRead{}, ErrNotFound
		}
		if !viewer.Admin {
			visible, err := s.repository.IsCurrentMenuPhotoVisible(ctx, viewer.TenantID, viewer.SessionID, assetID)
			if err != nil {
				return AssetRead{}, fmt.Errorf("check menu photo link: %w", err)
			}
			if !visible {
				return AssetRead{}, ErrNotFound
			}
		}
	default:
		return AssetRead{}, ErrNotFound
	}
	key, contentType, size, digest := asset.OriginalStorageKey, asset.ContentType, asset.ByteSize, asset.ContentSHA256
	if preview {
		key, contentType, size, digest = asset.PreviewStorageKey, asset.PreviewContentType, asset.PreviewByteSize, asset.PreviewSHA256
	}
	if key == "" || size < 1 || len(digest) != sha256.Size {
		return AssetRead{}, errors.New("asset metadata is incomplete")
	}
	var expectedDigest [sha256.Size]byte
	copy(expectedDigest[:], digest)
	if verify {
		if err := assetstorage.Verify(ctx, s.storage, key, assetstorage.ObjectInfo{Size: size, SHA256: expectedDigest}); err != nil {
			return AssetRead{}, fmt.Errorf("verify asset object: %w", err)
		}
	}
	body, err := s.storage.Open(ctx, key)
	if err != nil {
		return AssetRead{}, fmt.Errorf("open asset object: %w", err)
	}
	return AssetRead{Body: body, ContentType: contentType, Filename: asset.OriginalFilename, Size: size, SHA256: digest}, nil
}
