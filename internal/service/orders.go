package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

type OrderRepository interface {
	PlaceOrder(context.Context, store.PlaceOrderInput) (store.PlacedOrder, error)
	GetSession(context.Context, string, string) (domain.Session, error)
	GetOrder(context.Context, string, string, string) (domain.Order, error)
	TransitionOrderStatus(context.Context, string, string, string, domain.OrderStatus, domain.OrderStatus) (domain.Order, error)
	ListParticipantOrders(context.Context, string, string, string, bool) ([]domain.Order, error)
	ListSessionOrders(context.Context, string, string, string) ([]domain.QueuedOrder, error)
	ListOrderItems(context.Context, string, string, string) ([]domain.OrderItem, error)
	ListOrderItemsForOrders(context.Context, string, string, []string) ([]domain.OrderItem, error)
}

type OrderService struct{ repository OrderRepository }

func NewOrderService(repository OrderRepository) *OrderService {
	return &OrderService{repository: repository}
}

type PlaceOrderItemInput struct {
	MenuItemID     string          `json:"menuItemID"`
	Quantity       int32           `json:"quantity"`
	Customizations json.RawMessage `json:"customizations"`
}

type PlaceOrderInput struct {
	Identity AuthenticatedParticipant
	Items    []PlaceOrderItemInput
	Note     string
}

type PlaceOrderResult struct {
	Order   PlacedOrderSummary `json:"order"`
	Balance int64              `json:"balance"`
}

type PlacedOrderSummary struct {
	ID            string             `json:"id"`
	Status        domain.OrderStatus `json:"status"`
	TotalAmount   int32              `json:"totalAmount"`
	QueuePosition int32              `json:"queuePosition"`
	PlacedAt      time.Time          `json:"placedAt"`
}

type MyOrder struct {
	ID            string             `json:"id"`
	Status        domain.OrderStatus `json:"status"`
	TotalAmount   int32              `json:"totalAmount"`
	QueuePosition int32              `json:"queuePosition"`
	PlacedAt      time.Time          `json:"placedAt"`
	Items         []MyOrderItem      `json:"items"`
}

type MyOrderItem struct {
	MenuItemName    string          `json:"menuItemName"`
	UnitPriceAmount int32           `json:"unitPriceAmount"`
	Quantity        int32           `json:"quantity"`
	Customizations  json.RawMessage `json:"customizations"`
}

type AdminOrderParticipant struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
}

type AdminOrder struct {
	ID            string                `json:"id"`
	Participant   AdminOrderParticipant `json:"participant"`
	Status        domain.OrderStatus    `json:"status"`
	TotalAmount   int32                 `json:"totalAmount"`
	QueuePosition int32                 `json:"queuePosition"`
	Note          string                `json:"note"`
	PlacedAt      time.Time             `json:"placedAt"`
	InProgressAt  *time.Time            `json:"inProgressAt"`
	ReadyAt       *time.Time            `json:"readyAt"`
	CancelledAt   *time.Time            `json:"cancelledAt"`
	UpdatedAt     time.Time             `json:"updatedAt"`
	Items         []MyOrderItem         `json:"items"`
}

func (s *OrderService) ListAdminOrders(ctx context.Context, tenantID, sessionID, status string) ([]AdminOrder, error) {
	if err := validateSessionID(sessionID); err != nil {
		return nil, err
	}
	switch status {
	case "active", string(domain.OrderStatusPlaced), string(domain.OrderStatusInProgress),
		string(domain.OrderStatusReady), string(domain.OrderStatusCancelled):
	default:
		return nil, invalidInput("status must be active, PLACED, IN_PROGRESS, READY, or CANCELLED")
	}
	if _, err := s.repository.GetSession(ctx, tenantID, sessionID); err != nil {
		return nil, sessionError(err)
	}
	orders, err := s.repository.ListSessionOrders(ctx, tenantID, sessionID, status)
	if err != nil {
		return nil, fmt.Errorf("list admin orders: %w", err)
	}
	orderIDs := make([]string, 0, len(orders))
	for _, order := range orders {
		orderIDs = append(orderIDs, order.ID)
	}
	items, err := s.repository.ListOrderItemsForOrders(ctx, tenantID, sessionID, orderIDs)
	if err != nil {
		return nil, fmt.Errorf("list admin order items: %w", err)
	}
	itemsByOrder := make(map[string][]MyOrderItem, len(orders))
	for _, item := range items {
		itemsByOrder[item.OrderID] = append(itemsByOrder[item.OrderID], MyOrderItem{
			MenuItemName: item.MenuItemName, UnitPriceAmount: item.UnitPriceAmount,
			Quantity: item.Quantity, Customizations: item.Customizations,
		})
	}
	result := make([]AdminOrder, 0, len(orders))
	for _, order := range orders {
		orderItems := itemsByOrder[order.ID]
		if orderItems == nil {
			orderItems = []MyOrderItem{}
		}
		listed := AdminOrder{
			ID:          order.ID,
			Participant: AdminOrderParticipant{ID: order.ParticipantID, DisplayName: order.ParticipantDisplayName},
			Status:      order.Status, TotalAmount: order.TotalAmount,
			QueuePosition: order.QueuePosition, Note: order.Note,
			PlacedAt: order.PlacedAt, InProgressAt: order.InProgressAt, ReadyAt: order.ReadyAt,
			CancelledAt: order.CancelledAt, UpdatedAt: order.UpdatedAt,
			Items: orderItems,
		}
		result = append(result, listed)
	}
	return result, nil
}

func (s *OrderService) ListMyOrders(ctx context.Context, identity AuthenticatedParticipant, activeOnly bool) ([]MyOrder, error) {
	orders, err := s.repository.ListParticipantOrders(ctx, identity.TenantID, identity.SessionID, identity.ParticipantID, activeOnly)
	if err != nil {
		return nil, fmt.Errorf("list participant orders: %w", err)
	}
	result := make([]MyOrder, 0, len(orders))
	for _, order := range orders {
		items, err := s.repository.ListOrderItems(ctx, identity.TenantID, identity.SessionID, order.ID)
		if err != nil {
			return nil, fmt.Errorf("list order items: %w", err)
		}
		listed := MyOrder{
			ID: order.ID, Status: order.Status, TotalAmount: order.TotalAmount,
			QueuePosition: order.QueuePosition, PlacedAt: order.PlacedAt,
			Items: make([]MyOrderItem, 0, len(items)),
		}
		for _, item := range items {
			listed.Items = append(listed.Items, MyOrderItem{
				MenuItemName: item.MenuItemName, UnitPriceAmount: item.UnitPriceAmount,
				Quantity: item.Quantity, Customizations: item.Customizations,
			})
		}
		result = append(result, listed)
	}
	return result, nil
}

type UpdateOrderStatusInput struct {
	TenantID  string
	SessionID string
	OrderID   string
	Status    string
}

func (s *OrderService) PlaceOrder(ctx context.Context, in PlaceOrderInput) (PlaceOrderResult, error) {
	if len(in.Items) == 0 {
		return PlaceOrderResult{}, invalidInput("items must contain at least one item")
	}
	if strings.ContainsRune(in.Note, 0) {
		return PlaceOrderResult{}, invalidInput("note must not contain null characters")
	}
	items := make([]store.PlaceOrderItem, 0, len(in.Items))
	for _, item := range in.Items {
		if err := validateSessionID(item.MenuItemID); err != nil {
			return PlaceOrderResult{}, invalidInput("menuItemID must be a UUID")
		}
		if item.Quantity <= 0 {
			return PlaceOrderResult{}, invalidInput("quantity must be a positive integer")
		}
		choices := map[string]string{}
		if len(item.Customizations) > 0 {
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(item.Customizations, &fields); err != nil || fields == nil {
				return PlaceOrderResult{}, invalidInput("customizations must be an object of string choices")
			}
			for name, raw := range fields {
				if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
					return PlaceOrderResult{}, invalidInput("customization choices must be strings")
				}
				var choice string
				if err := json.Unmarshal(raw, &choice); err != nil {
					return PlaceOrderResult{}, invalidInput("customization choices must be strings")
				}
				choices[name] = choice
			}
		}
		items = append(items, store.PlaceOrderItem{MenuItemID: item.MenuItemID, Quantity: item.Quantity, Customizations: choices})
	}
	placed, err := s.repository.PlaceOrder(ctx, store.PlaceOrderInput{
		TenantID: in.Identity.TenantID, SessionID: in.Identity.SessionID,
		ParticipantID: in.Identity.ParticipantID, Items: items, Note: in.Note,
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			return PlaceOrderResult{}, ErrNotFound
		case errors.Is(err, store.ErrSessionNotOpen):
			return PlaceOrderResult{}, fmt.Errorf("%w: session is not open", ErrConflict)
		case errors.Is(err, store.ErrInsufficientBalance):
			return PlaceOrderResult{}, ErrInsufficientBalance
		case errors.Is(err, store.ErrOrderRule):
			return PlaceOrderResult{}, fmt.Errorf("%w: %v", ErrRuleViolation, err)
		case errors.Is(err, store.ErrInvalidOrderChoice):
			return PlaceOrderResult{}, invalidInput(err.Error())
		default:
			return PlaceOrderResult{}, err
		}
	}
	return PlaceOrderResult{Order: PlacedOrderSummary{
		ID: placed.Order.ID, Status: placed.Order.Status,
		TotalAmount: placed.Order.TotalAmount, QueuePosition: placed.Order.QueuePosition,
		PlacedAt: placed.Order.PlacedAt,
	}, Balance: placed.Balance}, nil
}

func (s *OrderService) UpdateOrderStatus(ctx context.Context, in UpdateOrderStatusInput) (domain.Order, error) {
	if err := validateSessionID(in.SessionID); err != nil {
		return domain.Order{}, err
	}
	if !sessionIDPattern.MatchString(in.OrderID) {
		return domain.Order{}, invalidInput("orderID must be a UUID")
	}
	next := domain.OrderStatus(in.Status)
	switch next {
	case domain.OrderStatusPlaced, domain.OrderStatusInProgress, domain.OrderStatusReady, domain.OrderStatusCancelled:
	default:
		return domain.Order{}, invalidInput("status must be PLACED, IN_PROGRESS, READY, or CANCELLED")
	}
	if _, err := s.repository.GetSession(ctx, in.TenantID, in.SessionID); err != nil {
		return domain.Order{}, sessionError(err)
	}
	current, err := s.repository.GetOrder(ctx, in.TenantID, in.SessionID, in.OrderID)
	if err != nil {
		return domain.Order{}, sessionError(err)
	}
	if !canTransitionOrderStatus(current.Status, next) {
		return domain.Order{}, fmt.Errorf("%w: order cannot transition from %s to %s", ErrConflict, current.Status, next)
	}
	updated, err := s.repository.TransitionOrderStatus(ctx, in.TenantID, in.SessionID, in.OrderID, current.Status, next)
	if errors.Is(err, store.ErrOrderStatusConflict) {
		return domain.Order{}, fmt.Errorf("%w: order status changed; refresh and try again", ErrConflict)
	}
	return updated, sessionError(err)
}

func canTransitionOrderStatus(current, next domain.OrderStatus) bool {
	return current == domain.OrderStatusPlaced && (next == domain.OrderStatusInProgress || next == domain.OrderStatusCancelled) ||
		current == domain.OrderStatusInProgress && (next == domain.OrderStatusReady || next == domain.OrderStatusCancelled)
}
