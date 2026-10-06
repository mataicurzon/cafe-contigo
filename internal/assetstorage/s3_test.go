package assetstorage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// Exercise the real SDK over HTTP, including serialization, signing, and error
// decoding. This fixture is deliberately limited to the operations we use.
func newTestS3(t *testing.T) *S3 {
	t.Helper()
	t.Setenv("AWS_ACCESS_KEY_ID", "test-access")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test-secret")
	t.Setenv("AWS_SESSION_TOKEN", "")
	var mu sync.Mutex
	objects := make(map[string][]byte)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") || !strings.Contains(r.Header.Get("Authorization"), "/test-region/s3/aws4_request") {
			t.Error("request missing expected S3 signing")
		}
		if r.Header.Get("X-Amz-Acl") != "" {
			t.Error("adapter sent an ACL")
		}
		if r.Method == http.MethodHead && r.URL.Path == "/test-bucket" {
			w.Header().Set("X-Amz-Bucket-Region", "test-region")
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/test-bucket/tenants/") {
			t.Errorf("unexpected bucket/key path: %s", r.URL.Path)
			w.WriteHeader(400)
			return
		}
		key := strings.TrimPrefix(r.URL.Path, "/test-bucket/")
		var data []byte
		if r.Method == http.MethodPut {
			var err error
			data, err = io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			digest := sha256.Sum256(data)
			if r.Header.Get("If-None-Match") != "*" || r.ContentLength != int64(len(data)) || r.Header.Get("X-Amz-Checksum-Sha256") != base64.StdEncoding.EncodeToString(digest[:]) {
				t.Error("write omitted conditional create, content length, or SHA-256")
			}
		}
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodPut:
			if _, exists := objects[key]; exists {
				w.Header().Set("Content-Type", "application/xml")
				w.WriteHeader(http.StatusPreconditionFailed)
				fmt.Fprint(w, "<Error><Code>PreconditionFailed</Code></Error>")
				return
			}
			objects[key] = data
		case http.MethodGet:
			data, exists := objects[key]
			if !exists {
				w.Header().Set("Content-Type", "application/xml")
				w.WriteHeader(404)
				fmt.Fprint(w, "<Error><Code>NoSuchKey</Code></Error>")
				return
			}
			w.Write(data)
		case http.MethodDelete:
			delete(objects, key)
			w.WriteHeader(204)
		default:
			t.Errorf("unexpected method: %s", r.Method)
			w.WriteHeader(405)
		}
	}))
	t.Cleanup(server.Close)
	storage, err := NewS3(context.Background(), S3Config{Bucket: "test-bucket", Region: "test-region", Endpoint: server.URL, UsePathStyle: true})
	if err != nil {
		t.Fatal(err)
	}
	return storage
}

func TestS3ProviderErrors(t *testing.T) {
	storage := newTestS3(t)
	for _, test := range []struct {
		code   string
		status int
	}{
		{"AccessDenied", 403}, {"NoSuchBucket", 404}, {"ConditionalRequestConflict", 409},
	} {
		t.Run(test.code, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/xml")
				w.WriteHeader(test.status)
				fmt.Fprintf(w, "<Error><Code>%s</Code><Message>private provider detail</Message></Error>", test.code)
			}))
			defer server.Close()
			// Copy the SDK options so all operations target the error endpoint.
			opts := storage.client.Options()
			opts.BaseEndpoint = &server.URL
			failed := &S3{client: s3.New(opts), bucket: storage.bucket}
			tempDir := t.TempDir()
			t.Setenv("TMPDIR", tempDir)
			key := testKeys(t).Original
			for _, operation := range []func() error{
				func() error {
					_, err := failed.Put(context.Background(), key, bytes.NewBufferString("bytes"), 10)
					return err
				},
				func() error { _, err := failed.Open(context.Background(), key); return err },
				func() error { return failed.Delete(context.Background(), key) },
			} {
				err := operation()
				if err == nil || errors.Is(err, ErrNotFound) || errors.Is(err, ErrExists) || strings.Contains(err.Error(), "private provider detail") || strings.Contains(err.Error(), server.URL) {
					t.Fatalf("provider error was lost or exposed: %v", err)
				}
			}
			if entries, err := os.ReadDir(tempDir); err != nil || len(entries) != 0 {
				t.Fatalf("failed upload leaked staging files: %v, %v", entries, err)
			}
		})
	}
}

func TestS3StartupWithoutCredentials(t *testing.T) {
	for _, key := range []string{"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN", "AWS_PROFILE", "AWS_DEFAULT_PROFILE", "AWS_WEB_IDENTITY_TOKEN_FILE", "AWS_ROLE_ARN", "AWS_CONTAINER_CREDENTIALS_RELATIVE_URI", "AWS_CONTAINER_CREDENTIALS_FULL_URI"} {
		t.Setenv(key, "")
	}
	emptyFile := t.TempDir() + "/empty"
	if err := os.WriteFile(emptyFile, nil, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", emptyFile)
	t.Setenv("AWS_CONFIG_FILE", emptyFile)
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	_, err := NewS3(context.Background(), S3Config{Bucket: "test-bucket", Region: "test-region"})
	if err == nil || !strings.Contains(err.Error(), "resolve S3 credentials") {
		t.Fatalf("missing credentials: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewS3(ctx, S3Config{Bucket: "test-bucket", Region: "test-region"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled startup: %v", err)
	}
}
