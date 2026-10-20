package participants

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

type AdminParticipantService interface {
	ListAdminParticipants(context.Context, string, string) ([]domain.ParticipantSummary, error)
	CreateAdminParticipant(context.Context, string, string, string) (domain.ParticipantRecord, error)
	RenameAdminParticipant(context.Context, string, string, string, string) (domain.ParticipantRecord, error)
	SetAdminParticipantActive(context.Context, string, string, string, bool) (domain.ParticipantRecord, error)
	CreateLedgerAdjustment(context.Context, service.LedgerAdjustmentInput) (service.LedgerAdjustmentResult, error)
	ListAdminParticipantLedger(context.Context, string, string, string) ([]service.LedgerAdjustmentEntry, error)
	ListAdminParticipantChallengeResponses(context.Context, string, string, string) ([]domain.ParticipantChallengeResponses, error)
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
	r.Post("/sessions/{sessionID}/participants", h.CreateAdminParticipant)
	r.Patch("/sessions/{sessionID}/participants/{participantID}", h.RenameAdminParticipant)
	r.Post("/sessions/{sessionID}/participants/{participantID}/deactivate", h.DeactivateAdminParticipant)
	r.Post("/sessions/{sessionID}/participants/{participantID}/reactivate", h.ReactivateAdminParticipant)
	r.Post("/sessions/{sessionID}/participants/{participantID}/ledger-adjustments", h.CreateAdminLedgerAdjustment)
	r.Get("/sessions/{sessionID}/participants/{participantID}/ledger-adjustments", h.ListAdminParticipantLedger)
	r.Get("/sessions/{sessionID}/participants/{participantID}/challenge-responses", h.ListAdminParticipantChallengeResponses)
}

func (h *Handler) ListAdminParticipantChallengeResponses(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	tenantID, ok := h.adminTenantID(w, r)
	if !ok {
		return
	}
	result, err := h.service.ListAdminParticipantChallengeResponses(r.Context(), tenantID,
		chi.URLParam(r, "sessionID"), chi.URLParam(r, "participantID"))
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidInput):
			h.writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		case errors.Is(err, service.ErrNotFound):
			h.writeAPIError(w, http.StatusNotFound, "NOT_FOUND", "Participant or session not found")
		default:
			h.logger.Error("admin challenge responses failed", "error", err)
			h.writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to list challenge responses")
		}
		return
	}
	response.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) ListAdminParticipantLedger(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := h.adminTenantID(w, r)
	if !ok {
		return
	}
	entries, err := h.service.ListAdminParticipantLedger(r.Context(), tenantID,
		chi.URLParam(r, "sessionID"), chi.URLParam(r, "participantID"))
	if err != nil {
		h.writeMutationError(w, err)
		return
	}
	response.WriteJSON(w, http.StatusOK, entries)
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
	tenantID, ok := h.adminTenantID(w, r)
	if !ok {
		return
	}
	var input struct {
		Amount *int64  `json:"amount"`
		Note   *string `json:"note"`
	}
	if !decodeParticipantJSON(w, r, &input, "amount and note") {
		return
	}
	if input.Amount == nil || input.Note == nil {
		h.writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", "amount and note are required")
		return
	}
	result, err := h.service.CreateLedgerAdjustment(r.Context(), service.LedgerAdjustmentInput{
		TenantID: tenantID, SessionID: chi.URLParam(r, "sessionID"),
		ParticipantID: chi.URLParam(r, "participantID"), Amount: *input.Amount, Note: *input.Note,
	})
	if err != nil {
		h.writeMutationError(w, err)
		return
	}
	response.WriteJSON(w, http.StatusCreated, result)
}

func (h *Handler) CreateAdminParticipant(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := h.adminTenantID(w, r)
	if !ok {
		return
	}
	var input struct {
		DisplayName string `json:"displayName"`
	}
	if !decodeParticipantJSON(w, r, &input, "displayName") {
		return
	}
	result, err := h.service.CreateAdminParticipant(r.Context(), tenantID, chi.URLParam(r, "sessionID"), input.DisplayName)
	if err != nil {
		h.writeMutationError(w, err)
		return
	}
	response.WriteJSON(w, http.StatusCreated, result)
}

func (h *Handler) RenameAdminParticipant(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := h.adminTenantID(w, r)
	if !ok {
		return
	}
	var input struct {
		DisplayName string `json:"displayName"`
	}
	if !decodeParticipantJSON(w, r, &input, "displayName") {
		return
	}
	result, err := h.service.RenameAdminParticipant(r.Context(), tenantID,
		chi.URLParam(r, "sessionID"), chi.URLParam(r, "participantID"), input.DisplayName)
	if err != nil {
		h.writeMutationError(w, err)
		return
	}
	response.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) DeactivateAdminParticipant(w http.ResponseWriter, r *http.Request) {
	h.setAdminParticipantActive(w, r, false)
}

func (h *Handler) ReactivateAdminParticipant(w http.ResponseWriter, r *http.Request) {
	h.setAdminParticipantActive(w, r, true)
}

func (h *Handler) setAdminParticipantActive(w http.ResponseWriter, r *http.Request, active bool) {
	tenantID, ok := h.adminTenantID(w, r)
	if !ok {
		return
	}
	result, err := h.service.SetAdminParticipantActive(r.Context(), tenantID,
		chi.URLParam(r, "sessionID"), chi.URLParam(r, "participantID"), active)
	if err != nil {
		h.writeMutationError(w, err)
		return
	}
	response.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) adminTenantID(w http.ResponseWriter, r *http.Request) (string, bool) {
	tenant, ok := admin.TenantFromContext(r.Context())
	if !ok {
		h.writeAPIError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Admin authentication required")
		return "", false
	}
	if h.service == nil {
		h.logger.Error("admin participants failed", "error", "participant service is not configured")
		h.writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to manage participants")
		return "", false
	}
	return tenant.ID, true
}

func decodeParticipantJSON(w http.ResponseWriter, r *http.Request, target any, fields string) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		response.WriteJSON(w, http.StatusUnsupportedMediaType, response.APIError{Error: response.APIErrorBody{
			Code: "UNSUPPORTED_MEDIA_TYPE", Message: "Content-Type must be application/json",
		}})
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		response.WriteJSON(w, http.StatusBadRequest, response.APIError{Error: response.APIErrorBody{
			Code: "INVALID_REQUEST", Message: "Expected a JSON object with " + fields,
		}})
		return false
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		response.WriteJSON(w, http.StatusBadRequest, response.APIError{Error: response.APIErrorBody{
			Code: "INVALID_REQUEST", Message: "Expected a single JSON object",
		}})
		return false
	}
	return true
}

func (h *Handler) writeMutationError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrInvalidInput):
		h.writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
	case errors.Is(err, service.ErrNotFound):
		h.writeAPIError(w, http.StatusNotFound, "NOT_FOUND", "Participant or session not found")
	case errors.Is(err, service.ErrConflict):
		h.writeAPIError(w, http.StatusConflict, "CONFLICT", err.Error())
	case errors.Is(err, service.ErrInsufficientBalance):
		h.writeAPIError(w, http.StatusUnprocessableEntity, "INSUFFICIENT_BALANCE", "Adjustment would make the balance negative")
	case errors.Is(err, service.ErrRuleViolation):
		h.writeAPIError(w, http.StatusUnprocessableEntity, "RULE_VIOLATION", err.Error())
	default:
		h.logger.Error("admin participant mutation failed", "error", err)
		h.writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to manage participant")
	}
}

func (h *Handler) writeAPIError(w http.ResponseWriter, status int, code, message string) {
	response.WriteJSON(w, status, response.APIError{Error: response.APIErrorBody{Code: code, Message: message}})
}
