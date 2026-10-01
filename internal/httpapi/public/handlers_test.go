package public

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	NewHandler(s, nil, false, slog.New(slog.NewTextHandler(io.Discard, nil))).RegisterRoutes(r)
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

type participantJoinService struct {
	input  service.JoinOrResumeParticipantInput
	result service.JoinOrResumeParticipantResult
	err    error
	calls  int
}

func (s *participantJoinService) JoinOrResumeParticipant(_ context.Context, input service.JoinOrResumeParticipantInput) (service.JoinOrResumeParticipantResult, error) {
	s.calls++
	s.input = input
	return s.result, s.err
}

func joinRouter(sessions SessionService, participants ParticipantService, secure bool) http.Handler {
	r := chi.NewRouter()
	NewHandler(sessions, participants, secure, slog.New(slog.NewTextHandler(io.Discard, nil))).RegisterRoutes(r)
	return r
}

func TestJoinOrResumeParticipantResponseAndCookie(t *testing.T) {
	const sessionID = "00000000-0000-0000-0000-000000000001"
	session := &publicSessionService{result: domain.PublicSession{ID: sessionID, Name: "Cafe Night", State: domain.SessionStateOpen}}
	joinedAt := time.Date(2026, 9, 24, 12, 0, 0, 0, time.UTC)
	for _, created := range []bool{true, false} {
		participants := &participantJoinService{result: service.JoinOrResumeParticipantResult{
			Participant: service.JoinedParticipant{ID: "participant-1", DisplayName: "Alex", JoinedAt: joinedAt},
			Session:     service.JoinedSession{ID: sessionID, Name: "Cafe Night", State: domain.SessionStateOpen},
			Token:       "private-token", Created: created,
		}}
		req := httptest.NewRequest(http.MethodPost, "/sessions/cafe-night/participants", strings.NewReader(`{"displayName":"Alex"}`))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: ParticipantCookieName(sessionID), Value: "old-token"})
		recorder := httptest.NewRecorder()
		joinRouter(session, participants, true).ServeHTTP(recorder, req)
		wantStatus := http.StatusOK
		if created {
			wantStatus = http.StatusCreated
		}
		if recorder.Code != wantStatus || participants.calls != 1 || participants.input.ExistingToken != "old-token" ||
			participants.input.PublicSlug != "cafe-night" || participants.input.DisplayName != "Alex" {
			t.Fatalf("join status=%d input=%+v body=%s", recorder.Code, participants.input, recorder.Body.String())
		}
		if strings.Contains(recorder.Body.String(), "private-token") || strings.Contains(recorder.Body.String(), "created") ||
			!strings.Contains(recorder.Body.String(), `"displayName":"Alex"`) {
			t.Fatalf("join response exposed private fields or omitted participant: %s", recorder.Body.String())
		}
		cookies := recorder.Result().Cookies()
		if len(cookies) != 1 || cookies[0].Name != ParticipantCookieName(sessionID) || cookies[0].Value != "private-token" ||
			cookies[0].Path != "/api" || !cookies[0].HttpOnly || !cookies[0].Secure ||
			cookies[0].SameSite != http.SameSiteLaxMode || cookies[0].MaxAge != int(ParticipantCookieLifetime.Seconds()) {
			t.Fatalf("participant cookie = %+v", cookies)
		}
		if recorder.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("Cache-Control = %q", recorder.Header().Get("Cache-Control"))
		}
	}
}

func TestJoinOrResumeParticipantRequestAndServiceErrors(t *testing.T) {
	const sessionID = "00000000-0000-0000-0000-000000000001"
	cases := []struct {
		body, contentType string
		err               error
		status            int
		code              string
	}{
		{body: `{"displayName":"Alex"}`, contentType: "text/plain", status: 415, code: "UNSUPPORTED_MEDIA_TYPE"},
		{body: `{"displayName":`, contentType: "application/json", status: 400, code: "INVALID_REQUEST"},
		{body: `{"displayName":"Alex","other":1}`, contentType: "application/json", status: 400, code: "INVALID_REQUEST"},
		{body: `{"displayName":"Alex"} {}`, contentType: "application/json", status: 400, code: "INVALID_REQUEST"},
		{body: `{"displayName":""}`, contentType: "application/json", err: fmt.Errorf("%w: displayName is required", service.ErrInvalidInput), status: 400, code: "INVALID_REQUEST"},
		{body: `{"displayName":"Alex"}`, contentType: "application/json", err: service.ErrNotFound, status: 404, code: "NOT_FOUND"},
		{body: `{"displayName":"Alex"}`, contentType: "application/json", err: service.ErrParticipantNameTaken, status: 409, code: "PARTICIPANT_NAME_TAKEN"},
		{body: `{"displayName":"Alex"}`, contentType: "application/json", err: service.ErrConflict, status: 409, code: "CONFLICT"},
		{body: `{"displayName":"Alex"}`, contentType: "application/json", err: errors.New("private database detail"), status: 500, code: "INTERNAL_ERROR"},
	}
	for _, test := range cases {
		sessions := &publicSessionService{result: domain.PublicSession{ID: sessionID}}
		participants := &participantJoinService{err: test.err}
		req := httptest.NewRequest(http.MethodPost, "/sessions/cafe-night/participants", strings.NewReader(test.body))
		req.Header.Set("Content-Type", test.contentType)
		recorder := httptest.NewRecorder()
		joinRouter(sessions, participants, false).ServeHTTP(recorder, req)
		var result response.APIError
		if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if recorder.Code != test.status || result.Error.Code != test.code || result.Error.Message == "" {
			t.Fatalf("body=%q status=%d error=%+v", test.body, recorder.Code, result)
		}
		if test.status == 500 && strings.Contains(recorder.Body.String(), test.err.Error()) {
			t.Fatalf("internal error leaked: %s", recorder.Body.String())
		}
		if len(recorder.Result().Cookies()) != 0 {
			t.Fatalf("error response set a participant cookie")
		}
	}
}
