package menu

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

type AdminMenuService interface {
	ListAdminMenu(context.Context, string, string) ([]domain.MenuItem, error)
	CreateAdminMenuItem(context.Context, string, string, service.CreateAdminMenuItemInput) (domain.MenuItem, error)
	UpdateAdminMenuItem(context.Context, string, string, string, domain.MenuItemChanges) (domain.MenuItem, error)
	DeleteAdminMenuItem(context.Context, string, string, string) (*domain.MenuItem, error)
}

type Handler struct {
	service AdminMenuService
	logger  *slog.Logger
}

func NewHandler(menuService AdminMenuService, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{service: menuService, logger: logger}
}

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

func (h *Handler) UploadAdminMenuItemPhoto(w http.ResponseWriter, r *http.Request) {
	response.WriteNotImplemented(w, "menu.UploadAdminMenuItemPhoto")
}
