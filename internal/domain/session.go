package domain

type SessionState string

const (
	SessionStateDraft    SessionState = "DRAFT"
	SessionStateOpen     SessionState = "OPEN"
	SessionStateClosed   SessionState = "CLOSED"
	SessionStateArchived SessionState = "ARCHIVED"
)
