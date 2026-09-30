package service

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/mataicurzon/cafe-contigo/internal/assetstorage"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

type failingMenuPhotoRepo struct{ assetID string }

func (r *failingMenuPhotoRepo) GetMenuItem(_ context.Context, _, _, itemID string) (domain.MenuItem, error) {
	return domain.MenuItem{ID: itemID}, nil
}

func (r *failingMenuPhotoRepo) SetMenuPhoto(_ context.Context, _, _, _ string, asset *store.CreateAssetInput) (domain.MenuItem, *string, error) {
	r.assetID = asset.ID
	return domain.MenuItem{}, nil, errors.New("database rejected asset")
}

func TestMenuPhotoUploadCleansStagedObjectsAfterDatabaseFailure(t *testing.T) {
	const tenantID = "11111111-1111-1111-1111-111111111111"
	const sessionID = "22222222-2222-2222-2222-222222222222"
	const itemID = "33333333-3333-3333-3333-333333333333"
	storage, err := assetstorage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	repo := &failingMenuPhotoRepo{}
	menu := NewMenuService(nil, MenuPhotoSupport{Repository: repo, Storage: storage})
	data := photoJPEG(t, 16, 8)
	photo, err := PreparePhoto(context.Background(), PhotoInput{Body: bytes.NewReader(data), MaxBytes: 1_000_000})
	if err != nil {
		t.Fatal(err)
	}
	defer photo.Close()
	if _, err := menu.UploadMenuPhoto(context.Background(), tenantID, sessionID, itemID, photo); err == nil {
		t.Fatal("expected database failure")
	}
	keys, err := assetstorage.KeysForAsset(tenantID, sessionID, repo.assetID)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{keys.Original, keys.Preview} {
		body, err := storage.Open(context.Background(), key)
		if body != nil {
			body.Close()
		}
		if !errors.Is(err, assetstorage.ErrNotFound) {
			t.Fatalf("staged object %s remains: %v", key, err)
		}
	}
}
