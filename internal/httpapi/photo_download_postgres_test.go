package httpapi_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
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
	"github.com/mataicurzon/cafe-contigo/internal/assetstorage"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/service"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

func TestPhotoDownloadsWithPostgres(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set TEST_DATABASE_URL to a migrated Postgres database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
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
	insert := func(query string, args ...any) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, query, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	suffix := strings.ToLower(rand.Text())
	tenant := insert(`INSERT INTO tenants (slug, name, admin_passcode_hash) VALUES ($1, 'Downloads', 'hash') RETURNING id::text`, "downloads-"+suffix)
	otherTenant := insert(`INSERT INTO tenants (slug, name, admin_passcode_hash) VALUES ($1, 'Other downloads', 'hash') RETURNING id::text`, "other-downloads-"+suffix)
	t.Cleanup(func() {
		cleanCtx, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		ids := []string{tenant, otherTenant}
		_, _ = pool.Exec(cleanCtx, `UPDATE challenge_completions SET photo_asset_id = NULL WHERE tenant_id = ANY($1::uuid[])`, ids)
		_, _ = pool.Exec(cleanCtx, `DELETE FROM assets WHERE tenant_id = ANY($1::uuid[])`, ids)
		if _, err := pool.Exec(cleanCtx, `DELETE FROM tenants WHERE id = ANY($1::uuid[])`, ids); err != nil {
			t.Errorf("cleanup tenants: %v", err)
		}
	})
	slug := "photo-download-" + suffix
	sessionID := insert(`INSERT INTO sessions (tenant_id, public_slug, name, state) VALUES ($1, $2, 'Downloads', 'OPEN') RETURNING id::text`, tenant, slug)
	sameTenantSession := insert(`INSERT INTO sessions (tenant_id, public_slug, name, state) VALUES ($1, $2, 'Same tenant, other session', 'OPEN') RETURNING id::text`, tenant, slug+"-sibling")
	otherSession := insert(`INSERT INTO sessions (tenant_id, public_slug, name, state) VALUES ($1, $2, 'Other downloads', 'OPEN') RETURNING id::text`, otherTenant, slug+"-other")
	challengeID := insert(`INSERT INTO challenges (tenant_id, session_id, title, reward_amount, evidence_type, repeat_policy) VALUES ($1, $2, 'Find a cup', 0, 'PHOTO', 'REPEATABLE') RETURNING id::text`, tenant, sessionID)
	siblingChallenge := insert(`INSERT INTO challenges (tenant_id, session_id, title, reward_amount, evidence_type, repeat_policy) VALUES ($1, $2, 'Sibling cup', 0, 'PHOTO', 'REPEATABLE') RETURNING id::text`, tenant, sameTenantSession)
	otherChallenge := insert(`INSERT INTO challenges (tenant_id, session_id, title, reward_amount, evidence_type, repeat_policy) VALUES ($1, $2, 'Other cup', 0, 'PHOTO', 'REPEATABLE') RETURNING id::text`, otherTenant, otherSession)
	siblingParticipant := insert(`INSERT INTO participants (tenant_id, session_id, display_name, normalized_display_name) VALUES ($1, $2, 'Sibling', 'sibling') RETURNING id::text`, tenant, sameTenantSession)
	otherParticipant := insert(`INSERT INTO participants (tenant_id, session_id, display_name, normalized_display_name) VALUES ($1, $2, 'Other', 'other') RETURNING id::text`, otherTenant, otherSession)
	participants := service.NewParticipantService(repo)
	sessions := service.NewSessionService(repo)
	assets := service.NewAssetService(repo, storage, 40_000_000)
	feed := service.NewPhotoFeedService(repo)
	router := httpapi.NewRouter(httpapi.RouterDeps{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), AdminAuth: photoTestAdminAuth{tenant},
		PublicSessions: sessions, ParticipantJoin: participants, ParticipantAuth: participants,
		Assets: assets, Photos: feed, PhotoDownloads: service.NewPhotoDownloadService(feed, assets),
	})
	join := httptest.NewRequest(http.MethodPost, "/api/public/sessions/"+slug+"/participants", bytes.NewBufferString(`{"displayName":"Alex"}`)).WithContext(ctx)
	join.Header.Set("Content-Type", "application/json")
	joined := httptest.NewRecorder()
	router.ServeHTTP(joined, join)
	if joined.Code != 201 {
		t.Fatalf("join: %d %s", joined.Code, joined.Body)
	}
	guestCookie := joined.Result().Cookies()[0]
	adminCookie := &http.Cookie{Name: admin.CookieName, Value: "test-admin"}
	var participantID string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM participants WHERE tenant_id = $1 AND session_id = $2`, tenant, sessionID).Scan(&participantID); err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/json")
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	guestPath := "/api/sessions/" + sessionID + "/photos/downloads"
	adminPath := "/api/admin/sessions/" + sessionID + "/photos/downloads"
	readZIP := func(w *httptest.ResponseRecorder) []*zip.File {
		t.Helper()
		if w.Code != 200 || w.Header().Get("Content-Type") != "application/zip" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment;") || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("zip response: %d %v %s", w.Code, w.Header(), w.Body)
		}
		archive, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
		if err != nil {
			t.Fatal(err)
		}
		return archive.File
	}
	if files := readZIP(request(http.MethodPost, guestPath, `{"all":true}`, guestCookie)); len(files) != 0 {
		t.Fatalf("empty set: %d files", len(files))
	}
	create := func(ownerTenant, ownerSession, challenge, owner, filename string, purpose domain.AssetPurpose, link, save bool, data []byte) string {
		t.Helper()
		id, err := assetstorage.NewAssetID()
		if err != nil {
			t.Fatal(err)
		}
		keys, err := assetstorage.KeysForAsset(ownerTenant, ownerSession, id)
		if err != nil {
			t.Fatal(err)
		}
		originalHash := sha256.Sum256(data)
		preview := []byte("preview")
		previewHash := sha256.Sum256(preview)
		if save {
			if _, err := storage.Put(ctx, keys.Original, bytes.NewReader(data), int64(len(data))); err != nil {
				t.Fatal(err)
			}
			if _, err := storage.Put(ctx, keys.Preview, bytes.NewReader(preview), int64(len(preview))); err != nil {
				t.Fatal(err)
			}
		}
		var participant *string
		if owner != "" {
			participant = &owner
		}
		if _, err := repo.CreateAsset(ctx, ownerTenant, ownerSession, store.CreateAssetInput{
			ID: id, ParticipantID: participant, Purpose: purpose,
			OriginalStorageKey: keys.Original, PreviewStorageKey: keys.Preview,
			OriginalFilename: filename, ContentType: "image/png", ByteSize: int64(len(data)), ContentSHA256: originalHash[:],
			PreviewContentType: "image/png", PreviewByteSize: int64(len(preview)), PreviewSHA256: previewHash[:],
		}); err != nil {
			t.Fatal(err)
		}
		if link {
			completion := insert(`INSERT INTO challenge_completions (tenant_id, session_id, challenge_id, participant_id) VALUES ($1, $2, $3, $4) RETURNING id::text`, ownerTenant, ownerSession, challenge, owner)
			if err := repo.LinkChallengePhoto(ctx, ownerTenant, ownerSession, completion, id); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	first := create(tenant, sessionID, challengeID, participantID, "../same.png", domain.AssetPurposeChallengeEvidence, true, true, []byte("first original"))
	second := create(tenant, sessionID, challengeID, participantID, "../same.png", domain.AssetPurposeChallengeEvidence, true, true, []byte("second original"))
	hidden := create(tenant, sessionID, challengeID, participantID, "hidden.png", domain.AssetPurposeChallengeEvidence, true, true, []byte("hidden original"))
	menu := create(tenant, sessionID, "", "", "menu.png", domain.AssetPurposeMenuPhoto, false, true, []byte("menu original"))
	sibling := create(tenant, sameTenantSession, siblingChallenge, siblingParticipant, "sibling.png", domain.AssetPurposeChallengeEvidence, true, true, []byte("sibling original"))
	other := create(otherTenant, otherSession, otherChallenge, otherParticipant, "other.png", domain.AssetPurposeChallengeEvidence, true, true, []byte("other original"))
	if _, err := repo.SetChallengePhotoHidden(ctx, tenant, sessionID, hidden, true); err != nil {
		t.Fatal(err)
	}
	selected, _ := json.Marshal(map[string]any{"assetIDs": []string{first, second, first}})
	files := readZIP(request(http.MethodPost, guestPath, string(selected), guestCookie))
	if len(files) != 2 || files[0].Name == files[1].Name || strings.Contains(files[0].Name, "/") || strings.Contains(files[0].Name, "..") {
		t.Fatalf("dedupe/names: %+v", files)
	}
	for i, want := range []string{"first original", "second original"} {
		reader, err := files[i].Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(reader)
		_ = reader.Close()
		if err != nil || string(content) != want {
			t.Fatalf("selected entry: %q %v", content, err)
		}
	}
	for _, id := range []string{hidden, menu, sibling, other} {
		body, _ := json.Marshal(map[string]any{"assetIDs": []string{id}})
		if w := request(http.MethodPost, guestPath, string(body), guestCookie); w.Code != 404 || w.Header().Get("Content-Type") == "application/zip" {
			t.Fatalf("guest unauthorized asset %s: %d %s", id, w.Code, w.Body)
		}
	}
	for _, id := range []string{menu, sibling, other} {
		body, _ := json.Marshal(map[string]any{"assetIDs": []string{id}})
		if w := request(http.MethodPost, adminPath, string(body), adminCookie); w.Code != 404 {
			t.Fatalf("admin unauthorized asset %s: %d %s", id, w.Code, w.Body)
		}
	}
	if files := readZIP(request(http.MethodPost, guestPath, `{"all":true}`, guestCookie)); len(files) != 2 {
		t.Fatalf("guest all includes hidden: %d", len(files))
	}
	if files := readZIP(request(http.MethodPost, adminPath, `{"all":true}`, adminCookie)); len(files) != 3 {
		t.Fatalf("admin all excludes hidden: %d", len(files))
	}
	single := request(http.MethodGet, "/api/sessions/"+sessionID+"/assets/"+first+"/content?download=1", "", guestCookie)
	if single.Code != 200 || single.Body.String() != "first original" || !strings.HasPrefix(single.Header().Get("Content-Disposition"), "attachment;") {
		t.Fatalf("single original: %d %v %s", single.Code, single.Header(), single.Body)
	}
	if _, err := pool.Exec(ctx, `UPDATE sessions SET state = 'CLOSED' WHERE id = $1`, sessionID); err != nil {
		t.Fatal(err)
	}
	for _, pathAndCookie := range []struct {
		path   string
		cookie *http.Cookie
		count  int
	}{{guestPath, guestCookie, 2}, {adminPath, adminCookie, 3}} {
		if files := readZIP(request(http.MethodPost, pathAndCookie.path, `{"all":true}`, pathAndCookie.cookie)); len(files) != pathAndCookie.count {
			t.Fatalf("closed session: %d photos", len(files))
		}
	}
	for i := 0; i < 120; i++ {
		create(tenant, sessionID, challengeID, participantID, "bulk.png", domain.AssetPurposeChallengeEvidence, true, true, []byte(strings.Repeat("x", 1024)))
	}
	if files := readZIP(request(http.MethodPost, guestPath, `{"all":true}`, guestCookie)); len(files) != 122 {
		t.Fatalf("large paginated export: %d photos", len(files))
	}
	missing := create(tenant, sessionID, challengeID, participantID, "missing.png", domain.AssetPurposeChallengeEvidence, true, false, []byte("missing"))
	body, _ := json.Marshal(map[string]any{"assetIDs": []string{first, missing}})
	if w := request(http.MethodPost, guestPath, string(body), guestCookie); w.Code != 500 || w.Header().Get("Content-Type") == "application/zip" {
		t.Fatalf("missing object preflight: %d %v %s", w.Code, w.Header(), w.Body)
	}
}
