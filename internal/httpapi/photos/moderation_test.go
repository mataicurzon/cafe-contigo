package photos

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

const moderationAsset = "44444444-4444-4444-8444-444444444444"

type moderationStub struct {
	calls  int
	hidden bool
	err    error
}

func (s *moderationStub) SetPhotoHidden(_ context.Context, _, _, _ string, hidden bool) (service.PhotoModerationResult, error) {
	s.calls++
	s.hidden = hidden
	return service.PhotoModerationResult{AssetID: moderationAsset, Hidden: hidden}, s.err
}
func (s *moderationStub) DeletePhoto(context.Context, string, string, string) (service.PhotoDeletionResult, error) {
	s.calls++
	return service.PhotoDeletionResult{AssetID: moderationAsset, Deleted: true}, s.err
}

func TestPhotoModerationRoutes(t *testing.T) {
	stub := &moderationStub{}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	r := chi.NewRouter()
	r.Route("/api/admin", func(r chi.Router) {
		r.Use(admin.NewHandler(feedAuth{}, false, logger).RequireAdmin)
		NewHandler(nil, logger).WithModeration(stub).RegisterAdminRoutes(r)
	})
	path := "/api/admin/sessions/" + testSession + "/photos/" + moderationAsset
	request := func(method, body string, authorized bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if authorized {
			req.AddCookie(&http.Cookie{Name: admin.CookieName, Value: "admin-token"})
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	if w := request(http.MethodPatch, `{"hidden":true}`, false); w.Code != 401 || stub.calls != 0 {
		t.Fatalf("unauthenticated patch: %d", w.Code)
	}
	for _, body := range []string{`{}`, `{"hidden":null}`, `{"hidden":"yes"}`, `{"hidden":true,"extra":1}`, `{"hidden":true}{"hidden":false}`} {
		if w := request(http.MethodPatch, body, true); w.Code != 400 {
			t.Fatalf("invalid %q: %d %s", body, w.Code, w.Body)
		}
	}
	if stub.calls != 0 {
		t.Fatalf("invalid requests reached service: %d", stub.calls)
	}
	if w := request(http.MethodPatch, `{"hidden":true}`, true); w.Code != 200 || !stub.hidden {
		t.Fatalf("hide: %d %s", w.Code, w.Body)
	}
	if w := request(http.MethodPatch, `{"hidden":false}`, true); w.Code != 200 || stub.hidden {
		t.Fatalf("restore: %d %s", w.Code, w.Body)
	}
	if w := request(http.MethodDelete, "", true); w.Code != 200 || !strings.Contains(w.Body.String(), `"deleted":true`) {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	stub.err = service.ErrNotFound
	if w := request(http.MethodDelete, "", true); w.Code != 404 {
		t.Fatalf("missing asset: %d", w.Code)
	}
}
