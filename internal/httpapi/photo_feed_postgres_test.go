package httpapi_test

import (
	"bytes"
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
	"github.com/mataicurzon/cafe-contigo/internal/assetstorage"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/service"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

func TestPhotoFeedWithPostgres(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to a migrated Postgres database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	repo := &store.Store{Queries: database.New(pool), Beginner: pool}
	suffix := strings.ToLower(rand.Text())
	insert := func(query string, args ...any) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, query, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	tenant := insert(`INSERT INTO tenants (slug, name, admin_passcode_hash) VALUES ($1, 'Feed', 'hash') RETURNING id::text`, "feed-"+suffix)
	otherTenant := insert(`INSERT INTO tenants (slug, name, admin_passcode_hash) VALUES ($1, 'Other feed', 'hash') RETURNING id::text`, "other-feed-"+suffix)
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
	slug := "photo-feed-" + suffix
	session := insert(`INSERT INTO sessions (tenant_id, public_slug, name, state) VALUES ($1, $2, 'Feed', 'OPEN') RETURNING id::text`, tenant, slug)
	otherSession := insert(`INSERT INTO sessions (tenant_id, public_slug, name, state) VALUES ($1, $2, 'Other feed', 'OPEN') RETURNING id::text`, otherTenant, slug+"-other")
	challenge := insert(`INSERT INTO challenges (tenant_id, session_id, title, reward_amount, evidence_type, repeat_policy) VALUES ($1, $2, 'Photo hunt', 0, 'PHOTO', 'REPEATABLE') RETURNING id::text`, tenant, session)
	participants := service.NewParticipantService(repo)
	sessions := service.NewSessionService(repo)
	router := httpapi.NewRouter(httpapi.RouterDeps{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), AdminAuth: photoTestAdminAuth{tenant},
		PublicSessions: sessions, ParticipantJoin: participants, ParticipantAuth: participants,
		Photos: service.NewPhotoFeedService(repo),
	})
	request := func(path string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil).WithContext(ctx)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	joinRequest := httptest.NewRequest("POST", "/api/public/sessions/"+slug+"/participants", bytes.NewBufferString(`{"displayName":"Alex"}`)).WithContext(ctx)
	joinRequest.Header.Set("Content-Type", "application/json")
	joined := httptest.NewRecorder()
	router.ServeHTTP(joined, joinRequest)
	if joined.Code != 201 {
		t.Fatalf("join: %d %s", joined.Code, joined.Body)
	}
	guestCookie := joined.Result().Cookies()[0]
	adminCookie := &http.Cookie{Name: admin.CookieName, Value: "test-admin"}
	guestPath := "/api/sessions/" + session + "/photos"
	adminPath := "/api/admin/sessions/" + session + "/photos"
	readPage := func(path string, cookie *http.Cookie) service.PhotoFeedPage {
		t.Helper()
		w := request(path, cookie)
		if w.Code != 200 {
			t.Fatalf("feed %s: %d %s", path, w.Code, w.Body)
		}
		var page service.PhotoFeedPage
		if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		return page
	}
	if w := request(guestPath, nil); w.Code != 401 {
		t.Fatalf("missing guest auth: %d", w.Code)
	}
	if empty := readPage(guestPath, guestCookie); empty.Items == nil || len(empty.Items) != 0 || empty.NextCursor != nil {
		t.Fatalf("empty guest feed: %+v", empty)
	}
	if empty := readPage(adminPath, adminCookie); empty.Items == nil || len(empty.Items) != 0 {
		t.Fatalf("empty admin feed: %+v", empty)
	}
	var participantID string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM participants WHERE tenant_id = $1 AND session_id = $2`, tenant, session).Scan(&participantID); err != nil {
		t.Fatal(err)
	}
	create := func(at time.Time, purpose domain.AssetPurpose, link bool) string {
		t.Helper()
		id, err := assetstorage.NewAssetID()
		if err != nil {
			t.Fatal(err)
		}
		keys, err := assetstorage.KeysForAsset(tenant, session, id)
		if err != nil {
			t.Fatal(err)
		}
		var owner *string
		if purpose == domain.AssetPurposeChallengeEvidence {
			owner = &participantID
		}
		_, err = repo.CreateAsset(ctx, tenant, session, store.CreateAssetInput{
			ID: id, ParticipantID: owner, Purpose: purpose, OriginalStorageKey: keys.Original, PreviewStorageKey: keys.Preview,
			OriginalFilename: "photo.jpg", ContentType: "image/jpeg", ByteSize: 3, ContentSHA256: make([]byte, 32),
			PreviewContentType: "image/jpeg", PreviewByteSize: 3, PreviewSHA256: make([]byte, 32),
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `UPDATE assets SET created_at = $1 WHERE id = $2`, at, id); err != nil {
			t.Fatal(err)
		}
		if link {
			completion := insert(`INSERT INTO challenge_completions (tenant_id, session_id, challenge_id, participant_id) VALUES ($1, $2, $3, $4) RETURNING id::text`, tenant, session, challenge, participantID)
			if err := repo.LinkChallengePhoto(ctx, tenant, session, completion, id); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	base := time.Date(2026, 9, 30, 1, 0, 0, 0, time.UTC)
	older := create(base, domain.AssetPurposeChallengeEvidence, true)
	newer := create(base.Add(time.Second), domain.AssetPurposeChallengeEvidence, true)
	hidden := create(base.Add(2*time.Second), domain.AssetPurposeChallengeEvidence, true)
	deleted := create(base.Add(3*time.Second), domain.AssetPurposeChallengeEvidence, true)
	menuPhoto := create(base.Add(4*time.Second), domain.AssetPurposeMenuPhoto, false)
	if _, err := repo.SetChallengePhotoHidden(ctx, tenant, session, hidden, true); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SoftDeleteChallengePhoto(ctx, tenant, session, deleted); err != nil {
		t.Fatal(err)
	}
	guest := readPage(guestPath, guestCookie)
	if len(guest.Items) != 2 || guest.Items[0].AssetID != newer || guest.Items[1].AssetID != older {
		t.Fatalf("guest visibility: %+v", guest)
	}
	for _, item := range guest.Items {
		if item.Hidden != nil || item.AssetID == menuPhoto || item.AssetID == hidden || item.AssetID == deleted {
			t.Fatalf("leaked guest item: %+v", item)
		}
	}
	all := readPage(adminPath, adminCookie)
	if len(all.Items) != 3 || all.Items[0].AssetID != hidden || all.Items[0].Hidden == nil || !*all.Items[0].Hidden {
		t.Fatalf("admin moderation feed: %+v", all)
	}
	visible := readPage(adminPath+"?visible=1", adminCookie)
	if len(visible.Items) != 2 || visible.Items[0].AssetID != newer {
		t.Fatalf("admin visible feed: %+v", visible)
	}
	first := readPage(guestPath+"?limit=1", guestCookie)
	if len(first.Items) != 1 || first.Items[0].AssetID != newer || first.NextCursor == nil {
		t.Fatalf("first page: %+v", first)
	}
	latest := create(base.Add(5*time.Second), domain.AssetPurposeChallengeEvidence, true)
	second := readPage(guestPath+"?limit=1&cursor="+*first.NextCursor, guestCookie)
	if len(second.Items) != 1 || second.Items[0].AssetID != older || second.NextCursor != nil {
		t.Fatalf("second page after insert: %+v", second)
	}
	if refreshed := readPage(guestPath+"?limit=1", guestCookie); refreshed.Items[0].AssetID != latest {
		t.Fatalf("new photo missing on refresh: %+v", refreshed)
	}
	if w := request(adminPath+"?cursor="+*first.NextCursor, adminCookie); w.Code != 400 {
		t.Fatalf("cross-role cursor: %d %s", w.Code, w.Body)
	}
	if w := request("/api/admin/sessions/"+otherSession+"/photos", adminCookie); w.Code != 404 {
		t.Fatalf("cross-tenant admin feed: %d %s", w.Code, w.Body)
	}
	if _, err := pool.Exec(ctx, `UPDATE sessions SET state = 'CLOSED' WHERE id = $1`, session); err != nil {
		t.Fatal(err)
	}
	if closed := readPage(guestPath, guestCookie); len(closed.Items) != 3 {
		t.Fatalf("closed guest feed: %+v", closed)
	}
	if closed := readPage(adminPath+"?visible=1", adminCookie); len(closed.Items) != 3 {
		t.Fatalf("closed admin feed: %+v", closed)
	}
}
