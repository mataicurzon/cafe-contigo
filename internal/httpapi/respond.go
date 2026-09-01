package httpapi

import (
	"net/http"

	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
)

func WriteJSON(w http.ResponseWriter, status int, value any) {
	response.WriteJSON(w, status, value)
}

func WriteNotImplemented(w http.ResponseWriter, handler string) {
	response.WriteNotImplemented(w, handler)
}
