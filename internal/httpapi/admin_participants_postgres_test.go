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
	"github.com/mataicurzon/cafe-contigo/internal/auth"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/service"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

func TestAdminParticipantSummariesWithPostgres(t *testing.T) {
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
	router := httpapi.NewRouter(httpapi.RouterDeps{
		Logger:            slog.New(slog.NewTextHandler(io.Discard, nil)),
		AdminAuth:         service.NewAdminAuthService(repo),
		AdminParticipants: service.NewParticipantService(repo),
	})
	suffix := strings.ToLower(rand.Text())
	slugs := []string{"participant-summary-a-" + suffix, "participant-summary-b-" + suffix}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, err := pool.Exec(cleanupCtx, "DELETE FROM tenants WHERE slug = ANY($1::text[])", slugs); err != nil {
			t.Errorf("clean up summary tenants: %v", err)
		}
	})
	hash, err := auth.HashPasscode("summary-test-passcode")
	if err != nil {
		t.Fatal(err)
	}
	var tenants [2]string
	for i, slug := range slugs {
		if err := pool.QueryRow(ctx, `INSERT INTO tenants (slug, name, admin_passcode_hash)
			VALUES ($1, 'Summary test', $2) RETURNING id::text`, slug, hash).Scan(&tenants[i]); err != nil {
			t.Fatal(err)
		}
	}
	var sessions [2]string
	for i, tenant := range tenants {
		if err := pool.QueryRow(ctx, `INSERT INTO sessions (tenant_id, public_slug, name, state)
			VALUES ($1, $2, 'Summary test', 'OPEN') RETURNING id::text`, tenant, slugs[i]).Scan(&sessions[i]); err != nil {
			t.Fatal(err)
		}
	}
	request := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	login := func(slug string) *http.Cookie {
		t.Helper()
		w := request("POST", "/api/admin/login", `{"tenantSlug":"`+slug+`","passcode":"summary-test-passcode"}`, nil)
		if w.Code != 200 {
			t.Fatalf("login status=%d body=%s", w.Code, w.Body)
		}
		for _, cookie := range w.Result().Cookies() {
			if cookie.Name == admin.CookieName {
				return cookie
			}
		}
		t.Fatal("login returned no admin cookie")
		return nil
	}
	cookieA, cookieB := login(slugs[0]), login(slugs[1])
	path := "/api/admin/sessions/" + sessions[0] + "/participants"
	if w := request("GET", path, "", nil); w.Code != 401 {
		t.Fatalf("missing admin cookie status=%d", w.Code)
	}
	if w := request("GET", path, "", cookieB); w.Code != 404 {
		t.Fatalf("foreign tenant status=%d body=%s", w.Code, w.Body)
	}
	if w := request("GET", "/api/admin/sessions/bad/participants", "", cookieA); w.Code != 400 {
		t.Fatalf("invalid session ID status=%d", w.Code)
	}
	if w := request("GET", path, "", cookieA); w.Code != 200 || strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("empty summary status=%d body=%s", w.Code, w.Body)
	}
	var personA, personB string
	for _, row := range []struct {
		name string
		dest *string
	}{{"Alex", &personA}, {"Blair", &personB}} {
		if err := pool.QueryRow(ctx, `INSERT INTO participants
			(tenant_id, session_id, display_name, normalized_display_name)
			VALUES ($1, $2, $3, lower($3)) RETURNING id::text`, tenants[0], sessions[0], row.name).Scan(row.dest); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO orders
		(tenant_id, session_id, participant_id, status, total_amount, queue_position)
		VALUES ($1, $2, $3, 'PLACED', 6, 1),
		       ($1, $2, $3, 'SERVED', 4, 2),
		       ($1, $2, $3, 'CANCELLED', 2, 3),
		       ($1, $2, $4, 'PLACED', 1, 4)`, tenants[0], sessions[0], personA, personB); err != nil {
		t.Fatal(err)
	}
	var challengeID string
	if err := pool.QueryRow(ctx, `INSERT INTO challenges
		(tenant_id, session_id, title, reward_amount, evidence_type, repeat_policy)
		VALUES ($1, $2, 'Earn', 5, 'NONE', 'REPEATABLE') RETURNING id::text`, tenants[0], sessions[0]).Scan(&challengeID); err != nil {
		t.Fatal(err)
	}
	for _, amount := range []int{5, 5} {
		var completionID string
		if err := pool.QueryRow(ctx, `INSERT INTO challenge_completions
			(tenant_id, session_id, challenge_id, participant_id)
			VALUES ($1, $2, $3, $4) RETURNING id::text`, tenants[0], sessions[0], challengeID, personA).Scan(&completionID); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO currency_ledger_entries
			(tenant_id, session_id, participant_id, amount, reason, challenge_completion_id)
			VALUES ($1, $2, $3, $4, 'CHALLENGE_REWARD', $5)`, tenants[0], sessions[0], personA, amount, completionID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO currency_ledger_entries
		(tenant_id, session_id, participant_id, amount, reason)
		VALUES ($1, $2, $3, -2, 'ADMIN_ADJUSTMENT')`, tenants[0], sessions[0], personA); err != nil {
		t.Fatal(err)
	}
	w := request("GET", path, "", cookieA)
	if w.Code != 200 {
		t.Fatalf("summary status=%d body=%s", w.Code, w.Body)
	}
	var result []domain.ParticipantSummary
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result) != 2 || result[0].ID != personA || result[0].Balance != 8 || result[0].ChallengeCompletionCount != 2 || result[0].OrderCount != 3 ||
		result[0].JoinedAt.IsZero() || result[0].LastSeenAt.IsZero() || result[1].ID != personB || result[1].Balance != 0 || result[1].ChallengeCompletionCount != 0 || result[1].OrderCount != 1 {
		t.Fatalf("participant summaries = %+v", result)
	}
	if w := request("GET", "/api/admin/sessions/"+sessions[1]+"/participants", "", cookieB); w.Code != 200 || strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("other session summary status=%d body=%s", w.Code, w.Body)
	}
}
