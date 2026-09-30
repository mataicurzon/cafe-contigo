package store_test

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mataicurzon/cafe-contigo/internal/assetstorage"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

// Run with TEST_DATABASE_URL against a disposable database migrated through 00008.
func TestPhotoAssetsWithPostgres(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to a migrated Postgres database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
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
	tenantA := insert(`INSERT INTO tenants (slug, name, admin_passcode_hash)
		VALUES ($1, 'Photos', 'hash') RETURNING id::text`, "photos-a-"+suffix)
	tenantB := insert(`INSERT INTO tenants (slug, name, admin_passcode_hash)
		VALUES ($1, 'Photos', 'hash') RETURNING id::text`, "photos-b-"+suffix)
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		for _, statement := range []string{
			`UPDATE challenge_completions SET photo_asset_id = NULL, idempotency_key = NULL, request_digest = NULL, result_balance = NULL WHERE tenant_id = ANY($1::uuid[])`,
			`UPDATE menu_items SET photo_asset_id = NULL WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM assets WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM tenants WHERE id = ANY($1::uuid[])`,
		} {
			if _, err := pool.Exec(cleanupCtx, statement, []string{tenantA, tenantB}); err != nil {
				t.Errorf("cleanup %q: %v", statement, err)
			}
		}
	})
	sessionA := insert(`INSERT INTO sessions (tenant_id, public_slug, name, state)
		VALUES ($1, $2, 'Photos', 'OPEN') RETURNING id::text`, tenantA, "photos-sa-"+suffix)
	sessionB := insert(`INSERT INTO sessions (tenant_id, public_slug, name, state)
		VALUES ($1, $2, 'Photos', 'OPEN') RETURNING id::text`, tenantA, "photos-sb-"+suffix)
	sessionC := insert(`INSERT INTO sessions (tenant_id, public_slug, name, state)
		VALUES ($1, $2, 'Photos', 'OPEN') RETURNING id::text`, tenantB, "photos-sc-"+suffix)
	participant := func(tenant, session, name string) string {
		return insert(`INSERT INTO participants (tenant_id, session_id, display_name, normalized_display_name)
			VALUES ($1, $2, $3, lower($3)) RETURNING id::text`, tenant, session, name)
	}
	alex := participant(tenantA, sessionA, "Alex")
	bea := participant(tenantA, sessionA, "Bea")
	foreignSessionGuest := participant(tenantA, sessionB, "Cam")
	foreignTenantGuest := participant(tenantB, sessionC, "Dee")
	challenge := insert(`INSERT INTO challenges (tenant_id, session_id, title, reward_amount, evidence_type, repeat_policy)
		VALUES ($1, $2, 'Photo hunt', 2, 'PHOTO', 'REPEATABLE') RETURNING id::text`, tenantA, sessionA)
	completion := func(person string) string {
		return insert(`INSERT INTO challenge_completions (tenant_id, session_id, challenge_id, participant_id)
			VALUES ($1, $2, $3, $4) RETURNING id::text`, tenantA, sessionA, challenge, person)
	}
	firstCompletion := completion(alex)
	secondCompletion := completion(bea)
	thirdCompletion := completion(alex)
	menuItem := insert(`INSERT INTO menu_items (tenant_id, session_id, name, price_amount)
		VALUES ($1, $2, 'Coffee', 3) RETURNING id::text`, tenantA, sessionA)
	assetInput := func(person *string, purpose domain.AssetPurpose, key string) store.CreateAssetInput {
		id, err := assetstorage.NewAssetID()
		if err != nil {
			t.Fatal(err)
		}
		return store.CreateAssetInput{
			ID: id, ParticipantID: person, Purpose: purpose, OriginalStorageKey: "original/" + key,
			PreviewStorageKey: "preview/" + key, OriginalFilename: "phone.jpg",
			ContentType: "image/jpeg", ByteSize: 200, ContentSHA256: make([]byte, 32),
			PreviewContentType: "image/webp", PreviewByteSize: 100, PreviewSHA256: make([]byte, 32),
		}
	}
	createAsset := func(tenant, session string, in store.CreateAssetInput) domain.Asset {
		t.Helper()
		asset, err := repo.CreateAsset(ctx, tenant, session, in)
		if err != nil {
			t.Fatal(err)
		}
		if asset.ID != in.ID {
			t.Fatalf("stored asset ID = %s, want %s", asset.ID, in.ID)
		}
		return asset
	}
	first := createAsset(tenantA, sessionA, assetInput(&alex, domain.AssetPurposeChallengeEvidence, suffix+"-first"))
	second := createAsset(tenantA, sessionA, assetInput(&bea, domain.AssetPurposeChallengeEvidence, suffix+"-second"))
	third := createAsset(tenantA, sessionA, assetInput(&alex, domain.AssetPurposeChallengeEvidence, suffix+"-third"))
	menuPhoto := createAsset(tenantA, sessionA, assetInput(nil, domain.AssetPurposeMenuPhoto, suffix+"-menu"))
	otherSession := createAsset(tenantA, sessionB, assetInput(&foreignSessionGuest, domain.AssetPurposeChallengeEvidence, suffix+"-session"))
	otherTenant := createAsset(tenantB, sessionC, assetInput(&foreignTenantGuest, domain.AssetPurposeChallengeEvidence, suffix+"-tenant"))
	for _, bad := range []struct {
		name string
		in   store.CreateAssetInput
	}{
		{"duplicate key", assetInput(&alex, domain.AssetPurposeChallengeEvidence, suffix+"-first")},
		{"blank key", func() store.CreateAssetInput {
			in := assetInput(&alex, domain.AssetPurposeChallengeEvidence, suffix+"-blank")
			in.OriginalStorageKey = " "
			return in
		}()},
		{"zero size", func() store.CreateAssetInput {
			in := assetInput(&alex, domain.AssetPurposeChallengeEvidence, suffix+"-size")
			in.ByteSize = 0
			return in
		}()},
		{"bad checksum", func() store.CreateAssetInput {
			in := assetInput(&alex, domain.AssetPurposeChallengeEvidence, suffix+"-digest")
			in.ContentSHA256 = []byte{1}
			return in
		}()},
		{"missing participant", assetInput(nil, domain.AssetPurposeChallengeEvidence, suffix+"-owner")},
		{"menu with participant", assetInput(&alex, domain.AssetPurposeMenuPhoto, suffix+"-menu-owner")},
		{"foreign participant", assetInput(&foreignSessionGuest, domain.AssetPurposeChallengeEvidence, suffix+"-foreign")},
	} {
		if _, err := repo.CreateAsset(ctx, tenantA, sessionA, bad.in); err == nil {
			t.Errorf("%s accepted", bad.name)
		}
	}
	for _, id := range []string{otherSession.ID, otherTenant.ID, second.ID, menuPhoto.ID} {
		if err := repo.LinkChallengePhoto(ctx, tenantA, sessionA, firstCompletion, id); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("foreign or wrong-purpose link %s: %v", id, err)
		}
	}
	if _, err := repo.GetAsset(ctx, tenantB, sessionA, first.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("cross-tenant asset read: %v", err)
	}
	if err := repo.LinkChallengePhoto(ctx, tenantA, sessionA, firstCompletion, first.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.LinkChallengePhoto(ctx, tenantA, sessionA, secondCompletion, second.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.LinkChallengePhoto(ctx, tenantA, sessionA, thirdCompletion, third.ID); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		tenant, session, asset string
		want                   bool
	}{
		{tenantA, sessionA, first.ID, true},
		{tenantA, sessionA, menuPhoto.ID, false},
		{tenantA, sessionB, first.ID, false},
		{tenantB, sessionC, first.ID, false},
	} {
		got, err := repo.IsChallengePhotoLinked(ctx, tc.tenant, tc.session, tc.asset)
		if err != nil || got != tc.want {
			t.Fatalf("challenge link %s: %v, %v", tc.asset, got, err)
		}
	}
	if err := repo.LinkChallengePhoto(ctx, tenantA, sessionA, firstCompletion, third.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("replaced immutable completion link: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE challenge_completions SET photo_asset_id = $1 WHERE id = $2`, second.ID, firstCompletion); err == nil {
		t.Error("database accepted another participant's photo link")
	}
	if err := repo.ReplaceMenuPhoto(ctx, tenantA, sessionA, menuItem, first.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("challenge evidence linked as menu photo: %v", err)
	}
	if err := repo.ReplaceMenuPhoto(ctx, tenantA, sessionA, menuItem, menuPhoto.ID); err != nil {
		t.Fatal(err)
	}
	replacement := createAsset(tenantA, sessionA, assetInput(nil, domain.AssetPurposeMenuPhoto, suffix+"-menu-replacement"))
	if err := repo.ReplaceMenuPhoto(ctx, tenantA, sessionA, menuItem, replacement.ID); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		tenant, session, asset string
		want                   bool
	}{
		{tenantA, sessionA, menuPhoto.ID, false},
		{tenantA, sessionA, replacement.ID, true},
		{tenantA, sessionB, replacement.ID, false},
		{tenantB, sessionC, replacement.ID, false},
	} {
		got, err := repo.IsCurrentMenuPhotoVisible(ctx, tc.tenant, tc.session, tc.asset)
		if err != nil || got != tc.want {
			t.Fatalf("menu visibility %s: %v, %v", tc.asset, got, err)
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE menu_items SET is_available = false WHERE id = $1`, menuItem); err != nil {
		t.Fatal(err)
	}
	if visible, err := repo.IsCurrentMenuPhotoVisible(ctx, tenantA, sessionA, replacement.ID); err != nil || visible {
		t.Fatalf("unavailable menu photo still visible: %v, %v", visible, err)
	}
	if old, err := repo.GetAsset(ctx, tenantA, sessionA, menuPhoto.ID); err != nil || old.DeletedAt != nil {
		t.Fatalf("replaced menu photo metadata: %+v, %v", old, err)
	}
	var currentMenuPhoto string
	if err := pool.QueryRow(ctx, `SELECT photo_asset_id::text FROM menu_items WHERE id = $1`, menuItem).Scan(&currentMenuPhoto); err != nil || currentMenuPhoto != replacement.ID {
		t.Fatalf("current menu photo = %s, %v", currentMenuPhoto, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE menu_items SET photo_asset_id = $1 WHERE id = $2`, otherSession.ID, menuItem); err == nil {
		t.Error("database accepted another session's menu photo")
	}
	if _, err := pool.Exec(ctx, `DELETE FROM sessions WHERE id = $1`, sessionA); err == nil {
		t.Error("session with assets was deleted without file cleanup")
	}
	if _, err := pool.Exec(ctx, `DELETE FROM participants WHERE id = $1`, alex); err == nil {
		t.Error("participant with assets was deleted without file cleanup")
	}
	stamp := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	if _, err := pool.Exec(ctx, `UPDATE assets SET created_at = $1 WHERE id = ANY($2::uuid[])`, stamp,
		[]string{first.ID, second.ID, third.ID}); err != nil {
		t.Fatal(err)
	}
	var seen []string
	var cursor *store.PhotoCursor
	for {
		photos, err := repo.ListSharedChallengePhotos(ctx, tenantA, sessionA, cursor, 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(photos) == 0 {
			break
		}
		seen = append(seen, photos[0].AssetID)
		cursor = &store.PhotoCursor{CreatedAt: photos[0].CreatedAt, AssetID: photos[0].AssetID}
		if len(seen) > 3 {
			t.Fatal("pagination repeated a photo")
		}
	}
	if len(seen) != 3 || seen[0] <= seen[1] || seen[1] <= seen[2] {
		t.Fatalf("same-time keyset ordering: %v", seen)
	}
	if _, err := repo.SetChallengePhotoHidden(ctx, tenantA, sessionA, second.ID, true); err != nil {
		t.Fatal(err)
	}
	shared, err := repo.ListSharedChallengePhotos(ctx, tenantA, sessionA, nil, 10)
	if err != nil || len(shared) != 2 {
		t.Fatalf("shared after hide: %v, %v", shared, err)
	}
	admin, err := repo.ListAdminChallengePhotos(ctx, tenantA, sessionA, nil, 10)
	hiddenFound := false
	for _, photo := range admin {
		if photo.AssetID == second.ID {
			hiddenFound = photo.Hidden
		}
	}
	if err != nil || len(admin) != 3 || !hiddenFound {
		t.Fatalf("admin after hide: %v, %v", admin, err)
	}
	if _, err := repo.SetChallengePhotoHidden(ctx, tenantA, sessionA, second.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SoftDeleteChallengePhoto(ctx, tenantA, sessionA, third.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE sessions SET state = 'CLOSED' WHERE id = $1`, sessionA); err != nil {
		t.Fatal(err)
	}
	shared, err = repo.ListSharedChallengePhotos(ctx, tenantA, sessionA, nil, 10)
	if err != nil || len(shared) != 2 {
		t.Fatalf("closed-session shared reads: %v, %v", shared, err)
	}
	admin, err = repo.ListAdminChallengePhotos(ctx, tenantA, sessionA, nil, 10)
	if err != nil || len(admin) != 2 {
		t.Fatalf("closed-session admin reads: %v, %v", admin, err)
	}
	if got, err := repo.GetAsset(ctx, tenantA, sessionA, third.ID); err != nil || got.DeletedAt == nil {
		t.Fatalf("soft-deleted metadata remains readable: %+v, %v", got, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE challenge_completions SET idempotency_key = 'retry', request_digest = NULL WHERE id = $1`, firstCompletion); err == nil {
		t.Error("idempotency key without digest accepted")
	}
	if _, err := pool.Exec(ctx, `UPDATE challenge_completions SET idempotency_key = 'retry', request_digest = $1, result_balance = 0 WHERE id = $2`, make([]byte, 32), firstCompletion); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE challenge_completions SET idempotency_key = 'retry', request_digest = $1, result_balance = 0 WHERE id = $2`, make([]byte, 32), thirdCompletion); err == nil {
		t.Error("duplicate scoped idempotency key accepted")
	}
	if _, err := repo.ListSharedChallengePhotos(ctx, tenantA, sessionA, nil, 0); !errors.Is(err, store.ErrInvalidPhotoPage) {
		t.Errorf("invalid page size: %v", err)
	}
}
