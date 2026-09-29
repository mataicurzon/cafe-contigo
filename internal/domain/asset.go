package domain

import "time"

type AssetPurpose string

const (
	AssetPurposeChallengeEvidence AssetPurpose = "CHALLENGE_EVIDENCE"
	AssetPurposeMenuPhoto         AssetPurpose = "MENU_PHOTO"
	AssetPurposeParticipantPhoto  AssetPurpose = "PARTICIPANT_PHOTO"
)

// Asset is private metadata for locating and verifying stored files.
type Asset struct {
	ID, TenantID, SessionID string
	ParticipantID           *string
	Purpose                 AssetPurpose
	OriginalStorageKey      string
	PreviewStorageKey       string
	OriginalFilename        string
	ContentType             string
	ByteSize                int64
	ContentSHA256           []byte
	PreviewContentType      string
	PreviewByteSize         int64
	PreviewSHA256           []byte
	CreatedAt               time.Time
	HiddenAt, DeletedAt     *time.Time
}

// SessionPhoto is safe to use in gallery responses: it contains no storage keys.
type SessionPhoto struct {
	AssetID, CompletionID, ChallengeID string
	ChallengeTitle, UploadedBy         string
	CreatedAt                          time.Time
	Hidden                             bool
}
