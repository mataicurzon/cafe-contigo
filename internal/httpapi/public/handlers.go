package public

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
)

type Handler struct{}

func NewHandler() *Handler { return &Handler{} }

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Get("/sessions/{publicSlug}", h.GetPublicSession)
	r.Post("/sessions/{publicSlug}/participants", h.JoinOrResumeParticipant)
}

func (h *Handler) GetPublicSession(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "public.GetPublicSession")
}

func (h *Handler) JoinOrResumeParticipant(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "public.JoinOrResumeParticipant")
}
