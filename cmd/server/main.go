package main

import (
	"log/slog"
	"net/http"
	"os"

	"github.com/mataicurzon/cafe-contigo/internal/app"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi"
)

func main() {
	cfg := app.LoadConfig()
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	router := httpapi.NewRouter(httpapi.RouterDeps{
		Logger: logger,
	})

	server := &http.Server{
		Addr:    cfg.HTTPAddr,
		Handler: router,
	}

	logger.Info("starting server", "addr", cfg.HTTPAddr)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		logger.Error("server stopped with error", "error", err)
		os.Exit(1)
	}
}
