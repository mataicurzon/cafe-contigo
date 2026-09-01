package orders

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
)

type Handler struct{}

func NewHandler() *Handler { return &Handler{} }

func (h *Handler) RegisterParticipantRoutes(r chi.Router) {
	r.Post("/orders", h.PlaceOrder)
	r.Get("/orders/mine", h.ListMyOrders)
}

func (h *Handler) RegisterAdminRoutes(r chi.Router) {
	r.Get("/sessions/{sessionID}/orders", h.ListAdminOrders)
	r.Patch("/sessions/{sessionID}/orders/{orderID}/status", h.UpdateAdminOrderStatus)
}

func (h *Handler) PlaceOrder(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "orders.PlaceOrder")
}

func (h *Handler) ListMyOrders(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "orders.ListMyOrders")
}

func (h *Handler) ListAdminOrders(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "orders.ListAdminOrders")
}

func (h *Handler) UpdateAdminOrderStatus(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "orders.UpdateAdminOrderStatus")
}
