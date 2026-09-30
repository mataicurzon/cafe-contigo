package httpapi_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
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

func menuPhotoMultipart(t *testing.T, data []byte, mimeType string) ([]byte, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", `form-data; name="photo"; filename="menu.jpg"`)
	header.Set("Content-Type", mimeType)
	part, err := writer.CreatePart(header)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return body.Bytes(), writer.FormDataContentType()
}

func TestMenuPhotoLifecycleWithPostgres(t *testing.T) {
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
	storage, err := assetstorage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = storage.Close() })
	slug := "menu-photo-" + strings.ToLower(rand.Text())
	var tenantID, sessionID, foreignSessionID, itemID string
	if err := pool.QueryRow(ctx, `INSERT INTO tenants (slug, name, admin_passcode_hash) VALUES ($1, 'Menu photo test', 'hash') RETURNING id::text`, slug).Scan(&tenantID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanCtx, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		_, _ = pool.Exec(cleanCtx, `DELETE FROM assets WHERE tenant_id = $1`, tenantID)
		if _, err := pool.Exec(cleanCtx, `DELETE FROM tenants WHERE id = $1`, tenantID); err != nil {
			t.Errorf("cleanup tenant: %v", err)
		}
	})
	if err := pool.QueryRow(ctx, `INSERT INTO sessions (tenant_id, public_slug, name, state) VALUES ($1, $2, 'Menu', 'OPEN') RETURNING id::text`, tenantID, slug).Scan(&sessionID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO sessions (tenant_id, public_slug, name, state) VALUES ($1, $2, 'Other', 'OPEN') RETURNING id::text`, tenantID, slug+"-other").Scan(&foreignSessionID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO menu_items (tenant_id, session_id, name, price_amount) VALUES ($1, $2, 'Latte', 4) RETURNING id::text`, tenantID, sessionID).Scan(&itemID); err != nil {
		t.Fatal(err)
	}
	var otherTenantID, otherSessionID, otherItemID string
	if err := pool.QueryRow(ctx, `INSERT INTO tenants (slug, name, admin_passcode_hash) VALUES ($1, 'Other tenant', 'hash') RETURNING id::text`, slug+"-tenant").Scan(&otherTenantID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanCtx, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		if _, err := pool.Exec(cleanCtx, `DELETE FROM tenants WHERE id = $1`, otherTenantID); err != nil {
			t.Errorf("cleanup other tenant: %v", err)
		}
	})
	if err := pool.QueryRow(ctx, `INSERT INTO sessions (tenant_id, public_slug, name, state) VALUES ($1, $2, 'Other tenant', 'OPEN') RETURNING id::text`, otherTenantID, slug+"-tenant").Scan(&otherSessionID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO menu_items (tenant_id, session_id, name, price_amount) VALUES ($1, $2, 'Other Latte', 4) RETURNING id::text`, otherTenantID, otherSessionID).Scan(&otherItemID); err != nil {
		t.Fatal(err)
	}
	participants := service.NewParticipantService(repo)
	sessions := service.NewSessionService(repo)
	assets := service.NewAssetService(repo, storage, 1_000_000)
	menu := service.NewMenuService(repo, service.MenuPhotoSupport{Repository: repo, Assets: assets, Storage: storage})
	router := httpapi.NewRouter(httpapi.RouterDeps{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), AdminAuth: photoTestAdminAuth{tenantID},
		PublicSessions: sessions, ParticipantJoin: participants, ParticipantAuth: participants,
		Menu: menu, Assets: assets, MaxUploadBytes: 1_000_000,
	})
	request := func(method, path, contentType string, body []byte, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewReader(body)).WithContext(ctx)
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	adminCookie := &http.Cookie{Name: admin.CookieName, Value: "test-admin"}
	path := "/api/admin/sessions/" + sessionID + "/menu/" + itemID + "/photo"
	jpeg := testJPEG(t)
	body, contentType := menuPhotoMultipart(t, jpeg, "image/jpeg")
	if w := request("POST", path, contentType, body, nil); w.Code != 401 {
		t.Fatalf("unauthenticated upload: %d", w.Code)
	}
	if w := request("POST", "/api/admin/sessions/"+foreignSessionID+"/menu/"+itemID+"/photo", contentType, body, adminCookie); w.Code != 404 {
		t.Fatalf("cross-session upload: %d %s", w.Code, w.Body)
	}
	if w := request("POST", "/api/admin/sessions/"+otherSessionID+"/menu/"+otherItemID+"/photo", contentType, body, adminCookie); w.Code != 404 {
		t.Fatalf("cross-tenant upload: %d %s", w.Code, w.Body)
	}
	bad, badType := menuPhotoMultipart(t, []byte("not an image"), "image/jpeg")
	if w := request("POST", path, badType, bad, adminCookie); w.Code != 415 {
		t.Fatalf("invalid image: %d %s", w.Code, w.Body)
	}
	var initial []domain.MenuItem
	if w := request("GET", "/api/admin/sessions/"+sessionID+"/menu", "", nil, adminCookie); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &initial) != nil || len(initial) != 1 || initial[0].PhotoAssetID != nil {
		t.Fatalf("initial menu: %d %s", w.Code, w.Body)
	}
	tooBig, tooBigType := menuPhotoMultipart(t, bytes.Repeat([]byte("x"), 1_000_001), "image/jpeg")
	if w := request("POST", path, tooBigType, tooBig, adminCookie); w.Code != 413 {
		t.Fatalf("oversized upload: %d %s", w.Code, w.Body)
	}
	upload := func() string {
		w := request("POST", path, contentType, body, adminCookie)
		if w.Code != 201 {
			t.Fatalf("upload: %d %s", w.Code, w.Body)
		}
		var result service.MenuPhotoResult
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.MenuItem.PhotoAssetID == nil || *result.MenuItem.PhotoAssetID != result.Asset.ID {
			t.Fatalf("upload result: %+v", result)
		}
		return result.Asset.ID
	}
	first := upload()
	join := request("POST", "/api/public/sessions/"+slug+"/participants", "application/json", []byte(`{"displayName":"Alex"}`), nil)
	if join.Code != 201 {
		t.Fatalf("join: %d %s", join.Code, join.Body)
	}
	guestCookie := join.Result().Cookies()[0]
	guestPreview := func(id string) string { return "/api/sessions/" + sessionID + "/assets/" + id + "/preview" }
	if w := request("GET", guestPreview(first), "", nil, guestCookie); w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("guest preview: %d %s", w.Code, w.Body)
	}
	if w := request("GET", "/api/sessions/"+sessionID+"/menu", "", nil, guestCookie); w.Code != 200 || !strings.Contains(w.Body.String(), first) {
		t.Fatalf("guest menu: %d %s", w.Code, w.Body)
	}
	second := upload()
	if second == first {
		t.Fatal("replacement reused asset ID")
	}
	if w := request("DELETE", "/api/admin/sessions/"+foreignSessionID+"/menu/"+itemID+"/photo", "", nil, adminCookie); w.Code != 404 {
		t.Fatalf("cross-session removal: %d %s", w.Code, w.Body)
	}
	if w := request("DELETE", "/api/admin/sessions/"+otherSessionID+"/menu/"+otherItemID+"/photo", "", nil, adminCookie); w.Code != 404 {
		t.Fatalf("cross-tenant removal: %d %s", w.Code, w.Body)
	}
	if w := request("GET", guestPreview(first), "", nil, guestCookie); w.Code != 404 {
		t.Fatalf("old preview: %d", w.Code)
	}
	old, err := repo.GetAsset(ctx, tenantID, sessionID, first)
	if err != nil || old.DeletedAt == nil {
		t.Fatalf("old asset not soft deleted: %+v %v", old, err)
	}
	if _, err := storage.Open(ctx, old.OriginalStorageKey); err == nil {
		t.Fatal("old original still stored")
	}
	if w := request("POST", path, badType, bad, adminCookie); w.Code != 415 {
		t.Fatalf("invalid replacement: %d", w.Code)
	}
	current, err := repo.GetMenuItem(ctx, tenantID, sessionID, itemID)
	if err != nil || current.PhotoAssetID == nil || *current.PhotoAssetID != second {
		t.Fatalf("invalid upload changed current: %+v %v", current, err)
	}
	if w := request("DELETE", path, "", nil, adminCookie); w.Code != 200 || !strings.Contains(w.Body.String(), `"photoAssetID":null`) {
		t.Fatalf("remove: %d %s", w.Code, w.Body)
	}
	if w := request("GET", guestPreview(second), "", nil, guestCookie); w.Code != 404 {
		t.Fatalf("removed preview: %d", w.Code)
	}
	if w := request("DELETE", path, "", nil, adminCookie); w.Code != 200 {
		t.Fatalf("idempotent remove: %d", w.Code)
	}
}
