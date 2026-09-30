package menu

import (
	"errors"
	"io"
	"math"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

const photoEnvelopeBytes int64 = 1 << 20

func (h *Handler) UploadAdminMenuItemPhoto(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := h.tenantID(w, r)
	if !ok {
		return
	}
	limit := h.maxUploadBytes
	if limit > math.MaxInt64-photoEnvelopeBytes {
		limit = math.MaxInt64
	} else {
		limit += photoEnvelopeBytes
	}
	if r.ContentLength > limit {
		writeAPIError(w, 413, "PHOTO_TOO_LARGE", "Photo request exceeds upload limit")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	reader, err := r.MultipartReader()
	if err != nil {
		writeAPIError(w, 400, "INVALID_REQUEST", "Expected a multipart photo request")
		return
	}
	var photo *service.PreparedPhoto
	defer func() {
		if photo != nil {
			_ = photo.Close()
		}
	}()
	seen := false
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			h.writePhotoRequestError(w, err)
			return
		}
		if part.FormName() != "photo" || seen || part.FileName() == "" {
			part.Close()
			writeAPIError(w, 400, "INVALID_REQUEST", "Exactly one photo file is required")
			return
		}
		seen = true
		photo, err = h.service.PreparePhoto(r.Context(), service.PhotoInput{
			Body: part, Filename: part.FileName(), DeclaredType: part.Header.Get("Content-Type"),
		})
		part.Close()
		if err != nil {
			h.writePhotoError(w, err)
			return
		}
	}
	if !seen {
		writeAPIError(w, 400, "INVALID_REQUEST", "Exactly one photo file is required")
		return
	}
	result, err := h.service.UploadMenuPhoto(r.Context(), tenantID, chi.URLParam(r, "sessionID"), chi.URLParam(r, "menuItemID"), photo)
	if err != nil {
		h.writeError(w, err)
		return
	}
	response.WriteJSON(w, http.StatusCreated, result)
}

func (h *Handler) RemoveAdminMenuItemPhoto(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := h.tenantID(w, r)
	if !ok {
		return
	}
	item, err := h.service.RemoveMenuPhoto(r.Context(), tenantID, chi.URLParam(r, "sessionID"), chi.URLParam(r, "menuItemID"))
	if err != nil {
		h.writeError(w, err)
		return
	}
	response.WriteJSON(w, http.StatusOK, item)
}

func (h *Handler) writePhotoRequestError(w http.ResponseWriter, err error) {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		writeAPIError(w, 413, "PHOTO_TOO_LARGE", "Photo request exceeds upload limit")
		return
	}
	writeAPIError(w, 400, "INVALID_REQUEST", "Malformed multipart photo request")
}

func (h *Handler) writePhotoError(w http.ResponseWriter, err error) {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		h.writePhotoRequestError(w, err)
		return
	}
	switch {
	case errors.Is(err, service.ErrPhotoTooLarge):
		writeAPIError(w, 413, "PHOTO_TOO_LARGE", err.Error())
	case errors.Is(err, service.ErrPhotoUnsupported), errors.Is(err, service.ErrPhotoMIMEMismatch):
		writeAPIError(w, 415, "UNSUPPORTED_MEDIA_TYPE", err.Error())
	case errors.Is(err, service.ErrPhotoEmpty), errors.Is(err, service.ErrPhotoInvalid), errors.Is(err, service.ErrPhotoDimensions):
		writeAPIError(w, 400, "INVALID_PHOTO", err.Error())
	default:
		h.logger.Error("menu photo preparation failed", "error", err)
		writeAPIError(w, 500, "INTERNAL_ERROR", "Unable to prepare photo")
	}
}
