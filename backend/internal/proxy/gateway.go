// Package proxy is the PulseGate gateway: routing, balancing, retry, metrics.
package proxy

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"pulsegate/internal/balancer"
	"pulsegate/internal/config"
	"pulsegate/internal/store"
)

// Header names the gateway sets.
const (
	HeaderRequestID = "X-Request-ID"
	HeaderBackend   = "X-PulseGate-Backend"
	HeaderAttempts  = "X-PulseGate-Attempts"
)

type poolRT struct {
	ID       int
	Name     string
	Prefix   string
	Algo     string
	Backends []*balancer.Backend
	picker   balancer.Picker
}

type table struct {
	pools []*poolRT // longest prefix first
	all   []*balancer.Backend
}

// Gateway is an http.Handler that load-balances across backend pools.
type Gateway struct {
	cfg       config.Gateway
	slowStart time.Duration

	table   atomic.Pointer[table]
	reload  sync.Mutex
	windows sync.Map // backend id -> *Window
	total   Window
	limiter *RateLimiter
	rp      *httputil.ReverseProxy
	panicN  atomic.Uint64
	served  sync.Map // backend id -> *atomic.Int64 (lifetime requests, for /metrics)
}

type ctxKey struct{}

type attemptCtx struct {
	backend *balancer.Backend
	last    bool
	err     error
	rid     string
}

// New builds a gateway with an empty routing table.
func New(cfg config.Gateway, slowStart time.Duration) *Gateway {
	g := &Gateway{cfg: cfg, slowStart: slowStart, limiter: NewRateLimiter(cfg.RateLimit.RPS, cfg.RateLimit.Burst)}
	g.table.Store(&table{})
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           (&net.Dialer{Timeout: 2 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConns:          1000,
		MaxIdleConnsPerHost:   200,
		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: cfg.RequestTimeout,
	}
	g.rp = &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(pr *httputil.ProxyRequest) {
			a := pr.In.Context().Value(ctxKey{}).(*attemptCtx)
			pr.SetURL(a.backend.URL)
			pr.Out.Host = pr.In.Host
			pr.SetXForwarded()
			pr.Out.Header.Set(HeaderRequestID, a.rid)
		},
		ModifyResponse: func(res *http.Response) error {
			a := res.Request.Context().Value(ctxKey{}).(*attemptCtx)
			res.Header.Set(HeaderBackend, a.backend.Name)
			res.Header.Set(HeaderRequestID, a.rid)
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			a := r.Context().Value(ctxKey{}).(*attemptCtx)
			a.err = err
			if a.last {
				writeJSONError(w, http.StatusBadGateway, "bad_gateway", "upstream "+a.backend.Name+" failed: "+shortErr(err))
			}
		},
		FlushInterval: -1,
	}
	return g
}

// Load swaps in a new routing table built from the database. Backends that did
// not change keep their live state (in-flight count, health, ejection).
func (g *Gateway) Load(pools []store.Pool) error {
	g.reload.Lock()
	defer g.reload.Unlock()
	old := g.table.Load()
	oldB := map[int]*balancer.Backend{}
	for _, b := range old.all {
		oldB[b.ID] = b
	}
	oldP := map[int]*poolRT{}
	for _, p := range old.pools {
		oldP[p.ID] = p
	}

	t := &table{}
	for _, p := range pools {
		rt := &poolRT{ID: p.ID, Name: p.Name, Prefix: normPrefix(p.PathPrefix), Algo: p.Algorithm}
		if prev, ok := oldP[p.ID]; ok && prev.Algo == p.Algorithm {
			rt.picker = prev.picker
		} else {
			rt.picker = balancer.New(p.Algorithm, g.slowStart)
		}
		for _, sb := range p.Backends {
			if prev, ok := oldB[sb.ID]; ok && prev.RawURL == sb.URL && prev.Weight == sb.Weight &&
				prev.Enabled == sb.Enabled && prev.Name == sb.Name {
				rt.Backends = append(rt.Backends, prev)
				t.all = append(t.all, prev)
				continue
			}
			nb, err := balancer.NewBackend(sb.ID, sb.Name, sb.URL, sb.Weight, sb.Enabled)
			if err != nil {
				return fmt.Errorf("backend %s: %w", sb.Name, err)
			}
			if prev, ok := oldB[sb.ID]; ok {
				nb.SetHealth(prev.Health())
			}
			rt.Backends = append(rt.Backends, nb)
			t.all = append(t.all, nb)
		}
		t.pools = append(t.pools, rt)
	}
	sort.SliceStable(t.pools, func(i, j int) bool { return len(t.pools[i].Prefix) > len(t.pools[j].Prefix) })
	g.table.Store(t)
	return nil
}

func normPrefix(p string) string {
	if p == "" {
		return "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if len(p) > 1 {
		p = strings.TrimRight(p, "/")
	}
	return p
}

// match finds the pool for a path. "/api" matches "/api" and "/api/x", not "/apix".
func (t *table) match(path string) *poolRT {
	for _, p := range t.pools {
		if p.Prefix == "/" || path == p.Prefix || strings.HasPrefix(path, p.Prefix+"/") {
			return p
		}
	}
	return nil
}

// Backends returns every backend in the current table.
func (g *Gateway) Backends() []*balancer.Backend { return g.table.Load().all }

func (g *Gateway) window(id int) *Window {
	if w, ok := g.windows.Load(id); ok {
		return w.(*Window)
	}
	w, _ := g.windows.LoadOrStore(id, &Window{})
	return w.(*Window)
}

func (g *Gateway) countServed(id int) {
	c, ok := g.served.Load(id)
	if !ok {
		c, _ = g.served.LoadOrStore(id, new(atomic.Int64))
	}
	c.(*atomic.Int64).Add(1)
}

func retryable(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return r.ContentLength <= 0
	}
	return false
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func newRequestID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// ServeHTTP routes one request.
func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/_pulsegate/") {
		g.serveInternal(w, r)
		return
	}
	start := time.Now()
	rid := r.Header.Get(HeaderRequestID)
	if rid == "" || len(rid) > 64 {
		rid = newRequestID()
	}
	w.Header().Set(HeaderRequestID, rid)

	if ok, wait := g.limiter.Allow(clientIP(r), start); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		writeJSONError(w, http.StatusTooManyRequests, "rate_limited", "too many requests")
		g.total.Record(time.Now(), time.Since(start), false)
		return
	}

	pool := g.table.Load().match(r.URL.Path)
	if pool == nil {
		writeJSONError(w, http.StatusNotFound, "no_route", "no pool matches "+r.URL.Path)
		return
	}

	attempts := 1
	if retryable(r) {
		attempts += g.cfg.RetryAttempts
	}
	skip := map[int]bool{}
	rec := &statusRecorder{ResponseWriter: w}
	for i := 0; i < attempts; i++ {
		now := time.Now()
		b := pool.picker.Pick(pool.Backends, skip, now)
		if b == nil {
			b = balancer.Panic(pool.Backends, skip, now, g.panicN.Add(1))
		}
		if b == nil {
			if i == 0 {
				writeJSONError(w, http.StatusServiceUnavailable, "no_backend", "no healthy backend in pool "+pool.Name)
				g.total.Record(time.Now(), time.Since(start), true)
				return
			}
			break // a previous attempt failed and nothing is left: report that failure below
		}
		skip[b.ID] = true
		last := i == attempts-1 || len(skip) >= len(pool.Backends)
		a := &attemptCtx{backend: b, last: last, rid: rid}
		w.Header().Set(HeaderAttempts, strconv.Itoa(i+1))

		release := b.Acquire()
		t0 := time.Now()
		g.rp.ServeHTTP(rec, r.WithContext(context.WithValue(r.Context(), ctxKey{}, a)))
		release()
		lat := time.Since(t0)
		g.countServed(b.ID)

		if r.Context().Err() != nil {
			return // the client went away; not the backend's fault
		}
		if a.err != nil {
			g.window(b.ID).Record(time.Now(), lat, true)
			if b.ReportResult(false, g.cfg.EjectAfter, g.cfg.EjectFor, time.Now()) {
				slog.Warn("backend ejected", "backend", b.Name, "for", g.cfg.EjectFor, "err", shortErr(a.err))
			}
			if !last {
				continue
			}
			if !rec.wrote {
				writeJSONError(w, http.StatusBadGateway, "bad_gateway", "upstream "+b.Name+" failed: "+shortErr(a.err))
			}
			g.total.Record(time.Now(), time.Since(start), true)
			return
		}
		status := rec.status
		isErr := status >= 500
		g.window(b.ID).Record(time.Now(), lat, isErr)
		// only gateway-level failures count toward ejection; an app 500 is the app's answer
		gatewayFail := status == http.StatusBadGateway || status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout
		b.ReportResult(!gatewayFail, g.cfg.EjectAfter, g.cfg.EjectFor, time.Now())
		g.total.Record(time.Now(), time.Since(start), isErr)
		return
	}
	if !rec.wrote {
		writeJSONError(w, http.StatusBadGateway, "bad_gateway", "all attempts failed")
	}
	g.total.Record(time.Now(), time.Since(start), true)
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (s *statusRecorder) WriteHeader(code int) {
	if !s.wrote {
		s.status = code
		s.wrote = true
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if !s.wrote {
		s.status = http.StatusOK
		s.wrote = true
	}
	return s.ResponseWriter.Write(b)
}

func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func writeJSONError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": msg}})
}

func shortErr(err error) string {
	var ne net.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return "timeout"
	case strings.Contains(err.Error(), "connection refused"):
		return "connection refused"
	case strings.Contains(err.Error(), "connection reset"):
		return "connection reset"
	case strings.Contains(err.Error(), "EOF"):
		return "connection closed"
	case strings.Contains(err.Error(), "no such host"):
		return "host not found"
	}
	return err.Error()
}

// ---------- snapshots ----------

// BackendTick is one backend in a traffic.tick event.
type BackendTick struct {
	ID        int     `json:"id"`
	Name      string  `json:"name"`
	PoolID    int     `json:"pool_id"`
	Pool      string  `json:"pool"`
	RPS       float64 `json:"rps"`
	Share     float64 `json:"share"`
	P95Ms     float64 `json:"p95_ms"`
	ErrorRate float64 `json:"error_rate"`
	Active    int64   `json:"active"`
	State     string  `json:"state"`
	Score     float64 `json:"score"`
	Ejected   bool    `json:"ejected"`
	Enabled   bool    `json:"enabled"`
}

// TotalTick is the gateway-wide part of a traffic.tick event.
type TotalTick struct {
	RPS       float64 `json:"rps"`
	ErrorRate float64 `json:"error_rate"`
	P50Ms     float64 `json:"p50_ms"`
	P95Ms     float64 `json:"p95_ms"`
	Active    int64   `json:"active"`
}

// PoolTick names the algorithm in use per pool.
type PoolTick struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Algorithm string `json:"algorithm"`
}

// Tick is the payload of traffic.tick and of the gateway:stats snapshot.
type Tick struct {
	Time     time.Time     `json:"time"`
	Total    TotalTick     `json:"total"`
	Backends []BackendTick `json:"backends"`
	Pools    []PoolTick    `json:"pools"`
}

// Snapshot builds a tick over the last `secs` seconds.
func (g *Gateway) Snapshot(now time.Time, secs int) Tick {
	t := g.table.Load()
	tick := Tick{Time: now.UTC(), Backends: []BackendTick{}, Pools: []PoolTick{}}
	tot := g.total.Snapshot(now, secs)
	tick.Total = TotalTick{RPS: round2(tot.RPS), ErrorRate: round4(tot.ErrorRate), P50Ms: tot.P50Ms, P95Ms: tot.P95Ms}
	poolRPS := map[int]float64{}
	for _, p := range t.pools {
		tick.Pools = append(tick.Pools, PoolTick{ID: p.ID, Name: p.Name, Algorithm: p.Algo})
		for _, b := range p.Backends {
			s := g.window(b.ID).Snapshot(now, secs)
			h := b.Health()
			bt := BackendTick{ID: b.ID, Name: b.Name, PoolID: p.ID, Pool: p.Name, RPS: round2(s.RPS), P95Ms: s.P95Ms,
				ErrorRate: round4(s.ErrorRate), Active: b.Active(), State: h.State, Score: round2(h.Score),
				Ejected: b.Ejected(now), Enabled: b.Enabled}
			poolRPS[p.ID] += s.RPS
			tick.Total.Active += bt.Active
			tick.Backends = append(tick.Backends, bt)
		}
	}
	for i := range tick.Backends {
		if total := poolRPS[tick.Backends[i].PoolID]; total > 0 {
			tick.Backends[i].Share = round4(tick.Backends[i].RPS / total)
		}
	}
	sort.Slice(tick.Pools, func(i, j int) bool { return tick.Pools[i].ID < tick.Pools[j].ID })
	sort.SliceStable(tick.Backends, func(i, j int) bool { return tick.Backends[i].ID < tick.Backends[j].ID })
	return tick
}

// Passive returns the 30-second passive view of every backend, for Pulse.
func (g *Gateway) Passive(now time.Time) []store.Passive {
	var out []store.Passive
	for _, b := range g.Backends() {
		s := g.window(b.ID).Snapshot(now, windowSecs-1)
		if s.Requests == 0 {
			continue
		}
		out = append(out, store.Passive{BackendID: b.ID, RPS: s.RPS, ErrorRate: s.ErrorRate, P50Ms: s.P50Ms,
			P95Ms: s.P95Ms, Requests: s.Requests, Active: b.Active()})
	}
	return out
}

func round2(f float64) float64 { return float64(int64(f*100+0.5)) / 100 }
func round4(f float64) float64 { return float64(int64(f*10000+0.5)) / 10000 }

// ---------- internal endpoints ----------

func (g *Gateway) serveInternal(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/_pulsegate/health":
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	case "/_pulsegate/metrics":
		g.writePrometheus(w)
	default:
		writeJSONError(w, http.StatusNotFound, "not_found", "unknown internal path")
	}
}

func (g *Gateway) writePrometheus(w http.ResponseWriter) {
	now := time.Now()
	tick := g.Snapshot(now, 10)
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	var sb strings.Builder
	sb.WriteString("# HELP pulsegate_requests_per_second Requests per second over the last 10s.\n# TYPE pulsegate_requests_per_second gauge\n")
	fmt.Fprintf(&sb, "pulsegate_requests_per_second{backend=\"_total\"} %g\n", tick.Total.RPS)
	for _, b := range tick.Backends {
		fmt.Fprintf(&sb, "pulsegate_requests_per_second{backend=%q,pool=%q} %g\n", b.Name, b.Pool, b.RPS)
	}
	sb.WriteString("# HELP pulsegate_p95_latency_ms p95 latency over the last 10s.\n# TYPE pulsegate_p95_latency_ms gauge\n")
	fmt.Fprintf(&sb, "pulsegate_p95_latency_ms{backend=\"_total\"} %g\n", tick.Total.P95Ms)
	for _, b := range tick.Backends {
		fmt.Fprintf(&sb, "pulsegate_p95_latency_ms{backend=%q,pool=%q} %g\n", b.Name, b.Pool, b.P95Ms)
	}
	sb.WriteString("# HELP pulsegate_health_score Health score 0-100.\n# TYPE pulsegate_health_score gauge\n")
	for _, b := range tick.Backends {
		fmt.Fprintf(&sb, "pulsegate_health_score{backend=%q,pool=%q} %g\n", b.Name, b.Pool, b.Score)
	}
	sb.WriteString("# HELP pulsegate_active_requests In-flight requests.\n# TYPE pulsegate_active_requests gauge\n")
	for _, b := range tick.Backends {
		fmt.Fprintf(&sb, "pulsegate_active_requests{backend=%q,pool=%q} %d\n", b.Name, b.Pool, b.Active)
	}
	sb.WriteString("# HELP pulsegate_backend_requests_total Requests sent to each backend since start.\n# TYPE pulsegate_backend_requests_total counter\n")
	for _, b := range tick.Backends {
		var n int64
		if c, ok := g.served.Load(b.ID); ok {
			n = c.(*atomic.Int64).Load()
		}
		fmt.Fprintf(&sb, "pulsegate_backend_requests_total{backend=%q,pool=%q} %d\n", b.Name, b.Pool, n)
	}
	_, _ = w.Write([]byte(sb.String()))
}
