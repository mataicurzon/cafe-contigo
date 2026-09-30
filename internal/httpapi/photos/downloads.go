package photos

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/participants"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

const maxDownloadRequestBytes = 1 << 20

func (h *Handler) downloadParticipant(w http.ResponseWriter, r *http.Request) {
	identity, ok := participants.IdentityFromContext(r.Context())
	if !ok || identity.SessionID != chi.URLParam(r, "sessionID") || identity.ParticipantID == "" {
		writeError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Invalid participant token")
		return
	}
	h.download(w, r, service.AssetViewer{TenantID: identity.TenantID, SessionID: identity.SessionID, ParticipantID: identity.ParticipantID})
}

func (h *Handler) downloadAdmin(w http.ResponseWriter, r *http.Request) {
	tenant, ok := admin.TenantFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Admin authentication required")
		return
	}
	h.download(w, r, service.AssetViewer{TenantID: tenant.ID, SessionID: chi.URLParam(r, "sessionID"), Admin: true})
}

func (h *Handler) download(w http.ResponseWriter, r *http.Request, viewer service.AssetViewer) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if h.downloads == nil {
		h.logger.Error("photo downloads are not configured")
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to download photos")
		return
	}
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "INVALID_REQUEST", "Use application/json")
		return
	}
	if r.ContentLength > maxDownloadRequestBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "EXPORT_TOO_LARGE", "Photo selection is too large")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxDownloadRequestBytes)
	selection, err := decodePhotoArchiveSelection(r.Body)
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			writeError(w, http.StatusRequestEntityTooLarge, "EXPORT_TOO_LARGE", "Photo selection is too large")
		} else {
			writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "Choose assetIDs or all")
		}
		return
	}
	prepared, err := h.downloads.PreparePhotoArchive(r.Context(), viewer, selection)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidInput):
			writeError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		case errors.Is(err, service.ErrNotFound):
			writeError(w, http.StatusNotFound, "NOT_FOUND", "Photo not found")
		case errors.Is(err, service.ErrPhotoArchiveTooLarge):
			writeError(w, http.StatusRequestEntityTooLarge, "EXPORT_TOO_LARGE", "An export is limited to 5,000 photos or 8 GiB")
		default:
			h.logger.Error("photo archive preflight failed", "error", err)
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to download photos")
		}
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": "cafe-contigo-" + viewer.SessionID + "-photos.zip"}))
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	if err := h.downloads.WritePhotoArchive(r.Context(), viewer, prepared, w); err != nil {
		h.logger.Error("photo archive transfer failed", "error", err)
		panic(http.ErrAbortHandler)
	}
}

func decodePhotoArchiveSelection(body io.Reader) (service.PhotoArchiveSelection, error) {
	var selection service.PhotoArchiveSelection
	decoder := json.NewDecoder(body)
	start, err := decoder.Token()
	if err != nil {
		return selection, err
	}
	if start != json.Delim('{') || !decoder.More() {
		return selection, errors.New("selection must be an object with one field")
	}
	key, err := decoder.Token()
	if err != nil {
		return selection, err
	}
	var value json.RawMessage
	if err := decoder.Decode(&value); err != nil {
		return selection, err
	}
	if decoder.More() {
		return selection, errors.New("exactly one selection is required")
	}
	if end, err := decoder.Token(); err != nil || end != json.Delim('}') {
		return selection, errors.New("invalid selection object")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return selection, errors.New("trailing JSON")
	}
	if key == "all" {
		if err := json.Unmarshal(value, &selection.All); err != nil || !selection.All {
			return selection, errors.New("all must be true")
		}
		return selection, nil
	}
	if key == "assetIDs" {
		if err := json.Unmarshal(value, &selection.AssetIDs); err != nil || selection.AssetIDs == nil {
			return selection, errors.New("assetIDs must be an array")
		}
		return selection, nil
	}
	return selection, errors.New("unknown selection")
}
