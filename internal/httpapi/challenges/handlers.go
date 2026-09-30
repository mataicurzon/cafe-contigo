package challenges

import (
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/participants"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

type Handler struct {
	service        ChallengeService
	logger         *slog.Logger
	maxUploadBytes int64
}

func NewHandler(service ChallengeService, logger *slog.Logger, maxUploadBytes ...int64) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	limit := int64(40_000_000)
	if len(maxUploadBytes) > 0 && maxUploadBytes[0] > 0 {
		limit = maxUploadBytes[0]
	}
	return &Handler{service: service, logger: logger, maxUploadBytes: limit}
}

func (h *Handler) RegisterParticipantRoutes(r chi.Router) {
	r.Get("/challenges", h.ListSessionChallenges)
	r.Get("/challenges/completions/mine", h.ListCompletionHistory)
	r.Post("/challenges/{challengeID}/completions", h.CompleteChallenge)
}

func (h *Handler) ListCompletionHistory(w http.ResponseWriter, r *http.Request) {
	identity, ok := participants.IdentityFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Invalid participant token")
		return
	}
	if h.service == nil {
		h.logger.Error("participant completion history failed", "error", "challenge service is not configured")
		writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to load completion history")
		return
	}
	result, err := h.service.ListCompletionHistory(r.Context(), identity)
	if err != nil {
		h.logger.Error("participant completion history failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to load completion history")
		return
	}
	response.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) RegisterAdminRoutes(r chi.Router) {
	r.Get("/sessions/{sessionID}/challenges", h.listAdminChallenges)
	r.Post("/sessions/{sessionID}/challenges", h.createAdminChallenge)
	r.Patch("/sessions/{sessionID}/challenges/{challengeID}", h.updateAdminChallenge)
	r.Delete("/sessions/{sessionID}/challenges/{challengeID}", h.deleteAdminChallenge)
}

func (h *Handler) ListSessionChallenges(w http.ResponseWriter, r *http.Request) {
	identity, ok := participants.IdentityFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Invalid participant token")
		return
	}
	if h.service == nil {
		h.logger.Error("participant challenges failed", "error", "challenge service is not configured")
		writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to load challenges")
		return
	}
	result, err := h.service.ListChallenges(r.Context(), identity)
	if err != nil {
		h.logger.Error("participant challenges failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to load challenges")
		return
	}
	response.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) CompleteChallenge(w http.ResponseWriter, r *http.Request) {
	identity, ok := participants.IdentityFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Invalid participant token")
		return
	}
	if h.service == nil {
		h.writeError(w, errors.New("challenge service is not configured"))
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err == nil && mediaType == "multipart/form-data" {
		h.completePhotoChallenge(w, r, identity)
		return
	}
	var input struct {
		Response json.RawMessage `json:"response"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	result, err := h.service.CompleteChallenge(r.Context(), service.CompleteChallengeInput{
		Identity: identity, ChallengeID: chi.URLParam(r, "challengeID"), Response: input.Response,
	})
	if err != nil {
		h.writeError(w, err)
		return
	}
	response.WriteJSON(w, http.StatusCreated, result)
}
