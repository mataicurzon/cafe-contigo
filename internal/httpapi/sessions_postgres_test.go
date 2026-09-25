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
	"reflect"
	"strings"
	"sync"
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

// This opt-in test uses the actual router, auth, services, sqlc queries and
// Postgres constraints. It creates unique tenants and removes only their data.
func TestSessionAPIWithPostgres(t *testing.T) {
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
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	repo := &store.Store{Queries: database.New(pool)}
	prefix := "session-test-" + strings.ToLower(rand.Text())
	slugs := []string{prefix + "-one", prefix + "-two"}
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, err := pool.Exec(cleanupCtx, "DELETE FROM tenants WHERE slug = ANY($1::text[])", slugs); err != nil {
			t.Errorf("clean up test tenants: %v", err)
		}
	}()
	hash, err := auth.HashPasscode("session-api-test-passcode")
	if err != nil {
		t.Fatal(err)
	}
	for _, slug := range slugs {
		if err := repo.BootstrapTenant(ctx, store.BootstrapTenantInput{Slug: slug, Name: "Test cafe", AdminPasscodeHash: hash}); err != nil {
			t.Fatal(err)
		}
	}
	sessionService := service.NewSessionService(repo)
	router := httpapi.NewRouter(httpapi.RouterDeps{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), AdminAuth: service.NewAdminAuthService(repo),
		Sessions: sessionService, PublicSessions: sessionService,
	})
	request := func(method, path, body, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.AddCookie(&http.Cookie{Name: admin.CookieName, Value: token})
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	expect := func(t *testing.T, w *httptest.ResponseRecorder, status int) {
		t.Helper()
		if w.Code != status {
			t.Fatalf("status=%d want=%d body=%s", w.Code, status, w.Body)
		}
		if status >= 400 {
			var body httpapi.APIError
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Error.Code == "" || body.Error.Message == "" {
				t.Fatalf("error contract: %s", w.Body)
			}
		}
	}
	decode := func(t *testing.T, w *httptest.ResponseRecorder) domain.Session {
		t.Helper()
		var result domain.Session
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	tokens := make([]string, 2)
	for i, slug := range slugs {
		body, _ := json.Marshal(map[string]string{"tenantSlug": slug, "passcode": "session-api-test-passcode"})
		w := request("POST", "/api/admin/login", string(body), "")
		expect(t, w, 200)
		tokens[i] = w.Result().Cookies()[0].Value
	}
	create := func(t *testing.T, slug, token string) domain.Session {
		t.Helper()
		w := request("POST", "/api/admin/sessions", `{"name":" Coffee ","description":"Friends","publicSlug":"`+slug+`","startsAt":"2026-09-24T12:00:00Z","endsAt":"2026-09-24T16:00:00Z"}`, token)
		expect(t, w, 201)
		session := decode(t, w)
		if w.Header().Get("Location") != "/api/admin/sessions/"+session.ID {
			t.Fatalf("Location=%s", w.Header().Get("Location"))
		}
		if session.State != domain.SessionStateDraft || session.Name != "Coffee" || session.OpenedAt != nil || session.ClosedAt != nil || session.CreatedAt.IsZero() || !session.CreatedAt.Equal(session.UpdatedAt) {
			t.Fatalf("draft=%+v", session)
		}
		var fields map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &fields); err != nil {
			t.Fatal(err)
		}
		for _, field := range []string{"id", "name", "description", "publicSlug", "state", "startsAt", "endsAt", "openedAt", "closedAt", "createdAt", "updatedAt"} {
			if _, ok := fields[field]; !ok {
				t.Errorf("missing %s", field)
			}
		}
		if len(fields) != 11 {
			t.Fatalf("unexpected response fields: %v", fields)
		}
		return session
	}

	t.Run("empty list and missing authentication", func(t *testing.T) {
		w := request("GET", "/api/admin/sessions", "", tokens[0])
		expect(t, w, 200)
		if strings.TrimSpace(w.Body.String()) != "[]" {
			t.Fatalf("empty list=%s", w.Body)
		}
		expect(t, request("GET", "/api/admin/sessions", "", ""), 401)
	})
	first := create(t, prefix+"-first", tokens[0])
	second := create(t, prefix+"-second", tokens[1])
	path := "/api/admin/sessions/" + first.ID
	publicPath := "/api/public/sessions/" + first.PublicSlug
	assertPublic := func(t *testing.T, path string, want domain.SessionState) {
		t.Helper()
		w := request("GET", path, "", "")
		expect(t, w, http.StatusOK)
		var result map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if len(result) != 5 || result["id"] != first.ID || result["publicSlug"] != strings.TrimPrefix(path, "/api/public/sessions/") || result["name"] == nil || result["description"] == nil || result["state"] != string(want) {
			t.Fatalf("public response = %v", result)
		}
		for _, forbidden := range []string{"tenantID", "startsAt", "endsAt", "openedAt", "closedAt", "createdAt", "updatedAt", "adminPasscodeHash"} {
			if _, exists := result[forbidden]; exists {
				t.Fatalf("public response exposed %s: %v", forbidden, result)
			}
		}
	}
	t.Run("public lookup is exact and unauthenticated", func(t *testing.T) {
		assertPublic(t, publicPath, domain.SessionStateDraft)
		expect(t, request("GET", publicPath+"-missing", "", ""), http.StatusNotFound)
		expect(t, request("GET", "/api/public/sessions/"+strings.ToUpper(first.PublicSlug), "", ""), http.StatusNotFound)
	})
	t.Run("tenant isolation", func(t *testing.T) {
		for i, want := range []string{first.ID, second.ID} {
			w := request("GET", "/api/admin/sessions", "", tokens[i])
			expect(t, w, 200)
			var list []domain.Session
			if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
				t.Fatal(err)
			}
			if len(list) != 1 || list[0].ID != want {
				t.Fatalf("tenant %d list=%+v", i, list)
			}
		}
		for _, route := range []struct{ method, suffix, body string }{{"GET", "", ""}, {"PATCH", "", `{"name":"Intruder"}`}, {"POST", "/open", ""}, {"POST", "/close", ""}} {
			foreign := request(route.method, path+route.suffix, route.body, tokens[1])
			expect(t, foreign, 404)
			missing := request(route.method, "/api/admin/sessions/00000000-0000-0000-0000-000000000000"+route.suffix, route.body, tokens[1])
			expect(t, missing, 404)
			if foreign.Body.String() != missing.Body.String() {
				t.Fatal("foreign ID disclosed existence")
			}
		}
		w := request("GET", path, "", tokens[0])
		expect(t, w, 200)
		if !reflect.DeepEqual(decode(t, w), first) {
			t.Fatal("foreign mutation changed session")
		}
	})
	t.Run("validation and slug uniqueness", func(t *testing.T) {
		for _, body := range []string{`{"name":"","publicSlug":"valid"}`, `{"name":"Coffee","publicSlug":"Bad Slug"}`, `{"name":"Coffee","publicSlug":"valid","startsAt":"bad"}`, `{"name":"Coffee","publicSlug":"valid","startsAt":"2026-09-24T16:00:00Z","endsAt":"2026-09-24T12:00:00Z"}`, `{"name":"Coffee","publicSlug":"valid","state":"OPEN"}`, `{"name":"Coffee","publicSlug":"valid","tenantID":"other"}`} {
			expect(t, request("POST", "/api/admin/sessions", body, tokens[0]), 400)
		}
		expect(t, request("POST", "/api/admin/sessions", `{"name":"Duplicate","publicSlug":"`+first.PublicSlug+`"}`, tokens[1]), 409)
		expect(t, request("PATCH", path, `{"publicSlug":"`+second.PublicSlug+`"}`, tokens[0]), 409)
		expect(t, request("GET", "/api/admin/sessions/invalid-id", "", tokens[0]), 400)
		expect(t, request("PATCH", path, `{"endsAt":"2026-09-24T11:00:00Z"}`, tokens[0]), 400)
		unchanged := decode(t, request("GET", path, "", tokens[0]))
		if !reflect.DeepEqual(unchanged, first) {
			t.Fatal("failed update changed session")
		}
	})
	t.Run("patch preserves omissions and clears null times", func(t *testing.T) {
		w := request("PATCH", path, `{"name":"Updated","description":""}`, tokens[0])
		expect(t, w, 200)
		changed := decode(t, w)
		if changed.Name != "Updated" || changed.Description != "" || changed.PublicSlug != first.PublicSlug || !changed.StartsAt.Equal(*first.StartsAt) || !changed.EndsAt.Equal(*first.EndsAt) || !changed.UpdatedAt.After(first.UpdatedAt) || !changed.CreatedAt.Equal(first.CreatedAt) {
			t.Fatalf("patch=%+v", changed)
		}
		w = request("PATCH", path, `{"startsAt":null}`, tokens[0])
		expect(t, w, 200)
		changed = decode(t, w)
		if changed.StartsAt != nil || changed.EndsAt == nil {
			t.Fatal("clear start changed end")
		}
		w = request("PATCH", path, `{"endsAt":null,"publicSlug":"`+prefix+`-renamed"}`, tokens[0])
		expect(t, w, 200)
		changed = decode(t, w)
		if changed.StartsAt != nil || changed.EndsAt != nil || changed.PublicSlug != prefix+"-renamed" {
			t.Fatal("clear or slug update failed")
		}
		expect(t, request("GET", publicPath, "", ""), http.StatusNotFound)
		publicPath = "/api/public/sessions/" + changed.PublicSlug
		assertPublic(t, publicPath, domain.SessionStateDraft)
		w = request("PATCH", path, `{}`, tokens[0])
		expect(t, w, 200)
		if !reflect.DeepEqual(decode(t, w), changed) {
			t.Fatal("empty patch changed session")
		}
	})
	t.Run("open close reopen timestamps", func(t *testing.T) {
		expect(t, request("POST", path+"/close", "", tokens[0]), 409)
		w := request("POST", path+"/open", "", tokens[0])
		expect(t, w, 200)
		opened := decode(t, w)
		if opened.State != domain.SessionStateOpen || opened.OpenedAt == nil || opened.ClosedAt != nil || !opened.UpdatedAt.Equal(*opened.OpenedAt) {
			t.Fatalf("opened=%+v", opened)
		}
		assertPublic(t, publicPath, domain.SessionStateOpen)
		expect(t, request("POST", path+"/open", "", tokens[0]), 409)
		w = request("POST", path+"/close", "", tokens[0])
		expect(t, w, 200)
		closed := decode(t, w)
		if closed.State != domain.SessionStateClosed || closed.ClosedAt == nil || !closed.OpenedAt.Equal(*opened.OpenedAt) || !closed.ClosedAt.After(*opened.OpenedAt) || !closed.UpdatedAt.Equal(*closed.ClosedAt) {
			t.Fatalf("closed=%+v", closed)
		}
		assertPublic(t, publicPath, domain.SessionStateClosed)
		expect(t, request("POST", path+"/close", "", tokens[0]), 409)
		w = request("POST", path+"/open", "", tokens[0])
		expect(t, w, 200)
		reopened := decode(t, w)
		if reopened.State != domain.SessionStateOpen || reopened.ClosedAt != nil || !reopened.OpenedAt.After(*closed.ClosedAt) {
			t.Fatalf("reopened=%+v", reopened)
		}
		if _, err := pool.Exec(ctx, "UPDATE sessions SET state='ARCHIVED' WHERE id=$1", first.ID); err != nil {
			t.Fatal(err)
		}
		assertPublic(t, publicPath, domain.SessionStateArchived)
		expect(t, request("POST", path+"/open", "", tokens[0]), 409)
		expect(t, request("POST", path+"/close", "", tokens[0]), 409)
	})
	t.Run("concurrent transitions and patches", func(t *testing.T) {
		event := create(t, prefix+"-concurrent", tokens[0])
		p := "/api/admin/sessions/" + event.ID
		race := func(actions []func() *httptest.ResponseRecorder) []*httptest.ResponseRecorder {
			var wg sync.WaitGroup
			ready := make(chan struct{})
			results := make([]*httptest.ResponseRecorder, len(actions))
			for i, action := range actions {
				wg.Add(1)
				go func() { defer wg.Done(); <-ready; results[i] = action() }()
			}
			close(ready)
			wg.Wait()
			return results
		}
		actions := make([]func() *httptest.ResponseRecorder, 8)
		for i := range actions {
			actions[i] = func() *httptest.ResponseRecorder { return request("POST", p+"/open", "", tokens[0]) }
		}
		successes := 0
		for _, w := range race(actions) {
			if w.Code == 200 {
				successes++
			} else {
				expect(t, w, 409)
			}
		}
		if successes != 1 {
			t.Fatalf("concurrent opens succeeded %d times", successes)
		}
		results := race([]func() *httptest.ResponseRecorder{
			func() *httptest.ResponseRecorder { return request("PATCH", p, `{"name":"Concurrent name"}`, tokens[0]) },
			func() *httptest.ResponseRecorder {
				return request("PATCH", p, `{"description":"Concurrent description"}`, tokens[0])
			},
		})
		for _, w := range results {
			expect(t, w, 200)
		}
		combined := decode(t, request("GET", p, "", tokens[0]))
		if combined.Name != "Concurrent name" || combined.Description != "Concurrent description" {
			t.Fatal("concurrent patches lost a field")
		}
		results = race([]func() *httptest.ResponseRecorder{
			func() *httptest.ResponseRecorder {
				return request("PATCH", p, `{"startsAt":"2026-09-24T15:00:00Z"}`, tokens[0])
			},
			func() *httptest.ResponseRecorder {
				return request("PATCH", p, `{"endsAt":"2026-09-24T13:00:00Z"}`, tokens[0])
			},
		})
		counts := map[int]int{}
		for _, w := range results {
			counts[w.Code]++
		}
		if counts[200] != 1 || counts[400] != 1 {
			t.Fatalf("conflicting planned-time patches: %v", counts)
		}
		combined = decode(t, request("GET", p, "", tokens[0]))
		if combined.EndsAt.Before(*combined.StartsAt) {
			t.Fatal("concurrent patch violated time order")
		}
		results = race([]func() *httptest.ResponseRecorder{
			func() *httptest.ResponseRecorder {
				return request("POST", "/api/admin/sessions", `{"name":"One","publicSlug":"`+prefix+`-race"}`, tokens[0])
			},
			func() *httptest.ResponseRecorder {
				return request("POST", "/api/admin/sessions", `{"name":"Two","publicSlug":"`+prefix+`-race"}`, tokens[1])
			},
		})
		counts = map[int]int{}
		for _, w := range results {
			counts[w.Code]++
		}
		if counts[201] != 1 || counts[409] != 1 {
			t.Fatalf("concurrent slug claims: %v", counts)
		}
	})
}
