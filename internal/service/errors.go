package service

import "errors"

var ErrNotImplemented = errors.New("not implemented")

var (
	ErrInvalidInput               = errors.New("invalid input")
	ErrNotFound                   = errors.New("resource not found")
	ErrConflict                   = errors.New("resource conflict")
	ErrRuleViolation              = errors.New("rule violation")
	ErrInsufficientBalance        = errors.New("insufficient balance")
	ErrParticipantInactive        = errors.New("participant inactive")
	ErrParticipantIdentityChanged = errors.New("participant identity changed")
)
