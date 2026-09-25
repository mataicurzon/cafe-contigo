package menu

import (
	"bytes"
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

func (h *Handler) ListAdminMenu(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := h.tenantID(w, r)
	if !ok {
		return
	}
	items, err := h.service.ListAdminMenu(r.Context(), tenantID, chi.URLParam(r, "sessionID"))
	if err != nil {
		h.writeError(w, err)
		return
	}
	response.WriteJSON(w, http.StatusOK, items)
}

func (h *Handler) CreateAdminMenuItem(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := h.tenantID(w, r)
	if !ok {
		return
	}
	var input service.CreateAdminMenuItemInput
	if !decodeJSON(w, r, &input) {
		return
	}
	item, err := h.service.CreateAdminMenuItem(r.Context(), tenantID, chi.URLParam(r, "sessionID"), input)
	if err != nil {
		h.writeError(w, err)
		return
	}
	w.Header().Set("Location", "/api/admin/sessions/"+chi.URLParam(r, "sessionID")+"/menu/"+item.ID)
	response.WriteJSON(w, http.StatusCreated, item)
}

func (h *Handler) UpdateAdminMenuItem(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := h.tenantID(w, r)
	if !ok {
		return
	}
	var input updateRequest
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.hasNull() {
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", "Menu item fields cannot be null")
		return
	}
	item, err := h.service.UpdateAdminMenuItem(r.Context(), tenantID, chi.URLParam(r, "sessionID"),
		chi.URLParam(r, "menuItemID"), domain.MenuItemChanges{
			Name: input.Name.value, Description: input.Description.value,
			PriceAmount: input.PriceAmount.value, Category: input.Category.value,
			SortOrder: input.SortOrder.value, IsAvailable: input.IsAvailable.value,
			OptionSchema: input.OptionSchema,
		})
	if err != nil {
		h.writeError(w, err)
		return
	}
	response.WriteJSON(w, http.StatusOK, item)
}

func (h *Handler) DeleteAdminMenuItem(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := h.tenantID(w, r)
	if !ok {
		return
	}
	item, err := h.service.DeleteAdminMenuItem(r.Context(), tenantID, chi.URLParam(r, "sessionID"), chi.URLParam(r, "menuItemID"))
	if err != nil {
		h.writeError(w, err)
		return
	}
	if item == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	response.WriteJSON(w, http.StatusOK, item)
}

func (h *Handler) tenantID(w http.ResponseWriter, r *http.Request) (string, bool) {
	tenant, ok := admin.TenantFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Admin authentication required")
		return "", false
	}
	if h.service == nil {
		h.writeError(w, errors.New("menu service is not configured"))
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
	Name         field[string]   `json:"name"`
	Description  field[string]   `json:"description"`
	PriceAmount  field[int32]    `json:"priceAmount"`
	Category     field[string]   `json:"category"`
	SortOrder    field[int32]    `json:"sortOrder"`
	IsAvailable  field[bool]     `json:"isAvailable"`
	OptionSchema json.RawMessage `json:"optionSchema"`
}

func (in updateRequest) hasNull() bool {
	return in.Name.present && in.Name.value == nil ||
		in.Description.present && in.Description.value == nil ||
		in.PriceAmount.present && in.PriceAmount.value == nil ||
		in.Category.present && in.Category.value == nil ||
		in.SortOrder.present && in.SortOrder.value == nil ||
		in.IsAvailable.present && in.IsAvailable.value == nil ||
		bytes.Equal(in.OptionSchema, []byte("null"))
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeAPIError(w, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "Content-Type must be application/json")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	decoder := json.NewDecoder(r.Body)
	var raw json.RawMessage
	if err := decoder.Decode(&raw); err != nil || len(raw) == 0 || raw[0] != '{' {
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", "Expected a JSON object with valid menu item fields")
		return false
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", "Expected a single JSON object")
		return false
	}
	fields := json.NewDecoder(bytes.NewReader(raw))
	fields.DisallowUnknownFields()
	if err := fields.Decode(target); err != nil {
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", "Expected a JSON object with valid menu item fields")
		return false
	}
	return true
}

func (h *Handler) writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrInvalidInput):
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
	case errors.Is(err, service.ErrNotFound):
		writeAPIError(w, http.StatusNotFound, "NOT_FOUND", "Menu item or session not found")
	default:
		h.logger.Error("menu operation failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to process menu request")
	}
}

func writeAPIError(w http.ResponseWriter, status int, code, message string) {
	response.WriteJSON(w, status, response.APIError{Error: response.APIErrorBody{Code: code, Message: message}})
}
