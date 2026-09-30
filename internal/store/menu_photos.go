package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
)

var ErrMenuPhotoCommitUncertain = errors.New("menu photo commit outcome is uncertain")

// SetMenuPhoto atomically replaces or clears the current photo. The object for
// a non-nil asset has already been staged outside the transaction.
func (s *Store) SetMenuPhoto(ctx context.Context, tenantID, sessionID, itemID string, asset *CreateAssetInput) (domain.MenuItem, *string, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return domain.MenuItem{}, nil, err
	}
	itemUUID, err := sessionUUID(itemID)
	if err != nil {
		return domain.MenuItem{}, nil, err
	}
	if s.Beginner == nil {
		return domain.MenuItem{}, nil, errors.New("menu photo transaction pool is not configured")
	}
	tx, err := s.Beginner.Begin(ctx)
	if err != nil {
		return domain.MenuItem{}, nil, err
	}
	defer tx.Rollback(ctx)
	var old pgtype.UUID
	err = tx.QueryRow(ctx, `SELECT photo_asset_id FROM menu_items WHERE tenant_id = $1 AND session_id = $2 AND id = $3 FOR UPDATE`, tenant, session, itemUUID).Scan(&old)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.MenuItem{}, nil, ErrNotFound
	}
	if err != nil {
		return domain.MenuItem{}, nil, err
	}
	var next pgtype.UUID
	if asset != nil {
		if asset.Purpose != domain.AssetPurposeMenuPhoto || asset.ParticipantID != nil {
			return domain.MenuItem{}, nil, errors.New("invalid menu photo asset")
		}
		next, err = sessionUUID(asset.ID)
		if err != nil {
			return domain.MenuItem{}, nil, err
		}
		_, err = s.Queries.WithTx(tx).CreateAsset(ctx, database.CreateAssetParams{
			ID: next, TenantID: tenant, SessionID: session, Purpose: string(asset.Purpose),
			OriginalStorageKey: asset.OriginalStorageKey, PreviewStorageKey: asset.PreviewStorageKey,
			OriginalFilename: asset.OriginalFilename, ContentType: asset.ContentType,
			ByteSize: asset.ByteSize, ContentSha256: asset.ContentSHA256,
			PreviewContentType: asset.PreviewContentType, PreviewByteSize: asset.PreviewByteSize,
			PreviewSha256: asset.PreviewSHA256,
		})
		if err != nil {
			return domain.MenuItem{}, nil, err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE menu_items SET photo_asset_id = $4, updated_at = statement_timestamp()
		WHERE tenant_id = $1 AND session_id = $2 AND id = $3`, tenant, session, itemUUID, next)
	if err != nil {
		return domain.MenuItem{}, nil, err
	}
	var oldID *string
	if old.Valid {
		id := old.String()
		oldID = &id
		if _, err := tx.Exec(ctx, `UPDATE assets SET deleted_at = statement_timestamp()
			WHERE tenant_id = $1 AND session_id = $2 AND id = $3 AND purpose = 'MENU_PHOTO'`, tenant, session, old); err != nil {
			return domain.MenuItem{}, nil, err
		}
	}
	row, err := s.Queries.WithTx(tx).GetMenuItem(ctx, database.GetMenuItemParams{TenantID: tenant, SessionID: session, ID: itemUUID})
	if err != nil {
		return domain.MenuItem{}, nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.MenuItem{}, nil, fmt.Errorf("%w: %v", ErrMenuPhotoCommitUncertain, err)
	}
	return menuItemFromRow(row), oldID, nil
}
