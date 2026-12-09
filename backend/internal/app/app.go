// Package app has the start-up plumbing shared by every service.
package app

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"pulsegate/internal/config"
	"pulsegate/internal/store"
)

// Deps are the connections every service needs.
type Deps struct {
	Cfg config.Config
	DB  *store.DB
	RDB *store.Redis
}

// Start sets up logging, loads config, connects and migrates. The returned
// context is cancelled on SIGINT/SIGTERM.
func Start(service string) (context.Context, context.CancelFunc, Deps) {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})).With("svc", service))
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)

	cfg, err := config.Load(config.Path())
	if err != nil {
		Fatal("load config", err)
	}
	db, err := store.Connect(ctx, Env("DATABASE_URL", "postgres://pulsegate:pulsegate@localhost:5544/pulsegate?sslmode=disable"))
	if err != nil {
		Fatal("postgres", err)
	}
	if err := db.Migrate(ctx); err != nil {
		Fatal("migrate", err)
	}
	rdb, err := store.ConnectRedis(ctx, Env("REDIS_URL", "redis://localhost:6390/0"))
	if err != nil {
		Fatal("redis", err)
	}
	return ctx, cancel, Deps{Cfg: cfg, DB: db, RDB: rdb}
}

// Env returns the variable or a default.
func Env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// Fatal logs and exits.
func Fatal(msg string, err error) {
	slog.Error(msg, "err", err)
	os.Exit(1)
}
