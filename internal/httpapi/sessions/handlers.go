package sessions

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

type SessionService interface {
	ListSessions(context.Context, string) ([]domain.Session, error)
	CreateSession(context.Context, string, service.CreateSessionInput) (domain.Session, error)
	GetSession(context.Context, string, string) (domain.Session, error)
	UpdateSession(context.Context, string, string, domain.SessionChanges) (domain.Session, error)
	OpenSession(context.Context, string, string) (domain.Session, error)
	CloseSession(context.Context, string, string) (domain.Session, error)
}

type Handler struct {
	sessions SessionService
	logger   *slog.Logger
}

func NewHandler(sessions SessionService, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{sessions: sessions, logger: logger}
}

func (h *Handler) RegisterParticipantRoutes(r chi.Router) {
	r.Get("/me", h.GetParticipantSessionContext)
}

func (h *Handler) RegisterAdminRoutes(r chi.Router) {
	r.Get("/sessions", h.ListAdminSessions)
	r.Post("/sessions", h.CreateAdminSession)
	r.Get("/sessions/{sessionID}", h.GetAdminSession)
	r.Patch("/sessions/{sessionID}", h.UpdateAdminSession)
	r.Post("/sessions/{sessionID}/open", h.OpenAdminSession)
	r.Post("/sessions/{sessionID}/close", h.CloseAdminSession)
}

func (h *Handler) GetParticipantSessionContext(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "sessions.GetParticipantSessionContext")
}

func (h *Handler) ListAdminSessions(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := h.tenantID(w, r)
	if !ok {
		return
	}
	result, err := h.sessions.ListSessions(r.Context(), tenantID)
	if err != nil {
		h.writeError(w, err)
		return
	}
	response.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) CreateAdminSession(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := h.tenantID(w, r)
	if !ok {
		return
	}
	var input service.CreateSessionInput
	if !decodeJSON(w, r, &input) {
		return
	}
	result, err := h.sessions.CreateSession(r.Context(), tenantID, input)
	if err != nil {
		h.writeError(w, err)
		return
	}
	w.Header().Set("Location", "/api/admin/sessions/"+result.ID)
	response.WriteJSON(w, http.StatusCreated, result)
}

func (h *Handler) GetAdminSession(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := h.tenantID(w, r)
	if !ok {
		return
	}
	result, err := h.sessions.GetSession(r.Context(), tenantID, chi.URLParam(r, "sessionID"))
	if err != nil {
		h.writeError(w, err)
		return
	}
	response.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) UpdateAdminSession(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := h.tenantID(w, r)
	if !ok {
		return
	}
	var input updateRequest
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.Name.present && input.Name.value == nil || input.Description.present && input.Description.value == nil || input.PublicSlug.present && input.PublicSlug.value == nil {
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", "name, description and publicSlug cannot be null")
		return
	}
	result, err := h.sessions.UpdateSession(r.Context(), tenantID, chi.URLParam(r, "sessionID"), domain.SessionChanges{
		Name: input.Name.value, Description: input.Description.value, PublicSlug: input.PublicSlug.value,
		StartsAt: input.StartsAt.value, SetStartsAt: input.StartsAt.present,
		EndsAt: input.EndsAt.value, SetEndsAt: input.EndsAt.present,
	})
	if err != nil {
		h.writeError(w, err)
		return
	}
	response.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) OpenAdminSession(w http.ResponseWriter, r *http.Request) {
	h.transition(w, r, domain.SessionStateOpen)
}

func (h *Handler) CloseAdminSession(w http.ResponseWriter, r *http.Request) {
	h.transition(w, r, domain.SessionStateClosed)
}

func (h *Handler) transition(w http.ResponseWriter, r *http.Request, next domain.SessionState) {
	tenantID, ok := h.tenantID(w, r)
	if !ok {
		return
	}
	change := h.sessions.CloseSession
	if next == domain.SessionStateOpen {
		change = h.sessions.OpenSession
	}
	result, err := change(r.Context(), tenantID, chi.URLParam(r, "sessionID"))
	if err != nil {
		h.writeError(w, err)
		return
	}
	response.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) tenantID(w http.ResponseWriter, r *http.Request) (string, bool) {
	tenant, ok := admin.TenantFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Admin authentication required")
		return "", false
	}
	if h.sessions == nil {
		h.writeError(w, errors.New("session service is not configured"))
		return "", false
	}
	return tenant.ID, true
}

type field[T any] struct {
	present bool
	value   *T
}

func (f *field[T]) UnmarshalJSON(data []byte) error {
	f.present = true
	return json.Unmarshal(data, &f.value)
}

type updateRequest struct {
	Name        field[string]    `json:"name"`
	Description field[string]    `json:"description"`
	PublicSlug  field[string]    `json:"publicSlug"`
	StartsAt    field[time.Time] `json:"startsAt"`
	EndsAt      field[time.Time] `json:"endsAt"`
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeAPIError(w, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "Content-Type must be application/json")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	// A pointer wrapper distinguishes JSON null from an actual request object.
	if err := decoder.Decode(&target); err != nil || target == nil {
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", "Expected a JSON object with valid session fields and RFC3339 timestamps")
		return false
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", "Expected a single JSON object")
		return false
	}
	return true
}

func (h *Handler) writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrInvalidInput):
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
	case errors.Is(err, service.ErrNotFound):
		writeAPIError(w, http.StatusNotFound, "NOT_FOUND", "Session not found")
	case errors.Is(err, service.ErrConflict):
		writeAPIError(w, http.StatusConflict, "CONFLICT", err.Error())
	default:
		h.logger.Error("session operation failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to process session request")
	}
}

func writeAPIError(w http.ResponseWriter, status int, code, message string) {
	response.WriteJSON(w, status, response.APIError{Error: response.APIErrorBody{Code: code, Message: message}})
}
