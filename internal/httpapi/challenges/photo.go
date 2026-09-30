package challenges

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
const maxPhotoResponseBytes int64 = 64 << 10

func (h *Handler) completePhotoChallenge(w http.ResponseWriter, r *http.Request, identity service.AuthenticatedParticipant) {
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !service.ValidPhotoIdempotencyKey(keys[0]) {
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", "Idempotency-Key is required and must be printable ASCII up to 128 bytes")
		return
	}
	limit := h.maxUploadBytes
	if limit > math.MaxInt64-photoEnvelopeBytes {
		limit = math.MaxInt64
	} else {
		limit += photoEnvelopeBytes
	}
	if r.ContentLength > limit {
		writeAPIError(w, http.StatusRequestEntityTooLarge, "PHOTO_TOO_LARGE", "Photo request exceeds upload limit")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	reader, err := r.MultipartReader()
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", "Expected a multipart photo request")
		return
	}
	var photo *service.PreparedPhoto
	defer func() {
		if photo != nil {
			_ = photo.Close()
		}
	}()
	var responseField []byte
	seenPhoto, seenResponse := false, false
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			h.writeMultipartError(w, err)
			return
		}
		switch part.FormName() {
		case "photo":
			if seenPhoto || part.FileName() == "" {
				part.Close()
				writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", "Exactly one photo file is required")
				return
			}
			seenPhoto = true
			photo, err = h.service.PreparePhoto(r.Context(), service.PhotoInput{
				Body: part, Filename: part.FileName(), DeclaredType: part.Header.Get("Content-Type"),
			})
			part.Close()
			if err != nil {
				h.writePhotoError(w, err)
				return
			}
		case "response":
			if seenResponse || part.FileName() != "" {
				part.Close()
				writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", "Exactly one response field is required")
				return
			}
			seenResponse = true
			responseField, err = io.ReadAll(io.LimitReader(part, maxPhotoResponseBytes+1))
			part.Close()
			if err != nil {
				h.writeMultipartError(w, err)
				return
			}
			if len(responseField) > int(maxPhotoResponseBytes) {
				writeAPIError(w, http.StatusRequestEntityTooLarge, "PHOTO_TOO_LARGE", "Photo response field is too large")
				return
			}
		default:
			part.Close()
			writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", "Unexpected multipart field")
			return
		}
	}
	if !seenPhoto || !seenResponse || len(responseField) == 0 {
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", "One photo and one response JSON object are required")
		return
	}
	result, err := h.service.CompletePhotoChallenge(r.Context(), service.CompletePhotoChallengeInput{
		Identity: identity, ChallengeID: chi.URLParam(r, "challengeID"), Response: responseField,
		IdempotencyKey: keys[0], Photo: photo,
	})
	if err != nil {
		h.writeError(w, err)
		return
	}
	response.WriteJSON(w, http.StatusCreated, result)
}

func (h *Handler) writeMultipartError(w http.ResponseWriter, err error) {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		writeAPIError(w, http.StatusRequestEntityTooLarge, "PHOTO_TOO_LARGE", "Photo request exceeds upload limit")
		return
	}
	writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", "Malformed multipart photo request")
}

func (h *Handler) writePhotoError(w http.ResponseWriter, err error) {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		h.writeMultipartError(w, err)
		return
	}
	switch {
	case errors.Is(err, service.ErrPhotoTooLarge):
		writeAPIError(w, http.StatusRequestEntityTooLarge, "PHOTO_TOO_LARGE", err.Error())
	case errors.Is(err, service.ErrPhotoUnsupported), errors.Is(err, service.ErrPhotoMIMEMismatch):
		writeAPIError(w, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", err.Error())
	case errors.Is(err, service.ErrPhotoEmpty), errors.Is(err, service.ErrPhotoInvalid), errors.Is(err, service.ErrPhotoDimensions):
		writeAPIError(w, http.StatusBadRequest, "INVALID_PHOTO", err.Error())
	default:
		h.logger.Error("photo preparation failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to prepare photo")
	}
}
