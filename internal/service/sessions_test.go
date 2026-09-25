package service

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

const testSessionID = "00000000-0000-0000-0000-000000000001"
const testTenantID = "00000000-0000-0000-0000-000000000002"

type sessionRepository struct {
	result              domain.Session
	err                 error
	transitionErr       error
	calls               []string
	tenantID, sessionID string
	created             domain.Session
	changes             domain.SessionChanges
	from, to            domain.SessionState
}

func (r *sessionRepository) ListSessions(_ context.Context, tenantID string) ([]domain.Session, error) {
	r.calls = append(r.calls, "list")
	r.tenantID = tenantID
	return nil, r.err
}
func (r *sessionRepository) CreateSession(_ context.Context, tenantID string, in domain.Session) (domain.Session, error) {
	r.calls = append(r.calls, "create")
	r.tenantID = tenantID
	r.created = in
	return r.result, r.err
}
func (r *sessionRepository) GetSession(_ context.Context, tenantID, id string) (domain.Session, error) {
	r.calls = append(r.calls, "get")
	r.tenantID = tenantID
	r.sessionID = id
	return r.result, r.err
}
func (r *sessionRepository) GetPublicSession(_ context.Context, slug string) (domain.PublicSession, error) {
	r.calls = append(r.calls, "get public")
	if r.err != nil {
		return domain.PublicSession{}, r.err
	}
	return domain.PublicSession{
		ID:          r.result.ID,
		PublicSlug:  slug,
		Name:        r.result.Name,
		Description: r.result.Description,
		State:       r.result.State,
	}, nil
}
func (r *sessionRepository) UpdateSession(_ context.Context, tenantID, id string, in domain.SessionChanges) (domain.Session, error) {
	r.calls = append(r.calls, "update")
	r.tenantID = tenantID
	r.sessionID = id
	r.changes = in
	return r.result, r.err
}
func (r *sessionRepository) TransitionSession(_ context.Context, tenantID, id string, from, to domain.SessionState) (domain.Session, error) {
	r.calls = append(r.calls, "transition")
	r.tenantID = tenantID
	r.sessionID = id
	r.from = from
	r.to = to
	return r.result, r.transitionErr
}
func pointer[T any](v T) *T { return &v }

func TestCreateSessionValidation(t *testing.T) {
	start := time.Date(2026, 9, 24, 12, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		name    string
		input   CreateSessionInput
		invalid bool
	}{
		{"valid", CreateSessionInput{Name: " Coffee ", PublicSlug: "coffee-2026", Description: "friends", StartsAt: &start, EndsAt: pointer(start.Add(time.Hour))}, false},
		{"equal times", CreateSessionInput{Name: "Coffee", PublicSlug: "coffee", StartsAt: &start, EndsAt: &start}, false},
		{"missing name", CreateSessionInput{PublicSlug: "coffee"}, true},
		{"blank name", CreateSessionInput{Name: " \t\n", PublicSlug: "coffee"}, true},
		{"null character", CreateSessionInput{Name: "Coffee\x00", PublicSlug: "coffee"}, true},
		{"null in description", CreateSessionInput{Name: "Coffee", PublicSlug: "coffee", Description: "\x00"}, true},
		{"missing slug", CreateSessionInput{Name: "Coffee"}, true},
		{"uppercase slug", CreateSessionInput{Name: "Coffee", PublicSlug: "Coffee"}, true},
		{"slug spaces", CreateSessionInput{Name: "Coffee", PublicSlug: " coffee "}, true},
		{"slug punctuation", CreateSessionInput{Name: "Coffee", PublicSlug: "coffee--day"}, true},
		{"invalid time order", CreateSessionInput{Name: "Coffee", PublicSlug: "coffee", StartsAt: &start, EndsAt: pointer(start.Add(-time.Hour))}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			repo := &sessionRepository{result: domain.Session{ID: testSessionID, State: domain.SessionStateDraft}}
			result, err := NewSessionService(repo).CreateSession(context.Background(), testTenantID, test.input)
			if test.invalid {
				if !errors.Is(err, ErrInvalidInput) || len(repo.calls) != 0 {
					t.Fatalf("invalid input reached store or wrong error: calls=%v err=%v", repo.calls, err)
				}
			} else {
				if err != nil || result != repo.result || repo.tenantID != testTenantID {
					t.Fatalf("create=%+v,%v tenant=%s", result, err, repo.tenantID)
				}
				if repo.created.Name != "Coffee" || repo.created.StartsAt != test.input.StartsAt || repo.created.EndsAt != test.input.EndsAt {
					t.Fatalf("persisted input=%+v", repo.created)
				}
			}
		})
	}
}

func TestSessionTransitions(t *testing.T) {
	for _, from := range []domain.SessionState{domain.SessionStateDraft, domain.SessionStateOpen, domain.SessionStateClosed, domain.SessionStateArchived} {
		for _, to := range []domain.SessionState{domain.SessionStateOpen, domain.SessionStateClosed} {
			t.Run(string(from)+" to "+string(to), func(t *testing.T) {
				repo := &sessionRepository{result: domain.Session{ID: testSessionID, State: from}}
				svc := NewSessionService(repo)
				var err error
				if to == domain.SessionStateOpen {
					_, err = svc.OpenSession(context.Background(), testTenantID, testSessionID)
				} else {
					_, err = svc.CloseSession(context.Background(), testTenantID, testSessionID)
				}
				allowed := (from == domain.SessionStateDraft || from == domain.SessionStateClosed) && to == domain.SessionStateOpen || from == domain.SessionStateOpen && to == domain.SessionStateClosed
				if allowed {
					if err != nil || !reflect.DeepEqual(repo.calls, []string{"get", "transition"}) || repo.from != from || repo.to != to {
						t.Fatalf("transition calls=%v from=%s to=%s error=%v", repo.calls, repo.from, repo.to, err)
					}
				} else if !errors.Is(err, ErrConflict) || !reflect.DeepEqual(repo.calls, []string{"get"}) {
					t.Fatalf("invalid transition calls=%v error=%v", repo.calls, err)
				}
				if repo.tenantID != testTenantID || repo.sessionID != testSessionID {
					t.Fatal("operation lost tenant or session scope")
				}
			})
		}
	}
	repo := &sessionRepository{result: domain.Session{State: domain.SessionStateDraft}, transitionErr: store.ErrSessionStateConflict}
	if _, err := NewSessionService(repo).OpenSession(context.Background(), testTenantID, testSessionID); !errors.Is(err, ErrConflict) {
		t.Fatalf("concurrent transition=%v", err)
	}
	repo.err = store.ErrNotFound
	repo.calls = nil
	if _, err := NewSessionService(repo).OpenSession(context.Background(), testTenantID, testSessionID); !errors.Is(err, ErrNotFound) || len(repo.calls) != 1 {
		t.Fatalf("missing session calls=%v error=%v", repo.calls, err)
	}
}

func TestUpdateSessionValidationAndOmissions(t *testing.T) {
	start := time.Date(2026, 9, 24, 12, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		name    string
		input   domain.SessionChanges
		invalid bool
	}{
		{"name", domain.SessionChanges{Name: pointer(" Renamed ")}, false},
		{"clear description", domain.SessionChanges{Description: pointer("")}, false},
		{"clear start", domain.SessionChanges{SetStartsAt: true}, false},
		{"set end", domain.SessionChanges{SetEndsAt: true, EndsAt: &start}, false},
		{"empty patch", domain.SessionChanges{}, false},
		{"blank name", domain.SessionChanges{Name: pointer(" ")}, true},
		{"bad description", domain.SessionChanges{Description: pointer("\x00")}, true},
		{"bad slug", domain.SessionChanges{PublicSlug: pointer("Upper")}, true},
		{"time order", domain.SessionChanges{SetStartsAt: true, StartsAt: &start, SetEndsAt: true, EndsAt: pointer(start.Add(-time.Hour))}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			repo := &sessionRepository{}
			_, err := NewSessionService(repo).UpdateSession(context.Background(), testTenantID, testSessionID, test.input)
			if test.invalid {
				if !errors.Is(err, ErrInvalidInput) || len(repo.calls) != 0 {
					t.Fatalf("calls=%v error=%v", repo.calls, err)
				}
				return
			}
			if err != nil || repo.tenantID != testTenantID || repo.sessionID != testSessionID {
				t.Fatalf("update=%v", err)
			}
			if test.name == "empty patch" {
				if !reflect.DeepEqual(repo.calls, []string{"get"}) {
					t.Fatal("empty patch mutated session")
				}
				return
			}
			if repo.changes.SetStartsAt != test.input.SetStartsAt || repo.changes.SetEndsAt != test.input.SetEndsAt || repo.changes.StartsAt != test.input.StartsAt || repo.changes.EndsAt != test.input.EndsAt {
				t.Fatal("timestamp omission or clear was lost")
			}
			if test.name == "name" && *repo.changes.Name != "Renamed" {
				t.Fatal("name was not trimmed")
			}
		})
	}
}

func TestSessionErrorsAndEmptyList(t *testing.T) {
	repo := &sessionRepository{}
	svc := NewSessionService(repo)
	result, err := svc.ListSessions(context.Background(), testTenantID)
	if err != nil || result == nil || len(result) != 0 || repo.tenantID != testTenantID {
		t.Fatalf("empty list=%v,%v", result, err)
	}
	for _, id := range []string{"bad-id", "00000000a0000a0000a0000a000000000001", "00000000000000000000000000000001"} {
		if _, err := svc.GetSession(context.Background(), testTenantID, id); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("invalid ID %q = %v", id, err)
		}
	}
	for _, test := range []struct{ source, want error }{
		{store.ErrNotFound, ErrNotFound}, {store.ErrSessionSlugConflict, ErrConflict}, {store.ErrSessionTimeOrder, ErrInvalidInput},
	} {
		repo.err = test.source
		if _, err := svc.UpdateSession(context.Background(), testTenantID, testSessionID, domain.SessionChanges{Name: pointer("Coffee")}); !errors.Is(err, test.want) {
			t.Fatalf("repository error=%v,want=%v", err, test.want)
		}
	}
	failure := errors.New("database offline")
	repo.err = failure
	if _, err := svc.CreateSession(context.Background(), testTenantID, CreateSessionInput{Name: "Coffee", PublicSlug: "coffee"}); !errors.Is(err, failure) {
		t.Fatalf("database failure=%v", err)
	}
}

func TestGetPublicSession(t *testing.T) {
	want := domain.PublicSession{
		ID:          testSessionID,
		PublicSlug:  "cafe-night",
		Name:        "Cafe Night",
		Description: "Coffee with friends",
		State:       domain.SessionStateOpen,
	}
	repo := &sessionRepository{result: domain.Session{
		ID: want.ID, Name: want.Name, Description: want.Description, State: want.State,
	}}
	got, err := NewSessionService(repo).GetPublicSession(context.Background(), want.PublicSlug)
	if err != nil || got != want || !reflect.DeepEqual(repo.calls, []string{"get public"}) {
		t.Fatalf("GetPublicSession() = %+v, %v; calls = %v", got, err, repo.calls)
	}

	repo.err = store.ErrNotFound
	if _, err := NewSessionService(repo).GetPublicSession(context.Background(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing public session error = %v", err)
	}

	databaseErr := errors.New("database unavailable")
	repo.err = databaseErr
	if _, err := NewSessionService(repo).GetPublicSession(context.Background(), "cafe-night"); !errors.Is(err, databaseErr) {
		t.Fatalf("database error = %v", err)
	}
}
