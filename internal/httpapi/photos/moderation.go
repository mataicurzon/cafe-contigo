package photos

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

func (h *Handler) setHidden(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	tenant, ok := admin.TenantFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Admin authentication required")
		return
	}
	if h.moderation == nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to moderate photo")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var input struct {
		Hidden *bool `json:"hidden"`
	}
	if err := decoder.Decode(&input); err != nil || input.Hidden == nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "hidden must be true or false")
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "Unexpected photo moderation data")
		return
	}
	result, err := h.moderation.SetPhotoHidden(r.Context(), tenant.ID, chi.URLParam(r, "sessionID"), chi.URLParam(r, "assetID"), *input.Hidden)
	if err != nil {
		h.moderationError(w, err)
		return
	}
	response.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) deletePhoto(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	tenant, ok := admin.TenantFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Admin authentication required")
		return
	}
	if h.moderation == nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to delete photo")
		return
	}
	result, err := h.moderation.DeletePhoto(r.Context(), tenant.ID, chi.URLParam(r, "sessionID"), chi.URLParam(r, "assetID"))
	if err != nil {
		h.moderationError(w, err)
		return
	}
	response.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) moderationError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
	case errors.Is(err, service.ErrNotFound):
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Photo not found")
	default:
		h.logger.Error("photo moderation failed", "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to moderate photo")
	}
}
