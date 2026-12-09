// Package balancer picks a backend for each request.
package balancer

import (
	"math"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	"pulsegate/internal/health"
	"pulsegate/internal/store"
)

// Backend is the gateway's live view of one server.
type Backend struct {
	ID      int
	Name    string
	URL     *url.URL
	RawURL  string
	Weight  int
	Enabled bool

	active       atomic.Int64
	health       atomic.Pointer[store.Health]
	ejectedUntil atomic.Int64 // unix nanos
	failStreak   atomic.Int32
}

// NewBackend builds a backend; health starts unknown (treated as fully healthy).
func NewBackend(id int, name, raw string, weight int, enabled bool) (*Backend, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	if weight < 1 {
		weight = 1
	}
	b := &Backend{ID: id, Name: name, URL: u, RawURL: raw, Weight: weight, Enabled: enabled}
	b.health.Store(&store.Health{BackendID: id, Score: 100, State: store.StateUnknown})
	return b, nil
}

// Active is the number of in-flight requests.
func (b *Backend) Active() int64 { return b.active.Load() }

// Acquire marks a request as started; call the returned func when it ends.
func (b *Backend) Acquire() func() {
	b.active.Add(1)
	return func() { b.active.Add(-1) }
}

// Health returns the latest health written by Pulse.
func (b *Backend) Health() store.Health { return *b.health.Load() }

// SetHealth replaces the health snapshot.
func (b *Backend) SetHealth(h store.Health) { b.health.Store(&h) }

// ReportResult feeds the outcome of a proxied request into the fast local
// ejection: after ejectAfter consecutive failures the backend is skipped for
// ejectFor, without waiting for the next active check.
func (b *Backend) ReportResult(ok bool, ejectAfter int, ejectFor time.Duration, now time.Time) (ejected bool) {
	if ok {
		b.failStreak.Store(0)
		return false
	}
	n := b.failStreak.Add(1)
	if ejectAfter > 0 && int(n) >= ejectAfter {
		b.ejectedUntil.Store(now.Add(ejectFor).UnixNano())
		b.failStreak.Store(0)
		return true
	}
	return false
}

// Ejected reports whether the backend is locally ejected right now.
func (b *Backend) Ejected(now time.Time) bool { return now.UnixNano() < b.ejectedUntil.Load() }

// Usable is the rule every algorithm shares: enabled, not down, not ejected.
func (b *Backend) Usable(now time.Time) bool {
	return b.Enabled && b.Health().State != store.StateDown && !b.Ejected(now)
}

// EffectiveWeight is weight x score/100 x slow-start ramp, used by Adaptive.
func (b *Backend) EffectiveWeight(slowStart time.Duration, now time.Time) float64 {
	if !b.Usable(now) {
		return 0
	}
	h := b.Health()
	score := h.Score
	if h.State == store.StateUnknown {
		score = 100
	}
	if score < 1 {
		score = 1 // a passing backend keeps a trickle so its score can recover
	}
	return float64(b.Weight) * score / 100 * health.SlowStartFactor(h, slowStart, now)
}

// Picker chooses a backend. skip holds ids already tried for this request.
type Picker interface {
	Pick(bs []*Backend, skip map[int]bool, now time.Time) *Backend
}

// New returns the picker for an algorithm name.
func New(algo string, slowStart time.Duration) Picker {
	switch algo {
	case store.AlgoLeastConn:
		return &LeastConn{}
	case store.AlgoWeighted:
		return &Weighted{current: map[int]int{}}
	case store.AlgoAdaptive:
		return &Adaptive{SlowStart: slowStart}
	default:
		return &RoundRobin{}
	}
}

func candidates(bs []*Backend, skip map[int]bool, now time.Time) []*Backend {
	out := make([]*Backend, 0, len(bs))
	for _, b := range bs {
		if !skip[b.ID] && b.Usable(now) {
			out = append(out, b)
		}
	}
	return out
}

// RoundRobin hands requests out in turn.
type RoundRobin struct{ next atomic.Uint64 }

func (r *RoundRobin) Pick(bs []*Backend, skip map[int]bool, now time.Time) *Backend {
	c := candidates(bs, skip, now)
	if len(c) == 0 {
		return nil
	}
	return c[(r.next.Add(1)-1)%uint64(len(c))]
}

// LeastConn picks the backend with the fewest in-flight requests.
type LeastConn struct{ next atomic.Uint64 }

func (l *LeastConn) Pick(bs []*Backend, skip map[int]bool, now time.Time) *Backend {
	c := candidates(bs, skip, now)
	if len(c) == 0 {
		return nil
	}
	start := int(l.next.Add(1) % uint64(len(c))) // rotate so ties spread out
	var best *Backend
	for i := range c {
		b := c[(start+i)%len(c)]
		if best == nil || b.Active() < best.Active() {
			best = b
		}
	}
	return best
}

// Weighted is nginx-style smooth weighted round robin on the configured weights.
type Weighted struct {
	mu      sync.Mutex
	current map[int]int
}

func (w *Weighted) Pick(bs []*Backend, skip map[int]bool, now time.Time) *Backend {
	c := candidates(bs, skip, now)
	if len(c) == 0 {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	total := 0
	var best *Backend
	for _, b := range c {
		w.current[b.ID] += b.Weight
		total += b.Weight
		if best == nil || w.current[b.ID] > w.current[best.ID] {
			best = b
		}
	}
	w.current[best.ID] -= total
	return best
}

// Adaptive is health-weighted least connections. Each backend's effective
// weight is its configured weight x health score/100 x slow-start ramp. The
// request goes to the backend with the lowest inFlight / effectiveWeight, so a
// backend at score 25 is only used once it has a quarter of the load of a
// healthy one. Ties (for example when idle) are broken by smooth weighted
// round robin on the effective weights, so light traffic still follows the
// weights instead of piling onto one server.
type Adaptive struct {
	SlowStart time.Duration

	mu      sync.Mutex
	current map[int]float64
}

func (a *Adaptive) Pick(bs []*Backend, skip map[int]bool, now time.Time) *Backend {
	type cand struct {
		b    *Backend
		ew   float64
		load float64
	}
	cs := make([]cand, 0, len(bs))
	minLoad := math.Inf(1)
	for _, b := range bs {
		if skip[b.ID] {
			continue
		}
		ew := b.EffectiveWeight(a.SlowStart, now)
		if ew <= 0 {
			continue
		}
		l := float64(b.Active()) / ew
		cs = append(cs, cand{b, ew, l})
		minLoad = math.Min(minLoad, l)
	}
	if len(cs) == 0 {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.current == nil {
		a.current = map[int]float64{}
	}
	total := 0.0
	var best *cand
	for i := range cs {
		c := &cs[i]
		if c.load > minLoad+1e-9 {
			continue
		}
		a.current[c.b.ID] += c.ew
		total += c.ew
		if best == nil || a.current[c.b.ID] > a.current[best.b.ID] {
			best = c
		}
	}
	a.current[best.b.ID] -= total
	return best.b
}

// Panic returns any enabled, non-ejected backend in turn. The gateway uses it
// when every backend looks down, because stale health data is better than a
// guaranteed 503.
func Panic(bs []*Backend, skip map[int]bool, now time.Time, n uint64) *Backend {
	var c []*Backend
	for _, b := range bs {
		if b.Enabled && !skip[b.ID] && !b.Ejected(now) {
			c = append(c, b)
		}
	}
	if len(c) == 0 {
		return nil
	}
	return c[n%uint64(len(c))]
}
