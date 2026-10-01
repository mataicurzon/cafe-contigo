package httpapi_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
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
	"github.com/mataicurzon/cafe-contigo/internal/app"
	"github.com/mataicurzon/cafe-contigo/internal/auth"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

// TestMilestoneSixWithPostgres exercises the admin and guest paths as one cafe session.
// Focused tests cover the concurrent balance and close races within the same suite.
func TestMilestoneSixWithPostgres(t *testing.T) {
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
	suffix := strings.ToLower(rand.Text())
	tenantSlug, foreignSlug := "milestone-six-"+suffix, "milestone-six-foreign-"+suffix
	t.Cleanup(func() {
		cleanupCtx, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		if _, err := pool.Exec(cleanupCtx, "DELETE FROM tenants WHERE slug = ANY($1::text[])", []string{tenantSlug, foreignSlug}); err != nil {
			t.Errorf("clean up tenants: %v", err)
		}
	})
	const passcode = "disposable-milestone-six-passcode"
	application := &app.App{Config: app.Config{AppEnv: "development", HTTPAddr: "127.0.0.1:0", DatabaseURL: databaseURL,
		AdminTenantSlug: tenantSlug, AdminTenantName: "Milestone Six Cafe", AdminPasscode: passcode,
		AssetBackend: "local", AssetLocalDir: t.TempDir(), MaxUploadBytes: app.DefaultMaxUploadBytes}}
	if err := application.Open(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(application.Close)
	router := httpapi.NewRouter(httpapi.RouterDeps{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), AdminAuth: application.AdminAuth,
		Sessions: application.Sessions, PublicSessions: application.Sessions,
		ParticipantJoin: application.Participants, ParticipantAuth: application.Participants,
		ParticipantContext: application.Participants, AdminParticipants: application.Participants,
		Challenges: application.Challenges, Menu: application.Menu, Orders: application.Orders,
	})
	request := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	expect := func(w *httptest.ResponseRecorder, status int) *httptest.ResponseRecorder {
		t.Helper()
		if w.Code != status {
			t.Fatalf("status=%d want=%d body=%s", w.Code, status, w.Body)
		}
		return w
	}
	decode := func(w *httptest.ResponseRecorder, value any) {
		t.Helper()
		if err := json.Unmarshal(w.Body.Bytes(), value); err != nil {
			t.Fatal(err)
		}
	}
	login := func(slug string) *http.Cookie {
		t.Helper()
		w := expect(request("POST", "/api/admin/login", fmt.Sprintf(`{"tenantSlug":%q,"passcode":%q}`, slug, passcode), nil), 200)
		for _, cookie := range w.Result().Cookies() {
			if cookie.Name == admin.CookieName {
				return cookie
			}
		}
		t.Fatal("admin login returned no cookie")
		return nil
	}
	adminCookie := login(tenantSlug)
	hash, err := auth.HashPasscode(passcode)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO tenants (slug, name, admin_passcode_hash) VALUES ($1, 'Foreign Cafe', $2)`, foreignSlug, hash); err != nil {
		t.Fatal(err)
	}
	foreignCookie := login(foreignSlug)

	var session, otherSession domain.Session
	decode(expect(request("POST", "/api/admin/sessions", fmt.Sprintf(`{"name":"Sunday Cafe","publicSlug":%q}`, tenantSlug+"-session"), adminCookie), 201), &session)
	decode(expect(request("POST", "/api/admin/sessions", fmt.Sprintf(`{"name":"Other Cafe","publicSlug":%q}`, tenantSlug+"-other"), adminCookie), 201), &otherSession)
	adminPath := "/api/admin/sessions/" + session.ID
	guestPath := "/api/sessions/" + session.ID
	var item domain.MenuItem
	decode(expect(request("POST", adminPath+"/menu", `{"name":"Coffee","priceAmount":4}`, adminCookie), 201), &item)
	var challenge domain.Challenge
	decode(expect(request("POST", adminPath+"/challenges", `{"title":"Meet a guest","rewardAmount":10,"evidenceType":"NONE","repeatPolicy":"ONCE_PER_PARTICIPANT"}`, adminCookie), 201), &challenge)
	expect(request("POST", adminPath+"/open", "", adminCookie), 200)
	join := expect(request("POST", "/api/public/sessions/"+session.PublicSlug+"/participants", `{"displayName":"Alex"}`, nil), 201)
	var joined struct {
		Participant struct {
			ID string `json:"id"`
		} `json:"participant"`
	}
	decode(join, &joined)
	guestCookie := join.Result().Cookies()[0]
	personPath := adminPath + "/participants/" + joined.Participant.ID
	ledgerPath := personPath + "/ledger-adjustments"
	expect(request("POST", guestPath+"/challenges/"+challenge.ID+"/completions", `{}`, guestCookie), 201)
	orderBody := fmt.Sprintf(`{"items":[{"menuItemID":%q,"quantity":1}]}`, item.ID)
	var order service.PlaceOrderResult
	decode(expect(request("POST", guestPath+"/orders", orderBody, guestCookie), 201), &order)
	if order.Balance != 6 {
		t.Fatalf("post-order balance=%d", order.Balance)
	}
	expect(request("POST", adminPath+"/participants", `{"displayName":"Blair"}`, adminCookie), 201)
	expect(request("PATCH", personPath, `{"displayName":"Alex Rivera"}`, adminCookie), 200)
	expect(request("POST", personPath+"/deactivate", "", adminCookie), 200)
	expect(request("GET", guestPath+"/me", "", guestCookie), 401)
	expect(request("POST", personPath+"/reactivate", "", adminCookie), 200)
	expect(request("POST", "/api/public/sessions/"+session.PublicSlug+"/participants", `{"displayName":"Alex Rivera"}`, nil), 409)
	// Restore a browser token in the fixture to verify the remaining guest history reads.
	guestHash := sha256.Sum256([]byte(guestCookie.Value))
	if _, err := pool.Exec(ctx, "UPDATE participants SET browser_token_hash = $1 WHERE id = $2", hex.EncodeToString(guestHash[:]), joined.Participant.ID); err != nil {
		t.Fatal(err)
	}
	expect(request("POST", ledgerPath, `{"amount":5,"note":"Bonus for helping"}`, adminCookie), 201)
	expect(request("DELETE", adminPath+"/challenges/"+challenge.ID, "", adminCookie), 200)
	expect(request("DELETE", adminPath+"/menu/"+item.ID, "", adminCookie), 200)
	var adminChallenges []domain.Challenge
	decode(expect(request("GET", adminPath+"/challenges", "", adminCookie), 200), &adminChallenges)
	if len(adminChallenges) != 0 {
		t.Fatalf("deleted challenge remains in admin setup=%+v", adminChallenges)
	}
	if w := expect(request("GET", guestPath+"/challenges", "", guestCookie), 200); strings.Contains(w.Body.String(), `"title":"Meet a guest"`) {
		t.Fatalf("inactive challenge remains visible: %s", w.Body)
	}
	if w := expect(request("GET", guestPath+"/menu", "", guestCookie), 200); strings.Contains(w.Body.String(), `"name":"Coffee"`) {
		t.Fatalf("inactive menu item remains visible: %s", w.Body)
	}
	expect(request("POST", adminPath+"/close", "", adminCookie), 200)
	expect(request("POST", ledgerPath, `{"amount":-2,"note":"Correction after close"}`, adminCookie), 201)
	var summaries []domain.ParticipantSummary
	decode(expect(request("GET", adminPath+"/participants", "", adminCookie), 200), &summaries)
	if len(summaries) != 2 || summaries[0].DisplayName != "Alex Rivera" || !summaries[0].IsActive || summaries[0].Balance != 9 || summaries[0].OrderCount != 1 || summaries[0].ChallengeCompletionCount != 1 || summaries[1].DisplayName != "Blair" || summaries[1].Balance != 0 {
		t.Fatalf("final participant summaries=%+v", summaries)
	}
	var ledger []service.LedgerAdjustmentEntry
	decode(expect(request("GET", ledgerPath, "", adminCookie), 200), &ledger)
	if len(ledger) != 4 || ledger[0].Amount != -2 || ledger[0].Note != "Correction after close" || ledger[1].Amount != 5 || ledger[1].Note != "Bonus for helping" || ledger[2].Amount != -4 || ledger[3].Amount != 10 {
		t.Fatalf("final ledger=%+v", ledger)
	}
	expect(request("GET", ledgerPath, "", foreignCookie), 404)
	expect(request("GET", "/api/admin/sessions/"+otherSession.ID+"/participants/"+joined.Participant.ID+"/ledger-adjustments", "", adminCookie), 404)
	for _, check := range []struct{ method, path, body string }{
		{"POST", "/api/public/sessions/" + session.PublicSlug + "/participants", `{"displayName":"New guest"}`},
		{"POST", guestPath + "/challenges/" + challenge.ID + "/completions", `{}`},
		{"POST", guestPath + "/orders", orderBody},
	} {
		cookie := guestCookie
		if strings.HasPrefix(check.path, "/api/public/") {
			cookie = nil
		}
		expect(request(check.method, check.path, check.body, cookie), 409)
	}
	expect(request("GET", guestPath+"/me", "", guestCookie), 200)
	expect(request("GET", guestPath+"/orders/mine", "", guestCookie), 200)
	expect(request("GET", guestPath+"/challenges/completions/mine", "", guestCookie), 200)
	expect(request("GET", "/api/sessions/"+otherSession.ID+"/me", "", guestCookie), 401)
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM currency_ledger_entries WHERE participant_id = $1`, joined.Participant.ID).Scan(&count); err != nil || count != 4 {
		t.Fatalf("partial or post-close ledger writes count=%d err=%v", count, err)
	}
	expect(request("POST", adminPath+"/open", "", adminCookie), 200)
	expect(request("POST", "/api/public/sessions/"+session.PublicSlug+"/participants", `{"displayName":"New guest"}`, nil), 201)
}
