package httpapi

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"

	"github.com/go-chi/chi/v5"
	"strings"
	"testing"
	"testing/fstest"
)

func TestRouter(t *testing.T) {
	frontend := fstest.MapFS{
		"index.html":    &fstest.MapFile{Data: []byte("<!doctype html><title>Cafe Contigo</title>")},
		"assets/app.js": &fstest.MapFile{Data: []byte("console.log('loaded')")},
	}
	router := NewRouter(RouterDeps{FrontendAssets: frontend})

	t.Run("health endpoint", func(t *testing.T) {
		response := request(t, router, http.MethodGet, "/api/healthz")

		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
		}

		var body map[string]string
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if body["status"] != "ok" {
			t.Fatalf("status body = %q, want %q", body["status"], "ok")
		}
	})

	for _, path := range []string{"/", "/app/dashboard", "/s/cafe-contigo"} {
		t.Run("SPA fallback "+path, func(t *testing.T) {
			response := request(t, router, http.MethodGet, path)

			if response.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
			}
			if !strings.Contains(response.Body.String(), "Cafe Contigo") {
				t.Fatalf("body = %q, want SPA index", response.Body.String())
			}
		})
	}

	t.Run("frontend asset", func(t *testing.T) {
		response := request(t, router, http.MethodGet, "/assets/app.js")

		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
		}
		if response.Body.String() != "console.log('loaded')" {
			t.Fatalf("body = %q, want frontend asset", response.Body.String())
		}
	})

	for _, path := range []string{
		"/api",
		"/api/",
		"/api/does-not-exist",
		"/api/admin/does-not-exist",
		"/api/sessions/session-id/does-not-exist",
	} {
		t.Run("API not found "+path, func(t *testing.T) {
			response := request(t, router, http.MethodGet, path)

			if response.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want %d", response.Code, http.StatusNotFound)
			}
			if contentType := response.Header().Get("Content-Type"); contentType != "application/json" {
				t.Fatalf("Content-Type = %q, want application/json", contentType)
			}

			var body APIError
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if body.Error.Code != "NOT_FOUND" {
				t.Fatalf("error code = %q, want NOT_FOUND", body.Error.Code)
			}
		})
	}
}

func TestSPAHandlerRejectsUnsupportedMethods(t *testing.T) {
	handler := NewSPAHandler(fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("SPA")},
	})

	response := request(t, handler, http.MethodPost, "/app/dashboard")

	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusMethodNotAllowed)
	}
}

func TestSPAHandlerReportsFilesystemErrors(t *testing.T) {
	handler := NewSPAHandler(errorFS{})

	response := request(t, handler, http.MethodGet, "/assets/app.js")

	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusInternalServerError)
	}
}

type errorFS struct{}

func (errorFS) Open(string) (fs.File, error) {
	return nil, fs.ErrInvalid
}

func request(t *testing.T, handler http.Handler, method string, path string) *httptest.ResponseRecorder {
	t.Helper()

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(method, path, nil))

	return response
}

func TestAllAdminRoutesRequireAuthentication(t *testing.T) {
	router := NewRouter(RouterDeps{})
	routes := router.(chi.Routes)
	count := 0
	err := chi.Walk(routes, func(method, route string, handler http.Handler, middlewares ...func(http.Handler) http.Handler) error {
		if !strings.HasPrefix(route, "/api/admin/") || route == "/api/admin/login" {
			return nil
		}
		count++
		path := regexp.MustCompile(`\{[^}]+\}`).ReplaceAllString(route, "test-id")
		w := request(t, router, method, path)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s = %d, want 401", method, path, w.Code)
		}
		var body APIError
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Error.Code != "UNAUTHENTICATED" {
			t.Errorf("%s %s: body = %s", method, path, w.Body)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count == 0 {
		t.Fatal("no protected routes exercised")
	}
}
