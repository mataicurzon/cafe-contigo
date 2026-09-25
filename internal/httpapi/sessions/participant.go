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
	service ParticipantContextService
	logger  *slog.Logger
}

func NewParticipantHandler(service ParticipantContextService, logger *slog.Logger) *ParticipantHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &ParticipantHandler{service: service, logger: logger}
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
	response.WriteJSON(w, http.StatusOK, result)
}
