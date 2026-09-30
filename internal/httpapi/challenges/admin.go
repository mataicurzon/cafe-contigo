package challenges

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

type AdminChallengeService interface {
	ListAdminChallenges(context.Context, string, string) ([]domain.Challenge, error)
	CreateAdminChallenge(context.Context, string, string, service.CreateChallengeInput) (domain.Challenge, error)
	UpdateAdminChallenge(context.Context, string, string, string, domain.ChallengeChanges) (domain.Challenge, error)
	DeleteAdminChallenge(context.Context, string, string, string) (*domain.Challenge, error)
}

type ChallengeService interface {
	AdminChallengeService
	ListChallenges(context.Context, service.AuthenticatedParticipant) ([]domain.ParticipantChallenge, error)
	ListCompletionHistory(context.Context, service.AuthenticatedParticipant) ([]domain.ChallengeCompletionHistory, error)
	CompleteChallenge(context.Context, service.CompleteChallengeInput) (service.ChallengeCompletionResult, error)
	PreparePhoto(context.Context, service.PhotoInput) (*service.PreparedPhoto, error)
	CompletePhotoChallenge(context.Context, service.CompletePhotoChallengeInput) (service.ChallengeCompletionResult, error)
}

func (h *Handler) listAdminChallenges(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := h.tenantID(w, r)
	if !ok {
		return
	}
	result, err := h.service.ListAdminChallenges(r.Context(), tenantID, chi.URLParam(r, "sessionID"))
	if err != nil {
		h.writeError(w, err)
		return
	}
	response.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) createAdminChallenge(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := h.tenantID(w, r)
	if !ok {
		return
	}
	var input service.CreateChallengeInput
	if !decodeJSON(w, r, &input) {
		return
	}
	result, err := h.service.CreateAdminChallenge(r.Context(), tenantID, chi.URLParam(r, "sessionID"), input)
	if err != nil {
		h.writeError(w, err)
		return
	}
	w.Header().Set("Location", "/api/admin/sessions/"+chi.URLParam(r, "sessionID")+"/challenges/"+result.ID)
	response.WriteJSON(w, http.StatusCreated, result)
}

func (h *Handler) updateAdminChallenge(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := h.tenantID(w, r)
	if !ok {
		return
	}
	var input updateRequest
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.hasNull() {
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", "Challenge fields cannot be null")
		return
	}
	result, err := h.service.UpdateAdminChallenge(r.Context(), tenantID, chi.URLParam(r, "sessionID"),
		chi.URLParam(r, "challengeID"), domain.ChallengeChanges{
			Title: input.Title.value, Description: input.Description.value,
			RewardAmount: input.RewardAmount.value, EvidenceType: input.EvidenceType.value,
			RepeatPolicy: input.RepeatPolicy.value, SortOrder: input.SortOrder.value,
			IsActive: input.IsActive.value,
		})
	if err != nil {
		h.writeError(w, err)
		return
	}
	response.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) deleteAdminChallenge(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := h.tenantID(w, r)
	if !ok {
		return
	}
	result, err := h.service.DeleteAdminChallenge(r.Context(), tenantID, chi.URLParam(r, "sessionID"), chi.URLParam(r, "challengeID"))
	if err != nil {
		h.writeError(w, err)
		return
	}
	if result == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	response.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) tenantID(w http.ResponseWriter, r *http.Request) (string, bool) {
	tenant, ok := admin.TenantFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Admin authentication required")
		return "", false
	}
	if h.service == nil {
		h.writeError(w, errors.New("challenge service is not configured"))
		return "", false
	}
	return tenant.ID, true
}

type field[T any] struct {
	present bool
	value   *T
}

func (f *field[T]) UnmarshalJSON(data []byte) error {
	f.present = true
	return json.Unmarshal(data, &f.value)
}

type updateRequest struct {
	Title        field[string]              `json:"title"`
	Description  field[string]              `json:"description"`
	RewardAmount field[int32]               `json:"rewardAmount"`
	EvidenceType field[domain.EvidenceType] `json:"evidenceType"`
	RepeatPolicy field[domain.RepeatPolicy] `json:"repeatPolicy"`
	SortOrder    field[int32]               `json:"sortOrder"`
	IsActive     field[bool]                `json:"isActive"`
}

func (in updateRequest) hasNull() bool {
	return in.Title.present && in.Title.value == nil ||
		in.Description.present && in.Description.value == nil ||
		in.RewardAmount.present && in.RewardAmount.value == nil ||
		in.EvidenceType.present && in.EvidenceType.value == nil ||
		in.RepeatPolicy.present && in.RepeatPolicy.value == nil ||
		in.SortOrder.present && in.SortOrder.value == nil ||
		in.IsActive.present && in.IsActive.value == nil
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeAPIError(w, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "Content-Type must be application/json")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&target); err != nil || target == nil {
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", "Expected a JSON object with valid challenge fields")
		return false
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", "Expected a single JSON object")
		return false
	}
	return true
}

func (h *Handler) writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrInvalidInput):
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
	case errors.Is(err, service.ErrNotFound):
		writeAPIError(w, http.StatusNotFound, "NOT_FOUND", "Challenge or session not found")
	case errors.Is(err, service.ErrConflict):
		writeAPIError(w, http.StatusConflict, "CONFLICT", err.Error())
	case errors.Is(err, service.ErrRuleViolation):
		writeAPIError(w, http.StatusUnprocessableEntity, "RULE_VIOLATION", err.Error())
	default:
		h.logger.Error("challenge operation failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to process challenge request")
	}
}

func writeAPIError(w http.ResponseWriter, status int, code, message string) {
	response.WriteJSON(w, status, response.APIError{Error: response.APIErrorBody{Code: code, Message: message}})
}
