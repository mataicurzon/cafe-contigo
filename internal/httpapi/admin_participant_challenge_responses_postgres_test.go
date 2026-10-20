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

func TestAdminParticipantChallengeResponsesWithPostgres(t *testing.T) {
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
	slugs := []string{"participant-responses-a-" + suffix, "participant-responses-b-" + suffix}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, err := pool.Exec(cleanupCtx, `UPDATE challenge_completions SET photo_asset_id = NULL
            WHERE tenant_id IN (SELECT id FROM tenants WHERE slug = ANY($1::text[]))`, slugs); err != nil {
			t.Errorf("clear test photo links: %v", err)
		}
		if _, err := pool.Exec(cleanupCtx, `DELETE FROM assets
            WHERE tenant_id IN (SELECT id FROM tenants WHERE slug = ANY($1::text[]))`, slugs); err != nil {
			t.Errorf("clean up test photos: %v", err)
		}
		if _, err := pool.Exec(cleanupCtx, "DELETE FROM tenants WHERE slug = ANY($1::text[])", slugs); err != nil {
			t.Errorf("clean up summary tenants: %v", err)
		}
	})
	hash, err := auth.HashPasscode("responses-test-passcode")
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
		w := request("POST", "/api/admin/login", `{"tenantSlug":"`+slug+`","passcode":"responses-test-passcode"}`, nil)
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
	createPerson := func(tenantID, sessionID, name string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO participants (tenant_id, session_id, display_name, normalized_display_name)
			VALUES ($1, $2, $3, lower($3)) RETURNING id::text`, tenantID, sessionID, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	person := createPerson(tenants[0], sessions[0], "Alex")
	emptyPerson := createPerson(tenants[0], sessions[0], "Blair")
	foreignPerson := createPerson(tenants[1], sessions[1], "Sam")
	var otherSession string
	if err := pool.QueryRow(ctx, `INSERT INTO sessions (tenant_id, public_slug, name, state)
		VALUES ($1, $2, 'Other session', 'OPEN') RETURNING id::text`, tenants[0], slugs[0]+"-other").Scan(&otherSession); err != nil {
		t.Fatal(err)
	}
	path := func(sessionID, participantID string) string {
		return "/api/admin/sessions/" + sessionID + "/participants/" + participantID + "/challenge-responses"
	}
	expect := func(w *httptest.ResponseRecorder, status int) {
		t.Helper()
		if w.Code != status {
			t.Fatalf("status=%d want=%d body=%s", w.Code, status, w.Body)
		}
	}
	responsePath := path(sessions[0], person)
	expect(request("GET", responsePath, "", nil), 401)
	expect(request("GET", responsePath, "", cookieB), 404)
	expect(request("GET", path(sessions[1], foreignPerson), "", cookieA), 404)
	expect(request("GET", path(otherSession, person), "", cookieA), 404)
	expect(request("GET", path(sessions[0], foreignPerson), "", cookieA), 404)
	expect(request("GET", path("bad", person), "", cookieA), 400)
	expect(request("GET", path(sessions[0], "bad"), "", cookieA), 400)
	expect(request("GET", path(sessions[0], "00000000-0000-0000-0000-000000000000"), "", cookieA), 404)
	w := request("GET", responsePath, "", cookieA)
	expect(w, 200)
	if strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("empty history = %s", w.Body)
	}

	challenges := make(map[string]string)
	for i, evidence := range []string{"NONE", "TEXT", "PHOTO", "TEXT_AND_PHOTO", "unused"} {
		kind := evidence
		if kind == "unused" {
			kind = "NONE"
		}
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO challenges
			(tenant_id, session_id, title, reward_amount, evidence_type, repeat_policy, sort_order)
			VALUES ($1, $2, $3, 0, $4, 'REPEATABLE', $5) RETURNING id::text`, tenants[0], sessions[0], evidence, kind, i).Scan(&id); err != nil {
			t.Fatal(err)
		}
		challenges[evidence] = id
	}
	complete := func(kind, participantID, response, assetID, status, at string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO challenge_completions
			(tenant_id, session_id, challenge_id, participant_id, response, photo_asset_id, status, completed_at)
			VALUES ($1, $2, $3, $4, $5, NULLIF($6, '')::uuid, $7, $8) RETURNING id::text`,
			tenants[0], sessions[0], challenges[kind], participantID, response, assetID, status, at).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	at := "2026-09-25T01:00:00Z"
	complete("NONE", person, `{}`, "", "ACCEPTED", at)
	complete("NONE", person, `{}`, "", "ACCEPTED", at)
	complete("NONE", person, `{"text":"revoked response"}`, "", "REVOKED", at)
	complete("NONE", emptyPerson, `{}`, "", "ACCEPTED", at)
	older := complete("TEXT", person, `{"text":"Met Blair"}`, "", "ACCEPTED", at)
	newer := complete("TEXT", person, `{"text":"Met Sam\nHad coffee"}`, "", "ACCEPTED", "2026-09-25T02:00:00Z")
	makePhoto := func(hidden, deleted bool) string {
		t.Helper()
		var id string
		key := rand.Text()
		if err := pool.QueryRow(ctx, `INSERT INTO assets
			(tenant_id, session_id, participant_id, purpose, original_storage_key, preview_storage_key,
			content_type, byte_size, content_sha256, preview_content_type, preview_byte_size, preview_sha256,
			hidden_at, deleted_at)
			VALUES ($1, $2, $3, 'CHALLENGE_EVIDENCE', $4, $5,
			'image/jpeg', 1, decode(repeat('00', 32), 'hex'), 'image/jpeg', 1, decode(repeat('00', 32), 'hex'),
			CASE WHEN $6::boolean THEN now() END, CASE WHEN $7::boolean THEN now() END) RETURNING id::text`,
			tenants[0], sessions[0], person, key+"/original", key+"/preview", hidden, deleted).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	hiddenPhoto, deletedPhoto, visiblePhoto := makePhoto(true, false), makePhoto(false, true), makePhoto(false, false)
	complete("PHOTO", person, `{}`, hiddenPhoto, "ACCEPTED", at)
	complete("PHOTO", person, `{}`, deletedPhoto, "ACCEPTED", "2026-09-25T02:00:00Z")
	complete("TEXT_AND_PHOTO", person, `{"text":"A lovely cafe"}`, visiblePhoto, "ACCEPTED", at)
	// History survives challenge deletion, participant deactivation, and session close.
	if _, err := pool.Exec(ctx, `UPDATE challenges SET is_active = false, deleted_at = now() WHERE id = $1`, challenges["TEXT"]); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE participants SET is_active = false WHERE id = $1`, person); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE sessions SET state = 'CLOSED' WHERE id = $1`, sessions[0]); err != nil {
		t.Fatal(err)
	}
	w = request("GET", responsePath, "", cookieA)
	expect(w, 200)
	if w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("private history cache policy = %q", w.Header().Get("Cache-Control"))
	}
	var result []domain.ParticipantChallengeResponses
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result) != 4 || result[0].ChallengeID != challenges["NONE"] || result[0].CompletionCount != 2 || len(result[0].Responses) != 0 {
		t.Fatalf("challenge counts = %s", w.Body)
	}
	var raw []map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if _, exists := raw[0]["responses"]; exists {
		t.Fatal("no-evidence challenge returned response records")
	}
	text := result[1]
	if text.ChallengeID != challenges["TEXT"] || text.CompletionCount != 2 || len(text.Responses) != 2 ||
		text.Responses[0].ID != newer || text.Responses[1].ID != older || text.Responses[0].CompletedAt.IsZero() {
		t.Fatalf("text response ordering = %+v", text)
	}
	var response struct{ Text string }
	if err := json.Unmarshal(text.Responses[0].Response, &response); err != nil || response.Text != "Met Sam\nHad coffee" {
		t.Fatalf("stored response = %s, %v", text.Responses[0].Response, err)
	}
	photo := result[2]
	if photo.CompletionCount != 2 || len(photo.Responses) != 2 || !photo.Responses[0].PhotoUnavailable ||
		photo.Responses[0].PhotoAssetID != nil || photo.Responses[1].PhotoAssetID == nil ||
		*photo.Responses[1].PhotoAssetID != hiddenPhoto || !photo.Responses[1].PhotoHidden {
		t.Fatalf("photo responses = %+v", photo)
	}
	both := result[3]
	if both.CompletionCount != 1 || len(both.Responses) != 1 || both.Responses[0].PhotoAssetID == nil ||
		*both.Responses[0].PhotoAssetID != visiblePhoto || !strings.Contains(string(both.Responses[0].Response), "A lovely cafe") {
		t.Fatalf("text and photo response = %+v", both)
	}
	// Later configuration edits must not hide already submitted evidence.
	if _, err := pool.Exec(ctx, `UPDATE challenges SET evidence_type = 'NONE' WHERE id = $1`, challenges["TEXT"]); err != nil {
		t.Fatal(err)
	}
	w = request("GET", responsePath, "", cookieA)
	expect(w, 200)
	if !strings.Contains(w.Body.String(), "Met Blair") || strings.Contains(w.Body.String(), "revoked response") {
		t.Fatalf("history after evidence type edit = %s", w.Body)
	}
	w = request("GET", path(sessions[1], foreignPerson), "", cookieB)
	expect(w, 200)
	if strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("foreign participant history = %s", w.Body)
	}
}
