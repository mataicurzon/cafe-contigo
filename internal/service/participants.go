package service

import "context"

type ParticipantService struct{}

func NewParticipantService() *ParticipantService { return &ParticipantService{} }

type JoinOrResumeParticipantInput struct {
	PublicSlug    string
	DisplayName   string
	ExistingToken string
}

type LedgerAdjustmentInput struct {
	SessionID     string
	ParticipantID string
	Amount        int
	Note          string
}

func (s *ParticipantService) JoinOrResumeParticipant(ctx context.Context, in JoinOrResumeParticipantInput) error {
	return ErrNotImplemented
}

func (s *ParticipantService) CreateLedgerAdjustment(ctx context.Context, in LedgerAdjustmentInput) error {
	return ErrNotImplemented
}
