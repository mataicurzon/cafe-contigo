package public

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
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

type publicSessionService struct {
	result domain.PublicSession
	err    error
	slug   string
}

func (s *publicSessionService) GetPublicSession(_ context.Context, slug string) (domain.PublicSession, error) {
	s.slug = slug
	return s.result, s.err
}

func publicRouter(s SessionService) http.Handler {
	r := chi.NewRouter()
	NewHandler(s, slog.New(slog.NewTextHandler(io.Discard, nil))).RegisterRoutes(r)
	return r
}

func TestGetPublicSession(t *testing.T) {
	want := domain.PublicSession{
		ID:          "00000000-0000-0000-0000-000000000001",
		PublicSlug:  "cafe-night",
		Name:        "Cafe Night",
		Description: "Coffee with friends",
		State:       domain.SessionStateOpen,
	}
	sessions := &publicSessionService{result: want}
	request := httptest.NewRequest(http.MethodGet, "/sessions/cafe-night", nil)
	responseRecorder := httptest.NewRecorder()
	publicRouter(sessions).ServeHTTP(responseRecorder, request)

	if responseRecorder.Code != http.StatusOK || sessions.slug != want.PublicSlug {
		t.Fatalf("status = %d, slug = %q, body = %s", responseRecorder.Code, sessions.slug, responseRecorder.Body)
	}
	if got := strings.TrimSpace(responseRecorder.Body.String()); got != `{"id":"00000000-0000-0000-0000-000000000001","publicSlug":"cafe-night","name":"Cafe Night","description":"Coffee with friends","state":"OPEN"}` {
		t.Fatalf("public response = %s", got)
	}
}

func TestGetPublicSessionErrors(t *testing.T) {
	for _, test := range []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{name: "unknown slug", err: service.ErrNotFound, status: http.StatusNotFound, code: "NOT_FOUND"},
		{name: "database failure", err: errors.New("private database detail"), status: http.StatusInternalServerError, code: "INTERNAL_ERROR"},
	} {
		t.Run(test.name, func(t *testing.T) {
			responseRecorder := httptest.NewRecorder()
			publicRouter(&publicSessionService{err: test.err}).ServeHTTP(
				responseRecorder,
				httptest.NewRequest(http.MethodGet, "/sessions/missing", nil),
			)
			var body response.APIError
			if err := json.Unmarshal(responseRecorder.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if responseRecorder.Code != test.status || body.Error.Code != test.code || body.Error.Message == "" {
				t.Fatalf("status = %d, body = %+v", responseRecorder.Code, body)
			}
			if strings.Contains(responseRecorder.Body.String(), test.err.Error()) {
				t.Fatal("response exposed internal error")
			}
		})
	}
}

func TestGetPublicSessionWithoutConfiguredService(t *testing.T) {
	responseRecorder := httptest.NewRecorder()
	publicRouter(nil).ServeHTTP(responseRecorder, httptest.NewRequest(http.MethodGet, "/sessions/cafe-night", nil))
	if responseRecorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, body = %s", responseRecorder.Code, responseRecorder.Body)
	}
}
