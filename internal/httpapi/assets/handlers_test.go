package assets

import (
	"bytes"
	"context"
	"crypto/sha256"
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
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/participants"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/public"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

const (
	routeTenant      = "00000000-0000-4000-8000-000000000001"
	routeSession     = "00000000-0000-4000-8000-000000000002"
	routeAsset       = "00000000-0000-4000-8000-000000000003"
	routeParticipant = "00000000-0000-4000-8000-000000000004"
)

type fakeParticipantAuth struct{}

func (fakeParticipantAuth) AuthenticateParticipant(_ context.Context, session, token string) (service.AuthenticatedParticipant, error) {
	if token != "guest-token" || session != routeSession {
		return service.AuthenticatedParticipant{}, service.ErrParticipantUnauthenticated
	}
	return service.AuthenticatedParticipant{TenantID: routeTenant, SessionID: routeSession, ParticipantID: routeParticipant, SessionState: domain.SessionStateClosed}, nil
}

type fakeAdminAuth struct{}

func (fakeAdminAuth) Login(context.Context, service.AdminLoginInput) (service.AdminLoginResult, error) {
	return service.AdminLoginResult{}, nil
}
func (fakeAdminAuth) Authenticate(_ context.Context, token string) (domain.Tenant, error) {
	if token != "admin-token" {
		return domain.Tenant{}, service.ErrUnauthenticated
	}
	return domain.Tenant{ID: routeTenant}, nil
}
func (fakeAdminAuth) Logout(context.Context, string) error { return nil }

type fakeAssetReads struct {
	calls   int
	viewer  service.AssetViewer
	preview bool
	err     error
	corrupt bool
}

func (s *fakeAssetReads) OpenAsset(_ context.Context, viewer service.AssetViewer, asset string, preview bool) (service.AssetRead, error) {
	s.calls++
	s.viewer, s.preview = viewer, preview
	if s.err != nil {
		return service.AssetRead{}, s.err
	}
	if viewer.TenantID != routeTenant || viewer.SessionID != routeSession || asset != routeAsset {
		return service.AssetRead{}, service.ErrNotFound
	}
	data := []byte("original bytes")
	contentType := "image/png"
	if preview {
		data, contentType = []byte("preview bytes"), "image/jpeg"
	}
	digest := sha256.Sum256(data)
	if s.corrupt && !preview {
		data = append([]byte(nil), data...)
		data[0] ^= 1
	}
	return service.AssetRead{Body: io.NopCloser(bytes.NewReader(data)), ContentType: contentType, Filename: "../../cat\r\nX-Evil: yes.webp", Size: int64(len(data)), SHA256: digest[:]}, nil
}

func assetRouter(reads *fakeAssetReads) http.Handler {
	r := chi.NewRouter()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := NewHandler(reads, log)
	r.Route("/api/sessions/{sessionID}", func(r chi.Router) {
		r.Use(participants.NewAuth(fakeParticipantAuth{}, log).RequireParticipant)
		h.RegisterParticipantRoutes(r)
	})
	r.Route("/api/admin", func(r chi.Router) {
		r.Use(admin.NewHandler(fakeAdminAuth{}, false, log).RequireAdmin)
		h.RegisterAdminRoutes(r)
	})
	return r
}

func readRequest(router http.Handler, path, token string, isAdmin bool) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, path, nil)
	if token != "" {
		name := public.ParticipantCookieName(routeSession)
		if isAdmin {
			name = admin.CookieName
		}
		request.AddCookie(&http.Cookie{Name: name, Value: token})
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, request)
	return w
}

func TestProtectedAssetRoutesAndHeaders(t *testing.T) {
	reads := &fakeAssetReads{}
	router := assetRouter(reads)
	guest := "/api/sessions/" + routeSession + "/assets/" + routeAsset
	adminPath := "/api/admin/sessions/" + routeSession + "/assets/" + routeAsset
	for _, tc := range []struct {
		name, path, token        string
		admin, preview, download bool
		wantType, wantBody       string
	}{
		{"participant preview after close", guest + "/preview", "guest-token", false, true, false, "image/jpeg", "preview bytes"},
		{"participant original", guest + "/content", "guest-token", false, false, false, "image/png", "original bytes"},
		{"participant download", guest + "/content?download=1", "guest-token", false, false, true, "image/png", "original bytes"},
		{"admin preview", adminPath + "/preview", "admin-token", true, true, false, "image/jpeg", "preview bytes"},
		{"admin download", adminPath + "/content?download=1", "admin-token", true, false, true, "image/png", "original bytes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := readRequest(router, tc.path, tc.token, tc.admin)
			if w.Code != http.StatusOK || w.Body.String() != tc.wantBody {
				t.Fatalf("status=%d body=%q", w.Code, w.Body.String())
			}
			if w.Header().Get("Content-Type") != tc.wantType || w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Cache-Control") != "private, no-store" {
				t.Fatalf("headers: %v", w.Header())
			}
			if tc.download {
				disposition := w.Header().Get("Content-Disposition")
				if !strings.HasPrefix(disposition, "attachment;") || strings.Contains(disposition, "..") || strings.Contains(disposition, "X-Evil:") || !strings.Contains(disposition, "filename=") {
					t.Fatalf("unsafe disposition: %q", disposition)
				}
			} else if w.Header().Get("Content-Disposition") != "inline" {
				t.Fatalf("inline disposition: %q", w.Header().Get("Content-Disposition"))
			}
			if reads.preview != tc.preview {
				t.Fatalf("preview requested = %v", reads.preview)
			}
			if reads.viewer.Admin != tc.admin || tc.admin && reads.viewer.ParticipantID != "" || !tc.admin && reads.viewer.ParticipantID != routeParticipant {
				t.Fatalf("viewer = %+v", reads.viewer)
			}
		})
	}
}

func TestProtectedAssetRoutesDenyAndReportFailures(t *testing.T) {
	reads := &fakeAssetReads{}
	router := assetRouter(reads)
	path := "/api/sessions/" + routeSession + "/assets/" + routeAsset + "/content"
	for _, tc := range []struct {
		name, token string
		want        int
	}{
		{"no credential", "", http.StatusUnauthorized},
		{"bad credential", "bad-token", http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := readRequest(router, path, tc.token, false)
			if w.Code != tc.want || reads.calls != 0 {
				t.Fatalf("status=%d calls=%d", w.Code, reads.calls)
			}
		})
	}
	reads.err = service.ErrNotFound
	w := readRequest(router, path, "guest-token", false)
	if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), routeAsset) {
		t.Fatalf("not found: %d %q", w.Code, w.Body.String())
	}
	reads.err = errors.New("private storage failure")
	w = readRequest(router, path, "guest-token", false)
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "private storage") {
		t.Fatalf("storage failure: %d %q", w.Code, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("cache policy: %v", w.Header())
	}
}

func TestOriginalDownloadAbortsOnChangedBytes(t *testing.T) {
	reads := &fakeAssetReads{corrupt: true}
	router := assetRouter(reads)
	defer func() {
		if recovered := recover(); recovered != http.ErrAbortHandler {
			t.Errorf("expected aborted original download, got %v", recovered)
		}
	}()
	readRequest(router, "/api/sessions/"+routeSession+"/assets/"+routeAsset+"/content?download=1", "guest-token", false)
}
