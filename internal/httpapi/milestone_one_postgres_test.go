package httpapi_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mataicurzon/cafe-contigo/internal/app"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
)

type milestoneHTTPResponse struct {
	status  int
	cookies []*http.Cookie
	body    []byte
}

// TestMilestoneOneWithPostgres verifies the complete bootstrap-to-logout path
// through HTTP. scripts/verify-milestone-1.sh supplies a fresh migrated DB.
func TestMilestoneOneWithPostgres(t *testing.T) {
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
	tenantSlug := "milestone-one-" + strings.ToLower(rand.Text())
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, err := pool.Exec(cleanupCtx, "DELETE FROM tenants WHERE slug = $1", tenantSlug); err != nil {
			t.Errorf("clean up test tenant: %v", err)
		}
		pool.Close()
	})
	if err := pool.Ping(ctx); err != nil {
		t.Fatal(err)
	}

	const passcode = "disposable-milestone-one-passcode"
	config := app.Config{
		AppEnv: "development", HTTPAddr: "127.0.0.1:0", DatabaseURL: databaseURL,
		AdminTenantSlug: tenantSlug, AdminTenantName: "Milestone One Cafe", AdminPasscode: passcode,
		AssetBackend: "local", AssetLocalDir: t.TempDir(), MaxUploadBytes: app.DefaultMaxUploadBytes,
	}
	application := &app.App{Config: config}
	if err := application.Open(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(application.Close)

	var passcodeHash string
	if err := pool.QueryRow(ctx, "SELECT admin_passcode_hash FROM tenants WHERE slug = $1", tenantSlug).Scan(&passcodeHash); err != nil {
		t.Fatal(err)
	}
	if passcodeHash == "" || passcodeHash == passcode {
		t.Fatal("bootstrapped passcode is empty or stored in plaintext")
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	server := httptest.NewServer(httpapi.NewRouter(httpapi.RouterDeps{
		Logger: logger, AdminAuth: application.AdminAuth, Sessions: application.Sessions,
		PublicSessions: application.Sessions, SecureCookies: config.SecureCookies(),
	}))
	t.Cleanup(server.Close)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	host := &http.Client{Jar: jar}
	guest := &http.Client{}
	request := func(client *http.Client, method, path string, payload any, cookie *http.Cookie) milestoneHTTPResponse {
		t.Helper()
		var body io.Reader
		if payload != nil {
			encoded, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			body = bytes.NewReader(encoded)
		}
		req, err := http.NewRequestWithContext(ctx, method, server.URL+path, body)
		if err != nil {
			t.Fatal(err)
		}
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		contents, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return milestoneHTTPResponse{status: response.StatusCode, cookies: response.Cookies(), body: contents}
	}
	expect := func(response milestoneHTTPResponse, status int) {
		t.Helper()
		if response.status != status {
			t.Fatalf("status = %d, want %d; body = %s", response.status, status, response.body)
		}
	}
	decodeSession := func(response milestoneHTTPResponse) domain.Session {
		t.Helper()
		var session domain.Session
		if err := json.Unmarshal(response.body, &session); err != nil {
			t.Fatal(err)
		}
		return session
	}

	expect(request(guest, http.MethodGet, "/api/admin/sessions", nil, nil), http.StatusUnauthorized)
	login := request(host, http.MethodPost, "/api/admin/login", map[string]string{
		"tenantSlug": tenantSlug, "passcode": passcode,
	}, nil)
	expect(login, http.StatusOK)
	if len(login.cookies) != 1 || login.cookies[0].Name != admin.CookieName || login.cookies[0].Value == "" {
		t.Fatalf("login did not issue one admin cookie: %+v", login.cookies)
	}
	originalCookie := login.cookies[0]

	var tokenHash string
	if err := pool.QueryRow(ctx, `SELECT token_hash FROM admin_sessions
		WHERE tenant_id = (SELECT id FROM tenants WHERE slug = $1)`, tenantSlug).Scan(&tokenHash); err != nil {
		t.Fatal(err)
	}
	if tokenHash == "" || tokenHash == originalCookie.Value {
		t.Fatal("admin session token is empty or stored in plaintext")
	}

	publicSlug := tenantSlug + "-open"
	created := request(host, http.MethodPost, "/api/admin/sessions", map[string]string{
		"name": "First Cafe", "description": "Coffee with neighbors", "publicSlug": publicSlug,
	}, nil)
	expect(created, http.StatusCreated)
	draft := decodeSession(created)
	if draft.ID == "" || draft.State != domain.SessionStateDraft || draft.PublicSlug != publicSlug {
		t.Fatalf("created draft = %+v", draft)
	}
	adminPath := "/api/admin/sessions/" + draft.ID
	opened := request(host, http.MethodPost, adminPath+"/open", nil, nil)
	expect(opened, http.StatusOK)
	if session := decodeSession(opened); session.State != domain.SessionStateOpen {
		t.Fatalf("opened session state = %s", session.State)
	}

	public := request(guest, http.MethodGet, "/api/public/sessions/"+publicSlug, nil, nil)
	expect(public, http.StatusOK)
	var publicData map[string]any
	if err := json.Unmarshal(public.body, &publicData); err != nil {
		t.Fatal(err)
	}
	if len(publicData) != 5 || publicData["id"] != draft.ID || publicData["publicSlug"] != publicSlug ||
		publicData["name"] != "First Cafe" || publicData["description"] != "Coffee with neighbors" ||
		publicData["state"] != string(domain.SessionStateOpen) {
		t.Fatalf("open public lookup contract = %v", publicData)
	}

	closed := request(host, http.MethodPost, adminPath+"/close", nil, nil)
	expect(closed, http.StatusOK)
	if session := decodeSession(closed); session.State != domain.SessionStateClosed {
		t.Fatalf("closed session state = %s", session.State)
	}
	expect(request(host, http.MethodPost, "/api/admin/logout", nil, nil), http.StatusNoContent)
	expect(request(host, http.MethodGet, "/api/admin/sessions", nil, nil), http.StatusUnauthorized)
	expect(request(guest, http.MethodGet, "/api/admin/sessions", nil, originalCookie), http.StatusUnauthorized)
}
