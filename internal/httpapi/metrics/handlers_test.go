package metrics

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mataicurzon/cafe-contigo/internal/service"
)

type failingMetricService struct{}

func (failingMetricService) GetMetrics(context.Context, string, string) (service.SessionMetrics, error) {
	return service.SessionMetrics{}, errors.New("private database connection detail")
}

func TestMetricsHandlerHidesStorageErrors(t *testing.T) {
	handler := NewHandler(failingMetricService{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	w := httptest.NewRecorder()
	handler.writeMetrics(w, httptest.NewRequest(http.MethodGet, "/metrics", nil), "tenant", "session")
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "Unable to load session metrics") {
		t.Fatalf("storage failure response = %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "private database") {
		t.Fatalf("storage failure leaked detail: %s", w.Body)
	}
}
