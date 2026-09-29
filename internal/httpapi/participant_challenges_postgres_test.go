package httpapi_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/public"
	"github.com/mataicurzon/cafe-contigo/internal/service"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

func TestParticipantChallengeListWithPostgres(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set TEST_DATABASE_URL to a migrated Postgres database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	repo := &store.Store{Queries: database.New(pool)}
	sessions := service.NewSessionService(repo)
	participants := service.NewParticipantService(repo)
	router := httpapi.NewRouter(httpapi.RouterDeps{
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		PublicSessions: sessions, ParticipantJoin: participants, ParticipantAuth: participants,
		Challenges: service.NewChallengeService(repo),
	})
	suffix := strings.ToLower(rand.Text())
	newSession := func(name string) (string, string, string) {
		t.Helper()
		var tenantID, sessionID string
		slug := "challenge-list-" + name + "-" + suffix
		if err := pool.QueryRow(ctx, `INSERT INTO tenants (slug, name, admin_passcode_hash)
			VALUES ($1, 'Challenge list', 'hash') RETURNING id::text`, slug).Scan(&tenantID); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cleanupCancel()
			if _, err := pool.Exec(cleanupCtx, "DELETE FROM tenants WHERE id = $1", tenantID); err != nil {
				t.Errorf("clean up challenge-list tenant: %v", err)
			}
		})
		if err := pool.QueryRow(ctx, `INSERT INTO sessions (tenant_id, public_slug, name, state)
			VALUES ($1, $2, 'Challenge list', 'OPEN') RETURNING id::text`, tenantID, slug).Scan(&sessionID); err != nil {
			t.Fatal(err)
		}
		return tenantID, sessionID, slug
	}
	tenantA, sessionA, slugA := newSession("a")
	tenantB, sessionB, slugB := newSession("b")
	request := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	join := func(slug, name string) (string, *http.Cookie) {
		t.Helper()
		w := request("POST", "/api/public/sessions/"+slug+"/participants", `{"displayName":"`+name+`"}`, nil)
		if w.Code != 201 {
			t.Fatalf("join status=%d body=%s", w.Code, w.Body)
		}
		var result struct {
			Participant struct {
				ID string `json:"id"`
			} `json:"participant"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result.Participant.ID, w.Result().Cookies()[0]
	}
	personA, cookieA := join(slugA, "Alex")
	_, cookieB := join(slugB, "Blair")
	_, cookieC := join(slugA, "Casey")
	path := "/api/sessions/" + sessionA + "/challenges"
	if w := request("GET", path, "", nil); w.Code != 401 {
		t.Fatalf("missing token status=%d", w.Code)
	}
	if w := request("GET", path, "", cookieB); w.Code != 401 {
		t.Fatalf("foreign session token status=%d", w.Code)
	}
	if w := request("GET", path, "", cookieA); w.Code != 200 || strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("empty list status=%d body=%s", w.Code, w.Body)
	}
	insertChallenge := func(tenant, session, title string, order int, active bool) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO challenges
			(tenant_id, session_id, title, reward_amount, evidence_type, repeat_policy, sort_order, is_active)
			VALUES ($1, $2, $3, 5, 'TEXT', 'ONCE_PER_PARTICIPANT', $4, $5) RETURNING id::text`,
			tenant, session, title, order, active).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	first := insertChallenge(tenantA, sessionA, "First", -1, true)
	insertChallenge(tenantA, sessionA, "Hidden", 0, false)
	insertChallenge(tenantA, sessionA, "Second", 1, true)
	insertChallenge(tenantB, sessionB, "Foreign", 0, true)
	if _, err := pool.Exec(ctx, `INSERT INTO challenge_completions
		(tenant_id, session_id, challenge_id, participant_id)
		VALUES ($1, $2, $3, $4)`, tenantA, sessionA, first, personA); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO currency_ledger_entries
		(tenant_id, session_id, participant_id, amount, reason, challenge_completion_id)
		SELECT $1, $2, $3, 5, 'CHALLENGE_REWARD', id FROM challenge_completions
		WHERE challenge_id = $4 AND participant_id = $3`, tenantA, sessionA, personA, first); err != nil {
		t.Fatal(err)
	}
	read := func(cookie *http.Cookie) []domain.ParticipantChallenge {
		t.Helper()
		w := request("GET", path, "", cookie)
		if w.Code != 200 {
			t.Fatalf("challenge list status=%d body=%s", w.Code, w.Body)
		}
		var result []domain.ParticipantChallenge
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	listA, listC := read(cookieA), read(cookieC)
	if len(listA) != 2 || listA[0].ID != first || !listA[0].Completed || listA[1].Title != "Second" || listA[1].Completed {
		t.Fatalf("Alex list = %+v", listA)
	}
	if len(listC) != 2 || listC[0].Completed || listC[1].Completed {
		t.Fatalf("Casey list = %+v", listC)
	}
	if _, err := pool.Exec(ctx, "UPDATE sessions SET state = 'CLOSED' WHERE id = $1", sessionA); err != nil {
		t.Fatal(err)
	}
	if closed := read(cookieA); len(closed) != 2 || !closed[0].Completed {
		t.Fatalf("closed-session read = %+v", closed)
	}
	retained, err := repo.DeleteChallenge(ctx, tenantA, sessionA, first)
	if err != nil || retained == nil || retained.IsActive {
		t.Fatalf("completed challenge deletion = %+v, %v", retained, err)
	}
	if inactive := read(cookieA); len(inactive) != 1 || inactive[0].Title != "Second" {
		t.Fatalf("inactive challenge remained actionable = %+v", inactive)
	}
	historyPath := "/api/sessions/" + sessionA + "/challenges/completions/mine"
	history := request("GET", historyPath, "", cookieA)
	if history.Code != 200 || !strings.Contains(history.Body.String(), `"challengeTitle":"First"`) ||
		!strings.Contains(history.Body.String(), `"earnedAmount":5`) || !strings.Contains(history.Body.String(), `"completedAt":`) {
		t.Fatalf("closed completion history status=%d body=%s", history.Code, history.Body)
	}
	if other := request("GET", historyPath, "", cookieC); other.Code != 200 || strings.TrimSpace(other.Body.String()) != "[]" {
		t.Fatalf("other participant history status=%d body=%s", other.Code, other.Body)
	}
	if foreign := request("GET", historyPath, "", cookieB); foreign.Code != 401 {
		t.Fatalf("foreign participant history status=%d body=%s", foreign.Code, foreign.Body)
	}
	forged := &http.Cookie{Name: public.ParticipantCookieName(sessionA), Value: cookieB.Value}
	if w := request("GET", path, "", forged); w.Code != 401 {
		t.Fatalf("copied foreign token status=%d", w.Code)
	}
}
