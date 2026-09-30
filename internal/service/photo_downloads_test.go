package service

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
)

type archiveFeedStub struct {
	ids   []string
	calls int
}

func (s *archiveFeedStub) ListPhotos(_ context.Context, _ AssetViewer, options PhotoFeedOptions) (PhotoFeedPage, error) {
	s.calls++
	start := 0
	if options.Cursor != "" {
		_, _ = fmt.Sscan(options.Cursor, &start)
	}
	end := start + int(options.Limit)
	if end > len(s.ids) {
		end = len(s.ids)
	}
	page := PhotoFeedPage{Items: make([]PhotoFeedItem, 0, end-start)}
	for _, id := range s.ids[start:end] {
		page.Items = append(page.Items, PhotoFeedItem{AssetID: id})
	}
	if end < len(s.ids) {
		cursor := fmt.Sprint(end)
		page.NextCursor = &cursor
	}
	return page, nil
}

type archiveAssetsStub struct {
	bytes        map[string][]byte
	filename     string
	preflight    error
	streamFail   bool
	streamCalls  int
	sizeOverride int64
}

func (s *archiveAssetsStub) OpenGalleryAsset(_ context.Context, _ AssetViewer, id string) (AssetRead, error) {
	if s.preflight != nil {
		return AssetRead{}, s.preflight
	}
	return s.read(id, false)
}

func (s *archiveAssetsStub) OpenGalleryAssetForStream(_ context.Context, _ AssetViewer, id string) (AssetRead, error) {
	s.streamCalls++
	return s.read(id, s.streamFail)
}

func (s *archiveAssetsStub) read(id string, corrupt bool) (AssetRead, error) {
	data, ok := s.bytes[id]
	if !ok {
		return AssetRead{}, ErrNotFound
	}
	actual := data
	if corrupt {
		actual = []byte("corrupt data")
	}
	digest := sha256.Sum256(data)
	size := int64(len(data))
	if s.sizeOverride > 0 {
		size = s.sizeOverride
	}
	return AssetRead{Body: io.NopCloser(bytes.NewReader(actual)), ContentType: "image/png", Filename: s.filename, Size: size, SHA256: digest[:]}, nil
}

func archiveID(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }

func TestPhotoArchiveSelectionAndSafeNames(t *testing.T) {
	first, second := archiveID(1), archiveID(2)
	feed := &archiveFeedStub{ids: []string{first, second}}
	assets := &archiveAssetsStub{bytes: map[string][]byte{first: []byte("first"), second: []byte("second")}, filename: "../../cat\r\nX-Evil:.png"}
	service := NewPhotoDownloadService(feed, assets)
	viewer := AssetViewer{TenantID: testTenant, SessionID: testSession, ParticipantID: testOwner}
	prepared, err := service.PreparePhotoArchive(context.Background(), viewer, PhotoArchiveSelection{AssetIDs: []string{second, first, second}})
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := service.WritePhotoArchive(context.Background(), viewer, prepared, &output); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(output.Bytes()), int64(output.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if len(archive.File) != 2 || archive.File[0].Name != "000001-cat-X-Evil.png" || archive.File[1].Name != "000002-cat-X-Evil.png" {
		t.Fatalf("unsafe or colliding names: %+v", archive.File)
	}
	for i, want := range []string{"second", "first"} {
		body, err := archive.File[i].Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(body)
		_ = body.Close()
		if err != nil || string(content) != want {
			t.Fatalf("entry %d = %q, %v", i, content, err)
		}
	}
	if feed.calls != 0 || assets.streamCalls != 2 {
		t.Fatalf("unexpected work: feed=%d streams=%d", feed.calls, assets.streamCalls)
	}
}

func TestPhotoArchiveEmptyAndLargeStream(t *testing.T) {
	viewer := AssetViewer{TenantID: testTenant, SessionID: testSession, Admin: true}
	empty := NewPhotoDownloadService(&archiveFeedStub{}, &archiveAssetsStub{bytes: map[string][]byte{}})
	prepared, err := empty.PreparePhotoArchive(context.Background(), viewer, PhotoArchiveSelection{All: true})
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := empty.WritePhotoArchive(context.Background(), viewer, prepared, &output); err != nil {
		t.Fatal(err)
	}
	if archive, err := zip.NewReader(bytes.NewReader(output.Bytes()), int64(output.Len())); err != nil || len(archive.File) != 0 {
		t.Fatalf("empty zip: %v %+v", err, archive)
	}
	feed := &archiveFeedStub{}
	assets := &archiveAssetsStub{bytes: make(map[string][]byte), filename: "photo.png"}
	for i := 1; i <= 205; i++ {
		id := archiveID(i)
		feed.ids = append(feed.ids, id)
		assets.bytes[id] = []byte(strings.Repeat("x", 64*1024))
	}
	service := NewPhotoDownloadService(feed, assets)
	prepared, err = service.PreparePhotoArchive(context.Background(), viewer, PhotoArchiveSelection{All: true})
	if err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := service.WritePhotoArchive(context.Background(), viewer, prepared, countingWriter{&count}); err != nil {
		t.Fatal(err)
	}
	if count < 205*64*1024 || assets.streamCalls != 205 || feed.calls != 3 {
		t.Fatalf("large stream: bytes=%d streams=%d pages=%d", count, assets.streamCalls, feed.calls)
	}
}

type countingWriter struct{ count *int64 }

func (w countingWriter) Write(data []byte) (int, error) {
	*w.count += int64(len(data))
	return len(data), nil
}

func TestPhotoArchivePreflightAndStreamFailures(t *testing.T) {
	id := archiveID(1)
	viewer := AssetViewer{TenantID: testTenant, SessionID: testSession, Admin: true}
	assets := &archiveAssetsStub{bytes: map[string][]byte{id: []byte("original")}, filename: "photo.png", preflight: errors.New("missing object")}
	service := NewPhotoDownloadService(&archiveFeedStub{ids: []string{id}}, assets)
	if _, err := service.PreparePhotoArchive(context.Background(), viewer, PhotoArchiveSelection{All: true}); err == nil || assets.streamCalls != 0 {
		t.Fatalf("preflight did not stop export: %v", err)
	}
	assets.preflight = nil
	prepared, err := service.PreparePhotoArchive(context.Background(), viewer, PhotoArchiveSelection{All: true})
	if err != nil {
		t.Fatal(err)
	}
	assets.streamFail = true
	var output bytes.Buffer
	if err := service.WritePhotoArchive(context.Background(), viewer, prepared, &output); err == nil {
		t.Fatal("corrupt stream completed successfully")
	}
	if _, err := zip.NewReader(bytes.NewReader(output.Bytes()), int64(output.Len())); err == nil {
		t.Fatal("partial archive has a valid end directory")
	}
}

func TestPhotoArchiveLimitsAndInvalidIDs(t *testing.T) {
	viewer := AssetViewer{TenantID: testTenant, SessionID: testSession, Admin: true}
	feed := &archiveFeedStub{}
	assets := &archiveAssetsStub{bytes: map[string][]byte{}}
	service := NewPhotoDownloadService(feed, assets)
	if _, err := service.PreparePhotoArchive(context.Background(), viewer, PhotoArchiveSelection{AssetIDs: []string{"../menu"}}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("invalid ID: %v", err)
	}
	for i := 1; i <= maxPhotoArchiveEntries+1; i++ {
		feed.ids = append(feed.ids, archiveID(i))
	}
	if _, err := service.PreparePhotoArchive(context.Background(), viewer, PhotoArchiveSelection{All: true}); !errors.Is(err, ErrPhotoArchiveTooLarge) {
		t.Fatalf("count limit: %v", err)
	}
	first, second := archiveID(1), archiveID(2)
	assets.bytes[first], assets.bytes[second] = []byte("x"), []byte("y")
	assets.sizeOverride = 5 << 30
	if _, err := service.PreparePhotoArchive(context.Background(), viewer, PhotoArchiveSelection{AssetIDs: []string{first, second}}); !errors.Is(err, ErrPhotoArchiveTooLarge) {
		t.Fatalf("byte limit: %v", err)
	}
}
