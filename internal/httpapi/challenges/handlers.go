package challenges

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
)

type Handler struct{}

func NewHandler() *Handler { return &Handler{} }

func (h *Handler) RegisterParticipantRoutes(r chi.Router) {
	r.Get("/challenges", h.ListSessionChallenges)
	r.Post("/challenges/{challengeID}/completions", h.CompleteChallenge)
}

func (h *Handler) RegisterAdminRoutes(r chi.Router) {
	r.Get("/sessions/{sessionID}/challenges", h.ListAdminChallenges)
	r.Post("/sessions/{sessionID}/challenges", h.CreateAdminChallenge)
	r.Patch("/sessions/{sessionID}/challenges/{challengeID}", h.UpdateAdminChallenge)
	r.Delete("/sessions/{sessionID}/challenges/{challengeID}", h.DeleteAdminChallenge)
}

func (h *Handler) ListSessionChallenges(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "challenges.ListSessionChallenges")
}

func (h *Handler) CompleteChallenge(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "challenges.CompleteChallenge")
}

func (h *Handler) ListAdminChallenges(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "challenges.ListAdminChallenges")
}

func (h *Handler) CreateAdminChallenge(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "challenges.CreateAdminChallenge")
}

func (h *Handler) UpdateAdminChallenge(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "challenges.UpdateAdminChallenge")
}

func (h *Handler) DeleteAdminChallenge(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "challenges.DeleteAdminChallenge")
}
