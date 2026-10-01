package app

import (
	"context"
	"fmt"
	"io"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mataicurzon/cafe-contigo/internal/assetstorage"
	"github.com/mataicurzon/cafe-contigo/internal/auth"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/service"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

type databasePool interface {
	database.DBTX
	Begin(context.Context) (pgx.Tx, error)
	Ping(context.Context) error
	Close()
}

type poolOpener func(context.Context, string) (databasePool, error)

// App is the composition root for long-lived application dependencies.
type App struct {
	Config          Config
	Store           *store.Store
	AdminAuth       *service.AdminAuthService
	Sessions        *service.SessionService
	Participants    *service.ParticipantService
	Challenges      *service.ChallengeService
	Menu            *service.MenuService
	Orders          *service.OrderService
	Metrics         *service.MetricService
	Assets          *service.AssetService
	Photos          *service.PhotoFeedService
	PhotoDownloads  *service.PhotoDownloadService
	PhotoModeration *service.PhotoModerationService
	AssetStorage    assetstorage.Store
	pool            databasePool
}

// Open initializes and verifies the application's database and asset storage.
func (a *App) Open(ctx context.Context) error {
	return a.open(ctx, openPool)
}

func (a *App) open(ctx context.Context, opener poolOpener) error {
	if err := a.Config.Validate(); err != nil {
		return err
	}

	pool, err := opener(ctx, a.Config.DatabaseURL)
	if err != nil {
		return fmt.Errorf("open database pool: %w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return fmt.Errorf("ping database: %w", err)
	}

	queries := database.New(pool)
	databaseStore := store.Store{Queries: queries, Beginner: pool}
	passcodeHash, err := auth.HashPasscode(a.Config.AdminPasscode)
	if err != nil {
		pool.Close()
		return fmt.Errorf("hash admin passcode: %w", err)
	}
	if err := databaseStore.BootstrapTenant(ctx, store.BootstrapTenantInput{
		Slug:              a.Config.AdminTenantSlug,
		Name:              a.Config.AdminTenantName,
		AdminPasscodeHash: passcodeHash,
	}); err != nil {
		pool.Close()
		return fmt.Errorf("bootstrap admin tenant: %w", err)
	}

	var storage assetstorage.Store
	switch a.Config.AssetBackend {
	case "local":
		storage, err = assetstorage.NewLocal(a.Config.AssetLocalDir)
	case "s3":
		err = fmt.Errorf("ASSET_BACKEND=s3 is not available until cloud asset storage is configured")
	}
	if err != nil {
		pool.Close()
		return fmt.Errorf("open asset storage: %w", err)
	}

	a.Store = &databaseStore
	a.AdminAuth = service.NewAdminAuthService(a.Store)
	a.Sessions = service.NewSessionService(a.Store)
	a.Participants = service.NewParticipantService(a.Store)
	a.Orders = service.NewOrderService(a.Store)
	a.Metrics = service.NewMetricService(a.Store)
	a.AssetStorage = storage
	a.Assets = service.NewAssetService(a.Store, storage, a.Config.MaxUploadBytes)
	a.Photos = service.NewPhotoFeedService(a.Store)
	a.PhotoDownloads = service.NewPhotoDownloadService(a.Photos, a.Assets)
	a.PhotoModeration = service.NewPhotoModerationService(a.Store, storage, nil)
	a.Menu = service.NewMenuService(a.Store, service.MenuPhotoSupport{Repository: a.Store, Assets: a.Assets, Storage: storage})
	a.Challenges = service.NewChallengeService(a.Store, service.PhotoChallengeSupport{
		Repository: a.Store, Assets: a.Assets, Storage: storage,
	})
	a.pool = pool

	return nil
}

func openPool(ctx context.Context, databaseURL string) (databasePool, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, fmt.Errorf("create database pool: %w", err)
	}

	return pool, nil
}

// Close releases the application's database and asset storage resources.
func (a *App) Close() {
	if closer, ok := a.AssetStorage.(io.Closer); ok {
		_ = closer.Close()
		a.AssetStorage = nil
	}
	if a.pool != nil {
		a.pool.Close()
	}
}
