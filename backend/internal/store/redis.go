package store

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

// EventsChannel is the Redis pub/sub channel every service publishes to.
const EventsChannel = "pulsegate:events"

// Event types.
const (
	EvTrafficTick      = "traffic.tick"
	EvHealthChanged    = "health.changed"
	EvIncidentOpened   = "incident.opened"
	EvIncidentResolved = "incident.resolved"
	EvConfigReloaded   = "config.reloaded"
	EvChaosChanged     = "chaos.changed"
	EvCheckResult      = "check.result"
)

// Health states.
const (
	StateHealthy    = "healthy"
	StateDegraded   = "degraded"
	StateDown       = "down"
	StateRecovering = "recovering"
	StateUnknown    = "unknown"
)

// Event is the envelope published on EventsChannel and forwarded to dashboards.
type Event struct {
	Type string          `json:"type"`
	Time time.Time       `json:"time"`
	Data json.RawMessage `json:"data"`
}

// Health is the live health of one backend, written by Pulse and read by the gateway.
type Health struct {
	BackendID   int       `json:"backend_id"`
	MonitorID   int       `json:"monitor_id"`
	Score       float64   `json:"score"`
	State       string    `json:"state"`
	ActiveOK    bool      `json:"active_ok"`
	LatencyMs   float64   `json:"latency_ms"`
	Reason      string    `json:"reason"`
	LastCheckAt time.Time `json:"last_check_at"`
	StateSince  time.Time `json:"state_since"`
}

// Passive is the gateway's rolling 30 s view of one backend.
type Passive struct {
	BackendID int     `json:"backend_id"`
	RPS       float64 `json:"rps"`
	ErrorRate float64 `json:"error_rate"`
	P50Ms     float64 `json:"p50_ms"`
	P95Ms     float64 `json:"p95_ms"`
	Requests  int64   `json:"requests"`
	Active    int64   `json:"active"`
}

// Chaos modes.
const (
	ChaosKill  = "kill"
	ChaosSlow  = "slow"
	ChaosError = "error"
)

// Chaos describes a fault injected into a demo backend.
type Chaos struct {
	BackendID int       `json:"backend_id"`
	Mode      string    `json:"mode"`
	Until     time.Time `json:"until"`
}

// Redis wraps a go-redis client with PulseGate key helpers.
type Redis struct {
	C *redis.Client
}

// ConnectRedis parses the URL and waits until Redis answers.
func ConnectRedis(ctx context.Context, url string) (*Redis, error) {
	opt, err := redis.ParseURL(url)
	if err != nil {
		return nil, fmt.Errorf("parse REDIS_URL: %w", err)
	}
	c := redis.NewClient(opt)
	for attempt := 1; ; attempt++ {
		if err = c.Ping(ctx).Err(); err == nil {
			return &Redis{C: c}, nil
		}
		if attempt >= 30 {
			return nil, fmt.Errorf("connect redis: %w", err)
		}
		slog.Info("waiting for redis", "attempt", attempt, "err", err)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

func healthKey(id int) string  { return "health:" + strconv.Itoa(id) }
func monitorKey(id int) string { return "monitor:" + strconv.Itoa(id) }

// SetMonitorHealth stores the live state of a monitor (any type).
func (r *Redis) SetMonitorHealth(ctx context.Context, h Health) error {
	raw, _ := json.Marshal(h)
	return r.C.Set(ctx, monitorKey(h.MonitorID), raw, 24*time.Hour).Err()
}

// GetMonitorHealth loads the live state of the given monitors.
func (r *Redis) GetMonitorHealth(ctx context.Context, ids []int) (map[int]Health, error) {
	return getJSON[Health](ctx, r, ids, monitorKey)
}
func passiveKey(id int) string { return "passive:" + strconv.Itoa(id) }

// ChaosKey is keyed by backend URL so demo servers can find their own fault.
func ChaosKey(url string) string { return "chaos:" + url }

// Publish sends an event to every subscriber.
func (r *Redis) Publish(ctx context.Context, typ string, data any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	msg, _ := json.Marshal(Event{Type: typ, Time: time.Now().UTC(), Data: raw})
	return r.C.Publish(ctx, EventsChannel, msg).Err()
}

// SetHealth stores the health of several backends in one round trip.
func (r *Redis) SetHealth(ctx context.Context, hs []Health) error {
	if len(hs) == 0 {
		return nil
	}
	pipe := r.C.Pipeline()
	for _, h := range hs {
		raw, _ := json.Marshal(h)
		pipe.Set(ctx, healthKey(h.BackendID), raw, 10*time.Minute)
	}
	_, err := pipe.Exec(ctx)
	return err
}

// GetHealth loads the health of the given backends; missing ones are left out.
func (r *Redis) GetHealth(ctx context.Context, ids []int) (map[int]Health, error) {
	return getJSON[Health](ctx, r, ids, healthKey)
}

// SetPassive stores the gateway's passive metrics.
func (r *Redis) SetPassive(ctx context.Context, ps []Passive) error {
	if len(ps) == 0 {
		return nil
	}
	pipe := r.C.Pipeline()
	for _, p := range ps {
		raw, _ := json.Marshal(p)
		pipe.Set(ctx, passiveKey(p.BackendID), raw, 15*time.Second)
	}
	_, err := pipe.Exec(ctx)
	return err
}

// GetPassive loads passive metrics; a backend without recent traffic is left out.
func (r *Redis) GetPassive(ctx context.Context, ids []int) (map[int]Passive, error) {
	return getJSON[Passive](ctx, r, ids, passiveKey)
}

func getJSON[T any](ctx context.Context, r *Redis, ids []int, key func(int) string) (map[int]T, error) {
	out := map[int]T{}
	if len(ids) == 0 {
		return out, nil
	}
	keys := make([]string, len(ids))
	for i, id := range ids {
		keys[i] = key(id)
	}
	vals, err := r.C.MGet(ctx, keys...).Result()
	if err != nil {
		return nil, err
	}
	for i, v := range vals {
		s, ok := v.(string)
		if !ok {
			continue
		}
		var t T
		if json.Unmarshal([]byte(s), &t) == nil {
			out[ids[i]] = t
		}
	}
	return out, nil
}

// SetChaos injects a fault into the backend at url for d.
func (r *Redis) SetChaos(ctx context.Context, url string, c Chaos, d time.Duration) error {
	raw, _ := json.Marshal(c)
	return r.C.Set(ctx, ChaosKey(url), raw, d).Err()
}

// ClearChaos removes any fault for url.
func (r *Redis) ClearChaos(ctx context.Context, url string) error {
	return r.C.Del(ctx, ChaosKey(url)).Err()
}

// GetChaos returns the active fault for url, if any.
func (r *Redis) GetChaos(ctx context.Context, url string) (Chaos, bool, error) {
	s, err := r.C.Get(ctx, ChaosKey(url)).Result()
	if err == redis.Nil {
		return Chaos{}, false, nil
	}
	if err != nil {
		return Chaos{}, false, err
	}
	var c Chaos
	if err := json.Unmarshal([]byte(s), &c); err != nil {
		return Chaos{}, false, err
	}
	return c, true, nil
}

// SetGatewayStats stores the gateway-wide snapshot for the overview endpoint.
func (r *Redis) SetGatewayStats(ctx context.Context, v any) error {
	raw, _ := json.Marshal(v)
	return r.C.Set(ctx, "gateway:stats", raw, 15*time.Second).Err()
}

// GatewayStats loads the snapshot written by SetGatewayStats into dst.
func (r *Redis) GatewayStats(ctx context.Context, dst any) (bool, error) {
	s, err := r.C.Get(ctx, "gateway:stats").Result()
	if err == redis.Nil {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal([]byte(s), dst)
}
