package admin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

type testAuth struct {
	result                       service.AdminLoginResult
	loginErr, authErr, logoutErr error
	loginInput                   service.AdminLoginInput
	revoked                      bool
}

func (a *testAuth) Login(_ context.Context, input service.AdminLoginInput) (service.AdminLoginResult, error) {
	a.loginInput = input
	return a.result, a.loginErr
}
func (a *testAuth) Authenticate(_ context.Context, token string) (domain.Tenant, error) {
	if a.authErr != nil {
		return domain.Tenant{}, a.authErr
	}
	if a.revoked || token != a.result.Token || !a.result.ExpiresAt.After(time.Now()) {
		return domain.Tenant{}, service.ErrUnauthenticated
	}
	return a.result.Tenant, nil
}
func (a *testAuth) Logout(_ context.Context, token string) error {
	if a.logoutErr != nil {
		return a.logoutErr
	}
	if token != a.result.Token {
		return service.ErrUnauthenticated
	}
	a.revoked = true
	return nil
}
func testRouter(t *testing.T, secure bool) (http.Handler, *testAuth) {
	t.Helper()
	a := &testAuth{result: service.AdminLoginResult{
		Tenant: domain.Tenant{ID: "00000000-0000-0000-0000-000000000001", Slug: "home", Name: "Home Cafe"},
		Token:  "browser-secret", ExpiresAt: time.Now().UTC().Truncate(time.Second).Add(service.AdminSessionLifetime),
	}}
	h := NewHandler(a, secure, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r := chi.NewRouter()
	r.Route("/api/admin", func(r chi.Router) {
		h.RegisterRoutes(r)
		r.Group(func(r chi.Router) {
			r.Use(h.RequireAdmin)
			r.Post("/logout", h.AdminLogout)
			r.Get("/protected", func(w http.ResponseWriter, r *http.Request) {
				tenant, ok := TenantFromContext(r.Context())
				if !ok {
					t.Error("missing tenant context")
				}
				response.WriteJSON(w, http.StatusOK, tenant)
			})
		})
	})
	return r, a
}
func authRequest(r http.Handler, method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}
func assertAuthError(t *testing.T, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("status = %d, want %d; body = %s", w.Code, status, w.Body)
	}
	var body response.APIError
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != code || body.Error.Message == "" {
		t.Fatalf("error = %+v", body)
	}
	if len(w.Result().Cookies()) != 0 {
		t.Fatal("error changed session cookie")
	}
}
func TestAdminCookieLifecycle(t *testing.T) {
	for _, secure := range []bool{false, true} {
		t.Run(map[bool]string{false: "development", true: "production"}[secure], func(t *testing.T) {
			r, a := testRouter(t, secure)
			w := authRequest(r, "POST", "/api/admin/login", `{"tenantSlug":"home","passcode":"coffee"}`, nil)
			if w.Code != http.StatusOK {
				t.Fatalf("login status = %d: %s", w.Code, w.Body)
			}
			if a.loginInput != (service.AdminLoginInput{TenantSlug: "home", Passcode: "coffee"}) {
				t.Fatalf("input = %+v", a.loginInput)
			}
			wantBody := `{"tenant":{"id":"00000000-0000-0000-0000-000000000001","slug":"home","name":"Home Cafe"}}`
			if strings.TrimSpace(w.Body.String()) != wantBody {
				t.Fatalf("body = %s", w.Body)
			}
			if w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("login must not be cached")
			}
			cookies := w.Result().Cookies()
			if len(cookies) != 1 {
				t.Fatalf("cookies = %v", cookies)
			}
			cookie := cookies[0]
			if cookie.Name != CookieName || cookie.Value != a.result.Token || cookie.Path != "/api" || cookie.Domain != "" || !cookie.HttpOnly || cookie.Secure != secure || cookie.SameSite != http.SameSiteLaxMode || cookie.MaxAge != 86400 || !cookie.Expires.Equal(a.result.ExpiresAt) {
				t.Fatalf("cookie = %+v", cookie)
			}
			w = authRequest(r, "GET", "/api/admin/protected", "", cookie)
			if w.Code != http.StatusOK {
				t.Fatalf("protected status = %d", w.Code)
			}
			var tenant domain.Tenant
			if err := json.Unmarshal(w.Body.Bytes(), &tenant); err != nil {
				t.Fatal(err)
			}
			if tenant != a.result.Tenant {
				t.Fatalf("tenant = %+v", tenant)
			}
			if len(w.Result().Cookies()) != 0 {
				t.Fatal("activity must not renew expiry")
			}
			w = authRequest(r, "POST", "/api/admin/logout", "", cookie)
			if w.Code != http.StatusNoContent || w.Body.Len() != 0 || !a.revoked {
				t.Fatalf("logout = %d %s; revoked=%t", w.Code, w.Body, a.revoked)
			}
			cleared := w.Result().Cookies()
			if len(cleared) != 1 {
				t.Fatalf("logout cookies = %v", cleared)
			}
			c := cleared[0]
			if c.Name != cookie.Name || c.Value != "" || c.Path != cookie.Path || c.Domain != cookie.Domain || c.Secure != secure || !c.HttpOnly || c.SameSite != cookie.SameSite || c.MaxAge != -1 || !c.Expires.Before(time.Now()) {
				t.Fatalf("cleared = %+v", c)
			}
			assertAuthError(t, authRequest(r, "GET", "/api/admin/protected", "", cookie), 401, "UNAUTHENTICATED")
			assertAuthError(t, authRequest(r, "POST", "/api/admin/logout", "", cookie), 401, "UNAUTHENTICATED")
		})
	}
}
func TestAdminLoginRejectsInvalidRequests(t *testing.T) {
	r, _ := testRouter(t, false)
	for _, body := range []string{"", "{", "null", "[]", `{}`, `{"tenantSlug":"home"}`, `{"passcode":"coffee"}`, `{"tenantSlug":"home","passcode":1}`, `{"tenantSlug":"home","passcode":"coffee","extra":true}`, `{"tenantSlug":"home","passcode":"coffee"} {}`, `{"tenantSlug":"home","passcode":"` + strings.Repeat("a", 73) + `"}`, strings.Repeat(" ", 4097) + `{}`} {
		assertAuthError(t, authRequest(r, "POST", "/api/admin/login", body, nil), 400, "INVALID_REQUEST")
	}
}
func TestAdminLoginInvalidCredentials(t *testing.T) {
	r, a := testRouter(t, false)
	a.loginErr = service.ErrUnauthenticated
	first := authRequest(r, "POST", "/api/admin/login", `{"tenantSlug":"unknown","passcode":"coffee"}`, nil)
	second := authRequest(r, "POST", "/api/admin/login", `{"tenantSlug":"home","passcode":"wrong"}`, nil)
	assertAuthError(t, first, 401, "UNAUTHENTICATED")
	assertAuthError(t, second, 401, "UNAUTHENTICATED")
	if first.Body.String() != second.Body.String() {
		t.Fatal("credential errors differ")
	}
}
func TestRequireAdminRejectsMissingUnknownAndExpiredCookies(t *testing.T) {
	r, a := testRouter(t, false)
	for _, cookie := range []*http.Cookie{nil, {Name: CookieName, Value: ""}, {Name: CookieName, Value: "unknown"}} {
		assertAuthError(t, authRequest(r, "GET", "/api/admin/protected", "", cookie), 401, "UNAUTHENTICATED")
	}
	a.result.ExpiresAt = time.Now().Add(-time.Second)
	assertAuthError(t, authRequest(r, "GET", "/api/admin/protected", "", &http.Cookie{Name: CookieName, Value: a.result.Token}), 401, "UNAUTHENTICATED")
	if _, ok := TenantFromContext(context.Background()); ok {
		t.Fatal("unauthenticated context has tenant")
	}
}
func TestAdminAuthInternalErrors(t *testing.T) {
	r, a := testRouter(t, false)
	failure := errors.New("private database failure")
	a.loginErr = failure
	assertAuthError(t, authRequest(r, "POST", "/api/admin/login", `{"tenantSlug":"home","passcode":"coffee"}`, nil), 500, "INTERNAL_ERROR")
	a.authErr = failure
	cookie := &http.Cookie{Name: CookieName, Value: a.result.Token}
	assertAuthError(t, authRequest(r, "GET", "/api/admin/protected", "", cookie), 500, "INTERNAL_ERROR")
	a.authErr = nil
	a.logoutErr = failure
	w := authRequest(r, "POST", "/api/admin/logout", "", cookie)
	assertAuthError(t, w, 500, "INTERNAL_ERROR")
	if strings.Contains(w.Body.String(), failure.Error()) || a.revoked {
		t.Fatal("failed logout exposed internals or revoked session")
	}
}

func TestAdminLoginRequiresJSONContentType(t *testing.T) {
	r, a := testRouter(t, false)
	for _, contentType := range []string{"", "text/plain", "application/x-www-form-urlencoded", "multipart/form-data"} {
		req := httptest.NewRequest("POST", "/api/admin/login", strings.NewReader(`{"tenantSlug":"home","passcode":"coffee"}`))
		req.Header.Set("Content-Type", contentType)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		assertAuthError(t, w, 415, "UNSUPPORTED_MEDIA_TYPE")
	}
	if a.loginInput != (service.AdminLoginInput{}) {
		t.Fatal("non-JSON request reached login")
	}
	req := httptest.NewRequest("POST", "/api/admin/login", strings.NewReader(`{"tenantSlug":"home","passcode":"coffee"}`))
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("JSON with charset = %d", w.Code)
	}
}
