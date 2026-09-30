package domain

import "time"

type EvidenceType string

const (
	EvidenceTypeNone         EvidenceType = "NONE"
	EvidenceTypeText         EvidenceType = "TEXT"
	EvidenceTypePhoto        EvidenceType = "PHOTO"
	EvidenceTypeTextAndPhoto EvidenceType = "TEXT_AND_PHOTO"
)

type RepeatPolicy string

const (
	RepeatPolicyOncePerParticipant RepeatPolicy = "ONCE_PER_PARTICIPANT"
	RepeatPolicyRepeatable         RepeatPolicy = "REPEATABLE"
)

type Challenge struct {
	ID           string       `json:"id"`
	Title        string       `json:"title"`
	Description  string       `json:"description"`
	RewardAmount int32        `json:"rewardAmount"`
	EvidenceType EvidenceType `json:"evidenceType"`
	RepeatPolicy RepeatPolicy `json:"repeatPolicy"`
	SortOrder    int32        `json:"sortOrder"`
	IsActive     bool         `json:"isActive"`
	CreatedAt    time.Time    `json:"createdAt"`
	UpdatedAt    time.Time    `json:"updatedAt"`
}

// ChallengeChanges preserves omitted fields in PATCH requests.
type ChallengeChanges struct {
	Title        *string
	Description  *string
	RewardAmount *int32
	EvidenceType *EvidenceType
	RepeatPolicy *RepeatPolicy
	SortOrder    *int32
	IsActive     *bool
}

type ParticipantChallenge struct {
	ID           string       `json:"id"`
	Title        string       `json:"title"`
	Description  string       `json:"description"`
	RewardAmount int32        `json:"rewardAmount"`
	EvidenceType EvidenceType `json:"evidenceType"`
	RepeatPolicy RepeatPolicy `json:"repeatPolicy"`
	Completed    bool         `json:"completed"`
}

type ChallengeCompletionHistory struct {
	ID             string    `json:"id"`
	ChallengeID    string    `json:"challengeID"`
	ChallengeTitle string    `json:"challengeTitle"`
	CompletedAt    time.Time `json:"completedAt"`
	EarnedAmount   int32     `json:"earnedAmount"`
	PhotoAssetID   *string   `json:"photoAssetID"`
}
