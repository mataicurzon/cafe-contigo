package sessions

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/mataicurzon/cafe-contigo/internal/httpapi/participants"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

type ParticipantContextService interface {
	GetParticipantSessionContext(context.Context, service.AuthenticatedParticipant) (service.ParticipantSessionContext, error)
}

type ParticipantHandler struct {
	service        ParticipantContextService
	logger         *slog.Logger
	maxUploadBytes int64
}

func NewParticipantHandler(service ParticipantContextService, logger *slog.Logger, maxUploadBytes ...int64) *ParticipantHandler {
	if logger == nil {
		logger = slog.Default()
	}
	limit := int64(40_000_000)
	if len(maxUploadBytes) > 0 && maxUploadBytes[0] > 0 {
		limit = maxUploadBytes[0]
	}
	return &ParticipantHandler{service: service, logger: logger, maxUploadBytes: limit}
}

func (h *ParticipantHandler) GetMe(w http.ResponseWriter, r *http.Request) {
	identity, ok := participants.IdentityFromContext(r.Context())
	if !ok {
		response.WriteJSON(w, http.StatusUnauthorized, response.APIError{
			Error: response.APIErrorBody{Code: "UNAUTHENTICATED", Message: "Invalid participant token"},
		})
		return
	}
	if h.service == nil {
		h.logger.Error("participant context failed", "error", "participant context is not configured")
		response.WriteJSON(w, http.StatusInternalServerError, response.APIError{
			Error: response.APIErrorBody{Code: "INTERNAL_ERROR", Message: "Unable to load participant context"},
		})
		return
	}
	result, err := h.service.GetParticipantSessionContext(r.Context(), identity)
	if err != nil {
		h.logger.Error("participant context failed", "error", err)
		response.WriteJSON(w, http.StatusInternalServerError, response.APIError{
			Error: response.APIErrorBody{Code: "INTERNAL_ERROR", Message: "Unable to load participant context"},
		})
		return
	}
	result.MaxUploadBytes = h.maxUploadBytes
	response.WriteJSON(w, http.StatusOK, result)
}
