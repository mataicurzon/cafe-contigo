package assets

import "github.com/go-chi/chi/v5"

// Handler is intentionally left as a route skeleton for Milestone 0.
// Asset content serving is planned for the photo support milestone.
type Handler struct{}

func NewHandler() *Handler { return &Handler{} }

func (h *Handler) RegisterRoutes(r chi.Router) {
	// TODO: GET /api/assets/{assetID}/content
}
