package assetstorage

import (
	"context"
	"errors"
	"os"
	"regexp"
	"sort"
	"time"
)

var objectFilename = regexp.MustCompile(`^[0-9a-f]{64}$`)
var temporaryFilename = regexp.MustCompile(`^\.tmp-[0-9a-f]{32}$`)

// AuditOptions controls whole-store reconciliation. Cleanup should run with
// uploads stopped; MinimumAge also protects recent incomplete writes.
type AuditOptions struct {
	MinimumAge       time.Duration
	DeleteOldOrphans bool
	Now              time.Time
}

type AuditReport struct {
	LiveObjects   int      `json:"liveObjects"`
	MissingKeys   []string `json:"missingKeys"`
	OldOrphans    []string `json:"oldOrphans"`
	RecentOrphans []string `json:"recentOrphans"`
	UnknownFiles  []string `json:"unknownFiles"`
	Removed       []string `json:"removed"`
}

// Audit compares every undeleted database key with the entire local volume.
// A per-session key list is unsafe because filenames carry no session identity.
func (s *Local) Audit(ctx context.Context, liveKeys []string, options AuditOptions) (AuditReport, error) {
	report := AuditReport{MissingKeys: []string{}, OldOrphans: []string{}, RecentOrphans: []string{}, UnknownFiles: []string{}, Removed: []string{}}
	if options.MinimumAge < 0 {
		return report, errors.New("minimum age must not be negative")
	}
	if options.Now.IsZero() {
		options.Now = time.Now()
	}
	live := make(map[string]string, len(liveKeys))
	for _, key := range liveKeys {
		if !validKey(key) {
			return report, ErrInvalidKey
		}
		live[filename(key)] = key
	}
	report.LiveObjects = len(live)
	directory, err := s.root.Open(".")
	if err != nil {
		return report, &operationError{action: "audit", cause: err}
	}
	entries, readErr := directory.ReadDir(-1)
	closeErr := directory.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return report, &operationError{action: "audit", cause: err}
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		name := entry.Name()
		if !objectFilename.MatchString(name) && !temporaryFilename.MatchString(name) {
			report.UnknownFiles = append(report.UnknownFiles, name)
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return report, &operationError{action: "audit", cause: err}
		}
		if !info.Mode().IsRegular() {
			report.UnknownFiles = append(report.UnknownFiles, name)
			continue
		}
		if _, ok := live[name]; ok {
			delete(live, name)
			continue
		}
		if options.Now.Sub(info.ModTime()) < options.MinimumAge {
			report.RecentOrphans = append(report.RecentOrphans, name)
			continue
		}
		report.OldOrphans = append(report.OldOrphans, name)
		if options.DeleteOldOrphans {
			if err := s.root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
				return report, &operationError{action: "audit cleanup", cause: err}
			}
			report.Removed = append(report.Removed, name)
		}
	}
	for _, key := range live {
		report.MissingKeys = append(report.MissingKeys, key)
	}
	sort.Strings(report.MissingKeys)
	sort.Strings(report.OldOrphans)
	sort.Strings(report.RecentOrphans)
	sort.Strings(report.UnknownFiles)
	sort.Strings(report.Removed)
	return report, nil
}
