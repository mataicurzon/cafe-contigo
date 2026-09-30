package service

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/mataicurzon/cafe-contigo/internal/assetstorage"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

type moderationRepo struct {
	asset  domain.Asset
	linked bool
}

func (r *moderationRepo) GetAsset(_ context.Context, tenant, session, asset string) (domain.Asset, error) {
	if tenant != r.asset.TenantID || session != r.asset.SessionID || asset != r.asset.ID {
		return domain.Asset{}, store.ErrNotFound
	}
	return r.asset, nil
}
func (r *moderationRepo) IsChallengePhotoLinked(context.Context, string, string, string) (bool, error) {
	return r.linked, nil
}
func (r *moderationRepo) IsCurrentMenuPhotoVisible(context.Context, string, string, string) (bool, error) {
	return false, nil
}
func (r *moderationRepo) SetChallengePhotoHidden(_ context.Context, _, _, _ string, hidden bool) (domain.Asset, error) {
	if r.asset.DeletedAt != nil {
		return domain.Asset{}, store.ErrNotFound
	}
	if hidden {
		now := time.Now()
		r.asset.HiddenAt = &now
	} else {
		r.asset.HiddenAt = nil
	}
	return r.asset, nil
}
func (r *moderationRepo) SoftDeleteChallengePhoto(context.Context, string, string, string) (domain.Asset, error) {
	if r.asset.DeletedAt != nil {
		return domain.Asset{}, store.ErrNotFound
	}
	now := time.Now()
	r.asset.DeletedAt = &now
	return r.asset, nil
}

type failingDeletionStorage struct {
	assetstorage.Store
	fail bool
}

func (s *failingDeletionStorage) Delete(ctx context.Context, key string) error {
	if s.fail {
		return errors.New("temporary delete failure")
	}
	return s.Store.Delete(ctx, key)
}

func TestPhotoModerationKeepsCreditAndRetriesCleanup(t *testing.T) {
	ctx := context.Background()
	asset, _ := assetFixture(t, domain.AssetPurposeChallengeEvidence)
	repo := &moderationRepo{asset: asset, linked: true}
	local, err := assetstorage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer local.Close()
	for _, key := range []string{asset.OriginalStorageKey, asset.PreviewStorageKey} {
		if _, err := local.Put(ctx, key, strings.NewReader("photo"), 10); err != nil {
			t.Fatal(err)
		}
	}
	storage := &failingDeletionStorage{Store: local}
	moderation := NewPhotoModerationService(repo, storage, nil)
	reads := NewAssetService(repo, storage, 100)
	guest := AssetViewer{TenantID: testTenant, SessionID: testSession, ParticipantID: testOther}
	admin := AssetViewer{TenantID: testTenant, SessionID: testSession, Admin: true}
	if result, err := moderation.SetPhotoHidden(ctx, testTenant, testSession, testAsset, true); err != nil || !result.Hidden {
		t.Fatalf("hide: %+v %v", result, err)
	}
	if _, err := reads.OpenAsset(ctx, guest, testAsset, false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("hidden guest read: %v", err)
	}
	if result, err := moderation.SetPhotoHidden(ctx, testTenant, testSession, testAsset, false); err != nil || result.Hidden {
		t.Fatalf("restore: %+v %v", result, err)
	}
	// The files contain test bytes rather than the fixture's checksum, so read
	// authorization is checked through the metadata before verification fails.
	if _, err := reads.OpenAsset(ctx, guest, testAsset, false); errors.Is(err, ErrNotFound) {
		t.Fatalf("restored guest access: %v", err)
	}
	opened, err := local.Open(ctx, asset.OriginalStorageKey)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	storage.fail = true
	if result, err := moderation.DeletePhoto(ctx, testTenant, testSession, testAsset); err != nil || !result.Deleted || !result.CleanupPending {
		t.Fatalf("pending delete: %+v %v", result, err)
	}
	if !repo.linked {
		t.Fatal("completion link changed")
	}
	if _, err := reads.OpenAsset(ctx, admin, testAsset, false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted admin read: %v", err)
	}
	if _, err := moderation.SetPhotoHidden(ctx, testTenant, testSession, testAsset, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted restore: %v", err)
	}
	storage.fail = false
	if result, err := moderation.DeletePhoto(ctx, testTenant, testSession, testAsset); err != nil || result.CleanupPending {
		t.Fatalf("retry delete: %+v %v", result, err)
	}
	if _, err := local.Open(ctx, asset.OriginalStorageKey); !errors.Is(err, assetstorage.ErrNotFound) {
		t.Fatalf("original remains: %v", err)
	}
	if _, err := local.Open(ctx, asset.PreviewStorageKey); !errors.Is(err, assetstorage.ErrNotFound) {
		t.Fatalf("preview remains: %v", err)
	}
	if data, err := io.ReadAll(opened); err != nil || string(data) != "photo" {
		t.Fatalf("in-flight read: %q %v", data, err)
	}
}

func TestPhotoModerationRejectsUnrelatedAssets(t *testing.T) {
	asset, storage := assetFixture(t, domain.AssetPurposeChallengeEvidence)
	repo := &moderationRepo{asset: asset, linked: false}
	moderation := NewPhotoModerationService(repo, storage, nil)
	for _, input := range []struct{ tenant, session, asset string }{
		{testTenant, testSession, testAsset},
		{testOther, testSession, testAsset},
		{testTenant, testOther, testAsset},
	} {
		if _, err := moderation.DeletePhoto(context.Background(), input.tenant, input.session, input.asset); !errors.Is(err, ErrNotFound) {
			t.Fatalf("unrelated photo: %v", err)
		}
	}
	repo.linked = true
	repo.asset.Purpose = domain.AssetPurposeMenuPhoto
	if _, err := moderation.SetPhotoHidden(context.Background(), testTenant, testSession, testAsset, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("menu hide: %v", err)
	}
}
