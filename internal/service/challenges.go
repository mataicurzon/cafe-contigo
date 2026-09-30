package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

type ChallengeRepository interface {
	GetSession(context.Context, string, string) (domain.Session, error)
	ListParticipantChallenges(context.Context, string, string, string) ([]domain.ParticipantChallenge, error)
	ListParticipantCompletionHistory(context.Context, string, string, string) ([]domain.ChallengeCompletionHistory, error)
	ListAdminChallenges(context.Context, string, string) ([]domain.Challenge, error)
	CreateChallenge(context.Context, string, string, domain.Challenge) (domain.Challenge, error)
	GetChallenge(context.Context, string, string, string) (domain.Challenge, error)
	UpdateChallenge(context.Context, string, string, string, domain.ChallengeChanges) (domain.Challenge, error)
	DeleteChallenge(context.Context, string, string, string) (*domain.Challenge, error)
	CompleteChallenge(context.Context, store.CompleteChallengeInput) (store.CompletedChallenge, error)
}

type ChallengeService struct {
	repository ChallengeRepository
	photo      *PhotoChallengeSupport
}

func NewChallengeService(repository ChallengeRepository, photo ...PhotoChallengeSupport) *ChallengeService {
	s := &ChallengeService{repository: repository}
	if len(photo) > 0 {
		s.photo = &photo[0]
	}
	return s
}

type CreateChallengeInput struct {
	Title        string              `json:"title"`
	Description  string              `json:"description"`
	RewardAmount *int32              `json:"rewardAmount"`
	EvidenceType domain.EvidenceType `json:"evidenceType"`
	RepeatPolicy domain.RepeatPolicy `json:"repeatPolicy"`
	SortOrder    int32               `json:"sortOrder"`
	IsActive     *bool               `json:"isActive"`
}

func (s *ChallengeService) ListAdminChallenges(ctx context.Context, tenantID, sessionID string) ([]domain.Challenge, error) {
	if err := validateSessionID(sessionID); err != nil {
		return nil, err
	}
	if _, err := s.repository.GetSession(ctx, tenantID, sessionID); err != nil {
		return nil, challengeError(err)
	}
	challenges, err := s.repository.ListAdminChallenges(ctx, tenantID, sessionID)
	if challenges == nil {
		challenges = []domain.Challenge{}
	}
	return challenges, challengeError(err)
}

func (s *ChallengeService) CreateAdminChallenge(ctx context.Context, tenantID, sessionID string, in CreateChallengeInput) (domain.Challenge, error) {
	if err := validateSessionID(sessionID); err != nil {
		return domain.Challenge{}, err
	}
	if err := validateChallengeTitle(in.Title); err != nil {
		return domain.Challenge{}, err
	}
	if strings.ContainsRune(in.Description, 0) {
		return domain.Challenge{}, invalidInput("description must not contain null characters")
	}
	if in.RewardAmount == nil || *in.RewardAmount < 0 {
		return domain.Challenge{}, invalidInput("rewardAmount must be a non-negative integer")
	}
	if err := validateChallengeEnums(in.EvidenceType, in.RepeatPolicy); err != nil {
		return domain.Challenge{}, err
	}
	active := true
	if in.IsActive != nil {
		active = *in.IsActive
	}
	challenge, err := s.repository.CreateChallenge(ctx, tenantID, sessionID, domain.Challenge{
		Title: strings.TrimSpace(in.Title), Description: in.Description,
		RewardAmount: *in.RewardAmount, EvidenceType: in.EvidenceType,
		RepeatPolicy: in.RepeatPolicy, SortOrder: in.SortOrder, IsActive: active,
	})
	return challenge, challengeError(err)
}

func (s *ChallengeService) UpdateAdminChallenge(ctx context.Context, tenantID, sessionID, challengeID string, changes domain.ChallengeChanges) (domain.Challenge, error) {
	if err := validateChallengeIDs(sessionID, challengeID); err != nil {
		return domain.Challenge{}, err
	}
	if changes.Title != nil {
		if err := validateChallengeTitle(*changes.Title); err != nil {
			return domain.Challenge{}, err
		}
		trimmed := strings.TrimSpace(*changes.Title)
		changes.Title = &trimmed
	}
	if changes.Description != nil && strings.ContainsRune(*changes.Description, 0) {
		return domain.Challenge{}, invalidInput("description must not contain null characters")
	}
	if changes.RewardAmount != nil && *changes.RewardAmount < 0 {
		return domain.Challenge{}, invalidInput("rewardAmount must be non-negative")
	}
	if changes.EvidenceType != nil && !supportedChallengeEvidence(*changes.EvidenceType) {
		return domain.Challenge{}, invalidInput("evidenceType must be NONE, TEXT, PHOTO, or TEXT_AND_PHOTO")
	}
	if changes.RepeatPolicy != nil && !supportedChallengeRepeat(*changes.RepeatPolicy) {
		return domain.Challenge{}, invalidInput("repeatPolicy must be ONCE_PER_PARTICIPANT or REPEATABLE")
	}
	if changes == (domain.ChallengeChanges{}) {
		challenge, err := s.repository.GetChallenge(ctx, tenantID, sessionID, challengeID)
		return challenge, challengeError(err)
	}
	challenge, err := s.repository.UpdateChallenge(ctx, tenantID, sessionID, challengeID, changes)
	return challenge, challengeError(err)
}

func (s *ChallengeService) DeleteAdminChallenge(ctx context.Context, tenantID, sessionID, challengeID string) (*domain.Challenge, error) {
	if err := validateChallengeIDs(sessionID, challengeID); err != nil {
		return nil, err
	}
	challenge, err := s.repository.DeleteChallenge(ctx, tenantID, sessionID, challengeID)
	return challenge, challengeError(err)
}

func validateChallengeIDs(sessionID, challengeID string) error {
	if err := validateSessionID(sessionID); err != nil {
		return err
	}
	if err := validateSessionID(challengeID); err != nil {
		return invalidInput("challengeID must be a UUID")
	}
	return nil
}

func validateChallengeTitle(title string) error {
	if strings.TrimSpace(title) == "" || strings.ContainsRune(title, 0) {
		return invalidInput("title must not be blank or contain null characters")
	}
	return nil
}

func validateChallengeEnums(evidence domain.EvidenceType, repeat domain.RepeatPolicy) error {
	if !supportedChallengeEvidence(evidence) {
		return invalidInput("evidenceType must be NONE, TEXT, PHOTO, or TEXT_AND_PHOTO")
	}
	if !supportedChallengeRepeat(repeat) {
		return invalidInput("repeatPolicy must be ONCE_PER_PARTICIPANT or REPEATABLE")
	}
	return nil
}

func supportedChallengeEvidence(value domain.EvidenceType) bool {
	return value == domain.EvidenceTypeNone || value == domain.EvidenceTypeText || value == domain.EvidenceTypePhoto || value == domain.EvidenceTypeTextAndPhoto
}

func supportedChallengeRepeat(value domain.RepeatPolicy) bool {
	return value == domain.RepeatPolicyOncePerParticipant || value == domain.RepeatPolicyRepeatable
}

func challengeError(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	}
	return err
}

type CompleteChallengeInput struct {
	Identity    AuthenticatedParticipant
	ChallengeID string
	Response    json.RawMessage
}

type ChallengeCompletionResult struct {
	Completion  CompletionSummary `json:"completion"`
	LedgerEntry *RewardSummary    `json:"ledgerEntry"`
	Balance     int64             `json:"balance"`
}

type CompletionSummary struct {
	ID           string    `json:"id"`
	CompletedAt  time.Time `json:"completedAt"`
	PhotoAssetID *string   `json:"photoAssetID"`
}

type RewardSummary struct {
	ID     string `json:"id"`
	Amount int32  `json:"amount"`
}

func (s *ChallengeService) ListChallenges(ctx context.Context, identity AuthenticatedParticipant) ([]domain.ParticipantChallenge, error) {
	result, err := s.repository.ListParticipantChallenges(ctx, identity.TenantID, identity.SessionID, identity.ParticipantID)
	if result == nil {
		result = []domain.ParticipantChallenge{}
	}
	return result, err
}

func (s *ChallengeService) ListCompletionHistory(ctx context.Context, identity AuthenticatedParticipant) ([]domain.ChallengeCompletionHistory, error) {
	result, err := s.repository.ListParticipantCompletionHistory(ctx, identity.TenantID, identity.SessionID, identity.ParticipantID)
	if result == nil {
		result = []domain.ChallengeCompletionHistory{}
	}
	return result, err
}

func (s *ChallengeService) CompleteChallenge(ctx context.Context, in CompleteChallengeInput) (ChallengeCompletionResult, error) {
	if err := validateSessionID(in.ChallengeID); err != nil {
		return ChallengeCompletionResult{}, invalidInput("challengeID must be a UUID")
	}
	completed, err := s.repository.CompleteChallenge(ctx, store.CompleteChallengeInput{
		TenantID: in.Identity.TenantID, SessionID: in.Identity.SessionID,
		ParticipantID: in.Identity.ParticipantID, ChallengeID: in.ChallengeID,
		Response: in.Response,
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			return ChallengeCompletionResult{}, ErrNotFound
		case errors.Is(err, store.ErrSessionNotOpen):
			return ChallengeCompletionResult{}, fmt.Errorf("%w: session is not open", ErrConflict)
		case errors.Is(err, store.ErrChallengeRule):
			return ChallengeCompletionResult{}, fmt.Errorf("%w: %s", ErrRuleViolation,
				strings.TrimPrefix(err.Error(), store.ErrChallengeRule.Error()+": "))
		case errors.Is(err, store.ErrInvalidChallengeResponse):
			return ChallengeCompletionResult{}, invalidInput(err.Error())
		default:
			return ChallengeCompletionResult{}, err
		}
	}
	var result ChallengeCompletionResult
	result.Completion.ID = completed.ID
	result.Completion.CompletedAt = completed.CompletedAt
	if completed.PhotoAssetID != "" {
		result.Completion.PhotoAssetID = &completed.PhotoAssetID
	}
	if completed.LedgerID != "" {
		result.LedgerEntry = &RewardSummary{ID: completed.LedgerID, Amount: completed.RewardAmount}
	}
	result.Balance = completed.Balance
	return result, nil
}
