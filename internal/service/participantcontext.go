package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

var ErrParticipantUnauthenticated = errors.New("invalid participant token")

type AuthenticatedParticipant struct {
	TenantID      string
	SessionID     string
	SessionName   string
	SessionState  domain.SessionState
	ParticipantID string
	DisplayName   string
}

type ParticipantSessionContext struct {
	Session struct {
		ID    string              `json:"id"`
		Name  string              `json:"name"`
		State domain.SessionState `json:"state"`
	} `json:"session"`
	Participant struct {
		ID          string `json:"id"`
		DisplayName string `json:"displayName"`
	} `json:"participant"`
	Balance          int64 `json:"balance"`
	ActiveOrderCount int64 `json:"activeOrderCount"`
	MaxUploadBytes   int64 `json:"maxUploadBytes"`
}

func (s *ParticipantService) AuthenticateParticipant(ctx context.Context, sessionID, token string) (AuthenticatedParticipant, error) {
	if !sessionIDPattern.MatchString(sessionID) || !validParticipantToken(token) {
		return AuthenticatedParticipant{}, ErrParticipantUnauthenticated
	}
	session, err := s.repository.GetParticipantSessionByID(ctx, sessionID)
	if errors.Is(err, store.ErrNotFound) {
		return AuthenticatedParticipant{}, ErrParticipantUnauthenticated
	}
	if err != nil {
		return AuthenticatedParticipant{}, fmt.Errorf("resolve participant session: %w", err)
	}
	participant, err := s.repository.GetParticipantByTokenHash(ctx, session.TenantID, session.ID, hashParticipantToken(token))
	if errors.Is(err, store.ErrNotFound) {
		return AuthenticatedParticipant{}, ErrParticipantUnauthenticated
	}
	if err != nil {
		return AuthenticatedParticipant{}, fmt.Errorf("authenticate participant: %w", err)
	}
	if !participant.IsActive {
		return AuthenticatedParticipant{}, ErrParticipantUnauthenticated
	}
	return AuthenticatedParticipant{
		TenantID: session.TenantID, SessionID: session.ID, SessionName: session.Name, SessionState: session.State,
		ParticipantID: participant.ID, DisplayName: participant.DisplayName,
	}, nil
}

func (s *ParticipantService) GetParticipantSessionContext(ctx context.Context, identity AuthenticatedParticipant) (ParticipantSessionContext, error) {
	balance, err := s.repository.GetParticipantBalance(ctx, identity.TenantID, identity.SessionID, identity.ParticipantID)
	if err != nil {
		return ParticipantSessionContext{}, fmt.Errorf("get participant balance: %w", err)
	}
	activeOrderCount, err := s.repository.CountActiveParticipantOrders(ctx, identity.TenantID, identity.SessionID, identity.ParticipantID)
	if err != nil {
		return ParticipantSessionContext{}, fmt.Errorf("count active participant orders: %w", err)
	}
	var result ParticipantSessionContext
	result.Session.ID = identity.SessionID
	result.Session.Name = identity.SessionName
	result.Session.State = identity.SessionState
	result.Participant.ID = identity.ParticipantID
	result.Participant.DisplayName = identity.DisplayName
	result.Balance = balance
	result.ActiveOrderCount = activeOrderCount
	return result, nil
}
