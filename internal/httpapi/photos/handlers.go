package photos

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/participants"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

type PhotoFeedService interface {
	ListPhotos(context.Context, service.AssetViewer, service.PhotoFeedOptions) (service.PhotoFeedPage, error)
}

type PhotoArchiveService interface {
	PreparePhotoArchive(context.Context, service.AssetViewer, service.PhotoArchiveSelection) (service.PreparedPhotoArchive, error)
	WritePhotoArchive(context.Context, service.AssetViewer, service.PreparedPhotoArchive, io.Writer) error
}

type PhotoModerationService interface {
	SetPhotoHidden(context.Context, string, string, string, bool) (service.PhotoModerationResult, error)
	DeletePhoto(context.Context, string, string, string) (service.PhotoDeletionResult, error)
}

type Handler struct {
	service    PhotoFeedService
	downloads  PhotoArchiveService
	moderation PhotoModerationService
	logger     *slog.Logger
}

func (h *Handler) WithModeration(moderation PhotoModerationService) *Handler {
	h.moderation = moderation
	return h
}

func NewHandler(feed PhotoFeedService, logger *slog.Logger, downloads ...PhotoArchiveService) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	h := &Handler{service: feed, logger: logger}
	if len(downloads) > 0 {
		h.downloads = downloads[0]
	}
	return h
}

func (h *Handler) RegisterParticipantRoutes(r chi.Router) {
	r.Get("/photos", h.listParticipant)
	r.Post("/photos/downloads", h.downloadParticipant)
}
func (h *Handler) RegisterAdminRoutes(r chi.Router) {
	r.Get("/sessions/{sessionID}/photos", h.listAdmin)
	r.Post("/sessions/{sessionID}/photos/downloads", h.downloadAdmin)
	r.Patch("/sessions/{sessionID}/photos/{assetID}", h.setHidden)
	r.Delete("/sessions/{sessionID}/photos/{assetID}", h.deletePhoto)
}

func (h *Handler) listParticipant(w http.ResponseWriter, r *http.Request) {
	identity, ok := participants.IdentityFromContext(r.Context())
	if !ok || identity.SessionID != chi.URLParam(r, "sessionID") || identity.ParticipantID == "" {
		writeError(w, 401, "UNAUTHENTICATED", "Invalid participant token")
		return
	}
	h.list(w, r, service.AssetViewer{TenantID: identity.TenantID, SessionID: identity.SessionID, ParticipantID: identity.ParticipantID})
}

func (h *Handler) listAdmin(w http.ResponseWriter, r *http.Request) {
	tenant, ok := admin.TenantFromContext(r.Context())
	if !ok {
		writeError(w, 401, "UNAUTHENTICATED", "Admin authentication required")
		return
	}
	h.list(w, r, service.AssetViewer{TenantID: tenant.ID, SessionID: chi.URLParam(r, "sessionID"), Admin: true})
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request, viewer service.AssetViewer) {
	w.Header().Set("Cache-Control", "private, no-store")
	if h.service == nil {
		h.logger.Error("photo feed is not configured")
		writeError(w, 500, "INTERNAL_ERROR", "Unable to load photos")
		return
	}
	query := r.URL.Query()
	for key, values := range query {
		if key != "limit" && key != "cursor" && key != "visible" || len(values) != 1 {
			writeError(w, 400, "INVALID_REQUEST", "Invalid photo feed query")
			return
		}
	}
	limit := int32(30)
	if values, ok := query["limit"]; ok {
		value := values[0]
		if value == "" {
			writeError(w, 400, "INVALID_REQUEST", "limit must be between 1 and 100")
			return
		}
		for _, digit := range value {
			if digit < '0' || digit > '9' {
				writeError(w, 400, "INVALID_REQUEST", "limit must be between 1 and 100")
				return
			}
		}
		parsed, err := strconv.ParseInt(value, 10, 32)
		if err != nil || parsed < 1 || parsed > 100 {
			writeError(w, 400, "INVALID_REQUEST", "limit must be between 1 and 100")
			return
		}
		limit = int32(parsed)
	}
	visible := false
	if values, ok := query["visible"]; ok {
		if !viewer.Admin || values[0] != "1" {
			writeError(w, 400, "INVALID_REQUEST", "visible filter must be 1 on the admin feed")
			return
		}
		visible = true
	}
	cursor := ""
	if values, ok := query["cursor"]; ok {
		cursor = values[0]
		if cursor == "" {
			writeError(w, 400, "INVALID_REQUEST", "Invalid photo cursor")
			return
		}
	}
	page, err := h.service.ListPhotos(r.Context(), viewer, service.PhotoFeedOptions{Limit: limit, Cursor: cursor, VisibleOnly: visible})
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidInput):
			writeError(w, 400, "INVALID_REQUEST", err.Error())
		case errors.Is(err, service.ErrNotFound):
			writeError(w, 404, "NOT_FOUND", "Session not found")
		default:
			h.logger.Error("photo feed failed", "error", err)
			writeError(w, 500, "INTERNAL_ERROR", "Unable to load photos")
		}
		return
	}
	response.WriteJSON(w, 200, page)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Cache-Control", "private, no-store")
	response.WriteJSON(w, status, response.APIError{Error: response.APIErrorBody{Code: code, Message: message}})
}
