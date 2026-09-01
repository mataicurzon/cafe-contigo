package response

import (
	"encoding/json"
	"net/http"
)

// APIError is the common error response shape for Cafe Contigo HTTP APIs.
type APIError struct {
	Error APIErrorBody `json:"error"`
}

type APIErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func WriteJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func WriteNotImplemented(w http.ResponseWriter, handler string) {
	WriteJSON(w, http.StatusNotImplemented, APIError{
		Error: APIErrorBody{
			Code:    "NOT_IMPLEMENTED",
			Message: handler + " is not implemented yet",
		},
	})
}
