package photos

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/participants"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/public"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

const testTenant = "11111111-1111-4111-8111-111111111111"
const testSession = "22222222-2222-4222-8222-222222222222"
const testParticipant = "33333333-3333-4333-8333-333333333333"

type feedAuth struct{}

func (feedAuth) Login(context.Context, service.AdminLoginInput) (service.AdminLoginResult, error) {
	return service.AdminLoginResult{}, nil
}
func (feedAuth) Authenticate(_ context.Context, token string) (domain.Tenant, error) {
	if token != "admin-token" {
		return domain.Tenant{}, service.ErrUnauthenticated
	}
	return domain.Tenant{ID: testTenant}, nil
}
func (feedAuth) Logout(context.Context, string) error { return nil }

type feedGuestAuth struct{}

func (feedGuestAuth) AuthenticateParticipant(_ context.Context, session, token string) (service.AuthenticatedParticipant, error) {
	if session != testSession || token != "guest-token" {
		return service.AuthenticatedParticipant{}, service.ErrParticipantUnauthenticated
	}
	return service.AuthenticatedParticipant{TenantID: testTenant, SessionID: testSession, ParticipantID: testParticipant, SessionState: domain.SessionStateClosed}, nil
}

type feedStub struct {
	calls   int
	viewer  service.AssetViewer
	options service.PhotoFeedOptions
	err     error
}

func (s *feedStub) ListPhotos(_ context.Context, viewer service.AssetViewer, options service.PhotoFeedOptions) (service.PhotoFeedPage, error) {
	s.calls++
	s.viewer, s.options = viewer, options
	if s.err != nil {
		return service.PhotoFeedPage{}, s.err
	}
	return service.PhotoFeedPage{Items: []service.PhotoFeedItem{}}, nil
}

func TestPhotoFeedRoutesAndQueryValidation(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	stub := &feedStub{}
	r := chi.NewRouter()
	r.Route("/api/sessions/{sessionID}", func(r chi.Router) {
		r.Use(participants.NewAuth(feedGuestAuth{}, logger).RequireParticipant)
		NewHandler(stub, logger).RegisterParticipantRoutes(r)
	})
	r.Route("/api/admin", func(r chi.Router) {
		r.Use(admin.NewHandler(feedAuth{}, false, logger).RequireAdmin)
		NewHandler(stub, logger).RegisterAdminRoutes(r)
	})
	request := func(path, role string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		if role == "admin" {
			req.AddCookie(&http.Cookie{Name: admin.CookieName, Value: "admin-token"})
		}
		if role == "guest" {
			req.AddCookie(&http.Cookie{Name: public.ParticipantCookieName(testSession), Value: "guest-token"})
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	guestPath := "/api/sessions/" + testSession + "/photos"
	adminPath := "/api/admin/sessions/" + testSession + "/photos"
	if w := request(guestPath, ""); w.Code != 401 {
		t.Fatalf("guest auth: %d", w.Code)
	}
	if w := request(adminPath, ""); w.Code != 401 {
		t.Fatalf("admin auth: %d", w.Code)
	}
	if stub.calls != 0 {
		t.Fatalf("unauthorized requests reached feed: %d", stub.calls)
	}
	if w := request(guestPath, "guest"); w.Code != 200 || w.Header().Get("Cache-Control") != "private, no-store" || w.Body.String() != `{"items":[],"nextCursor":null}`+"\n" {
		t.Fatalf("guest response: %d %s", w.Code, w.Body)
	}
	if stub.viewer.Admin || stub.viewer.ParticipantID != testParticipant || stub.options.Limit != 30 {
		t.Fatalf("guest call: %+v %+v", stub.viewer, stub.options)
	}
	if w := request(adminPath+"?limit=100&visible=1", "admin"); w.Code != 200 {
		t.Fatalf("admin response: %d %s", w.Code, w.Body)
	}
	if !stub.viewer.Admin || stub.viewer.TenantID != testTenant || !stub.options.VisibleOnly || stub.options.Limit != 100 {
		t.Fatalf("admin call: %+v %+v", stub.viewer, stub.options)
	}
	for _, path := range []string{
		guestPath + "?visible=1", guestPath + "?limit=0", guestPath + "?limit=101", guestPath + "?limit=1&limit=2",
		adminPath + "?visible=0", adminPath + "?cursor=", adminPath + "?unknown=1",
	} {
		role := "guest"
		if len(path) >= len("/api/admin") && path[:len("/api/admin")] == "/api/admin" {
			role = "admin"
		}
		w := request(path, role)
		if w.Code != 400 {
			t.Fatalf("invalid query %s: %d %s", path, w.Code, w.Body)
		}
		var envelope struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil || envelope.Error.Code == "" {
			t.Fatalf("error envelope %s: %s %v", path, w.Body, err)
		}
	}
	if stub.calls != 2 {
		t.Fatalf("invalid queries reached feed: %d", stub.calls)
	}
	if w := request("/api/sessions/99999999-9999-4999-8999-999999999999/photos", "guest"); w.Code != 401 {
		t.Fatalf("cross-session guest: %d", w.Code)
	}
}
