package public

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

type SessionService interface {
	GetPublicSession(context.Context, string) (domain.PublicSession, error)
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

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Get("/sessions/{publicSlug}", h.GetPublicSession)
	r.Post("/sessions/{publicSlug}/participants", h.JoinOrResumeParticipant)
}

func (h *Handler) GetPublicSession(w http.ResponseWriter, r *http.Request) {
	if h.sessions == nil {
		h.logger.Error("public session lookup failed", "error", "session service is not configured")
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to look up session")
		return
	}
	session, err := h.sessions.GetPublicSession(r.Context(), chi.URLParam(r, "publicSlug"))
	if errors.Is(err, service.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Session not found")
		return
	}
	if err != nil {
		h.logger.Error("public session lookup failed", "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to look up session")
		return
	}
	response.WriteJSON(w, http.StatusOK, session)
}

func (h *Handler) JoinOrResumeParticipant(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "public.JoinOrResumeParticipant")
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	response.WriteJSON(w, status, response.APIError{
		Error: response.APIErrorBody{Code: code, Message: message},
	})
}
