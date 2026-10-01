package httpapi

import (
	"io/fs"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/assets"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/challenges"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/menu"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/metrics"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/orders"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/participants"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/photos"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/public"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/response"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/sessions"
)

type RouterDeps struct {
	Logger             *slog.Logger
	FrontendAssets     fs.FS
	AdminAuth          admin.AuthService
	SecureCookies      bool
	Sessions           sessions.SessionService
	PublicSessions     public.SessionService
	ParticipantJoin    public.ParticipantService
	ParticipantAuth    participants.AuthService
	ParticipantContext sessions.ParticipantContextService
	AdminParticipants  participants.AdminParticipantService
	Challenges         challenges.ChallengeService
	Menu               menu.MenuService
	Orders             orders.OrderService
	Metrics            metrics.MetricService
	Assets             assets.AssetService
	Photos             photos.PhotoFeedService
	PhotoDownloads     photos.PhotoArchiveService
	PhotoModeration    photos.PhotoModerationService
	MaxUploadBytes     int64
}

func NewRouter(deps RouterDeps) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	r.Get("/api/healthz", Healthz)

	r.Route("/api/public", func(r chi.Router) {
		public.NewHandler(deps.PublicSessions, deps.ParticipantJoin, deps.SecureCookies, deps.Logger).RegisterRoutes(r)
	})

	r.Route("/api/sessions/{sessionID}", func(r chi.Router) {
		participantAuth := participants.NewAuth(deps.ParticipantAuth, deps.Logger)
		r.With(participantAuth.RequireParticipant).Get("/me", sessions.NewParticipantHandler(deps.ParticipantContext, deps.Logger, deps.MaxUploadBytes).GetMe)
		r.Group(func(r chi.Router) {
			r.Use(participantAuth.RequireParticipant)
			challenges.NewHandler(deps.Challenges, deps.Logger, deps.MaxUploadBytes).RegisterParticipantRoutes(r)
			menu.NewHandler(deps.Menu, deps.Logger).RegisterParticipantRoutes(r)
			orders.NewHandler(deps.Orders, deps.Logger).RegisterParticipantRoutes(r)
			metrics.NewHandler(deps.Metrics, deps.Logger).RegisterParticipantRoutes(r)
			assets.NewHandler(deps.Assets, deps.Logger).RegisterParticipantRoutes(r)
			photos.NewHandler(deps.Photos, deps.Logger, deps.PhotoDownloads).RegisterParticipantRoutes(r)
		})
	})

	r.Route("/api/admin", func(r chi.Router) {
		authHandler := admin.NewHandler(deps.AdminAuth, deps.SecureCookies, deps.Logger)
		authHandler.RegisterRoutes(r)
		r.Group(func(r chi.Router) {
			r.Use(authHandler.RequireAdmin)
			r.Post("/logout", authHandler.AdminLogout)
			sessions.NewHandler(deps.Sessions, deps.Logger).RegisterAdminRoutes(r)
			challenges.NewHandler(deps.Challenges, deps.Logger).RegisterAdminRoutes(r)
			menu.NewHandler(deps.Menu, deps.Logger, deps.MaxUploadBytes).RegisterAdminRoutes(r)
			orders.NewHandler(deps.Orders, deps.Logger).RegisterAdminRoutes(r)
			participants.NewHandler(deps.AdminParticipants, deps.Logger).RegisterAdminRoutes(r)
			metrics.NewHandler(deps.Metrics, deps.Logger).RegisterAdminRoutes(r)
			assets.NewHandler(deps.Assets, deps.Logger).RegisterAdminRoutes(r)
			photos.NewHandler(deps.Photos, deps.Logger, deps.PhotoDownloads).WithModeration(deps.PhotoModeration).RegisterAdminRoutes(r)
		})
	})

	frontend := NewSPAHandler(deps.FrontendAssets)
	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		if isAPIPath(r.URL.Path) {
			writeAPINotFound(w)
			return
		}

		frontend.ServeHTTP(w, r)
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		if isAPIPath(r.URL.Path) {
			writeAPINotFound(w)
			return
		}

		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
	})

	return r
}

func isAPIPath(path string) bool {
	return path == "/api" || strings.HasPrefix(path, "/api/")
}

func writeAPINotFound(w http.ResponseWriter) {
	response.WriteJSON(w, http.StatusNotFound, APIError{
		Error: APIErrorBody{
			Code:    "NOT_FOUND",
			Message: "API route not found",
		},
	})
}
