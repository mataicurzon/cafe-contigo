package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"
	"mime"
	"os"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mataicurzon/cafe-contigo/internal/assetstorage"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

var (
	ErrPhotoEmpty        = errors.New("photo is empty")
	ErrPhotoTooLarge     = errors.New("photo exceeds upload limit")
	ErrPhotoUnsupported  = errors.New("photo must be JPEG, PNG, or WebP")
	ErrPhotoInvalid      = errors.New("photo is malformed")
	ErrPhotoMIMEMismatch = errors.New("declared photo content type does not match its bytes")
	ErrPhotoDimensions   = errors.New("photo dimensions exceed safe limit")
)

const (
	previewLongEdge = 1280
	previewMaxBytes = 1_000_000
	maxPhotoPixels  = 60_000_000
	maxPhotoAxis    = 20_000
)

type PhotoInput struct {
	Body         io.Reader
	Filename     string
	DeclaredType string
	MaxBytes     int64
}

// PreparedPhoto owns a temporary original file. Call Close after the caller
// has stored or rejected both renditions. Original and Preview begin at offset 0.
type PreparedPhoto struct {
	Original         io.ReadSeeker
	Preview          io.ReadSeeker
	OriginalFilename string
	ContentType      string
	OriginalInfo     assetstorage.ObjectInfo
	PreviewInfo      assetstorage.ObjectInfo
	PreviewType      string
	temp             *os.File
}

func (p *PreparedPhoto) Close() error {
	if p == nil || p.temp == nil {
		return nil
	}
	name := p.temp.Name()
	err := errors.Join(p.temp.Close(), os.Remove(name))
	p.temp = nil
	return err
}

func (s *AssetService) PreparePhoto(ctx context.Context, in PhotoInput) (*PreparedPhoto, error) {
	if s == nil {
		return nil, errors.New("asset service is not configured")
	}
	in.MaxBytes = s.maxUploadBytes
	return PreparePhoto(ctx, in)
}

// PreparePhoto verifies the actual image bytes and makes a bounded JPEG
// preview. The endpoint still owns the whole-request multipart byte limit.
func PreparePhoto(ctx context.Context, in PhotoInput) (_ *PreparedPhoto, resultErr error) {
	if in.Body == nil || in.MaxBytes < 1 || in.MaxBytes == math.MaxInt64 {
		return nil, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	temp, err := os.CreateTemp("", "cafe-photo-*")
	if err != nil {
		return nil, fmt.Errorf("stage photo: %w", err)
	}
	result := &PreparedPhoto{temp: temp}
	defer func() {
		if resultErr != nil {
			_ = result.Close()
		}
	}()
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(temp, hash), io.LimitReader(&photoContextReader{ctx: ctx, reader: in.Body}, in.MaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read photo: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, ErrPhotoEmpty
	}
	if n > in.MaxBytes {
		return nil, ErrPhotoTooLarge
	}
	result.OriginalInfo = assetstorage.ObjectInfo{Size: n, SHA256: [sha256.Size]byte(hash.Sum(nil))}
	if _, err := temp.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("rewind photo: %w", err)
	}
	var signature [12]byte
	if _, err := io.ReadFull(temp, signature[:]); err != nil {
		return nil, ErrPhotoInvalid
	}
	contentType := imageType(signature[:])
	if contentType == "" {
		return nil, ErrPhotoUnsupported
	}
	if in.DeclaredType != "" {
		declared, _, err := mime.ParseMediaType(in.DeclaredType)
		if err != nil || declared != contentType && declared != "application/octet-stream" {
			return nil, ErrPhotoMIMEMismatch
		}
	}
	if _, err := temp.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("rewind photo: %w", err)
	}
	config, format, err := image.DecodeConfig(temp)
	if err != nil || mimeForImageFormat(format) != contentType {
		return nil, ErrPhotoInvalid
	}
	if config.Width < 1 || config.Height < 1 || config.Width > maxPhotoAxis || config.Height > maxPhotoAxis ||
		int64(config.Width)*int64(config.Height) > maxPhotoPixels {
		return nil, ErrPhotoDimensions
	}
	orientation := 1
	if contentType == "image/jpeg" {
		if _, err := temp.Seek(0, io.SeekStart); err != nil {
			return nil, fmt.Errorf("rewind photo: %w", err)
		}
		orientation = jpegOrientation(temp)
	}
	if _, err := temp.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("rewind photo: %w", err)
	}
	decoded, decodedFormat, err := image.Decode(temp)
	if err != nil || mimeForImageFormat(decodedFormat) != contentType || decoded.Bounds().Dx() != config.Width || decoded.Bounds().Dy() != config.Height {
		return nil, ErrPhotoInvalid
	}
	preview, err := encodePreview(ctx, decoded, orientation)
	if err != nil {
		return nil, err
	}
	result.Preview = bytes.NewReader(preview)
	result.PreviewInfo = assetstorage.ObjectInfo{Size: int64(len(preview)), SHA256: sha256.Sum256(preview)}
	result.PreviewType = "image/jpeg"
	result.ContentType = contentType
	result.OriginalFilename = metadataFilename(in.Filename)
	if _, err := temp.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("rewind photo: %w", err)
	}
	result.Original = temp
	return result, nil
}

func imageType(header []byte) string {
	switch {
	case len(header) >= 3 && bytes.Equal(header[:3], []byte{0xff, 0xd8, 0xff}):
		return "image/jpeg"
	case len(header) >= 8 && bytes.Equal(header[:8], []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case len(header) >= 12 && string(header[:4]) == "RIFF" && string(header[8:12]) == "WEBP":
		return "image/webp"
	default:
		return ""
	}
}

func mimeForImageFormat(format string) string {
	switch strings.ToLower(format) {
	case "jpeg":
		return "image/jpeg"
	case "png":
		return "image/png"
	case "webp":
		return "image/webp"
	default:
		return ""
	}
}

func metadataFilename(value string) string {
	value = path.Base(strings.ReplaceAll(value, "\\", "/"))
	value = strings.ToValidUTF8(value, "")
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '/' || r == '\\' {
			return -1
		}
		return r
	}, value)
	value = strings.TrimSpace(value)
	if value == "" || value == "." || value == ".." {
		return "photo"
	}
	for len(value) > 255 {
		_, size := utf8.DecodeLastRuneInString(value)
		value = value[:len(value)-size]
	}
	return value
}

func encodePreview(ctx context.Context, source image.Image, orientation int) ([]byte, error) {
	width, height := source.Bounds().Dx(), source.Bounds().Dy()
	longEdge := max(width, height)
	for _, edge := range []int{previewLongEdge, 1024, 800, 640} {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if edge > longEdge {
			edge = longEdge
		}
		w := max(1, int(math.Round(float64(width)*float64(edge)/float64(longEdge))))
		h := max(1, int(math.Round(float64(height)*float64(edge)/float64(longEdge))))
		thumb := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				thumb.Set(x, y, color.White)
			}
		}
		draw.ApproxBiLinear.Scale(thumb, thumb.Bounds(), source, source.Bounds(), draw.Over, nil)
		thumb = orientPreview(thumb, orientation)
		for _, quality := range []int{80, 68, 55, 42} {
			var output bytes.Buffer
			if err := jpeg.Encode(&output, thumb, &jpeg.Options{Quality: quality}); err != nil {
				return nil, fmt.Errorf("encode preview: %w", err)
			}
			if output.Len() <= previewMaxBytes {
				return output.Bytes(), nil
			}
		}
	}
	return nil, ErrPhotoDimensions
}

func orientPreview(src *image.RGBA, orientation int) *image.RGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if orientation == 1 {
		return src
	}
	dw, dh := w, h
	if orientation >= 5 && orientation <= 8 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx, dy := x, y
			switch orientation {
			case 2:
				dx = w - 1 - x
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dy = h - 1 - y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			dst.Set(dx, dy, src.At(x, y))
		}
	}
	return dst
}

type photoContextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r *photoContextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}
