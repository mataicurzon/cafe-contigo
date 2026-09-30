package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

const feedTenant = "11111111-1111-4111-8111-111111111111"
const feedSession = "22222222-2222-4222-8222-222222222222"
const feedParticipant = "33333333-3333-4333-8333-333333333333"

type photoFeedRepoStub struct {
	rows         []domain.SessionPhoto
	sessionState domain.SessionState
}

func (r *photoFeedRepoStub) GetSession(_ context.Context, tenantID, sessionID string) (domain.Session, error) {
	if tenantID != feedTenant || sessionID != feedSession {
		return domain.Session{}, store.ErrNotFound
	}
	return domain.Session{ID: sessionID, State: r.sessionState}, nil
}

func (r *photoFeedRepoStub) ListSharedChallengePhotos(_ context.Context, _, _ string, cursor *store.PhotoCursor, limit int32) ([]domain.SessionPhoto, error) {
	return r.list(cursor, limit, false), nil
}

func (r *photoFeedRepoStub) ListAdminChallengePhotos(_ context.Context, _, _ string, cursor *store.PhotoCursor, limit int32) ([]domain.SessionPhoto, error) {
	return r.list(cursor, limit, true), nil
}

func (r *photoFeedRepoStub) list(cursor *store.PhotoCursor, limit int32, includeHidden bool) []domain.SessionPhoto {
	result := []domain.SessionPhoto{}
	for _, row := range r.rows {
		if row.Hidden && !includeHidden {
			continue
		}
		if cursor != nil && (row.CreatedAt.After(cursor.CreatedAt) || row.CreatedAt.Equal(cursor.CreatedAt) && row.AssetID >= cursor.AssetID) {
			continue
		}
		result = append(result, row)
		if len(result) == int(limit) {
			break
		}
	}
	return result
}

func feedRow(id string, at time.Time, hidden bool) domain.SessionPhoto {
	return domain.SessionPhoto{AssetID: id, CompletionID: id, ChallengeID: id, ChallengeTitle: "Photo hunt", UploadedBy: "Alex", CreatedAt: at, Hidden: hidden}
}

func TestPhotoFeedPaginationAndViewerScopes(t *testing.T) {
	at := time.Date(2026, 9, 30, 1, 2, 3, 456000000, time.UTC)
	ids := []string{
		"00000000-0000-4000-8000-000000000004",
		"00000000-0000-4000-8000-000000000003",
		"00000000-0000-4000-8000-000000000002",
		"00000000-0000-4000-8000-000000000001",
	}
	repo := &photoFeedRepoStub{rows: []domain.SessionPhoto{
		feedRow(ids[0], at, false), feedRow(ids[1], at, true), feedRow(ids[2], at, false), feedRow(ids[3], at, false),
	}, sessionState: domain.SessionStateOpen}
	feed := NewPhotoFeedService(repo)
	admin := AssetViewer{TenantID: feedTenant, SessionID: feedSession, Admin: true}
	guest := AssetViewer{TenantID: feedTenant, SessionID: feedSession, ParticipantID: feedParticipant}
	first, err := feed.ListPhotos(context.Background(), guest, PhotoFeedOptions{Limit: 1})
	if err != nil || len(first.Items) != 1 || first.Items[0].AssetID != ids[0] || first.NextCursor == nil || first.Items[0].Hidden != nil {
		t.Fatalf("guest first: %+v %v", first, err)
	}
	// A new completion arrives before the first page while the guest pages back.
	newID := "00000000-0000-4000-8000-000000000005"
	repo.rows = append([]domain.SessionPhoto{feedRow(newID, at.Add(time.Second), false)}, repo.rows...)
	second, err := feed.ListPhotos(context.Background(), guest, PhotoFeedOptions{Limit: 1, Cursor: *first.NextCursor})
	if err != nil || len(second.Items) != 1 || second.Items[0].AssetID != ids[2] {
		t.Fatalf("guest second: %+v %v", second, err)
	}
	third, err := feed.ListPhotos(context.Background(), guest, PhotoFeedOptions{Limit: 1, Cursor: *second.NextCursor})
	if err != nil || len(third.Items) != 1 || third.Items[0].AssetID != ids[3] || third.NextCursor != nil {
		t.Fatalf("guest third: %+v %v", third, err)
	}
	latest, err := feed.ListPhotos(context.Background(), guest, PhotoFeedOptions{Limit: 1})
	if err != nil || latest.Items[0].AssetID != newID {
		t.Fatalf("fresh first page: %+v %v", latest, err)
	}
	all, err := feed.ListPhotos(context.Background(), admin, PhotoFeedOptions{Limit: 3})
	if err != nil || len(all.Items) != 3 || all.Items[2].AssetID != ids[1] || all.Items[2].Hidden == nil || !*all.Items[2].Hidden {
		t.Fatalf("admin all: %+v %v", all, err)
	}
	visible, err := feed.ListPhotos(context.Background(), admin, PhotoFeedOptions{Limit: 3, VisibleOnly: true})
	if err != nil || len(visible.Items) != 3 || visible.Items[2].AssetID != ids[2] {
		t.Fatalf("admin visible: %+v %v", visible, err)
	}
	if visible.Items[0].PreviewURL != "/api/admin/sessions/"+feedSession+"/assets/"+newID+"/preview" {
		t.Fatalf("admin preview URL: %s", visible.Items[0].PreviewURL)
	}
	if first.Items[0].ContentURL != "/api/sessions/"+feedSession+"/assets/"+ids[0]+"/content" {
		t.Fatalf("guest content URL: %s", first.Items[0].ContentURL)
	}
	for _, options := range []PhotoFeedOptions{
		{Limit: 0}, {Limit: 101}, {Limit: 1, Cursor: "not-a-cursor"},
		{Limit: 1, Cursor: *first.NextCursor, VisibleOnly: true},
	} {
		if _, err := feed.ListPhotos(context.Background(), admin, options); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("admin invalid options %+v: %v", options, err)
		}
	}
	if _, err := feed.ListPhotos(context.Background(), admin, PhotoFeedOptions{Limit: 1, Cursor: *first.NextCursor}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("role-mismatched cursor: %v", err)
	}
	if _, err := feed.ListPhotos(context.Background(), AssetViewer{TenantID: "99999999-9999-4999-8999-999999999999", SessionID: feedSession, Admin: true}, PhotoFeedOptions{Limit: 1}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant feed: %v", err)
	}
	repo.sessionState = domain.SessionStateClosed
	closed, err := feed.ListPhotos(context.Background(), guest, PhotoFeedOptions{Limit: 10})
	if err != nil || len(closed.Items) != 4 {
		t.Fatalf("closed feed: %+v %v", closed, err)
	}
}
