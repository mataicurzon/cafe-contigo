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
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mataicurzon/cafe-contigo/internal/app"
	"github.com/mataicurzon/cafe-contigo/internal/auth"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/public"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

func TestSessionMetricsAPIWithPostgres(t *testing.T) {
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
	tenantSlug, foreignSlug := "metrics-api-"+suffix, "metrics-api-foreign-"+suffix
	t.Cleanup(func() {
		cleanupCtx, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		if _, err := pool.Exec(cleanupCtx, "DELETE FROM tenants WHERE slug = ANY($1::text[])", []string{tenantSlug, foreignSlug}); err != nil {
			t.Errorf("clean up metric test tenants: %v", err)
		}
	})
	const passcode = "disposable-metrics-api-passcode"
	application := &app.App{Config: app.Config{
		AppEnv: "development", HTTPAddr: "127.0.0.1:0", DatabaseURL: databaseURL,
		AdminTenantSlug: tenantSlug, AdminTenantName: "Metrics Cafe", AdminPasscode: passcode,
		AssetBackend: "local", AssetLocalDir: t.TempDir(), MaxUploadBytes: app.DefaultMaxUploadBytes,
	}}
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
		Metrics: application.Metrics,
	})
	request := func(method, path, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		for _, cookie := range cookies {
			if cookie != nil {
				req.AddCookie(cookie)
			}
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
	decode := func(w *httptest.ResponseRecorder, target any) {
		t.Helper()
		if err := json.Unmarshal(w.Body.Bytes(), target); err != nil {
			t.Fatal(err)
		}
	}
	login := func(slug string) *http.Cookie {
		t.Helper()
		w := expect(request("POST", "/api/admin/login", fmt.Sprintf(`{"tenantSlug":%q,"passcode":%q}`, slug, passcode)), http.StatusOK)
		for _, cookie := range w.Result().Cookies() {
			if cookie.Name == admin.CookieName {
				return cookie
			}
		}
		t.Fatal("admin login returned no cookie")
		return nil
	}
	createSession := func(slug string, cookie *http.Cookie) domain.Session {
		t.Helper()
		var session domain.Session
		decode(expect(request("POST", "/api/admin/sessions", fmt.Sprintf(`{"name":"Metrics night","publicSlug":%q}`, slug), cookie), http.StatusCreated), &session)
		return session
	}
	join := func(session domain.Session, name string) *http.Cookie {
		t.Helper()
		w := expect(request("POST", "/api/public/sessions/"+session.PublicSlug+"/participants", fmt.Sprintf(`{"displayName":%q}`, name)), http.StatusCreated)
		for _, cookie := range w.Result().Cookies() {
			if cookie.Name == public.ParticipantCookieName(session.ID) {
				return cookie
			}
		}
		t.Fatal("participant join returned no session cookie")
		return nil
	}
	readMetrics := func(path string, cookie *http.Cookie) service.SessionMetrics {
		t.Helper()
		w := expect(request("GET", path, "", cookie), http.StatusOK)
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("metrics cache header = %q, want no-store", w.Header().Get("Cache-Control"))
		}
		var result service.SessionMetrics
		decode(w, &result)
		if strings.Contains(w.Body.String(), cookie.Value) || strings.Contains(w.Body.String(), "browser_token_hash") {
			t.Fatalf("metrics response exposed credential material: %s", w.Body)
		}
		return result
	}

	adminCookie := login(tenantSlug)
	hash, err := auth.HashPasscode(passcode)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO tenants (slug, name, admin_passcode_hash)
		VALUES ($1, 'Foreign metrics cafe', $2)`, foreignSlug, hash); err != nil {
		t.Fatal(err)
	}
	foreignCookie := login(foreignSlug)
	session := createSession(tenantSlug+"-session", adminCookie)
	otherSession := createSession(tenantSlug+"-other", adminCookie)
	foreignSession := createSession(foreignSlug+"-session", foreignCookie)
	adminPath := "/api/admin/sessions/" + session.ID
	guestPath := "/api/sessions/" + session.ID
	adminMetricsPath := adminPath + "/metrics"
	guestMetricsPath := guestPath + "/metrics"

	empty := readMetrics(adminMetricsPath, adminCookie)
	if empty != (service.SessionMetrics{}) {
		t.Fatalf("new session metrics = %+v, want all null winners and zero drinks", empty)
	}
	var emptyJSON map[string]any
	decode(expect(request("GET", adminMetricsPath, "", adminCookie), http.StatusOK), &emptyJSON)
	if len(emptyJSON) != 10 {
		t.Fatalf("empty payload has %d keys, want 10: %+v", len(emptyJSON), emptyJSON)
	}
	for key, value := range emptyJSON {
		if key == "drinksMade" || key == "totalCreditsSpent" {
			if value != float64(0) {
				t.Fatalf("empty %s = %v", key, value)
			}
		} else if value != nil {
			t.Fatalf("empty %s = %v, want null", key, value)
		}
	}
	expect(request("GET", adminMetricsPath, ""), http.StatusUnauthorized)
	expect(request("GET", adminMetricsPath, "", foreignCookie), http.StatusNotFound)
	expect(request("GET", "/api/admin/sessions/"+foreignSession.ID+"/metrics", "", adminCookie), http.StatusNotFound)
	expect(request("GET", "/api/admin/sessions/not-a-uuid/metrics", "", adminCookie), http.StatusBadRequest)
	if got := readMetrics("/api/admin/sessions/"+otherSession.ID+"/metrics", adminCookie); got != (service.SessionMetrics{}) {
		t.Fatalf("same-tenant other session metrics = %+v", got)
	}
	expect(request("GET", guestMetricsPath, ""), http.StatusUnauthorized)
	expect(request("GET", guestMetricsPath, "", adminCookie), http.StatusUnauthorized)

	expect(request("POST", adminPath+"/open", "", adminCookie), http.StatusOK)
	expect(request("POST", "/api/admin/sessions/"+otherSession.ID+"/open", "", adminCookie), http.StatusOK)
	expect(request("POST", "/api/admin/sessions/"+foreignSession.ID+"/open", "", foreignCookie), http.StatusOK)
	guestCookie := join(session, "Alex")
	otherGuest := join(otherSession, "Blair")
	foreignGuest := join(foreignSession, "Casey")
	expect(request("GET", guestMetricsPath, "", otherGuest), http.StatusUnauthorized)
	expect(request("GET", guestMetricsPath, "", foreignGuest), http.StatusUnauthorized)
	expect(request("GET", "/api/sessions/"+otherSession.ID+"/metrics", "", guestCookie), http.StatusUnauthorized)
	joined := readMetrics(guestMetricsPath, guestCookie)
	if joined.RichestParticipant == nil || joined.RichestParticipant.DisplayName != "Alex" || joined.RichestParticipant.Balance != 0 ||
		joined.PoorestParticipant == nil || joined.PoorestParticipant.DisplayName != "Alex" ||
		joined.EarliestParticipant == nil || joined.LatestParticipant == nil ||
		joined.TopChallengeCompleter != nil || joined.BiggestDrinker != nil || joined.MostComplicatedOrder != nil || joined.DrinksMade != 0 {
		t.Fatalf("joined idle metrics = %+v", joined)
	}
	if adminView := readMetrics(adminMetricsPath, adminCookie); !reflect.DeepEqual(joined, adminView) {
		t.Fatalf("participant/admin payloads differ: guest=%+v admin=%+v", joined, adminView)
	}

	var challenge domain.Challenge
	decode(expect(request("POST", adminPath+"/challenges", `{"title":"Meet a guest","rewardAmount":5,"evidenceType":"NONE","repeatPolicy":"ONCE_PER_PARTICIPANT"}`, adminCookie), http.StatusCreated), &challenge)
	expect(request("POST", guestPath+"/challenges/"+challenge.ID+"/completions", `{}`, guestCookie), http.StatusCreated)
	earned := readMetrics(guestMetricsPath, guestCookie)
	if earned.RichestParticipant.Balance != 5 || earned.TopChallengeCompleter == nil || earned.TopChallengeCompleter.Count != 1 || earned.TopChallengeCompleter.DisplayName != "Alex" {
		t.Fatalf("challenge completion did not update metrics: %+v", earned)
	}
	var item domain.MenuItem
	decode(expect(request("POST", adminPath+"/menu", `{"name":"Latte","priceAmount":2}`, adminCookie), http.StatusCreated), &item)
	var placed service.PlaceOrderResult
	decode(expect(request("POST", guestPath+"/orders", fmt.Sprintf(`{"items":[{"menuItemID":%q,"quantity":1}]}`, item.ID), guestCookie), http.StatusCreated), &placed)
	if got := readMetrics(adminMetricsPath, adminCookie); got.DrinksMade != 0 || got.BiggestDrinker != nil || got.MostComplicatedOrder != nil || got.RichestParticipant.Balance != 3 || got.TotalCreditsSpent != 2 || got.AverageDrinkMakeSeconds != nil {
		t.Fatalf("placed order metrics = %+v", got)
	}
	statusPath := adminPath + "/orders/" + placed.Order.ID + "/status"
	expect(request("PATCH", statusPath, `{"status":"IN_PROGRESS"}`, adminCookie), http.StatusOK)
	if got := readMetrics(guestMetricsPath, guestCookie); got.DrinksMade != 0 || got.TotalCreditsSpent != 2 || got.AverageDrinkMakeSeconds != nil {
		t.Fatalf("in-progress order counted as made: %+v", got)
	}
	expect(request("PATCH", statusPath, `{"status":"READY"}`, adminCookie), http.StatusOK)
	if _, err := pool.Exec(ctx, `UPDATE orders SET placed_at = ready_at - interval '90.5 seconds',
        in_progress_at = ready_at - interval '30 seconds' WHERE id = $1`, placed.Order.ID); err != nil {
		t.Fatal(err)
	}
	ready := readMetrics(guestMetricsPath, guestCookie)
	if ready.TotalCreditsSpent != 2 || ready.AverageDrinkMakeSeconds == nil || *ready.AverageDrinkMakeSeconds != 90.5 || ready.DrinksMade != 1 || ready.BiggestDrinker == nil || ready.BiggestDrinker.DrinkCount != 1 ||
		ready.MostComplicatedOrder == nil || ready.MostComplicatedOrder.Score != 1 || ready.MostComplicatedOrder.Summary != "1× Latte" {
		t.Fatalf("ready order did not update metrics: %+v", ready)
	}
	if adminView := readMetrics(adminMetricsPath, adminCookie); !reflect.DeepEqual(ready, adminView) {
		t.Fatalf("ready participant/admin payloads differ: guest=%+v admin=%+v", ready, adminView)
	}

	var participantID string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM participants WHERE session_id = $1 AND display_name = 'Alex'`, session.ID).Scan(&participantID); err != nil {
		t.Fatal(err)
	}
	expect(request("POST", adminPath+"/participants/"+participantID+"/ledger-adjustments", `{"amount":2,"note":"bonus"}`, adminCookie), http.StatusCreated)
	adjusted := readMetrics(guestMetricsPath, guestCookie)
	if adjusted.RichestParticipant.Balance != 5 || adjusted.TotalCreditsSpent != 2 {
		t.Fatalf("ledger adjustment did not update balance: %+v", adjusted)
	}

	// A second guest makes the arrival, balance, and completion tie rules visible
	// through the same authenticated API that both dashboards poll.
	blairCookie := join(session, "Blair")
	var blairID string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM participants WHERE session_id = $1 AND display_name = 'Blair'`, session.ID).Scan(&blairID); err != nil {
		t.Fatal(err)
	}
	earlyJoin := time.Date(2026, time.September, 30, 10, 0, 0, 0, time.UTC)
	lateJoin := earlyJoin.Add(time.Hour)
	if _, err := pool.Exec(ctx, `UPDATE participants SET joined_at = CASE id WHEN $1::uuid THEN $2::timestamptz ELSE $3::timestamptz END
		WHERE id = ANY($4::uuid[])`, participantID, earlyJoin, lateJoin, []string{participantID, blairID}); err != nil {
		t.Fatal(err)
	}
	joinedTwo := readMetrics(guestMetricsPath, blairCookie)
	if joinedTwo.RichestParticipant.DisplayName != "Alex" || joinedTwo.RichestParticipant.Balance != 5 ||
		joinedTwo.PoorestParticipant.DisplayName != "Blair" || joinedTwo.PoorestParticipant.Balance != 0 ||
		joinedTwo.EarliestParticipant.DisplayName != "Alex" || !joinedTwo.EarliestParticipant.JoinedAt.Equal(earlyJoin) ||
		joinedTwo.LatestParticipant.DisplayName != "Blair" || !joinedTwo.LatestParticipant.JoinedAt.Equal(lateJoin) ||
		joinedTwo.TopChallengeCompleter.DisplayName != "Alex" || joinedTwo.TopChallengeCompleter.Count != 1 ||
		joinedTwo.TotalCreditsSpent != 2 || joinedTwo.AverageDrinkMakeSeconds == nil || *joinedTwo.AverageDrinkMakeSeconds != 90.5 || joinedTwo.DrinksMade != 1 || joinedTwo.BiggestDrinker.DisplayName != "Alex" || joinedTwo.BiggestDrinker.DrinkCount != 1 ||
		joinedTwo.MostComplicatedOrder.ParticipantDisplayName != "Alex" || joinedTwo.MostComplicatedOrder.Score != 1 ||
		joinedTwo.MostComplicatedOrder.Summary != "1× Latte" {
		t.Fatalf("two-guest metrics did not show all ten fields: %+v", joinedTwo)
	}
	if adminView := readMetrics(adminMetricsPath, adminCookie); !reflect.DeepEqual(joinedTwo, adminView) {
		t.Fatalf("two-guest participant/admin payloads differ: guest=%+v admin=%+v", joinedTwo, adminView)
	}

	var blairCompletion service.ChallengeCompletionResult
	decode(expect(request("POST", guestPath+"/challenges/"+challenge.ID+"/completions", `{}`, blairCookie), http.StatusCreated), &blairCompletion)
	tied := readMetrics(adminMetricsPath, adminCookie)
	if tied.RichestParticipant.DisplayName != "Alex" || tied.PoorestParticipant.DisplayName != "Alex" ||
		tied.RichestParticipant.Balance != 5 || tied.PoorestParticipant.Balance != 5 ||
		tied.TopChallengeCompleter.DisplayName != "Alex" || tied.TopChallengeCompleter.Count != 1 {
		t.Fatalf("balance/completion ties did not select earliest join: %+v", tied)
	}
	if _, err := pool.Exec(ctx, `UPDATE challenge_completions SET status = 'REVOKED' WHERE id = $1`, blairCompletion.Completion.ID); err != nil {
		t.Fatal(err)
	}
	revoked := readMetrics(guestMetricsPath, blairCookie)
	if revoked.TopChallengeCompleter.DisplayName != "Alex" || revoked.TopChallengeCompleter.Count != 1 ||
		revoked.RichestParticipant.Balance != 5 || revoked.PoorestParticipant.Balance != 5 {
		t.Fatalf("revoked completion changed ledger balance or won count: %+v", revoked)
	}

	var cancelled service.PlaceOrderResult
	decode(expect(request("POST", guestPath+"/orders", fmt.Sprintf(`{"items":[{"menuItemID":%q,"quantity":2}],"note":"private note"}`, item.ID), blairCookie), http.StatusCreated), &cancelled)
	placedBlair := readMetrics(adminMetricsPath, adminCookie)
	if placedBlair.TotalCreditsSpent != 6 || placedBlair.AverageDrinkMakeSeconds == nil || *placedBlair.AverageDrinkMakeSeconds != 90.5 || placedBlair.DrinksMade != 1 || placedBlair.BiggestDrinker.DisplayName != "Alex" ||
		placedBlair.MostComplicatedOrder.Summary != "1× Latte" || placedBlair.PoorestParticipant.DisplayName != "Blair" ||
		placedBlair.PoorestParticipant.Balance != 1 {
		t.Fatalf("placed order changed ready metrics or missed spend: %+v", placedBlair)
	}
	expect(request("PATCH", adminPath+"/orders/"+cancelled.Order.ID+"/status", `{"status":"CANCELLED"}`, adminCookie), http.StatusOK)
	final := readMetrics(guestMetricsPath, guestCookie)
	if !reflect.DeepEqual(placedBlair, final) {
		t.Fatalf("cancelled order changed metrics: before=%+v after=%+v", placedBlair, final)
	}
	if adminView := readMetrics(adminMetricsPath, adminCookie); !reflect.DeepEqual(final, adminView) {
		t.Fatalf("final participant/admin payloads differ: guest=%+v admin=%+v", final, adminView)
	}
	expect(request("POST", adminPath+"/close", "", adminCookie), http.StatusOK)
	if closed := readMetrics(guestMetricsPath, blairCookie); !reflect.DeepEqual(final, closed) {
		t.Fatalf("guest post-close metrics changed: before=%+v after=%+v", final, closed)
	}
	if closed := readMetrics(adminMetricsPath, adminCookie); !reflect.DeepEqual(final, closed) {
		t.Fatalf("admin post-close metrics changed: before=%+v after=%+v", final, closed)
	}
	expect(request("POST", "/api/public/sessions/"+session.PublicSlug+"/participants", `{"displayName":"New guest"}`), http.StatusConflict)
	expect(request("POST", adminPath+"/participants/"+participantID+"/deactivate", "", adminCookie), http.StatusOK)
	expect(request("GET", guestMetricsPath, "", guestCookie), http.StatusUnauthorized)
	expectedInactive := final
	expectedInactive.EarliestParticipant = &service.ArrivalMetric{DisplayName: "Blair", JoinedAt: lateJoin}
	inactive := readMetrics(adminMetricsPath, adminCookie)
	if !reflect.DeepEqual(expectedInactive, inactive) {
		t.Fatalf("inactive participant changed unexpected metrics: want=%+v got=%+v", expectedInactive, inactive)
	}
	if guestView := readMetrics(guestMetricsPath, blairCookie); !reflect.DeepEqual(inactive, guestView) {
		t.Fatalf("inactive participant/admin payloads differ: guest=%+v admin=%+v", guestView, inactive)
	}
}
