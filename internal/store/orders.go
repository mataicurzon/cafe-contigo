package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
)

var ErrOrderStatusConflict = errors.New("order status changed or transition is not allowed")

type InsertOrderInput struct {
	TenantID      string
	SessionID     string
	ParticipantID string
	TotalAmount   int32
	QueuePosition int32
	Note          string
}

func (s *Store) InsertOrder(ctx context.Context, in InsertOrderInput) (domain.Order, error) {
	tenant, session, err := sessionIDs(in.TenantID, in.SessionID)
	if err != nil {
		return domain.Order{}, err
	}
	participant, err := sessionUUID(in.ParticipantID)
	if err != nil {
		return domain.Order{}, err
	}
	row, err := s.Queries.InsertOrder(ctx, database.InsertOrderParams{
		TenantID: tenant, SessionID: session, ParticipantID: participant,
		TotalAmount: in.TotalAmount, QueuePosition: in.QueuePosition, Note: in.Note,
	})
	return orderFromRow(row), orderStoreError(err)
}

type InsertOrderItemInput struct {
	TenantID        string
	SessionID       string
	OrderID         string
	MenuItemID      string
	Quantity        int32
	Customizations  json.RawMessage
	MenuItemName    string
	UnitPriceAmount int32
}

func (s *Store) InsertOrderItem(ctx context.Context, in InsertOrderItemInput) (domain.OrderItem, error) {
	tenant, session, err := sessionIDs(in.TenantID, in.SessionID)
	if err != nil {
		return domain.OrderItem{}, err
	}
	orderID, err := sessionUUID(in.OrderID)
	if err != nil {
		return domain.OrderItem{}, err
	}
	menuItemID, err := sessionUUID(in.MenuItemID)
	if err != nil {
		return domain.OrderItem{}, err
	}
	customizations, err := menuJSONObject(in.Customizations)
	if err != nil {
		return domain.OrderItem{}, err
	}
	row, err := s.Queries.InsertOrderItem(ctx, database.InsertOrderItemParams{
		TenantID: tenant, SessionID: session, OrderID: orderID, MenuItemID: menuItemID,
		Quantity: in.Quantity, Customizations: customizations, MenuItemName: in.MenuItemName,
		UnitPriceAmount: in.UnitPriceAmount,
	})
	return orderItemFromRow(row), orderStoreError(err)
}

type OrderSpend struct {
	ID     string
	Amount int32
}

func (s *Store) InsertOrderSpend(ctx context.Context, tenantID, sessionID, participantID, orderID string) (OrderSpend, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return OrderSpend{}, err
	}
	participant, err := sessionUUID(participantID)
	if err != nil {
		return OrderSpend{}, err
	}
	order, err := sessionUUID(orderID)
	if err != nil {
		return OrderSpend{}, err
	}
	row, err := s.Queries.InsertOrderSpend(ctx, database.InsertOrderSpendParams{
		TenantID: tenant, SessionID: session, ParticipantID: participant, ID: order,
	})
	return OrderSpend{ID: row.ID.String(), Amount: row.Amount}, orderStoreError(err)
}

func (s *Store) ListParticipantOrders(ctx context.Context, tenantID, sessionID, participantID string, activeOnly bool) ([]domain.Order, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return nil, err
	}
	participant, err := sessionUUID(participantID)
	if err != nil {
		return nil, err
	}
	rows, err := s.Queries.ListParticipantOrders(ctx, database.ListParticipantOrdersParams{
		TenantID: tenant, SessionID: session, ParticipantID: participant, Active: activeOnly,
	})
	if err != nil {
		return nil, err
	}
	result := make([]domain.Order, 0, len(rows))
	for _, row := range rows {
		result = append(result, orderFromRow(row))
	}
	return result, nil
}

func (s *Store) GetOrder(ctx context.Context, tenantID, sessionID, orderID string) (domain.Order, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return domain.Order{}, err
	}
	order, err := sessionUUID(orderID)
	if err != nil {
		return domain.Order{}, err
	}
	row, err := s.Queries.GetOrder(ctx, database.GetOrderParams{TenantID: tenant, SessionID: session, ID: order})
	return orderFromRow(row), orderStoreError(err)
}

// TransitionOrderStatus is a compare-and-swap so stale queue actions cannot
// overwrite a status written by another admin. The SQL also guards legal pairs.
func (s *Store) TransitionOrderStatus(ctx context.Context, tenantID, sessionID, orderID string, expected, next domain.OrderStatus) (domain.Order, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return domain.Order{}, err
	}
	order, err := sessionUUID(orderID)
	if err != nil {
		return domain.Order{}, err
	}
	row, err := s.Queries.TransitionOrderStatus(ctx, database.TransitionOrderStatusParams{
		TenantID: tenant, SessionID: session, ID: order,
		ExpectedStatus: string(expected), NextStatus: string(next),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// A scoped lookup keeps missing/foreign orders indistinguishable while
		// reporting stale or illegal actions on an owned order as conflicts.
		if _, lookupErr := s.GetOrder(ctx, tenantID, sessionID, orderID); lookupErr != nil {
			return domain.Order{}, lookupErr
		}
		return domain.Order{}, ErrOrderStatusConflict
	}
	return orderFromRow(row), orderStoreError(err)
}

func (s *Store) ListOrderItems(ctx context.Context, tenantID, sessionID, orderID string) ([]domain.OrderItem, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return nil, err
	}
	order, err := sessionUUID(orderID)
	if err != nil {
		return nil, err
	}
	rows, err := s.Queries.ListOrderItems(ctx, database.ListOrderItemsParams{
		TenantID: tenant, SessionID: session, OrderID: order,
	})
	if err != nil {
		return nil, err
	}
	result := make([]domain.OrderItem, 0, len(rows))
	for _, row := range rows {
		result = append(result, orderItemFromRow(row))
	}
	return result, nil
}

func (s *Store) ListOrderItemsForOrders(ctx context.Context, tenantID, sessionID string, orderIDs []string) ([]domain.OrderItem, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return nil, err
	}
	if len(orderIDs) == 0 {
		return []domain.OrderItem{}, nil
	}
	ids := make([]pgtype.UUID, 0, len(orderIDs))
	for _, orderID := range orderIDs {
		id, err := sessionUUID(orderID)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	rows, err := s.Queries.ListOrderItemsForOrders(ctx, database.ListOrderItemsForOrdersParams{
		TenantID: tenant, SessionID: session, OrderIds: ids,
	})
	if err != nil {
		return nil, err
	}
	result := make([]domain.OrderItem, 0, len(rows))
	for _, row := range rows {
		result = append(result, orderItemFromRow(row))
	}
	return result, nil
}

func (s *Store) CountActiveParticipantOrders(ctx context.Context, tenantID, sessionID, participantID string) (int64, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return 0, err
	}
	participant, err := sessionUUID(participantID)
	if err != nil {
		return 0, err
	}
	return s.Queries.CountActiveParticipantOrders(ctx, database.CountActiveParticipantOrdersParams{
		TenantID: tenant, SessionID: session, ParticipantID: participant,
	})
}

func (s *Store) ListActiveSessionOrders(ctx context.Context, tenantID, sessionID string) ([]domain.QueuedOrder, error) {
	return s.ListSessionOrders(ctx, tenantID, sessionID, "active")
}

func (s *Store) ListSessionOrders(ctx context.Context, tenantID, sessionID, status string) ([]domain.QueuedOrder, error) {
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return nil, err
	}
	rows, err := s.Queries.ListSessionOrders(ctx, database.ListSessionOrdersParams{
		TenantID: tenant, SessionID: session, Status: status,
	})
	if err != nil {
		return nil, err
	}
	result := make([]domain.QueuedOrder, 0, len(rows))
	for _, row := range rows {
		result = append(result, domain.QueuedOrder{
			Order: domain.Order{
				ID: row.ID.String(), ParticipantID: row.ParticipantID.String(),
				Status: domain.OrderStatus(row.Status), TotalAmount: row.TotalAmount,
				QueuePosition: row.QueuePosition, Note: row.Note,
				PlacedAt: row.PlacedAt.Time.UTC(), UpdatedAt: row.UpdatedAt.Time.UTC(),
				InProgressAt: nullableTime(row.InProgressAt), ReadyAt: nullableTime(row.ReadyAt),
				CancelledAt: nullableTime(row.CancelledAt),
			},
			ParticipantDisplayName: row.ParticipantDisplayName,
		})
	}
	return result, nil
}

func orderStoreError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func orderFromRow(row database.Order) domain.Order {
	return domain.Order{
		ID: row.ID.String(), ParticipantID: row.ParticipantID.String(), Status: domain.OrderStatus(row.Status),
		TotalAmount: row.TotalAmount, QueuePosition: row.QueuePosition, Note: row.Note,
		PlacedAt: row.PlacedAt.Time.UTC(), UpdatedAt: row.UpdatedAt.Time.UTC(),
		InProgressAt: nullableTime(row.InProgressAt), ReadyAt: nullableTime(row.ReadyAt),
		CancelledAt: nullableTime(row.CancelledAt),
	}
}

func orderItemFromRow(row database.OrderItem) domain.OrderItem {
	return domain.OrderItem{
		ID: row.ID.String(), OrderID: row.OrderID.String(), MenuItemID: row.MenuItemID.String(),
		MenuItemName: row.MenuItemName, UnitPriceAmount: row.UnitPriceAmount,
		Quantity: row.Quantity, Customizations: row.Customizations,
	}
}
