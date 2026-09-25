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

func TestParticipantMenuWithPostgres(t *testing.T) {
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
		Menu: service.NewMenuService(repo),
	})
	suffix := strings.ToLower(rand.Text())
	newSession := func(name string) (string, string, string) {
		t.Helper()
		var tenantID, sessionID string
		slug := "participant-menu-" + name + "-" + suffix
		if err := pool.QueryRow(ctx, `INSERT INTO tenants (slug, name, admin_passcode_hash)
			VALUES ($1, 'Participant menu', 'hash') RETURNING id::text`, slug).Scan(&tenantID); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cleanupCancel()
			if _, err := pool.Exec(cleanupCtx, "DELETE FROM tenants WHERE id = $1", tenantID); err != nil {
				t.Errorf("clean up participant-menu tenant: %v", err)
			}
		})
		if err := pool.QueryRow(ctx, `INSERT INTO sessions (tenant_id, public_slug, name, state)
			VALUES ($1, $2, 'Participant menu', 'OPEN') RETURNING id::text`, tenantID, slug).Scan(&sessionID); err != nil {
			t.Fatal(err)
		}
		return tenantID, sessionID, slug
	}
	tenantA, sessionA, slugA := newSession("a")
	tenantB, sessionB, slugB := newSession("b")
	var otherSession string
	if err := pool.QueryRow(ctx, `INSERT INTO sessions (tenant_id, public_slug, name, state)
		VALUES ($1, $2, 'Other session', 'OPEN') RETURNING id::text`, tenantA, "participant-menu-other-"+suffix).Scan(&otherSession); err != nil {
		t.Fatal(err)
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
	join := func(slug, name string) *http.Cookie {
		t.Helper()
		w := request("POST", "/api/public/sessions/"+slug+"/participants", `{"displayName":"`+name+`"}`, nil)
		if w.Code != http.StatusCreated {
			t.Fatalf("join status=%d body=%s", w.Code, w.Body)
		}
		return w.Result().Cookies()[0]
	}
	cookieA := join(slugA, "Alex")
	cookieB := join(slugB, "Blair")
	path := "/api/sessions/" + sessionA + "/menu"
	if w := request("GET", path, "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("missing cookie status=%d body=%s", w.Code, w.Body)
	}
	if w := request("GET", path, "", cookieB); w.Code != http.StatusUnauthorized {
		t.Fatalf("foreign cookie status=%d body=%s", w.Code, w.Body)
	}
	forged := &http.Cookie{Name: public.ParticipantCookieName(sessionA), Value: cookieB.Value}
	if w := request("GET", path, "", forged); w.Code != http.StatusUnauthorized {
		t.Fatalf("copied foreign token status=%d body=%s", w.Code, w.Body)
	}
	if w := request("GET", path, "", cookieA); w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("empty menu status=%d body=%s", w.Code, w.Body)
	}
	insertItem := func(tenant, session, id, name string, order int, available bool, schema string) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO menu_items
			(id, tenant_id, session_id, name, description, price_amount, category,
			 sort_order, is_available, option_schema, created_at)
			VALUES ($1, $2, $3, $4, 'Details', 6, 'coffee', $5, $6, $7, '2026-01-01T00:00:00Z')`,
			id, tenant, session, name, order, available, schema); err != nil {
			t.Fatal(err)
		}
	}
	const firstID = "00000000-0000-0000-0000-000000000011"
	const secondID = "00000000-0000-0000-0000-000000000012"
	const laterID = "00000000-0000-0000-0000-000000000013"
	const hiddenID = "00000000-0000-0000-0000-000000000014"
	insertItem(tenantA, sessionA, laterID, "Later", 2, true, `{}`)
	insertItem(tenantA, sessionA, secondID, "Second", 0, true, `{}`)
	insertItem(tenantA, sessionA, firstID, "First", 0, true, `{"milk":["whole","oat"]}`)
	insertItem(tenantA, sessionA, hiddenID, "Hidden", -1, false, `{}`)
	insertItem(tenantA, otherSession, "00000000-0000-0000-0000-000000000015", "Other session", -2, true, `{}`)
	insertItem(tenantB, sessionB, "00000000-0000-0000-0000-000000000016", "Other tenant", -2, true, `{}`)
	read := func() []domain.MenuItem {
		t.Helper()
		w := request("GET", path, "", cookieA)
		if w.Code != http.StatusOK {
			t.Fatalf("menu status=%d body=%s", w.Code, w.Body)
		}
		var items []domain.MenuItem
		if err := json.Unmarshal(w.Body.Bytes(), &items); err != nil {
			t.Fatal(err)
		}
		return items
	}
	items := read()
	if len(items) != 3 || items[0].ID != firstID || items[1].ID != secondID || items[2].ID != laterID || items[2].SortOrder != 2 {
		t.Fatalf("menu ordering, scoping, or availability: %+v", items)
	}
	if items[0].Name != "First" || items[0].Description != "Details" || items[0].PriceAmount != 6 ||
		items[0].Category != "coffee" || items[0].SortOrder != 0 {
		t.Fatalf("menu fields: %+v", items[0])
	}
	var schema map[string][]string
	if err := json.Unmarshal(items[0].OptionSchema, &schema); err != nil ||
		len(schema["milk"]) != 2 || schema["milk"][0] != "whole" || schema["milk"][1] != "oat" {
		t.Fatalf("option schema: %s, err=%v", items[0].OptionSchema, err)
	}
	adminItems, err := repo.ListAdminMenuItems(ctx, tenantA, sessionA)
	if err != nil || len(adminItems) != 4 || adminItems[0].ID != hiddenID {
		t.Fatalf("unavailable item missing from admin list: %+v, err=%v", adminItems, err)
	}
	if _, err := pool.Exec(ctx, "UPDATE menu_items SET is_available = false WHERE id = $1", firstID); err != nil {
		t.Fatal(err)
	}
	if current := read(); len(current) != 2 || current[0].ID != secondID {
		t.Fatalf("availability change: %+v", current)
	}
	if _, err := pool.Exec(ctx, "UPDATE sessions SET state = 'CLOSED' WHERE id = $1", sessionA); err != nil {
		t.Fatal(err)
	}
	if closed := read(); len(closed) != 2 || closed[0].ID != secondID {
		t.Fatalf("closed-session read: %+v", closed)
	}
}
