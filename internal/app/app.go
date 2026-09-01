package app

// App will become the composition root for long-lived application dependencies
// such as database pools, services, storage clients, and background lifecycle.
type App struct {
	Config Config
}

func New(cfg Config) *App {
	return &App{Config: cfg}
}
