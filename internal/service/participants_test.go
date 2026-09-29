package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

type participantRepositoryStub struct {
	session          store.ParticipantSession
	person           store.Participant
	hash             string
	creates          int
	rotates          int
	balance          int64
	activeOrderCount int64
	beforeRotate     func(*participantRepositoryStub)
}

func (r *participantRepositoryStub) GetSession(_ context.Context, tenantID, sessionID string) (domain.Session, error) {
	if tenantID != r.session.TenantID || sessionID != r.session.ID {
		return domain.Session{}, store.ErrNotFound
	}
	return domain.Session{ID: sessionID, State: r.session.State}, nil
}

func (r *participantRepositoryStub) ListAdminParticipants(context.Context, string, string) ([]domain.ParticipantSummary, error) {
	return []domain.ParticipantSummary{}, nil
}

func (r *participantRepositoryStub) GetParticipantJoinSession(_ context.Context, slug string) (store.ParticipantSession, error) {
	if slug != "cafe-night" {
		return store.ParticipantSession{}, store.ErrNotFound
	}
	return r.session, nil
}
func (r *participantRepositoryStub) GetParticipantSessionByID(_ context.Context, id string) (store.ParticipantSession, error) {
	if id != r.session.ID {
		return store.ParticipantSession{}, store.ErrNotFound
	}
	return r.session, nil
}
func (r *participantRepositoryStub) GetParticipantByTokenHash(_ context.Context, tenantID, sessionID, hash string) (store.Participant, error) {
	if tenantID == r.session.TenantID && sessionID == r.session.ID && r.person.ID != "" && hash == r.hash {
		return r.person, nil
	}
	return store.Participant{}, store.ErrNotFound
}
func (r *participantRepositoryStub) GetParticipantByName(_ context.Context, tenantID, sessionID, name string) (store.Participant, error) {
	if tenantID == r.session.TenantID && sessionID == r.session.ID && r.person.ID != "" && name == r.person.NormalizedDisplayName {
		return r.person, nil
	}
	return store.Participant{}, store.ErrNotFound
}
func (r *participantRepositoryStub) GetParticipantByID(_ context.Context, tenantID, sessionID, id string) (store.Participant, error) {
	if tenantID == r.session.TenantID && sessionID == r.session.ID && id == r.person.ID {
		return r.person, nil
	}
	return store.Participant{}, store.ErrNotFound
}
func (r *participantRepositoryStub) ListParticipantLedgerEntries(context.Context, string, string, string) ([]store.LedgerHistoryEntry, error) {
	return []store.LedgerHistoryEntry{}, nil
}
func (r *participantRepositoryStub) CreateParticipant(_ context.Context, tenantID, sessionID string, in store.CreateParticipantInput) (store.Participant, error) {
	r.creates++
	r.hash = in.TokenHash
	r.person = store.Participant{
		ID: "participant-1", TenantID: tenantID, SessionID: sessionID,
		DisplayName: in.DisplayName, NormalizedDisplayName: in.NormalizedDisplayName,
		IsActive: true,
		JoinedAt: time.Date(2026, 9, 24, 12, 0, 0, 0, time.UTC),
	}
	return r.person, nil
}
func (r *participantRepositoryStub) RenameParticipant(_ context.Context, tenantID, sessionID, participantID, displayName, normalizedName string) (store.Participant, error) {
	if tenantID != r.session.TenantID || sessionID != r.session.ID || participantID != r.person.ID {
		return store.Participant{}, store.ErrNotFound
	}
	r.person.DisplayName, r.person.NormalizedDisplayName = displayName, normalizedName
	return r.person, nil
}
func (r *participantRepositoryStub) SetParticipantActive(_ context.Context, tenantID, sessionID, participantID string, active bool) (store.Participant, error) {
	if tenantID != r.session.TenantID || sessionID != r.session.ID || participantID != r.person.ID {
		return store.Participant{}, store.ErrNotFound
	}
	if r.person.IsActive == active {
		return store.Participant{}, store.ErrParticipantStateConflict
	}
	r.person.IsActive = active
	r.hash = ""
	return r.person, nil
}
func (r *participantRepositoryStub) RotateParticipantToken(_ context.Context, tenantID, sessionID, participantID, normalizedName, hash string) (store.Participant, error) {
	if r.beforeRotate != nil {
		r.beforeRotate(r)
		r.beforeRotate = nil
	}
	if tenantID != r.session.TenantID || sessionID != r.session.ID || participantID != r.person.ID ||
		normalizedName != r.person.NormalizedDisplayName || !r.person.IsActive {
		return store.Participant{}, store.ErrNotFound
	}
	r.rotates++
	r.hash = hash
	return r.person, nil
}

func TestParticipantResumeRacingAdminChanges(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*participantRepositoryStub)
		want   error
	}{
		{name: "rename", change: func(r *participantRepositoryStub) {
			r.person.DisplayName, r.person.NormalizedDisplayName = "Alex Doe", "alex doe"
		}, want: ErrParticipantIdentityChanged},
		{name: "deactivate", change: func(r *participantRepositoryStub) {
			r.person.IsActive = false
			r.hash = ""
		}, want: ErrParticipantInactive},
	} {
		t.Run(test.name, func(t *testing.T) {
			svc, repo := newParticipantTestService()
			ctx := context.Background()
			if _, err := svc.JoinOrResumeParticipant(ctx, JoinOrResumeParticipantInput{
				PublicSlug: "cafe-night", DisplayName: "Alex",
			}); err != nil {
				t.Fatal(err)
			}
			repo.beforeRotate = test.change
			if _, err := svc.JoinOrResumeParticipant(ctx, JoinOrResumeParticipantInput{
				PublicSlug: "cafe-night", DisplayName: "Alex",
			}); !errors.Is(err, test.want) {
				t.Fatalf("racing resume = %v, want %v", err, test.want)
			}
		})
	}
}
func (r *participantRepositoryStub) GetParticipantBalance(_ context.Context, tenantID, sessionID, participantID string) (int64, error) {
	if tenantID != r.session.TenantID || sessionID != r.session.ID || participantID != r.person.ID {
		return 0, store.ErrNotFound
	}
	return r.balance, nil
}
func (r *participantRepositoryStub) AdjustParticipantCurrency(_ context.Context, in store.LedgerAdjustmentInput) (store.LedgerAdjustment, error) {
	if in.TenantID != r.session.TenantID || in.SessionID != r.session.ID || in.ParticipantID != r.person.ID {
		return store.LedgerAdjustment{}, store.ErrNotFound
	}
	r.balance += int64(in.Amount)
	return store.LedgerAdjustment{ID: "adjustment-1", Amount: in.Amount,
		Reason: domain.LedgerReasonAdminAdjustment, Note: in.Note, Balance: r.balance}, nil
}
func (r *participantRepositoryStub) CountActiveParticipantOrders(_ context.Context, tenantID, sessionID, participantID string) (int64, error) {
	if tenantID != r.session.TenantID || sessionID != r.session.ID || participantID != r.person.ID {
		return 0, store.ErrNotFound
	}
	return r.activeOrderCount, nil
}

func newParticipantTestService() (*ParticipantService, *participantRepositoryStub) {
	repository := &participantRepositoryStub{session: store.ParticipantSession{
		ID: "00000000-0000-0000-0000-000000000001", TenantID: "tenant-1", Name: "Cafe Night", State: domain.SessionStateOpen,
	}}
	return NewParticipantService(repository), repository
}

func TestParticipantJoinAndResume(t *testing.T) {
	svc, repo := newParticipantTestService()
	ctx := context.Background()
	first, err := svc.JoinOrResumeParticipant(ctx, JoinOrResumeParticipantInput{PublicSlug: "cafe-night", DisplayName: "  Alex   Doe  "})
	if err != nil || !first.Created || first.Participant.DisplayName != "Alex Doe" || first.Session.ID != repo.session.ID {
		t.Fatalf("first join = %+v, %v", first, err)
	}
	if repo.person.NormalizedDisplayName != "alex doe" || !validParticipantToken(first.Token) || repo.hash != hashParticipantToken(first.Token) || repo.hash == first.Token {
		t.Fatalf("first join stored incorrect identity or raw token")
	}
	second, err := svc.JoinOrResumeParticipant(ctx, JoinOrResumeParticipantInput{PublicSlug: "cafe-night", DisplayName: "alex doe"})
	if err != nil || second.Created || second.Participant.ID != first.Participant.ID || second.Token == first.Token || repo.creates != 1 || repo.rotates != 1 {
		t.Fatalf("name resume = %+v, %v; creates=%d rotates=%d", second, err, repo.creates, repo.rotates)
	}
	third, err := svc.JoinOrResumeParticipant(ctx, JoinOrResumeParticipantInput{
		PublicSlug: "cafe-night", DisplayName: "A different name", ExistingToken: second.Token,
	})
	if err != nil || third.Participant.ID != first.Participant.ID || third.Token != second.Token || repo.creates != 1 || repo.rotates != 1 {
		t.Fatalf("token resume = %+v, %v", third, err)
	}
	if _, err := svc.JoinOrResumeParticipant(ctx, JoinOrResumeParticipantInput{
		PublicSlug: "cafe-night", DisplayName: "Alex Doe", ExistingToken: first.Token,
	}); err != nil || repo.rotates != 2 {
		t.Fatalf("stale token did not fall back to name: %v", err)
	}
}

func TestParticipantSessionStates(t *testing.T) {
	svc, repo := newParticipantTestService()
	ctx := context.Background()
	joined, err := svc.JoinOrResumeParticipant(ctx, JoinOrResumeParticipantInput{PublicSlug: "cafe-night", DisplayName: "Alex"})
	if err != nil {
		t.Fatal(err)
	}
	repo.session.State = domain.SessionStateClosed
	if resumed, err := svc.JoinOrResumeParticipant(ctx, JoinOrResumeParticipantInput{
		PublicSlug: "cafe-night", DisplayName: "Wrong name", ExistingToken: joined.Token,
	}); err != nil || resumed.Participant.ID != joined.Participant.ID {
		t.Fatalf("closed-session token resume = %+v, %v", resumed, err)
	}
	if resumed, err := svc.JoinOrResumeParticipant(ctx, JoinOrResumeParticipantInput{
		PublicSlug: "cafe-night", DisplayName: "alex",
	}); err != nil || resumed.Participant.ID != joined.Participant.ID {
		t.Fatalf("closed-session name resume = %+v, %v", resumed, err)
	}
	if _, err := svc.JoinOrResumeParticipant(ctx, JoinOrResumeParticipantInput{
		PublicSlug: "cafe-night", DisplayName: "New guest",
	}); !errors.Is(err, ErrConflict) || repo.creates != 1 {
		t.Fatalf("closed-session new join = %v; creates=%d", err, repo.creates)
	}
	repo.session.State = domain.SessionStateDraft
	if _, err := svc.JoinOrResumeParticipant(ctx, JoinOrResumeParticipantInput{
		PublicSlug: "cafe-night", DisplayName: "Alex", ExistingToken: joined.Token,
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("draft-session join = %v", err)
	}
}

func TestParticipantJoinValidationAndMissingSlug(t *testing.T) {
	svc, repo := newParticipantTestService()
	for _, name := range []string{"", "  ", "bad\nname", strings.Repeat("a", 81)} {
		if _, err := svc.JoinOrResumeParticipant(context.Background(), JoinOrResumeParticipantInput{
			PublicSlug: "cafe-night", DisplayName: name,
		}); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("displayName %q = %v, want invalid input", name, err)
		}
	}
	if repo.creates != 0 {
		t.Fatalf("invalid names created %d participants", repo.creates)
	}
	if _, err := svc.JoinOrResumeParticipant(context.Background(), JoinOrResumeParticipantInput{
		PublicSlug: "missing", DisplayName: "Alex",
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing slug = %v, want not found", err)
	}
}

func TestParticipantSessionContext(t *testing.T) {
	svc, repo := newParticipantTestService()
	ctx := context.Background()
	joined, err := svc.JoinOrResumeParticipant(ctx, JoinOrResumeParticipantInput{PublicSlug: "cafe-night", DisplayName: "Alex"})
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range [][2]string{{repo.session.ID, ""}, {repo.session.ID, "bad-token"}, {"00000000-0000-0000-0000-000000000009", joined.Token}} {
		if _, err := svc.AuthenticateParticipant(ctx, input[0], input[1]); !errors.Is(err, ErrParticipantUnauthenticated) {
			t.Fatalf("AuthenticateParticipant(%q, token) = %v, want unauthenticated", input[0], err)
		}
	}
	identity, err := svc.AuthenticateParticipant(ctx, repo.session.ID, joined.Token)
	if err != nil || identity.ParticipantID != joined.Participant.ID {
		t.Fatalf("AuthenticateParticipant = %+v, %v", identity, err)
	}
	result, err := svc.GetParticipantSessionContext(ctx, identity)
	if err != nil || result.Session.Name != "Cafe Night" || result.Participant.DisplayName != "Alex" ||
		result.Balance != 0 || result.ActiveOrderCount != 0 {
		t.Fatalf("empty context = %+v, %v", result, err)
	}
	repo.balance = -3
	repo.activeOrderCount = 2
	result, err = svc.GetParticipantSessionContext(ctx, identity)
	if err != nil || result.Balance != -3 || result.ActiveOrderCount != 2 {
		t.Fatalf("signed context = %+v, %v", result, err)
	}
	repo.session.State = domain.SessionStateClosed
	identity, err = svc.AuthenticateParticipant(ctx, repo.session.ID, joined.Token)
	if err != nil || identity.SessionState != domain.SessionStateClosed {
		t.Fatalf("closed session auth = %+v, %v", identity, err)
	}
}
