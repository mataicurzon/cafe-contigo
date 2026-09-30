package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/mataicurzon/cafe-contigo/internal/assetstorage"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

const (
	testTenant  = "00000000-0000-4000-8000-000000000001"
	testSession = "00000000-0000-4000-8000-000000000002"
	testAsset   = "00000000-0000-4000-8000-000000000003"
	testOwner   = "00000000-0000-4000-8000-000000000004"
	testOther   = "00000000-0000-4000-8000-000000000005"
)

type assetRepositoryStub struct {
	asset       domain.Asset
	err         error
	linked      bool
	menuVisible bool
	gets        int
}

func (s *assetRepositoryStub) GetAsset(_ context.Context, tenant, session, asset string) (domain.Asset, error) {
	s.gets++
	if s.err != nil {
		return domain.Asset{}, s.err
	}
	if tenant != s.asset.TenantID || session != s.asset.SessionID || asset != s.asset.ID {
		return domain.Asset{}, store.ErrNotFound
	}
	return s.asset, nil
}
func (s *assetRepositoryStub) IsChallengePhotoLinked(context.Context, string, string, string) (bool, error) {
	return s.linked, nil
}
func (s *assetRepositoryStub) IsCurrentMenuPhotoVisible(context.Context, string, string, string) (bool, error) {
	return s.menuVisible, nil
}

type assetStorageStub struct {
	objects map[string][]byte
	opens   int
	err     error
}

func (s *assetStorageStub) Put(context.Context, string, io.Reader, int64) (assetstorage.ObjectInfo, error) {
	return assetstorage.ObjectInfo{}, nil
}
func (s *assetStorageStub) Open(_ context.Context, key string) (io.ReadCloser, error) {
	s.opens++
	if s.err != nil {
		return nil, s.err
	}
	data, ok := s.objects[key]
	if !ok {
		return nil, assetstorage.ErrNotFound
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}
func (s *assetStorageStub) Delete(context.Context, string) error { return nil }

func assetFixture(t *testing.T, purpose domain.AssetPurpose) (domain.Asset, *assetStorageStub) {
	t.Helper()
	keys, err := assetstorage.KeysForAsset(testTenant, testSession, testAsset)
	if err != nil {
		t.Fatal(err)
	}
	original, preview := []byte("original"), []byte("preview")
	originalHash, previewHash := sha256.Sum256(original), sha256.Sum256(preview)
	asset := domain.Asset{
		ID: testAsset, TenantID: testTenant, SessionID: testSession, Purpose: purpose,
		OriginalStorageKey: keys.Original, PreviewStorageKey: keys.Preview,
		ContentType: "image/png", PreviewContentType: "image/jpeg", OriginalFilename: "cat.png",
		ByteSize: int64(len(original)), PreviewByteSize: int64(len(preview)),
		ContentSHA256: originalHash[:], PreviewSHA256: previewHash[:],
	}
	if purpose == domain.AssetPurposeChallengeEvidence {
		owner := testOwner
		asset.ParticipantID = &owner
	}
	return asset, &assetStorageStub{objects: map[string][]byte{keys.Original: original, keys.Preview: preview}}
}

func TestAssetReadAccess(t *testing.T) {
	for _, tc := range []struct {
		name                                 string
		purpose                              domain.AssetPurpose
		participant                          string
		hidden, deleted, linked, menuVisible bool
		wantAllowed                          bool
	}{
		{"shared guest", domain.AssetPurposeChallengeEvidence, testOther, false, false, true, false, true},
		{"hidden uploader", domain.AssetPurposeChallengeEvidence, testOwner, true, false, true, false, true},
		{"hidden other", domain.AssetPurposeChallengeEvidence, testOther, true, false, true, false, false},
		{"hidden admin", domain.AssetPurposeChallengeEvidence, "", true, false, true, false, true},
		{"unlinked evidence", domain.AssetPurposeChallengeEvidence, testOwner, false, false, false, false, false},
		{"deleted uploader", domain.AssetPurposeChallengeEvidence, testOwner, false, true, true, false, false},
		{"deleted admin", domain.AssetPurposeChallengeEvidence, "", false, true, true, false, false},
		{"available menu", domain.AssetPurposeMenuPhoto, testOther, false, false, false, true, true},
		{"unavailable menu", domain.AssetPurposeMenuPhoto, testOther, false, false, false, false, false},
		{"unlinked menu admin", domain.AssetPurposeMenuPhoto, "", false, false, false, false, true},
		{"other purpose", domain.AssetPurposeParticipantPhoto, testOwner, false, false, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asset, storage := assetFixture(t, tc.purpose)
			if tc.hidden {
				now := time.Now()
				asset.HiddenAt = &now
			}
			if tc.deleted {
				now := time.Now()
				asset.DeletedAt = &now
			}
			repo := &assetRepositoryStub{asset: asset, linked: tc.linked, menuVisible: tc.menuVisible}
			viewer := AssetViewer{TenantID: testTenant, SessionID: testSession, ParticipantID: tc.participant, Admin: tc.participant == ""}
			read, err := NewAssetService(repo, storage, 40_000_000).OpenAsset(context.Background(), viewer, testAsset, true)
			if tc.wantAllowed {
				if err != nil {
					t.Fatal(err)
				}
				defer read.Body.Close()
				if read.ContentType != "image/jpeg" || read.Size != asset.PreviewByteSize || storage.opens != 2 {
					t.Fatalf("read=%+v opens=%d", read, storage.opens)
				}
			} else if !errors.Is(err, ErrNotFound) || storage.opens != 0 {
				t.Fatalf("denied err=%v opens=%d", err, storage.opens)
			}
		})
	}
}

func TestAssetReadForeignAndMissingStorage(t *testing.T) {
	asset, storage := assetFixture(t, domain.AssetPurposeChallengeEvidence)
	repo := &assetRepositoryStub{asset: asset, linked: true}
	service := NewAssetService(repo, storage, 40_000_000)
	for _, tc := range []struct{ name, tenant, session, asset string }{
		{"foreign tenant", testOther, testSession, testAsset},
		{"foreign session", testTenant, testOther, testAsset},
		{"unknown asset", testTenant, testSession, testOther},
		{"malformed asset", testTenant, testSession, "not-a-uuid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := service.OpenAsset(context.Background(), AssetViewer{TenantID: tc.tenant, SessionID: tc.session, ParticipantID: testOther}, tc.asset, false)
			if !errors.Is(err, ErrNotFound) || storage.opens != 0 {
				t.Fatalf("err=%v opens=%d", err, storage.opens)
			}
		})
	}
	storage.err = assetstorage.ErrNotFound
	_, err := service.OpenAsset(context.Background(), AssetViewer{TenantID: testTenant, SessionID: testSession, ParticipantID: testOther}, testAsset, false)
	if !errors.Is(err, assetstorage.ErrNotFound) {
		t.Fatalf("storage error: %v", err)
	}
	storage.err = nil
	storage.objects[asset.OriginalStorageKey] = []byte("damaged")
	_, err = service.OpenAsset(context.Background(), AssetViewer{TenantID: testTenant, SessionID: testSession, ParticipantID: testOther}, testAsset, false)
	if !errors.Is(err, assetstorage.ErrCorrupt) {
		t.Fatalf("corrupt storage: %v", err)
	}
}

func TestAssetReadRejectsAmbiguousViewer(t *testing.T) {
	asset, storage := assetFixture(t, domain.AssetPurposeChallengeEvidence)
	repo := &assetRepositoryStub{asset: asset, linked: true}
	service := NewAssetService(repo, storage, 40_000_000)
	for _, viewer := range []AssetViewer{
		{TenantID: testTenant, SessionID: testSession},
		{TenantID: testTenant, SessionID: testSession, ParticipantID: testOwner, Admin: true},
	} {
		_, err := service.OpenAsset(context.Background(), viewer, testAsset, false)
		if !errors.Is(err, ErrNotFound) || repo.gets != 0 || storage.opens != 0 {
			t.Fatalf("ambiguous viewer allowed: %+v, %v", viewer, err)
		}
	}
}
