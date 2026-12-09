// Package api is the Control API used by the dashboard and the public status page.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"pulsegate/internal/alert"
	"pulsegate/internal/config"
	"pulsegate/internal/proxy"
	"pulsegate/internal/store"
)

// Server holds the API's dependencies.
type Server struct {
	db         *store.DB
	rdb        *store.Redis
	cfg        config.Config
	sender     *alert.Sender
	jwtSecret  []byte
	corsOrigin string
	hub        *Hub
	loginLimit *proxy.RateLimiter
	dummyHash  []byte
}

// Options configure a Server.
type Options struct {
	JWTSecret  []byte
	CORSOrigin string
}

// New builds the server; call Hub().Run to start event fan-out.
func New(db *store.DB, rdb *store.Redis, cfg config.Config, sender *alert.Sender, opt Options) *Server {
	dummy, _ := HashPassword("pulsegate-timing-guard")
	return &Server{
		dummyHash: []byte(dummy),
		db:        db, rdb: rdb, cfg: cfg, sender: sender,
		jwtSecret: opt.JWTSecret, corsOrigin: opt.CORSOrigin,
		hub:        NewHub(rdb),
		loginLimit: proxy.NewRateLimiter(10.0/60, 10), // 10 attempts, then one every 6 s
	}
}

// Hub returns the WebSocket hub.
func (s *Server) Hub() *Hub { return s.hub }

// Routes returns the HTTP handler.
func (s *Server) Routes() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RealIP, middleware.Recoverer, s.cors, s.logRequests)
	r.Use(middleware.Timeout(30 * time.Second))

	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]string{"status": "ok"}) })

	r.Route("/api/v1", func(r chi.Router) {
		r.Post("/auth/login", s.login)
		r.Get("/public/status/{slug}", s.publicStatus)
		r.Get("/ws", s.ws)

		r.Group(func(r chi.Router) {
			r.Use(s.requireAuth)
			r.Get("/auth/me", s.me)
			r.Get("/overview", s.overview)
			r.Get("/live", s.live)
			r.Get("/gateway/metrics", s.gatewayMetrics)
			r.Get("/activity", s.activity)

			r.Get("/pools", s.listPools)
			r.Post("/pools", s.createPool)
			r.Patch("/pools/{id}", s.updatePool)
			r.Delete("/pools/{id}", s.deletePool)
			r.Post("/pools/{id}/backends", s.createBackend)

			r.Get("/backends/{id}", s.getBackend)
			r.Patch("/backends/{id}", s.updateBackend)
			r.Delete("/backends/{id}", s.deleteBackend)
			r.Get("/backends/{id}/metrics", s.backendMetrics)

			r.Get("/monitors", s.listMonitors)
			r.Post("/monitors", s.createMonitor)
			r.Get("/monitors/{id}", s.getMonitor)
			r.Patch("/monitors/{id}", s.updateMonitor)
			r.Delete("/monitors/{id}", s.deleteMonitor)
			r.Get("/monitors/{id}/results", s.monitorResults)

			r.Get("/incidents", s.listIncidents)

			r.Get("/alert-channels", s.listChannels)
			r.Post("/alert-channels", s.createChannel)
			r.Patch("/alert-channels/{id}", s.updateChannel)
			r.Delete("/alert-channels/{id}", s.deleteChannel)
			r.Post("/alert-channels/{id}/test", s.testChannel)

			r.Get("/chaos", s.listChaos)
			r.Post("/chaos/{backendID}", s.startChaos)
			r.Delete("/chaos/{backendID}", s.stopChaos)

			r.Get("/status-pages", s.listStatusPages)
			r.Post("/status-pages", s.createStatusPage)
			r.Patch("/status-pages/{id}", s.updateStatusPage)
			r.Delete("/status-pages/{id}", s.deleteStatusPage)
		})
	})
	r.NotFound(func(w http.ResponseWriter, r *http.Request) { writeError(w, 404, "not_found", "no such endpoint") })
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, 405, "method_not_allowed", "method not allowed")
	})
	return r
}

func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && (s.corsOrigin == "*" || originAllowed(origin, s.corsOrigin)) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Max-Age", "600")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func originAllowed(origin, allowed string) bool {
	for _, a := range strings.Split(allowed, ",") {
		if strings.TrimSpace(a) == origin {
			return true
		}
	}
	return false
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		if r.URL.Path == "/api/v1/ws" || r.URL.Path == "/healthz" {
			return
		}
		slog.Info("api", "method", r.Method, "path", r.URL.Path, "status", ww.Status(), "ms", time.Since(start).Milliseconds())
	})
}

// ---------- helpers ----------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}

// storeError maps store errors onto HTTP errors.
func storeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, 404, "not_found", "not found")
	case errors.Is(err, store.ErrConflict):
		writeError(w, 409, "conflict", "already exists: "+strings.TrimPrefix(err.Error(), store.ErrConflict.Error()+": "))
	case strings.HasPrefix(err.Error(), "invalid value"):
		writeError(w, 422, "invalid", err.Error())
	default:
		slog.Error("store", "err", err)
		writeError(w, 500, "internal", "internal error")
	}
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeError(w, 400, "bad_json", "invalid JSON body: "+err.Error())
		return false
	}
	return true
}

func idParam(w http.ResponseWriter, r *http.Request, name string) (int, bool) {
	id, err := strconv.Atoi(chi.URLParam(r, name))
	if err != nil || id <= 0 {
		writeError(w, 400, "bad_id", "invalid id")
		return 0, false
	}
	return id, true
}

// timeRange reads from/to/step query params with sensible defaults.
func timeRange(r *http.Request, defSpan time.Duration) (from, to time.Time, step time.Duration) {
	to = time.Now()
	from = to.Add(-defSpan)
	if v, err := time.Parse(time.RFC3339, r.URL.Query().Get("from")); err == nil {
		from = v
	}
	if v, err := time.Parse(time.RFC3339, r.URL.Query().Get("to")); err == nil {
		to = v
	}
	if !from.Before(to) {
		from = to.Add(-defSpan)
	}
	if to.Sub(from) > 31*24*time.Hour {
		from = to.Add(-31 * 24 * time.Hour)
	}
	step = to.Sub(from) / 120 // about 120 points per chart
	if v, err := time.ParseDuration(r.URL.Query().Get("step")); err == nil && v > 0 {
		step = v
	}
	if step < 10*time.Second {
		step = 10 * time.Second
	}
	return from, to, step
}

// changed tells every service the config moved, and records it.
func (s *Server) changed(ctx context.Context, msg string) {
	_ = s.rdb.Publish(ctx, store.EvConfigReloaded, map[string]string{"reason": msg})
	s.db.AddActivity(ctx, "config", msg)
}
