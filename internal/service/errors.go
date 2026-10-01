package service

import "errors"

var (
	ErrInvalidInput               = errors.New("invalid input")
	ErrNotFound                   = errors.New("resource not found")
	ErrConflict                   = errors.New("resource conflict")
	ErrRuleViolation              = errors.New("rule violation")
	ErrInsufficientBalance        = errors.New("insufficient balance")
	ErrParticipantNameTaken       = errors.New("participant name taken")
	ErrParticipantInactive        = errors.New("participant inactive")
	ErrParticipantIdentityChanged = errors.New("participant identity changed")
)
