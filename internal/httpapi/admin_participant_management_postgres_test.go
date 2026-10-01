package httpapi_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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
	"github.com/mataicurzon/cafe-contigo/internal/auth"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/public"
	"github.com/mataicurzon/cafe-contigo/internal/service"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

func TestAdminParticipantManagementWithPostgres(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set TEST_DATABASE_URL to a migrated Postgres database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	repo := &store.Store{Queries: database.New(pool), Beginner: pool}
	sessions := service.NewSessionService(repo)
	participants := service.NewParticipantService(repo)
	router := httpapi.NewRouter(httpapi.RouterDeps{
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		AdminAuth: service.NewAdminAuthService(repo), AdminParticipants: participants,
		Sessions: sessions, PublicSessions: sessions, ParticipantJoin: participants,
		ParticipantAuth: participants, ParticipantContext: participants,
		Challenges: service.NewChallengeService(repo), Orders: service.NewOrderService(repo),
	})
	suffix := strings.ToLower(rand.Text())
	slugs := []string{"manage-participants-a-" + suffix, "manage-participants-b-" + suffix}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, err := pool.Exec(cleanupCtx, "DELETE FROM tenants WHERE slug = ANY($1::text[])", slugs); err != nil {
			t.Errorf("clean up participant management tenants: %v", err)
		}
	})
	hash, err := auth.HashPasscode("manage-participants-passcode")
	if err != nil {
		t.Fatal(err)
	}
	var tenants [2]string
	for i, slug := range slugs {
		if err := pool.QueryRow(ctx, `INSERT INTO tenants (slug, name, admin_passcode_hash)
			VALUES ($1, 'Participant management', $2) RETURNING id::text`, slug, hash).Scan(&tenants[i]); err != nil {
			t.Fatal(err)
		}
	}
	var sessionID, otherSessionID, foreignSessionID string
	for _, row := range []struct {
		tenant, slug string
		dest         *string
	}{
		{tenants[0], slugs[0], &sessionID},
		{tenants[0], slugs[0] + "-other", &otherSessionID},
		{tenants[1], slugs[1], &foreignSessionID},
	} {
		if err := pool.QueryRow(ctx, `INSERT INTO sessions (tenant_id, public_slug, name, state)
			VALUES ($1, $2, 'Participant management', 'OPEN') RETURNING id::text`, row.tenant, row.slug).Scan(row.dest); err != nil {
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
	expect := func(w *httptest.ResponseRecorder, status int) {
		t.Helper()
		if w.Code != status {
			t.Fatalf("status=%d want=%d body=%s", w.Code, status, w.Body)
		}
	}
	login := func(slug string) *http.Cookie {
		t.Helper()
		w := request("POST", "/api/admin/login", fmt.Sprintf(`{"tenantSlug":%q,"passcode":"manage-participants-passcode"}`, slug), nil)
		expect(w, 200)
		for _, cookie := range w.Result().Cookies() {
			if cookie.Name == admin.CookieName {
				return cookie
			}
		}
		t.Fatal("admin login returned no cookie")
		return nil
	}
	adminA, adminB := login(slugs[0]), login(slugs[1])
	path := "/api/admin/sessions/" + sessionID + "/participants"
	expect(request("POST", path, `{"displayName":"Alex"}`, nil), 401)
	expect(request("POST", path, `{"displayName":"Alex"}`, adminB), 404)
	expect(request("POST", "/api/admin/sessions/"+foreignSessionID+"/participants", `{"displayName":"Alex"}`, adminA), 404)
	expect(request("POST", path, `{"displayName":" "}`, adminA), 400)
	expect(request("POST", path, `{"displayName":"Alex","extra":1}`, adminA), 400)
	created := request("POST", path, `{"displayName":"  Alex   Doe  "}`, adminA)
	expect(created, 201)
	var person domain.ParticipantRecord
	if err := json.Unmarshal(created.Body.Bytes(), &person); err != nil {
		t.Fatal(err)
	}
	if person.ID == "" || person.DisplayName != "Alex Doe" || !person.IsActive {
		t.Fatalf("created participant = %+v", person)
	}
	var tokenHash *string
	if err := pool.QueryRow(ctx, "SELECT browser_token_hash FROM participants WHERE id = $1", person.ID).Scan(&tokenHash); err != nil || tokenHash != nil {
		t.Fatalf("admin-created participant token hash = %v, %v", tokenHash, err)
	}
	expect(request("POST", path, `{"displayName":"alex doe"}`, adminA), 409)
	personPath := path + "/" + person.ID
	expect(request("PATCH", "/api/admin/sessions/"+otherSessionID+"/participants/"+person.ID, `{"displayName":"Wrong"}`, adminA), 404)
	expect(request("PATCH", personPath, `{"displayName":"Wrong"}`, adminB), 404)
	expect(request("PATCH", personPath, `{"displayName":" "}`, adminA), 400)
	joined := request("POST", "/api/public/sessions/"+slugs[0]+"/participants", `{"displayName":"Alex Doe"}`, nil)
	expect(joined, 409)
	if len(joined.Result().Cookies()) != 0 {
		t.Fatal("name-only claim issued a participant cookie")
	}
	// Seed a known browser identity to exercise admin changes to an existing guest.
	rawToken := strings.Repeat("A", 43)
	guestHash := sha256.Sum256([]byte(rawToken))
	if _, err := repo.RotateParticipantToken(ctx, tenants[0], sessionID, person.ID, "alex doe", hex.EncodeToString(guestHash[:])); err != nil {
		t.Fatal(err)
	}
	guestCookie := &http.Cookie{Name: public.ParticipantCookieName(sessionID), Value: rawToken}
	renamed := request("PATCH", personPath, `{"displayName":"Alex Renamed"}`, adminA)
	expect(renamed, 200)
	if err := json.Unmarshal(renamed.Body.Bytes(), &person); err != nil || person.DisplayName != "Alex Renamed" {
		t.Fatalf("renamed participant = %s, %v", renamed.Body, err)
	}
	me := request("GET", "/api/sessions/"+sessionID+"/me", "", guestCookie)
	expect(me, 200)
	if !strings.Contains(me.Body.String(), `"displayName":"Alex Renamed"`) {
		t.Fatalf("guest did not see corrected name: %s", me.Body)
	}
	var challengeID, itemID string
	if err := pool.QueryRow(ctx, `INSERT INTO challenges
		(tenant_id, session_id, title, reward_amount, evidence_type, repeat_policy)
		VALUES ($1, $2, 'Help', 2, 'NONE', 'REPEATABLE') RETURNING id::text`, tenants[0], sessionID).Scan(&challengeID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO menu_items
		(tenant_id, session_id, name, price_amount) VALUES ($1, $2, 'Water', 0) RETURNING id::text`, tenants[0], sessionID).Scan(&itemID); err != nil {
		t.Fatal(err)
	}
	completionPath := "/api/sessions/" + sessionID + "/challenges/" + challengeID + "/completions"
	orderPath := "/api/sessions/" + sessionID + "/orders"
	orderBody := fmt.Sprintf(`{"items":[{"menuItemID":%q,"quantity":1,"customizations":{}}]}`, itemID)
	expect(request("POST", completionPath, `{"response":{}}`, guestCookie), 201)
	expect(request("POST", orderPath, orderBody, guestCookie), 201)
	expect(request("POST", personPath+"/deactivate", "", adminA), 200)
	expect(request("POST", personPath+"/deactivate", "", adminA), 409)
	expect(request("GET", "/api/sessions/"+sessionID+"/me", "", guestCookie), 401)
	inactiveJoin := request("POST", "/api/public/sessions/"+slugs[0]+"/participants", `{"displayName":"Alex Renamed"}`, nil)
	expect(inactiveJoin, 409)
	if !strings.Contains(inactiveJoin.Body.String(), `"code":"PARTICIPANT_NAME_TAKEN"`) {
		t.Fatalf("inactive join response = %s", inactiveJoin.Body)
	}
	expect(request("POST", completionPath, `{"response":{}}`, guestCookie), 401)
	expect(request("POST", orderPath, orderBody, guestCookie), 401)
	if _, err := repo.CompleteChallenge(ctx, store.CompleteChallengeInput{
		TenantID: tenants[0], SessionID: sessionID, ParticipantID: person.ID, ChallengeID: challengeID,
	}); !errors.Is(err, store.ErrChallengeRule) {
		t.Fatalf("stale completion after deactivation = %v", err)
	}
	if _, err := repo.PlaceOrder(ctx, store.PlaceOrderInput{
		TenantID: tenants[0], SessionID: sessionID, ParticipantID: person.ID,
		Items: []store.PlaceOrderItem{{MenuItemID: itemID, Quantity: 1, Customizations: map[string]string{}}},
	}); !errors.Is(err, store.ErrOrderRule) {
		t.Fatalf("stale order after deactivation = %v", err)
	}
	summary := request("GET", path, "", adminA)
	expect(summary, 200)
	var participantsList []domain.ParticipantSummary
	if err := json.Unmarshal(summary.Body.Bytes(), &participantsList); err != nil || len(participantsList) != 1 ||
		participantsList[0].IsActive || participantsList[0].Balance != 2 ||
		participantsList[0].ChallengeCompletionCount != 1 || participantsList[0].OrderCount != 1 {
		t.Fatalf("history after deactivation = %s, %v", summary.Body, err)
	}
	expect(request("POST", personPath+"/reactivate", "", adminA), 200)
	expect(request("POST", personPath+"/reactivate", "", adminA), 409)
	expect(request("GET", "/api/sessions/"+sessionID+"/me", "", guestCookie), 401)
	resumed := request("POST", "/api/public/sessions/"+slugs[0]+"/participants", `{"displayName":"Alex Renamed"}`, nil)
	expect(resumed, 409)
	expect(request("GET", "/api/sessions/"+sessionID+"/me", "", guestCookie), 401)
	var completionsBefore, rewardsBefore int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM challenge_completions
		WHERE session_id = $1 AND participant_id = $2`, sessionID, person.ID).Scan(&completionsBefore); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM currency_ledger_entries
		WHERE session_id = $1 AND participant_id = $2 AND reason = 'CHALLENGE_REWARD'`, sessionID, person.ID).Scan(&rewardsBefore); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	completionResult := make(chan error, 1)
	deactivationResult := make(chan error, 1)
	var workers sync.WaitGroup
	workers.Add(2)
	go func() {
		defer workers.Done()
		<-start
		_, err := repo.CompleteChallenge(ctx, store.CompleteChallengeInput{
			TenantID: tenants[0], SessionID: sessionID, ParticipantID: person.ID, ChallengeID: challengeID,
		})
		completionResult <- err
	}()
	go func() {
		defer workers.Done()
		<-start
		_, err := repo.SetParticipantActive(ctx, tenants[0], sessionID, person.ID, false)
		deactivationResult <- err
	}()
	close(start)
	workers.Wait()
	completionErr, deactivationErr := <-completionResult, <-deactivationResult
	if deactivationErr != nil || completionErr != nil && !errors.Is(completionErr, store.ErrChallengeRule) {
		t.Fatalf("concurrent completion=%v deactivation=%v", completionErr, deactivationErr)
	}
	var completionsAfter, rewardsAfter int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM challenge_completions
		WHERE session_id = $1 AND participant_id = $2`, sessionID, person.ID).Scan(&completionsAfter); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM currency_ledger_entries
		WHERE session_id = $1 AND participant_id = $2 AND reason = 'CHALLENGE_REWARD'`, sessionID, person.ID).Scan(&rewardsAfter); err != nil {
		t.Fatal(err)
	}
	completed := 0
	if completionErr == nil {
		completed = 1
	}
	if completionsAfter != completionsBefore+completed || rewardsAfter != rewardsBefore+completed {
		t.Fatalf("concurrent completion created partial history: completion %d->%d reward %d->%d error=%v",
			completionsBefore, completionsAfter, rewardsBefore, rewardsAfter, completionErr)
	}
	expect(request("GET", "/api/sessions/"+sessionID+"/me", "", guestCookie), 401)
	expect(request("POST", personPath+"/reactivate", "", adminA), 200)
	var ordersBefore int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM orders WHERE session_id = $1 AND participant_id = $2`, sessionID, person.ID).Scan(&ordersBefore); err != nil {
		t.Fatal(err)
	}
	start = make(chan struct{})
	orderResult := make(chan error, 1)
	renameResult := make(chan error, 1)
	workers.Add(2)
	go func() {
		defer workers.Done()
		<-start
		_, err := repo.PlaceOrder(ctx, store.PlaceOrderInput{
			TenantID: tenants[0], SessionID: sessionID, ParticipantID: person.ID,
			Items: []store.PlaceOrderItem{{MenuItemID: itemID, Quantity: 1, Customizations: map[string]string{}}},
		})
		orderResult <- err
	}()
	go func() {
		defer workers.Done()
		<-start
		_, err := repo.RenameParticipant(ctx, tenants[0], sessionID, person.ID, "Alex Concurrent", "alex concurrent")
		renameResult <- err
	}()
	close(start)
	workers.Wait()
	if orderErr, renameErr := <-orderResult, <-renameResult; orderErr != nil || renameErr != nil {
		t.Fatalf("concurrent order=%v rename=%v", orderErr, renameErr)
	}
	var ordersAfter int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM orders WHERE session_id = $1 AND participant_id = $2`, sessionID, person.ID).Scan(&ordersAfter); err != nil {
		t.Fatal(err)
	}
	if ordersAfter != ordersBefore+1 {
		t.Fatalf("concurrent rename lost an order: %d -> %d", ordersBefore, ordersAfter)
	}
	if _, err := repo.RotateParticipantToken(ctx, tenants[0], sessionID, person.ID, "alex renamed", strings.Repeat("a", 64)); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("stale old-name token rotation = %v", err)
	}
	closed := request("POST", "/api/admin/sessions/"+sessionID+"/close", "", adminA)
	expect(closed, 200)
	expect(request("POST", path, `{"displayName":"New Guest"}`, adminA), 409)
	expect(request("PATCH", personPath, `{"displayName":"Alex Final"}`, adminA), 200)
	expect(request("POST", personPath+"/deactivate", "", adminA), 200)
	expect(request("POST", personPath+"/reactivate", "", adminA), 200)
	expect(request("POST", "/api/public/sessions/"+slugs[0]+"/participants", `{"displayName":"New Guest"}`, nil), 409)
	expect(request("POST", "/api/public/sessions/"+slugs[0]+"/participants", `{"displayName":"Alex Final"}`, nil), 409)
	if final := request("GET", path, "", adminA); final.Code != 200 || !strings.Contains(final.Body.String(), `"displayName":"Alex Final"`) {
		t.Fatalf("closed participant history = %d %s", final.Code, final.Body)
	}
}
