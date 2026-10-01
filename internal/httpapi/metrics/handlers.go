package metrics

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/participants"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

type MetricService interface {
	GetMetrics(context.Context, string, string) (service.SessionMetrics, error)
}

type Handler struct {
	service MetricService
	logger  *slog.Logger
}

func NewHandler(metricService MetricService, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{service: metricService, logger: logger}
}

func (h *Handler) RegisterParticipantRoutes(r chi.Router) {
	r.Get("/metrics", h.GetSessionMetrics)
}

func (h *Handler) RegisterAdminRoutes(r chi.Router) {
	r.Get("/sessions/{sessionID}/metrics", h.GetAdminSessionMetrics)
}

func (h *Handler) GetSessionMetrics(w http.ResponseWriter, r *http.Request) {
	identity, ok := participants.IdentityFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Invalid participant token")
		return
	}
	h.writeMetrics(w, r, identity.TenantID, identity.SessionID)
}

func (h *Handler) GetAdminSessionMetrics(w http.ResponseWriter, r *http.Request) {
	tenant, ok := admin.TenantFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Admin authentication required")
		return
	}
	h.writeMetrics(w, r, tenant.ID, chi.URLParam(r, "sessionID"))
}

func (h *Handler) writeMetrics(w http.ResponseWriter, r *http.Request, tenantID, sessionID string) {
	if h.service == nil {
		h.logger.Error("get session metrics failed", "error", "metrics service is not configured")
		writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to load session metrics")
		return
	}
	metrics, err := h.service.GetMetrics(r.Context(), tenantID, sessionID)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidInput):
			writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		case errors.Is(err, service.ErrNotFound):
			writeAPIError(w, http.StatusNotFound, "NOT_FOUND", "Session not found")
		default:
			h.logger.Error("get session metrics failed", "error", err)
			writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to load session metrics")
		}
		return
	}
	response.WriteJSON(w, http.StatusOK, metrics)
}

func writeAPIError(w http.ResponseWriter, status int, code, message string) {
	response.WriteJSON(w, status, response.APIError{Error: response.APIErrorBody{Code: code, Message: message}})
}
