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

type UpdateOrderStatusInput struct {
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

func (s *OrderService) UpdateOrderStatus(ctx context.Context, in UpdateOrderStatusInput) error {
	return ErrNotImplemented
}
