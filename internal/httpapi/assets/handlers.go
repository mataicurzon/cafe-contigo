package assets

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi"
)

type Handler struct{}

func NewHandler() *Handler { return &Handler{} }

func (h *Handler) RegisterAssetRoutes(r chi.Router) {
	r.Get("/content", h.GetAssets)
}

func (h *Handler) GetAssets(w http.ResponseWriter, r *http.Request) {
	httpapi.WriteNotImplemented(w, "assets.GetAssets")
}
