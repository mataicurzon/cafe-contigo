package metrics

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
)

type Handler struct{}

func NewHandler() *Handler { return &Handler{} }

func (h *Handler) RegisterParticipantRoutes(r chi.Router) {
	r.Get("/metrics", h.GetSessionMetrics)
}

func (h *Handler) RegisterAdminRoutes(r chi.Router) {
	r.Get("/sessions/{sessionID}/metrics", h.GetAdminSessionMetrics)
}

func (h *Handler) GetSessionMetrics(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "metrics.GetSessionMetrics")
}

func (h *Handler) GetAdminSessionMetrics(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "metrics.GetAdminSessionMetrics")
}
