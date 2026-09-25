package domain

import "time"

type ParticipantSummary struct {
	ID                       string    `json:"id"`
	DisplayName              string    `json:"displayName"`
	Balance                  int64     `json:"balance"`
	ChallengeCompletionCount int64     `json:"challengeCompletionCount"`
	OrderCount               int64     `json:"orderCount"`
	JoinedAt                 time.Time `json:"joinedAt"`
	LastSeenAt               time.Time `json:"lastSeenAt"`
}
