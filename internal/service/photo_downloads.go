package service

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"time"
	"unicode"
)

const (
	maxPhotoArchiveEntries = 5000
	maxPhotoArchiveBytes   = 8 << 30
)

var ErrPhotoArchiveTooLarge = errors.New("photo archive exceeds export limit")

type PhotoArchiveSelection struct {
	AssetIDs []string
	All      bool
}

type PhotoArchiveFeed interface {
	ListPhotos(context.Context, AssetViewer, PhotoFeedOptions) (PhotoFeedPage, error)
}

type PhotoArchiveAssets interface {
	OpenGalleryAsset(context.Context, AssetViewer, string) (AssetRead, error)
	OpenGalleryAssetForStream(context.Context, AssetViewer, string) (AssetRead, error)
}

type PhotoDownloadService struct {
	feed   PhotoArchiveFeed
	assets PhotoArchiveAssets
}

func NewPhotoDownloadService(feed PhotoArchiveFeed, assets PhotoArchiveAssets) *PhotoDownloadService {
	return &PhotoDownloadService{feed: feed, assets: assets}
}

type photoArchiveEntry struct {
	assetID, name, contentType string
	size                       int64
	digest                     [sha256.Size]byte
}

// PreparedPhotoArchive contains only private server-side data. An HTTP handler
// may set ZIP headers only after PreparePhotoArchive succeeds.
type PreparedPhotoArchive struct {
	entries []photoArchiveEntry
}

func (s *PhotoDownloadService) PreparePhotoArchive(ctx context.Context, viewer AssetViewer, selection PhotoArchiveSelection) (PreparedPhotoArchive, error) {
	var archive PreparedPhotoArchive
	if s == nil || s.feed == nil || s.assets == nil {
		return archive, errors.New("photo downloads are not configured")
	}
	if viewer.Admin == (viewer.ParticipantID != "") {
		return archive, ErrNotFound
	}
	if err := validateSessionID(viewer.SessionID); err != nil {
		return archive, err
	}
	if selection.All && len(selection.AssetIDs) != 0 {
		return archive, invalidInput("choose assetIDs or all")
	}
	var ids []string
	if selection.All {
		cursor := ""
		seenCursors := map[string]bool{"": true}
		for {
			page, err := s.feed.ListPhotos(ctx, viewer, PhotoFeedOptions{Limit: 100, Cursor: cursor})
			if err != nil {
				return archive, fmt.Errorf("list authorized photos: %w", err)
			}
			for _, item := range page.Items {
				ids = append(ids, item.AssetID)
				if len(ids) > maxPhotoArchiveEntries {
					return archive, ErrPhotoArchiveTooLarge
				}
			}
			if page.NextCursor == nil {
				break
			}
			if len(page.Items) == 0 {
				return archive, errors.New("photo feed returned an empty continuing page")
			}
			if seenCursors[*page.NextCursor] {
				return archive, errors.New("photo feed cursor did not advance")
			}
			cursor = *page.NextCursor
			seenCursors[cursor] = true
		}
	} else {
		seen := make(map[string]bool, len(selection.AssetIDs))
		for _, id := range selection.AssetIDs {
			if err := validateSessionID(id); err != nil {
				return archive, invalidInput("assetIDs must contain UUIDs")
			}
			if !seen[id] {
				ids = append(ids, id)
				seen[id] = true
				if len(ids) > maxPhotoArchiveEntries {
					return archive, ErrPhotoArchiveTooLarge
				}
			}
		}
		if len(ids) == 0 {
			// Even an empty export must belong to an authorized, existing session.
			if _, err := s.feed.ListPhotos(ctx, viewer, PhotoFeedOptions{Limit: 1}); err != nil {
				return archive, fmt.Errorf("check photo session: %w", err)
			}
		}
	}
	archive.entries = make([]photoArchiveEntry, 0, len(ids))
	var total int64
	for i, id := range ids {
		read, err := s.assets.OpenGalleryAsset(ctx, viewer, id)
		if err != nil {
			return PreparedPhotoArchive{}, fmt.Errorf("prepare photo %s: %w", id, err)
		}
		if read.Size < 1 || len(read.SHA256) != sha256.Size || read.Body == nil || !supportedArchiveType(read.ContentType) {
			if read.Body != nil {
				_ = read.Body.Close()
			}
			return PreparedPhotoArchive{}, errors.New("photo metadata is incomplete")
		}
		if err := read.Body.Close(); err != nil {
			return PreparedPhotoArchive{}, fmt.Errorf("close photo preflight: %w", err)
		}
		if read.Size > maxPhotoArchiveBytes-total {
			return PreparedPhotoArchive{}, ErrPhotoArchiveTooLarge
		}
		total += read.Size
		var digest [sha256.Size]byte
		copy(digest[:], read.SHA256)
		archive.entries = append(archive.entries, photoArchiveEntry{
			assetID: id, name: archiveEntryName(i+1, read.Filename, read.ContentType),
			contentType: read.ContentType, size: read.Size, digest: digest,
		})
	}
	return archive, nil
}

// WritePhotoArchive writes no final ZIP directory when any object or output
// fails. The HTTP handler must abort the connection on an error after headers.
func (s *PhotoDownloadService) WritePhotoArchive(ctx context.Context, viewer AssetViewer, prepared PreparedPhotoArchive, destination io.Writer) error {
	if s == nil || s.assets == nil {
		return errors.New("photo downloads are not configured")
	}
	writer := zip.NewWriter(destination)
	for _, entry := range prepared.entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		read, err := s.assets.OpenGalleryAssetForStream(ctx, viewer, entry.assetID)
		if err != nil {
			return fmt.Errorf("open photo during export: %w", err)
		}
		if read.Body == nil || read.Size != entry.size || read.ContentType != entry.contentType || subtle.ConstantTimeCompare(read.SHA256, entry.digest[:]) != 1 {
			if read.Body != nil {
				_ = read.Body.Close()
			}
			return errors.New("photo changed during export")
		}
		header := &zip.FileHeader{Name: entry.name, Method: zip.Store}
		header.SetModTime(time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC))
		file, err := writer.CreateHeader(header)
		if err != nil {
			_ = read.Body.Close()
			return fmt.Errorf("create zip entry: %w", err)
		}
		hash := sha256.New()
		n, copyErr := io.CopyN(file, io.TeeReader(&archiveContextReader{ctx: ctx, reader: read.Body}, hash), entry.size)
		var extra [1]byte
		var extraN int
		var extraErr error
		if copyErr == nil {
			extraN, extraErr = read.Body.Read(extra[:])
		}
		closeErr := read.Body.Close()
		if copyErr != nil || n != entry.size || extraN != 0 || extraErr != io.EOF || closeErr != nil || subtle.ConstantTimeCompare(hash.Sum(nil), entry.digest[:]) != 1 {
			return fmt.Errorf("photo object changed or transfer failed: copied %d of %d bytes: %v", n, entry.size, errors.Join(copyErr, extraErr, closeErr))
		}
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("complete zip archive: %w", err)
	}
	return nil
}

type archiveContextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r *archiveContextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

func archiveEntryName(index int, filename, contentType string) string {
	filename = path.Base(strings.ReplaceAll(filename, "\\", "/"))
	base := strings.TrimSuffix(filename, path.Ext(filename))
	base = strings.Map(func(r rune) rune {
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_') {
			return r
		}
		return '-'
	}, base)
	for strings.Contains(base, "--") {
		base = strings.ReplaceAll(base, "--", "-")
	}
	base = strings.Trim(base, "-_")
	if len(base) > 80 {
		base = strings.TrimRight(base[:80], "-_")
	}
	if base == "" {
		base = "photo"
	}
	extension := ".jpg"
	if contentType == "image/png" {
		extension = ".png"
	} else if contentType == "image/webp" {
		extension = ".webp"
	}
	return fmt.Sprintf("%06d-%s%s", index, base, extension)
}

func supportedArchiveType(contentType string) bool {
	return contentType == "image/jpeg" || contentType == "image/png" || contentType == "image/webp"
}
