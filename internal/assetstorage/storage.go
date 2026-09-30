package assetstorage

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
)

var (
	ErrInvalidKey  = errors.New("invalid asset storage key")
	ErrNotFound    = errors.New("asset object not found")
	ErrExists      = errors.New("asset object already exists")
	ErrTooLarge    = errors.New("asset object exceeds size limit")
	ErrEmpty       = errors.New("asset object is empty")
	ErrCorrupt     = errors.New("asset object failed integrity check")
	ErrInterrupted = errors.New("asset write interrupted")
)

// operationError keeps an internal cause available through errors.Unwrap while
// presenting path-free text to callers.
type operationError struct {
	action string
	cause  error
}

func (e *operationError) Error() string { return "asset storage " + e.action + " failed" }
func (e *operationError) Unwrap() error { return e.cause }

type ObjectInfo struct {
	Size   int64
	SHA256 [sha256.Size]byte
}

// Store owns private bytes, not asset metadata or access decisions.
// Put publishes a complete object once and never replaces an existing key.
type Store interface {
	Put(context.Context, string, io.Reader, int64) (ObjectInfo, error)
	Open(context.Context, string) (io.ReadCloser, error)
	Delete(context.Context, string) error
}

type AssetKeys struct {
	Original string
	Preview  string
}

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var keyPattern = regexp.MustCompile(`^tenants/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/sessions/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/assets/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/(original|preview)$`)

// NewAssetID returns a random UUID for use before storing either rendition.
func NewAssetID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		raw[0:4], raw[4:6], raw[6:8], raw[8:10], raw[10:16]), nil
}

func KeysForAsset(tenantID, sessionID, assetID string) (AssetKeys, error) {
	if !uuidPattern.MatchString(tenantID) || !uuidPattern.MatchString(sessionID) || !uuidPattern.MatchString(assetID) {
		return AssetKeys{}, ErrInvalidKey
	}
	base := "tenants/" + tenantID + "/sessions/" + sessionID + "/assets/" + assetID + "/"
	return AssetKeys{Original: base + "original", Preview: base + "preview"}, nil
}

func validKey(key string) bool { return keyPattern.MatchString(key) }

// Verify reads an object and compares it with its database metadata.
func Verify(ctx context.Context, storage Store, key string, expected ObjectInfo) error {
	if expected.Size < 1 || expected.Size == math.MaxInt64 {
		return ErrCorrupt
	}
	reader, err := storage.Open(ctx, key)
	if err != nil {
		return err
	}
	defer reader.Close()
	hasher := sha256.New()
	n, err := io.Copy(hasher, io.LimitReader(&contextReader{ctx: ctx, reader: reader}, expected.Size+1))
	if err != nil {
		return &operationError{action: "verify", cause: err}
	}
	if n != expected.Size || [sha256.Size]byte(hasher.Sum(nil)) != expected.SHA256 {
		return ErrCorrupt
	}
	return nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r *contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}
