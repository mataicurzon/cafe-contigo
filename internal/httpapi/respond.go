package httpapi

import (
	"encoding/json"
	"net/http"
)

func WriteJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func WriteNotImplemented(w http.ResponseWriter, handler string) {
	WriteJSON(w, http.StatusNotImplemented, map[string]any{
		"error": map[string]string{
			"code":    "NOT_IMPLEMENTED",
			"message": handler + " is not implemented yet",
		},
	})
}
