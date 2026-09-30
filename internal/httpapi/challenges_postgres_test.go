package httpapi_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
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

func TestAdminChallengeAPIWithPostgres(t *testing.T) {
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
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	router := httpapi.NewRouter(httpapi.RouterDeps{
		Logger: logger, AdminAuth: service.NewAdminAuthService(repo),
		Challenges: service.NewChallengeService(repo),
	})
	suffix := strings.ToLower(rand.Text())
	slugs := []string{"admin-challenge-a-" + suffix, "admin-challenge-b-" + suffix}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, err := pool.Exec(cleanupCtx, "DELETE FROM tenants WHERE slug = ANY($1::text[])", slugs); err != nil {
			t.Errorf("clean up challenge API tenants: %v", err)
		}
	})
	hash, err := auth.HashPasscode("challenge-test-passcode")
	if err != nil {
		t.Fatal(err)
	}
	for _, slug := range slugs {
		if err := repo.BootstrapTenant(ctx, store.BootstrapTenantInput{Slug: slug, Name: "Test cafe", AdminPasscodeHash: hash}); err != nil {
			t.Fatal(err)
		}
	}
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
	expect := func(w *httptest.ResponseRecorder, status int) {
		t.Helper()
		if w.Code != status {
			t.Fatalf("status=%d want=%d body=%s", w.Code, status, w.Body)
		}
	}
	login := func(slug string) *http.Cookie {
		t.Helper()
		w := request("POST", "/api/admin/login", `{"tenantSlug":"`+slug+`","passcode":"challenge-test-passcode"}`, nil)
		expect(w, 200)
		for _, cookie := range w.Result().Cookies() {
			if cookie.Name == admin.CookieName {
				return cookie
			}
		}
		t.Fatal("admin login returned no session cookie")
		return nil
	}
	cookieA, cookieB := login(slugs[0]), login(slugs[1])
	var tenantA, tenantB string
	if err := pool.QueryRow(ctx, "SELECT id::text FROM tenants WHERE slug = $1", slugs[0]).Scan(&tenantA); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT id::text FROM tenants WHERE slug = $1", slugs[1]).Scan(&tenantB); err != nil {
		t.Fatal(err)
	}
	newSession := func(tenant, slug string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO sessions (tenant_id, public_slug, name, state)
			VALUES ($1, $2, 'Challenge API test', 'OPEN') RETURNING id::text`, tenant, slug).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	sessionA := newSession(tenantA, "admin-challenge-session-a-"+suffix)
	sessionB := newSession(tenantB, "admin-challenge-session-b-"+suffix)
	path := "/api/admin/sessions/" + sessionA + "/challenges"
	decodeChallenge := func(w *httptest.ResponseRecorder) domain.Challenge {
		t.Helper()
		var result domain.Challenge
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	decodeList := func(w *httptest.ResponseRecorder) []domain.Challenge {
		t.Helper()
		var result []domain.Challenge
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	expect(request("GET", path, "", nil), 401)
	expect(request("GET", path, "", cookieB), 404)
	w := request("GET", path, "", cookieA)
	expect(w, 200)
	if len(decodeList(w)) != 0 || strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("empty list: %s", w.Body)
	}
	createBody := `{"title":" Meet a guest ","description":"Say hello","rewardAmount":5,"evidenceType":"TEXT","repeatPolicy":"ONCE_PER_PARTICIPANT"}`
	expect(request("POST", path, createBody, cookieB), 404)
	w = request("POST", path, createBody, cookieA)
	expect(w, 201)
	first := decodeChallenge(w)
	if first.ID == "" || first.Title != "Meet a guest" || first.RewardAmount != 5 || !first.IsActive || first.CreatedAt.IsZero() || w.Header().Get("Location") != path+"/"+first.ID {
		t.Fatalf("created challenge: %+v, location=%s", first, w.Header().Get("Location"))
	}
	for _, body := range []string{
		`{"title":" ","rewardAmount":5,"evidenceType":"NONE","repeatPolicy":"REPEATABLE"}`,
		`{"title":"Bad","rewardAmount":-1,"evidenceType":"NONE","repeatPolicy":"REPEATABLE"}`,
		`{"title":"Bad","rewardAmount":5,"evidenceType":"NONE","repeatPolicy":"INVALID"}`,
		`{"title":"Bad","evidenceType":"NONE","repeatPolicy":"REPEATABLE"}`,
		`{"title":"Bad","rewardAmount":5,"evidenceType":"NONE","repeatPolicy":"REPEATABLE","tenantID":"foreign"}`,
	} {
		expect(request("POST", path, body, cookieA), 400)
	}
	for _, evidence := range []string{"PHOTO", "TEXT_AND_PHOTO"} {
		body := fmt.Sprintf(`{"title":"Photo challenge","rewardAmount":5,"evidenceType":%q,"repeatPolicy":"REPEATABLE"}`, evidence)
		w = request("POST", path, body, cookieA)
		expect(w, 201)
		created := decodeChallenge(w)
		if string(created.EvidenceType) != evidence {
			t.Fatalf("created evidence type: %+v", created)
		}
		expect(request("DELETE", path+"/"+created.ID, "", cookieA), 204)
	}
	w = request("POST", path, `{"title":"Second","rewardAmount":1,"evidenceType":"NONE","repeatPolicy":"REPEATABLE","sortOrder":-2}`, cookieA)
	expect(w, 201)
	second := decodeChallenge(w)
	w = request("GET", path, "", cookieA)
	expect(w, 200)
	list := decodeList(w)
	if len(list) != 2 || list[0].ID != second.ID || list[1].ID != first.ID {
		t.Fatalf("challenge order: %+v", list)
	}
	expect(request("PATCH", path+"/"+first.ID, `{"title":null}`, cookieA), 400)
	expect(request("PATCH", path+"/"+first.ID, `{"rewardAmount":-1}`, cookieA), 400)
	expect(request("PATCH", path+"/"+first.ID, `{"description":"Foreign"}`, cookieB), 404)
	w = request("PATCH", path+"/"+first.ID, `{"description":"New details","rewardAmount":7}`, cookieA)
	expect(w, 200)
	changed := decodeChallenge(w)
	if changed.Title != first.Title || changed.Description != "New details" || changed.RewardAmount != 7 || !changed.IsActive || !changed.UpdatedAt.After(first.UpdatedAt) {
		t.Fatalf("patched challenge: %+v", changed)
	}
	expect(request("DELETE", path+"/"+second.ID, "", cookieA), 204)
	if len(decodeList(request("GET", path, "", cookieA))) != 1 {
		t.Fatal("unused challenge remained after delete")
	}
	var participant string
	if err := pool.QueryRow(ctx, `INSERT INTO participants (tenant_id, session_id, display_name, normalized_display_name)
		VALUES ($1, $2, 'Alex', 'alex') RETURNING id::text`, tenantA, sessionA).Scan(&participant); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO challenge_completions
		(tenant_id, session_id, challenge_id, participant_id)
		VALUES ($1, $2, $3, $4)`, tenantA, sessionA, first.ID, participant); err != nil {
		t.Fatal(err)
	}
	w = request("DELETE", path+"/"+first.ID, "", cookieA)
	expect(w, 200)
	if decodeChallenge(w).IsActive || len(decodeList(request("GET", path, "", cookieA))) != 0 {
		t.Fatal("deleted challenge remained in admin setup")
	}
	var retained bool
	if err := pool.QueryRow(ctx, `SELECT deleted_at IS NOT NULL AND NOT is_active FROM challenges WHERE id = $1`, first.ID).Scan(&retained); err != nil || !retained {
		t.Fatalf("challenge completion history lost or deletion unmarked: retained=%v err=%v", retained, err)
	}
	expect(request("PATCH", path+"/"+first.ID, `{"isActive":true}`, cookieA), 404)
	expect(request("PATCH", path+"/"+first.ID, `{"isActive":true}`, cookieB), 404)
	expect(request("DELETE", "/api/admin/sessions/"+sessionB+"/challenges/"+first.ID, "", cookieB), 404)
	w = request("POST", path, `{"title":"Paused","rewardAmount":1,"evidenceType":"NONE","repeatPolicy":"REPEATABLE","isActive":false}`, cookieA)
	expect(w, 201)
	paused := decodeChallenge(w)
	if paused.IsActive || len(decodeList(request("GET", path, "", cookieA))) != 1 {
		t.Fatal("deactivated challenge should stay in admin setup")
	}
}
