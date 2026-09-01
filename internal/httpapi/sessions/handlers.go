package sessions

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
)

type Handler struct{}

func NewHandler() *Handler { return &Handler{} }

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
	response.WriteNotImplemented(w, "sessions.ListAdminSessions")
}

func (h *Handler) CreateAdminSession(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "sessions.CreateAdminSession")
}

func (h *Handler) GetAdminSession(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "sessions.GetAdminSession")
}

func (h *Handler) UpdateAdminSession(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "sessions.UpdateAdminSession")
}

func (h *Handler) OpenAdminSession(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "sessions.OpenAdminSession")
}

func (h *Handler) CloseAdminSession(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "sessions.CloseAdminSession")
}
