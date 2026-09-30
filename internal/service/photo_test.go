package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"testing"
)

func photoJPEG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 80, A: 255})
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func photoPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	img.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 0})
	img.SetNRGBA(1, 0, color.NRGBA{R: 20, G: 40, B: 60, A: 255})
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func photoWebP(t *testing.T) []byte {
	t.Helper()
	// A 3x2 image encoded by Pillow; keeping the bytes here avoids a runtime
	// dependency on a WebP encoder in the Go test suite.
	data, err := base64.StdEncoding.DecodeString("UklGRj4AAABXRUJQVlA4IDIAAAAwAQCdASoDAAIAAUAmJaAAA3AA/vAb3//87B/96P/THsl//+/aX/9+0v/79pf6hAAAAA==")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestPreparePhotoFormatsAndPreview(t *testing.T) {
	for _, tc := range []struct {
		name, mime            string
		data                  []byte
		wantWidth, wantHeight int
	}{
		{"jpeg", "image/jpeg", photoJPEG(t, 1600, 800), 1280, 640},
		{"png", "image/png", photoPNG(t), 2, 1},
		{"webp", "image/webp", photoWebP(t), 3, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prepared, err := PreparePhoto(context.Background(), PhotoInput{Body: bytes.NewReader(tc.data), Filename: "wrong.txt", DeclaredType: tc.mime, MaxBytes: 40_000_000})
			if err != nil {
				t.Fatal(err)
			}
			defer prepared.Close()
			if prepared.ContentType != tc.mime || prepared.PreviewType != "image/jpeg" || prepared.OriginalFilename != "wrong.txt" {
				t.Fatalf("metadata: %+v", prepared)
			}
			if prepared.OriginalInfo.Size != int64(len(tc.data)) || prepared.PreviewInfo.Size < 1 || prepared.PreviewInfo.Size > previewMaxBytes {
				t.Fatalf("sizes: original=%d preview=%d", prepared.OriginalInfo.Size, prepared.PreviewInfo.Size)
			}
			original, err := io.ReadAll(prepared.Original)
			if err != nil || !bytes.Equal(original, tc.data) {
				t.Fatalf("original changed: %v", err)
			}
			preview, _, err := image.DecodeConfig(prepared.Preview)
			if err != nil || preview.Width != tc.wantWidth || preview.Height != tc.wantHeight {
				t.Fatalf("preview dimensions: %+v, %v", preview, err)
			}
		})
	}
}

func TestPreparePhotoRejectsInvalidInputsAndCleansUp(t *testing.T) {
	jpegBytes := photoJPEG(t, 2, 2)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	for _, tc := range []struct {
		name     string
		data     []byte
		declared string
		max      int64
		want     error
	}{
		{"empty", nil, "", 100, ErrPhotoEmpty},
		{"too large", jpegBytes, "", int64(len(jpegBytes) - 1), ErrPhotoTooLarge},
		{"unsupported", []byte("hello world!"), "", 100, ErrPhotoUnsupported},
		{"truncated", jpegBytes[:20], "", 100, ErrPhotoInvalid},
		{"mime spoof", jpegBytes, "image/png", 100_000, ErrPhotoMIMEMismatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prepared, err := PreparePhoto(context.Background(), PhotoInput{Body: bytes.NewReader(tc.data), DeclaredType: tc.declared, MaxBytes: tc.max})
			if prepared != nil || !errors.Is(err, tc.want) {
				t.Fatalf("prepared=%v err=%v, want %v", prepared, err, tc.want)
			}
			entries, err := os.ReadDir(tmp)
			if err != nil || len(entries) != 0 {
				t.Fatalf("temporary files remain: %v, %v", entries, err)
			}
		})
	}
}

func TestPreparePhotoAcceptsExactLimit(t *testing.T) {
	jpegBytes := photoJPEG(t, 2, 2)
	prepared, err := PreparePhoto(context.Background(), PhotoInput{Body: bytes.NewReader(jpegBytes), MaxBytes: int64(len(jpegBytes))})
	if err != nil {
		t.Fatal(err)
	}
	name := prepared.temp.Name()
	if err := prepared.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(name); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temp file still exists: %v", err)
	}
}

func TestAssetServiceUsesConfiguredUploadLimit(t *testing.T) {
	data := photoJPEG(t, 2, 2)
	assets := NewAssetService(nil, nil, int64(len(data)-1))
	_, err := assets.PreparePhoto(context.Background(), PhotoInput{Body: bytes.NewReader(data), MaxBytes: int64(len(data) + 1000)})
	if !errors.Is(err, ErrPhotoTooLarge) {
		t.Fatalf("configured limit bypassed: %v", err)
	}
}

func TestPreparePhotoSanitizesFilenameMetadata(t *testing.T) {
	data := photoJPEG(t, 2, 2)
	prepared, err := PreparePhoto(context.Background(), PhotoInput{Body: bytes.NewReader(data), Filename: "../../folder\\cat\x00\r\n.jpg", MaxBytes: 100_000})
	if err != nil {
		t.Fatal(err)
	}
	defer prepared.Close()
	if prepared.OriginalFilename != "cat.jpg" {
		t.Fatalf("filename = %q", prepared.OriginalFilename)
	}
}

func TestPreparePhotoAppliesEXIFOrientation(t *testing.T) {
	base := photoJPEG(t, 1600, 800)
	// APP1 Exif segment with a little-endian IFD0 orientation=6.
	tiff := make([]byte, 26)
	copy(tiff[:4], []byte{'I', 'I', 42, 0})
	binary.LittleEndian.PutUint32(tiff[4:8], 8)
	binary.LittleEndian.PutUint16(tiff[8:10], 1)
	binary.LittleEndian.PutUint16(tiff[10:12], 0x0112)
	binary.LittleEndian.PutUint16(tiff[12:14], 3)
	binary.LittleEndian.PutUint32(tiff[14:18], 1)
	binary.LittleEndian.PutUint16(tiff[18:20], 6)
	segment := append([]byte("Exif\x00\x00"), tiff...)
	withEXIF := append([]byte{}, base[:2]...)
	withEXIF = append(withEXIF, 0xff, 0xe1, 0, byte(len(segment)+2))
	withEXIF = append(withEXIF, segment...)
	withEXIF = append(withEXIF, base[2:]...)
	prepared, err := PreparePhoto(context.Background(), PhotoInput{Body: bytes.NewReader(withEXIF), MaxBytes: 40_000_000})
	if err != nil {
		t.Fatal(err)
	}
	defer prepared.Close()
	config, _, err := image.DecodeConfig(prepared.Preview)
	if err != nil || config.Width != 640 || config.Height != 1280 {
		t.Fatalf("rotated dimensions: %+v, %v", config, err)
	}
}

func TestPreparePhotoFlattensTransparency(t *testing.T) {
	prepared, err := PreparePhoto(context.Background(), PhotoInput{Body: bytes.NewReader(photoPNG(t)), MaxBytes: 100_000})
	if err != nil {
		t.Fatal(err)
	}
	defer prepared.Close()
	preview, err := jpeg.Decode(prepared.Preview)
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := preview.At(0, 0).RGBA()
	if r < 50000 || g < 50000 || b < 50000 {
		t.Fatalf("transparent pixel not flattened to white: %d %d %d", r, g, b)
	}
}

func TestPreparePhotoEnforcesFortyMegabyteBoundary(t *testing.T) {
	jpegBytes := photoJPEG(t, 2, 2)
	padding := bytes.Repeat([]byte{0}, 40_000_000-len(jpegBytes))
	input := append(append([]byte{}, jpegBytes...), padding...)
	prepared, err := PreparePhoto(context.Background(), PhotoInput{Body: bytes.NewReader(input), MaxBytes: 40_000_000})
	if err != nil {
		t.Fatal(err)
	}
	defer prepared.Close()
	if prepared.OriginalInfo.Size != 40_000_000 {
		t.Fatalf("size = %d", prepared.OriginalInfo.Size)
	}
	_, err = PreparePhoto(context.Background(), PhotoInput{Body: io.MultiReader(bytes.NewReader(input), bytes.NewReader([]byte{0})), MaxBytes: 40_000_000})
	if !errors.Is(err, ErrPhotoTooLarge) {
		t.Fatalf("one byte over limit: %v", err)
	}
}

func TestPreparePhotoDimensions(t *testing.T) {
	data := photoPNG(t)
	// PNG IHDR width and height precede pixel data. DecodeConfig reads them.
	binary.BigEndian.PutUint32(data[16:20], 30_000)
	binary.BigEndian.PutUint32(data[20:24], 30_000)
	crc := crc32.ChecksumIEEE(data[12:29])
	binary.BigEndian.PutUint32(data[29:33], crc)
	_, err := PreparePhoto(context.Background(), PhotoInput{Body: bytes.NewReader(data), MaxBytes: 100_000})
	if !errors.Is(err, ErrPhotoDimensions) {
		t.Fatalf("large dimensions: %v", err)
	}
}
