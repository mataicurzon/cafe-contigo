package photos

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/participants"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/public"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

type archiveHandlerStub struct {
	selection service.PhotoArchiveSelection
	viewer    service.AssetViewer
	prepares  int
	err       error
	writeErr  error
}

func (s *archiveHandlerStub) PreparePhotoArchive(_ context.Context, viewer service.AssetViewer, selection service.PhotoArchiveSelection) (service.PreparedPhotoArchive, error) {
	s.prepares++
	s.viewer, s.selection = viewer, selection
	return service.PreparedPhotoArchive{}, s.err
}

func (s *archiveHandlerStub) WritePhotoArchive(_ context.Context, _ service.AssetViewer, _ service.PreparedPhotoArchive, writer io.Writer) error {
	if s.writeErr != nil {
		_, _ = writer.Write([]byte("partial zip"))
		return s.writeErr
	}
	return zip.NewWriter(writer).Close()
}

func archiveRouter(stub *archiveHandlerStub) http.Handler {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	r := chi.NewRouter()
	r.Route("/api/sessions/{sessionID}", func(r chi.Router) {
		r.Use(participants.NewAuth(feedGuestAuth{}, logger).RequireParticipant)
		NewHandler(&feedStub{}, logger, stub).RegisterParticipantRoutes(r)
	})
	r.Route("/api/admin", func(r chi.Router) {
		r.Use(admin.NewHandler(feedAuth{}, false, logger).RequireAdmin)
		NewHandler(&feedStub{}, logger, stub).RegisterAdminRoutes(r)
	})
	return r
}

func archiveRequest(router http.Handler, route, role, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, route, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	if role == "admin" {
		request.AddCookie(&http.Cookie{Name: admin.CookieName, Value: "admin-token"})
	} else if role == "guest" {
		request.AddCookie(&http.Cookie{Name: public.ParticipantCookieName(testSession), Value: "guest-token"})
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, request)
	return w
}

func TestArchiveRoutesValidateAndScopeRequests(t *testing.T) {
	stub := &archiveHandlerStub{}
	router := archiveRouter(stub)
	guestPath := "/api/sessions/" + testSession + "/photos/downloads"
	adminPath := "/api/admin/sessions/" + testSession + "/photos/downloads"
	for _, tc := range []struct{ path, role, body string }{
		{guestPath, "guest", `{}`}, {guestPath, "guest", `{"all":false}`},
		{guestPath, "guest", `{"all":true,"assetIDs":[]}`}, {guestPath, "guest", `{"assetIDs":null}`},
		{guestPath, "guest", `{"assetIDs":"x"}`}, {guestPath, "guest", `{"wrong":true}`},
		{guestPath, "guest", `{"all":true,"all":true}`},
		{guestPath, "guest", `{"all":true} {"all":true}`},
	} {
		if w := archiveRequest(router, tc.path, tc.role, tc.body); w.Code != 400 {
			t.Fatalf("invalid %q: %d %s", tc.body, w.Code, w.Body)
		}
	}
	if stub.prepares != 0 {
		t.Fatalf("invalid requests reached service: %d", stub.prepares)
	}
	if w := archiveRequest(router, guestPath, "", `{"all":true}`); w.Code != 401 {
		t.Fatalf("guest auth: %d", w.Code)
	}
	if w := archiveRequest(router, adminPath, "", `{"all":true}`); w.Code != 401 {
		t.Fatalf("admin auth: %d", w.Code)
	}
	if w := archiveRequest(router, "/api/sessions/99999999-9999-4999-8999-999999999999/photos/downloads", "guest", `{"all":true}`); w.Code != 401 {
		t.Fatalf("cross-session guest auth: %d", w.Code)
	}
	if w := archiveRequest(router, guestPath, "guest", `{"assetIDs":[]}`); w.Code != 200 || stub.viewer.Admin || stub.viewer.ParticipantID != testParticipant || stub.selection.AssetIDs == nil || stub.selection.All {
		t.Fatalf("guest request: %d %+v %+v", w.Code, stub.viewer, stub.selection)
	}
	if w := archiveRequest(router, adminPath, "admin", `{"all":true}`); w.Code != 200 || !stub.viewer.Admin || !stub.selection.All || w.Header().Get("Content-Type") != "application/zip" || w.Header().Get("Cache-Control") != "private, no-store" || w.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(w.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("admin request: %d %+v %+v %v", w.Code, stub.viewer, stub.selection, w.Header())
	} else if archive, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len())); err != nil || len(archive.File) != 0 {
		t.Fatalf("empty archive: %v %+v", err, archive)
	}
}

func TestArchiveRoutePreflightAndStreamFailures(t *testing.T) {
	stub := &archiveHandlerStub{}
	router := archiveRouter(stub)
	path := "/api/admin/sessions/" + testSession + "/photos/downloads"
	for _, tc := range []struct {
		err  error
		want int
	}{
		{service.ErrNotFound, 404}, {service.ErrPhotoArchiveTooLarge, 413}, {errors.New("storage unavailable"), 500},
	} {
		stub.err = tc.err
		w := archiveRequest(router, path, "admin", `{"all":true}`)
		if w.Code != tc.want || w.Header().Get("Content-Type") == "application/zip" || strings.Contains(w.Body.String(), "storage unavailable") {
			t.Fatalf("preflight: %d %v %s", w.Code, w.Header(), w.Body)
		}
	}
	stub.err = nil
	stub.writeErr = errors.New("object failed midstream")
	func() {
		defer func() {
			if recovered := recover(); recovered != http.ErrAbortHandler {
				t.Errorf("expected aborted transfer, got %v", recovered)
			}
		}()
		archiveRequest(router, path, "admin", `{"all":true}`)
	}()
}

func TestArchiveMidstreamFailureAbortsHTTPTransfer(t *testing.T) {
	stub := &archiveHandlerStub{writeErr: errors.New("object failed midstream")}
	server := httptest.NewServer(archiveRouter(stub))
	defer server.Close()
	request, err := http.NewRequest(http.MethodPost, server.URL+"/api/admin/sessions/"+testSession+"/photos/downloads", strings.NewReader(`{"all":true}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(&http.Cookie{Name: admin.CookieName, Value: "admin-token"})
	response, err := server.Client().Do(request)
	if err != nil {
		// A connection closed before the response headers is also an aborted export.
		return
	}
	defer response.Body.Close()
	data, readErr := io.ReadAll(response.Body)
	if readErr == nil {
		t.Fatalf("incomplete export appeared successful: %d %q", response.StatusCode, data)
	}
}
