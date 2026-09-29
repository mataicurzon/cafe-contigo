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
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi"
	"github.com/mataicurzon/cafe-contigo/internal/service"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

func TestChallengeCompletionWithPostgres(t *testing.T) {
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
	repo := &store.Store{Queries: database.New(pool), Beginner: pool}
	sessions := service.NewSessionService(repo)
	participants := service.NewParticipantService(repo)
	router := httpapi.NewRouter(httpapi.RouterDeps{
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		PublicSessions: sessions, ParticipantJoin: participants, ParticipantAuth: participants,
		ParticipantContext: participants, Challenges: service.NewChallengeService(repo),
	})
	suffix := strings.ToLower(rand.Text())
	slug := "challenge-complete-" + suffix
	var tenantID, sessionID, otherSessionID string
	if err := pool.QueryRow(ctx, `INSERT INTO tenants (slug, name, admin_passcode_hash)
		VALUES ($1, 'Challenge completion', 'hash') RETURNING id::text`, slug).Scan(&tenantID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, err := pool.Exec(cleanupCtx, "DELETE FROM tenants WHERE id = $1", tenantID); err != nil {
			t.Errorf("clean up completion tenant: %v", err)
		}
	})
	for _, row := range []struct {
		slug string
		dest *string
	}{
		{slug, &sessionID}, {slug + "-other", &otherSessionID},
	} {
		if err := pool.QueryRow(ctx, `INSERT INTO sessions (tenant_id, public_slug, name, state)
			VALUES ($1, $2, 'Challenge completion', 'OPEN') RETURNING id::text`, tenantID, row.slug).Scan(row.dest); err != nil {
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
	join := func(name string) (string, *http.Cookie) {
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
	participantID, cookie := join("Alex")
	_, otherCookie := join("Blair")
	challenge := func(title, evidence, repeat string, amount int, active bool, session string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO challenges
			(tenant_id, session_id, title, reward_amount, evidence_type, repeat_policy, is_active)
			VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id::text`,
			tenantID, session, title, amount, evidence, repeat, active).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	oneShot := challenge("Meet a guest", "TEXT", "ONCE_PER_PARTICIPANT", 5, true, sessionID)
	path := func(id string) string { return "/api/sessions/" + sessionID + "/challenges/" + id + "/completions" }
	expect := func(w *httptest.ResponseRecorder, status int) {
		t.Helper()
		if w.Code != status {
			t.Fatalf("status=%d want=%d body=%s", w.Code, status, w.Body)
		}
	}
	expect(request("POST", path(oneShot), `{}`, nil), 401)
	expect(request("POST", path(oneShot), `{}`, cookie), 400)
	expect(request("POST", path(oneShot), `{"response":{"text":"  "}}`, cookie), 400)
	expect(request("POST", path(oneShot), `{"response":{"text":42}}`, cookie), 400)
	expect(request("POST", path(oneShot), `{"response":[]}`, cookie), 400)
	expect(request("POST", path(oneShot), `{"response":{"text":"Hi"},"participantID":"other"}`, cookie), 400)
	expect(request("POST", path("00000000-0000-0000-0000-000000000000"), `{}`, cookie), 404)
	expect(request("POST", path(challenge("Foreign", "NONE", "REPEATABLE", 2, true, otherSessionID)), `{}`, cookie), 404)
	expect(request("POST", path(challenge("Inactive", "NONE", "REPEATABLE", 2, false, sessionID)), `{}`, cookie), 422)
	expect(request("POST", path(challenge("Photo", "PHOTO", "REPEATABLE", 2, true, sessionID)), `{}`, cookie), 422)
	w := request("POST", path(oneShot), `{"response":{"text":"  Hi there  "}}`, cookie)
	expect(w, 201)
	var earned service.ChallengeCompletionResult
	if err := json.Unmarshal(w.Body.Bytes(), &earned); err != nil {
		t.Fatal(err)
	}
	if earned.Completion.ID == "" || earned.Completion.CompletedAt.IsZero() || earned.LedgerEntry == nil || earned.LedgerEntry.Amount != 5 || earned.Balance != 5 {
		t.Fatalf("earned result = %+v", earned)
	}
	expect(request("POST", path(oneShot), `{"response":{"text":"Again"}}`, cookie), 422)
	if w := request("GET", "/api/sessions/"+sessionID+"/me", "", cookie); w.Code != 200 || !strings.Contains(w.Body.String(), `"balance":5`) {
		t.Fatalf("balance after reward status=%d body=%s", w.Code, w.Body)
	}
	var savedText string
	if err := pool.QueryRow(ctx, `SELECT response->>'text' FROM challenge_completions WHERE id = $1`, earned.Completion.ID).Scan(&savedText); err != nil || savedText != "Hi there" {
		t.Fatalf("saved text = %q, %v", savedText, err)
	}
	if w := request("POST", path(oneShot), `{"response":{"text":"Blair's turn"}}`, otherCookie); w.Code != 201 {
		t.Fatalf("other participant status=%d body=%s", w.Code, w.Body)
	}
	zero := challenge("Free task", "NONE", "ONCE_PER_PARTICIPANT", 0, true, sessionID)
	w = request("POST", path(zero), `{}`, cookie)
	expect(w, 201)
	var free service.ChallengeCompletionResult
	if err := json.Unmarshal(w.Body.Bytes(), &free); err != nil || free.LedgerEntry != nil || free.Balance != 5 {
		t.Fatalf("zero reward result = %+v, %v", free, err)
	}
	// The row locks serialize simultaneous one-shot submissions for one challenge.
	race := challenge("Race", "NONE", "ONCE_PER_PARTICIPANT", 3, true, sessionID)
	const contenders = 8
	results := make(chan int, contenders)
	var workers sync.WaitGroup
	for range contenders {
		workers.Add(1)
		go func() {
			defer workers.Done()
			results <- request("POST", path(race), `{}`, cookie).Code
		}()
	}
	workers.Wait()
	close(results)
	counts := map[int]int{}
	for status := range results {
		counts[status]++
	}
	if counts[201] != 1 || counts[422] != contenders-1 {
		t.Fatalf("concurrent one-shot statuses = %v", counts)
	}
	repeat := challenge("Repeat", "NONE", "REPEATABLE", 2, true, sessionID)
	expect(request("POST", path(repeat), `{}`, cookie), 201)
	expect(request("POST", path(repeat), `{}`, cookie), 201)
	var completionCount, rewardCount, rewardSum int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM challenge_completions
		WHERE challenge_id = $1 AND participant_id = $2`, race, participantID).Scan(&completionCount); err != nil || completionCount != 1 {
		t.Fatalf("race completions = %d, %v", completionCount, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*), COALESCE(sum(amount), 0) FROM currency_ledger_entries
		WHERE participant_id = $1`, participantID).Scan(&rewardCount, &rewardSum); err != nil || rewardCount != 4 || rewardSum != 12 {
		t.Fatalf("ledger count=%d sum=%d err=%v", rewardCount, rewardSum, err)
	}
	raceClose := challenge("Close race", "NONE", "REPEATABLE", 3, true, sessionID)
	start := make(chan struct{})
	completed := make(chan *httptest.ResponseRecorder, 1)
	closed := make(chan error, 1)
	go func() {
		<-start
		completed <- request("POST", path(raceClose), `{}`, cookie)
	}()
	go func() {
		<-start
		_, closeErr := pool.Exec(ctx, "UPDATE sessions SET state='CLOSED' WHERE id=$1 AND state='OPEN'", sessionID)
		closed <- closeErr
	}()
	close(start)
	raceResponse := <-completed
	if err := <-closed; err != nil {
		t.Fatal(err)
	}
	if raceResponse.Code != 201 && raceResponse.Code != 409 {
		t.Fatalf("completion/close race status=%d body=%s", raceResponse.Code, raceResponse.Body)
	}
	var raceCompletions, raceRewards int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM challenge_completions WHERE challenge_id = $1`, raceClose).Scan(&raceCompletions); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM currency_ledger_entries l JOIN challenge_completions c ON c.id = l.challenge_completion_id WHERE c.challenge_id = $1`, raceClose).Scan(&raceRewards); err != nil {
		t.Fatal(err)
	}
	want := map[bool]int{true: 1, false: 0}[raceResponse.Code == 201]
	if raceCompletions != want || raceRewards != want {
		t.Fatalf("completion/close race rows: completions=%d rewards=%d status=%d", raceCompletions, raceRewards, raceResponse.Code)
	}
	closedCompletion := request("POST", path(repeat), `{}`, cookie)
	expect(closedCompletion, 409)
	if !strings.Contains(closedCompletion.Body.String(), `"code":"CONFLICT"`) {
		t.Fatalf("closed-session completion = %s", closedCompletion.Body)
	}
	if w := request("GET", "/api/sessions/"+sessionID+"/challenges", "", cookie); w.Code != 200 {
		t.Fatalf("closed-session challenge list status=%d", w.Code)
	}
	if _, err := pool.Exec(ctx, "UPDATE sessions SET state='OPEN' WHERE id=$1", sessionID); err != nil {
		t.Fatal(err)
	}
	expect(request("POST", path(repeat), `{}`, cookie), 201)
	deleteRace := challenge("Delete race", "NONE", "REPEATABLE", 4, true, sessionID)
	start = make(chan struct{})
	completed = make(chan *httptest.ResponseRecorder, 1)
	type deletion struct {
		retained bool
		err      error
	}
	deleted := make(chan deletion, 1)
	go func() {
		<-start
		completed <- request("POST", path(deleteRace), `{}`, cookie)
	}()
	go func() {
		<-start
		resource, deleteErr := repo.DeleteChallenge(ctx, tenantID, sessionID, deleteRace)
		deleted <- deletion{retained: resource != nil && !resource.IsActive, err: deleteErr}
	}()
	close(start)
	completion := <-completed
	deletionResult := <-deleted
	if deletionResult.err != nil {
		t.Fatalf("concurrent challenge delete leaked error: %v", deletionResult.err)
	}
	if completion.Code != 201 && completion.Code != 404 {
		t.Fatalf("completion/delete race status=%d body=%s", completion.Code, completion.Body)
	}
	if deletionResult.retained != (completion.Code == 201) {
		t.Fatalf("completion/delete race retained=%t completion status=%d", deletionResult.retained, completion.Code)
	}
	if completion.Code == 201 {
		var count, rewards int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM challenge_completions WHERE challenge_id = $1`, deleteRace).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM currency_ledger_entries l JOIN challenge_completions c ON c.id = l.challenge_completion_id WHERE c.challenge_id = $1`, deleteRace).Scan(&rewards); err != nil {
			t.Fatal(err)
		}
		if count != 1 || rewards != 1 {
			t.Fatalf("completion/delete race history: completions=%d rewards=%d", count, rewards)
		}
		expect(request("POST", path(deleteRace), `{}`, cookie), 422)
	}
}
