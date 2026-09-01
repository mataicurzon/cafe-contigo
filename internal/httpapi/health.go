package httpapi

import (
	"net/http"

	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
)

func Healthz(w http.ResponseWriter, r *http.Request) {
	response.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
