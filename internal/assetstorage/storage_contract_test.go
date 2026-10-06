package assetstorage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestStorageContract(t *testing.T) {
	factories := map[string]func(*testing.T) Store{
		"local": func(t *testing.T) Store {
			storage, err := NewLocal(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { storage.Close() })
			return storage
		},
		"s3": func(t *testing.T) Store { return newTestS3(t) },
	}
	if os.Getenv("TEST_S3_BUCKET") != "" {
		factories["s3-compatible"] = func(t *testing.T) Store {
			storage, err := NewS3(context.Background(), integrationS3Config(t))
			if err != nil {
				t.Fatal(err)
			}
			return storage
		}
	}
	for name, factory := range factories {
		t.Run(name, func(t *testing.T) {
			storage := factory(t)
			ctx := context.Background()
			assetID, err := NewAssetID()
			if err != nil {
				t.Fatal(err)
			}
			keys, err := KeysForAsset(testTenant, testSession, assetID)
			if err != nil {
				t.Fatal(err)
			}
			key := keys.Original
			t.Cleanup(func() {
				if err := storage.Delete(context.Background(), key); err != nil {
					t.Errorf("cleanup: %v", err)
				}
			})
			tempDir := t.TempDir()
			t.Setenv("TMPDIR", tempDir)
			for _, test := range []struct {
				name   string
				source io.Reader
				limit  int64
				want   error
			}{
				{"empty", strings.NewReader(""), 5, ErrEmpty},
				{"too large", strings.NewReader("123456"), 5, ErrTooLarge},
				{"source failure", &failingReader{}, 20, ErrInterrupted},
			} {
				t.Run(test.name, func(t *testing.T) {
					if _, err := storage.Put(ctx, key, test.source, test.limit); !errors.Is(err, test.want) {
						t.Fatalf("Put: %v, want %v", err, test.want)
					}
					if _, err := storage.Open(ctx, key); !errors.Is(err, ErrNotFound) {
						t.Fatalf("failed write published an object: %v", err)
					}
				})
			}
			for _, limit := range []int64{0, -1, math.MaxInt64} {
				if _, err := storage.Put(ctx, key, strings.NewReader("x"), limit); err == nil {
					t.Fatalf("accepted limit %d", limit)
				}
			}
			if _, err := storage.Put(ctx, key, nil, 10); err == nil {
				t.Fatal("accepted nil reader")
			}
			cancelled, cancel := context.WithCancel(ctx)
			cancel()
			if _, err := storage.Put(cancelled, key, strings.NewReader("x"), 10); !errors.Is(err, context.Canceled) {
				t.Fatalf("cancelled Put: %v", err)
			}
			if _, err := storage.Open(cancelled, key); !errors.Is(err, context.Canceled) {
				t.Fatalf("cancelled Open: %v", err)
			}
			if err := storage.Delete(cancelled, key); !errors.Is(err, context.Canceled) {
				t.Fatalf("cancelled Delete: %v", err)
			}
			interrupted, interrupt := context.WithCancel(ctx)
			if _, err := storage.Put(interrupted, key, &cancelAfterRead{cancel: interrupt}, 20); !errors.Is(err, context.Canceled) || !errors.Is(err, ErrInterrupted) {
				t.Fatalf("interrupted Put: %v", err)
			}
			for _, key := range []string{"../outside", "/absolute", "", testKeys(t).Original + "/extra"} {
				if _, err := storage.Put(ctx, key, strings.NewReader("x"), 10); !errors.Is(err, ErrInvalidKey) {
					t.Fatalf("unsafe Put: %v", err)
				}
				if _, err := storage.Open(ctx, key); !errors.Is(err, ErrInvalidKey) {
					t.Fatalf("unsafe Open: %v", err)
				}
				if err := storage.Delete(ctx, key); !errors.Is(err, ErrInvalidKey) {
					t.Fatalf("unsafe Delete: %v", err)
				}
			}
			data := bytes.Repeat([]byte("photo"), 200_000)
			info, err := storage.Put(ctx, key, bytes.NewReader(data), int64(len(data)))
			if err != nil || info.Size != int64(len(data)) || info.SHA256 != sha256.Sum256(data) {
				t.Fatalf("write info: %+v, %v", info, err)
			}
			if _, err := storage.Put(ctx, key, strings.NewReader("replacement"), 100); !errors.Is(err, ErrExists) {
				t.Fatalf("duplicate Put: %v", err)
			}
			if err := Verify(ctx, storage, key, info); err != nil {
				t.Fatal(err)
			}
			if name == "s3-compatible" {
				// A fresh adapter has no local files or retained upload state.
				reopened, err := NewS3(ctx, integrationS3Config(t))
				if err != nil {
					t.Fatal(err)
				}
				if err := Verify(ctx, reopened, key, info); err != nil {
					t.Fatalf("fresh adapter lost object: %v", err)
				}
			}
			wrong := info
			wrong.SHA256[0] ^= 1
			if err := Verify(ctx, storage, key, wrong); !errors.Is(err, ErrCorrupt) {
				t.Fatalf("corruption: %v", err)
			}
			if err := storage.Delete(ctx, key); err != nil {
				t.Fatal(err)
			}
			if err := storage.Delete(ctx, key); err != nil {
				t.Fatalf("repeated Delete: %v", err)
			}
			if _, err := storage.Open(ctx, key); !errors.Is(err, ErrNotFound) {
				t.Fatalf("deleted Open: %v", err)
			}
			var wg sync.WaitGroup
			results := make(chan error, 8)
			for range 8 {
				wg.Go(func() {
					_, err := storage.Put(ctx, key, strings.NewReader("winner"), 6)
					results <- err
				})
			}
			wg.Wait()
			close(results)
			successes := 0
			for err := range results {
				if err == nil {
					successes++
				} else if !errors.Is(err, ErrExists) {
					t.Fatal(err)
				}
			}
			if successes != 1 {
				t.Fatalf("concurrent successes = %d", successes)
			}
			if err := Verify(ctx, storage, key, ObjectInfo{Size: 6, SHA256: sha256.Sum256([]byte("winner"))}); err != nil {
				t.Fatal(err)
			}
			if entries, err := os.ReadDir(tempDir); err != nil || len(entries) != 0 {
				t.Fatalf("staging files leaked: %v, %v", entries, err)
			}
		})
	}
}

func integrationS3Config(t *testing.T) S3Config {
	t.Helper()
	var pathStyle bool
	if value := os.Getenv("TEST_S3_USE_PATH_STYLE"); value != "" {
		var err error
		pathStyle, err = strconv.ParseBool(value)
		if err != nil {
			t.Fatal("TEST_S3_USE_PATH_STYLE must be a boolean")
		}
	}
	return S3Config{Bucket: os.Getenv("TEST_S3_BUCKET"), Region: os.Getenv("TEST_S3_REGION"), Endpoint: os.Getenv("TEST_S3_ENDPOINT"), UsePathStyle: pathStyle}
}
