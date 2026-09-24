package admin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

const CookieName = "cafe_admin"

type AuthService interface {
	Login(context.Context, service.AdminLoginInput) (service.AdminLoginResult, error)
	Authenticate(context.Context, string) (domain.Tenant, error)
	Logout(context.Context, string) error
}

type Handler struct {
	auth         AuthService
	secureCookie bool
	logger       *slog.Logger
}

func NewHandler(auth AuthService, secureCookie bool, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{auth: auth, secureCookie: secureCookie, logger: logger}
}

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Post("/login", h.AdminLogin)
}

func (h *Handler) AdminLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	// Requiring JSON prevents cross-origin HTML forms from submitting a login.
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "Content-Type must be application/json")
		return
	}
	var input service.AdminLoginInput
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "Expected a JSON object with tenantSlug and passcode")
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "Expected a single JSON object")
		return
	}
	if strings.TrimSpace(input.TenantSlug) == "" || input.Passcode == "" || len(input.Passcode) > 72 {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "tenantSlug and passcode are required; passcode must not exceed 72 bytes")
		return
	}
	if h.auth == nil {
		h.writeAuthError(w, errors.New("admin auth is not configured"))
		return
	}
	result, err := h.auth.Login(r.Context(), input)
	if err != nil {
		h.writeAuthError(w, err)
		return
	}
	cookie := h.cookie(result.Token)
	cookie.Expires = result.ExpiresAt
	cookie.MaxAge = int(service.AdminSessionLifetime.Seconds())
	http.SetCookie(w, cookie)
	response.WriteJSON(w, http.StatusOK, struct {
		Tenant domain.Tenant `json:"tenant"`
	}{Tenant: result.Tenant})
}

func (h *Handler) AdminLogout(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(CookieName)
	if err != nil {
		h.writeAuthError(w, service.ErrUnauthenticated)
		return
	}
	if err := h.auth.Logout(r.Context(), cookie.Value); err != nil {
		h.writeAuthError(w, err)
		return
	}
	cleared := h.cookie("")
	cleared.MaxAge = -1
	cleared.Expires = time.Unix(1, 0).UTC()
	http.SetCookie(w, cleared)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) cookie(token string) *http.Cookie {
	return &http.Cookie{
		Name: CookieName, Value: token, Path: "/api",
		HttpOnly: true, Secure: h.secureCookie, SameSite: http.SameSiteLaxMode,
	}
}

func (h *Handler) writeAuthError(w http.ResponseWriter, err error) {
	if errors.Is(err, service.ErrUnauthenticated) {
		writeError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Invalid admin credentials or session")
		return
	}
	h.logger.Error("admin authentication failed", "error", err)
	writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to process admin authentication")
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	response.WriteJSON(w, status, response.APIError{
		Error: response.APIErrorBody{Code: code, Message: message},
	})
}
