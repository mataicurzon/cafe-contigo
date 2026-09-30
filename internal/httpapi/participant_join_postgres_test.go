package httpapi_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/public"
	"github.com/mataicurzon/cafe-contigo/internal/service"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

type participantJoinResponse struct {
	Participant struct {
		ID          string    `json:"id"`
		DisplayName string    `json:"displayName"`
		JoinedAt    time.Time `json:"joinedAt"`
	} `json:"participant"`
	Session struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		State string `json:"state"`
	} `json:"session"`
}

func TestParticipantJoinWithPostgres(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set TEST_DATABASE_URL to a migrated Postgres database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	suffix := strings.ToLower(rand.Text())
	newTenant := func(slug string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO tenants (slug, name, admin_passcode_hash)
			VALUES ($1, 'Guest test', 'test-hash') RETURNING id::text`, slug).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cleanupCancel()
			if _, err := pool.Exec(cleanupCtx, "DELETE FROM tenants WHERE id = $1", id); err != nil {
				t.Errorf("clean up test tenant: %v", err)
			}
		})
		return id
	}
	newSession := func(tenantID, slug, state string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO sessions (tenant_id, public_slug, name, state)
			VALUES ($1, $2, 'Guest test session', $3) RETURNING id::text`, tenantID, slug, state).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	tenantA := newTenant("join-test-a-" + suffix)
	tenantB := newTenant("join-test-b-" + suffix)
	sessionA := newSession(tenantA, "join-test-open-a-"+suffix, "OPEN")
	sessionB := newSession(tenantB, "join-test-open-b-"+suffix, "OPEN")
	sessionRace := newSession(tenantA, "join-test-race-"+suffix, "OPEN")
	newSession(tenantA, "join-test-draft-"+suffix, "DRAFT")
	queries := database.New(pool)
	repository := &store.Store{Queries: queries}
	sessions := service.NewSessionService(repository)
	participantService := service.NewParticipantService(repository)
	router := httpapi.NewRouter(httpapi.RouterDeps{
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Sessions: sessions, PublicSessions: sessions,
		ParticipantJoin:    participantService,
		ParticipantAuth:    participantService,
		ParticipantContext: participantService,
	})
	join := func(slug, name string, cookie *http.Cookie) (*httptest.ResponseRecorder, participantJoinResponse) {
		t.Helper()
		payload, err := json.Marshal(map[string]string{"displayName": name})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/public/sessions/"+slug+"/participants", strings.NewReader(string(payload))).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, req)
		var result participantJoinResponse
		if recorder.Code == 200 || recorder.Code == 201 {
			if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
		}
		return recorder, result
	}
	me := func(sessionID string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/sessions/"+sessionID+"/me", nil).WithContext(ctx)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, req)
		return recorder
	}
	lookup := func(slug string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/public/sessions/"+slug, nil).WithContext(ctx)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, req)
		return recorder
	}
	assertMe := func(response *httptest.ResponseRecorder, participantID, state string, balance float64) {
		t.Helper()
		if response.Code != http.StatusOK {
			t.Fatalf("/me status=%d body=%s", response.Code, response.Body)
		}
		var body map[string]any
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if len(body) != 5 || body["balance"] != balance || body["activeOrderCount"] != float64(0) || body["maxUploadBytes"] != float64(40_000_000) {
			t.Fatalf("/me fields = %#v", body)
		}
		session, ok := body["session"].(map[string]any)
		if !ok || len(session) != 3 || session["id"] != sessionA || session["name"] != "Guest test session" || session["state"] != state {
			t.Fatalf("/me session = %#v", body["session"])
		}
		participant, ok := body["participant"].(map[string]any)
		if !ok || len(participant) != 2 || participant["id"] != participantID || participant["displayName"] != "Alex Doe" {
			t.Fatalf("/me participant = %#v", body["participant"])
		}
	}
	slugA := "join-test-open-a-" + suffix
	slugB := "join-test-open-b-" + suffix
	if response := lookup(slugA); response.Code != http.StatusOK ||
		!strings.Contains(response.Body.String(), `"publicSlug":"`+slugA+`"`) ||
		!strings.Contains(response.Body.String(), `"state":"OPEN"`) {
		t.Fatalf("public session lookup status=%d body=%s", response.Code, response.Body)
	}
	firstResponse, first := join(slugA, "  Alex   Doe ", nil)
	if firstResponse.Code != 201 || first.Participant.ID == "" || first.Participant.DisplayName != "Alex Doe" ||
		first.Session.ID != sessionA || first.Session.State != "OPEN" || first.Participant.JoinedAt.IsZero() {
		t.Fatalf("first join status=%d response=%+v body=%s", firstResponse.Code, first, firstResponse.Body)
	}
	cookies := firstResponse.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != public.ParticipantCookieName(sessionA) ||
		!cookies[0].HttpOnly || cookies[0].Path != "/api" || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("first join cookie = %+v", cookies)
	}
	firstCookie := cookies[0]
	if response := me(sessionA, nil); response.Code != 401 ||
		!strings.Contains(response.Body.String(), `"code":"UNAUTHENTICATED"`) {
		t.Fatalf("missing participant cookie status=%d body=%s", response.Code, response.Body)
	}
	invalidCookie := &http.Cookie{Name: public.ParticipantCookieName(sessionA), Value: "invalid-token"}
	if response := me(sessionA, invalidCookie); response.Code != 401 ||
		!strings.Contains(response.Body.String(), `"code":"UNAUTHENTICATED"`) {
		t.Fatalf("invalid participant cookie status=%d body=%s", response.Code, response.Body)
	}
	if response := me(sessionA, &http.Cookie{Name: admin.CookieName, Value: firstCookie.Value}); response.Code != 401 ||
		!strings.Contains(response.Body.String(), `"code":"UNAUTHENTICATED"`) {
		t.Fatalf("admin cookie on participant route status=%d body=%s", response.Code, response.Body)
	}
	assertMe(me(sessionA, firstCookie), first.Participant.ID, "OPEN", 0)
	foreignMeCookie := &http.Cookie{Name: public.ParticipantCookieName(sessionB), Value: firstCookie.Value}
	if response := me(sessionB, foreignMeCookie); response.Code != 401 ||
		strings.Contains(response.Body.String(), first.Participant.ID) {
		t.Fatalf("cross-session /me status=%d body=%s", response.Code, response.Body)
	}
	tokenHash := sha256.Sum256([]byte(firstCookie.Value))
	var storedHash string
	if err := pool.QueryRow(ctx, "SELECT browser_token_hash FROM participants WHERE id = $1", first.Participant.ID).Scan(&storedHash); err != nil {
		t.Fatal(err)
	}
	if storedHash != hex.EncodeToString(tokenHash[:]) || storedHash == firstCookie.Value {
		t.Fatal("raw participant token persisted")
	}
	tokenResponse, tokenResume := join(slugA, "A different name", firstCookie)
	if tokenResponse.Code != 200 || tokenResume.Participant.ID != first.Participant.ID ||
		tokenResponse.Result().Cookies()[0].Value != firstCookie.Value {
		t.Fatalf("token resume status=%d response=%+v", tokenResponse.Code, tokenResume)
	}
	nameResponse, nameResume := join(slugA, "alex doe", nil)
	if nameResponse.Code != 200 || nameResume.Participant.ID != first.Participant.ID ||
		nameResponse.Result().Cookies()[0].Value == firstCookie.Value {
		t.Fatalf("name resume status=%d response=%+v", nameResponse.Code, nameResume)
	}
	if response := me(sessionA, firstCookie); response.Code != http.StatusUnauthorized ||
		!strings.Contains(response.Body.String(), `"code":"UNAUTHENTICATED"`) {
		t.Fatalf("rotated token /me status=%d body=%s", response.Code, response.Body)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM participants WHERE session_id = $1", sessionA).Scan(&count); err != nil || count != 1 {
		t.Fatalf("session A participant count = %d, %v", count, err)
	}
	for _, amount := range []int{5, -2} {
		if _, err := pool.Exec(ctx, `INSERT INTO currency_ledger_entries
			(tenant_id, session_id, participant_id, amount, reason)
			VALUES ($1, $2, $3, $4, 'ADMIN_ADJUSTMENT')`, tenantA, sessionA, first.Participant.ID, amount); err != nil {
			t.Fatal(err)
		}
	}
	assertMe(me(sessionA, nameResponse.Result().Cookies()[0]), first.Participant.ID, "OPEN", 3)
	// A token copied into another session's cookie cannot identify the first participant.
	foreignCookie := &http.Cookie{Name: public.ParticipantCookieName(sessionB), Value: firstCookie.Value}
	otherResponse, other := join(slugB, "Alex Doe", foreignCookie)
	if otherResponse.Code != 201 || other.Session.ID != sessionB || other.Participant.ID == first.Participant.ID {
		t.Fatalf("cross-session join status=%d response=%+v", otherResponse.Code, other)
	}
	if response, _ := join("join-test-draft-"+suffix, "Guest", nil); response.Code != 409 {
		t.Fatalf("draft join = %d, want 409", response.Code)
	}
	if response, _ := join("join-test-missing-"+suffix, "Guest", nil); response.Code != 404 {
		t.Fatalf("missing slug join = %d, want 404", response.Code)
	}
	if _, err := pool.Exec(ctx, "UPDATE sessions SET state = 'CLOSED' WHERE id = $1", sessionA); err != nil {
		t.Fatal(err)
	}
	assertMe(me(sessionA, nameResponse.Result().Cookies()[0]), first.Participant.ID, "CLOSED", 3)
	if response, resumed := join(slugA, "Alex Doe", nameResponse.Result().Cookies()[0]); response.Code != 200 ||
		resumed.Participant.ID != first.Participant.ID || resumed.Session.State != "CLOSED" {
		t.Fatalf("closed session resume status=%d response=%+v", response.Code, resumed)
	}
	if response, resumed := join(slugA, "Alex Doe", nil); response.Code != 200 ||
		resumed.Participant.ID != first.Participant.ID {
		t.Fatalf("closed session name resume status=%d response=%+v", response.Code, resumed)
	}
	if response, _ := join(slugA, "New Guest", nil); response.Code != 409 {
		t.Fatalf("closed session new join = %d, want 409", response.Code)
	}

	const contenders = 8
	type concurrentResult struct {
		status int
		id     string
	}
	results := make(chan concurrentResult, contenders)
	var workers sync.WaitGroup
	for range contenders {
		workers.Add(1)
		go func() {
			defer workers.Done()
			response, joined := join(slugB, "Racer", nil)
			results <- concurrentResult{status: response.Code, id: joined.Participant.ID}
		}()
	}
	workers.Wait()
	close(results)
	var racerID string
	for result := range results {
		if result.status != 200 && result.status != 201 || result.id == "" {
			t.Fatalf("concurrent join = %+v", result)
		}
		if racerID != "" && racerID != result.id {
			t.Fatalf("concurrent joins produced different participant IDs: %s, %s", racerID, result.id)
		}
		racerID = result.id
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM participants
		WHERE session_id = $1 AND normalized_display_name = 'racer'`, sessionB).Scan(&count); err != nil || count != 1 {
		t.Fatalf("concurrent join rows = %d, %v; want 1", count, err)
	}
	// Closing and first-time joining compete for the session row. A join may
	// commit first, but it must never create a participant after close wins.
	start := make(chan struct{})
	joined := make(chan *httptest.ResponseRecorder, 1)
	closed := make(chan error, 1)
	go func() {
		<-start
		response, _ := join("join-test-race-"+suffix, "Late Guest", nil)
		joined <- response
	}()
	go func() {
		<-start
		_, closeErr := pool.Exec(ctx, `UPDATE sessions SET state = 'CLOSED' WHERE id = $1 AND state = 'OPEN'`, sessionRace)
		closed <- closeErr
	}()
	close(start)
	response := <-joined
	if err := <-closed; err != nil {
		t.Fatal(err)
	}
	if response.Code != 201 && response.Code != 409 {
		t.Fatalf("join/close race status=%d body=%s", response.Code, response.Body)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM participants WHERE session_id = $1`, sessionRace).Scan(&count); err != nil || count != map[bool]int{true: 1, false: 0}[response.Code == 201] {
		t.Fatalf("join/close race rows=%d status=%d err=%v", count, response.Code, err)
	}
	if next, _ := join("join-test-race-"+suffix, "Another Guest", nil); next.Code != 409 {
		t.Fatalf("join after race close status=%d body=%s", next.Code, next.Body)
	}
	if _, err := pool.Exec(ctx, `UPDATE sessions SET state = 'OPEN' WHERE id = $1`, sessionRace); err != nil {
		t.Fatal(err)
	}
	if next, _ := join("join-test-race-"+suffix, "Another Guest", nil); next.Code != 201 {
		t.Fatalf("join after reopen status=%d body=%s", next.Code, next.Body)
	}
}
