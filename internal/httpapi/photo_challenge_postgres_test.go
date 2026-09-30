package httpapi_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mataicurzon/cafe-contigo/internal/assetstorage"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/service"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

type photoTestAdminAuth struct{ tenantID string }

func (a photoTestAdminAuth) Login(context.Context, service.AdminLoginInput) (service.AdminLoginResult, error) {
	return service.AdminLoginResult{}, nil
}
func (a photoTestAdminAuth) Authenticate(_ context.Context, token string) (domain.Tenant, error) {
	if token != "test-admin" {
		return domain.Tenant{}, service.ErrUnauthenticated
	}
	return domain.Tenant{ID: a.tenantID}, nil
}
func (a photoTestAdminAuth) Logout(context.Context, string) error { return nil }

func testJPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, color.RGBA{R: 190, G: 70, B: 40, A: 255})
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, nil); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func photoMultipart(t *testing.T, photo []byte, response string) ([]byte, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	field, err := writer.CreateFormField("response")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := field.Write([]byte(response)); err != nil {
		t.Fatal(err)
	}
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", `form-data; name="photo"; filename="cat.jpg"`)
	header.Set("Content-Type", "image/jpeg")
	part, err := writer.CreatePart(header)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(photo); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return body.Bytes(), writer.FormDataContentType()
}

func TestPhotoChallengeCompletionWithPostgres(t *testing.T) {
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
	storage, err := assetstorage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = storage.Close() })
	suffix := strings.ToLower(rand.Text())
	slug := "photo-completion-" + suffix
	var tenantID, sessionID, foreignSessionID string
	if err := pool.QueryRow(ctx, `INSERT INTO tenants (slug, name, admin_passcode_hash) VALUES ($1, 'Photo test', 'hash') RETURNING id::text`, slug).Scan(&tenantID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanCancel()
		_, _ = pool.Exec(cleanCtx, `UPDATE challenge_completions SET photo_asset_id = NULL, idempotency_key = NULL, request_digest = NULL, result_balance = NULL WHERE tenant_id = $1`, tenantID)
		_, _ = pool.Exec(cleanCtx, `DELETE FROM assets WHERE tenant_id = $1`, tenantID)
		if _, err := pool.Exec(cleanCtx, `DELETE FROM tenants WHERE id = $1`, tenantID); err != nil {
			t.Errorf("cleanup tenant: %v", err)
		}
	})
	for _, item := range []struct {
		slug string
		id   *string
	}{{slug, &sessionID}, {slug + "-other", &foreignSessionID}} {
		if err := pool.QueryRow(ctx, `INSERT INTO sessions (tenant_id, public_slug, name, state) VALUES ($1, $2, 'Photos', 'OPEN') RETURNING id::text`, tenantID, item.slug).Scan(item.id); err != nil {
			t.Fatal(err)
		}
	}
	participants := service.NewParticipantService(repo)
	sessions := service.NewSessionService(repo)
	assets := service.NewAssetService(repo, storage, 1_000_000)
	challenges := service.NewChallengeService(repo, service.PhotoChallengeSupport{Repository: repo, Assets: assets, Storage: storage, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	router := httpapi.NewRouter(httpapi.RouterDeps{
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		PublicSessions: sessions, ParticipantJoin: participants, ParticipantAuth: participants, ParticipantContext: participants,
		Challenges: challenges, Assets: assets, AdminAuth: photoTestAdminAuth{tenantID}, MaxUploadBytes: 1_000_000,
		PhotoModeration: service.NewPhotoModerationService(repo, storage, nil),
	})
	request := func(method, path, contentType, key string, body []byte, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewReader(body)).WithContext(ctx)
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	join := func(name string) *http.Cookie {
		t.Helper()
		w := request("POST", "/api/public/sessions/"+slug+"/participants", "application/json", "", []byte(fmt.Sprintf(`{"displayName":%q}`, name)), nil)
		if w.Code != 201 {
			t.Fatalf("join status=%d body=%s", w.Code, w.Body)
		}
		return w.Result().Cookies()[0]
	}
	owner, other := join("Alex"), join("Bea")
	if w := request("GET", "/api/sessions/"+sessionID+"/me", "", "", nil, owner); w.Code != 200 || !strings.Contains(w.Body.String(), `"maxUploadBytes":1000000`) {
		t.Fatalf("participant upload limit: %d %s", w.Code, w.Body)
	}
	challenge := func(evidence, repeat string, reward int, session string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO challenges (tenant_id, session_id, title, reward_amount, evidence_type, repeat_policy) VALUES ($1, $2, 'Photos', $3, $4, $5) RETURNING id::text`, tenantID, session, reward, evidence, repeat).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	path := func(id string) string { return "/api/sessions/" + sessionID + "/challenges/" + id + "/completions" }
	jpegBytes := testJPEG(t)
	body, contentType := photoMultipart(t, jpegBytes, `{}`)
	photoChallenge := challenge("PHOTO", "ONCE_PER_PARTICIPANT", 5, sessionID)
	postPhoto := func(id, key string, body []byte, contentType string) *httptest.ResponseRecorder {
		return request("POST", path(id), contentType, key, body, owner)
	}
	w := postPhoto(photoChallenge, "photo-once", body, contentType)
	if w.Code != 201 {
		t.Fatalf("photo completion status=%d body=%s", w.Code, w.Body)
	}
	var first service.ChallengeCompletionResult
	if err := json.Unmarshal(w.Body.Bytes(), &first); err != nil {
		t.Fatal(err)
	}
	if first.Completion.PhotoAssetID == nil || first.LedgerEntry == nil || first.LedgerEntry.Amount != 5 || first.Balance != 5 {
		t.Fatalf("first completion: %+v", first)
	}
	if w := postPhoto(photoChallenge, "", body, contentType); w.Code != 400 {
		t.Fatalf("missing idempotency key: %d %s", w.Code, w.Body)
	}
	if w := postPhoto(photoChallenge, "invalid key", body, contentType); w.Code != 400 {
		t.Fatalf("invalid idempotency key: %d %s", w.Code, w.Body)
	}
	if w := postPhoto(photoChallenge, "bad-json", []byte(`{}`), "application/json"); w.Code != 422 {
		t.Fatalf("JSON photo challenge: %d %s", w.Code, w.Body)
	}
	largeBody, largeType := photoMultipart(t, bytes.Repeat([]byte("x"), 1_000_001), `{}`)
	if w := postPhoto(photoChallenge, "large-photo", largeBody, largeType); w.Code != 413 {
		t.Fatalf("oversized photo: %d %s", w.Code, w.Body)
	}
	var malformed bytes.Buffer
	malformedWriter := multipart.NewWriter(&malformed)
	if err := malformedWriter.WriteField("response", `{}`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		part, err := malformedWriter.CreateFormFile("photo", "cat.jpg")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(jpegBytes); err != nil {
			t.Fatal(err)
		}
	}
	if err := malformedWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if w := postPhoto(photoChallenge, "duplicate-photo", malformed.Bytes(), malformedWriter.FormDataContentType()); w.Code != 400 {
		t.Fatalf("duplicate photo field: %d %s", w.Code, w.Body)
	}
	makeParts := func(parts ...struct{ name, value string }) ([]byte, string) {
		t.Helper()
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		for _, part := range parts {
			if part.name == "photo" {
				file, err := writer.CreateFormFile("photo", "cat.jpg")
				if err != nil {
					t.Fatal(err)
				}
				if _, err := file.Write(jpegBytes); err != nil {
					t.Fatal(err)
				}
			} else if err := writer.WriteField(part.name, part.value); err != nil {
				t.Fatal(err)
			}
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		return body.Bytes(), writer.FormDataContentType()
	}
	for _, tc := range []struct {
		name  string
		parts []struct{ name, value string }
	}{
		{"missing response", []struct{ name, value string }{{"photo", ""}}},
		{"missing photo", []struct{ name, value string }{{"response", `{}`}}},
		{"duplicate response", []struct{ name, value string }{{"response", `{}`}, {"response", `{}`}, {"photo", ""}}},
		{"unknown field", []struct{ name, value string }{{"response", `{}`}, {"extra", "x"}, {"photo", ""}}},
		{"bad response JSON", []struct{ name, value string }{{"response", `[]`}, {"photo", ""}}},
	} {
		parts, typ := makeParts(tc.parts...)
		if w := postPhoto(photoChallenge, "invalid-"+tc.name, parts, typ); w.Code != 400 {
			t.Fatalf("%s: %d %s", tc.name, w.Code, w.Body)
		}
	}
	// Unknown-length requests still hit the file limit while streaming.
	chunkedBody, chunkedType := photoMultipart(t, bytes.Repeat([]byte("x"), 3_000_000), `{}`)
	chunked := httptest.NewRequest("POST", path(photoChallenge), io.NopCloser(bytes.NewReader(chunkedBody))).WithContext(ctx)
	chunked.ContentLength = -1
	chunked.Header.Set("Content-Type", chunkedType)
	chunked.Header.Set("Idempotency-Key", "chunked-large")
	chunked.AddCookie(owner)
	chunkedResult := httptest.NewRecorder()
	router.ServeHTTP(chunkedResult, chunked)
	if chunkedResult.Code != 413 {
		t.Fatalf("chunked oversized request: %d %s", chunkedResult.Code, chunkedResult.Body)
	}
	spoofed := bytes.Replace(body, []byte("Content-Type: image/jpeg"), []byte("Content-Type: image/png"), 1)
	if w := postPhoto(photoChallenge, "spoofed-type", spoofed, contentType); w.Code != 415 {
		t.Fatalf("spoofed MIME type: %d %s", w.Code, w.Body)
	}
	assetID := *first.Completion.PhotoAssetID
	var completionCount, assetCount, rewardCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM challenge_completions WHERE challenge_id=$1 AND photo_asset_id=$2`, photoChallenge, assetID).Scan(&completionCount); err != nil || completionCount != 1 {
		t.Fatalf("completion count=%d %v", completionCount, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM assets WHERE id=$1 AND purpose='CHALLENGE_EVIDENCE'`, assetID).Scan(&assetCount); err != nil || assetCount != 1 {
		t.Fatalf("asset count=%d %v", assetCount, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM currency_ledger_entries WHERE challenge_completion_id=$1`, first.Completion.ID).Scan(&rewardCount); err != nil || rewardCount != 1 {
		t.Fatalf("reward count=%d %v", rewardCount, err)
	}
	for _, tc := range []struct {
		path   string
		cookie *http.Cookie
		want   string
	}{
		{"/api/sessions/" + sessionID + "/assets/" + assetID + "/preview", owner, "image/jpeg"},
		{"/api/sessions/" + sessionID + "/assets/" + assetID + "/preview", other, "image/jpeg"},
		{"/api/admin/sessions/" + sessionID + "/assets/" + assetID + "/content", &http.Cookie{Name: admin.CookieName, Value: "test-admin"}, "image/jpeg"},
	} {
		read := request("GET", tc.path, "", "", nil, tc.cookie)
		if read.Code != 200 || read.Header().Get("Content-Type") != tc.want || read.Body.Len() == 0 {
			t.Fatalf("read %s: %d %v", tc.path, read.Code, read.Body)
		}
	}
	history := request("GET", "/api/sessions/"+sessionID+"/challenges/completions/mine", "", "", nil, owner)
	if history.Code != 200 || !strings.Contains(history.Body.String(), assetID) {
		t.Fatalf("history: %d %s", history.Code, history.Body)
	}
	// A later reward changes the current balance, but the replay body stays the same.
	jsonChallenge := challenge("NONE", "REPEATABLE", 3, sessionID)
	if w := request("POST", path(jsonChallenge), "application/json", "", []byte(`{}`), owner); w.Code != 201 {
		t.Fatalf("json reward: %d %s", w.Code, w.Body)
	}
	if w := postPhoto(jsonChallenge, "wrong-evidence", body, contentType); w.Code != 422 {
		t.Fatalf("photo on JSON challenge: %d %s", w.Code, w.Body)
	}
	if w := postPhoto(photoChallenge, "photo-once", body, contentType); w.Code != 201 || !reflect.DeepEqual(w.Body.Bytes(), mustJSON(t, first)) {
		t.Fatalf("retry: %d %s", w.Code, w.Body)
	}
	if _, err := pool.Exec(ctx, `UPDATE challenges SET is_active=false WHERE id=$1`, photoChallenge); err != nil {
		t.Fatal(err)
	}
	if w := postPhoto(photoChallenge, "photo-once", body, contentType); w.Code != 201 || !reflect.DeepEqual(w.Body.Bytes(), mustJSON(t, first)) {
		t.Fatalf("replay after deactivation: %d %s", w.Code, w.Body)
	}
	changed, changedType := photoMultipart(t, jpegBytes, `{"note":"different"}`)
	if w := postPhoto(photoChallenge, "photo-once", changed, changedType); w.Code != 409 {
		t.Fatalf("key reuse: %d %s", w.Code, w.Body)
	}
	if w := postPhoto(photoChallenge, "new-key", body, contentType); w.Code != 422 {
		t.Fatalf("one-shot duplicate: %d %s", w.Code, w.Body)
	}
	textPhoto := challenge("TEXT_AND_PHOTO", "REPEATABLE", 0, sessionID)
	if w := postPhoto(textPhoto, "text-empty", body, contentType); w.Code != 400 {
		t.Fatalf("missing text: %d %s", w.Code, w.Body)
	}
	textBody, textType := photoMultipart(t, jpegBytes, `{"text":"  hello  "}`)
	if w := postPhoto(textPhoto, "text-valid", textBody, textType); w.Code != 201 || !strings.Contains(w.Body.String(), `"ledgerEntry":null`) {
		t.Fatalf("text/photo zero reward: %d %s", w.Code, w.Body)
	}
	foreign := challenge("PHOTO", "REPEATABLE", 2, foreignSessionID)
	if w := postPhoto(foreign, "foreign", body, contentType); w.Code != 404 {
		t.Fatalf("foreign challenge: %d %s", w.Code, w.Body)
	}
	// Same-key concurrent retries serialize under the session/participant locks.
	repeat := challenge("PHOTO", "REPEATABLE", 2, sessionID)
	const contenders = 4
	results := make(chan service.ChallengeCompletionResult, contenders)
	var workers sync.WaitGroup
	for range contenders {
		workers.Add(1)
		go func() {
			defer workers.Done()
			w := postPhoto(repeat, "race-key", body, contentType)
			if w.Code != 201 {
				t.Errorf("race status=%d body=%s", w.Code, w.Body)
				return
			}
			var result service.ChallengeCompletionResult
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Error(err)
				return
			}
			results <- result
		}()
	}
	workers.Wait()
	close(results)
	firstRace := ""
	for result := range results {
		if firstRace == "" {
			firstRace = result.Completion.ID
		}
		if result.Completion.ID != firstRace {
			t.Fatalf("race produced multiple completions: %s vs %s", result.Completion.ID, firstRace)
		}
	}
	if firstRace == "" {
		t.Fatal("no race completion succeeded")
	}
	if _, err := pool.Exec(ctx, `UPDATE participants SET is_active=false WHERE tenant_id=$1 AND session_id=$2 AND normalized_display_name='alex'`, tenantID, sessionID); err != nil {
		t.Fatal(err)
	}
	if w := postPhoto(repeat, "inactive-new", body, contentType); w.Code != 401 {
		t.Fatalf("inactive participant new completion: %d %s", w.Code, w.Body)
	}
	if _, err := pool.Exec(ctx, `UPDATE participants SET is_active=true WHERE tenant_id=$1 AND session_id=$2 AND normalized_display_name='alex'`, tenantID, sessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE sessions SET state='CLOSED' WHERE id=$1`, sessionID); err != nil {
		t.Fatal(err)
	}
	if w := postPhoto(photoChallenge, "photo-once", body, contentType); w.Code != 201 || !reflect.DeepEqual(w.Body.Bytes(), mustJSON(t, first)) {
		t.Fatalf("replay after close: %d %s", w.Code, w.Body)
	}
	if w := postPhoto(repeat, "new-after-close", body, contentType); w.Code != 409 {
		t.Fatalf("new after close: %d %s", w.Code, w.Body)
	}
	var totalAssetCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM assets WHERE tenant_id=$1`, tenantID).Scan(&totalAssetCount); err != nil || totalAssetCount != 3 {
		t.Fatalf("asset count after retries=%d %v", totalAssetCount, err)
	}
	moderationPath := "/api/admin/sessions/" + sessionID + "/photos/" + assetID
	adminCookie := &http.Cookie{Name: admin.CookieName, Value: "test-admin"}
	if w := request("PATCH", moderationPath, "application/json", "", []byte(`{"hidden":true}`), adminCookie); w.Code != 200 {
		t.Fatalf("hide rewarded photo after close: %d %s", w.Code, w.Body)
	}
	if w := request("DELETE", moderationPath, "", "", nil, adminCookie); w.Code != 200 {
		t.Fatalf("delete rewarded photo after close: %d %s", w.Code, w.Body)
	}
	if w := request("GET", "/api/sessions/"+sessionID+"/assets/"+assetID+"/content", "", "", nil, owner); w.Code != 404 {
		t.Fatalf("deleted uploader read: %d", w.Code)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM challenge_completions WHERE id=$1 AND photo_asset_id=$2`, first.Completion.ID, assetID).Scan(&completionCount); err != nil || completionCount != 1 {
		t.Fatalf("deleted photo completion retained: %d %v", completionCount, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM currency_ledger_entries WHERE challenge_completion_id=$1 AND amount=5`, first.Completion.ID).Scan(&rewardCount); err != nil || rewardCount != 1 {
		t.Fatalf("deleted photo reward retained: %d %v", rewardCount, err)
	}
	keys, err := assetstorage.KeysForAsset(tenantID, sessionID, assetID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storage.Open(ctx, keys.Original); err != assetstorage.ErrNotFound {
		t.Fatalf("deleted original remains: %v", err)
	}
	if _, err := storage.Open(ctx, keys.Preview); err != assetstorage.ErrNotFound {
		t.Fatalf("deleted preview remains: %v", err)
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return append(data, '\n')
}
