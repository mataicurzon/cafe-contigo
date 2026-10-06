package assetstorage

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"math"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
)

// S3Config selects an existing private bucket. Credentials belong to the SDK's
// default credential chain, never to application or asset metadata.
type S3Config struct {
	Bucket, Region, Endpoint string
	UsePathStyle             bool
}

func (c S3Config) Validate() error {
	var errs []error
	if strings.TrimSpace(c.Bucket) == "" || strings.TrimSpace(c.Bucket) != c.Bucket || strings.ContainsAny(c.Bucket, "/\\") {
		errs = append(errs, errors.New("ASSET_S3_BUCKET must be a nonempty bucket name"))
	}
	if strings.TrimSpace(c.Region) == "" || strings.TrimSpace(c.Region) != c.Region {
		errs = append(errs, errors.New("ASSET_S3_REGION must be nonempty"))
	}
	if c.Endpoint != "" {
		u, err := url.Parse(c.Endpoint)
		if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
			errs = append(errs, errors.New("ASSET_S3_ENDPOINT must be an HTTP(S) origin without credentials, query, or path"))
		}
	}
	return errors.Join(errs...)
}

// S3 stores immutable opaque keys in a private S3-compatible bucket.
type S3 struct {
	client *s3.Client
	bucket string
}

var _ Store = (*S3)(nil)

// NewS3 checks configuration, credential availability, and bucket access within
// a bounded startup window. It does not create buckets or change their policy.
func NewS3(ctx context.Context, settings S3Config) (*S3, error) {
	if err := settings.Validate(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(settings.Region))
	if err != nil {
		return nil, &operationError{action: "load S3 configuration", cause: err}
	}
	if _, err := cfg.Credentials.Retrieve(ctx); err != nil {
		return nil, &operationError{action: "resolve S3 credentials", cause: err}
	}
	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.UsePathStyle = settings.UsePathStyle
		if settings.Endpoint != "" {
			o.BaseEndpoint = aws.String(settings.Endpoint)
		}
		// Avoid optional provider-specific checksum features; Put supplies its
		// own SHA-256 checksum and reads are verified against database metadata.
		o.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
		o.ResponseChecksumValidation = aws.ResponseChecksumValidationWhenRequired
	})
	if _, err := client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(settings.Bucket)}); err != nil {
		return nil, &operationError{action: "check S3 bucket access", cause: err}
	}
	return &S3{client: client, bucket: settings.Bucket}, nil
}

func (s *S3) Put(ctx context.Context, key string, source io.Reader, maxBytes int64) (ObjectInfo, error) {
	if !validKey(key) {
		return ObjectInfo{}, ErrInvalidKey
	}
	if maxBytes < 1 || maxBytes == math.MaxInt64 || source == nil {
		return ObjectInfo{}, errors.New("invalid asset write")
	}
	if err := ctx.Err(); err != nil {
		return ObjectInfo{}, err
	}
	// Validate EOF, size, and digest before publishing. A seekable body also
	// lets the SDK retry without buffering an entire photo in memory.
	temp, err := os.CreateTemp("", "cafe-s3-*")
	if err != nil {
		return ObjectInfo{}, &operationError{action: "stage", cause: err}
	}
	defer os.Remove(temp.Name())
	defer temp.Close()
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(temp, hash), io.LimitReader(&contextReader{ctx: ctx, reader: source}, maxBytes+1))
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return ObjectInfo{}, &operationError{action: "write", cause: errors.Join(ErrInterrupted, err)}
	}
	if n > maxBytes {
		return ObjectInfo{}, ErrTooLarge
	}
	if n == 0 {
		return ObjectInfo{}, ErrEmpty
	}
	if _, err := temp.Seek(0, io.SeekStart); err != nil {
		return ObjectInfo{}, &operationError{action: "stage", cause: err}
	}
	info := ObjectInfo{Size: n, SHA256: [sha256.Size]byte(hash.Sum(nil))}
	_, err = s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(s.bucket), Key: aws.String(key), Body: temp,
		ContentLength: aws.Int64(n), ContentType: aws.String("application/octet-stream"),
		ChecksumSHA256: aws.String(base64.StdEncoding.EncodeToString(info.SHA256[:])),
		IfNoneMatch:    aws.String("*"),
	})
	if s3ErrorCode(err, "PreconditionFailed") {
		return ObjectInfo{}, ErrExists
	}
	if err != nil {
		// A lost response may mean the complete object was published. Do not
		// delete here: it could also be a pre-existing object. Callers own
		// compensation for their generated keys, just as with local storage.
		return ObjectInfo{}, &operationError{action: "write", cause: errors.Join(ErrInterrupted, err)}
	}
	return info, nil
}

func (s *S3) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	if !validKey(key) {
		return nil, ErrInvalidKey
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	object, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if s3ErrorCode(err, "NoSuchKey", "NotFound") {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, &operationError{action: "read", cause: err}
	}
	return object.Body, nil
}

func (s *S3) Delete(ctx context.Context, key string) error {
	if !validKey(key) {
		return ErrInvalidKey
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if err != nil && !s3ErrorCode(err, "NoSuchKey") {
		return &operationError{action: "delete", cause: err}
	}
	return nil
}

func s3ErrorCode(err error, codes ...string) bool {
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	for _, code := range codes {
		if apiErr.ErrorCode() == code {
			return true
		}
	}
	return false
}
