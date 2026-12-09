// Command gateway is the PulseGate load balancer.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"pulsegate/internal/app"
	"pulsegate/internal/proxy"
	"pulsegate/internal/store"
)

func main() {
	ctx, cancel, d := app.Start("gateway")
	defer cancel()
	g := proxy.New(d.Cfg.Gateway, d.Cfg.Health.SlowStart)

	reload := func() {
		pools, err := d.DB.ListPools(ctx)
		if err != nil {
			slog.Error("load pools", "err", err)
			return
		}
		if err := g.Load(pools); err != nil {
			slog.Error("apply pools", "err", err)
			return
		}
		slog.Info("routing table loaded", "pools", len(pools), "backends", len(g.Backends()))
	}
	reload()

	go listen(ctx, d.RDB, reload)
	go loops(ctx, g, d, reload)

	srv := &http.Server{
		Addr:              d.Cfg.Gateway.Listen,
		Handler:           g,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	go func() {
		<-ctx.Done()
		sctx, c := context.WithTimeout(context.Background(), 10*time.Second)
		defer c()
		_ = srv.Shutdown(sctx)
	}()
	slog.Info("gateway listening", "addr", srv.Addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		app.Fatal("listen", err)
	}
}

// listen reloads the routing table when the API announces a change.
func listen(ctx context.Context, rdb *store.Redis, reload func()) {
	for ctx.Err() == nil {
		sub := rdb.C.Subscribe(ctx, store.EventsChannel)
		for msg := range sub.Channel() {
			var ev store.Event
			if json.Unmarshal([]byte(msg.Payload), &ev) == nil && ev.Type == store.EvConfigReloaded {
				reload()
			}
		}
		sub.Close()
		time.Sleep(time.Second)
	}
}

func loops(ctx context.Context, g *proxy.Gateway, d app.Deps, reload func()) {
	sec := time.NewTicker(time.Second)
	tenSec := time.NewTicker(10 * time.Second)
	halfMin := time.NewTicker(30 * time.Second)
	defer sec.Stop()
	defer tenSec.Stop()
	defer halfMin.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-sec.C:
			// pull health written by Pulse
			bs := g.Backends()
			ids := make([]int, len(bs))
			for i, b := range bs {
				ids[i] = b.ID
			}
			if hs, err := d.RDB.GetHealth(ctx, ids); err == nil {
				for _, b := range bs {
					if h, ok := hs[b.ID]; ok {
						b.SetHealth(h)
					}
				}
			}
			// push passive data for Pulse, and the live tick for dashboards
			if err := d.RDB.SetPassive(ctx, g.Passive(now)); err != nil {
				slog.Warn("write passive", "err", err)
			}
			tick := g.Snapshot(now, 5)
			_ = d.RDB.SetGatewayStats(ctx, tick)
			_ = d.RDB.Publish(ctx, store.EvTrafficTick, tick)
		case now := <-tenSec.C:
			tick := g.Snapshot(now, 10)
			ms := make([]store.BackendMetric, 0, len(tick.Backends))
			for _, b := range tick.Backends {
				ms = append(ms, store.BackendMetric{Time: now, BackendID: b.ID, RPS: b.RPS, ErrorRate: b.ErrorRate,
					P95Ms: b.P95Ms, HealthScore: b.Score, Active: int(b.Active)})
			}
			if err := d.DB.InsertBackendMetrics(ctx, ms); err != nil {
				slog.Warn("write backend metrics", "err", err)
			}
			t := tick.Total
			if err := d.DB.InsertGatewayMetric(ctx, store.GatewayMetric{Time: now, RPS: t.RPS, ErrorRate: t.ErrorRate,
				P50Ms: t.P50Ms, P95Ms: t.P95Ms}); err != nil {
				slog.Warn("write gateway metrics", "err", err)
			}
		case <-halfMin.C:
			reload() // safety net in case an event was missed
		}
	}
}
