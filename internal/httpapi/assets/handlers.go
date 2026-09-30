package assets

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"unicode"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/participants"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

type AssetService interface {
	OpenAsset(context.Context, service.AssetViewer, string, bool) (service.AssetRead, error)
}

type Handler struct {
	service AssetService
	logger  *slog.Logger
}

func NewHandler(assetService AssetService, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{service: assetService, logger: logger}
}

func (h *Handler) RegisterParticipantRoutes(r chi.Router) {
	r.Get("/assets/{assetID}/preview", h.participantPreview)
	r.Get("/assets/{assetID}/content", h.participantContent)
}

func (h *Handler) RegisterAdminRoutes(r chi.Router) {
	r.Get("/sessions/{sessionID}/assets/{assetID}/preview", h.adminPreview)
	r.Get("/sessions/{sessionID}/assets/{assetID}/content", h.adminContent)
}

func (h *Handler) participantPreview(w http.ResponseWriter, r *http.Request) {
	h.participantRead(w, r, true)
}
func (h *Handler) participantContent(w http.ResponseWriter, r *http.Request) {
	h.participantRead(w, r, false)
}
func (h *Handler) adminPreview(w http.ResponseWriter, r *http.Request) { h.adminRead(w, r, true) }
func (h *Handler) adminContent(w http.ResponseWriter, r *http.Request) { h.adminRead(w, r, false) }

func (h *Handler) participantRead(w http.ResponseWriter, r *http.Request, preview bool) {
	identity, ok := participants.IdentityFromContext(r.Context())
	if !ok || identity.SessionID != chi.URLParam(r, "sessionID") || identity.ParticipantID == "" {
		h.writeError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Invalid participant token")
		return
	}
	h.serve(w, r, service.AssetViewer{TenantID: identity.TenantID, SessionID: identity.SessionID, ParticipantID: identity.ParticipantID}, preview)
}

func (h *Handler) adminRead(w http.ResponseWriter, r *http.Request, preview bool) {
	tenant, ok := admin.TenantFromContext(r.Context())
	if !ok {
		h.writeError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Invalid admin session")
		return
	}
	h.serve(w, r, service.AssetViewer{TenantID: tenant.ID, SessionID: chi.URLParam(r, "sessionID"), Admin: true}, preview)
}

func (h *Handler) serve(w http.ResponseWriter, r *http.Request, viewer service.AssetViewer, preview bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if h.service == nil {
		h.logger.Error("asset read failed", "error", "asset service is not configured")
		h.writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to read photo")
		return
	}
	assetID := chi.URLParam(r, "assetID")
	read, err := h.service.OpenAsset(r.Context(), viewer, assetID, preview)
	if errors.Is(err, service.ErrNotFound) {
		h.writeError(w, http.StatusNotFound, "NOT_FOUND", "Photo not found")
		return
	}
	if err != nil {
		h.logger.Error("asset read failed", "assetID", assetID, "error", err)
		h.writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to read photo")
		return
	}
	defer read.Body.Close()
	if read.Size < 1 || len(read.SHA256) != sha256.Size || !supportedType(read.ContentType) {
		h.logger.Error("asset metadata invalid", "assetID", assetID)
		h.writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to read photo")
		return
	}
	disposition := "inline"
	if !preview && r.URL.Query().Get("download") == "1" {
		disposition = mime.FormatMediaType("attachment", map[string]string{"filename": safeFilename(read.Filename, read.ContentType)})
	}
	w.Header().Set("Content-Type", read.ContentType)
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Content-Length", strconv.FormatInt(read.Size, 10))
	w.WriteHeader(http.StatusOK)
	hash := sha256.New()
	n, copyErr := io.CopyN(w, io.TeeReader(read.Body, hash), read.Size)
	var extra [1]byte
	var extraN int
	var extraErr error
	if copyErr == nil {
		extraN, extraErr = io.ReadFull(read.Body, extra[:])
	}
	if copyErr != nil || n != read.Size || extraN != 0 || (copyErr == nil && extraErr != io.EOF) || !equalDigest(hash.Sum(nil), read.SHA256) {
		h.logger.Error("asset object transfer or integrity failed", "assetID", assetID, "copied", n, "expected", read.Size, "error", copyErr, "extraError", extraErr)
		panic(http.ErrAbortHandler)
	}
}

func (h *Handler) writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	response.WriteJSON(w, status, response.APIError{Error: response.APIErrorBody{Code: code, Message: message}})
}

func supportedType(value string) bool {
	return value == "image/jpeg" || value == "image/png" || value == "image/webp"
}

func safeFilename(value, contentType string) string {
	value = path.Base(strings.ReplaceAll(value, "\\", "/"))
	if cut := strings.IndexFunc(value, unicode.IsControl); cut >= 0 {
		value = value[:cut]
	}
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '/' || r == '\\' || r == ':' {
			return -1
		}
		return r
	}, value)
	value = strings.TrimSpace(value)
	if value == "" || value == "." || value == ".." {
		value = "photo"
	}
	runes := []rune(value)
	if len(runes) > 120 {
		value = string(runes[:120])
	}
	extension := ".jpg"
	if contentType == "image/png" {
		extension = ".png"
	}
	if contentType == "image/webp" {
		extension = ".webp"
	}
	return strings.TrimSuffix(value, path.Ext(value)) + extension
}

func equalDigest(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	var diff byte
	for i := range a {
		diff |= a[i] ^ b[i]
	}
	return diff == 0
}
