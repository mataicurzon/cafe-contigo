package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

type SessionRepository interface {
	ListSessions(context.Context, string) ([]domain.Session, error)
	CreateSession(context.Context, string, domain.Session) (domain.Session, error)
	GetSession(context.Context, string, string) (domain.Session, error)
	GetPublicSession(context.Context, string) (domain.PublicSession, error)
	UpdateSession(context.Context, string, string, domain.SessionChanges) (domain.Session, error)
	TransitionSession(context.Context, string, string, domain.SessionState, domain.SessionState) (domain.Session, error)
}

type SessionService struct{ repository SessionRepository }

func NewSessionService(repository SessionRepository) *SessionService {
	return &SessionService{repository: repository}
}

type GetParticipantSessionContextInput struct {
	SessionID     string
	ParticipantID string
}

func (s *SessionService) GetParticipantSessionContext(ctx context.Context, in GetParticipantSessionContextInput) error {
	return ErrNotImplemented
}

type CreateSessionInput struct {
	Name        string     `json:"name"`
	Description string     `json:"description"`
	PublicSlug  string     `json:"publicSlug"`
	StartsAt    *time.Time `json:"startsAt"`
	EndsAt      *time.Time `json:"endsAt"`
}

var publicSlugPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
var sessionIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func (s *SessionService) ListSessions(ctx context.Context, tenantID string) ([]domain.Session, error) {
	sessions, err := s.repository.ListSessions(ctx, tenantID)
	if err != nil {
		return nil, sessionError(err)
	}
	if sessions == nil {
		sessions = []domain.Session{}
	}
	return sessions, nil
}

func (s *SessionService) CreateSession(ctx context.Context, tenantID string, in CreateSessionInput) (domain.Session, error) {
	if err := validateSessionDetails(in.Name, in.Description, in.PublicSlug, in.StartsAt, in.EndsAt); err != nil {
		return domain.Session{}, err
	}
	session, err := s.repository.CreateSession(ctx, tenantID, domain.Session{
		Name: strings.TrimSpace(in.Name), Description: in.Description, PublicSlug: in.PublicSlug,
		StartsAt: in.StartsAt, EndsAt: in.EndsAt,
	})
	return session, sessionError(err)
}

func (s *SessionService) GetSession(ctx context.Context, tenantID, sessionID string) (domain.Session, error) {
	if err := validateSessionID(sessionID); err != nil {
		return domain.Session{}, err
	}
	session, err := s.repository.GetSession(ctx, tenantID, sessionID)
	return session, sessionError(err)
}

func (s *SessionService) GetPublicSession(ctx context.Context, publicSlug string) (domain.PublicSession, error) {
	session, err := s.repository.GetPublicSession(ctx, publicSlug)
	if errors.Is(err, store.ErrNotFound) {
		return domain.PublicSession{}, ErrNotFound
	}
	if err != nil {
		return domain.PublicSession{}, fmt.Errorf("get public session: %w", err)
	}
	return session, nil
}

func (s *SessionService) UpdateSession(ctx context.Context, tenantID, sessionID string, in domain.SessionChanges) (domain.Session, error) {
	if err := validateSessionID(sessionID); err != nil {
		return domain.Session{}, err
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" || strings.ContainsRune(name, 0) {
			return domain.Session{}, invalidInput("name must not be blank or contain null characters")
		}
		in.Name = &name
	}
	if in.Description != nil && strings.ContainsRune(*in.Description, 0) {
		return domain.Session{}, invalidInput("description must not contain null characters")
	}
	if in.PublicSlug != nil && !publicSlugPattern.MatchString(*in.PublicSlug) {
		return domain.Session{}, invalidInput("publicSlug must contain lowercase letters or digits separated by single hyphens")
	}
	if in.SetStartsAt && in.SetEndsAt && in.StartsAt != nil && in.EndsAt != nil && in.EndsAt.Before(*in.StartsAt) {
		return domain.Session{}, invalidInput("endsAt must not be before startsAt")
	}
	// PostgreSQL validates the combined planned times in the same atomic update,
	// including when just one timestamp is patched concurrently with another edit.
	if in.Name == nil && in.Description == nil && in.PublicSlug == nil && !in.SetStartsAt && !in.SetEndsAt {
		return s.GetSession(ctx, tenantID, sessionID)
	}
	session, err := s.repository.UpdateSession(ctx, tenantID, sessionID, in)
	return session, sessionError(err)
}

func (s *SessionService) OpenSession(ctx context.Context, tenantID, sessionID string) (domain.Session, error) {
	return s.transition(ctx, tenantID, sessionID, domain.SessionStateOpen)
}

func (s *SessionService) CloseSession(ctx context.Context, tenantID, sessionID string) (domain.Session, error) {
	return s.transition(ctx, tenantID, sessionID, domain.SessionStateClosed)
}

func (s *SessionService) transition(ctx context.Context, tenantID, sessionID string, next domain.SessionState) (domain.Session, error) {
	current, err := s.GetSession(ctx, tenantID, sessionID)
	if err != nil {
		return domain.Session{}, err
	}
	if !domain.CanTransitionSession(current.State, next) {
		return domain.Session{}, fmt.Errorf("%w: session cannot transition from %s to %s", ErrConflict, current.State, next)
	}
	session, err := s.repository.TransitionSession(ctx, tenantID, sessionID, current.State, next)
	return session, sessionError(err)
}

func validateSessionID(id string) error {
	if !sessionIDPattern.MatchString(id) {
		return invalidInput("sessionID must be a UUID")
	}
	return nil
}

func validateSessionDetails(name, description, slug string, startsAt, endsAt *time.Time) error {
	if strings.TrimSpace(name) == "" || strings.ContainsRune(name, 0) {
		return invalidInput("name must not be blank or contain null characters")
	}
	if strings.ContainsRune(description, 0) {
		return invalidInput("description must not contain null characters")
	}
	if !publicSlugPattern.MatchString(slug) {
		return invalidInput("publicSlug must contain lowercase letters or digits separated by single hyphens")
	}
	if startsAt != nil && endsAt != nil && endsAt.Before(*startsAt) {
		return invalidInput("endsAt must not be before startsAt")
	}
	return nil
}

func invalidInput(message string) error { return fmt.Errorf("%w: %s", ErrInvalidInput, message) }

func sessionError(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return ErrNotFound
	case errors.Is(err, store.ErrSessionSlugConflict):
		return fmt.Errorf("%w: publicSlug is already in use", ErrConflict)
	case errors.Is(err, store.ErrSessionStateConflict):
		return fmt.Errorf("%w: session state changed; refresh and try again", ErrConflict)
	case errors.Is(err, store.ErrSessionTimeOrder):
		return invalidInput("endsAt must not be before startsAt")
	default:
		return err
	}
}
