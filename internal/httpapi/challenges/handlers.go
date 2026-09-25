package challenges

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
)

type Handler struct {
	service AdminChallengeService
	logger  *slog.Logger
}

func NewHandler(service AdminChallengeService, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{service: service, logger: logger}
}

func (h *Handler) RegisterParticipantRoutes(r chi.Router) {
	r.Get("/challenges", h.ListSessionChallenges)
	r.Post("/challenges/{challengeID}/completions", h.CompleteChallenge)
}

func (h *Handler) RegisterAdminRoutes(r chi.Router) {
	r.Get("/sessions/{sessionID}/challenges", h.listAdminChallenges)
	r.Post("/sessions/{sessionID}/challenges", h.createAdminChallenge)
	r.Patch("/sessions/{sessionID}/challenges/{challengeID}", h.updateAdminChallenge)
	r.Delete("/sessions/{sessionID}/challenges/{challengeID}", h.deleteAdminChallenge)
}

func (h *Handler) ListSessionChallenges(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "challenges.ListSessionChallenges")
}

func (h *Handler) CompleteChallenge(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "challenges.CompleteChallenge")
}
