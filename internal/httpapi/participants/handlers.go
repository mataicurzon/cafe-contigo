package participants

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
)

type Handler struct{}

func NewHandler() *Handler { return &Handler{} }

func (h *Handler) RegisterAdminRoutes(r chi.Router) {
	r.Get("/sessions/{sessionID}/participants", h.ListAdminParticipants)
	r.Post("/sessions/{sessionID}/participants/{participantID}/ledger-adjustments", h.CreateAdminLedgerAdjustment)
}

func (h *Handler) ListAdminParticipants(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "participants.ListAdminParticipants")
}

func (h *Handler) CreateAdminLedgerAdjustment(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "participants.CreateAdminLedgerAdjustment")
}
