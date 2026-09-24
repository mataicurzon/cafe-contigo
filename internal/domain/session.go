package domain

import "time"

type SessionState string

const (
	SessionStateDraft    SessionState = "DRAFT"
	SessionStateOpen     SessionState = "OPEN"
	SessionStateClosed   SessionState = "CLOSED"
	SessionStateArchived SessionState = "ARCHIVED"
)

type Session struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Description string       `json:"description"`
	PublicSlug  string       `json:"publicSlug"`
	State       SessionState `json:"state"`
	StartsAt    *time.Time   `json:"startsAt"`
	EndsAt      *time.Time   `json:"endsAt"`
	OpenedAt    *time.Time   `json:"openedAt"`
	ClosedAt    *time.Time   `json:"closedAt"`
	CreatedAt   time.Time    `json:"createdAt"`
	UpdatedAt   time.Time    `json:"updatedAt"`
}

// SessionChanges preserves omitted fields and distinguishes clearing a planned
// timestamp from leaving it unchanged.
type SessionChanges struct {
	Name        *string
	Description *string
	PublicSlug  *string
	StartsAt    *time.Time
	EndsAt      *time.Time
	SetStartsAt bool
	SetEndsAt   bool
}

func CanTransitionSession(from, to SessionState) bool {
	return to == SessionStateOpen && (from == SessionStateDraft || from == SessionStateClosed) ||
		to == SessionStateClosed && from == SessionStateOpen
}
