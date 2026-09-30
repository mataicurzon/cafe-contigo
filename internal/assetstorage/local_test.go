package assetstorage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const (
	testTenant  = "10000000-0000-0000-0000-000000000001"
	testSession = "10000000-0000-0000-0000-000000000002"
	testAsset   = "10000000-0000-0000-0000-000000000003"
)

func testKeys(t *testing.T) AssetKeys {
	t.Helper()
	keys, err := KeysForAsset(testTenant, testSession, testAsset)
	if err != nil {
		t.Fatal(err)
	}
	return keys
}

func TestAssetKeys(t *testing.T) {
	first, err := NewAssetID()
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewAssetID()
	if err != nil {
		t.Fatal(err)
	}
	if first == second || !uuidPattern.MatchString(first) || first[14] != '4' {
		t.Fatalf("generated asset IDs: %q, %q", first, second)
	}
	keys, err := KeysForAsset(testTenant, testSession, first)
	if err != nil || !validKey(keys.Original) || !validKey(keys.Preview) || keys.Original == keys.Preview {
		t.Fatalf("generated keys: %+v, %v", keys, err)
	}
	if _, err := KeysForAsset("../"+testTenant, testSession, first); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("unsafe UUID accepted: %v", err)
	}
}

func TestLocalWriteReadVerifyAndReopen(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "assets")
	storage, err := NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	keys := testKeys(t)
	data := bytes.Repeat([]byte("photo bytes"), 200_000)
	info, err := storage.Put(ctx, keys.Original, bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if info.Size != int64(len(data)) || info.SHA256 != sha256.Sum256(data) {
		t.Fatalf("stored object info: %+v", info)
	}
	if err := Verify(ctx, storage, keys.Original, info); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.Put(ctx, keys.Original, strings.NewReader("replacement"), 100); !errors.Is(err, ErrExists) {
		t.Fatalf("duplicate object write: %v", err)
	}
	if err := storage.Close(); err != nil {
		t.Fatal(err)
	}
	storage, err = NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	reader, err := storage.Open(ctx, keys.Original)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(reader)
	reader.Close()
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("reopened object: %d bytes, %v", len(got), err)
	}
	file, err := os.Stat(filepath.Join(dir, filename(keys.Original)))
	if err != nil || file.Mode().Perm()&0077 != 0 {
		t.Fatalf("private object permissions: %v, %v", file, err)
	}
	root, err := os.Stat(dir)
	if err != nil || root.Mode().Perm()&0077 != 0 {
		t.Fatalf("private root permissions: %v, %v", root, err)
	}
	if err := os.WriteFile(filepath.Join(dir, filename(keys.Original)), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Verify(ctx, storage, keys.Original, info); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("corrupt object verification: %v", err)
	}
	if err := storage.Delete(ctx, keys.Original); err != nil {
		t.Fatal(err)
	}
	if err := storage.Delete(ctx, keys.Original); err != nil {
		t.Fatalf("repeat delete: %v", err)
	}
	if _, err := storage.Open(ctx, keys.Original); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing object read: %v", err)
	}
}

type failingReader struct{ read bool }

func (r *failingReader) Read(p []byte) (int, error) {
	if r.read {
		return 0, errors.New("source disconnected")
	}
	r.read = true
	return copy(p, []byte("partial")), nil
}

type cancelAfterRead struct {
	cancel context.CancelFunc
	read   bool
}

func (r *cancelAfterRead) Read(p []byte) (int, error) {
	if !r.read {
		r.read = true
		r.cancel()
		return copy(p, []byte("partial")), nil
	}
	return copy(p, []byte("more")), nil
}

func TestLocalRejectsIncompleteWrites(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	storage, err := NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	key := testKeys(t).Original
	for _, test := range []struct {
		name   string
		reader io.Reader
		limit  int64
		want   error
	}{
		{"over limit", strings.NewReader("123456"), 5, ErrTooLarge},
		{"empty", strings.NewReader(""), 5, ErrEmpty},
		{"source error", &failingReader{}, 20, ErrInterrupted},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := storage.Put(ctx, key, test.reader, test.limit)
			if err == nil || test.want != nil && !errors.Is(err, test.want) {
				t.Fatalf("Put error = %v, want %v", err, test.want)
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 0 {
				t.Fatalf("failed write left files: %v, %v", entries, err)
			}
		})
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := storage.Put(cancelled, key, strings.NewReader("data"), 10); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled Put: %v", err)
	}
	interruptCtx, interrupt := context.WithCancel(ctx)
	if _, err := storage.Put(interruptCtx, key, &cancelAfterRead{cancel: interrupt}, 20); !errors.Is(err, context.Canceled) || !errors.Is(err, ErrInterrupted) {
		t.Fatalf("interrupted Put: %v", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("interrupted write left files: %v, %v", entries, err)
	}
	if _, err := storage.Put(ctx, key, strings.NewReader("12345"), 5); err != nil {
		t.Fatalf("exact-limit Put: %v", err)
	}
}

func TestLocalRejectsUnsafeKeysAndSymlinks(t *testing.T) {
	ctx := context.Background()
	parent := t.TempDir()
	dir := filepath.Join(parent, "assets")
	storage, err := NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	for _, key := range []string{
		"../outside", "/absolute", "tenants/../assets", "tenants\\outside",
		"", strings.ToUpper(testKeys(t).Original), testKeys(t).Original + "/extra",
	} {
		if _, err := storage.Put(ctx, key, strings.NewReader("x"), 10); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("unsafe Put key %q: %v", key, err)
		}
		if _, err := storage.Open(ctx, key); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("unsafe Open key %q: %v", key, err)
		}
		if err := storage.Delete(ctx, key); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("unsafe Delete key %q: %v", key, err)
		}
	}
	key := testKeys(t).Original
	outside := filepath.Join(parent, "outside")
	if err := os.WriteFile(outside, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, filename(key))); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.Open(ctx, key); err == nil || strings.Contains(err.Error(), dir) || strings.Contains(err.Error(), filename(key)) {
		t.Fatalf("symlink read error exposed a path or succeeded: %v", err)
	}
	if _, err := storage.Put(ctx, key, strings.NewReader("replacement"), 20); !errors.Is(err, ErrExists) {
		t.Fatalf("symlink target replaced: %v", err)
	}
	if err := storage.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(outside); err != nil || string(data) != "private" {
		t.Fatalf("outside file changed: %q, %v", data, err)
	}
	link := filepath.Join(parent, "root-link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	if _, err := NewLocal(link); err == nil {
		t.Fatal("symlink root accepted")
	}
}

func TestLocalConcurrentPutIsCreateOnly(t *testing.T) {
	storage, err := NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	key := testKeys(t).Original
	const writers = 12
	var wg sync.WaitGroup
	results := make(chan error, writers)
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := storage.Put(context.Background(), key, strings.NewReader("same bytes"), 20)
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		} else if !errors.Is(err, ErrExists) {
			t.Errorf("unexpected concurrent Put error: %v", err)
		}
	}
	if successes != 1 {
		t.Fatalf("successful writes = %d, want 1", successes)
	}
	if err := Verify(context.Background(), storage, key, ObjectInfo{
		Size: 10, SHA256: sha256.Sum256([]byte("same bytes")),
	}); err != nil {
		t.Fatal(err)
	}
}
