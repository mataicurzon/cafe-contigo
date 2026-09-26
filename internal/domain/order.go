package domain

import (
	"encoding/json"
	"time"
)

type OrderStatus string

const (
	OrderStatusPlaced     OrderStatus = "PLACED"
	OrderStatusInProgress OrderStatus = "IN_PROGRESS"
	OrderStatusReady      OrderStatus = "READY"
	OrderStatusCancelled  OrderStatus = "CANCELLED"
)

type Order struct {
	ID            string      `json:"id"`
	ParticipantID string      `json:"participantID"`
	Status        OrderStatus `json:"status"`
	TotalAmount   int32       `json:"totalAmount"`
	QueuePosition int32       `json:"queuePosition"`
	Note          string      `json:"note"`
	PlacedAt      time.Time   `json:"placedAt"`
	InProgressAt  *time.Time  `json:"inProgressAt"`
	ReadyAt       *time.Time  `json:"readyAt"`
	CancelledAt   *time.Time  `json:"cancelledAt"`
	UpdatedAt     time.Time   `json:"updatedAt"`
}

type OrderItem struct {
	ID              string          `json:"id"`
	OrderID         string          `json:"orderID"`
	MenuItemID      string          `json:"menuItemID"`
	MenuItemName    string          `json:"menuItemName"`
	UnitPriceAmount int32           `json:"unitPriceAmount"`
	Quantity        int32           `json:"quantity"`
	Customizations  json.RawMessage `json:"customizations"`
}

type QueuedOrder struct {
	Order
	ParticipantDisplayName string `json:"participantDisplayName"`
}
