package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

type ParticipantRepository interface {
	GetSession(context.Context, string, string) (domain.Session, error)
	ListAdminParticipants(context.Context, string, string) ([]domain.ParticipantSummary, error)
	GetParticipantJoinSession(context.Context, string) (store.ParticipantSession, error)
	GetParticipantSessionByID(context.Context, string) (store.ParticipantSession, error)
	GetParticipantByTokenHash(context.Context, string, string, string) (store.Participant, error)
	GetParticipantByName(context.Context, string, string, string) (store.Participant, error)
	GetParticipantByID(context.Context, string, string, string) (store.Participant, error)
	CreateParticipant(context.Context, string, string, store.CreateParticipantInput) (store.Participant, error)
	RenameParticipant(context.Context, string, string, string, string, string) (store.Participant, error)
	SetParticipantActive(context.Context, string, string, string, bool) (store.Participant, error)
	RotateParticipantToken(context.Context, string, string, string, string, string) (store.Participant, error)
	GetParticipantBalance(context.Context, string, string, string) (int64, error)
	CountActiveParticipantOrders(context.Context, string, string, string) (int64, error)
	AdjustParticipantCurrency(context.Context, store.LedgerAdjustmentInput) (store.LedgerAdjustment, error)
	ListParticipantLedgerEntries(context.Context, string, string, string) ([]store.LedgerHistoryEntry, error)
}

func (s *ParticipantService) ListAdminParticipants(ctx context.Context, tenantID, sessionID string) ([]domain.ParticipantSummary, error) {
	if err := validateSessionID(sessionID); err != nil {
		return nil, err
	}
	if _, err := s.repository.GetSession(ctx, tenantID, sessionID); err != nil {
		return nil, sessionError(err)
	}
	result, err := s.repository.ListAdminParticipants(ctx, tenantID, sessionID)
	if result == nil {
		result = []domain.ParticipantSummary{}
	}
	return result, err
}

type ParticipantService struct{ repository ParticipantRepository }

func NewParticipantService(repository ParticipantRepository) *ParticipantService {
	return &ParticipantService{repository: repository}
}

func (s *ParticipantService) CreateAdminParticipant(ctx context.Context, tenantID, sessionID, rawName string) (domain.ParticipantRecord, error) {
	if err := validateSessionID(sessionID); err != nil {
		return domain.ParticipantRecord{}, err
	}
	displayName, normalizedName, err := normalizeDisplayName(rawName)
	if err != nil {
		return domain.ParticipantRecord{}, err
	}
	session, err := s.repository.GetSession(ctx, tenantID, sessionID)
	if err != nil {
		return domain.ParticipantRecord{}, sessionError(err)
	}
	if session.State != domain.SessionStateOpen {
		return domain.ParticipantRecord{}, fmt.Errorf("%w: session is not open", ErrConflict)
	}
	participant, err := s.repository.CreateParticipant(ctx, tenantID, sessionID, store.CreateParticipantInput{
		DisplayName: displayName, NormalizedDisplayName: normalizedName,
	})
	if errors.Is(err, store.ErrNotFound) {
		return domain.ParticipantRecord{}, fmt.Errorf("%w: session is not open", ErrConflict)
	}
	return participantRecord(participant), participantAdminError(err)
}

func (s *ParticipantService) RenameAdminParticipant(ctx context.Context, tenantID, sessionID, participantID, rawName string) (domain.ParticipantRecord, error) {
	if err := validateAdminParticipantIDs(sessionID, participantID); err != nil {
		return domain.ParticipantRecord{}, err
	}
	displayName, normalizedName, err := normalizeDisplayName(rawName)
	if err != nil {
		return domain.ParticipantRecord{}, err
	}
	if err := s.validateAdminParticipantSession(ctx, tenantID, sessionID); err != nil {
		return domain.ParticipantRecord{}, err
	}
	participant, err := s.repository.RenameParticipant(ctx, tenantID, sessionID, participantID, displayName, normalizedName)
	return participantRecord(participant), participantAdminError(err)
}

func (s *ParticipantService) SetAdminParticipantActive(ctx context.Context, tenantID, sessionID, participantID string, active bool) (domain.ParticipantRecord, error) {
	if err := validateAdminParticipantIDs(sessionID, participantID); err != nil {
		return domain.ParticipantRecord{}, err
	}
	if err := s.validateAdminParticipantSession(ctx, tenantID, sessionID); err != nil {
		return domain.ParticipantRecord{}, err
	}
	participant, err := s.repository.SetParticipantActive(ctx, tenantID, sessionID, participantID, active)
	return participantRecord(participant), participantAdminError(err)
}

func (s *ParticipantService) validateAdminParticipantSession(ctx context.Context, tenantID, sessionID string) error {
	session, err := s.repository.GetSession(ctx, tenantID, sessionID)
	if err != nil {
		return sessionError(err)
	}
	if session.State != domain.SessionStateOpen && session.State != domain.SessionStateClosed {
		return fmt.Errorf("%w: session is not available for participant changes", ErrConflict)
	}
	return nil
}

func validateAdminParticipantIDs(sessionID, participantID string) error {
	if err := validateSessionID(sessionID); err != nil {
		return err
	}
	if err := validateSessionID(participantID); err != nil {
		return invalidInput("participantID must be a UUID")
	}
	return nil
}

func participantRecord(participant store.Participant) domain.ParticipantRecord {
	return domain.ParticipantRecord{
		ID: participant.ID, DisplayName: participant.DisplayName, IsActive: participant.IsActive,
		JoinedAt: participant.JoinedAt, LastSeenAt: participant.LastSeenAt,
	}
}

func participantAdminError(err error) error {
	switch {
	case errors.Is(err, store.ErrParticipantNameConflict), errors.Is(err, store.ErrParticipantStateConflict):
		return fmt.Errorf("%w: %v", ErrConflict, err)
	case errors.Is(err, store.ErrNotFound):
		return ErrNotFound
	default:
		return err
	}
}

type JoinOrResumeParticipantInput struct {
	PublicSlug    string
	DisplayName   string
	ExistingToken string
}

type JoinedParticipant struct {
	ID          string    `json:"id"`
	DisplayName string    `json:"displayName"`
	JoinedAt    time.Time `json:"joinedAt"`
}

type JoinedSession struct {
	ID    string              `json:"id"`
	Name  string              `json:"name"`
	State domain.SessionState `json:"state"`
}

type JoinOrResumeParticipantResult struct {
	Participant JoinedParticipant `json:"participant"`
	Session     JoinedSession     `json:"session"`
	Token       string            `json:"-"`
	Created     bool              `json:"-"`
}

type LedgerAdjustmentInput struct {
	TenantID      string
	SessionID     string
	ParticipantID string
	Amount        int64
	Note          string
}

type LedgerAdjustmentEntry struct {
	ID        string              `json:"id"`
	Amount    int32               `json:"amount"`
	Reason    domain.LedgerReason `json:"reason"`
	Note      string              `json:"note"`
	CreatedAt time.Time           `json:"createdAt"`
}

type LedgerAdjustmentResult struct {
	LedgerEntry LedgerAdjustmentEntry `json:"ledgerEntry"`
	Balance     int64                 `json:"balance"`
}

func (s *ParticipantService) ListAdminParticipantLedger(ctx context.Context, tenantID, sessionID, participantID string) ([]LedgerAdjustmentEntry, error) {
	if err := validateAdminParticipantIDs(sessionID, participantID); err != nil {
		return nil, err
	}
	if _, err := s.repository.GetSession(ctx, tenantID, sessionID); err != nil {
		return nil, sessionError(err)
	}
	if _, err := s.repository.GetParticipantByID(ctx, tenantID, sessionID, participantID); err != nil {
		return nil, participantAdminError(err)
	}
	rows, err := s.repository.ListParticipantLedgerEntries(ctx, tenantID, sessionID, participantID)
	if err != nil {
		return nil, err
	}
	entries := make([]LedgerAdjustmentEntry, 0, len(rows))
	for _, row := range rows {
		entries = append(entries, LedgerAdjustmentEntry{
			ID: row.ID, Amount: row.Amount, Reason: row.Reason, Note: row.Note, CreatedAt: row.CreatedAt,
		})
	}
	return entries, nil
}

func (s *ParticipantService) JoinOrResumeParticipant(ctx context.Context, in JoinOrResumeParticipantInput) (JoinOrResumeParticipantResult, error) {
	displayName, normalizedName, err := normalizeDisplayName(in.DisplayName)
	if err != nil {
		return JoinOrResumeParticipantResult{}, err
	}
	session, err := s.repository.GetParticipantJoinSession(ctx, in.PublicSlug)
	if errors.Is(err, store.ErrNotFound) {
		return JoinOrResumeParticipantResult{}, ErrNotFound
	}
	if err != nil {
		return JoinOrResumeParticipantResult{}, fmt.Errorf("resolve participant session: %w", err)
	}
	if session.State != domain.SessionStateOpen && session.State != domain.SessionStateClosed {
		return JoinOrResumeParticipantResult{}, fmt.Errorf("%w: session is not available for participants", ErrConflict)
	}
	if validParticipantToken(in.ExistingToken) {
		participant, err := s.repository.GetParticipantByTokenHash(ctx, session.TenantID, session.ID, hashParticipantToken(in.ExistingToken))
		if err == nil {
			return joinResult(session, participant, in.ExistingToken, false), nil
		}
		if !errors.Is(err, store.ErrNotFound) {
			return JoinOrResumeParticipantResult{}, fmt.Errorf("look up participant token: %w", err)
		}
	}
	participant, err := s.repository.GetParticipantByName(ctx, session.TenantID, session.ID, normalizedName)
	if err == nil {
		if !participant.IsActive {
			return JoinOrResumeParticipantResult{}, fmt.Errorf("%w: participant is inactive", ErrParticipantInactive)
		}
		return s.resumeByName(ctx, session, participant)
	}
	if !errors.Is(err, store.ErrNotFound) {
		return JoinOrResumeParticipantResult{}, fmt.Errorf("look up participant name: %w", err)
	}
	if session.State != domain.SessionStateOpen {
		return JoinOrResumeParticipantResult{}, fmt.Errorf("%w: session is closed to new participants", ErrConflict)
	}
	token, err := newParticipantToken()
	if err != nil {
		return JoinOrResumeParticipantResult{}, err
	}
	participant, err = s.repository.CreateParticipant(ctx, session.TenantID, session.ID, store.CreateParticipantInput{
		DisplayName: displayName, NormalizedDisplayName: normalizedName, TokenHash: hashParticipantToken(token),
	})
	if errors.Is(err, store.ErrParticipantNameConflict) {
		// The database uniqueness constraint decides concurrent same-name joins.
		participant, err = s.repository.GetParticipantByName(ctx, session.TenantID, session.ID, normalizedName)
		if err == nil {
			if !participant.IsActive {
				return JoinOrResumeParticipantResult{}, fmt.Errorf("%w: participant is inactive", ErrParticipantInactive)
			}
			return s.resumeByName(ctx, session, participant)
		}
	}
	if errors.Is(err, store.ErrNotFound) {
		// The guarded INSERT found that the session closed after the lookup.
		return JoinOrResumeParticipantResult{}, fmt.Errorf("%w: session is closed to new participants", ErrConflict)
	}
	if err != nil {
		return JoinOrResumeParticipantResult{}, fmt.Errorf("create participant: %w", err)
	}
	return joinResult(session, participant, token, true), nil
}

func (s *ParticipantService) resumeByName(ctx context.Context, session store.ParticipantSession, participant store.Participant) (JoinOrResumeParticipantResult, error) {
	token, err := newParticipantToken()
	if err != nil {
		return JoinOrResumeParticipantResult{}, err
	}
	normalizedName := participant.NormalizedDisplayName
	participant, err = s.repository.RotateParticipantToken(ctx, session.TenantID, session.ID, participant.ID, normalizedName, hashParticipantToken(token))
	if errors.Is(err, store.ErrNotFound) {
		current, lookupErr := s.repository.GetParticipantByName(ctx, session.TenantID, session.ID, normalizedName)
		if lookupErr == nil && !current.IsActive {
			return JoinOrResumeParticipantResult{}, ErrParticipantInactive
		}
		if lookupErr != nil && !errors.Is(lookupErr, store.ErrNotFound) {
			return JoinOrResumeParticipantResult{}, fmt.Errorf("check participant after token rotation: %w", lookupErr)
		}
		return JoinOrResumeParticipantResult{}, ErrParticipantIdentityChanged
	}
	if err != nil {
		return JoinOrResumeParticipantResult{}, fmt.Errorf("rotate participant token: %w", err)
	}
	return joinResult(session, participant, token, false), nil
}

func joinResult(session store.ParticipantSession, participant store.Participant, token string, created bool) JoinOrResumeParticipantResult {
	return JoinOrResumeParticipantResult{
		Participant: JoinedParticipant{ID: participant.ID, DisplayName: participant.DisplayName, JoinedAt: participant.JoinedAt},
		Session:     JoinedSession{ID: session.ID, Name: session.Name, State: session.State},
		Token:       token, Created: created,
	}
}

func normalizeDisplayName(raw string) (string, string, error) {
	if !utf8.ValidString(raw) {
		return "", "", invalidInput("displayName must be valid UTF-8")
	}
	for _, character := range raw {
		if unicode.IsControl(character) {
			return "", "", invalidInput("displayName must not contain control characters")
		}
	}
	displayName := strings.Join(strings.Fields(raw), " ")
	if displayName == "" || utf8.RuneCountInString(displayName) > 80 {
		return "", "", invalidInput("displayName must contain 1 to 80 characters")
	}
	return displayName, strings.ToLower(displayName), nil
}

func newParticipantToken() (string, error) {
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return "", fmt.Errorf("generate participant token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(secret[:]), nil
}

func hashParticipantToken(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

func validParticipantToken(token string) bool {
	if len(token) != 43 {
		return false
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(token)
	return err == nil && len(decoded) == 32
}

func (s *ParticipantService) CreateLedgerAdjustment(ctx context.Context, in LedgerAdjustmentInput) (LedgerAdjustmentResult, error) {
	if err := validateAdminParticipantIDs(in.SessionID, in.ParticipantID); err != nil {
		return LedgerAdjustmentResult{}, err
	}
	if in.Amount == 0 || in.Amount < math.MinInt32 || in.Amount > math.MaxInt32 {
		return LedgerAdjustmentResult{}, invalidInput("amount must be a non-zero signed 32-bit integer")
	}
	if !utf8.ValidString(in.Note) {
		return LedgerAdjustmentResult{}, invalidInput("note must be valid UTF-8")
	}
	for _, character := range in.Note {
		if unicode.IsControl(character) {
			return LedgerAdjustmentResult{}, invalidInput("note must not contain control characters")
		}
	}
	note := strings.TrimSpace(in.Note)
	if note == "" {
		return LedgerAdjustmentResult{}, invalidInput("note is required")
	}
	adjustment, err := s.repository.AdjustParticipantCurrency(ctx, store.LedgerAdjustmentInput{
		TenantID: in.TenantID, SessionID: in.SessionID, ParticipantID: in.ParticipantID,
		Amount: int32(in.Amount), Note: note,
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			return LedgerAdjustmentResult{}, ErrNotFound
		case errors.Is(err, store.ErrAdjustmentSessionState):
			return LedgerAdjustmentResult{}, fmt.Errorf("%w: session is not open or closed", ErrConflict)
		case errors.Is(err, store.ErrInsufficientBalance):
			return LedgerAdjustmentResult{}, ErrInsufficientBalance
		case errors.Is(err, store.ErrBalanceOverflow):
			return LedgerAdjustmentResult{}, fmt.Errorf("%w: balance would overflow", ErrRuleViolation)
		case errors.Is(err, store.ErrAdjustmentAmount):
			return LedgerAdjustmentResult{}, invalidInput("amount must be non-zero")
		default:
			return LedgerAdjustmentResult{}, err
		}
	}
	return LedgerAdjustmentResult{
		LedgerEntry: LedgerAdjustmentEntry{ID: adjustment.ID, Amount: adjustment.Amount,
			Reason: adjustment.Reason, Note: adjustment.Note, CreatedAt: adjustment.CreatedAt},
		Balance: adjustment.Balance,
	}, nil
}
