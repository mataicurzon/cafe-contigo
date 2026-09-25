package participants

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/public"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

type AuthService interface {
	AuthenticateParticipant(context.Context, string, string) (service.AuthenticatedParticipant, error)
}

type identityKey struct{}

type Auth struct {
	service AuthService
	logger  *slog.Logger
}

func NewAuth(service AuthService, logger *slog.Logger) *Auth {
	if logger == nil {
		logger = slog.Default()
	}
	return &Auth{service: service, logger: logger}
}

func (a *Auth) RequireParticipant(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if a.service == nil {
			a.logger.Error("participant authentication failed", "error", "participant auth is not configured")
			writeAuthError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to authenticate participant")
			return
		}
		sessionID := chi.URLParam(r, "sessionID")
		cookie, err := r.Cookie(public.ParticipantCookieName(sessionID))
		if err != nil {
			writeAuthError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Invalid participant token")
			return
		}
		identity, err := a.service.AuthenticateParticipant(r.Context(), sessionID, cookie.Value)
		if errors.Is(err, service.ErrParticipantUnauthenticated) {
			writeAuthError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Invalid participant token")
			return
		}
		if err != nil {
			a.logger.Error("participant authentication failed", "error", err)
			writeAuthError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to authenticate participant")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), identityKey{}, identity)))
	})
}

func IdentityFromContext(ctx context.Context) (service.AuthenticatedParticipant, bool) {
	identity, ok := ctx.Value(identityKey{}).(service.AuthenticatedParticipant)
	return identity, ok
}

func writeAuthError(w http.ResponseWriter, status int, code, message string) {
	response.WriteJSON(w, status, response.APIError{Error: response.APIErrorBody{Code: code, Message: message}})
}
