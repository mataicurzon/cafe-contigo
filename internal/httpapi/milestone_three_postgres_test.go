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
	"github.com/mataicurzon/cafe-contigo/internal/app"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

// TestMilestoneThreeWithPostgres follows the same API path as the admin and
// guest pages, from tenant bootstrap through the earned admin balance.
func TestMilestoneThreeWithPostgres(t *testing.T) {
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
	tenantSlug := "milestone-three-" + suffix
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, err := pool.Exec(cleanupCtx, "DELETE FROM tenants WHERE slug = $1", tenantSlug); err != nil {
			t.Errorf("clean up milestone three tenant: %v", err)
		}
	})
	const passcode = "disposable-milestone-three-passcode"
	application := &app.App{Config: app.Config{
		AppEnv: "development", HTTPAddr: "127.0.0.1:0", DatabaseURL: databaseURL,
		AdminTenantSlug: tenantSlug, AdminTenantName: "Milestone Three Cafe", AdminPasscode: passcode,
		AssetBackend: "local", AssetLocalDir: t.TempDir(), MaxUploadBytes: app.DefaultMaxUploadBytes,
	}}
	if err := application.Open(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(application.Close)
	router := httpapi.NewRouter(httpapi.RouterDeps{
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		AdminAuth: application.AdminAuth, Sessions: application.Sessions,
		PublicSessions: application.Sessions, ParticipantJoin: application.Participants,
		ParticipantAuth: application.Participants, ParticipantContext: application.Participants,
		AdminParticipants: application.Participants, Challenges: application.Challenges,
	})
	request := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}
	expect := func(response *httptest.ResponseRecorder, status int) {
		t.Helper()
		if response.Code != status {
			t.Fatalf("status=%d want=%d body=%s", response.Code, status, response.Body)
		}
	}
	decode := func(response *httptest.ResponseRecorder, dest any) {
		t.Helper()
		if err := json.Unmarshal(response.Body.Bytes(), dest); err != nil {
			t.Fatal(err)
		}
	}

	login := request("POST", "/api/admin/login", `{"tenantSlug":"`+tenantSlug+`","passcode":"`+passcode+`"}`, nil)
	expect(login, 200)
	var adminCookie *http.Cookie
	for _, cookie := range login.Result().Cookies() {
		if cookie.Name == admin.CookieName {
			adminCookie = cookie
		}
	}
	if adminCookie == nil {
		t.Fatal("admin login returned no cookie")
	}
	publicSlug := "milestone-three-session-" + suffix
	created := request("POST", "/api/admin/sessions", `{"name":"Sunday Cafe","publicSlug":"`+publicSlug+`"}`, adminCookie)
	expect(created, 201)
	var session domain.Session
	decode(created, &session)
	if session.State != domain.SessionStateDraft {
		t.Fatalf("new session state=%s", session.State)
	}
	challengePath := "/api/admin/sessions/" + session.ID + "/challenges"
	created = request("POST", challengePath, `{"title":"Meet a guest","description":"Say hello","rewardAmount":5,"evidenceType":"TEXT","repeatPolicy":"ONCE_PER_PARTICIPANT"}`, adminCookie)
	expect(created, 201)
	var challenge domain.Challenge
	decode(created, &challenge)
	if !challenge.IsActive || challenge.RewardAmount != 5 {
		t.Fatalf("created challenge=%+v", challenge)
	}
	expect(request("POST", "/api/admin/sessions/"+session.ID+"/open", "", adminCookie), 200)
	join := func(name string) (string, *http.Cookie) {
		t.Helper()
		response := request("POST", "/api/public/sessions/"+publicSlug+"/participants", `{"displayName":"`+name+`"}`, nil)
		expect(response, 201)
		var result struct {
			Participant struct {
				ID string `json:"id"`
			} `json:"participant"`
		}
		decode(response, &result)
		cookies := response.Result().Cookies()
		if len(cookies) != 1 || result.Participant.ID == "" {
			t.Fatalf("join result=%s", response.Body)
		}
		return result.Participant.ID, cookies[0]
	}
	participantID, participantCookie := join("Alex")
	_, _ = join("Blair")
	listPath := "/api/sessions/" + session.ID + "/challenges"
	listed := request("GET", listPath, "", participantCookie)
	expect(listed, 200)
	var guestChallenges []domain.ParticipantChallenge
	decode(listed, &guestChallenges)
	if len(guestChallenges) != 1 || guestChallenges[0].ID != challenge.ID || guestChallenges[0].Completed {
		t.Fatalf("guest challenges=%+v", guestChallenges)
	}
	completionPath := listPath + "/" + challenge.ID + "/completions"
	expect(request("POST", completionPath, `{"response":{"text":"  "}}`, participantCookie), 400)
	earnedResponse := request("POST", completionPath, `{"response":{"text":"  Hi there  "}}`, participantCookie)
	expect(earnedResponse, 201)
	var earned service.ChallengeCompletionResult
	decode(earnedResponse, &earned)
	if earned.LedgerEntry == nil || earned.LedgerEntry.Amount != 5 || earned.Balance != 5 {
		t.Fatalf("earned result=%+v", earned)
	}
	expect(request("POST", completionPath, `{"response":{"text":"Again"}}`, participantCookie), 422)
	listed = request("GET", listPath, "", participantCookie)
	expect(listed, 200)
	decode(listed, &guestChallenges)
	if !guestChallenges[0].Completed {
		t.Fatal("one-shot challenge did not show completed")
	}
	me := request("GET", "/api/sessions/"+session.ID+"/me", "", participantCookie)
	expect(me, 200)
	var contextResult struct {
		Balance int64 `json:"balance"`
	}
	decode(me, &contextResult)
	if contextResult.Balance != 5 {
		t.Fatalf("dashboard balance=%d", contextResult.Balance)
	}
	participantList := request("GET", "/api/admin/sessions/"+session.ID+"/participants", "", adminCookie)
	expect(participantList, 200)
	var summaries []domain.ParticipantSummary
	decode(participantList, &summaries)
	if len(summaries) != 2 {
		t.Fatalf("admin summaries=%+v", summaries)
	}
	for _, summary := range summaries {
		if summary.ID == participantID && (summary.Balance != 5 || summary.ChallengeCompletionCount != 1) ||
			summary.ID != participantID && (summary.Balance != 0 || summary.ChallengeCompletionCount != 0) {
			t.Fatalf("admin summary=%+v", summary)
		}
	}
	var completions, rewards, rewardSum int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM challenge_completions WHERE challenge_id=$1 AND participant_id=$2`, challenge.ID, participantID).Scan(&completions); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*), COALESCE(sum(amount),0) FROM currency_ledger_entries WHERE participant_id=$1`, participantID).Scan(&rewards, &rewardSum); err != nil {
		t.Fatal(err)
	}
	if completions != 1 || rewards != 1 || rewardSum != 5 {
		t.Fatalf("after accepted and rejected submissions: completions=%d rewards=%d sum=%d", completions, rewards, rewardSum)
	}
	expect(request("POST", "/api/admin/sessions/"+session.ID+"/close", "", adminCookie), 200)
	expect(request("POST", completionPath, `{"response":{"text":"After close"}}`, participantCookie), 409)
}
