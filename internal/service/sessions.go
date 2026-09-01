package service

import "context"

type SessionService struct{}

func NewSessionService() *SessionService { return &SessionService{} }

type GetParticipantSessionContextInput struct {
	SessionID     string
	ParticipantID string
}

type CreateSessionInput struct {
	Name        string
	Description string
	PublicSlug  string
}

func (s *SessionService) GetParticipantSessionContext(ctx context.Context, in GetParticipantSessionContextInput) error {
	return ErrNotImplemented
}

func (s *SessionService) CreateSession(ctx context.Context, in CreateSessionInput) error {
	return ErrNotImplemented
}
