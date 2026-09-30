package menu

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/participants"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

type MenuService interface {
	ListSessionMenu(context.Context, service.AuthenticatedParticipant) ([]domain.MenuItem, error)
	ListAdminMenu(context.Context, string, string) ([]domain.MenuItem, error)
	CreateAdminMenuItem(context.Context, string, string, service.CreateAdminMenuItemInput) (domain.MenuItem, error)
	UpdateAdminMenuItem(context.Context, string, string, string, domain.MenuItemChanges) (domain.MenuItem, error)
	DeleteAdminMenuItem(context.Context, string, string, string) (*domain.MenuItem, error)
	PreparePhoto(context.Context, service.PhotoInput) (*service.PreparedPhoto, error)
	UploadMenuPhoto(context.Context, string, string, string, *service.PreparedPhoto) (service.MenuPhotoResult, error)
	RemoveMenuPhoto(context.Context, string, string, string) (domain.MenuItem, error)
}

type Handler struct {
	service        MenuService
	logger         *slog.Logger
	maxUploadBytes int64
}

func NewHandler(menuService MenuService, logger *slog.Logger, maxUploadBytes ...int64) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	limit := int64(40 << 20)
	if len(maxUploadBytes) > 0 {
		limit = maxUploadBytes[0]
	}
	return &Handler{service: menuService, logger: logger, maxUploadBytes: limit}
}

func (h *Handler) RegisterParticipantRoutes(r chi.Router) {
	r.Get("/menu", h.ListSessionMenu)
}

func (h *Handler) RegisterAdminRoutes(r chi.Router) {
	r.Get("/sessions/{sessionID}/menu", h.ListAdminMenu)
	r.Post("/sessions/{sessionID}/menu", h.CreateAdminMenuItem)
	r.Patch("/sessions/{sessionID}/menu/{menuItemID}", h.UpdateAdminMenuItem)
	r.Post("/sessions/{sessionID}/menu/{menuItemID}/photo", h.UploadAdminMenuItemPhoto)
	r.Delete("/sessions/{sessionID}/menu/{menuItemID}/photo", h.RemoveAdminMenuItemPhoto)
	r.Delete("/sessions/{sessionID}/menu/{menuItemID}", h.DeleteAdminMenuItem)
}

func (h *Handler) ListSessionMenu(w http.ResponseWriter, r *http.Request) {
	identity, ok := participants.IdentityFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Invalid participant token")
		return
	}
	if h.service == nil {
		h.logger.Error("participant menu failed", "error", "menu service is not configured")
		writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to load menu")
		return
	}
	items, err := h.service.ListSessionMenu(r.Context(), identity)
	if err != nil {
		h.logger.Error("participant menu failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to load menu")
		return
	}
	response.WriteJSON(w, http.StatusOK, items)
}
