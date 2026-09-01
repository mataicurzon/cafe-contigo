package admin

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
)

type Handler struct{}

func NewHandler() *Handler { return &Handler{} }

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Post("/login", h.AdminLogin)
	r.Post("/logout", h.AdminLogout)
}

func (h *Handler) AdminLogin(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "admin.AdminLogin")
}

func (h *Handler) AdminLogout(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "admin.AdminLogout")
}
