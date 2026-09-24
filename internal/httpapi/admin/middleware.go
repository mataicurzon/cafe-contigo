package admin

import (
	"context"
	"errors"
	"net/http"

	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

type tenantContextKey struct{}

// TenantFromContext returns the workspace authenticated by RequireAdmin.
func TenantFromContext(ctx context.Context) (domain.Tenant, bool) {
	tenant, ok := ctx.Value(tenantContextKey{}).(domain.Tenant)
	return tenant, ok
}

func (h *Handler) RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		cookie, err := r.Cookie(CookieName)
		if err != nil || cookie.Value == "" {
			h.writeAuthError(w, service.ErrUnauthenticated)
			return
		}
		if h.auth == nil {
			h.writeAuthError(w, errors.New("admin auth is not configured"))
			return
		}
		tenant, err := h.auth.Authenticate(r.Context(), cookie.Value)
		if err != nil {
			h.writeAuthError(w, err)
			return
		}
		ctx := context.WithValue(r.Context(), tenantContextKey{}, tenant)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
