package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

const maxPhotoCursorBytes = 512

type PhotoFeedRepository interface {
	GetSession(context.Context, string, string) (domain.Session, error)
	ListSharedChallengePhotos(context.Context, string, string, *store.PhotoCursor, int32) ([]domain.SessionPhoto, error)
	ListAdminChallengePhotos(context.Context, string, string, *store.PhotoCursor, int32) ([]domain.SessionPhoto, error)
}

type PhotoFeedService struct{ repository PhotoFeedRepository }

func NewPhotoFeedService(repository PhotoFeedRepository) *PhotoFeedService {
	return &PhotoFeedService{repository: repository}
}

type PhotoFeedOptions struct {
	Limit       int32
	Cursor      string
	VisibleOnly bool
}

type PhotoFeedItem struct {
	AssetID        string    `json:"assetID"`
	CompletionID   string    `json:"completionID"`
	ChallengeID    string    `json:"challengeID"`
	ChallengeTitle string    `json:"challengeTitle"`
	UploadedBy     string    `json:"uploadedBy"`
	CreatedAt      time.Time `json:"createdAt"`
	PreviewURL     string    `json:"previewURL"`
	ContentURL     string    `json:"contentURL"`
	Hidden         *bool     `json:"hidden,omitempty"`
}

type PhotoFeedPage struct {
	Items      []PhotoFeedItem `json:"items"`
	NextCursor *string         `json:"nextCursor"`
}

type photoFeedCursor struct {
	Version   int    `json:"v"`
	SessionID string `json:"s"`
	Scope     string `json:"scope"`
	CreatedAt string `json:"at"`
	AssetID   string `json:"id"`
}

func (s *PhotoFeedService) ListPhotos(ctx context.Context, viewer AssetViewer, in PhotoFeedOptions) (PhotoFeedPage, error) {
	page := PhotoFeedPage{Items: []PhotoFeedItem{}}
	if s == nil || s.repository == nil {
		return page, errors.New("photo feed is not configured")
	}
	if viewer.Admin == (viewer.ParticipantID != "") {
		return page, ErrNotFound
	}
	if err := validateSessionID(viewer.SessionID); err != nil {
		return page, err
	}
	if in.Limit < 1 || in.Limit > 100 {
		return page, invalidInput("limit must be between 1 and 100")
	}
	if in.VisibleOnly && !viewer.Admin {
		return page, invalidInput("visible filter is only available to admins")
	}
	scope := "participant"
	if viewer.Admin {
		scope = "admin"
		if in.VisibleOnly {
			scope = "admin-visible"
		}
	}
	cursor, err := decodePhotoFeedCursor(in.Cursor, viewer.SessionID, scope)
	if err != nil {
		return page, err
	}
	if _, err := s.repository.GetSession(ctx, viewer.TenantID, viewer.SessionID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return page, ErrNotFound
		}
		return page, fmt.Errorf("load photo feed session: %w", err)
	}
	var rows []domain.SessionPhoto
	if viewer.Admin && !in.VisibleOnly {
		rows, err = s.repository.ListAdminChallengePhotos(ctx, viewer.TenantID, viewer.SessionID, cursor, in.Limit+1)
	} else {
		rows, err = s.repository.ListSharedChallengePhotos(ctx, viewer.TenantID, viewer.SessionID, cursor, in.Limit+1)
	}
	if err != nil {
		return page, fmt.Errorf("list session photos: %w", err)
	}
	more := len(rows) > int(in.Limit)
	if more {
		rows = rows[:in.Limit]
	}
	base := "/api/sessions/" + viewer.SessionID
	if viewer.Admin {
		base = "/api/admin/sessions/" + viewer.SessionID
	}
	for _, row := range rows {
		item := PhotoFeedItem{
			AssetID: row.AssetID, CompletionID: row.CompletionID, ChallengeID: row.ChallengeID,
			ChallengeTitle: row.ChallengeTitle, UploadedBy: row.UploadedBy, CreatedAt: row.CreatedAt,
			PreviewURL: base + "/assets/" + row.AssetID + "/preview", ContentURL: base + "/assets/" + row.AssetID + "/content",
		}
		if viewer.Admin {
			hidden := row.Hidden
			item.Hidden = &hidden
		}
		page.Items = append(page.Items, item)
	}
	if more {
		last := rows[len(rows)-1]
		encoded, err := encodePhotoFeedCursor(photoFeedCursor{Version: 1, SessionID: viewer.SessionID, Scope: scope, CreatedAt: last.CreatedAt.UTC().Format(time.RFC3339Nano), AssetID: last.AssetID})
		if err != nil {
			return page, err
		}
		page.NextCursor = &encoded
	}
	return page, nil
}

func encodePhotoFeedCursor(cursor photoFeedCursor) (string, error) {
	data, err := json.Marshal(cursor)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(data), nil
}

func decodePhotoFeedCursor(value, sessionID, scope string) (*store.PhotoCursor, error) {
	if value == "" {
		return nil, nil
	}
	if len(value) > maxPhotoCursorBytes {
		return nil, invalidInput("invalid photo cursor")
	}
	data, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || len(data) > maxPhotoCursorBytes {
		return nil, invalidInput("invalid photo cursor")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var encoded photoFeedCursor
	if err := decoder.Decode(&encoded); err != nil {
		return nil, invalidInput("invalid photo cursor")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, invalidInput("invalid photo cursor")
	}
	if encoded.Version != 1 || encoded.SessionID != sessionID || encoded.Scope != scope || !sessionIDPattern.MatchString(encoded.AssetID) {
		return nil, invalidInput("invalid photo cursor")
	}
	at, err := time.Parse(time.RFC3339Nano, encoded.CreatedAt)
	if err != nil || at.IsZero() {
		return nil, invalidInput("invalid photo cursor")
	}
	return &store.PhotoCursor{CreatedAt: at.UTC(), AssetID: encoded.AssetID}, nil
}
