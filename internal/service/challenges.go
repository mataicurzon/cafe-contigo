package service

import "context"

type ChallengeService struct{}

func NewChallengeService() *ChallengeService { return &ChallengeService{} }

type ListChallengesInput struct {
	SessionID     string
	ParticipantID string
}

type CompleteChallengeInput struct {
	SessionID     string
	ChallengeID   string
	ParticipantID string
}

func (s *ChallengeService) ListChallenges(ctx context.Context, in ListChallengesInput) error {
	return ErrNotImplemented
}

func (s *ChallengeService) CompleteChallenge(ctx context.Context, in CompleteChallengeInput) error {
	return ErrNotImplemented
}
