package assetstorage

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// Local stores opaque keys as flat digest filenames beneath a private root.
type Local struct {
	root *os.Root
}

func NewLocal(dir string) (*Local, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("asset storage directory is required")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, &operationError{action: "initialize", cause: err}
	}
	if err := os.MkdirAll(abs, 0700); err != nil {
		return nil, &operationError{action: "initialize", cause: err}
	}
	rootInfo, err := os.Lstat(abs)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("asset storage directory must be a real directory")
	}
	if err := os.Chmod(abs, 0700); err != nil {
		return nil, &operationError{action: "initialize", cause: err}
	}
	root, err := os.OpenRoot(abs)
	if err != nil {
		return nil, &operationError{action: "initialize", cause: err}
	}
	// A write probe catches read-only mounts before the first upload.
	probeName, err := randomTempName()
	if err != nil {
		root.Close()
		return nil, err
	}
	probe, err := root.OpenFile(probeName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		root.Close()
		return nil, &operationError{action: "initialize", cause: err}
	}
	closeErr := probe.Close()
	removeErr := root.Remove(probeName)
	if err := errors.Join(closeErr, removeErr); err != nil {
		root.Close()
		return nil, &operationError{action: "initialize", cause: err}
	}
	return &Local{root: root}, nil
}

func (s *Local) Close() error { return s.root.Close() }

func (s *Local) Put(ctx context.Context, key string, source io.Reader, maxBytes int64) (ObjectInfo, error) {
	if !validKey(key) {
		return ObjectInfo{}, ErrInvalidKey
	}
	if maxBytes < 1 || maxBytes == math.MaxInt64 || source == nil {
		return ObjectInfo{}, errors.New("invalid asset write")
	}
	if err := ctx.Err(); err != nil {
		return ObjectInfo{}, err
	}
	tempName, err := randomTempName()
	if err != nil {
		return ObjectInfo{}, err
	}
	temp, err := s.root.OpenFile(tempName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return ObjectInfo{}, &operationError{action: "write", cause: err}
	}
	defer s.root.Remove(tempName)
	defer temp.Close()
	hasher := sha256.New()
	limited := &io.LimitedReader{R: &contextReader{ctx: ctx, reader: source}, N: maxBytes + 1}
	n, copyErr := io.Copy(io.MultiWriter(temp, hasher), limited)
	if copyErr == nil {
		copyErr = ctx.Err()
	}
	if copyErr != nil {
		return ObjectInfo{}, &operationError{action: "write", cause: errors.Join(ErrInterrupted, copyErr)}
	}
	if n > maxBytes {
		return ObjectInfo{}, ErrTooLarge
	}
	if n == 0 {
		return ObjectInfo{}, ErrEmpty
	}
	if err := temp.Sync(); err != nil {
		return ObjectInfo{}, &operationError{action: "write", cause: err}
	}
	if err := temp.Close(); err != nil {
		return ObjectInfo{}, &operationError{action: "write", cause: err}
	}
	if err := ctx.Err(); err != nil {
		return ObjectInfo{}, err
	}
	finalName := filename(key)
	if err := s.root.Link(tempName, finalName); err != nil {
		if errors.Is(err, os.ErrExist) {
			return ObjectInfo{}, ErrExists
		}
		return ObjectInfo{}, &operationError{action: "publish", cause: err}
	}
	if err := s.root.Remove(tempName); err != nil {
		_ = s.root.Remove(finalName)
		return ObjectInfo{}, &operationError{action: "publish", cause: err}
	}
	// Syncing the directory makes the newly linked name durable across crashes.
	parent, err := s.root.Open(".")
	if err != nil {
		_ = s.root.Remove(finalName)
		return ObjectInfo{}, &operationError{action: "publish", cause: err}
	}
	syncErr := parent.Sync()
	closeErr := parent.Close()
	if err := errors.Join(syncErr, closeErr); err != nil {
		_ = s.root.Remove(finalName)
		return ObjectInfo{}, &operationError{action: "publish", cause: err}
	}
	return ObjectInfo{Size: n, SHA256: [sha256.Size]byte(hasher.Sum(nil))}, nil
}

func (s *Local) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	if !validKey(key) {
		return nil, ErrInvalidKey
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	file, err := s.root.Open(filename(key))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, &operationError{action: "read", cause: err}
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		file.Close()
		if err != nil {
			return nil, &operationError{action: "read", cause: err}
		}
		return nil, ErrCorrupt
	}
	return file, nil
}

func (s *Local) Delete(ctx context.Context, key string) error {
	if !validKey(key) {
		return ErrInvalidKey
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	err := s.root.Remove(filename(key))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return &operationError{action: "delete", cause: err}
	}
	return nil
}

func filename(key string) string {
	digest := sha256.Sum256([]byte(key))
	return hex.EncodeToString(digest[:])
}

func randomTempName() (string, error) {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	return ".tmp-" + hex.EncodeToString(random[:]), nil
}
