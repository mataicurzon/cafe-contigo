package service

import "context"

type OrderService struct{}

func NewOrderService() *OrderService { return &OrderService{} }

type PlaceOrderInput struct {
	SessionID     string
	ParticipantID string
}

type UpdateOrderStatusInput struct {
	SessionID string
	OrderID   string
	Status    string
}

func (s *OrderService) PlaceOrder(ctx context.Context, in PlaceOrderInput) error {
	return ErrNotImplemented
}

func (s *OrderService) UpdateOrderStatus(ctx context.Context, in UpdateOrderStatusInput) error {
	return ErrNotImplemented
}
