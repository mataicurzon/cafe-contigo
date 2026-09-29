package orders

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/participants"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

type OrderService interface {
	PlaceOrder(context.Context, service.PlaceOrderInput) (service.PlaceOrderResult, error)
	ListMyOrders(context.Context, service.AuthenticatedParticipant, bool) ([]service.MyOrder, error)
	ListAdminOrders(context.Context, string, string, string) ([]service.AdminOrder, error)
	UpdateOrderStatus(context.Context, service.UpdateOrderStatusInput) (domain.Order, error)
}

type Handler struct {
	service OrderService
	logger  *slog.Logger
}

func NewHandler(orderService OrderService, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{service: orderService, logger: logger}
}

func (h *Handler) RegisterParticipantRoutes(r chi.Router) {
	r.Post("/orders", h.PlaceOrder)
	r.Get("/orders/mine", h.ListMyOrders)
}

func (h *Handler) RegisterAdminRoutes(r chi.Router) {
	r.Get("/sessions/{sessionID}/orders", h.ListAdminOrders)
	r.Patch("/sessions/{sessionID}/orders/{orderID}/status", h.UpdateAdminOrderStatus)
}

func (h *Handler) PlaceOrder(w http.ResponseWriter, r *http.Request) {
	identity, ok := participants.IdentityFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Invalid participant token")
		return
	}
	if h.service == nil {
		h.writeError(w, errors.New("order service is not configured"))
		return
	}
	var input struct {
		Items []service.PlaceOrderItemInput `json:"items"`
		Note  json.RawMessage               `json:"note"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	var note string
	if len(input.Note) > 0 {
		if bytes.Equal(bytes.TrimSpace(input.Note), []byte("null")) || json.Unmarshal(input.Note, &note) != nil {
			writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", "note must be a string")
			return
		}
	}
	placed, err := h.service.PlaceOrder(r.Context(), service.PlaceOrderInput{
		Identity: identity, Items: input.Items, Note: note,
	})
	if err != nil {
		h.writeError(w, err)
		return
	}
	response.WriteJSON(w, http.StatusCreated, placed)
}

func (h *Handler) ListMyOrders(w http.ResponseWriter, r *http.Request) {
	identity, ok := participants.IdentityFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Invalid participant token")
		return
	}
	if h.service == nil {
		h.logger.Error("list participant orders failed", "error", "order service is not configured")
		writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to list orders")
		return
	}
	activeOnly := false
	if values, exists := r.URL.Query()["active"]; exists {
		if len(values) != 1 || len(values[0]) == 0 || strings.ToLower(values[0]) != "true" && strings.ToLower(values[0]) != "false" {
			writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", "active must be true or false")
			return
		}
		activeOnly = strings.EqualFold(values[0], "true")
	}
	result, err := h.service.ListMyOrders(r.Context(), identity, activeOnly)
	if err != nil {
		h.logger.Error("list participant orders failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to list orders")
		return
	}
	response.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) ListAdminOrders(w http.ResponseWriter, r *http.Request) {
	tenant, ok := admin.TenantFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Admin authentication required")
		return
	}
	if h.service == nil {
		h.logger.Error("admin orders failed", "error", "order service is not configured")
		writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to list orders")
		return
	}
	status := "active"
	if values, exists := r.URL.Query()["status"]; exists {
		if len(values) != 1 || values[0] == "" {
			writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", "status must be a single non-empty value")
			return
		}
		status = values[0]
	}
	orders, err := h.service.ListAdminOrders(r.Context(), tenant.ID, chi.URLParam(r, "sessionID"), status)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidInput):
			writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		case errors.Is(err, service.ErrNotFound):
			writeAPIError(w, http.StatusNotFound, "NOT_FOUND", "Session not found")
		default:
			h.logger.Error("admin orders failed", "error", err)
			writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to list orders")
		}
		return
	}
	response.WriteJSON(w, http.StatusOK, orders)
}

func (h *Handler) UpdateAdminOrderStatus(w http.ResponseWriter, r *http.Request) {
	tenant, ok := admin.TenantFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Admin authentication required")
		return
	}
	if h.service == nil {
		h.logger.Error("admin order status failed", "error", "order service is not configured")
		writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to update order")
		return
	}
	var input struct {
		Status string `json:"status"`
		Refund bool   `json:"refund"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.Refund {
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", "refund is not supported")
		return
	}
	order, err := h.service.UpdateOrderStatus(r.Context(), service.UpdateOrderStatusInput{
		TenantID: tenant.ID, SessionID: chi.URLParam(r, "sessionID"),
		OrderID: chi.URLParam(r, "orderID"), Status: input.Status,
	})
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidInput):
			writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		case errors.Is(err, service.ErrNotFound):
			writeAPIError(w, http.StatusNotFound, "NOT_FOUND", "Order or session not found")
		case errors.Is(err, service.ErrConflict):
			writeAPIError(w, http.StatusConflict, "CONFLICT", err.Error())
		default:
			h.logger.Error("admin order status failed", "error", err)
			writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to update order")
		}
		return
	}
	response.WriteJSON(w, http.StatusOK, order)
}

func (h *Handler) writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrInvalidInput):
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
	case errors.Is(err, service.ErrNotFound):
		writeAPIError(w, http.StatusNotFound, "NOT_FOUND", "Menu item or session not found")
	case errors.Is(err, service.ErrConflict):
		writeAPIError(w, http.StatusConflict, "CONFLICT", err.Error())
	case errors.Is(err, service.ErrInsufficientBalance):
		writeAPIError(w, http.StatusUnprocessableEntity, "INSUFFICIENT_BALANCE", "Insufficient balance for this order")
	case errors.Is(err, service.ErrRuleViolation):
		writeAPIError(w, http.StatusUnprocessableEntity, "RULE_VIOLATION", err.Error())
	default:
		h.logger.Error("order placement failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to place order")
	}
}

func writeAPIError(w http.ResponseWriter, status int, code, message string) {
	response.WriteJSON(w, status, response.APIError{Error: response.APIErrorBody{Code: code, Message: message}})
}
