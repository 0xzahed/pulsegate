// Command api serves the PulseGate Control API.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"pulsegate/internal/alert"
	"pulsegate/internal/api"
	"pulsegate/internal/app"
	"pulsegate/internal/store"
)

func main() {
	ctx, cancel, d := app.Start("api")
	defer cancel()

	secret := app.Env("JWT_SECRET", "")
	if len(secret) < 32 {
		b := make([]byte, 32)
		_, _ = rand.Read(b)
		secret = hex.EncodeToString(b)
		slog.Warn("JWT_SECRET missing or shorter than 32 characters: using a random one, logins will not survive a restart")
	}
	if err := seed(ctx, d); err != nil {
		app.Fatal("seed", err)
	}

	s := api.New(d.DB, d.RDB, d.Cfg, alert.FromEnv(), api.Options{
		JWTSecret:  []byte(secret),
		CORSOrigin: app.Env("CORS_ORIGIN", "http://localhost:3000"),
	})
	go s.Hub().Run(ctx)

	srv := &http.Server{
		Addr:              app.Env("API_LISTEN", ":8081"),
		Handler:           s.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		sctx, c := context.WithTimeout(context.Background(), 10*time.Second)
		defer c()
		_ = srv.Shutdown(sctx)
	}()
	slog.Info("api listening", "addr", srv.Addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		app.Fatal("listen", err)
	}
}

// seed creates the admin user and the demo pools on an empty database.
func seed(ctx context.Context, d app.Deps) error {
	if n, err := d.DB.CountUsers(ctx); err != nil {
		return err
	} else if n == 0 {
		email := app.Env("ADMIN_EMAIL", "admin@pulsegate.local")
		pw := app.Env("ADMIN_PASSWORD", "")
		if pw == "" {
			b := make([]byte, 9)
			_, _ = rand.Read(b)
			pw = hex.EncodeToString(b)
			slog.Warn("ADMIN_PASSWORD not set: generated one, change it by setting ADMIN_PASSWORD on a fresh database", "email", email, "password", pw)
		}
		hash, err := api.HashPassword(pw)
		if err != nil {
			return err
		}
		if err := d.DB.CreateUser(ctx, email, hash); err != nil {
			return err
		}
		slog.Info("admin user created", "email", email)
	}

	pools, err := d.DB.ListPools(ctx)
	if err != nil || len(pools) > 0 {
		return err
	}
	h := d.Cfg.Health
	hc := store.HealthCheckDefaults{Path: h.Path, IntervalSec: int(h.Interval.Seconds()), TimeoutMs: int(h.Timeout.Milliseconds())}
	var monitorIDs []int32
	for _, sp := range d.Cfg.Seed.Pools {
		algo := sp.Algorithm
		if !store.ValidAlgorithm(algo) {
			algo = store.AlgoAdaptive
		}
		p, err := d.DB.CreatePool(ctx, sp.Name, sp.PathPrefix, algo)
		if err != nil {
			return err
		}
		for _, sb := range sp.Backends {
			b, err := d.DB.CreateBackend(ctx, store.Backend{PoolID: p.ID, Name: sb.Name, URL: sb.URL, Weight: max(sb.Weight, 1), Enabled: true}, hc)
			if err != nil {
				return err
			}
			monitorIDs = append(monitorIDs, int32(*b.MonitorID))
		}
	}
	for _, sm := range d.Cfg.Seed.Monitors {
		m, err := d.DB.CreateMonitor(ctx, store.Monitor{Name: sm.Name, Type: sm.Type, Target: sm.Target, IntervalSec: 30,
			TimeoutMs: 3000, ExpectedStatus: 200, Enabled: true})
		if err != nil {
			return err
		}
		monitorIDs = append(monitorIDs, int32(m.ID))
	}
	if sp := d.Cfg.Seed.StatusPage; sp != nil {
		if _, err := d.DB.CreateStatusPage(ctx, store.StatusPage{Slug: sp.Slug, Title: sp.Title, Description: sp.Description, MonitorIDs: monitorIDs}); err != nil {
			return err
		}
	}
	d.DB.AddActivity(ctx, "config", "Demo pools and monitors created from config/pulsegate.yaml")
	_ = d.RDB.Publish(ctx, store.EvConfigReloaded, map[string]string{"reason": "seed"})
	slog.Info("seed data created", "pools", len(d.Cfg.Seed.Pools))
	return nil
}
