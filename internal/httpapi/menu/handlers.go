package menu

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
)

type Handler struct{}

func NewHandler() *Handler { return &Handler{} }

func (h *Handler) RegisterParticipantRoutes(r chi.Router) {
	r.Get("/menu", h.ListSessionMenu)
}

func (h *Handler) RegisterAdminRoutes(r chi.Router) {
	r.Get("/sessions/{sessionID}/menu", h.ListAdminMenu)
	r.Post("/sessions/{sessionID}/menu", h.CreateAdminMenuItem)
	r.Patch("/sessions/{sessionID}/menu/{menuItemID}", h.UpdateAdminMenuItem)
	r.Post("/sessions/{sessionID}/menu/{menuItemID}/photo", h.UploadAdminMenuItemPhoto)
	r.Delete("/sessions/{sessionID}/menu/{menuItemID}", h.DeleteAdminMenuItem)
}

func (h *Handler) ListSessionMenu(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "menu.ListSessionMenu")
}

func (h *Handler) ListAdminMenu(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "menu.ListAdminMenu")
}

func (h *Handler) CreateAdminMenuItem(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "menu.CreateAdminMenuItem")
}

func (h *Handler) UpdateAdminMenuItem(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "menu.UpdateAdminMenuItem")
}

func (h *Handler) UploadAdminMenuItemPhoto(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "menu.UploadAdminMenuItemPhoto")
}

func (h *Handler) DeleteAdminMenuItem(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "menu.DeleteAdminMenuItem")
}
