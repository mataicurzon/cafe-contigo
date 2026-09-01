package domain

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
