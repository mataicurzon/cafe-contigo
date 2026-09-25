package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
)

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
	tenant, session, err := sessionIDs(tenantID, sessionID)
	if err != nil {
		return nil, err
	}
	rows, err := s.Queries.ListActiveSessionOrders(ctx, database.ListActiveSessionOrdersParams{
		TenantID: tenant, SessionID: session,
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
	}
}

func orderItemFromRow(row database.OrderItem) domain.OrderItem {
	return domain.OrderItem{
		ID: row.ID.String(), OrderID: row.OrderID.String(), MenuItemID: row.MenuItemID.String(),
		MenuItemName: row.MenuItemName, UnitPriceAmount: row.UnitPriceAmount,
		Quantity: row.Quantity, Customizations: row.Customizations,
	}
}
