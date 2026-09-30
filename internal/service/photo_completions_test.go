package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/mataicurzon/cafe-contigo/internal/assetstorage"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

const (
	photoTenantID      = "11111111-1111-4111-8111-111111111111"
	photoSessionID     = "22222222-2222-4222-8222-222222222222"
	photoParticipantID = "33333333-3333-4333-8333-333333333333"
	photoChallengeID   = "44444444-4444-4444-8444-444444444444"
)

type photoChallengeStub struct{ ChallengeRepository }

func (photoChallengeStub) GetSession(context.Context, string, string) (domain.Session, error) {
	return domain.Session{State: domain.SessionStateOpen}, nil
}
func (photoChallengeStub) GetChallenge(context.Context, string, string, string) (domain.Challenge, error) {
	return domain.Challenge{EvidenceType: domain.EvidenceTypePhoto, IsActive: true}, nil
}

type photoCompletionStub struct {
	lookup func(context.Context) (store.PhotoCompletionRecord, error)
	commit func(context.Context, store.CompletePhotoChallengeInput) (store.CompletedChallenge, error)
	calls  int
}

func (s *photoCompletionStub) FindPhotoCompletionByKey(ctx context.Context, _, _, _, _ string) (store.PhotoCompletionRecord, error) {
	return s.lookup(ctx)
}
func (s *photoCompletionStub) CompletePhotoChallenge(ctx context.Context, in store.CompletePhotoChallengeInput) (store.CompletedChallenge, error) {
	s.calls++
	return s.commit(ctx, in)
}

type photoStorageStub struct {
	objects     map[string][]byte
	putCount    int
	deleteCount int
	failPutAt   int
	failDelete  bool
}

func (s *photoStorageStub) Put(_ context.Context, key string, reader io.Reader, size int64) (assetstorage.ObjectInfo, error) {
	s.putCount++
	if s.putCount == s.failPutAt {
		return assetstorage.ObjectInfo{}, errors.New("put failed")
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		return assetstorage.ObjectInfo{}, err
	}
	if int64(len(data)) != size {
		return assetstorage.ObjectInfo{}, errors.New("size mismatch")
	}
	s.objects[key] = data
	return assetstorage.ObjectInfo{Size: size, SHA256: sha256.Sum256(data)}, nil
}
func (s *photoStorageStub) Open(context.Context, string) (io.ReadCloser, error) {
	return nil, assetstorage.ErrNotFound
}
func (s *photoStorageStub) Delete(_ context.Context, key string) error {
	s.deleteCount++
	if s.failDelete {
		return errors.New("delete failed")
	}
	delete(s.objects, key)
	return nil
}

func photoServiceFixture(t *testing.T) (*ChallengeService, *photoCompletionStub, *photoStorageStub, CompletePhotoChallengeInput, *bytes.Buffer) {
	t.Helper()
	storage := &photoStorageStub{objects: make(map[string][]byte)}
	repo := &photoCompletionStub{
		lookup: func(context.Context) (store.PhotoCompletionRecord, error) {
			return store.PhotoCompletionRecord{}, store.ErrNotFound
		},
		commit: func(context.Context, store.CompletePhotoChallengeInput) (store.CompletedChallenge, error) {
			return store.CompletedChallenge{}, nil
		},
	}
	var logs bytes.Buffer
	svc := NewChallengeService(photoChallengeStub{}, PhotoChallengeSupport{
		Repository: repo, Storage: storage, Logger: slog.New(slog.NewTextHandler(&logs, nil)),
	})
	original, preview := []byte("original"), []byte("preview")
	in := CompletePhotoChallengeInput{
		Identity:    AuthenticatedParticipant{TenantID: photoTenantID, SessionID: photoSessionID, ParticipantID: photoParticipantID},
		ChallengeID: photoChallengeID, Response: []byte(`{}`), IdempotencyKey: "test-key",
		Photo: &PreparedPhoto{
			Original: bytes.NewReader(original), Preview: bytes.NewReader(preview),
			OriginalInfo: assetstorage.ObjectInfo{Size: int64(len(original)), SHA256: sha256.Sum256(original)},
			PreviewInfo:  assetstorage.ObjectInfo{Size: int64(len(preview)), SHA256: sha256.Sum256(preview)},
			ContentType:  "image/jpeg", PreviewType: "image/jpeg", OriginalFilename: "photo.jpg",
		},
	}
	return svc, repo, storage, in, &logs
}

func TestPhotoCompletionCleansStagedObjectsOnFailure(t *testing.T) {
	for _, tc := range []struct {
		name      string
		failPutAt int
		commitErr error
	}{
		{"original write", 1, nil},
		{"preview write", 2, nil},
		{"transaction", 0, errors.New("transaction failed")},
		{"uncertain commit absent", 0, store.ErrPhotoCommitUncertain},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo, storage, in, _ := photoServiceFixture(t)
			storage.failPutAt = tc.failPutAt
			if tc.commitErr != nil {
				repo.commit = func(context.Context, store.CompletePhotoChallengeInput) (store.CompletedChallenge, error) {
					return store.CompletedChallenge{}, tc.commitErr
				}
			}
			if _, err := svc.CompletePhotoChallenge(context.Background(), in); err == nil {
				t.Fatal("expected failure")
			}
			if len(storage.objects) != 0 || storage.deleteCount != 2 {
				t.Fatalf("orphan objects=%d deletions=%d", len(storage.objects), storage.deleteCount)
			}
		})
	}
}

func TestPhotoCompletionCommitAmbiguity(t *testing.T) {
	for _, tc := range []struct {
		name          string
		lookupError   error
		committedHere bool
		wantObjects   int
		wantError     bool
	}{
		{"committed this asset", nil, true, 2, false},
		{"committed another asset", nil, false, 0, false},
		{"lookup unavailable", errors.New("database unavailable"), false, 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo, storage, in, logs := photoServiceFixture(t)
			lookups := 0
			committedAssetID := ""
			repo.lookup = func(context.Context) (store.PhotoCompletionRecord, error) {
				lookups++
				if lookups == 1 {
					return store.PhotoCompletionRecord{}, store.ErrNotFound
				}
				if tc.lookupError != nil {
					return store.PhotoCompletionRecord{}, tc.lookupError
				}
				assetID := "55555555-5555-4555-8555-555555555555"
				if tc.committedHere {
					assetID = committedAssetID
				}
				digest := photoRequestDigest(in.ChallengeID, []byte(`{}`), in.Photo.OriginalInfo.SHA256)
				return store.PhotoCompletionRecord{CompletedChallenge: store.CompletedChallenge{ID: "completion", PhotoAssetID: assetID, Balance: 7}, RequestDigest: digest[:]}, nil
			}
			repo.commit = func(_ context.Context, request store.CompletePhotoChallengeInput) (store.CompletedChallenge, error) {
				committedAssetID = request.Asset.ID
				return store.CompletedChallenge{}, store.ErrPhotoCommitUncertain
			}
			result, err := svc.CompletePhotoChallenge(context.Background(), in)
			if (err != nil) != tc.wantError || !tc.wantError && result.Balance != 7 {
				t.Fatalf("result=%+v error=%v", result, err)
			}
			if len(storage.objects) != tc.wantObjects {
				t.Fatalf("objects=%d, want %d", len(storage.objects), tc.wantObjects)
			}
			if tc.lookupError != nil && !strings.Contains(logs.String(), "reconciliation") {
				t.Fatalf("missing reconciliation log: %s", logs.String())
			}
		})
	}
}

func TestPhotoCompletionLogsFailedCleanup(t *testing.T) {
	svc, repo, storage, in, logs := photoServiceFixture(t)
	storage.failDelete = true
	repo.commit = func(context.Context, store.CompletePhotoChallengeInput) (store.CompletedChallenge, error) {
		return store.CompletedChallenge{}, errors.New("database unavailable")
	}
	if _, err := svc.CompletePhotoChallenge(context.Background(), in); err == nil {
		t.Fatal("expected failure")
	}
	if len(storage.objects) != 2 || !strings.Contains(logs.String(), "orphan reconciliation required") {
		t.Fatalf("objects=%d logs=%s", len(storage.objects), logs.String())
	}
}
