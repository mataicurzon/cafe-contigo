package participants

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

type AdminParticipantService interface {
	ListAdminParticipants(context.Context, string, string) ([]domain.ParticipantSummary, error)
}

type Handler struct {
	service AdminParticipantService
	logger  *slog.Logger
}

func NewHandler(service AdminParticipantService, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{service: service, logger: logger}
}

func (h *Handler) RegisterAdminRoutes(r chi.Router) {
	r.Get("/sessions/{sessionID}/participants", h.ListAdminParticipants)
	r.Post("/sessions/{sessionID}/participants/{participantID}/ledger-adjustments", h.CreateAdminLedgerAdjustment)
}

func (h *Handler) ListAdminParticipants(w http.ResponseWriter, r *http.Request) {
	tenant, ok := admin.TenantFromContext(r.Context())
	if !ok {
		response.WriteJSON(w, http.StatusUnauthorized, response.APIError{
			Error: response.APIErrorBody{Code: "UNAUTHENTICATED", Message: "Admin authentication required"},
		})
		return
	}
	if h.service == nil {
		h.logger.Error("admin participants failed", "error", "participant service is not configured")
		response.WriteJSON(w, http.StatusInternalServerError, response.APIError{
			Error: response.APIErrorBody{Code: "INTERNAL_ERROR", Message: "Unable to list participants"},
		})
		return
	}
	result, err := h.service.ListAdminParticipants(r.Context(), tenant.ID, chi.URLParam(r, "sessionID"))
	if err != nil {
		status, code, message := http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to list participants"
		switch {
		case errors.Is(err, service.ErrInvalidInput):
			status, code, message = http.StatusBadRequest, "INVALID_REQUEST", err.Error()
		case errors.Is(err, service.ErrNotFound):
			status, code, message = http.StatusNotFound, "NOT_FOUND", "Session not found"
		default:
			h.logger.Error("admin participants failed", "error", err)
		}
		response.WriteJSON(w, status, response.APIError{Error: response.APIErrorBody{Code: code, Message: message}})
		return
	}
	response.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) CreateAdminLedgerAdjustment(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "participants.CreateAdminLedgerAdjustment")
}
