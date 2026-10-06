package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/mataicurzon/cafe-contigo/internal/app"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	cfg, err := app.LoadConfig()
	if err != nil {
		logger.Error("configuration failed", "error", err)
		os.Exit(1)
	}
	shutdownContext, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	application := app.App{Config: cfg}
	if err := application.Open(shutdownContext); err != nil {
		logger.Error("application startup failed", "error", err)
		os.Exit(1)
	}

	router := httpapi.NewRouter(httpapi.RouterDeps{
		Logger:             logger,
		FrontendAssets:     os.DirFS("frontend/dist"),
		AdminAuth:          application.AdminAuth,
		Sessions:           application.Sessions,
		PublicSessions:     application.Sessions,
		ParticipantJoin:    application.Participants,
		ParticipantAuth:    application.Participants,
		ParticipantContext: application.Participants,
		AdminParticipants:  application.Participants,
		Challenges:         application.Challenges,
		Menu:               application.Menu,
		Orders:             application.Orders,
		Metrics:            application.Metrics,
		Assets:             application.Assets,
		Photos:             application.Photos,
		PhotoDownloads:     application.PhotoDownloads,
		PhotoModeration:    application.PhotoModeration,
		MaxUploadBytes:     cfg.MaxUploadBytes,
		SecureCookies:      cfg.SecureCookies(),
	})

	server := &http.Server{
		Addr:    cfg.HTTPAddr,
		Handler: router,
	}

	go func() {
		<-shutdownContext.Done()

		gracefulContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		if err := server.Shutdown(gracefulContext); err != nil {
			logger.Error("server shutdown failed", "error", err)
		}
	}()

	logger.Info("starting server", "addr", cfg.HTTPAddr)
	serverError := server.ListenAndServe()
	application.Close()
	if serverError != nil && serverError != http.ErrServerClosed {
		logger.Error("server stopped with error", "error", serverError)
		os.Exit(1)
	}
}
