package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
)

var ErrInvalidPhotoPage = errors.New("invalid photo page")

type CreateAssetInput struct {
	ID                 string
	ParticipantID      *string
	Purpose            domain.AssetPurpose
	OriginalStorageKey string
	PreviewStorageKey  string
	OriginalFilename   string
	ContentType        string
	ByteSize           int64
	ContentSHA256      []byte
	PreviewContentType string
	PreviewByteSize    int64
	PreviewSHA256      []byte
}

type PhotoCursor struct {
	CreatedAt time.Time
	AssetID   string
}

func (s *Store) CreateAsset(ctx context.Context, tenantID, sessionID string, in CreateAssetInput) (domain.Asset, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return domain.Asset{}, err
	}
	id, err := sessionUUID(in.ID)
	if err != nil {
		return domain.Asset{}, err
	}
	var participant pgtype.UUID
	if in.ParticipantID != nil {
		participant, err = sessionUUID(*in.ParticipantID)
		if err != nil {
			return domain.Asset{}, err
		}
	}
	row, err := s.Queries.CreateAsset(ctx, database.CreateAssetParams{
		ID: id, TenantID: tenant, SessionID: session, ParticipantID: participant,
		Purpose: string(in.Purpose), OriginalStorageKey: in.OriginalStorageKey,
		PreviewStorageKey: in.PreviewStorageKey, OriginalFilename: in.OriginalFilename,
		ContentType: in.ContentType, ByteSize: in.ByteSize, ContentSha256: in.ContentSHA256,
		PreviewContentType: in.PreviewContentType, PreviewByteSize: in.PreviewByteSize,
		PreviewSha256: in.PreviewSHA256,
	})
	return assetFromRow(row), challengeStoreError(err)
}

func (s *Store) GetAsset(ctx context.Context, tenantID, sessionID, assetID string) (domain.Asset, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return domain.Asset{}, err
	}
	id, err := sessionUUID(assetID)
	if err != nil {
		return domain.Asset{}, err
	}
	row, err := s.Queries.GetAsset(ctx, database.GetAssetParams{TenantID: tenant, SessionID: session, ID: id})
	return assetFromRow(row), challengeStoreError(err)
}

func (s *Store) IsChallengePhotoLinked(ctx context.Context, tenantID, sessionID, assetID string) (bool, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return false, err
	}
	id, err := sessionUUID(assetID)
	if err != nil {
		return false, err
	}
	return s.Queries.IsChallengePhotoLinked(ctx, database.IsChallengePhotoLinkedParams{TenantID: tenant, SessionID: session, AssetID: id})
}

func (s *Store) IsCurrentMenuPhotoVisible(ctx context.Context, tenantID, sessionID, assetID string) (bool, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return false, err
	}
	id, err := sessionUUID(assetID)
	if err != nil {
		return false, err
	}
	return s.Queries.IsCurrentMenuPhotoVisible(ctx, database.IsCurrentMenuPhotoVisibleParams{TenantID: tenant, SessionID: session, AssetID: id})
}

func (s *Store) LinkChallengePhoto(ctx context.Context, tenantID, sessionID, completionID, assetID string) error {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return err
	}
	completion, err := sessionUUID(completionID)
	if err != nil {
		return err
	}
	asset, err := sessionUUID(assetID)
	if err != nil {
		return err
	}
	_, err = s.Queries.LinkChallengePhoto(ctx, database.LinkChallengePhotoParams{
		TenantID: tenant, SessionID: session, CompletionID: completion, AssetID: asset,
	})
	return challengeStoreError(err)
}

func (s *Store) ReplaceMenuPhoto(ctx context.Context, tenantID, sessionID, menuItemID, assetID string) error {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return err
	}
	item, err := sessionUUID(menuItemID)
	if err != nil {
		return err
	}
	asset, err := sessionUUID(assetID)
	if err != nil {
		return err
	}
	_, err = s.Queries.ReplaceMenuPhoto(ctx, database.ReplaceMenuPhotoParams{
		TenantID: tenant, SessionID: session, MenuItemID: item, AssetID: asset,
	})
	return challengeStoreError(err)
}

func (s *Store) SetChallengePhotoHidden(ctx context.Context, tenantID, sessionID, assetID string, hidden bool) (domain.Asset, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return domain.Asset{}, err
	}
	id, err := sessionUUID(assetID)
	if err != nil {
		return domain.Asset{}, err
	}
	row, err := s.Queries.SetChallengePhotoHidden(ctx, database.SetChallengePhotoHiddenParams{
		TenantID: tenant, SessionID: session, AssetID: id, Hidden: hidden,
	})
	return assetFromRow(row), challengeStoreError(err)
}

func (s *Store) SoftDeleteChallengePhoto(ctx context.Context, tenantID, sessionID, assetID string) (domain.Asset, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return domain.Asset{}, err
	}
	id, err := sessionUUID(assetID)
	if err != nil {
		return domain.Asset{}, err
	}
	row, err := s.Queries.SoftDeleteChallengePhoto(ctx, database.SoftDeleteChallengePhotoParams{
		TenantID: tenant, SessionID: session, AssetID: id,
	})
	return assetFromRow(row), challengeStoreError(err)
}

func (s *Store) ListSharedChallengePhotos(ctx context.Context, tenantID, sessionID string, cursor *PhotoCursor, limit int32) ([]domain.SessionPhoto, error) {
	tenant, session, at, id, err := photoPageParams(tenantID, sessionID, cursor, limit)
	if err != nil {
		return nil, err
	}
	rows, err := s.Queries.ListSharedChallengePhotos(ctx, database.ListSharedChallengePhotosParams{
		TenantID: tenant, SessionID: session, CursorAt: at, CursorID: id, PageLimit: limit,
	})
	if err != nil {
		return nil, err
	}
	photos := make([]domain.SessionPhoto, 0, len(rows))
	for _, row := range rows {
		photos = append(photos, domain.SessionPhoto{
			AssetID: row.AssetID.String(), CompletionID: row.CompletionID.String(),
			ChallengeID: row.ChallengeID.String(), ChallengeTitle: row.ChallengeTitle,
			UploadedBy: row.UploadedBy, CreatedAt: row.CreatedAt.Time.UTC(),
			Hidden: row.HiddenAt.Valid,
		})
	}
	return photos, nil
}

func (s *Store) ListAdminChallengePhotos(ctx context.Context, tenantID, sessionID string, cursor *PhotoCursor, limit int32) ([]domain.SessionPhoto, error) {
	tenant, session, at, id, err := photoPageParams(tenantID, sessionID, cursor, limit)
	if err != nil {
		return nil, err
	}
	rows, err := s.Queries.ListAdminChallengePhotos(ctx, database.ListAdminChallengePhotosParams{
		TenantID: tenant, SessionID: session, CursorAt: at, CursorID: id, PageLimit: limit,
	})
	if err != nil {
		return nil, err
	}
	photos := make([]domain.SessionPhoto, 0, len(rows))
	for _, row := range rows {
		photos = append(photos, domain.SessionPhoto{
			AssetID: row.AssetID.String(), CompletionID: row.CompletionID.String(),
			ChallengeID: row.ChallengeID.String(), ChallengeTitle: row.ChallengeTitle,
			UploadedBy: row.UploadedBy, CreatedAt: row.CreatedAt.Time.UTC(),
			Hidden: row.HiddenAt.Valid,
		})
	}
	return photos, nil
}

func photoPageParams(tenantID, sessionID string, cursor *PhotoCursor, limit int32) (pgtype.UUID, pgtype.UUID, pgtype.Timestamptz, pgtype.UUID, error) {
	// The feed fetches one extra row beyond the public maximum of 100 to
	// determine whether another page exists.
	if limit < 1 || limit > 101 {
		return pgtype.UUID{}, pgtype.UUID{}, pgtype.Timestamptz{}, pgtype.UUID{}, ErrInvalidPhotoPage
	}
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return tenant, session, pgtype.Timestamptz{}, pgtype.UUID{}, err
	}
	if cursor == nil {
		return tenant, session, pgtype.Timestamptz{}, pgtype.UUID{}, nil
	}
	if cursor.CreatedAt.IsZero() {
		return tenant, session, pgtype.Timestamptz{}, pgtype.UUID{}, ErrInvalidPhotoPage
	}
	id, err := sessionUUID(cursor.AssetID)
	if err != nil {
		return tenant, session, pgtype.Timestamptz{}, pgtype.UUID{}, ErrInvalidPhotoPage
	}
	return tenant, session, pgtype.Timestamptz{Time: cursor.CreatedAt, Valid: true}, id, nil
}

func assetFromRow(row database.Asset) domain.Asset {
	var participant *string
	if row.ParticipantID.Valid {
		id := row.ParticipantID.String()
		participant = &id
	}
	return domain.Asset{
		ID: row.ID.String(), TenantID: row.TenantID.String(), SessionID: row.SessionID.String(),
		ParticipantID: participant, Purpose: domain.AssetPurpose(row.Purpose),
		OriginalStorageKey: row.OriginalStorageKey, PreviewStorageKey: row.PreviewStorageKey,
		OriginalFilename: row.OriginalFilename, ContentType: row.ContentType,
		ByteSize: row.ByteSize, ContentSHA256: row.ContentSha256,
		PreviewContentType: row.PreviewContentType, PreviewByteSize: row.PreviewByteSize,
		PreviewSHA256: row.PreviewSha256, CreatedAt: row.CreatedAt.Time.UTC(),
		HiddenAt: nullableTime(row.HiddenAt), DeletedAt: nullableTime(row.DeletedAt),
	}
}
