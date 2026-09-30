package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
)

var ErrInvalidJSONObject = errors.New("value must be a JSON object")

func (s *Store) ListAdminMenuItems(ctx context.Context, tenantID, sessionID string) ([]domain.MenuItem, error) {
	return s.listMenuItems(ctx, tenantID, sessionID, false)
}

func (s *Store) ListAvailableMenuItems(ctx context.Context, tenantID, sessionID string) ([]domain.MenuItem, error) {
	return s.listMenuItems(ctx, tenantID, sessionID, true)
}

func (s *Store) listMenuItems(ctx context.Context, tenantID, sessionID string, availableOnly bool) ([]domain.MenuItem, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return nil, err
	}
	var rows []database.MenuItem
	if availableOnly {
		rows, err = s.Queries.ListAvailableMenuItems(ctx, database.ListAvailableMenuItemsParams{TenantID: tenant, SessionID: session})
	} else {
		rows, err = s.Queries.ListAdminMenuItems(ctx, database.ListAdminMenuItemsParams{TenantID: tenant, SessionID: session})
	}
	if err != nil {
		return nil, err
	}
	result := make([]domain.MenuItem, 0, len(rows))
	for _, row := range rows {
		result = append(result, menuItemFromRow(row))
	}
	return result, nil
}

func (s *Store) CreateMenuItem(ctx context.Context, tenantID, sessionID string, item domain.MenuItem) (domain.MenuItem, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return domain.MenuItem{}, err
	}
	schema, err := menuJSONObject(item.OptionSchema)
	if err != nil {
		return domain.MenuItem{}, err
	}
	row, err := s.Queries.CreateMenuItem(ctx, database.CreateMenuItemParams{
		TenantID: tenant, SessionID: session, Name: item.Name, Description: item.Description,
		PriceAmount: item.PriceAmount, Category: item.Category, SortOrder: item.SortOrder,
		IsAvailable: item.IsAvailable, OptionSchema: schema,
	})
	return menuItemFromRow(row), menuStoreError(err)
}

func (s *Store) GetMenuItem(ctx context.Context, tenantID, sessionID, itemID string) (domain.MenuItem, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return domain.MenuItem{}, err
	}
	id, err := sessionUUID(itemID)
	if err != nil {
		return domain.MenuItem{}, err
	}
	row, err := s.Queries.GetMenuItem(ctx, database.GetMenuItemParams{TenantID: tenant, SessionID: session, ID: id})
	return menuItemFromRow(row), menuStoreError(err)
}

func (s *Store) UpdateMenuItem(ctx context.Context, tenantID, sessionID, itemID string, changes domain.MenuItemChanges) (domain.MenuItem, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return domain.MenuItem{}, err
	}
	id, err := sessionUUID(itemID)
	if err != nil {
		return domain.MenuItem{}, err
	}
	var schema []byte
	if changes.OptionSchema != nil {
		schema, err = menuJSONObject(changes.OptionSchema)
		if err != nil {
			return domain.MenuItem{}, err
		}
	}
	row, err := s.Queries.UpdateMenuItem(ctx, database.UpdateMenuItemParams{
		TenantID: tenant, SessionID: session, ID: id,
		Name: challengeText(changes.Name), Description: challengeText(changes.Description),
		PriceAmount: challengeInt(changes.PriceAmount), Category: challengeText(changes.Category),
		SortOrder: challengeInt(changes.SortOrder), IsAvailable: challengeBool(changes.IsAvailable),
		OptionSchema: schema,
	})
	return menuItemFromRow(row), menuStoreError(err)
}

// DeleteMenuItem removes unused setup data and hides items retained by order history.
func (s *Store) DeleteMenuItem(ctx context.Context, tenantID, sessionID, itemID string) (*domain.MenuItem, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return nil, err
	}
	id, err := sessionUUID(itemID)
	if err != nil {
		return nil, err
	}
	deleted, err := s.Queries.DeleteUnusedMenuItem(ctx, database.DeleteUnusedMenuItemParams{TenantID: tenant, SessionID: session, ID: id})
	if err != nil {
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23503" || pgErr.ConstraintName != "order_items_menu_item_owner_fkey" {
			return nil, err
		}
	}
	if deleted > 0 {
		return nil, nil
	}
	row, err := s.Queries.DeactivateMenuItem(ctx, database.DeactivateMenuItemParams{TenantID: tenant, SessionID: session, ID: id})
	if err != nil {
		return nil, menuStoreError(err)
	}
	item := menuItemFromRow(row)
	return &item, nil
}

func menuJSONObject(raw json.RawMessage) ([]byte, error) {
	if len(raw) == 0 {
		return []byte("{}"), nil
	}
	var value map[string]json.RawMessage
	if err := json.Unmarshal(raw, &value); err != nil || value == nil {
		return nil, fmt.Errorf("%w: expected an object", ErrInvalidJSONObject)
	}
	return json.Marshal(value)
}

func menuStoreError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func menuItemFromRow(row database.MenuItem) domain.MenuItem {
	item := domain.MenuItem{
		ID: row.ID.String(), Name: row.Name, Description: row.Description,
		PriceAmount: row.PriceAmount, Category: row.Category, SortOrder: row.SortOrder,
		IsAvailable: row.IsAvailable, OptionSchema: row.OptionSchema,
		CreatedAt: row.CreatedAt.Time.UTC(), UpdatedAt: row.UpdatedAt.Time.UTC(),
	}
	if row.PhotoAssetID.Valid {
		id := row.PhotoAssetID.String()
		item.PhotoAssetID = &id
	}
	return item
}
