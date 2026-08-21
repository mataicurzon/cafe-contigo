package session

import (
	"net/http"
	"encoding/json"

	"golang.org/x/exp/slog"
)

type SessionHandler struct{}

type Session struct {
	SessionId int
	SessionName string
}

func (s SessionHandler) GetSession(w http.ResponseWriter, r *http.Request) {
	slog.Info("GetSession handler")
	err := json.NewEncoder(w).Encode(getSession())
    if err != nil {
        http.Error(w, "Internal error", http.StatusInternalServerError)
        return
    }
}

func getSession() Session {
	slog.Info("Getting Session")
	session := Session{
		SessionId: 1234,
		SessionName: "test",
	}

	return session
}

