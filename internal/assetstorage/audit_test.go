package assetstorage

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLocalAuditProtectsLiveAndRecentObjects(t *testing.T) {
	ctx := context.Background()
	directory := t.TempDir()
	storage, err := NewLocal(directory)
	if err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	primary := testKeys(t)
	otherSession, err := KeysForAsset(testTenant, "20000000-0000-0000-0000-000000000002", testAsset)
	if err != nil {
		t.Fatal(err)
	}
	old, err := KeysForAsset(testTenant, testSession, "30000000-0000-0000-0000-000000000003")
	if err != nil {
		t.Fatal(err)
	}
	recent, err := KeysForAsset(testTenant, testSession, "40000000-0000-0000-0000-000000000004")
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{primary.Original, otherSession.Original, old.Original, recent.Original} {
		if _, err := storage.Put(ctx, key, strings.NewReader("photo"), 10); err != nil {
			t.Fatal(err)
		}
	}
	reader, err := storage.Open(ctx, old.Original)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	now := time.Now()
	if err := os.Chtimes(filepath.Join(directory, filename(old.Original)), now.Add(-48*time.Hour), now.Add(-48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	unknown := filepath.Join(directory, "notes.txt")
	if err := os.WriteFile(unknown, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	live := []string{primary.Original, primary.Preview, otherSession.Original}
	options := AuditOptions{MinimumAge: 24 * time.Hour, Now: now}
	report, err := storage.Audit(ctx, live, options)
	if err != nil {
		t.Fatal(err)
	}
	if report.LiveObjects != 3 || !slices.Equal(report.MissingKeys, []string{primary.Preview}) || !slices.Equal(report.OldOrphans, []string{filename(old.Original)}) || !slices.Equal(report.RecentOrphans, []string{filename(recent.Original)}) || !slices.Equal(report.UnknownFiles, []string{"notes.txt"}) || len(report.Removed) != 0 {
		t.Fatalf("dry run: %+v", report)
	}
	if _, err := storage.Open(ctx, old.Original); err != nil {
		t.Fatalf("dry run removed object: %v", err)
	}
	options.DeleteOldOrphans = true
	report, err = storage.Audit(ctx, live, options)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(report.Removed, []string{filename(old.Original)}) {
		t.Fatalf("removed: %+v", report)
	}
	if _, err := storage.Open(ctx, old.Original); !errors.Is(err, ErrNotFound) {
		t.Fatalf("old orphan still accessible: %v", err)
	}
	if data, err := io.ReadAll(reader); err != nil || string(data) != "photo" {
		t.Fatalf("in-flight reader: %q, %v", data, err)
	}
	for _, key := range []string{primary.Original, otherSession.Original, recent.Original} {
		opened, err := storage.Open(ctx, key)
		if err != nil {
			t.Fatalf("protected %s: %v", key, err)
		}
		opened.Close()
	}
	if data, err := os.ReadFile(unknown); err != nil || string(data) != "keep" {
		t.Fatalf("unknown file: %q, %v", data, err)
	}
}

func TestLocalAuditRejectsIncompleteInventory(t *testing.T) {
	storage, err := NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	if _, err := storage.Audit(context.Background(), []string{"bad-key"}, AuditOptions{DeleteOldOrphans: true}); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("invalid inventory: %v", err)
	}
}
