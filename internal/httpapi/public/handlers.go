package public

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

type SessionService interface {
	GetPublicSession(context.Context, string) (domain.PublicSession, error)
}

type ParticipantService interface {
	JoinOrResumeParticipant(context.Context, service.JoinOrResumeParticipantInput) (service.JoinOrResumeParticipantResult, error)
}

const ParticipantCookieLifetime = 30 * 24 * time.Hour

// ParticipantCookieName lets each browser retain an identity per session.
func ParticipantCookieName(sessionID string) string { return "cafe_participant_" + sessionID }

type Handler struct {
	sessions      SessionService
	participants  ParticipantService
	secureCookies bool
	logger        *slog.Logger
}

func NewHandler(sessions SessionService, participants ParticipantService, secureCookies bool, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{sessions: sessions, participants: participants, secureCookies: secureCookies, logger: logger}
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
	w.Header().Set("Cache-Control", "no-store")
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "Content-Type must be application/json")
		return
	}
	var input struct {
		DisplayName string `json:"displayName"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "Expected a JSON object with displayName")
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "Expected a single JSON object")
		return
	}
	if h.sessions == nil || h.participants == nil {
		h.logger.Error("participant join failed", "error", "participant join is not configured")
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to join session")
		return
	}
	slug := chi.URLParam(r, "publicSlug")
	session, err := h.sessions.GetPublicSession(r.Context(), slug)
	if err != nil {
		h.writeJoinError(w, err)
		return
	}
	var existingToken string
	if cookie, err := r.Cookie(ParticipantCookieName(session.ID)); err == nil {
		existingToken = cookie.Value
	}
	result, err := h.participants.JoinOrResumeParticipant(r.Context(), service.JoinOrResumeParticipantInput{
		PublicSlug: slug, DisplayName: input.DisplayName, ExistingToken: existingToken,
	})
	if err != nil {
		h.writeJoinError(w, err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: ParticipantCookieName(result.Session.ID), Value: result.Token, Path: "/api",
		MaxAge: int(ParticipantCookieLifetime.Seconds()), HttpOnly: true,
		Secure: h.secureCookies, SameSite: http.SameSiteLaxMode,
	})
	status := http.StatusOK
	if result.Created {
		status = http.StatusCreated
	}
	response.WriteJSON(w, status, result)
}

func (h *Handler) writeJoinError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", strings.TrimPrefix(err.Error(), service.ErrInvalidInput.Error()+": "))
	case errors.Is(err, service.ErrNotFound):
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Session not found")
	case errors.Is(err, service.ErrParticipantNameTaken):
		writeError(w, http.StatusConflict, "PARTICIPANT_NAME_TAKEN", "This name is already taken. Please choose another name, such as adding your last name or an initial.")
	case errors.Is(err, service.ErrParticipantInactive):
		writeError(w, http.StatusConflict, "PARTICIPANT_INACTIVE", "This participant is inactive; ask the host to restore access")
	case errors.Is(err, service.ErrParticipantIdentityChanged):
		writeError(w, http.StatusConflict, "PARTICIPANT_IDENTITY_CHANGED", "The participant name changed; re-enter the current name")
	case errors.Is(err, service.ErrConflict):
		writeError(w, http.StatusConflict, "CONFLICT", "Session is not accepting new participants")
	default:
		h.logger.Error("participant join failed", "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to join session")
	}
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	response.WriteJSON(w, status, response.APIError{
		Error: response.APIErrorBody{Code: code, Message: message},
	})
}
