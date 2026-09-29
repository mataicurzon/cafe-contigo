package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
)

var (
	ErrOrderRule           = errors.New("order rule violated")
	ErrInvalidOrderChoice  = errors.New("invalid order customization")
	ErrInsufficientBalance = errors.New("insufficient balance")
)

type PlaceOrderItem struct {
	MenuItemID     string
	Quantity       int32
	Customizations map[string]string
}

type PlaceOrderInput struct {
	TenantID      string
	SessionID     string
	ParticipantID string
	Items         []PlaceOrderItem
	Note          string
}

type PlacedOrder struct {
	Order   domain.Order
	Balance int64
}

// PlaceOrder holds the session lock through the queue assignment and spend.
// The participant lock also protects the balance if future spend paths use it.
func (s *Store) PlaceOrder(ctx context.Context, in PlaceOrderInput) (PlacedOrder, error) {
	tenant, session, err := sessionIDs(in.TenantID, in.SessionID)
	if err != nil {
		return PlacedOrder{}, err
	}
	participant, err := sessionUUID(in.ParticipantID)
	if err != nil {
		return PlacedOrder{}, err
	}
	if s.Beginner == nil {
		return PlacedOrder{}, errors.New("order transaction pool is not configured")
	}
	tx, err := s.Beginner.Begin(ctx)
	if err != nil {
		return PlacedOrder{}, err
	}
	defer tx.Rollback(ctx)
	queries := s.Queries.WithTx(tx)
	var state string
	err = tx.QueryRow(ctx, `SELECT state FROM sessions WHERE tenant_id = $1 AND id = $2 FOR UPDATE`, tenant, session).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) {
		return PlacedOrder{}, ErrNotFound
	}
	if err != nil {
		return PlacedOrder{}, err
	}
	if state != string(domain.SessionStateOpen) {
		return PlacedOrder{}, fmt.Errorf("%w: %w", ErrOrderRule, ErrSessionNotOpen)
	}
	var participantActive bool
	err = tx.QueryRow(ctx, `SELECT is_active FROM participants WHERE tenant_id = $1 AND session_id = $2 AND id = $3 FOR UPDATE`, tenant, session, participant).Scan(&participantActive)
	if errors.Is(err, pgx.ErrNoRows) {
		return PlacedOrder{}, ErrNotFound
	}
	if err != nil {
		return PlacedOrder{}, err
	}
	if !participantActive {
		return PlacedOrder{}, fmt.Errorf("%w: participant is inactive", ErrOrderRule)
	}

	// Lock each distinct menu row in a stable order so prices and schemas cannot
	// change while this order is validated and saved.
	ids := make([]string, 0, len(in.Items))
	seen := map[string]bool{}
	for _, item := range in.Items {
		if !seen[item.MenuItemID] {
			ids = append(ids, item.MenuItemID)
			seen[item.MenuItemID] = true
		}
	}
	sort.Strings(ids)
	menuItems := make(map[string]database.MenuItem, len(ids))
	menuItemIDs := make(map[string]pgtype.UUID, len(ids))
	for _, id := range ids {
		itemID, err := sessionUUID(id)
		if err != nil {
			return PlacedOrder{}, err
		}
		item, err := queries.LockAvailableMenuItemForOrder(ctx, database.LockAvailableMenuItemForOrderParams{
			TenantID: tenant, SessionID: session, ID: itemID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			_, lookupErr := queries.GetMenuItem(ctx, database.GetMenuItemParams{TenantID: tenant, SessionID: session, ID: itemID})
			if errors.Is(lookupErr, pgx.ErrNoRows) {
				return PlacedOrder{}, ErrNotFound
			}
			if lookupErr != nil {
				return PlacedOrder{}, lookupErr
			}
			return PlacedOrder{}, fmt.Errorf("%w: menu item is unavailable", ErrOrderRule)
		}
		if err != nil {
			return PlacedOrder{}, err
		}
		menuItems[id] = item
		menuItemIDs[id] = itemID
	}

	var total int64
	for _, selected := range in.Items {
		item := menuItems[selected.MenuItemID]
		if err := validateOrderChoices(selected.Customizations, item.OptionSchema); err != nil {
			return PlacedOrder{}, err
		}
		cost := int64(item.PriceAmount) * int64(selected.Quantity)
		if cost > math.MaxInt32-total {
			return PlacedOrder{}, fmt.Errorf("%w: order total is too large", ErrOrderRule)
		}
		total += cost
	}
	balance, err := queries.GetParticipantBalance(ctx, database.GetParticipantBalanceParams{
		TenantID: tenant, SessionID: session, ParticipantID: participant,
	})
	if err != nil {
		return PlacedOrder{}, err
	}
	if total > balance {
		return PlacedOrder{}, ErrInsufficientBalance
	}
	position, err := queries.NextOrderQueuePosition(ctx, database.NextOrderQueuePositionParams{TenantID: tenant, SessionID: session})
	if err != nil {
		return PlacedOrder{}, err
	}
	order, err := queries.InsertOrder(ctx, database.InsertOrderParams{
		TenantID: tenant, SessionID: session, ParticipantID: participant,
		TotalAmount: int32(total), QueuePosition: position, Note: in.Note,
	})
	if err != nil {
		return PlacedOrder{}, err
	}
	for _, selected := range in.Items {
		item := menuItems[selected.MenuItemID]
		choices := selected.Customizations
		if choices == nil {
			choices = map[string]string{}
		}
		choicesJSON, err := json.Marshal(choices)
		if err != nil {
			return PlacedOrder{}, err
		}
		_, err = queries.InsertOrderItem(ctx, database.InsertOrderItemParams{
			TenantID: tenant, SessionID: session, OrderID: order.ID, MenuItemID: menuItemIDs[selected.MenuItemID],
			Quantity: selected.Quantity, Customizations: choicesJSON,
			MenuItemName: item.Name, UnitPriceAmount: item.PriceAmount,
		})
		if err != nil {
			return PlacedOrder{}, err
		}
	}
	if total > 0 {
		_, err = queries.InsertOrderSpend(ctx, database.InsertOrderSpendParams{
			TenantID: tenant, SessionID: session, ParticipantID: participant, ID: order.ID,
		})
		if err != nil {
			return PlacedOrder{}, err
		}
	}
	balance, err = queries.GetParticipantBalance(ctx, database.GetParticipantBalanceParams{
		TenantID: tenant, SessionID: session, ParticipantID: participant,
	})
	if err != nil {
		return PlacedOrder{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return PlacedOrder{}, err
	}
	return PlacedOrder{Order: orderFromRow(order), Balance: balance}, nil
}

func validateOrderChoices(selected map[string]string, schemaJSON []byte) error {
	var schema map[string][]string
	if err := json.Unmarshal(schemaJSON, &schema); err != nil {
		return fmt.Errorf("invalid saved option schema: %w", err)
	}
	for name, choice := range selected {
		allowed, exists := schema[name]
		valid := false
		for _, value := range allowed {
			if value == choice {
				valid = true
				break
			}
		}
		if !exists || !valid {
			return fmt.Errorf("%w: %s has an unsupported choice", ErrInvalidOrderChoice, name)
		}
	}
	return nil
}
