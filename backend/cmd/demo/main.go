// Command demo is a small backend used to show PulseGate working. It reads its
// own fault ("chaos") from Redis, so the dashboard can make it slow, failing or dead.
package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"strconv"
	"sync/atomic"
	"time"

	"pulsegate/internal/app"
	"pulsegate/internal/store"
)

type server struct {
	name    string
	baseMs  int
	sem     chan struct{}
	mode    atomic.Value // string
	served  atomic.Int64
	started time.Time
}

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, nil)).With("svc", "demo"))
	ctx := context.Background()
	name := app.Env("SERVER_NAME", "demo")
	self := app.Env("ADVERTISED_URL", "http://"+name+":9000")
	base, _ := strconv.Atoi(app.Env("BASE_LATENCY_MS", "15"))
	capacity, _ := strconv.Atoi(app.Env("CAPACITY", "64"))

	s := &server{name: name, baseMs: base, sem: make(chan struct{}, max(capacity, 1)), started: time.Now()}
	s.mode.Store("")

	rdb, err := store.ConnectRedis(ctx, app.Env("REDIS_URL", "redis://localhost:6390/0"))
	if err != nil {
		slog.Warn("redis unavailable, chaos disabled", "err", err)
	} else {
		go s.watchChaos(ctx, rdb, self)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.health)
	mux.HandleFunc("/", s.work)
	addr := app.Env("LISTEN", ":9000")
	slog.Info("demo server up", "name", name, "addr", addr, "base_ms", base, "capacity", capacity)
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	if err := srv.ListenAndServe(); err != nil {
		app.Fatal("listen", err)
	}
}

func (s *server) watchChaos(ctx context.Context, rdb *store.Redis, self string) {
	t := time.NewTicker(500 * time.Millisecond)
	defer t.Stop()
	for range t.C {
		c, ok, err := rdb.GetChaos(ctx, self)
		mode := ""
		if err == nil && ok {
			mode = c.Mode
		}
		if prev := s.mode.Load().(string); prev != mode {
			slog.Info("chaos mode changed", "from", prev, "to", mode)
			s.mode.Store(mode)
		}
	}
}

// fault applies the current chaos mode. It returns false when the request was killed.
func (s *server) fault(w http.ResponseWriter) (handled bool) {
	switch s.mode.Load().(string) {
	case store.ChaosKill:
		// behave like a crashed process: drop the connection without an answer
		if hj, ok := w.(http.Hijacker); ok {
			if conn, _, err := hj.Hijack(); err == nil {
				conn.Close()
				return true
			}
		}
		w.WriteHeader(http.StatusServiceUnavailable)
		return true
	case store.ChaosSlow:
		time.Sleep(800 * time.Millisecond)
	case store.ChaosError:
		if rand.Float64() < 0.3 {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "injected failure", "server": s.name})
			return true
		}
	}
	return false
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	if s.fault(w) {
		return
	}
	writeJSON(w, 200, map[string]any{"status": "ok", "server": s.name, "uptime_sec": int(time.Since(s.started).Seconds())})
}

func (s *server) work(w http.ResponseWriter, r *http.Request) {
	if s.fault(w) {
		return
	}
	// a fixed number of workers: past capacity, requests queue and latency grows
	select {
	case s.sem <- struct{}{}:
	case <-r.Context().Done():
		return
	}
	defer func() { <-s.sem }()
	jitter := rand.IntN(s.baseMs + 1)
	time.Sleep(time.Duration(s.baseMs+jitter) * time.Millisecond)
	n := s.served.Add(1)
	writeJSON(w, 200, map[string]any{
		"server":     s.name,
		"path":       r.URL.Path,
		"request_id": r.Header.Get("X-Request-ID"),
		"served":     n,
		"time":       time.Now().UTC(),
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
