package sessions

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

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

type fakeAuth struct{}

func (fakeAuth) Login(context.Context, service.AdminLoginInput) (service.AdminLoginResult, error) {
	return service.AdminLoginResult{}, nil
}
func (fakeAuth) Authenticate(context.Context, string) (domain.Tenant, error) {
	return domain.Tenant{ID: "tenant-from-cookie"}, nil
}
func (fakeAuth) Logout(context.Context, string) error { return nil }

type fakeSessions struct {
	err        error
	calls      int
	tenant, id string
	create     service.CreateSessionInput
	update     domain.SessionChanges
}

func (s *fakeSessions) ListSessions(_ context.Context, tenant string) ([]domain.Session, error) {
	s.calls++
	s.tenant = tenant
	return []domain.Session{}, s.err
}
func (s *fakeSessions) CreateSession(_ context.Context, tenant string, in service.CreateSessionInput) (domain.Session, error) {
	s.calls++
	s.tenant = tenant
	s.create = in
	return domain.Session{ID: "created-id", State: domain.SessionStateDraft}, s.err
}
func (s *fakeSessions) GetSession(_ context.Context, tenant, id string) (domain.Session, error) {
	s.calls++
	s.tenant = tenant
	s.id = id
	return domain.Session{ID: id}, s.err
}
func (s *fakeSessions) UpdateSession(_ context.Context, tenant, id string, in domain.SessionChanges) (domain.Session, error) {
	s.calls++
	s.tenant = tenant
	s.id = id
	s.update = in
	return domain.Session{ID: id}, s.err
}
func (s *fakeSessions) OpenSession(ctx context.Context, tenant, id string) (domain.Session, error) {
	return s.GetSession(ctx, tenant, id)
}
func (s *fakeSessions) CloseSession(ctx context.Context, tenant, id string) (domain.Session, error) {
	return s.GetSession(ctx, tenant, id)
}

func handlerRouter(repo SessionService) http.Handler {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	r := chi.NewRouter()
	r.Use(admin.NewHandler(fakeAuth{}, false, logger).RequireAdmin)
	NewHandler(repo, logger).RegisterAdminRoutes(r)
	return r
}
func sessionRequest(r http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: admin.CookieName, Value: "valid"})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}
func TestSessionHandlersRejectMalformedRequests(t *testing.T) {
	for _, method := range []string{"POST", "PATCH"} {
		path := "/sessions"
		if method == "PATCH" {
			path += "/session-id"
		}
		bodies := []string{"", "{", "null", "[]", `{"name":1}`, `{"state":"OPEN"}`, `{"tenantID":"someone-else"}`, `{"startsAt":"not-a-time"}`, `{"endsAt":"2026-09-24"}`, `{} {}`, strings.Repeat(" ", 65537) + `{}`}
		if method == "PATCH" {
			bodies = append(bodies, `{"name":null}`, `{"description":null}`, `{"publicSlug":null}`)
		}
		for _, body := range bodies {
			repo := &fakeSessions{}
			w := sessionRequest(handlerRouter(repo), method, path, body)
			if w.Code != 400 || repo.calls != 0 {
				t.Fatalf("%s body %.80q: status=%d calls=%d response=%s", method, body, w.Code, repo.calls, w.Body)
			}
		}
	}
}
func TestSessionHandlersPreservePatchSemantics(t *testing.T) {
	repo := &fakeSessions{}
	r := handlerRouter(repo)
	w := sessionRequest(r, "PATCH", "/sessions/session-id", `{"description":"","startsAt":null,"endsAt":"2026-09-24T12:00:00Z"}`)
	if w.Code != 200 || repo.tenant != "tenant-from-cookie" || repo.id != "session-id" {
		t.Fatalf("patch=%d tenant=%s id=%s", w.Code, repo.tenant, repo.id)
	}
	if repo.update.Name != nil || repo.update.PublicSlug != nil || repo.update.Description == nil || *repo.update.Description != "" || !repo.update.SetStartsAt || repo.update.StartsAt != nil || !repo.update.SetEndsAt || repo.update.EndsAt == nil {
		t.Fatalf("patch=%+v", repo.update)
	}
	w = sessionRequest(r, "PATCH", "/sessions/session-id", `{}`)
	if w.Code != 200 || repo.update.SetStartsAt || repo.update.SetEndsAt {
		t.Fatalf("omitted timestamps=%+v", repo.update)
	}
	w = sessionRequest(r, "POST", "/sessions", `{"name":"Coffee","publicSlug":"coffee","startsAt":"2026-09-24T12:00:00-07:00"}`)
	if w.Code != 201 || w.Header().Get("Location") != "/api/admin/sessions/created-id" || repo.create.StartsAt == nil || repo.tenant != "tenant-from-cookie" {
		t.Fatalf("create=%d input=%+v", w.Code, repo.create)
	}
}
func TestSessionHandlerErrors(t *testing.T) {
	for _, test := range []struct {
		err    error
		status int
		code   string
	}{
		{service.ErrInvalidInput, 400, "INVALID_REQUEST"}, {service.ErrNotFound, 404, "NOT_FOUND"}, {service.ErrConflict, 409, "CONFLICT"}, {errors.New("private database details"), 500, "INTERNAL_ERROR"},
	} {
		repo := &fakeSessions{err: test.err}
		w := sessionRequest(handlerRouter(repo), "GET", "/sessions/session-id", "")
		var body response.APIError
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if w.Code != test.status || body.Error.Code != test.code {
			t.Fatalf("error=%d %+v", w.Code, body)
		}
		if test.status == 500 && strings.Contains(w.Body.String(), test.err.Error()) {
			t.Fatal("database error exposed")
		}
	}
	r := handlerRouter(nil)
	for _, path := range []string{"/sessions/session-id/open", "/sessions/session-id/close"} {
		if w := sessionRequest(r, "POST", path, ""); w.Code != 500 {
			t.Fatalf("unconfigured handler=%d", w.Code)
		}
	}
}
func TestSessionHandlersRequireJSON(t *testing.T) {
	for _, method := range []string{"POST", "PATCH"} {
		path := "/sessions"
		if method == "PATCH" {
			path += "/session-id"
		}
		repo := &fakeSessions{}
		req := httptest.NewRequest(method, path, strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "text/plain")
		req.AddCookie(&http.Cookie{Name: admin.CookieName, Value: "valid"})
		w := httptest.NewRecorder()
		handlerRouter(repo).ServeHTTP(w, req)
		if w.Code != 415 || repo.calls != 0 {
			t.Fatalf("non JSON request=%d calls=%d", w.Code, repo.calls)
		}
	}
}
